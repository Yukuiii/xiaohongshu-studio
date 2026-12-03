package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const maxAIRequestBytes = 1 << 20

type composedDraft struct {
	Title       string   `json:"title"`
	Content     string   `json:"content"`
	Tags        []string `json:"tags"`
	ImagePrompt string   `json:"image_prompt"`
}

func bindAIRequest(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAIRequestBytes)
	decoder := json.NewDecoder(c.Request.Body)
	if err := decoder.Decode(dst); err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "请求格式不正确或超过 1MiB 上限", nil)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "请求只能包含一个 JSON 对象", nil)
		return false
	}
	return true
}

func validateAIConfig(c *gin.Context, cfg LLMConfig, needModel bool) bool {
	if err := cfg.validate(needModel); err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_CONFIG", err.Error(), nil)
		return false
	}
	return true
}

func (s *AppServer) resolveAIConfig(c *gin.Context, cfg *LLMConfig, kind string, needModel bool) bool {
	resolved, err := s.resolveLLMConfig(kind, *cfg)
	if err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_KIND", err.Error(), nil)
		return false
	}
	*cfg = resolved
	return validateAIConfig(c, resolved, needModel)
}

func respondAIError(c *gin.Context, err error) {
	status := http.StatusBadGateway
	if c.Request.Context().Err() != nil {
		status = http.StatusRequestTimeout
	}
	respondError(c, status, "AI_REQUEST_FAILED", err.Error(), nil)
}

func (s *AppServer) aiModelsHandler(c *gin.Context) {
	var req struct {
		Config LLMConfig `json:"config"`
		Kind   string    `json:"kind"`
	}
	if !bindAIRequest(c, &req) || !s.resolveAIConfig(c, &req.Config, req.Kind, false) {
		return
	}
	models, err := newLLMClient().listModels(c.Request.Context(), req.Config)
	if err != nil {
		respondAIError(c, err)
		return
	}
	respondSuccess(c, gin.H{"models": models}, "模型列表已读取")
}

func parseComposedDraft(text string) (composedDraft, error) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") {
		line := strings.IndexByte(text, '\n')
		if line < 0 || !strings.HasSuffix(text, "```") {
			return composedDraft{}, errors.New("模型草稿的 JSON 围栏不完整")
		}
		language := strings.TrimSpace(text[3:line])
		if language != "" && !strings.EqualFold(language, "json") {
			return composedDraft{}, errors.New("模型草稿不是 JSON")
		}
		text = strings.TrimSpace(text[line+1 : len(text)-3])
	}
	var draft composedDraft
	if err := json.Unmarshal([]byte(text), &draft); err != nil || strings.TrimSpace(draft.Title) == "" || strings.TrimSpace(draft.Content) == "" {
		return composedDraft{}, errors.New("模型草稿格式错误，需要有效的标题、正文和标签字段")
	}
	if draft.Tags == nil {
		draft.Tags = []string{}
	}
	return draft, nil
}
