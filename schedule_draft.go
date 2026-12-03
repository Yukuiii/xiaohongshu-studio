package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yukuiii/xiaohongshu-studio/accounts"
	"github.com/Yukuiii/xiaohongshu-studio/pkg/xhsutil"
)

func scheduleContentLimit(publicationType string) int {
	if publicationType == "long_text" {
		return 10000
	}
	return 1000
}

// composeScheduleDraft 仅读取历史并生成文字；超长时也返回原稿，供正式执行保存快照。
func (s *AppServer) composeScheduleDraft(ctx context.Context, cfg LLMConfig, accountID, prompt, publicationType string, imageCount int) (composedDraft, error) {
	// 未选账号的试写不读取任何账号历史。
	var notes []accounts.PublishedNote
	if accountID != "" {
		var err error
		notes, err = s.accounts.store.RecentPublishedNotes(ctx, accountID)
		if err != nil {
			return composedDraft{}, fmt.Errorf("读取近期发布内容失败: %w", err)
		}
	}
	publicationName := "图文"
	if publicationType == "long_text" {
		publicationName = "长文"
	}
	limit := scheduleContentLimit(publicationType)
	system, err := renderPrompt(scheduleSystemTemplate, map[string]string{
		"publication_type": publicationName, "title_limit": "20", "content_limit": strconv.Itoa(limit), "image_count": strconv.Itoa(imageCount),
	})
	if err != nil {
		return composedDraft{}, err
	}
	encodedPrompt, _ := json.Marshal(prompt)
	history, err := json.Marshal(prepareRecentNotes(notes))
	if err != nil {
		return composedDraft{}, err
	}
	user, err := renderPrompt(scheduleUserTemplate, map[string]string{"prompt": string(encodedPrompt), "recent_notes": string(history)})
	if err != nil {
		return composedDraft{}, err
	}
	text, err := newLLMClient().generateText(ctx, cfg, system, user)
	if err != nil {
		return composedDraft{}, fmt.Errorf("生成笔记失败: %w", err)
	}
	draft, err := parseComposedDraft(text)
	if err != nil {
		return composedDraft{}, fmt.Errorf("生成笔记失败: %w", err)
	}
	if xhsutil.CalcTitleLength(draft.Title) > 20 {
		return draft, errors.New("生成的标题超过 20 字")
	}
	length := utf8.RuneCountInString(draft.Content)
	for _, tag := range draft.Tags {
		length += utf8.RuneCountInString(strings.TrimPrefix(tag, "#")) + 2
	}
	if length > limit {
		return draft, fmt.Errorf("生成的正文与话题超过 %d 字", limit)
	}
	return draft, nil
}

// generateScheduleImage 只生成指定位置的一张图片，不保存文件。
func generateScheduleImage(ctx context.Context, cfg LLMConfig, draft composedDraft, number, total int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prompt, err := renderPrompt(imagePromptTemplate, map[string]string{
		"title": draft.Title, "content": draft.Content, "image_prompt": draft.ImagePrompt,
		"number": strconv.Itoa(number), "total": strconv.Itoa(total),
	})
	if err != nil {
		return nil, err
	}
	data, err := newLLMClient().generateImage(ctx, cfg, prompt)
	if err != nil {
		return nil, fmt.Errorf("生成第 %d/%d 张配图失败: %w", number, total, err)
	}
	return data, nil
}
