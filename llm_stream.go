package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

var errStreamInterrupted = errors.New("模型事件流在完成前中断，未采用部分结果")

// 上游原始错误仅交给脱敏日志；Error 不向界面回显原文。
type streamFailure struct {
	message    string
	diagnostic []byte
}

func (e *streamFailure) Error() string { return e.message }

type outputItem struct {
	Type, Role, Phase, Status, ID string
	Result                        json.RawMessage `json:"result"`
	Content                       []struct{ Type, Text string }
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

type responseEvent struct {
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

type streamOutput interface {
	update(*responseEvent) error
	finish([]outputItem) ([]byte, error)
}

func consumeResponseEvent(output streamOutput, kind string, data []byte) ([]byte, bool, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
		return nil, false, errStreamInterrupted
	}
	var e responseEvent
	if json.Unmarshal(data, &e) != nil {
		return nil, false, errors.New("Responses 流事件不是有效 JSON")
	}
	if e.Type == "" {
		e.Type = kind
	} else if kind != "" && kind != "message" && kind != e.Type {
		return nil, false, errors.New("Responses 流事件类型不匹配")
	}
	if len(e.Error) != 0 && string(e.Error) != "null" {
		return nil, false, &streamFailure{"模型流返回错误，详情请查看 studio.log", data}
	}
	switch e.Type {
	case "":
		return nil, false, errors.New("Responses 流事件缺少类型")
	case "error", "response.failed", "response.incomplete", "response.cancelled":
		diagnostic := e.Response
		if len(diagnostic) == 0 {
			diagnostic = data
		}
		return nil, false, &streamFailure{"模型流返回错误或未完成，详情请查看 studio.log", diagnostic}
	case "response.refusal.delta", "response.refusal.done":
		return nil, false, errors.New("模型拒绝生成内容")
	case "response.completed":
		var final struct {
			modelOutcome
			Output []outputItem
		}
		if len(e.Response) == 0 || string(e.Response) == "null" || json.Unmarshal(e.Response, &final) != nil {
			return nil, false, errors.New("Responses 完成事件缺少有效结果")
		}
		if err := final.checkOutcome(); err != nil {
			return nil, false, &streamFailure{err.Error(), e.Response}
		}
		result, err := output.finish(final.Output)
		return result, true, err
	default:
		return nil, false, output.update(&e)
	}
}

func (s textStream) finish(items []outputItem) ([]byte, error) {
	var result strings.Builder
	if len(items) > 0 {
		// 完整快照优先，不能再次拼入已累计的 delta。
		for _, item := range items {
			text, err := item.text()
			if err != nil {
				return nil, err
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
		return nil, errors.New("Responses 完成事件没有正文")
	}
	return []byte(result.String()), nil
}

func (s textStream) update(e *responseEvent) error {
	switch e.Type {
	case "response.output_item.added", "response.output_item.done", "response.output_text.delta", "response.output_text.done":
	default:
		return nil
	}
	if e.OutputIndex < 0 || e.ContentIndex < 0 || e.OutputIndex >= 1024 || e.ContentIndex >= 1024 {
		return errors.New("Responses 消息或文本块索引超限")
	}
	msg := s[e.OutputIndex]
	if msg == nil {
		msg = &streamedMessage{parts: make(map[int]*strings.Builder)}
		s[e.OutputIndex] = msg
	}
	if e.Type == "response.output_item.added" || e.Type == "response.output_item.done" {
		if e.Item == nil {
			return errors.New("Responses 流缺少消息内容")
		}
		msg.ignore = !e.Item.assistantText()
		if e.Type == "response.output_item.done" && !msg.ignore {
			text, err := e.Item.text()
			if err != nil {
				return err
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
	return nil
}

// 图像结果可能重复出现在 item.done、completed 及预览帧中，因此流的总预算高于单帧。
const maxImageStreamBytes = 96 << 20

// 空行分帧；单行、累计帧和整个流均有上限。
func readResponseStream(body io.Reader, output streamOutput, streamLimit int64) ([]byte, error) {
	limited := &io.LimitedReader{R: body, N: streamLimit + 1}
	scan := bufio.NewScanner(limited)
	scan.Buffer(make([]byte, 4096), maxLLMResponseBytes)
	var data bytes.Buffer
	var kind string
	for scan.Scan() {
		if limited.N == 0 {
			return nil, fmt.Errorf("模型事件流超过 %dMiB 上限", streamLimit>>20)
		}
		line := scan.Bytes()
		if len(line) == 0 {
			if data.Len() > 0 {
				result, done, err := consumeResponseEvent(output, kind, data.Bytes())
				if err != nil || done {
					return result, err
				}
				data.Reset()
			}
			kind = ""
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(field) {
		case "event":
			kind = string(value)
		case "data":
			if data.Len()+len(value)+1 > maxLLMResponseBytes {
				return nil, errors.New("模型事件帧超过 32MiB 上限")
			}
			data.Write(value)
			data.WriteByte('\n')
		}
	}
	if errors.Is(scan.Err(), bufio.ErrTooLong) {
		return nil, errors.New("模型事件行超过 32MiB 上限")
	}
	if limited.N == 0 {
		return nil, fmt.Errorf("模型事件流超过 %dMiB 上限", streamLimit>>20)
	}
	return nil, errStreamInterrupted
}
