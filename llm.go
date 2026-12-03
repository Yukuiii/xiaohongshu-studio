package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// 写稿和配图均使用流式 Responses，模型列表使用 /models。

// LLMConfig 一次模型调用所需的配置。
type LLMConfig struct {
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
}

// validate 校验必填项。needModel 为 false 时仅校验地址与 Key（如拉取模型列表）。
func (c LLMConfig) validate(needModel bool) error {
	if strings.TrimSpace(c.BaseURL) == "" {
		return errors.New("缺少接口地址 base_url")
	}
	if strings.TrimSpace(c.APIKey) == "" {
		return errors.New("缺少 api_key")
	}
	if needModel && strings.TrimSpace(c.Model) == "" {
		return errors.New("缺少模型名 model")
	}
	_, err := normalizeBaseURL(c.BaseURL)
	return err
}

// normalizeBaseURL 把用户填的地址规整为「不含端点后缀」的基础地址。
// 完整端点和历史设置中的 Chat 地址均归一为同一基础地址，不向旧端点发请求。
func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("接口地址为空")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return "", errors.New("接口地址必须是无账号、查询参数和片段的完整 http/https 地址")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	for _, suffix := range []string{"/responses", "/chat/completions", "/images/generations", "/models"} {
		if strings.HasSuffix(u.Path, suffix) {
			u.Path = strings.TrimSuffix(u.Path, suffix)
			break
		}
	}
	u.RawPath = ""
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

const (
	llmTextTimeout  = 180 * time.Second
	llmListTimeout  = 30 * time.Second
	llmImageTimeout = 300 * time.Second
	// maxLLMResponseBytes 模型响应的读取上限，防止异常服务把内存打爆。
	maxLLMResponseBytes = 32 << 20
)

type llmClient struct {
	client *http.Client
}

func newLLMClient() *llmClient {
	// 不设全局超时，由每次调用各自的 context 控制时长。
	return &llmClient{client: &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

// 某些网关会在 HTTP 200 响应中返回业务错误。
type modelOutcome struct {
	Error  json.RawMessage `json:"error"`
	Status string          `json:"status"`
}

func (o modelOutcome) checkOutcome() error {
	if len(o.Error) != 0 && string(o.Error) != "null" {
		return errors.New("模型接口返回错误，详情请查看 studio.log")
	}
	if o.Status != "" && o.Status != "completed" {
		return errors.New("模型响应未完成，详情请查看 studio.log")
	}
	return nil
}

type modelOperation string

const (
	textGeneration  modelOperation = "text_generation"
	imageGeneration modelOperation = "image_generation"
	modelList       modelOperation = "list_models"
)

func (op modelOperation) endpoint() string {
	switch op {
	case textGeneration, imageGeneration:
		return "/responses"
	case modelList:
		return "/models"
	}
	return ""
}

// requestModel 只接受固定端点，成功时由调用者关闭响应体。
func (c *llmClient) requestModel(ctx context.Context, method string, op modelOperation, accept string, cfg LLMConfig, payload any, sensitive ...string) (*http.Response, error) {
	base, err := normalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("序列化请求失败: %w", err)
		}
		body = bytes.NewReader(buf)
	}

	route := op.endpoint()
	if route == "" {
		return nil, errors.New("未知模型调用类型")
	}
	req, err := http.NewRequestWithContext(ctx, method, base+route, body)
	if err != nil {
		return nil, errors.New("无法构造模型请求")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, modelRequestError(ctx, "请求模型接口失败，请检查地址和网络")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		logModelHTTPFailure(op, resp, cfg, sensitive...)
		return nil, fmt.Errorf("模型接口返回 HTTP %d，详情请查看 studio.log", resp.StatusCode)
	}

	return resp, nil
}

func (c *llmClient) doJSON(ctx context.Context, method string, op modelOperation, cfg LLMConfig, payload any, out interface{ checkOutcome() error }, sensitive ...string) error {
	resp, err := c.requestModel(ctx, method, op, "application/json", cfg, payload, sensitive...)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxLLMResponseBytes+1))
	if err != nil {
		return modelRequestError(ctx, "读取模型响应失败")
	}
	if len(data) > maxLLMResponseBytes {
		return errors.New("模型响应超过 32MiB 上限")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("模型接口未返回有效 JSON")
	}
	if err := out.checkOutcome(); err != nil {
		logUpstreamError(op, resp, cfg, data, sensitive...)
		return err
	}
	return nil
}

func logModelHTTPFailure(op modelOperation, resp *http.Response, cfg LLMConfig, sensitive ...string) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDiagnosticBody+1))
	if err != nil || len(body) > maxDiagnosticBody {
		body = nil
	}
	logUpstreamError(op, resp, cfg, body, sensitive...)
}

// 不回显上游正文、URL 或网络错误，避免服务商将密钥带回响应。
func modelRequestError(ctx context.Context, message string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("模型请求已取消或超时: %w", err)
	}
	return errors.New(message)
}

// generateText 只请求流式 Responses，调用者拿到的是生成成功的完整稿件。
func (c *llmClient) generateText(ctx context.Context, cfg LLMConfig, system, user string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, llmTextTimeout)
	defer cancel()
	payload := map[string]any{
		"model": cfg.Model, "instructions": system,
		"input": []map[string]string{{"role": "user", "content": user}},
		"store": false, "stream": true,
	}
	text, err := c.streamResponse(ctx, cfg, textGeneration, payload, make(textStream), maxLLMResponseBytes, system, user)
	return string(text), err
}

func (c *llmClient) streamResponse(ctx context.Context, cfg LLMConfig, op modelOperation, payload any, output streamOutput, limit int64, sensitive ...string) ([]byte, error) {
	resp, err := c.requestModel(ctx, http.MethodPost, op, "text/event-stream", cfg, payload, sensitive...)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	media, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if !strings.EqualFold(strings.TrimSpace(media), "text/event-stream") {
		logModelHTTPFailure(op, resp, cfg, sensitive...)
		return nil, errors.New("Responses 接口未返回 SSE 事件流，详情请查看 studio.log")
	}
	result, err := readResponseStream(resp.Body, output, limit)
	if ctx.Err() != nil {
		return nil, modelRequestError(ctx, "读取模型事件流失败")
	}
	if err != nil {
		var failure *streamFailure
		var diagnostic []byte
		if errors.As(err, &failure) {
			diagnostic = failure.diagnostic
		} else {
			diagnostic, _ = json.Marshal(map[string]string{"message": err.Error()})
		}
		logUpstreamDiagnostic(op, resp, cfg, diagnostic, "application/json", sensitive...)
		return nil, err
	}
	return result, nil
}

// listModels 拉取可选模型列表，供设置页下拉。
func (c *llmClient) listModels(ctx context.Context, cfg LLMConfig) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, llmListTimeout)
	defer cancel()

	var out struct {
		modelOutcome
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, modelList, cfg, nil, &out); err != nil {
		return nil, err
	}
	models := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	if len(models) == 0 {
		return nil, errors.New("接口没有返回可用模型列表")
	}
	sort.Strings(models)
	return models, nil
}
