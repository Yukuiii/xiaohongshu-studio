package accounts

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"time"
)

// 工作台合并计划执行与旧版单独发布。已交给发布队列的执行只展示一次。
const recordIndex = `WITH records AS (
 SELECT 'run' AS kind,r.id,r.account_id,r.account_name,json_extract(r.snapshot,'$.name') AS plan_name,
 r.title,r.status,r.started_at AS happened_at,r.finished_at,r.error
 FROM schedule_runs r
 UNION ALL
 SELECT 'task',t.id,t.account_id,t.account_name,'',t.title,t.status,t.created_at,t.finished_at,t.error
 FROM publish_tasks t WHERE t.id NOT IN (
 SELECT publish_task_id FROM schedule_runs WHERE publish_task_id<>''
 UNION ALL SELECT p.id FROM schedule_runs r JOIN publish_tasks p
 ON p.account_id=r.account_id AND p.request_id='schedule-run-' || r.id)
) `

type RecordSummary struct {
	Kind        string    `json:"kind"`
	ID          string    `json:"id"`
	AccountID   string    `json:"account_id"`
	AccountName string    `json:"account_name"`
	PlanName    string    `json:"plan_name"`
	Title       string    `json:"title"`
	Status      string    `json:"status"`
	At          time.Time `json:"at"`
	Error       string    `json:"error,omitempty"`
}

type UpcomingPlan struct {
	Name        string    `json:"name"`
	AccountName string    `json:"account_name"`
	Next        time.Time `json:"next_run_at"`
}

type ReviewAccount struct {
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
	Revision    int64  `json:"revision"`
	Title       string `json:"title"`
}

type Overview struct {
	LastWeek    int             `json:"published_last_7_days"`
	Enabled     int             `json:"enabled_plans"`
	Plans       int             `json:"plans"`
	Upcoming    []UpcomingPlan  `json:"upcoming"`
	NeedsReview []ReviewAccount `json:"needs_review"`
	Records     []RecordSummary `json:"records"`
	Total       int             `json:"total"`
}

func (s *Store) Overview(ctx context.Context, now time.Time, page, size int) (Overview, error) {
	out := Overview{Upcoming: []UpcomingPlan{}, NeedsReview: []ReviewAccount{}, Records: []RecordSummary{}}
	if page < 1 || size < 1 || size > 100 {
		return out, ErrInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return out, os.ErrClosed
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER (WHERE enabled=1) FROM scheduled_jobs WHERE deleted=0`).Scan(&out.Plans, &out.Enabled); err != nil {
		return out, err
	}
	if err := tx.QueryRowContext(ctx, recordIndex+`SELECT count(*),count(*) FILTER (WHERE status='succeeded' AND finished_at BETWEEN ? AND ?) FROM records`, now.Add(-7*24*time.Hour).UnixMilli(), now.UnixMilli()).Scan(&out.Total, &out.LastWeek); err != nil {
		return out, err
	}
	if out.Upcoming, err = upcomingPlans(ctx, tx); err != nil {
		return out, err
	}
	if out.NeedsReview, err = reviewAccounts(ctx, tx); err != nil {
		return out, err
	}
	if out.Total > 0 && page-1 <= (out.Total-1)/size {
		rows, err := tx.QueryContext(ctx, recordIndex+`SELECT kind,id,account_id,account_name,coalesce(plan_name,''),title,status,happened_at,error FROM records ORDER BY happened_at DESC,kind,id DESC LIMIT ? OFFSET ?`, size, (page-1)*size)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var r RecordSummary
			var at int64
			if err := rows.Scan(&r.Kind, &r.ID, &r.AccountID, &r.AccountName, &r.PlanName, &r.Title, &r.Status, &at, &r.Error); err != nil {
				return out, err
			}
			r.At = time.UnixMilli(at).UTC()
			out.Records = append(out.Records, r)
		}
		if err := rows.Err(); err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}

func upcomingPlans(ctx context.Context, tx *sql.Tx) ([]UpcomingPlan, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name,account_name,next_run_at FROM scheduled_jobs WHERE enabled=1 AND deleted=0 ORDER BY next_run_at,id LIMIT 5`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []UpcomingPlan{}
	for rows.Next() {
		var p UpcomingPlan
		var at int64
		if err := rows.Scan(&p.Name, &p.AccountName, &at); err != nil {
			return nil, err
		}
		p.Next = time.UnixMilli(at).UTC()
		result = append(result, p)
	}
	return result, rows.Err()
}

func reviewAccounts(ctx context.Context, tx *sql.Tx) ([]ReviewAccount, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.name,p.revision,coalesce((SELECT title FROM publish_tasks t
	 WHERE t.account_id=a.id AND t.status='uncertain' AND t.protection_revision+1=p.revision LIMIT 1),'')
	 FROM publish_protection p JOIN accounts a ON a.id=p.account_id
	 WHERE p.uncertain=1 AND a.deleted=0 AND NOT EXISTS (SELECT 1 FROM publish_tasks t
	 WHERE t.account_id=a.id AND t.status IN ('queued','running')) ORDER BY p.updated_at DESC,a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ReviewAccount{}
	for rows.Next() {
		var r ReviewAccount
		if err := rows.Scan(&r.AccountID, &r.AccountName, &r.Revision, &r.Title); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// ScheduleRunByID 允许读取已删除计划的历史快照。
func (s *Store) ScheduleRunByID(ctx context.Context, id string) (ScheduleRun, error) {
	if !validID(id) {
		return ScheduleRun{}, ErrInvalid
	}
	run, err := scanScheduleRun(s.db.QueryRowContext(ctx, `SELECT `+scheduleRunColumns+scheduleRunResultColumns+` FROM schedule_runs WHERE id=?`, id), true)
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrScheduleNotFound
	}
	return run, err
}
