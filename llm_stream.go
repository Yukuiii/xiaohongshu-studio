package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
)

var errStreamInterrupted = errors.New("模型事件流在完成前中断，未采用部分稿件")

// 上游原始错误仅交给脱敏日志；Error 不向界面回显原文。
type streamFailure struct {
	message    string
	diagnostic []byte
}

func (e *streamFailure) Error() string { return e.message }

type outputItem struct {
	Type, Role, Phase, Status string
	Content                   []struct{ Type, Text string }
}

func (i outputItem) assistantText() bool {
	return i.Type == "message" && i.Role == "assistant" && i.Phase != "commentary"
}
func (i outputItem) text() (string, error) {
	if !i.assistantText() {
		return "", nil
	}
	if i.Status != "" && i.Status != "completed" {
		return "", errStreamInterrupted
	}
	var text strings.Builder
	for _, part := range i.Content {
		switch part.Type {
		case "output_text":
			text.WriteString(part.Text)
		case "refusal":
			return "", errors.New("模型拒绝生成这篇笔记")
		}
	}
	return text.String(), nil
}

type textStreamEvent struct {
	Type         string
	OutputIndex  int `json:"output_index"`
	ContentIndex int `json:"content_index"`
	Delta, Text  string
	Item         *outputItem
	Response     json.RawMessage
	Error        json.RawMessage
}

// 部分兼容网关只在 delta/done 事件里附上正文。按位置缓存，直到收到 completed 才可使用。
type streamedMessage struct {
	ignore bool
	parts  map[int]*strings.Builder
}
type textStream map[int]*streamedMessage

func (s textStream) consume(kind string, data []byte) (string, bool, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
		return "", false, errStreamInterrupted
	}
	var e textStreamEvent
	if json.Unmarshal(data, &e) != nil {
		return "", false, errors.New("Responses 流事件不是有效 JSON")
	}
	if e.Type == "" {
		e.Type = kind
	} else if kind != "" && kind != "message" && kind != e.Type {
		return "", false, errors.New("Responses 流事件类型不匹配")
	}
	if len(e.Error) != 0 && string(e.Error) != "null" {
		return "", false, &streamFailure{"模型流返回错误，详情请查看 studio.log", data}
	}
	switch e.Type {
	case "":
		return "", false, errors.New("Responses 流事件缺少类型")
	case "error", "response.failed", "response.incomplete", "response.cancelled":
		diagnostic := e.Response
		if len(diagnostic) == 0 {
			diagnostic = data
		}
		return "", false, &streamFailure{"模型流返回错误或未完成，详情请查看 studio.log", diagnostic}
	case "response.refusal.delta", "response.refusal.done":
		return "", false, errors.New("模型拒绝生成这篇笔记")
	case "response.completed":
		var final struct {
			modelOutcome
			Output []outputItem
		}
		if len(e.Response) == 0 || string(e.Response) == "null" || json.Unmarshal(e.Response, &final) != nil {
			return "", false, errors.New("Responses 完成事件缺少有效结果")
		}
		if err := final.checkOutcome(); err != nil {
			return "", false, &streamFailure{err.Error(), e.Response}
		}
		var result strings.Builder
		if len(final.Output) > 0 {
			// 完整快照优先，不能再次拼入已累计的 delta。
			for _, item := range final.Output {
				text, err := item.text()
				if err != nil {
					return "", false, err
				}
				result.WriteString(text)
			}
		} else {
			for _, i := range slices.Sorted(maps.Keys(s)) {
				msg := s[i]
				if !msg.ignore {
					for _, j := range slices.Sorted(maps.Keys(msg.parts)) {
						result.WriteString(msg.parts[j].String())
					}
				}
			}
		}
		if strings.TrimSpace(result.String()) == "" {
			return "", false, errors.New("Responses 完成事件没有正文")
		}
		return result.String(), true, nil
	case "response.output_item.added", "response.output_item.done", "response.output_text.delta", "response.output_text.done":
		// 以下索引只标识同一次请求的消息和内容块，不使用上游索引分配大切片。
	default:
		return "", false, nil
	}
	if e.OutputIndex < 0 || e.ContentIndex < 0 || e.OutputIndex >= 1024 || e.ContentIndex >= 1024 {
		return "", false, errors.New("Responses 消息或文本块索引超限")
	}
	msg := s[e.OutputIndex]
	if msg == nil {
		msg = &streamedMessage{parts: make(map[int]*strings.Builder)}
		s[e.OutputIndex] = msg
	}
	if e.Type == "response.output_item.added" || e.Type == "response.output_item.done" {
		if e.Item == nil {
			return "", false, errors.New("Responses 流缺少消息内容")
		}
		msg.ignore = !e.Item.assistantText()
		if e.Type == "response.output_item.done" && !msg.ignore {
			text, err := e.Item.text()
			if err != nil {
				return "", false, err
			}
			if len(e.Item.Content) > 0 {
				var part strings.Builder
				part.WriteString(text)
				msg.parts = map[int]*strings.Builder{0: &part}
			}
		}
	} else if !msg.ignore {
		part := msg.parts[e.ContentIndex]
		if part == nil {
			part = &strings.Builder{}
			msg.parts[e.ContentIndex] = part
		}
		if e.Type == "response.output_text.done" {
			part.Reset()
			part.WriteString(e.Text)
		} else {
			part.WriteString(e.Delta)
		}
	}
	return "", false, nil
}

// 按 SSE 空行分帧。总读取量有上限，注释心跳、不同网络分片均不影响正文。
func readTextStream(body io.Reader) (string, error) {
	limited := &io.LimitedReader{R: body, N: maxLLMResponseBytes + 1}
	r := bufio.NewReader(limited)
	stream := make(textStream)
	var data bytes.Buffer
	var kind string
	for {
		line, err := r.ReadString('\n')
		if limited.N == 0 {
			return "", errors.New("模型事件流超过 32MiB 上限")
		}
		if err != nil {
			return "", errStreamInterrupted
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" {
			if data.Len() > 0 {
				text, done, err := stream.consume(kind, data.Bytes())
				if err != nil || done {
					return text, err
				}
				data.Reset()
			}
			kind = ""
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			kind = value
		case "data":
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
}
