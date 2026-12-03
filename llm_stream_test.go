package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Yukuiii/xiaohongshu-studio/accounts"
	"github.com/stretchr/testify/require"
)

func readTextStream(r io.Reader) (string, error) {
	data, err := readResponseStream(r, make(textStream), maxLLMResponseBytes)
	return string(data), err
}

func frame(data string) string { return "data: " + data + "\n\n" }

const completedWithoutOutput = `{"type":"response.completed","response":{"status":"completed","output":[]}}`

func TestResponsesStreamParts(t *testing.T) {
	events := []string{
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","role":"assistant","phase":"commentary"}}`,
		`{"type":"response.output_text.delta","output_index":0,"delta":"过程说明"}`,
		`{"type":"response.reasoning_summary_text.delta","delta":"推理摘要"}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"message","role":"assistant"}}`,
		`{"type":"response.output_text.delta","output_index":1,"content_index":1,"delta":"早"}`,
		`{"type":"response.output_text.delta","output_index":1,"content_index":1,"delta":"餐"}`,
		`{"type":"response.output_text.done","output_index":1,"content_index":1,"text":"早餐"}`,
		`{"type":"response.output_text.delta","output_index":1,"content_index":0,"delta":"我的"}`,
		`{"type":"response.output_text.delta","output_index":2,"delta":"初稿"}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"笔记"}]}}`,
	}
	var stream strings.Builder
	for _, e := range events {
		stream.WriteString(frame(e))
	}
	stream.WriteString(": heartbeat\n\nevent: response.completed\ndata: {\"response\":\ndata: {\"status\":\"completed\"}}\n\n")
	result, err := readTextStream(iotest.OneByteReader(strings.NewReader(strings.ReplaceAll(stream.String(), "\n", "\r\n"))))
	require.NoError(t, err)
	require.Equal(t, "我的早餐笔记", result)
}

func TestResponsesStreamFinalSnapshotWins(t *testing.T) {
	data := frame(`{"type":"response.output_text.delta","delta":"不能重复拼接"}`) + frame(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"最终稿"}]}]}}`)
	result, err := readTextStream(strings.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, "最终稿", result)
}

func TestResponsesStreamNeverReturnsPartialDraft(t *testing.T) {
	partial := frame(`{"type":"response.output_text.delta","delta":"{\"title\":\"标题\",\"content\":\"正文\"}"}`)
	for name, tail := range map[string]string{
		"提前关闭": "", "仅有结束标记": frame("[DONE]"), "无效事件": frame("{"),
		"缺少类型":     frame(`{}`) + frame(completedWithoutOutput),
		"无类型的网关错误": frame(`{"error":{"message":"unavailable"}}`) + frame(completedWithoutOutput),
		"只有文本结束":   frame(`{"type":"response.output_text.done","text":"正文"}`),
		"缺少完成快照":   frame(`{"type":"response.completed"}`),
		"类型冲突":     "event: response.failed\n" + frame(completedWithoutOutput),
		"拒绝":       frame(`{"type":"response.refusal.delta","delta":"拒绝"}`) + frame(completedWithoutOutput),
		"事件未成帧":    "data: " + completedWithoutOutput + "\n",
		"未完成的消息":   frame(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","status":"incomplete","content":[{"type":"output_text","text":"partial"}]}]}}`),
	} {
		t.Run(name, func(t *testing.T) {
			text, err := readTextStream(strings.NewReader(partial + tail))
			require.Error(t, err)
			require.Empty(t, text)
		})
	}
}

func TestResponsesStreamDiagnostics(t *testing.T) {
	for _, tc := range []struct{ event, code, message string }{
		{`{"type":"error","code":"channel_unavailable","message":"No available channel"}`, "channel_unavailable", "No available channel"},
		{`{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"Model unavailable"}}}`, "server_error", "Model unavailable"},
		{`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`, "max_output_tokens", ""},
	} {
		t.Run(tc.code, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Request-ID", "req-42-abcd")
				fmt.Fprint(w, frame(`{"type":"response.output_text.delta","delta":"sensitive-draft"}`)+frame(tc.event))
			}))
			defer srv.Close()
			entry, raw := captureUpstreamDiagnostic(t, func() {
				text, err := newLLMClient().generateText(t.Context(), LLMConfig{BaseURL: srv.URL, APIKey: "fixture-secret", Model: "fixture"}, "system-rules", "user-prompt")
				require.Error(t, err)
				require.Empty(t, text)
			})
			require.Equal(t, tc.code, entry["upstream_code"])
			if tc.message != "" {
				require.Equal(t, tc.message, entry["upstream_message"])
			}
			require.Equal(t, "req-42-abcd", entry["request_id"])
			require.NotContains(t, raw, "sensitive-draft")
			require.NotContains(t, raw, "fixture-secret")
		})
	}
}

func TestResponsesStreamBounded(t *testing.T) {
	chunk := strings.Repeat("z", 1022)
	r := io.MultiReader(strings.NewReader(":"), io.LimitReader(infiniteReader(chunk), maxLLMResponseBytes+1))
	_, err := readTextStream(r)
	require.ErrorContains(t, err, "32MiB")
}

type infiniteReader string

func (r infiniteReader) Read(p []byte) (int, error) { return copy(p, r), nil }

func TestScheduledInterruptedStreamDoesNotPublish(t *testing.T) {
	// 即使 delta 拼起来是合法草稿，只要缺少完成事件，仍不能进入发布队列。
	var calls atomic.Int32
	server, account, ctx := scheduleTestServer(t, func(_ context.Context, _ *accountRuntime, _ accounts.PublishTask) (json.RawMessage, error) {
		t.Error("中断不应发布")
		return nil, nil
	})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/responses" {
			t.Errorf("不应发起其他请求 %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, frame(`{"type":"response.output_text.delta","delta":"{\"title\":\"标题\",\"content\":\"正文\"}"}`))
	}))
	defer upstream.Close()
	cfg := LLMConfig{BaseURL: upstream.URL, APIKey: "test-key", Model: "fixture"}
	server.settings = &settingsStore{data: modelSettings{Text: cfg, Image: cfg}}
	due := time.Now().UTC().Truncate(time.Minute)
	job := testScheduledJob(t, server, account.ID, due)
	require.NoError(t, server.schedules.tick(ctx, due))
	run := awaitScheduleStatus(t, server, job.ID, "failed")
	require.Empty(t, run.Title)
	require.Empty(t, run.PublishTaskID)
	_, total, err := server.accounts.store.ListPublishTasks(ctx, 1, 10)
	require.NoError(t, err)
	require.Zero(t, total)
	require.EqualValues(t, 1, calls.Load())
}
