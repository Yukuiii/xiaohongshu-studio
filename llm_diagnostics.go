package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sirupsen/logrus"
)

const maxDiagnosticBody = 32 << 10

var (
	diagnosticID        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,79}$`)
	diagnosticLongToken = regexp.MustCompile(`[A-Za-z0-9_./+~-]{48,}`)
	diagnosticPrivate   = regexp.MustCompile(`(?i)://|%[\da-f]{2}|\bbearer\b|\bsk[-_]|\beyJ[A-Za-z0-9_-]+\.|` +
		`\b(?:[\w]+-[\w-]+|api[ _-]?key(?: provided)?|authorization|cookie|token|password|secret|signature)\s*[:=]|` +
		`\b(?:request (?:body|payload)|headers?|prompt|instructions?|input|payload|debug|traceback|curl)\b|\b(?:body|request)\s*:|请求体|请求头|提示词`)
	diagnosticPlainError = regexp.MustCompile(`(?i)\b(error|failed|failure|invalid|unsupported|unavailable|unauthorized|forbidden|denied|exceeded|timeout|timed out|bad gateway|bad request|not found|too many requests)\b|错误|失败|不可用|超时|不足|无可用`)
)

func logUpstreamError(route string, resp *http.Response, cfg LLMConfig, body []byte, sensitive ...string) {
	media := ""
	if resp != nil {
		media = resp.Header.Get("Content-Type")
	}
	logUpstreamDiagnostic(route, resp, cfg, body, media, sensitive...)
}

// SSE 的诊断来自事件中的 JSON，而非整个 HTTP 响应体。
func logUpstreamDiagnostic(route string, resp *http.Response, cfg LLMConfig, body []byte, media string, sensitive ...string) {
	// 只记录调用点标识，不记录实际请求地址。
	switch route {
	case "/responses", "/models", "/images/generations", "image_download":
	default:
		route = "unknown"
	}
	fields := logrus.Fields{"endpoint": route}
	secrets := append([]string{cfg.APIKey}, sensitive...)
	if resp != nil {
		fields["http_status"] = resp.StatusCode
		for _, name := range []string{"X-Request-Id", "X-Oneapi-Request-Id", "X-New-Api-Request-Id", "Request-Id"} {
			if id := diagnosticValue(resp.Header.Get(name), true, secrets); id != "" {
				fields["request_id"] = id
				break
			}
		}
		msg, code, typ := upstreamDiagnosticFields(body, media)
		for key, value := range map[string]string{"upstream_message": msg, "upstream_code": code, "upstream_type": typ} {
			if value = diagnosticValue(value, key != "upstream_message", secrets); value != "" {
				fields[key] = value
			}
		}
	}
	logrus.WithFields(fields).Warn("模型上游请求失败")
}

func upstreamDiagnosticFields(body []byte, contentType string) (message, code, typ string) {
	// 不截取长正文，避免把截断的 JSON 或调试信息误判为纯文本错误。
	if len(body) > maxDiagnosticBody || !utf8.Valid(body) {
		return
	}
	media, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	media = strings.TrimSpace(media)
	plain := media == "" || media == "text/plain"
	if !plain && media != "application/json" && !strings.HasSuffix(media, "+json") {
		return
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return
	}
	if body[0] != '{' {
		if plain && len(body) <= 256 && !json.Valid(body) && diagnosticPlainError.Match(body) {
			message = string(body)
		}
		return
	}
	var envelope struct {
		Error      json.RawMessage `json:"error"`
		Message    string          `json:"message"`
		Status     string          `json:"status"`
		Type       string          `json:"type"`
		Code       string          `json:"code"`
		Incomplete struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return
	}
	if len(envelope.Error) == 0 || string(envelope.Error) == "null" {
		if envelope.Type == "error" {
			return envelope.Message, envelope.Code, envelope.Type
		}
		return envelope.Message, envelope.Incomplete.Reason, envelope.Status
	}
	if envelope.Error[0] == '"' {
		_ = json.Unmarshal(envelope.Error, &message)
		return
	}
	var detail struct {
		Message string          `json:"message"`
		Code    json.RawMessage `json:"code"`
		Type    string          `json:"type"`
	}
	if json.Unmarshal(envelope.Error, &detail) != nil {
		return
	}
	if len(detail.Code) != 0 && detail.Code[0] >= '0' && detail.Code[0] <= '9' {
		code = string(detail.Code)
	} else {
		_ = json.Unmarshal(detail.Code, &code)
	}
	return detail.Message, code, detail.Type
}

// 对所有上游字段使用同一出口。有反射或注入迹象时舍弃整个字段，不尝试截断或局部打码。
func diagnosticValue(value string, id bool, secrets []string) string {
	if len(value) > 768 || !utf8.ValidString(value) || strings.ContainsAny(value, "{}[]<>\\\"`?=&@") ||
		strings.IndexFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return ""
	}
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > 256 || diagnosticPrivate.MatchString(value) ||
		(id && !diagnosticID.MatchString(value)) || (!id && diagnosticLongToken.MatchString(value)) {
		return ""
	}
	runes := []rune(value)
	for _, raw := range secrets {
		// 无法在有限开销内排除反射时，不输出上游字段。
		if len(raw) > 64<<10 {
			return ""
		}
		secret := strings.TrimSpace(raw)
		if secret == "" {
			continue
		}
		if strings.Contains(value, secret) || strings.Contains(secret, value) {
			return ""
		}
		// 提示词可能只被上游回显一部分；按短片段比对，不把原文写入日志。
		for i := 0; i+8 <= len(runes); i += 4 {
			if strings.Contains(secret, string(runes[i:i+8])) {
				return ""
			}
		}
	}
	return value
}
