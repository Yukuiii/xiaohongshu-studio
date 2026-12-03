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

type scheduledModelRequest struct {
	Model, Instructions, Prompt, Authorization string
	Image                                      bool
}

// 写稿和配图共用端点，只有显式声明并强制选择生图工具才接受配图请求。
func scheduledModelHandler(t *testing.T, serve func(http.ResponseWriter, scheduledModelRequest)) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model, Instructions string
			Input               []struct {
				Role    string
				Content json.RawMessage
			}
			Tools      []struct{ Type string }
			ToolChoice *struct{ Type string } `json:"tool_choice"`
			Stream     bool
			Store      *bool
		}
		badRequest := func(reason string) {
			t.Errorf("模型请求不符合预期：%s", reason)
			http.Error(w, reason, http.StatusBadRequest)
		}
		if r.Method != http.MethodPost || r.URL.Path != "/responses" || r.Header.Get("Accept") != "text/event-stream" {
			badRequest("应使用 POST /responses 和 SSE")
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			badRequest(err.Error())
			return
		}
		if body.Model == "" || body.Instructions == "" || !body.Stream || body.Store == nil || *body.Store || len(body.Input) != 1 || body.Input[0].Role != "user" {
			badRequest("缺少模型、指令、用户输入或流式无存储设置")
			return
		}
		req := scheduledModelRequest{Model: body.Model, Instructions: body.Instructions, Authorization: r.Header.Get("Authorization")}
		if body.Tools != nil || body.ToolChoice != nil {
			if len(body.Tools) != 1 || body.Tools[0].Type != "image_generation" || body.ToolChoice == nil || body.ToolChoice.Type != "image_generation" {
				badRequest("tools 和 tool_choice 必须同时指定 image_generation")
				return
			}
			var parts []struct{ Type, Text string }
			if json.Unmarshal(body.Input[0].Content, &parts) != nil || len(parts) != 1 || parts[0].Type != "input_text" || parts[0].Text == "" {
				badRequest("配图输入应为单个非空 input_text")
				return
			}
			req.Image, req.Prompt = true, parts[0].Text
		} else if json.Unmarshal(body.Input[0].Content, &req.Prompt) != nil || req.Prompt == "" {
			badRequest("写稿输入应为非空文本")
			return
		}
		serve(w, req)
	}
}

func writeScheduledImageFixture(w http.ResponseWriter, result string) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"image_generation_call","status":"completed","result":%q}]}}`+"\n\n", result)
}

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
	upstream := httptest.NewServer(scheduledModelHandler(t, func(w http.ResponseWriter, req scheduledModelRequest) {
		if req.Image {
			images.Add(1)
			writeScheduledImageFixture(w, "bm90IGFuIGltYWdl")
			return
		}
		texts.Add(1)
		writeTextFixture(w, `{"title":"标题","content":"正文"}`)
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
	model := httptest.NewServer(scheduledModelHandler(t, func(w http.ResponseWriter, req scheduledModelRequest) {
		if req.Image {
			images.Add(1)
			if !strings.Contains(req.Prompt, "早餐示例") {
				t.Error("配图提示词缺少笔记标题")
			}
			writeScheduledImageFixture(w, cover)
			return
		}
		texts.Add(1)
		_, block, _ := strings.Cut(req.Prompt, "```json\n")
		block, _, _ = strings.Cut(block, "\n```")
		var input struct {
			Prompt string
			Recent json.RawMessage `json:"recent_notes"`
		}
		if json.Unmarshal([]byte(block), &input) != nil || input.Prompt != "早餐教程" || string(input.Recent) != "[]" {
			t.Error("无账号试写应只使用当前提示词和空历史")
		}
		writeTextFixture(w, `{"title":"早餐示例","content":"步骤"}`)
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
				Title  string
				Images []string `json:"image_data_urls"`
			}
		}
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &result))
		require.Equal(t, "早餐示例", result.Data.Title)
		if kind == "image" {
			require.Equal(t, []string{"data:image/png;base64," + cover}, result.Data.Images)
		} else {
			require.Empty(t, result.Data.Images)
		}
	}
	require.EqualValues(t, 2, texts.Load())
	require.EqualValues(t, 1, images.Load())
}

func TestSchedulePreviewRejectsInvalidImageCountBeforeGeneration(t *testing.T) {
	router := setupRoutes(NewAppServer(nil, "task-token"))
	for _, count := range []string{"-1", "10", "1.5"} {
		body := fmt.Sprintf(`{"prompt":"早餐","publication_type":"image","image_count":%s}`, count)
		r := taskHTTPRequest(t, router, newTaskHTTPRequest("POST", "/api/v1/schedules/preview", "", "", body))
		require.Equal(t, http.StatusBadRequest, r.Code)
		require.Contains(t, r.Body.String(), "INVALID_SCHEDULE")
	}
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
