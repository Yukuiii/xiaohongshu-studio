package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/Yukuiii/xiaohongshu-studio/accounts"
	"github.com/stretchr/testify/require"
)

func TestReviewDoesNotPublishOrEraseFingerprint(t *testing.T) {
	server, account := taskTestServer(t, func(context.Context, *accountRuntime, accounts.PublishTask) (json.RawMessage, error) {
		t.Error("核对不应触发发布")
		return nil, nil
	})
	r := setupRoutes(server)
	store := server.accounts.store
	p, err := store.SaveProtection(account.ID, 0, true, "prior-success", nil)
	require.NoError(t, err)
	get := func() accounts.Overview {
		t.Helper()
		rec := taskHTTPRequest(t, r, newTaskHTTPRequest(http.MethodGet, "/api/v1/overview", "", "", ""))
		require.Equal(t, 200, rec.Code)
		var data struct {
			Data struct {
				Overview accounts.Overview `json:"overview"`
			}
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		return data.Data.Overview
	}
	require.Len(t, get().NeedsReview, 1)
	review := func(revision int64, confirmed bool) int {
		b := fmt.Sprintf(`{"revision":%d,"confirmed":%t}`, revision, confirmed)
		return taskHTTPRequest(t, r, newTaskHTTPRequest(http.MethodPost, "/api/v1/accounts/"+account.ID+"/review-publication", account.ID, "", b)).Code
	}
	require.Equal(t, 400, review(p.Revision, false))
	require.Equal(t, 409, review(p.Revision+1, true))
	require.Equal(t, 200, review(p.Revision, true))
	require.Equal(t, 409, review(p.Revision, true))
	p, err = store.LoadProtection(account.ID)
	require.NoError(t, err)
	require.False(t, p.Uncertain)
	require.Equal(t, "prior-success", p.LastPublished)
	o := get()
	require.Empty(t, o.NeedsReview)
	require.Zero(t, o.Total)
}

func TestManualAuthoringEndpointsAreRemoved(t *testing.T) {
	r := setupRoutes(NewAppServer(nil, "task-token"))
	for _, route := range []struct{ method, path string }{{"POST", "publish"}, {"POST", "publish_video"}, {"POST", "ai/compose"}, {"POST", "ai/image"}, {"PUT", "draft"}, {"POST", "images/upload"}, {"PUT", "prompts/schedule_system"}, {"GET", "prompts"}, {"GET", "feeds/search"}} {
		t.Run(route.path, func(t *testing.T) {
			rec := taskHTTPRequest(t, r, newTaskHTTPRequest(route.method, "/api/v1/"+route.path, "", "", "{}"))
			require.Equal(t, 404, rec.Code)
		})
	}
}
