package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yukuiii/xiaohongshu-studio/accounts"
	"github.com/stretchr/testify/require"
)

func previewRequest(t *testing.T, router http.Handler, accountID, prompt, publicationType string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"account_id": accountID, "prompt": prompt, "publication_type": publicationType})
	require.NoError(t, err)
	return taskHTTPRequest(t, router, newTaskHTTPRequest(http.MethodPost, "/api/v1/schedules/preview", "", "", string(body)))
}

func TestSchedulePreviewUnboundAccountIsReadOnly(t *testing.T) {
	manager := testAccountManager(t)
	account := manager.store.List()[0]
	require.Empty(t, account.UserID)
	manager.factory = func(accounts.Account, string, bool, []byte) (accountBrowser, error) {
		t.Error("试写不应启动浏览器")
		return nil, fmt.Errorf("不应启动浏览器")
	}
	s := NewAccountAppServer(manager, "task-token")
	router := setupRoutes(s)
	before, err := manager.store.LoadProtection(account.ID)
	require.NoError(t, err)
	var images, texts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/responses":
			texts.Add(1)
			writeTextFixture(w, "{\"title\":\"标题\",\"content\":\"正文\"}")
		case "/images/generations":
			images.Add(1)
			fmt.Fprint(w, `{"data":[{"b64_json":"bm90IGFuIGltYWdl"}]}`)
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	cfg := LLMConfig{BaseURL: upstream.URL, APIKey: "test", Model: "test"}
	s.settings = &settingsStore{data: modelSettings{Text: cfg}}
	for _, tc := range []struct {
		id, prompt, kind string
		status           int
	}{
		{"bad-id", "提示词", "image", 400},
		{strings.Repeat("a", 32), "提示词", "long_text", 404},
		{account.ID, "  ", "image", 400},
		{account.ID, strings.Repeat("词", 8193), "image", 400},
		{account.ID, "提示词", "video", 400},
		{account.ID, "提示词", "image", 400},
	} {
		r := previewRequest(t, router, tc.id, tc.prompt, tc.kind)
		require.Equal(t, tc.status, r.Code, r.Body.String())
	}
	require.Zero(t, texts.Load())
	r := previewRequest(t, router, account.ID, "提示词", "long_text")
	require.Equal(t, 200, r.Code, r.Body.String())
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &result))
	require.JSONEq(t, `{"title":"标题","content":"正文","tags":[]}`, string(result.Data))
	require.Zero(t, images.Load())
	s.settings.data.Image = cfg
	r = previewRequest(t, router, account.ID, "提示词", "image")
	require.Equal(t, http.StatusBadGateway, r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "图片")
	require.EqualValues(t, 1, images.Load())
	require.EqualValues(t, 2, texts.Load())
	overview, err := manager.store.Overview(context.Background(), time.Now(), 1, 10)
	require.NoError(t, err)
	require.Zero(t, overview.Plans)
	require.Zero(t, overview.Total, "试写不得创建任何执行或发布记录")
	after, err := manager.store.LoadProtection(account.ID)
	require.NoError(t, err)
	require.Equal(t, before, after)
	dir, err := imageStorageDir()
	require.NoError(t, err)
	require.NoDirExists(t, dir)
}

func TestSchedulePreviewWithoutAccount(t *testing.T) {
	cover := base64.StdEncoding.EncodeToString(testPNG(t))
	var texts, images atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/responses":
			texts.Add(1)
			var req struct {
				Input        []struct{ Role, Content string }
				Instructions string
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Input) != 1 || req.Input[0].Role != "user" || req.Instructions == "" {
				t.Error("无账号试写没有发送预期的写作请求")
				http.Error(w, "bad request", 400)
				return
			}
			_, block, _ := strings.Cut(req.Input[0].Content, "```json\n")
			block, _, _ = strings.Cut(block, "\n```")
			var input struct {
				Prompt string
				Recent json.RawMessage `json:"recent_notes"`
			}
			if json.Unmarshal([]byte(block), &input) != nil || input.Prompt != "早餐教程" || string(input.Recent) != "[]" {
				t.Error("无账号试写应只使用当前提示词和空历史")
			}
			writeTextFixture(w, "{\"title\":\"早餐示例\",\"content\":\"步骤\"}")
		case "/images/generations":
			images.Add(1)
			fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, cover)
		default:
			http.NotFound(w, r)
		}
	}))
	defer model.Close()
	cfg := LLMConfig{BaseURL: model.URL, Model: "fixture", APIKey: "fixture"}
	// 不装配账号存储、调度器或发布器，验证无账号试写不依赖它们。
	s := NewAppServer(nil, "task-token")
	s.settings = &settingsStore{data: modelSettings{Text: cfg, Image: cfg}}
	router := setupRoutes(s)
	for _, kind := range []string{"image", "long_text"} {
		body := fmt.Sprintf(`{"prompt":"早餐教程","publication_type":%q}`, kind)
		r := taskHTTPRequest(t, router, newTaskHTTPRequest("POST", "/api/v1/schedules/preview", "", "", body))
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		var result struct {
			Data struct {
				Title string
				Cover string `json:"image_data_url"`
			}
		}
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &result))
		require.Equal(t, "早餐示例", result.Data.Title)
		if kind == "image" {
			require.Equal(t, "data:image/png;base64,"+cover, result.Data.Cover)
		} else {
			require.Empty(t, result.Data.Cover)
		}
	}
	require.EqualValues(t, 2, texts.Load())
	require.EqualValues(t, 1, images.Load())
}

func TestSchedulePreviewCancelsModelRequest(t *testing.T) {
	m := testAccountManager(t)
	s := NewAccountAppServer(m, "task-token")
	started, stopped := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(3 * time.Second):
			t.Error("模型请求未随试写取消")
		}
	}))
	defer upstream.Close()
	s.settings = &settingsStore{data: modelSettings{Text: LLMConfig{BaseURL: upstream.URL, APIKey: "test", Model: "test"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	body := fmt.Sprintf(`{"account_id":%q,"prompt":"试写","publication_type":"long_text"}`, m.store.List()[0].ID)
	req := newTaskHTTPRequest("POST", "/api/v1/schedules/preview", "", "", body).WithContext(ctx)
	router := setupRoutes(s)
	done := make(chan int, 1)
	go func() { r := httptest.NewRecorder(); router.ServeHTTP(r, req); done <- r.Code }()
	select {
	case <-started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("未发起模型请求")
	}
	select {
	case code := <-done:
		require.Equal(t, http.StatusRequestTimeout, code)
	case <-time.After(2 * time.Second):
		t.Fatal("取消后未结束试写")
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("模型请求未取消")
	}
}

func TestNextScheduleHandlerUsesGivenTimezone(t *testing.T) {
	router := setupRoutes(&AppServer{authToken: "task-token"})
	for _, body := range []string{`{"cron":"invalid","timezone":"UTC"}`, `{"cron":"0 9 * * *","timezone":"Local"}`, `{} {}`} {
		r := taskHTTPRequest(t, router, newTaskHTTPRequest("POST", "/api/v1/schedules/next", "", "", body))
		require.Equal(t, http.StatusBadRequest, r.Code)
	}
	before := time.Now()
	r := taskHTTPRequest(t, router, newTaskHTTPRequest("POST", "/api/v1/schedules/next", "", "", `{"cron":"5 9 * * *","timezone":"Asia/Shanghai"}`))
	require.Equal(t, 200, r.Code, r.Body.String())
	var result struct {
		Data struct {
			Next time.Time `json:"next_run_at"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &result))
	require.True(t, result.Data.Next.After(before))
	require.WithinDuration(t, time.Now(), result.Data.Next, 24*time.Hour)
	require.Equal(t, "01:05:00", result.Data.Next.UTC().Format("15:04:05"))
}
