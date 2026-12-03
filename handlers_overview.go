package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Yukuiii/xiaohongshu-studio/accounts"
	"github.com/Yukuiii/xiaohongshu-studio/xiaohongshu"
	"github.com/gin-gonic/gin"
)

func (s *AppServer) overviewHandler(c *gin.Context) {
	if !s.requireManager(c) {
		return
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		respondError(c, 400, "INVALID_PAGE", "记录页码无效", nil)
		return
	}
	const size = 10
	overview, err := s.accounts.store.Overview(c.Request.Context(), time.Now(), page, size)
	if err != nil {
		respondError(c, 500, "OVERVIEW_FAILED", "读取工作台失败", err)
		return
	}
	respondSuccess(c, gin.H{"overview": overview, "page": page, "page_size": size}, "工作台已读取")
}

type recordNote struct {
	Title           string                     `json:"title"`
	Content         string                     `json:"content"`
	Tags            []string                   `json:"tags"`
	Images          []string                   `json:"images"`
	AccountID       string                     `json:"account_id"`
	AccountName     string                     `json:"account_name"`
	PublicationType string                     `json:"publication_type"`
	Result          *xiaohongshu.PublishedNote `json:"result,omitempty"`
}

func (s *AppServer) overviewRecordHandler(c *gin.Context) {
	if !s.requireManager(c) {
		return
	}
	ctx := c.Request.Context()
	id := c.Param("id")
	var note recordNote
	var result json.RawMessage
	switch c.Param("kind") {
	case "run":
		r, err := s.accounts.store.ScheduleRunByID(ctx, id)
		if err != nil {
			respondScheduleError(c, err)
			return
		}
		note = recordNote{Title: r.Title, Content: r.Content, Tags: r.Tags, Images: r.Images, AccountID: r.AccountID, AccountName: r.AccountName, PublicationType: r.Snapshot.PublicationType}
		result = r.Result
	case "task":
		t, err := s.accounts.store.PublishTask(ctx, id)
		if err != nil {
			if errors.Is(err, accounts.ErrTaskNotFound) || errors.Is(err, accounts.ErrInvalid) {
				respondError(c, 404, "RECORD_NOT_FOUND", "记录不存在", nil)
			} else {
				respondError(c, 500, "RECORD_READ_FAILED", "读取记录失败", err)
			}
			return
		}
		// 历史任务的本地文件路径不能直接发给界面。
		var payload struct {
			Content         string
			Tags            []string
			PublicationType string `json:"publication_type"`
		}
		if err = json.Unmarshal(t.Payload, &payload); err != nil {
			respondError(c, 500, "RECORD_READ_FAILED", "读取历史内容失败", err)
			return
		}
		note = recordNote{Title: t.Title, Content: payload.Content, Tags: payload.Tags, Images: s.taskImageIDs(t), AccountID: t.AccountID, AccountName: t.AccountName, PublicationType: payload.PublicationType}
		result = t.Result
		if t.Kind == accounts.TaskKindPublishVideo {
			note.PublicationType = "video"
		}
	default:
		respondError(c, 404, "RECORD_NOT_FOUND", "记录不存在", nil)
		return
	}
	// 回执只返回公开笔记链接字段，不发送旧视频快照中的本机路径。
	var link xiaohongshu.PublishedNote
	if len(result) > 0 && json.Unmarshal(result, &link) == nil {
		note.Result = &link
	}
	respondSuccess(c, note, "笔记预览已读取")
}

// 人工核对只解除该版本的保护，不改历史结果、不重新发布。
func (s *AppServer) reviewPublicationHandler(c *gin.Context) {
	if !s.requireManager(c) {
		return
	}
	var input struct {
		Confirmed bool  `json:"confirmed"`
		Revision  int64 `json:"revision"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&input) != nil || !input.Confirmed || input.Revision <= 0 {
		respondError(c, 400, "REVIEW_REQUIRED", "请先核对小红书中的实际发布结果", nil)
		return
	}
	id := c.Param("id")
	p, err := s.accounts.store.LoadProtection(id)
	if err != nil {
		respondScheduleError(c, err)
		return
	}
	if p.ActiveTaskID != "" || !p.Uncertain || p.Revision != input.Revision {
		respondError(c, 409, "REVIEW_CHANGED", "发布状态已变化，请刷新后重新核对", nil)
		return
	}
	_, err = s.accounts.store.SaveProtection(id, input.Revision, false, p.LastPublished, &input.Revision)
	if errors.Is(err, accounts.ErrRevisionConflict) || errors.Is(err, accounts.ErrTaskActive) {
		respondError(c, 409, "REVIEW_CHANGED", "发布状态已变化，请重新核对", nil)
		return
	}
	if err != nil {
		respondScheduleError(c, err)
		return
	}
	respondSuccess(c, gin.H{}, "已解除保护，不会重新发布这条记录")
}
