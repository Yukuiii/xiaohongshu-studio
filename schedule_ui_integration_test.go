//go:build integration

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 从真实内嵌界面试写、保存暂停计划，全程使用临时账号和本机模拟模型。
func TestDesktopPlanTrialThenSavePaused(t *testing.T) {
	manager := testAccountManager(t)
	account := manager.store.List()[0]
	_, err := manager.store.Rename(account.ID, "晚餐手记")
	require.NoError(t, err)
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Errorf("长文试写不应调用 %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		draft, _ := json.Marshal(composedDraft{Title: "一个人的番茄晚餐", Content: "水开时切番茄，锅热后先炒出汁。加一小碗水，放入面条和鸡蛋。\n\n端上桌时撒一点葱花。一个人的晚餐也可以吃得认真。", Tags: []string{"独居晚餐", "十分钟食谱"}})
		writeTextFixture(w, string(draft))
	}))
	defer model.Close()
	s := NewAccountAppServer(manager, "")
	s.settings = &settingsStore{data: modelSettings{Initialized: true, Text: LLMConfig{BaseURL: model.URL, Model: "fixture", APIKey: "fixture"}}}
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
	page.MustElement("#schedule-publication-type").MustClick()
	page.MustElementR("[role=option]", "原生文字排版").MustClick()
	page.MustElementR("button", "^试写一篇$").MustClick()
	page.MustElementR(".schedule-trial .note-preview h3", "^一个人的番茄晚餐$")
	require.EqualValues(t, 1, calls.Load())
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
	page.MustElement("button[data-page=workspace]").MustClick()
	page.MustElementR("dt", "启用中的计划")
	require.Contains(t, page.MustElement(".overview-totals").MustText(), "0")
}
