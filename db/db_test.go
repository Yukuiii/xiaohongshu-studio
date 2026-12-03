package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := Open(filepath.Join(t.TempDir(), "data", "studio.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	return database
}

func TestOpenAppliesSchemaAndPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "studio.db")
	database, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	for _, table := range []string{"accounts", "settings", "drafts", "publish_protection", "publish_tasks", "scheduled_jobs", "schedule_runs", "prompt_templates"} {
		var count int
		require.NoError(t, database.QueryRow(
			`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&count))
		require.Equal(t, 1, count, table)
	}
	var mode string
	require.NoError(t, database.QueryRow(`PRAGMA journal_mode`).Scan(&mode))
	require.Equal(t, "wal", strings.ToLower(mode))
	var foreignKeys int
	require.NoError(t, database.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys))
	require.Equal(t, 1, foreignKeys)

	var version int
	require.NoError(t, database.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Equal(t, schemaVersion, version)

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}

func TestAccountConstraintsAndCascade(t *testing.T) {
	database := openTestDB(t)
	insertAccount := func(id, userID string, deleted int) error {
		_, err := database.Exec(
			`INSERT INTO accounts (id, name, user_id, seed, active_profile, created_at, updated_at, deleted)
			 VALUES (?, ?, ?, 1, 'profile', 1, 1, ?)`,
			id, "账号"+id, userID, deleted,
		)
		return err
	}
	require.NoError(t, insertAccount("a", "user-1", 0))
	require.Error(t, insertAccount("b", "user-1", 0), "同一真实账号只能绑定一个本地账号")

	_, err := database.Exec(
		`INSERT INTO drafts (account_id, payload, revision, updated_at) VALUES ('a', '{}', 0, 1)`,
	)
	require.NoError(t, err)
	_, err = database.Exec(`DELETE FROM accounts WHERE id = 'a'`)
	require.NoError(t, err)
	var drafts int
	require.NoError(t, database.QueryRow(`SELECT count(*) FROM drafts`).Scan(&drafts))
	require.Zero(t, drafts, "删除账号时草稿应级联删除")

	require.NoError(t, insertAccount("d", "user-2", 1))
	require.NoError(t, insertAccount("e", "user-2", 0), "墓碑不占用唯一索引")
	require.Error(t, insertAccount("f", "user-2", 0))
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "studio.db")
	first, err := Open(path)
	require.NoError(t, err)
	_, err = first.Exec(
		`INSERT INTO settings (id, initialized, updated_at) VALUES (1, 0, 1)`,
	)
	require.NoError(t, err)
	require.NoError(t, first.Close())

	second, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, second.Close()) })
	var version, rows int
	require.NoError(t, second.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Equal(t, schemaVersion, version)
	require.NoError(t, second.QueryRow(`SELECT count(*) FROM settings`).Scan(&rows))
	require.Equal(t, 1, rows)
}

func TestUpgradeVersionOnePreservesWorkspace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	legacy.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = legacy.Close() })
	_, err = legacy.Exec(`
		CREATE TABLE accounts (
		 id TEXT PRIMARY KEY, name TEXT NOT NULL, user_id TEXT NOT NULL DEFAULT '',
		 nickname TEXT NOT NULL DEFAULT '', avatar TEXT NOT NULL DEFAULT '',
		 is_logged_in INTEGER NOT NULL DEFAULT 0 CHECK (is_logged_in IN (0, 1)),
		 login_checked_at INTEGER, seed INTEGER NOT NULL, active_profile TEXT NOT NULL DEFAULT '',
		 created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
		 deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1))
		);
		CREATE TABLE settings (
		 id INTEGER PRIMARY KEY CHECK (id = 1), initialized INTEGER NOT NULL DEFAULT 0,
		 text_base_url TEXT NOT NULL DEFAULT '', text_model TEXT NOT NULL DEFAULT '',
		 text_api_key TEXT NOT NULL DEFAULT '', image_base_url TEXT NOT NULL DEFAULT '',
		 image_model TEXT NOT NULL DEFAULT '', image_api_key TEXT NOT NULL DEFAULT '', updated_at INTEGER NOT NULL
		);
		CREATE TABLE drafts (
		 account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
		 payload TEXT NOT NULL, revision INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0), updated_at INTEGER NOT NULL
		);
		CREATE TABLE publish_protection (
		 account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
		 revision INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0),
		 uncertain INTEGER NOT NULL DEFAULT 0 CHECK (uncertain IN (0, 1)),
		 last_published TEXT NOT NULL DEFAULT '', reviewed_revision INTEGER, updated_at INTEGER NOT NULL
		);
		INSERT INTO accounts (id, name, user_id, is_logged_in, seed, active_profile, created_at, updated_at)
		 VALUES ('legacy', '迁移账号', 'legacy-user', 1, 123, 'profile', 1000, 2000);
		INSERT INTO settings (id, initialized, text_model, image_model, updated_at) VALUES (1, 1, 'text-v1', 'image-v1', 2000);
		INSERT INTO drafts (account_id, payload, revision, updated_at) VALUES ('legacy', '{"title":"旧草稿"}', 7, 2000);
		INSERT INTO publish_protection (account_id, revision, uncertain, last_published, reviewed_revision, updated_at)
		 VALUES ('legacy', 9, 1, '{"title":"已发布"}', 8, 2000);
		PRAGMA user_version = 1;
	`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	database, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	var version, loggedIn, seed, verificationRequired int
	var name, userID, profile, payload, textModel, imageModel, lastPublished string
	var draftRevision, protectionRevision, reviewed, uncertain, updated int64
	require.NoError(t, database.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Equal(t, schemaVersion, version)
	require.NoError(t, database.QueryRow(`SELECT name, user_id, is_logged_in, seed, active_profile, verification_required FROM accounts WHERE id = 'legacy'`).Scan(&name, &userID, &loggedIn, &seed, &profile, &verificationRequired))
	require.Equal(t, "迁移账号", name)
	require.Equal(t, "legacy-user", userID)
	require.Equal(t, 1, loggedIn)
	require.Equal(t, 123, seed)
	require.Equal(t, "profile", profile)
	require.Zero(t, verificationRequired)
	require.NoError(t, database.QueryRow(`SELECT text_model, image_model FROM settings WHERE id = 1`).Scan(&textModel, &imageModel))
	require.Equal(t, "text-v1", textModel)
	require.Equal(t, "image-v1", imageModel)
	require.NoError(t, database.QueryRow(`SELECT payload, revision, updated_at FROM drafts WHERE account_id = 'legacy'`).Scan(&payload, &draftRevision, &updated))
	require.JSONEq(t, `{"title":"旧草稿"}`, payload)
	require.Equal(t, int64(7), draftRevision)
	require.Equal(t, int64(2000), updated)
	require.NoError(t, database.QueryRow(`SELECT revision, uncertain, last_published, reviewed_revision, updated_at FROM publish_protection WHERE account_id = 'legacy'`).Scan(&protectionRevision, &uncertain, &lastPublished, &reviewed, &updated))
	require.Equal(t, int64(9), protectionRevision)
	require.Equal(t, int64(1), uncertain)
	require.Equal(t, int64(8), reviewed)
	require.Equal(t, int64(2000), updated)
	require.JSONEq(t, `{"title":"已发布"}`, lastPublished)
	_, err = database.Exec(`INSERT INTO publish_tasks
	 (id, account_id, account_name, user_id, kind, title, payload, fingerprint, request_id, protection_revision, status, created_at, updated_at)
	 VALUES ('task', 'legacy', '迁移账号', 'legacy-user', 'publish', '新任务', '{}', '{}', 'request', 10, 'queued', 3000, 3000)`)
	require.NoError(t, err, "旧库升级后可实际写入发布任务")
}

func TestPublishTaskUniqueConstraints(t *testing.T) {
	database := openTestDB(t)
	for _, id := range []string{"a", "b"} {
		_, err := database.Exec(`INSERT INTO accounts (id, name, seed, created_at, updated_at) VALUES (?, ?, 1, 1, 1)`, id, id)
		require.NoError(t, err)
	}
	insert := func(id, accountID, requestID, status string) error {
		_, err := database.Exec(`INSERT INTO publish_tasks
		 (id, account_id, account_name, user_id, kind, title, payload, fingerprint, request_id, protection_revision, status, created_at, updated_at)
		 VALUES (?, ?, '账号', 'user', 'publish', '标题', '{}', '{}', ?, 1, ?, 1, 1)`, id, accountID, requestID, status)
		return err
	}
	require.NoError(t, insert("first", "a", "request", "queued"))
	require.Error(t, insert("active-conflict", "a", "other", "running"))
	require.NoError(t, insert("other-account", "b", "request", "queued"))
	_, err := database.Exec(`UPDATE publish_tasks SET status = 'succeeded' WHERE id = 'first'`)
	require.NoError(t, err)
	require.Error(t, insert("request-conflict", "a", "request", "failed"))
	require.NoError(t, insert("next", "a", "next-request", "queued"))
	_, err = database.Exec(`DELETE FROM accounts WHERE id = 'a'`)
	require.Error(t, err, "有历史任务的账号只能保留墓碑")
}

func versionTwoDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	legacySchema, _, found := strings.Cut(schemaSQL, "-- schema version 3")
	require.True(t, found)
	_, err = database.Exec(legacySchema)
	require.NoError(t, err)
	_, err = database.Exec(`PRAGMA user_version = 2`)
	require.NoError(t, err)
	return database
}

func TestUpgradeVersionTwoPreservesPublishHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy := versionTwoDatabase(t, path)
	_, err := legacy.Exec(`
	 INSERT INTO accounts (id, name, user_id, seed, created_at, updated_at)
	 VALUES ('existing', '已有账号', 'existing-user', 9, 1000, 2000);
	 INSERT INTO settings (id, initialized, text_model, text_api_key, updated_at)
	 VALUES (1, 1, 'saved-model', 'saved-key', 2000);
	 INSERT INTO drafts (account_id, payload, revision, updated_at)
	 VALUES ('existing', '{"title":"已有草稿"}', 4, 2000);
	 INSERT INTO publish_protection (account_id, revision, uncertain, updated_at)
	 VALUES ('existing', 7, 1, 2000);
	 INSERT INTO publish_tasks
	 (id, account_id, account_name, user_id, kind, title, payload, fingerprint, request_id, protection_revision, status, created_at, updated_at)
	 VALUES ('existing-task', 'existing', '已有账号', 'existing-user', 'publish', '已有任务', '{"content":"正文"}', '{}', 'request', 7, 'running', 1000, 2000);
	`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())
	database, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	var version, revision, uncertain int
	var name, userID, model, key, payload, status string
	require.NoError(t, database.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Equal(t, schemaVersion, version)
	require.NoError(t, database.QueryRow(`SELECT name, user_id FROM accounts WHERE id = 'existing'`).Scan(&name, &userID))
	require.Equal(t, "已有账号", name)
	require.Equal(t, "existing-user", userID)
	require.NoError(t, database.QueryRow(`SELECT text_model, text_api_key FROM settings WHERE id = 1`).Scan(&model, &key))
	require.Equal(t, "saved-model", model)
	require.Equal(t, "saved-key", key)
	require.NoError(t, database.QueryRow(`SELECT payload, revision FROM drafts WHERE account_id = 'existing'`).Scan(&payload, &revision))
	require.JSONEq(t, `{"title":"已有草稿"}`, payload)
	require.Equal(t, 4, revision)
	require.NoError(t, database.QueryRow(`SELECT revision, uncertain FROM publish_protection WHERE account_id = 'existing'`).Scan(&revision, &uncertain))
	require.Equal(t, 7, revision)
	require.Equal(t, 1, uncertain)
	require.NoError(t, database.QueryRow(`SELECT payload, status FROM publish_tasks WHERE id = 'existing-task'`).Scan(&payload, &status))
	require.JSONEq(t, `{"content":"正文"}`, payload)
	require.Equal(t, "running", status)
	_, err = database.Exec(`INSERT INTO scheduled_jobs
	 (id, name, account_id, account_name, user_id, prompt, cron, timezone, enabled, next_run_at, created_at, updated_at)
	 VALUES ('new-job', '新任务', 'existing', '已有账号', 'existing-user', '关键词', '0 9 * * *', 'Asia/Shanghai', 1, 3000, 2000, 2000)`)
	require.NoError(t, err)
}

func TestUpgradeVersionTwoRollsBackTablesAndVersionOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy := versionTwoDatabase(t, path)
	_, err := legacy.Exec(`CREATE TABLE schedule_runs (id TEXT PRIMARY KEY)`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())
	database, err := Open(path)
	require.Error(t, err, "不兼容的已有表使后续索引创建失败")
	require.Nil(t, database)
	inspect, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, inspect.Close()) })
	var version, jobs int
	require.NoError(t, inspect.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Equal(t, 2, version)
	require.NoError(t, inspect.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'scheduled_jobs'`).Scan(&jobs))
	require.Zero(t, jobs, "前面已创建的表也必须回滚")
}

func TestScheduleRunDatabaseConstraints(t *testing.T) {
	database := openTestDB(t)
	_, err := database.Exec(`
	 INSERT INTO accounts (id, name, seed, created_at, updated_at) VALUES ('account', '账号', 1, 1, 1);
	 INSERT INTO scheduled_jobs
	 (id, name, account_id, account_name, prompt, cron, timezone, created_at, updated_at)
	 VALUES ('job', '定时任务', 'account', '账号', '关键词', '* * * * *', 'UTC', 1, 1);
	`)
	require.NoError(t, err)
	insert := func(id string, scheduled int, status, stage string, finished any) error {
		_, err := database.Exec(`INSERT INTO schedule_runs
		 (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, snapshot)
		 VALUES (?, 'job', 'account', '账号', ?, ?, ?, 1, ?, '{}')`, id, status, stage, scheduled, finished)
		return err
	}
	require.NoError(t, insert("first", 1, "running", "searching", nil))
	require.Error(t, insert("busy", 2, "running", "searching", nil))
	require.NoError(t, insert("skipped", 2, "skipped", "finished", 2))
	require.Error(t, insert("duplicate", 2, "failed", "finished", 2))
	require.Error(t, insert("invalid-status", 3, "queued", "searching", nil))
	require.Error(t, insert("unfinished-terminal", 3, "failed", "finished", nil))
	require.Error(t, insert("invalid-stage", 3, "failed", "searching", 3))
	_, err = database.Exec(`UPDATE schedule_runs SET status = 'succeeded', stage = 'finished', finished_at = 3 WHERE id = 'first'`)
	require.NoError(t, err)
	require.NoError(t, insert("next", 3, "running", "searching", nil))
	_, err = database.Exec(`UPDATE schedule_runs SET sources = '{}' WHERE id = 'next'`)
	require.Error(t, err)
	_, err = database.Exec(`UPDATE schedule_runs SET status = 'publishing', stage = 'publishing' WHERE id = 'next'`)
	require.Error(t, err)
	_, err = database.Exec(`DELETE FROM scheduled_jobs WHERE id = 'job'`)
	require.Error(t, err, "运行记录要求定时配置保留墓碑")
	_, err = database.Exec(`DELETE FROM accounts WHERE id = 'account'`)
	require.Error(t, err, "运行记录要求账号保留墓碑")
}

func TestScheduleRetryDatabaseConstraints(t *testing.T) {
	database := openTestDB(t)
	_, err := database.Exec(`
	 INSERT INTO accounts (id, name, seed, created_at, updated_at) VALUES ('a', '账号 A', 1, 1, 1), ('b', '账号 B', 2, 1, 1);
	 INSERT INTO scheduled_jobs (id, name, account_id, account_name, prompt, cron, timezone, created_at, updated_at)
	 VALUES ('job', '定时任务', 'a', '账号 A', '关键词', '* * * * *', 'UTC', 1, 1);
	 INSERT INTO schedule_runs (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, snapshot)
	 VALUES ('source', 'job', 'a', '账号 A', 'failed', 'finished', 1, 1, 2, '{}');
	 INSERT INTO schedule_runs (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, snapshot, retry_of_id)
	 VALUES ('retry', 'job', 'a', '账号 A', 'failed', 'finished', 1, 1, 2, '{}', 'source');
	`)
	require.NoError(t, err, "重试与普通时点可以使用相同 scheduled_at")
	_, err = database.Exec(`INSERT INTO schedule_runs
	 (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, snapshot, retry_of_id)
	 VALUES ('duplicate-retry', 'job', 'a', '账号 A', 'failed', 'finished', 3, 3, 4, '{}', 'source')`)
	require.Error(t, err, "同一来源最多产生一个重试")
	_, err = database.Exec(`INSERT INTO schedule_runs
	 (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, snapshot, retry_of_id)
	 VALUES ('active-retry', 'job', 'a', '账号 A', 'running', 'imaging', 1, 1, '{}', 'retry')`)
	require.NoError(t, err, "重试链按来源分别防重")
	_, err = database.Exec(`INSERT INTO schedule_runs
	 (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, snapshot)
	 VALUES ('changed-account', 'job', 'b', '账号 B', 'running', 'searching', 5, 5, '{}')`)
	require.Error(t, err, "更换账号不能绕过同计划活动租约")
	_, err = database.Exec(`UPDATE schedule_runs SET images = '{}' WHERE id = 'active-retry'`)
	require.Error(t, err)
	_, err = database.Exec(`UPDATE scheduled_jobs SET publication_type = 'video' WHERE id = 'job'`)
	require.Error(t, err)
}

func readRows(t *testing.T, database *sql.DB, query string) [][]any {
	t.Helper()
	rows, err := database.Query(query)
	require.NoError(t, err)
	defer rows.Close()
	columns, err := rows.Columns()
	require.NoError(t, err)
	var result [][]any
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		require.NoError(t, rows.Scan(pointers...))
		result = append(result, values)
	}
	require.NoError(t, rows.Err())
	return result
}

func TestUpgradeVersionThreePreservesSchedulesAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = legacy.Close() })
	legacySchema, _, found := strings.Cut(schemaSQL, "-- schema version 4")
	require.True(t, found)
	_, err = legacy.Exec(legacySchema)
	require.NoError(t, err)
	_, err = legacy.Exec(`
	 PRAGMA user_version = 3;
	 INSERT INTO accounts (id, name, user_id, seed, created_at, updated_at)
	 VALUES ('account', '已有账号', 'bound-user', 9, 1000, 2000);
	 INSERT INTO settings (id, text_model, updated_at) VALUES (1, 'saved-model', 2000);
	 INSERT INTO drafts (account_id, payload, revision, updated_at)
	 VALUES ('account', '{"content":"手动草稿"}', 4, 2000);
	 INSERT INTO publish_protection (account_id, revision, uncertain, updated_at)
	 VALUES ('account', 7, 1, 2000);
	 INSERT INTO publish_tasks
	 (id, account_id, account_name, user_id, kind, title, payload, fingerprint, request_id, protection_revision, status, created_at, updated_at)
	 VALUES ('published', 'account', '已有账号', 'bound-user', 'publish', '历史发布', '{"content":"发布正文"}', '{}', 'request', 7, 'succeeded', 1000, 2000);
	 INSERT INTO scheduled_jobs
	 (id, name, account_id, account_name, user_id, keyword, topic, instructions, reference_count, publication_type, cron, timezone, enabled, next_run_at, last_run_at, created_at, updated_at, deleted)
	 VALUES ('enabled', '继续执行', 'account', '已有账号', 'bound-user', '旧关键词', '旧选题', '旧要求', 5, 'long_text', '0 9 * * *', 'Asia/Shanghai', 1, 3000, 2000, 1000, 2000, 0),
	 ('paused', '暂停任务', 'account', '已有账号', 'bound-user', '暂停关键词', '旧选题', '', 20, 'image', '* * * * *', 'UTC', 0, NULL, NULL, 1000, 2000, 0),
	 ('deleted', '删除任务', 'account', '已有账号', 'bound-user', '墓碑关键词', '旧选题', '', 1, 'image', '* * * * *', 'UTC', 0, NULL, 2000, 1000, 2000, 1);
	 INSERT INTO schedule_runs
	 (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, title, content, tags, sources, error, publish_task_id, snapshot, image_prompt, images)
	 VALUES ('history', 'enabled', 'account', '已有账号', 'succeeded', 'finished', 1000, 1000, 2000, '历史标题', '历史完整正文', '["咖啡"]', '[{"feed_id":"ref","content":"完整参考正文"}]', '', 'published', '{"keyword":"旧关键词","topic":"旧选题","instructions":"旧要求","reference_count":5,"user_id":"bound-user"}', '历史配图提示', '["saved-image"]'),
	 ('active', 'paused', 'account', '已有账号', 'running', 'reading', 2000, 2000, NULL, '', '', '[]', '[{"feed_id":"pending"}]', '', '', '{"keyword":"暂停关键词","topic":"旧选题"}', '', '[]');
	`)
	require.NoError(t, err)

	// 比较所有保留列，历史快照和 sources 按原始文本检查。
	queries := []string{
		`SELECT id, name, user_id, nickname, avatar, is_logged_in, login_checked_at, seed, active_profile, created_at, updated_at, deleted FROM accounts ORDER BY id`,
		`SELECT * FROM settings ORDER BY id`,
		`SELECT * FROM drafts ORDER BY account_id`,
		`SELECT * FROM publish_protection ORDER BY account_id`,
		`SELECT * FROM publish_tasks ORDER BY id`,
		`SELECT id, name, account_id, account_name, user_id, publication_type, cron, timezone, enabled, next_run_at, last_run_at, created_at, updated_at, deleted FROM scheduled_jobs ORDER BY id`,
		`SELECT * FROM schedule_runs ORDER BY id`,
	}
	keywords := readRows(t, legacy, `SELECT id, keyword FROM scheduled_jobs ORDER BY id`)
	before := make([][][]any, len(queries))
	for i, query := range queries {
		before[i] = readRows(t, legacy, query)
	}
	require.NoError(t, legacy.Close())

	for range 2 {
		database, err := Open(path)
		require.NoError(t, err)
		require.Equal(t, keywords, readRows(t, database, `SELECT id, prompt FROM scheduled_jobs ORDER BY id`))
		for i, query := range queries {
			require.Equal(t, before[i], readRows(t, database, query), query)
		}
		var version, obsoleteColumns int
		require.NoError(t, database.QueryRow(`PRAGMA user_version`).Scan(&version))
		require.Equal(t, schemaVersion, version)
		require.NoError(t, database.QueryRow(`SELECT count(*) FROM pragma_table_info('scheduled_jobs') WHERE name IN ('topic', 'reference_count')`).Scan(&obsoleteColumns))
		require.Zero(t, obsoleteColumns)
		require.NoError(t, database.Close())
	}
	database, err := Open(path)
	require.NoError(t, err)
	defer database.Close()
	_, err = database.Exec(`INSERT INTO scheduled_jobs
	 (id, name, account_id, account_name, user_id, prompt, cron, timezone, enabled, next_run_at, created_at, updated_at)
	 VALUES ('new', '关键词任务', 'account', '已有账号', 'bound-user', '新关键词', '* * * * *', 'UTC', 1, 4000, 3000, 3000)`)
	require.NoError(t, err)
}

func TestUpgradeVersionFourPreservesKeywordAsPrompt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = legacy.Close() })
	legacySchema, _, found := strings.Cut(schemaSQL, "-- schema version 5")
	require.True(t, found)
	_, err = legacy.Exec(legacySchema)
	require.NoError(t, err)
	_, err = legacy.Exec(`
	 PRAGMA user_version = 4;
	 INSERT INTO accounts (id, name, seed, created_at, updated_at) VALUES ('account', '账号', 1, 1, 1);
	 INSERT INTO scheduled_jobs (id, name, account_id, account_name, keyword, cron, timezone, created_at, updated_at)
	 VALUES ('job', '关键词任务', 'account', '账号', '香港 澳门', '0 9 * * *', 'Asia/Shanghai', 1, 1);
	 INSERT INTO schedule_runs (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, content, snapshot)
	 VALUES ('history', 'job', 'account', '账号', 'succeeded', 'finished', 1, 1, 2, '已发布正文', '{"keyword":"香港 澳门"}');
	`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())
	database, err := Open(path)
	require.NoError(t, err)
	var prompt, content, snapshot string
	require.NoError(t, database.QueryRow(`SELECT prompt FROM scheduled_jobs WHERE id = 'job'`).Scan(&prompt))
	require.Equal(t, "香港 澳门", prompt)
	require.NoError(t, database.QueryRow(`SELECT content, snapshot FROM schedule_runs WHERE id = 'history'`).Scan(&content, &snapshot))
	require.Equal(t, "已发布正文", content)
	require.JSONEq(t, `{"keyword":"香港 澳门"}`, snapshot)
	_, err = database.Exec(`UPDATE scheduled_jobs SET prompt = ? WHERE id = 'job'`, "面向新手\n不要营销口吻")
	require.NoError(t, err)
	require.NoError(t, database.Close())
	reopened, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	require.NoError(t, reopened.QueryRow(`SELECT prompt FROM scheduled_jobs WHERE id = 'job'`).Scan(&prompt))
	require.Equal(t, "面向新手\n不要营销口吻", prompt)
}

func TestUpgradeVersionFivePreservesAccountState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = legacy.Close() })
	legacySchema, _, found := strings.Cut(schemaSQL, "-- schema version 6")
	require.True(t, found)
	_, err = legacy.Exec(legacySchema)
	require.NoError(t, err)
	_, err = legacy.Exec(`
	 PRAGMA user_version = 5;
	 INSERT INTO accounts
	 (id, name, user_id, nickname, avatar, is_logged_in, login_checked_at, seed, active_profile, created_at, updated_at, deleted)
	 VALUES ('active', '已登录账号', 'user-a', '昵称 A', 'https://sns-avatar-qc.xhscdn.com/a.jpg', 1, 1500, 123, 'profile-a', 1000, 2000, 0),
	 ('expired', '已失效账号', 'user-b', '昵称 B', '', 0, 1600, 456, 'profile-b', 1100, 2100, 0),
	 ('new', '未检查账号', '', '', '', 0, NULL, 789, 'profile-new', 1200, 2200, 0),
	 ('deleted', '', '', '', '', 0, NULL, 0, '', 1300, 2300, 1);
	 INSERT INTO drafts (account_id, payload, revision, updated_at)
	 VALUES ('active', '{"title":"已有草稿"}', 3, 2000);
	`)
	require.NoError(t, err)
	const accountSnapshot = `SELECT json_group_array(json_array(id, name, user_id, nickname, avatar, is_logged_in, login_checked_at, seed, active_profile, created_at, updated_at, deleted)) FROM (SELECT * FROM accounts ORDER BY id)`
	var before string
	require.NoError(t, legacy.QueryRow(accountSnapshot).Scan(&before))
	require.NoError(t, legacy.Close())

	for range 2 {
		database, err := Open(path)
		require.NoError(t, err)
		var after, payload string
		var version, accountCount, markedCount, revision int
		require.NoError(t, database.QueryRow(`PRAGMA user_version`).Scan(&version))
		require.Equal(t, schemaVersion, version)
		require.NoError(t, database.QueryRow(accountSnapshot).Scan(&after))
		require.Equal(t, before, after)
		require.NoError(t, database.QueryRow(`SELECT count(*), sum(verification_required) FROM accounts`).Scan(&accountCount, &markedCount))
		require.Equal(t, 4, accountCount)
		require.Zero(t, markedCount)
		require.NoError(t, database.QueryRow(`SELECT payload, revision FROM drafts WHERE account_id = 'active'`).Scan(&payload, &revision))
		require.JSONEq(t, `{"title":"已有草稿"}`, payload)
		require.Equal(t, 3, revision)
		require.NoError(t, database.Close())
	}
}

func TestUpgradeVersionSixAddsPromptTemplates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = legacy.Close() })
	legacySchema, _, found := strings.Cut(schemaSQL, "-- schema version 7")
	require.True(t, found)
	_, err = legacy.Exec(legacySchema)
	require.NoError(t, err)
	_, err = legacy.Exec(`
	 PRAGMA user_version = 6;
	 INSERT INTO accounts (id, name, user_id, seed, active_profile, created_at, updated_at)
	 VALUES ('account', '账号', 'user-a', 123, 'profile', 1, 1);
	 INSERT INTO settings (id, initialized, text_model, image_model, updated_at)
	 VALUES (1, 1, 'text-v6', 'image-v6', 2000);
	`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	database, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	var version int
	require.NoError(t, database.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Equal(t, schemaVersion, version)
	var textModel, accountName string
	require.NoError(t, database.QueryRow(`SELECT text_model FROM settings WHERE id = 1`).Scan(&textModel))
	require.Equal(t, "text-v6", textModel)
	require.NoError(t, database.QueryRow(`SELECT name FROM accounts WHERE id = 'account'`).Scan(&accountName))
	require.Equal(t, "账号", accountName)
	var prompts int
	require.NoError(t, database.QueryRow(`SELECT count(*) FROM prompt_templates`).Scan(&prompts))
	require.Zero(t, prompts)
	_, err = database.Exec(
		`INSERT INTO prompt_templates (name, content, updated_at) VALUES ('compose_system', '自定义 {{topic}}', 3000)`,
	)
	require.NoError(t, err)
}

func TestVerificationRequiredDatabaseConstraint(t *testing.T) {
	database := openTestDB(t)
	_, err := database.Exec(`INSERT INTO accounts (id, name, seed, created_at, updated_at) VALUES ('account', '账号', 1, 1, 1)`)
	require.NoError(t, err)
	var required int
	require.NoError(t, database.QueryRow(`SELECT verification_required FROM accounts WHERE id = 'account'`).Scan(&required))
	require.Zero(t, required)
	for _, value := range []int{1, 0} {
		_, err = database.Exec(`UPDATE accounts SET verification_required = ? WHERE id = 'account'`, value)
		require.NoError(t, err)
	}
	for _, value := range []any{-1, 2, nil} {
		_, err = database.Exec(`UPDATE accounts SET verification_required = ? WHERE id = 'account'`, value)
		require.Error(t, err)
	}
}

func TestUpgradeVersionSevenMergesPromptsInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = legacy.Close() })
	legacySchema, _, found := strings.Cut(schemaSQL, "-- schema version 8")
	require.True(t, found)
	_, err = legacy.Exec(legacySchema)
	require.NoError(t, err)
	_, err = legacy.Exec(`
	 PRAGMA user_version = 7;
	 INSERT INTO accounts (id, name, user_id, seed, created_at, updated_at) VALUES ('a', '作者', 'user-a', 1, 10, 20);
	 INSERT INTO drafts (account_id, payload, revision, updated_at) VALUES ('a', '{"content":"手动草稿"}', 3, 20);
	 INSERT INTO prompt_templates VALUES ('schedule_user', '旧定时模板', 20), ('compose_user', '手动模板', 20);
	 INSERT INTO scheduled_jobs
	 (id, name, account_id, account_name, user_id, keyword, instructions, cron, timezone, enabled, next_run_at, last_run_at, created_at, updated_at, publication_type)
	 VALUES ('active', '早间计划', 'a', '作者', 'user-a', '社区咖啡店', '给新手写。' || char(10) || '保留细节。', '0 9 * * *', 'Asia/Shanghai', 1, 40, 30, 10, 20, 'long_text'),
	 ('paused', '暂停计划', 'a', '作者', '', '只有关键词', '', '* * * * *', 'UTC', 0, NULL, NULL, 10, 20, 'image');
	 INSERT INTO publish_tasks
	 (id, account_id, account_name, user_id, kind, title, payload, fingerprint, request_id, protection_revision, status, created_at, updated_at)
	 VALUES ('task', 'a', '作者', 'user-a', 'publish', '标题', '{}', '{}', 'request', 7, 'running', 10, 20);
	 INSERT INTO schedule_runs
	 (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, snapshot, publish_task_id, retry_of_id)
	 VALUES ('failed', 'active', 'a', '作者', 'failed', 'finished', 10, 10, 11, '{ "keyword": "历史关键词" }', '', ''),
	 ('retry', 'active', 'a', '作者', 'publishing', 'publishing', 30, 30, NULL, '{ "keyword": "重试关键词", "instructions": "当时的要求", "user_id": "user-a" }', 'task', 'failed');`)
	require.NoError(t, err)
	queries := []string{
		`SELECT id, name, account_id, account_name, user_id, publication_type, cron, timezone, enabled, next_run_at, last_run_at, created_at, updated_at, deleted FROM scheduled_jobs ORDER BY id`,
		`SELECT * FROM schedule_runs ORDER BY id`, `SELECT * FROM publish_tasks ORDER BY id`,
		`SELECT * FROM drafts ORDER BY account_id`, `SELECT * FROM prompt_templates ORDER BY name`,
	}
	before := make([][][]any, len(queries))
	for i, query := range queries {
		before[i] = readRows(t, legacy, query)
	}
	require.NoError(t, legacy.Close())
	for range 2 {
		database, err := Open(path)
		require.NoError(t, err)
		var version, obsolete int
		require.NoError(t, database.QueryRow(`PRAGMA user_version`).Scan(&version))
		require.Equal(t, schemaVersion, version)
		require.NoError(t, database.QueryRow(`SELECT count(*) FROM pragma_table_info('scheduled_jobs') WHERE name IN ('keyword', 'instructions')`).Scan(&obsolete))
		require.Zero(t, obsolete)
		require.Equal(t, [][]any{{"active", "社区咖啡店\n\n给新手写。\n保留细节。"}, {"paused", "只有关键词"}}, readRows(t, database, `SELECT id, prompt FROM scheduled_jobs ORDER BY id`))
		for i, query := range queries {
			require.Equal(t, before[i], readRows(t, database, query), query)
		}
		require.NoError(t, database.Close())
	}
}

func TestUpgradeVersionEightDefaultsScheduleImageCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = legacy.Close() })
	legacySchema, _, found := strings.Cut(schemaSQL, "-- schema version 9")
	require.True(t, found)
	_, err = legacy.Exec(legacySchema)
	require.NoError(t, err)
	_, err = legacy.Exec(`
	 PRAGMA user_version = 8;
	 INSERT INTO accounts (id, name, seed, created_at, updated_at) VALUES ('a', '作者', 1, 1, 1);
	 INSERT INTO scheduled_jobs (id, name, account_id, account_name, prompt, publication_type, cron, timezone, created_at, updated_at)
	 VALUES ('a1', '图文', 'a', '作者', '咖啡', 'image', '* * * * *', 'UTC', 1, 1),
	 ('a2', '长文', 'a', '作者', '咖啡', 'long_text', '* * * * *', 'UTC', 1, 1);
	 INSERT INTO schedule_runs (id, schedule_id, account_id, account_name, status, stage, scheduled_at, started_at, finished_at, snapshot)
	 VALUES ('run', 'a1', 'a', '作者', 'failed', 'finished', 1, 1, 2, '{ "prompt": "旧提示词" }');`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	database, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	require.Equal(t, [][]any{{"a1", int64(1)}, {"a2", int64(0)}}, readRows(t, database, `SELECT id, image_count FROM scheduled_jobs ORDER BY id`))
	var raw string
	require.NoError(t, database.QueryRow(`SELECT snapshot FROM schedule_runs WHERE id = 'run'`).Scan(&raw))
	require.Equal(t, `{ "prompt": "旧提示词" }`, raw)
}
