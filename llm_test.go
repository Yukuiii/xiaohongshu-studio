package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeLLMURL(t *testing.T) {
	for input, want := range map[string]string{
		" https://example.com/v1/chat/completions/ ":    "https://example.com/v1",
		"http://localhost:1234/proxy/models":            "http://localhost:1234/proxy",
		"https://example.com":                           "https://example.com",
		"https://example.com/prefix/v1/responses/":      "https://example.com/prefix/v1",
		"https://example.com/custom/images/generations": "https://example.com/custom",
	} {
		got, err := normalizeBaseURL(input)
		if err != nil || got != want {
			t.Fatalf("%q: got %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"https://host/?key=secret", "https://host/?", "https://host/#secret", "https://host/#", "https://secret@host", "ftp://host", "https://"} {
		if _, err := normalizeBaseURL(input); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe URL error: %q %v", input, err)
		}
	}
}

func TestParseComposedDraft(t *testing.T) {
	long := strings.Repeat("文", 1200)
	payload, _ := json.Marshal(composedDraft{Title: strings.Repeat("题", 30), Content: long, Tags: []string{"生活"}})
	draft, err := parseComposedDraft("```json\n" + string(payload) + "\n```")
	if err != nil || draft.Content != long || len([]rune(draft.Title)) != 30 {
		t.Fatalf("draft was rejected or truncated: %v", err)
	}
	for _, input := range []string{`{}`, `{"title":"题"}`, `{"title":1,"content":"正文"}`, `{"title":"题","content":"正文","tags":[1]}`, `{"title":"题","content":"正文","image_prompt":{}}`, "```json\n{}", `{"title":"题","content":"正文"} trailing`} {
		if _, err := parseComposedDraft(input); err == nil {
			t.Fatalf("accepted malformed draft %q", input)
		}
	}
}

func TestLLMUpstreamBehavior(t *testing.T) {
	key := "test-secret-key"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/proxy/responses" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"`+key+`"}}`)
	}))
	defer server.Close()
	_, err := newLLMClient().generateText(context.Background(), LLMConfig{BaseURL: server.URL + "/proxy", APIKey: key, Model: "test"}, "system", "user")
	if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "401") || calls != 1 {
		t.Fatalf("unexpected upstream handling: %v calls=%d", err, calls)
	}
}

func writeTextFixture(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	part := map[string]string{"type": "output_text", "text": text}
	item := map[string]any{"type": "message", "role": "assistant", "content": []any{part}}
	data, _ := json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": []any{item}}})
	fmt.Fprintf(w, "event: response.completed\ndata: %s\n\n", data)
}

func TestResponsesWireFormatOmitsTemperature(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "请求不是有效 JSON", http.StatusBadRequest)
			return
		}
		if _, present := body["temperature"]; present {
			http.Error(w, "Unsupported parameter: temperature", http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" || r.Header.Get("Accept") != "text/event-stream" || len(body) != 5 || string(body["stream"]) != "true" || string(body["model"]) != `"test"` || string(body["instructions"]) != `"system"` || string(body["store"]) != `false` {
			t.Error("请求必须仅包含 Responses 生成所需的字段，并关闭存储")
		}
		var input []struct{ Role, Content string }
		if json.Unmarshal(body["input"], &input) != nil || len(input) != 1 || input[0].Role != "user" || input[0].Content != "user" {
			t.Error("用户输入丢失或角色不正确")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fmt.Fprintln(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","summary":[]},{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"working"}]},{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"o"},{"type":"output_text","text":"k"}]}]}}`)
		fmt.Fprintln(w)
	}))
	defer server.Close()
	got, err := newLLMClient().generateText(t.Context(), LLMConfig{BaseURL: server.URL + "/v1/responses/", APIKey: "test", Model: "test"}, "system", "user")
	if err != nil || got != "ok" {
		t.Fatalf("不支持 temperature 的接口应能正常返回：%q, %v", got, err)
	}
}

func TestResponsesRejectsMissingOrUnfinishedOutput(t *testing.T) {
	for name, raw := range map[string]string{
		"failed":         `{"status":"failed","error":{"code":"server_error","message":"Model unavailable"}}`,
		"incomplete":     `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"partial"}]}]}`,
		"reasoning only": `{"output":[{"type":"reasoning","summary":[{"text":"not a draft"}]}]}`,
		"refusal":        `{"output":[{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"no"}]}]}`,
		"old format":     `{"choices":[{"message":{"content":"not a Responses reply"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/v1/responses" {
					t.Errorf("unexpected endpoint %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", raw)
			}))
			defer server.Close()
			text, err := newLLMClient().generateText(t.Context(), LLMConfig{BaseURL: server.URL + "/v1/chat/completions", Model: "test", APIKey: "fixture-key"}, "system", "user")
			if err == nil || text != "" || calls != 1 {
				t.Fatalf("异常/未完成结果不能返回正文或重试 Chat：text=%q err=%v calls=%d", text, err, calls)
			}
		})
	}
}

func TestLLMCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := newLLMClient().generateText(ctx, LLMConfig{BaseURL: server.URL, APIKey: "secret", Model: "test"}, "s", "u")
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("missing cancellation: %v", err)
	}
}

func TestLLMRedirectDoesNotForwardKey(t *testing.T) {
	forwarded := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := newLLMClient().listModels(context.Background(), LLMConfig{BaseURL: server.URL, APIKey: "secret"})
	if err == nil || forwarded {
		t.Fatalf("redirect followed: %v", err)
	}
}

func TestLLMResponseLimitsAndMalformedJSON(t *testing.T) {
	for _, body := range []string{"not json", strings.Repeat(" ", maxLLMResponseBytes+1)} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		_, err := newLLMClient().listModels(context.Background(), LLMConfig{BaseURL: server.URL, APIKey: "secret"})
		server.Close()
		if err == nil {
			t.Fatal("accepted invalid response")
		}
		if len(body) > maxLLMResponseBytes && !strings.Contains(err.Error(), "32MiB") {
			t.Fatalf("missing size error: %v", err)
		}
	}
}

func TestLLMImageFormatsAndModels(t *testing.T) {
	image := []byte("download bytes are validated when saved")
	for _, mode := range []string{"b64", "url"} {
		var server *httptest.Server
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/models":
				io.WriteString(w, `{"data":[{"id":"z"},{"id":"a"}]}`)
			case "/images/generations":
				var req map[string]any
				json.NewDecoder(r.Body).Decode(&req)
				if req["prompt"] != "flowers" || req["model"] != "image-test" {
					t.Error("image request lost prompt/model")
				}
				item := map[string]string{"b64_json": base64.StdEncoding.EncodeToString(image)}
				if mode == "url" {
					item = map[string]string{"url": server.URL + "/picture?signature=ok"}
				}
				json.NewEncoder(w).Encode(map[string]any{"data": []any{item}})
			case "/picture":
				if r.Header.Get("Authorization") != "" {
					t.Error("image download leaked model key")
				}
				w.Write(image)
			}
		}))
		cfg := LLMConfig{BaseURL: server.URL, APIKey: "secret", Model: "image-test"}
		got, err := newLLMClient().generateImage(context.Background(), cfg, "flowers")
		if err != nil || string(got) != string(image) {
			t.Fatalf("%s image: %v", mode, err)
		}
		models, err := newLLMClient().listModels(context.Background(), cfg)
		if err != nil || strings.Join(models, ",") != "a,z" {
			t.Fatalf("models: %v %v", models, err)
		}
		server.Close()
	}
}
