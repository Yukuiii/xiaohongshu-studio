package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// generateImage 使用独立的生图配置，要求 Responses 调用一次图像工具，不走其他端点重试。
func (c *llmClient) generateImage(ctx context.Context, cfg LLMConfig, prompt string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, llmImageTimeout)
	defer cancel()
	const instructions = "Use the image generation tool once to create the requested illustration."
	tool := map[string]string{"type": "image_generation"}
	payload := map[string]any{
		"model": cfg.Model, "instructions": instructions, "stream": true, "store": false,
		"input": []map[string]any{{"role": "user", "content": []map[string]string{{"type": "input_text", "text": prompt}}}},
		"tools": []map[string]string{tool}, "tool_choice": tool,
	}
	return c.streamResponse(ctx, cfg, imageGeneration, payload, &imageStream{}, maxImageStreamBytes, instructions, prompt)
}

type imageStream struct {
	id     string
	index  int
	result json.RawMessage
}

func (s *imageStream) update(e *responseEvent) error {
	// partial_image、工具进度和普通文字均不是最终配图。
	if e.Type != "response.output_item.done" || e.Item == nil || e.Item.Type != "image_generation_call" {
		return nil
	}
	if e.Item.Status != "" && e.Item.Status != "completed" {
		return errors.New("生图工具未完成")
	}
	if len(s.result) == 0 && hasImageResult(e.Item.Result) {
		s.id, s.index, s.result = e.Item.ID, e.OutputIndex, e.Item.Result
	}
	return nil
}

func hasImageResult(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null" && string(raw) != `""`
}

func (s *imageStream) finish(items []outputItem) ([]byte, error) {
	// 完成快照优先。有的网关只在 item.done 返回图片，随后完成事件不重复携带 Base64。
	foundTool := false
	for index, item := range items {
		if item.Type != "image_generation_call" {
			continue
		}
		foundTool = true
		if item.Status != "" && item.Status != "completed" {
			return nil, errors.New("生图工具未完成")
		}
		if hasImageResult(item.Result) {
			return decodeImageResult(item.Result)
		}
		// 同时有 ID 时必须一致；网关省略 ID 时按输出位置关联。
		sameItem := index == s.index
		if s.id != "" && item.ID != "" {
			sameItem = s.id == item.ID
		}
		if sameItem && hasImageResult(s.result) {
			return decodeImageResult(s.result)
		}
	}
	if !foundTool && hasImageResult(s.result) {
		return decodeImageResult(s.result)
	}
	return nil, errors.New("Responses 未返回 image_generation 工具的最终图片，请确认所选渠道和模型支持工具生图")
}

func decodeImageResult(raw json.RawMessage) ([]byte, error) {
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err != nil {
		return nil, errors.New("生图工具返回的 result 不是 Base64 图片")
	}
	var mime string
	if strings.HasPrefix(encoded, "data:") {
		header, body, ok := strings.Cut(encoded, ",")
		if !ok || !strings.HasSuffix(header, ";base64") {
			return nil, errors.New("生图工具返回的图片数据格式无效")
		}
		mime = strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
		encoded = body
		if mime == "" {
			return nil, errors.New("生图工具返回的图片类型为空")
		}
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(maxImageBytes) {
		return nil, errors.New("生成图片超过 10MiB 上限")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("生图工具返回的图片 Base64 无效")
	}
	if _, err = imageExtension(data); err != nil {
		return nil, err
	}
	if mime != "" && mime != http.DetectContentType(data) {
		return nil, errors.New("生成图片的类型与实际内容不符")
	}
	return data, nil
}
