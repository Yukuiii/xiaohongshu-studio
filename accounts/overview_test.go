package accounts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOverviewCombinesRunsAndLegacyTasksWithoutDoubleCounting(t *testing.T) {
	s, a := scheduleTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	job, err := s.CreateScheduledJob(ctx, scheduleTestInput(a.ID), now)
	require.NoError(t, err)
	runs, err := s.ClaimDueScheduleRuns(ctx, now.Add(time.Minute))
	require.NoError(t, err)
	require.Len(t, runs, 1)
	next := func(key string) PublishTask {
		t.Helper()
		p, err := s.LoadProtection(a.ID)
		require.NoError(t, err)
		task, err := s.EnqueuePublishTask(ctx, publishTaskInput(a.ID, key), p.Revision)
		require.NoError(t, err)
		_, err = s.StartPublishTask(ctx, task.ID)
		require.NoError(t, err)
		_, err = s.FinishPublishTask(ctx, task.ID, TaskOutcome{Status: TaskSucceeded})
		require.NoError(t, err)
		return task
	}
	linked := next("schedule-run-" + runs[0].ID)
	// 调度器还未关联提交结果时，也不能出现一条额外的手动发布。
	overview, err := s.Overview(ctx, now.Add(time.Hour), 1, 10)
	require.NoError(t, err)
	require.Equal(t, 1, overview.Total)
	require.Equal(t, "run", overview.Records[0].Kind)
	require.NoError(t, s.UpdateScheduleRun(ctx, runs[0].ID, ScheduleRunProgress{Stage: "publishing", PublishTaskID: linked.ID, Title: "计划笔记", Content: "记录正文"}))
	require.NoError(t, s.FinishScheduleRun(ctx, runs[0].ID, "succeeded", ""))
	manual := next("legacy-request")
	_, err = s.db.Exec(`UPDATE publish_tasks SET finished_at=? WHERE id=?`, now.Add(-8*24*time.Hour).UnixMilli(), manual.ID)
	require.NoError(t, err)
	overview, err = s.Overview(ctx, now.Add(time.Hour), 1, 1)
	require.NoError(t, err)
	require.Equal(t, 2, overview.Total)
	require.Equal(t, 1, overview.LastWeek)
	require.Equal(t, 1, overview.Enabled)
	require.Len(t, overview.Upcoming, 1)
	require.Len(t, overview.Records, 1)
	second, err := s.Overview(ctx, now.Add(time.Hour), 2, 1)
	require.NoError(t, err)
	require.Len(t, second.Records, 1)
	require.NotEqual(t, overview.Records[0].ID, second.Records[0].ID)
	require.NoError(t, s.DeleteScheduledJob(ctx, job.ID))
	overview, err = s.Overview(ctx, now.Add(time.Hour), 1, 10)
	require.NoError(t, err)
	require.Zero(t, overview.Plans)
	require.Empty(t, overview.Upcoming)
	require.Equal(t, 2, overview.Total)
	detail, err := s.ScheduleRunByID(ctx, runs[0].ID)
	require.NoError(t, err)
	require.Equal(t, "记录正文", detail.Content)
	require.Equal(t, job.Prompt, detail.Snapshot.Prompt)
}
