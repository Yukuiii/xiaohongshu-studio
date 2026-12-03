package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

// 直接断言最终写出的日志，避免只测试解析结果而漏掉其他字段的泄露。
func captureUpstreamDiagnostic(t *testing.T, logError func()) (map[string]any, string) {
	t.Helper()
	logger := logrus.StandardLogger()
	out, formatter, level := logger.Out, logger.Formatter, logger.GetLevel()
	t.Cleanup(func() {
		logger.SetOutput(out)
		logger.SetFormatter(formatter)
		logger.SetLevel(level)
	})
	var buf bytes.Buffer
	logger.SetOutput(&buf)
	logger.SetFormatter(&logrus.JSONFormatter{DisableTimestamp: true})
	logger.SetLevel(logrus.WarnLevel)
	logError()
	var entry map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	require.Equal(t, "warning", entry["level"])
	return entry, buf.String()
}

func TestLogUpstreamErrorExtractsKnownFields(t *testing.T) {
	for _, tc := range []struct {
		name, body, contentType, header, message, code, typ string
		status                                              int
	}{
		{"NewAPI", `{"error":{"message":"分组暂无可用渠道","code":"no_channel","type":"new_api_error"},"debug":"PRIVATE"}`, "application/json", "x-oneapi-request-id", "分组暂无可用渠道", "no_channel", "new_api_error", 503},
		{"failed", `{"status":"failed","error":{"message":"Quota exceeded","code":429},"output":"PRIVATE"}`, "application/json; charset=utf-8", "x-request-id", "Quota exceeded", "429", "", 200},
		{"未完成", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}`, "application/json", "x-new-api-request-id", "", "max_output_tokens", "incomplete", 200},
		{"字符串错误", `{"error":"Model unavailable"}`, "", "Request-Id", "Model unavailable", "", "", 400},
		{"顶层消息", `{"message":"Insufficient balance"}`, "application/problem+json", "X-Request-Id", "Insufficient balance", "", "", 402},
		{"网关参数错误", "subrouter: Unsupported parameter: temperature", "text/plain", "X-Request-ID", "subrouter: Unsupported parameter: temperature", "", "", 400},
		{"纯文本", "Bad Gateway\n", "text/plain", "X-Request-ID", "Bad Gateway", "", "", 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: tc.status, Header: make(http.Header)}
			resp.Header.Set(tc.header, "req-20260101-abc")
			resp.Header.Set("Content-Type", tc.contentType)
			entry, raw := captureUpstreamDiagnostic(t, func() {
				logUpstreamError("/responses", resp, LLMConfig{}, []byte(tc.body))
			})
			require.Equal(t, "/responses", entry["endpoint"])
			require.EqualValues(t, tc.status, entry["http_status"])
			if tc.message != "" {
				require.Equal(t, tc.message, entry["upstream_message"])
			} else {
				require.NotContains(t, entry, "upstream_message")
			}
			require.Equal(t, "req-20260101-abc", entry["request_id"])
			for field, value := range map[string]string{"upstream_code": tc.code, "upstream_type": tc.typ} {
				if value == "" {
					require.NotContains(t, entry, field)
				} else {
					require.Equal(t, value, entry[field])
				}
			}
			require.NotContains(t, raw, "PRIVATE")
		})
	}
}

func TestModelFailuresWriteDiagnostics(t *testing.T) {
	for _, route := range []string{"/responses", "/models", "/images/generations", "image_download"} {
		t.Run(route, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Oneapi-Request-Id", "req-42")
				if route != "/responses" {
					w.WriteHeader(502)
				}
				io.WriteString(w, `{"status":"failed","error":{"type":"gateway_error","code":"no_channel","message":"分组暂无可用渠道"},"debug":"do-not-log"}`)
			}))
			defer server.Close()
			cfg := LLMConfig{BaseURL: server.URL, APIKey: "private-fixture-key", Model: "test"}
			entry, raw := captureUpstreamDiagnostic(t, func() {
				c := newLLMClient()
				var err error
				switch route {
				case "/responses":
					_, err = c.generateText(t.Context(), cfg, "private-system", "private-user")
				case "/models":
					_, err = c.listModels(t.Context(), cfg)
				case "/images/generations":
					_, err = c.generateImage(t.Context(), cfg, "private-prompt")
				case "image_download":
					_, err = c.downloadImage(t.Context(), server.URL+"/picture?signature=private-query", cfg, "private-prompt")
				}
				require.Error(t, err)
				require.NotContains(t, err.Error(), "do-not-log")
			})
			require.Equal(t, route, entry["endpoint"])
			require.Equal(t, "分组暂无可用渠道", entry["upstream_message"])
			require.Equal(t, "req-42", entry["request_id"])
			require.NotContains(t, raw, "private-")
			require.NotContains(t, raw, "do-not-log")
		})
	}
}

func TestLogUpstreamErrorOmitsUnsafeFields(t *testing.T) {
	const key, prompt, signed = "PRIVATE-config", "请勿泄露 PRIVATE-message 的原文", "https://user:PRIVATE@cdn.example/img?sign=PRIVATE"
	for _, tc := range []struct{ name, body, media string }{
		{"字段回显", `{"error":{"message":"rejected PRIVATE-message","code":"prefix-PRIVATE-config","type":"sk-PRIVATE"}}`, ""},
		{"下载地址", `{"error":"download failed: ` + signed + `"}`, ""},
		{"未知签名地址", `{"message":"failed at https://user:PRIVATE@other.example/?signature=PRIVATE"}`, ""},
		{"请求转储", `{"message":"invalid request: {\"prompt\":\"PRIVATE\"}"}`, ""},
		{"指令回显", `{"message":"instructions: PRIVATE"}`, ""},
		{"未知密钥", `{"error":"invalid Bearer PRIVATE"}`, ""},
		{"请求头", `{"error":"X-API-Key: PRIVATE"}`, ""},
		{"换行注入", `{"error":"failed\nforged entry: PRIVATE"}`, ""},
		{"长串", `{"error":"failed PRIVATE` + strings.Repeat("A", 60) + `"}`, ""},
		{"未知结构", `{"debug":{"error":"PRIVATE"}}`, ""},
		{"数组", `[{"error":"PRIVATE"}]`, ""},
		{"截断", `{"error":{"message":"failed PRIVATE"`, "text/plain"},
		{"超长正文", `{"message":"PRIVATE","debug":"` + strings.Repeat("x", maxDiagnosticBody) + `"}`, ""},
		{"超长纯文本", "Bad Gateway PRIVATE" + strings.Repeat(" x", 200), "text/plain"},
		{"未知纯文本", "PRIVATE unrelated output", "text/plain"},
		{"HTML", "<h1>Bad Gateway PRIVATE</h1>", "text/plain"},
		{"HTML类型", "Bad Gateway PRIVATE", "text/html; charset=utf-8"},
		{"错误JSON类型", "Bad Gateway PRIVATE", "application/json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: 502, Header: make(http.Header)}
			resp.Header.Set("Content-Type", tc.media)
			resp.Header.Set("X-Request-ID", key)
			entry, raw := captureUpstreamDiagnostic(t, func() {
				logUpstreamError(signed, resp, LLMConfig{APIKey: key}, []byte(tc.body), prompt, signed)
			})
			require.Equal(t, "unknown", entry["endpoint"])
			for _, field := range []string{"upstream_message", "upstream_code", "upstream_type", "request_id"} {
				require.NotContains(t, entry, field)
			}
			require.NotContains(t, raw, "PRIVATE")
		})
	}
}
