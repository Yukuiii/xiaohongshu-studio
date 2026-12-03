//go:build integration

package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"
	"github.com/stretchr/testify/require"
)

func TestDesktopScheduleAccountLabelHitArea(t *testing.T) {
	app := NewAccountAppServer(testAccountManager(t), "")
	app.settings = &settingsStore{}
	server := httptest.NewServer(setupRoutes(app))
	defer server.Close()
	_, page := newLoginSessionFixture(t)
	page = page.Timeout(15 * time.Second)
	page.MustSetViewport(1280, 840, 1, false).MustNavigate(server.URL).MustWaitLoad()
	page.MustElementR("button", "^创建第一个计划$").MustClick()
	label := page.MustElement(`label[for="schedule-account"]`)
	trigger := page.MustElement("#schedule-account")
	require.NoError(t, label.ScrollIntoView())
	row, control := label.MustShape().Box(), trigger.MustShape().Box()
	// 沿用标签的高度，点击与下拉框右边缘对齐的空白处。
	require.NoError(t, page.Mouse.MoveTo(proto.Point{X: control.X + control.Width - 16, Y: row.Y + row.Height/2}))
	require.NoError(t, page.Mouse.Click(proto.InputMouseButtonLeft, 1))
	require.Equal(t, "false", *trigger.MustAttribute("aria-expanded"), "点击标签右侧空白不应展开下拉框")
	label.MustClick()
	require.Equal(t, "true", *trigger.MustAttribute("aria-expanded"), "标签文字仍能激活下拉框")
	trigger.MustClick()
	require.Equal(t, "false", *trigger.MustAttribute("aria-expanded"))
	trigger.MustClick()
	require.Equal(t, "true", *trigger.MustAttribute("aria-expanded"))
}

// 从真实内嵌界面试写、保存暂停计划，全程使用临时账号和本机模拟模型。
func TestDesktopPlanTrialThenSavePaused(t *testing.T) {
	for _, kind := range []string{"image", "long_text"} {
		t.Run(kind, func(t *testing.T) { testDesktopPlanTrial(t, kind) })
	}
}

func testDesktopPlanTrial(t *testing.T, kind string) {
	manager := testAccountManager(t)
	account := manager.store.List()[0]
	_, err := manager.store.Rename(account.ID, "晚餐手记")
	require.NoError(t, err)
	var calls, imageCalls atomic.Int32
	covers := []string{base64.StdEncoding.EncodeToString(testPNG(t)), base64.StdEncoding.EncodeToString(testPNGWidth(t, 3))}
	model := httptest.NewServer(scheduledModelHandler(t, func(w http.ResponseWriter, req scheduledModelRequest) {
		if req.Image {
			i := int(imageCalls.Add(1)) - 1
			if i >= len(covers) {
				t.Error("试写重复生成配图")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeScheduledImageFixture(w, covers[i])
			return
		}
		calls.Add(1)
		draft, _ := json.Marshal(composedDraft{Title: "一个人的番茄晚餐", Content: "水开时切番茄，锅热后先炒出汁。加一小碗水，放入面条和鸡蛋。\n\n端上桌时撒一点葱花。一个人的晚餐也可以吃得认真。", Tags: []string{"独居晚餐", "十分钟食谱"}})
		writeTextFixture(w, string(draft))
	}))
	defer model.Close()
	s := NewAccountAppServer(manager, "")
	cfg := LLMConfig{BaseURL: model.URL, Model: "fixture", APIKey: "fixture"}
	s.settings = &settingsStore{data: modelSettings{Initialized: true, Text: cfg, Image: cfg}}
	server := httptest.NewServer(setupRoutes(s))
	defer server.Close()
	_, page := newLoginSessionFixture(t)
	page = page.Timeout(30 * time.Second)
	page.MustSetViewport(1400, 950, 1, false).MustNavigate(server.URL).MustWaitLoad()
	page.MustElementR("button", "^创建第一个计划$").MustClick()
	require.Equal(t, "你的下一篇好笔记", page.MustElement(".schedule-trial .phone h3").MustText())
	require.Contains(t, page.MustElement(".schedule-trial .preview-placeholder").MustText(), "试写后，这里会显示笔记封面")
	require.Zero(t, calls.Load(), "占位预览不调用模型")
	page.MustElement("#schedule-prompt").MustInput("每次分享一道适合独居上班族的晚餐，步骤清楚，语气像朋友聊天。")
	require.Empty(t, page.MustElements("input#schedule-timezone"))
	var count int
	if kind == "long_text" {
		page.MustElement("#schedule-publication-type").MustClick()
		page.MustElementR("[role=option]", "原生文字排版").MustClick()
		require.Empty(t, page.MustElements("#schedule-image-count"))
	} else {
		count = 2
		page.MustElement("#schedule-image-count").MustClick()
		page.MustElementR("[role=option]", "^2 张$").MustClick()
	}
	page.MustElementR("button", "^试写一篇$").MustClick()
	page.MustElementR(".schedule-trial .note-preview h3", "^一个人的番茄晚餐$")
	require.EqualValues(t, 1, calls.Load())
	if kind == "image" {
		cover := page.MustElement(`.schedule-trial img[alt="试写配图 1"]`).MustWaitLoad()
		require.Equal(t, 2, cover.MustProperty("naturalWidth").Int())
		page.MustElement(`button[aria-label="预览下一张配图"]`).MustClick()
		next := page.MustElement(`.schedule-trial img[alt="试写配图 2"]`).MustWaitLoad()
		require.Equal(t, 3, next.MustProperty("naturalWidth").Int())
		require.EqualValues(t, count, imageCalls.Load())
	} else {
		require.Zero(t, imageCalls.Load())
		require.Empty(t, page.MustElements(".schedule-trial .note-preview img"))
	}
	require.Empty(t, page.MustElements(".note-preview textarea, .note-preview input"))
	overview, err := manager.store.Overview(t.Context(), time.Now(), 1, 10)
	require.NoError(t, err)
	require.Zero(t, overview.Total)
	require.Zero(t, overview.Plans)
	page.MustElementR("button", "^保存为暂停$").MustClick()
	page.MustElementR(".schedule-item .schedule-status", "已暂停")
	require.EqualValues(t, 1, calls.Load(), "保存不会再次调用模型")
	jobs, err := manager.store.ListScheduledJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.False(t, jobs[0].Enabled)
	require.Nil(t, jobs[0].NextRunAt)
	require.NotEmpty(t, jobs[0].Prompt)
	require.Equal(t, count, jobs[0].ImageCount)
	require.Equal(t, page.MustEval(`() => Intl.DateTimeFormat().resolvedOptions().timeZone`).Str(), jobs[0].Timezone)
	page.MustElement("button[data-page=workspace]").MustClick()
	page.MustElementR("dt", "启用中的计划")
	require.Contains(t, page.MustElement(".overview-totals").MustText(), "0")
}
