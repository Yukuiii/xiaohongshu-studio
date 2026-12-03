package main

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Yukuiii/xiaohongshu-studio/accounts"
)

//go:embed prompt/schedule-system.md
var scheduleSystemTemplate string

//go:embed prompt/schedule-user.md
var scheduleUserTemplate string

//go:embed prompt/image.md
var imagePromptTemplate string

var promptVariable = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// renderPrompt 只替换模板变量，不再次解释资料中出现的双花括号。
func renderPrompt(template string, values map[string]string) (string, error) {
	var missing string
	result := promptVariable.ReplaceAllStringFunc(template, func(match string) string {
		key := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}"))
		value, ok := values[key]
		if !ok {
			missing = key
		}
		return value
	})
	if missing != "" {
		return "", fmt.Errorf("提示词模板缺少变量: %s", missing)
	}
	return result, nil
}

type recentPromptNote struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
}

func prepareRecentNotes(notes []accounts.PublishedNote) []recentPromptNote {
	count := len(notes)
	if count > 5 {
		count = 5
	}
	prepared := make([]recentPromptNote, count)
	for i, note := range notes[:count] {
		title, titleTruncated := truncateRecentNoteText(note.Title, 80, false)
		content, contentTruncated := truncateRecentNoteText(note.Content, 1200, true)
		prepared[i] = recentPromptNote{Title: title, Content: content, Truncated: titleTruncated || contentTruncated}
	}
	return prepared
}

// truncateRecentNoteText 按字符截断；正文给省略标记留出预算并保留结尾。
func truncateRecentNoteText(text string, limit int, keepTail bool) (string, bool) {
	const marker = "\n……（省略）……\n"
	headBudget, tailBudget := limit, 0
	if keepTail {
		available := limit - utf8.RuneCountInString(marker)
		headBudget = available * 3 / 4
		tailBudget = available - headBudget
	}
	headEnd, count, truncated := len(text), 0, false
	for index := range text {
		if count == headBudget {
			headEnd = index
		}
		if count == limit {
			truncated = true
			break
		}
		count++
	}
	if !truncated {
		return text, false
	}
	if !keepTail {
		return text[:headEnd], true
	}
	tailStart := len(text)
	for range tailBudget {
		_, size := utf8.DecodeLastRuneInString(text[:tailStart])
		tailStart -= size
	}
	return text[:headEnd] + marker + text[tailStart:], true
}
