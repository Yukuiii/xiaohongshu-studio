package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestResponsesImageFinalResult(t *testing.T) {
	png := testPNG(t)
	b64 := base64.StdEncoding.EncodeToString(png)
	item := func(id, status, value string) string {
		return fmt.Sprintf(`{"type":"image_generation_call","id":%q,"status":%q,"result":%q}`, id, status, value)
	}
	done := func(s string) string { return frame(`{"type":"response.output_item.done","item":` + s + `}`) }
	complete := func(s string) string {
		return frame(`{"type":"response.completed","response":{"status":"completed","output":[` + s + `]}}`)
	}
	good := item("ig-1", "completed", b64)
	partial := frame(fmt.Sprintf(`{"type":"response.image_generation_call.partial_image","partial_image_b64":%q}`, b64))
	onlyText := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"图片已生成"}]}`
	for _, tc := range []struct {
		name, sse string
		ok        bool
	}{
		{"完成快照携带图片", complete(good), true},
		{"只在item完成时携带图片", done(good) + complete(""), true},
		{"相同工具项完成不重复携图", done(good) + complete(item("ig-1", "completed", "")), true},
		{"完成回执省略ID时按相同位置关联", done(good) + complete(item("", "completed", "")), true},
		{"无ID且位置不同不串图", done(good) + complete(onlyText+","+item("", "completed", "")), false},
		{"完整快照优先于之前结果", done(item("ig-1", "completed", "invalid")) + complete(good), true},
		{"忽略预览帧取最终图", partial + complete(good), true},
		{"接受图片dataURL", complete(item("ig-1", "completed", "data:image/png;base64,"+b64)), true},
		{"不使用预览图", partial + complete(""), false},
		{"不使用纯文本回复", complete(onlyText), false},
		{"只有工具进度不算完成", frame(`{"type":"response.image_generation_call.completed","item_id":"ig-1"}`) + complete(""), false},
		{"缺少整体完成事件", done(good) + frame("[DONE]"), false},
		{"中断不提交图片", done(good), false},
		{"上游失败丢弃已收图片", done(good) + frame(`{"type":"response.failed","response":{"error":{"message":"tool failed"}}}`), false},
		{"完成回执里的工具仍失败", done(good) + complete(item("ig-1", "failed", b64)), false},
		{"不同工具项不能串图", done(good) + complete(item("ig-2", "completed", "")), false},
		{"不使用正文伪造的结果", complete(fmt.Sprintf(`{"type":"message","role":"assistant","result":%q}`, b64)), false},
		{"不下载模型返回的地址", complete(item("ig-1", "completed", "https://example.invalid/signed")), false},
		{"无效编码", complete(item("ig-1", "completed", "!!!")), false},
		{"非图片内容", complete(item("ig-1", "completed", "YQ==")), false},
		{"拒绝错误MIME", complete(item("ig-1", "completed", "data:image/jpeg;base64,"+b64)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := readResponseStream(strings.NewReader(tc.sse), &imageStream{}, maxImageStreamBytes)
			if tc.ok {
				require.NoError(t, err)
				require.Equal(t, png, data)
			} else {
				require.Error(t, err)
				require.Empty(t, data)
			}
		})
	}
}

func TestResponsesImageSizeLimit(t *testing.T) {
	for _, size := range []int{maxImageBytes + 1, maxImageBytes + 4} {
		// 同一 Base64 长度最多相差两个解码字节，编码前后均需检查大小。
		raw, _ := json.Marshal(base64.StdEncoding.EncodeToString(make([]byte, size)))
		data, err := decodeImageResult(raw)
		require.Empty(t, data)
		require.ErrorContains(t, err, "10MiB")
	}
}

func TestResponsesImageCancellation(t *testing.T) {
	ready, stopped := make(chan struct{}), make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, frame(`{"type":"response.image_generation_call.in_progress"}`))
		w.(http.Flusher).Flush()
		close(ready)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(3 * time.Second):
			t.Error("取消试写未中断上游配图请求")
		}
	}))
	defer model.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := newLLMClient().generateImage(ctx, LLMConfig{BaseURL: model.URL, Model: "fixture", APIKey: "test-key"}, "测试配图")
		result <- err
	}()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("未开始配图")
	}
	cancel()
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("配图请求未取消")
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("上游读取未停止")
	}
}
