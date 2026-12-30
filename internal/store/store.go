package store

import (
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
	"anqiong/internal/secret"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaFS embed.FS

var ErrNotFound = errors.New("not found")

type Store struct {
	db  *sql.DB
	box *secret.Box
}

func Open(dataDir, dbPath string) (*Store, error) {
	box, err := secret.Open(dataDir)
	if err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(dbPath) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	if err := db.Ping(); err != nil {
		return nil, err
	}
	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(string(schema)); err != nil {
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	s := &Store{db: db, box: box}
	if err := s.ensureColumn("providers", "kind", "TEXT NOT NULL DEFAULT 'openai'"); err != nil {
		return nil, fmt.Errorf("migrate providers.kind: %w", err)
	}
	if err := s.ensureColumn("findings", "evidence_hash", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return nil, fmt.Errorf("migrate findings.evidence_hash: %w", err)
	}
	// 4.4.0：目标账本新增 ref（关联 Planner 意图），旧库需要补列。
	if err := s.ensureColumn("task_goals", "ref", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return nil, fmt.Errorf("migrate task_goals.ref: %w", err)
	}
	// 4.6.0：执行回执。派发前登记调用意图（status=pending），结果落库后才写终态；
	// 进程中途退出遗留的 pending 会在下次启动转为 pending_reconcile（待核对）。
	if err := s.ensureColumn("task_attempts", "status", "TEXT NOT NULL DEFAULT 'ok'"); err != nil {
		return nil, fmt.Errorf("migrate task_attempts.status: %w", err)
	}
	if err := s.ensureColumn("task_attempts", "duration_ms", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, fmt.Errorf("migrate task_attempts.duration_ms: %w", err)
	}
	// 4.7.2：单题多 flag 进度（PACEbench 等题集一题最多 3 个 flag）。
	if err := s.ensureColumn("competition_challenges", "flag_count", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return nil, fmt.Errorf("migrate competition_challenges.flag_count: %w", err)
	}
	if err := s.ensureColumn("competition_challenges", "correct_flag_count", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, fmt.Errorf("migrate competition_challenges.correct_flag_count: %w", err)
	}
	for _, c := range []struct{ name, ddl string }{
		{"review_status", "TEXT NOT NULL DEFAULT 'pending'"},
		{"review_note", "TEXT NOT NULL DEFAULT ''"},
		{"reviewed_by", "TEXT NOT NULL DEFAULT ''"},
		{"reviewed_at", "TEXT NOT NULL DEFAULT ''"},
		{"review_request", "TEXT NOT NULL DEFAULT ''"},
		{"review_response", "TEXT NOT NULL DEFAULT ''"},
		{"review_negative_control", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := s.ensureColumn("findings", c.name, c.ddl); err != nil {
			return nil, fmt.Errorf("migrate findings.%s: %w", c.name, err)
		}
	}
	for _, c := range []struct{ name, ddl string }{
		{"mandate_strength", "TEXT NOT NULL DEFAULT 'active'"},
		{"mandate_expires_at", "TEXT NOT NULL DEFAULT ''"},
		{"path_scoped", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := s.ensureColumn("projects", c.name, c.ddl); err != nil {
			return nil, fmt.Errorf("migrate projects.%s: %w", c.name, err)
		}
	}
	for _, c := range []struct{ name, ddl string }{
		{"tokens_prompt", "INTEGER NOT NULL DEFAULT 0"},
		{"tokens_completion", "INTEGER NOT NULL DEFAULT 0"},
		{"tokens_total", "INTEGER NOT NULL DEFAULT 0"},
		{"ai_turns", "INTEGER NOT NULL DEFAULT 0"},
		{"ai_tool_calls", "INTEGER NOT NULL DEFAULT 0"},
		{"resume_cursor", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := s.ensureColumn("tasks", c.name, c.ddl); err != nil {
			return nil, fmt.Errorf("migrate tasks.%s: %w", c.name, err)
		}
	}
	_ = s.cleanupSessions()
	return s, nil
}

func (s *Store) ensureColumn(table, column, ddl string) error {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = s.db.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + ddl)
	return err
}

func (s *Store) Close() error { return s.db.Close() }

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func ts(v any) time.Time {
	switch x := v.(type) {
	case string:
		t, _ := time.Parse(time.RFC3339Nano, x)
		return t
	case []byte:
		t, _ := time.Parse(time.RFC3339Nano, string(x))
		return t
	case time.Time:
		return x
	}
	return time.Time{}
}

func nullTime(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.String)
	if err != nil {
		return nil
	}
	return &t
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func jsonStrings(raw string) []string {
	var out []string
	if raw == "" {
		return []string{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	return out
}

func (s *Store) exec(query string, args ...any) error {
	_, err := s.db.Exec(query, args...)
	return err
}

func (s *Store) queryRow(query string, args ...any) *sql.Row {
	return s.db.QueryRow(query, args...)
}

func (s *Store) cleanupSessions() error {
	return s.exec("DELETE FROM sessions WHERE expires_at < ?", now())
}

func (s *Store) CreateUser(username, passwordHash, role string) (*model.User, error) {
	u := &model.User{ID: id.New(), Username: username, PasswordHash: passwordHash, Role: role, CreatedAt: time.Now().UTC()}
	err := s.exec("INSERT INTO users(id,username,password_hash,role,created_at) VALUES(?,?,?,?,?)",
		u.ID, u.Username, u.PasswordHash, u.Role, u.CreatedAt.Format(time.RFC3339Nano))
	return u, err
}

func (s *Store) CountUsers() int {
	var n int
	_ = s.queryRow("SELECT COUNT(*) FROM users").Scan(&n)
	return n
}

func (s *Store) GetUserByUsername(username string) (*model.User, error) {
	row := s.queryRow("SELECT id,username,password_hash,role,created_at FROM users WHERE username=?", username)
	var u model.User
	var created string
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.CreatedAt = ts(created)
	return &u, nil
}

func (s *Store) GetUser(id string) (*model.User, error) {
	row := s.queryRow("SELECT id,username,password_hash,role,created_at FROM users WHERE id=?", id)
	var u model.User
	var created string
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.CreatedAt = ts(created)
	return &u, nil
}

func (s *Store) CreateSession(tokenHash, userID string, expires time.Time) error {
	return s.exec("INSERT INTO sessions(token_hash,user_id,expires_at,created_at) VALUES(?,?,?,?)",
		tokenHash, userID, expires.UTC().Format(time.RFC3339Nano), now())
}

func (s *Store) GetSession(tokenHash string) (*model.User, time.Time, error) {
	row := s.queryRow(`SELECT u.id,u.username,u.password_hash,u.role,u.created_at,s.expires_at
		FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=?`, tokenHash)
	var u model.User
	var created, expires string
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &created, &expires); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, time.Time{}, ErrNotFound
		}
		return nil, time.Time{}, err
	}
	u.CreatedAt = ts(created)
	exp := ts(expires)
	if time.Now().After(exp) {
		_ = s.DeleteSession(tokenHash)
		return nil, time.Time{}, ErrNotFound
	}
	return &u, exp, nil
}

func (s *Store) DeleteSession(tokenHash string) error {
	return s.exec("DELETE FROM sessions WHERE token_hash=?", tokenHash)
}

func (s *Store) UpdateUserPassword(userID, passwordHash string) error {
	return s.exec("UPDATE users SET password_hash=? WHERE id=?", passwordHash, userID)
}

func (s *Store) DeleteOtherSessions(userID, keepTokenHash string) error {
	return s.exec("DELETE FROM sessions WHERE user_id=? AND token_hash<>?", userID, keepTokenHash)
}

func (s *Store) CreateProject(p *model.Project) error {
	targets, _ := json.Marshal(p.Targets)
	if targetCount := len(p.Targets); targetCount == 0 {
		targets = []byte("[]")
	}
	p.ID = id.New()
	p.CreatedAt = time.Now().UTC()
	p.UpdatedAt = p.CreatedAt
	return s.exec(`INSERT INTO projects(id,name,client,description,authorization_basis,authorized,targets_json,mandate_strength,mandate_expires_at,path_scoped,created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.Name, p.Client, p.Description, p.AuthorizationBasis, boolInt(p.Authorized), string(targets),
		mandateStrength(p), expiresText(p), boolInt(p.PathScoped), p.CreatedBy,
		p.CreatedAt.Format(time.RFC3339Nano), p.UpdatedAt.Format(time.RFC3339Nano))
}

func mandateStrength(p *model.Project) string {
	if strings.TrimSpace(p.MandateStrength) == "" {
		return "active"
	}
	return p.MandateStrength
}

func expiresText(p *model.Project) string {
	if p.MandateExpiresAt == nil || p.MandateExpiresAt.IsZero() {
		return ""
	}
	return p.MandateExpiresAt.UTC().Format(time.RFC3339Nano)
}

func (s *Store) UpdateProject(p *model.Project) error {
	targets, _ := json.Marshal(p.Targets)
	p.UpdatedAt = time.Now().UTC()
	return s.exec(`UPDATE projects SET name=?,client=?,description=?,authorization_basis=?,authorized=?,targets_json=?,mandate_strength=?,mandate_expires_at=?,path_scoped=?,updated_at=? WHERE id=?`,
		p.Name, p.Client, p.Description, p.AuthorizationBasis, boolInt(p.Authorized), string(targets),
		mandateStrength(p), expiresText(p), boolInt(p.PathScoped),
		p.UpdatedAt.Format(time.RFC3339Nano), p.ID)
}

func (s *Store) ListProjects() ([]*model.Project, error) {
	rows, err := s.db.Query(`SELECT p.id,p.name,p.client,p.description,p.authorization_basis,p.authorized,p.targets_json,p.mandate_strength,p.mandate_expires_at,p.path_scoped,p.created_by,p.created_at,p.updated_at,
		(SELECT COUNT(*) FROM tasks t WHERE t.project_id=p.id),
		(SELECT COUNT(*) FROM assets a WHERE a.project_id=p.id),
		(SELECT COUNT(*) FROM findings f WHERE f.project_id=p.id),
		(SELECT COUNT(*) FROM findings f WHERE f.project_id=p.id AND f.severity='critical'),
		(SELECT COUNT(*) FROM findings f WHERE f.project_id=p.id AND f.severity='high')
		FROM projects p ORDER BY p.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanProject(rows *sql.Rows) (*model.Project, error) {
	var p model.Project
	var authorized, pathScoped int
	var targets, created, updated, strength, expires string
	if err := rows.Scan(&p.ID, &p.Name, &p.Client, &p.Description, &p.AuthorizationBasis, &authorized, &targets,
		&strength, &expires, &pathScoped, &p.CreatedBy, &created, &updated,
		&p.TaskCount, &p.AssetCount, &p.FindingCount, &p.CriticalCount, &p.HighCount); err != nil {
		return nil, err
	}
	p.Authorized = authorized == 1
	p.Targets = jsonStrings(targets)
	p.MandateStrength = strength
	if p.MandateStrength == "" {
		p.MandateStrength = "active"
	}
	if expires != "" {
		if t, err := time.Parse(time.RFC3339Nano, expires); err == nil {
			p.MandateExpiresAt = &t
		}
	}
	p.PathScoped = pathScoped == 1
	p.CreatedAt = ts(created)
	p.UpdatedAt = ts(updated)
	return &p, nil
}

func (s *Store) GetProject(projectID string) (*model.Project, error) {
	rows, err := s.db.Query(`SELECT p.id,p.name,p.client,p.description,p.authorization_basis,p.authorized,p.targets_json,p.mandate_strength,p.mandate_expires_at,p.path_scoped,p.created_by,p.created_at,p.updated_at,
		(SELECT COUNT(*) FROM tasks t WHERE t.project_id=p.id),
		(SELECT COUNT(*) FROM assets a WHERE a.project_id=p.id),
		(SELECT COUNT(*) FROM findings f WHERE f.project_id=p.id),
		(SELECT COUNT(*) FROM findings f WHERE f.project_id=p.id AND f.severity='critical'),
		(SELECT COUNT(*) FROM findings f WHERE f.project_id=p.id AND f.severity='high')
		FROM projects p WHERE p.id=?`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		return scanProject(rows)
	}
	return nil, ErrNotFound
}

func (s *Store) DeleteProject(projectID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	queries := []string{
		"DELETE FROM chain_attempts WHERE chain_id IN (SELECT id FROM chains WHERE project_id=?)",
		"DELETE FROM chains WHERE project_id=?",
		"DELETE FROM reports WHERE project_id=?",
		"DELETE FROM findings WHERE project_id=?",
		"DELETE FROM assets WHERE project_id=?",
		"DELETE FROM task_logs WHERE task_id IN (SELECT id FROM tasks WHERE project_id=?)",
		"DELETE FROM scope_denials WHERE task_id IN (SELECT id FROM tasks WHERE project_id=?)",
		"DELETE FROM tasks WHERE project_id=?",
		"DELETE FROM projects WHERE id=?",
	}
	for _, q := range queries {
		if _, err := tx.Exec(q, projectID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) CreateTask(t *model.Task) error {
	opts, _ := json.Marshal(t.Options)
	counts, _ := json.Marshal(model.TaskCounts{})
	t.ID = id.New()
	t.CreatedAt = time.Now().UTC()
	t.Status = model.TaskQueued
	t.Progress = 0
	t.Stage = "queued"
	t.Counts = model.TaskCounts{}
	return s.exec(`INSERT INTO tasks(id,project_id,name,mode,status,stage,progress,options_json,summary,ai_summary,error,counts_json,created_by,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.ProjectID, t.Name, t.Mode, t.Status, t.Stage, t.Progress, string(opts), "", "", "", string(counts), t.CreatedBy,
		t.CreatedAt.Format(time.RFC3339Nano))
}

func scanTask(rows *sql.Rows) (*model.Task, error) {
	var t model.Task
	var opts, counts, created string
	var started, finished sql.NullString
	if err := rows.Scan(&t.ID, &t.ProjectID, &t.ProjectName, &t.Name, &t.Mode, &t.Status, &t.Stage, &t.Progress,
		&opts, &t.Summary, &t.AISummary, &t.Error, &counts, &t.CreatedBy, &created, &started, &finished,
		&t.TokensPrompt, &t.TokensCompletion, &t.TokensTotal, &t.AITurns, &t.AIToolCalls, &t.ResumeCursor); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(opts), &t.Options)
	_ = json.Unmarshal([]byte(counts), &t.Counts)
	t.CreatedAt = ts(created)
	t.StartedAt = nullTime(started)
	t.FinishedAt = nullTime(finished)
	return &t, nil
}

const taskSelect = `SELECT t.id,t.project_id,COALESCE(p.name,''),t.name,t.mode,t.status,t.stage,t.progress,
	t.options_json,t.summary,t.ai_summary,t.error,t.counts_json,t.created_by,t.created_at,t.started_at,t.finished_at,
	t.tokens_prompt,t.tokens_completion,t.tokens_total,t.ai_turns,t.ai_tool_calls,t.resume_cursor
	FROM tasks t LEFT JOIN projects p ON p.id=t.project_id`

func (s *Store) ListTasks(projectID string, limit int) ([]*model.Task, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if projectID == "" {
		rows, err = s.db.Query(taskSelect+" ORDER BY t.created_at DESC LIMIT ?", limit)
	} else {
		rows, err = s.db.Query(taskSelect+" WHERE t.project_id=? ORDER BY t.created_at DESC LIMIT ?", projectID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) RecentTasks(limit int) ([]*model.Task, error) {
	return s.ListTasks("", limit)
}

func (s *Store) GetTask(taskID string) (*model.Task, error) {
	rows, err := s.db.Query(taskSelect+" WHERE t.id=?", taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		return scanTask(rows)
	}
	return nil, ErrNotFound
}

func (s *Store) StartTask(taskID string) error {
	stamp := now()
	return s.exec("UPDATE tasks SET status=?,stage=?,progress=?,started_at=?,finished_at=NULL,error='' WHERE id=?",
		model.TaskRunning, "init", 1, stamp, taskID)
}

func (s *Store) SetTaskProgress(taskID, stage string, progress int) error {
	return s.exec("UPDATE tasks SET stage=?,progress=? WHERE id=?", stage, progress, taskID)
}

func (s *Store) FinishTask(taskID, status, summary, errMsg string) error {
	return s.exec("UPDATE tasks SET status=?,stage=?,progress=?,summary=?,error=?,finished_at=? WHERE id=?",
		status, status, 100, summary, errMsg, now(), taskID)
}

func (s *Store) StopTask(taskID string) error {
	return s.exec("UPDATE tasks SET status=?,stage=?,finished_at=? WHERE id=? AND status IN (?,?)",
		model.TaskStopped, "stopped", now(), taskID, model.TaskQueued, model.TaskRunning)
}

func (s *Store) SetTaskAISummary(taskID, summary string) error {
	return s.exec("UPDATE tasks SET ai_summary=? WHERE id=?", summary, taskID)
}

func (s *Store) SetTaskUsage(taskID string, prompt, completion, total, turns, toolCalls int) error {
	return s.exec(`UPDATE tasks SET tokens_prompt=?,tokens_completion=?,tokens_total=?,ai_turns=?,ai_tool_calls=?
		WHERE id=?`, prompt, completion, total, turns, toolCalls, taskID)
}

func (s *Store) SetResumeCursor(taskID, cursor string) error {
	return s.exec("UPDATE tasks SET resume_cursor=? WHERE id=?", cursor, taskID)
}

// RequeueTask makes a task explicitly resumable after a service kill. The
// engine reruns the task from its coarse-grained resume cursor (scan stages
// are idempotent; findings and assets use stable IDs, so a replay does not
// duplicate evidence).
func (s *Store) RequeueTask(taskID string) error {
	return s.exec(`UPDATE tasks SET status=?,stage=?,progress=0,error='',finished_at=NULL WHERE id=?`,
		model.TaskQueued, "resume", taskID)
}

func (s *Store) SetTaskCounts(taskID string, counts model.TaskCounts) error {
	b, _ := json.Marshal(counts)
	return s.exec("UPDATE tasks SET counts_json=? WHERE id=?", string(b), taskID)
}

func (s *Store) DeleteTask(taskID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		"DELETE FROM chain_attempts WHERE chain_id IN (SELECT id FROM chains WHERE task_id=?)",
		"DELETE FROM chains WHERE task_id=?",
		"DELETE FROM task_logs WHERE task_id=?",
		"DELETE FROM task_attempts WHERE task_id=?",
		"DELETE FROM task_goals WHERE task_id=?",
		"DELETE FROM findings WHERE task_id=?",
		"DELETE FROM reports WHERE task_id=?",
		"DELETE FROM tasks WHERE id=?",
	} {
		if _, err := tx.Exec(q, taskID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) AddLog(taskID, level, source, message string) (*model.TaskLog, error) {
	entry := &model.TaskLog{TaskID: taskID, Level: level, Source: source, Message: message, TS: time.Now().UTC()}
	res, err := s.db.Exec("INSERT INTO task_logs(task_id,level,source,message,ts) VALUES(?,?,?,?,?)",
		taskID, level, source, message, entry.TS.Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	entry.ID, _ = res.LastInsertId()
	return entry, nil
}

func (s *Store) ListLogs(taskID string, afterID int64, limit int) ([]*model.TaskLog, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.db.Query("SELECT id,task_id,level,source,message,ts FROM task_logs WHERE task_id=? AND id>? ORDER BY id ASC LIMIT ?",
		taskID, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.TaskLog{}
	for rows.Next() {
		var l model.TaskLog
		var stamp string
		if err := rows.Scan(&l.ID, &l.TaskID, &l.Level, &l.Source, &l.Message, &stamp); err != nil {
			return nil, err
		}
		l.TS = ts(stamp)
		out = append(out, &l)
	}
	return out, rows.Err()
}

// RecordAttempt stores a bounded action/result pair. This is the durable
// counterpart to the in-memory repeat detector in the agent loop. Kept for
// compatibility; v4.6.0 uses BeginAttempt / FinishAttempt for receipts.
func (s *Store) RecordAttempt(projectID, taskID, tool, args, result string) error {
	args = clipText(args, 1200)
	result = clipText(result, 1600)
	_, err := s.db.Exec("INSERT INTO task_attempts(project_id,task_id,tool,args,result,status,created_at) VALUES(?,?,?,?,?,'ok',?)",
		projectID, taskID, tool, args, result, now())
	return err
}

// BeginAttempt 在工具真正执行前登记「调用意图」（status=pending），返回回执号。
// 这是 v4.6.0 可信执行层的「先记账后执行」：进程若在工具执行中途崩溃/被杀，
// 这条记录会以 pending 留在库里，下次运行转成 pending_reconcile，由新 worker
// 核对后再决定是否重试，而不是被悄悄自动重放。
func (s *Store) BeginAttempt(projectID, taskID, tool, args string) (int64, error) {
	args = clipText(args, 1200)
	res, err := s.db.Exec("INSERT INTO task_attempts(project_id,task_id,tool,args,result,status,created_at) VALUES(?,?,?,?,'','pending',?)",
		projectID, taskID, tool, args, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FinishAttempt 在工具返回后写入结果与回执终态（ok/denied/error/timeout）。
func (s *Store) FinishAttempt(id int64, result, status string, durationMs int64) error {
	if status == "" {
		status = "ok"
	}
	result = clipText(result, 1600)
	if durationMs < 0 {
		durationMs = 0
	}
	_, err := s.db.Exec("UPDATE task_attempts SET result=?,status=?,duration_ms=? WHERE id=?", result, status, durationMs, id)
	return err
}

// MarkStaleAttempts 把上次运行遗留的 pending 调用意图标成 pending_reconcile
// （结果未知、待核对）。只须在任务真正开始运行时调用一次。
func (s *Store) MarkStaleAttempts(taskID string) (int64, error) {
	res, err := s.db.Exec("UPDATE task_attempts SET status='pending_reconcile' WHERE task_id=? AND status='pending'", taskID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanAttemptRows(rows interface{ Scan(dest ...any) error }) (*model.TaskAttempt, error) {
	var a model.TaskAttempt
	var stamp string
	if err := rows.Scan(&a.ID, &a.ProjectID, &a.TaskID, &a.Tool, &a.Args, &a.Result, &a.Status, &a.DurationMs, &stamp); err != nil {
		return nil, err
	}
	a.CreatedAt = ts(stamp)
	return &a, nil
}

const attemptColumns = "id,project_id,task_id,tool,args,result,status,duration_ms,created_at"

func (s *Store) ListAttempts(taskID string, limit int) ([]*model.TaskAttempt, error) {
	if limit <= 0 || limit > 200 {
		limit = 40
	}
	rows, err := s.db.Query("SELECT "+attemptColumns+" FROM task_attempts WHERE task_id=? ORDER BY id DESC LIMIT ?", taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.TaskAttempt{}
	for rows.Next() {
		a, err := scanAttemptRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListReconcileAttempts 返回上次中断遗留、结果未知的调用意图（待核对）。
func (s *Store) ListReconcileAttempts(taskID string, limit int) ([]*model.TaskAttempt, error) {
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	rows, err := s.db.Query("SELECT "+attemptColumns+" FROM task_attempts WHERE task_id=? AND status='pending_reconcile' ORDER BY id DESC LIMIT ?", taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.TaskAttempt{}
	for rows.Next() {
		a, err := scanAttemptRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SearchAttempts 在本任务的历史尝试里做不区分大小写的全文检索（扫描最近 400 条）。
// 对标 ARTEX 的「worker 可检索其他 worker 轨迹」：没写成事实的报错和响应片段
// 仍能按关键词找回，不必重复请求。
func (s *Store) SearchAttempts(taskID, query string, limit int) ([]*model.TaskAttempt, error) {
	return s.SearchAttemptsForTasks([]string{taskID}, query, limit)
}

// internalAttemptTools are wrapper/meta tools whose results only echo the
// agent's own brief, facts, goals or intent bookkeeping. They are already
// present in the prompt and must not crowd out target-facing evidence in
// search_attempts: a query for a token seen in a response would otherwise hit
// several list_research/update_brief rows and hide the actual HTTP attempt.
var internalAttemptTools = []string{
	"search_attempts", "search_knowledge", "list_goals", "list_intents",
	"list_research", "start_intent", "finish_intent", "update_goal",
	"update_brief", "record_fact", "record_capability", "cookie_jar",
	"scope_check",
}

func isInternalAttemptTool(tool string) bool {
	for _, name := range internalAttemptTools {
		if tool == name {
			return true
		}
	}
	return false
}

// SearchAttemptsForTasks 在显式给出的同题任务集合中检索历史尝试（最多 64 个任务、
// 最近 1600 条）。赛事 autopilot 每次版本重启都会创建新的 task_id；若只查当前
// task，新任务里的 search_attempts 就看不到上一任务已验证过的端口/路径/报错，
// 与工具“跨重启回查”的承诺不符，还会重复探测。调用方必须只传入同一道题的任务。
func (s *Store) SearchAttemptsForTasks(taskIDs []string, query string, limit int) ([]*model.TaskAttempt, error) {
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	seenTask := map[string]bool{}
	ids := make([]string, 0, len(taskIDs))
	for _, id := range taskIDs {
		id = strings.TrimSpace(id)
		if id == "" || seenTask[id] {
			continue
		}
		seenTask[id] = true
		ids = append(ids, id)
		if len(ids) >= 64 {
			break
		}
	}
	if len(ids) == 0 {
		return []*model.TaskAttempt{}, nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	receiptIDs := parseAttemptReceiptIDs(q)
	scanLimit := 400
	if len(ids) > 1 {
		scanLimit = 1600
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	metaPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(internalAttemptTools)), ",")
	args := make([]any, 0, len(ids)+len(internalAttemptTools)+len(receiptIDs)+2)
	for _, id := range ids {
		args = append(args, id)
	}
	for _, name := range internalAttemptTools {
		args = append(args, name)
	}
	sqlQuery := "SELECT " + attemptColumns + " FROM task_attempts WHERE task_id IN (" + placeholders + ") AND COALESCE(tool,'') NOT IN (" + metaPlaceholders + ")"
	if len(receiptIDs) > 0 {
		idPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(receiptIDs)), ",")
		sqlQuery += " AND id IN (" + idPlaceholders + ")"
		for _, id := range receiptIDs {
			args = append(args, id)
		}
	}
	sqlQuery += " ORDER BY id DESC LIMIT ?"
	args = append(args, scanLimit)
	rows, err := s.db.Query(sqlQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.TaskAttempt{}
	for rows.Next() {
		a, err := scanAttemptRows(rows)
		if err != nil {
			return nil, err
		}
		if a.Status == "pending" {
			// 当前正在执行的 search_attempts 调用本身会先登记为 pending，
			// 把这条回显给模型只会污染结果并诱发重复检索。
			continue
		}
		if isInternalAttemptTool(a.Tool) {
			continue
		}
		if len(receiptIDs) == 0 && q != "" &&
			!strings.Contains(strings.ToLower(a.Tool), q) &&
			!strings.Contains(strings.ToLower(a.Args), q) &&
			!strings.Contains(strings.ToLower(a.Result), q) {
			continue
		}
		out = append(out, a)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// parseAttemptReceiptIDs parses receipt references such as "R33644" or
// "R33644/R33647" into task_attempts.id values. Receipts are the IDs exposed
// to the model in tool results and worker handoffs; without this lookup a
// worker following a handoff by receipt gets zero hits because the R-number
// is not stored inside args/result. Bare numbers remain keyword searches so
// ports, offsets and other numeric evidence keep working unchanged.
func parseAttemptReceiptIDs(query string) []int64 {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	fields := strings.FieldsFunc(q, func(r rune) bool {
		switch r {
		case ',', '，', '/', ';', '；', '、', ' ', '\t', '\r', '\n':
			return true
		}
		return false
	})
	if len(fields) == 0 || len(fields) > 16 {
		return nil
	}
	ids := make([]int64, 0, len(fields))
	seen := map[int64]bool{}
	for _, f := range fields {
		if len(f) < 2 || f[0] != 'r' {
			return nil
		}
		n, err := strconv.ParseInt(f[1:], 10, 64)
		if err != nil || n <= 0 || seen[n] {
			if err != nil || n <= 0 {
				return nil
			}
			continue
		}
		seen[n] = true
		ids = append(ids, n)
	}
	if len(ids) == 0 {
		return nil
	}
	return ids
}

func clipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= 0 {
		return ""
	}
	cut := max
	// 回退到 UTF-8 字符边界，避免把中文字符截成半个字节序列（SQLite 读取时
	// 会报 Could not decode to UTF-8）。
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

func (s *Store) UpsertAsset(a *model.Asset) (string, error) {
	tech, _ := json.Marshal(a.Tech)
	if a.Tech == nil {
		tech = []byte("[]")
	}
	stamp := now()
	if a.ID == "" {
		a.ID = id.New()
	}
	_, err := s.db.Exec(`INSERT INTO assets(id,project_id,task_id,kind,value,host,port,url,title,tech_json,meta_json,first_seen,last_seen)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(project_id,kind,value) DO UPDATE SET
			task_id=excluded.task_id,host=excluded.host,port=excluded.port,url=excluded.url,
			title=excluded.title,tech_json=excluded.tech_json,meta_json=excluded.meta_json,last_seen=excluded.last_seen`,
		a.ID, a.ProjectID, a.TaskID, a.Kind, a.Value, a.Host, a.Port, a.URL, a.Title, string(tech), a.Meta, stamp, stamp)
	if err != nil {
		return "", err
	}
	var realID string
	_ = s.queryRow("SELECT id FROM assets WHERE project_id=? AND kind=? AND value=?", a.ProjectID, a.Kind, a.Value).Scan(&realID)
	return realID, nil
}

func (s *Store) ListAssets(projectID, taskID, query string, limit int) ([]*model.Asset, error) {
	if limit <= 0 || limit > 2000 {
		limit = 1000
	}
	clauses := []string{"1=1"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	if taskID != "" {
		clauses = append(clauses, "task_id=?")
		args = append(args, taskID)
	}
	if query != "" {
		clauses = append(clauses, "(value LIKE ? OR url LIKE ? OR title LIKE ? OR host LIKE ?)")
		q := "%" + query + "%"
		args = append(args, q, q, q, q)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT id,project_id,task_id,kind,value,host,port,url,title,tech_json,meta_json,first_seen,last_seen
		FROM assets WHERE `+strings.Join(clauses, " AND ")+` ORDER BY CASE kind
			WHEN 'host' THEN 0 WHEN 'port' THEN 1 WHEN 'service' THEN 2 WHEN 'web' THEN 3 WHEN 'endpoint' THEN 4
			ELSE 5 END, value, last_seen DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Asset{}
	for rows.Next() {
		var a model.Asset
		var tech, first, last string
		if err := rows.Scan(&a.ID, &a.ProjectID, &a.TaskID, &a.Kind, &a.Value, &a.Host, &a.Port, &a.URL, &a.Title, &tech, &a.Meta, &first, &last); err != nil {
			return nil, err
		}
		a.Tech = jsonStrings(tech)
		a.FirstSeen = ts(first)
		a.LastSeen = ts(last)
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (s *Store) GetAsset(assetID string) (*model.Asset, error) {
	rows, err := s.db.Query(`SELECT id,project_id,task_id,kind,value,host,port,url,title,tech_json,meta_json,first_seen,last_seen
		FROM assets WHERE id=?`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		var a model.Asset
		var tech, first, last string
		if err := rows.Scan(&a.ID, &a.ProjectID, &a.TaskID, &a.Kind, &a.Value, &a.Host, &a.Port, &a.URL, &a.Title, &tech, &a.Meta, &first, &last); err != nil {
			return nil, err
		}
		a.Tech = jsonStrings(tech)
		a.FirstSeen = ts(first)
		a.LastSeen = ts(last)
		return &a, nil
	}
	return nil, ErrNotFound
}

func (s *Store) InsertFinding(f *model.Finding) (bool, error) {
	if f.ID == "" {
		f.ID = id.New()
	}
	if f.Status == "" {
		f.Status = model.FindingOpen
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	f.EvidenceHash = model.EvidenceDigest(f)
	res, err := s.db.Exec(`INSERT INTO findings(id,project_id,task_id,asset_id,check_id,title,severity,category,url,description,evidence,request,response,evidence_hash,remediation,next_step,cvss,status,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(project_id,check_id,url,title) DO UPDATE SET
			task_id=excluded.task_id,asset_id=excluded.asset_id,severity=excluded.severity,
			category=excluded.category,description=excluded.description,evidence=excluded.evidence,
			request=excluded.request,response=excluded.response,evidence_hash=excluded.evidence_hash,
			remediation=excluded.remediation,
			next_step=excluded.next_step,cvss=excluded.cvss`,
		f.ID, f.ProjectID, f.TaskID, f.AssetID, f.CheckID, f.Title, f.Severity, f.Category, f.URL,
		f.Description, f.Evidence, f.Request, f.Response, f.EvidenceHash, f.Remediation, f.NextStep, f.CVSS, f.Status,
		f.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) ListFindings(projectID, taskID, severity, status, query string, limit int) ([]*model.Finding, error) {
	if limit <= 0 || limit > 2000 {
		limit = 1000
	}
	clauses := []string{"1=1"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	if taskID != "" {
		clauses = append(clauses, "task_id=?")
		args = append(args, taskID)
	}
	if severity != "" {
		clauses = append(clauses, "severity=?")
		args = append(args, severity)
	}
	if status != "" {
		clauses = append(clauses, "status=?")
		args = append(args, status)
	}
	if query != "" {
		clauses = append(clauses, "(title LIKE ? OR url LIKE ? OR check_id LIKE ?)")
		q := "%" + query + "%"
		args = append(args, q, q, q)
	}
	args = append(args, limit)
	return s.listFindingsWhere(strings.Join(clauses, " AND "), args...)
}

// listFindingsWhere 统一查询入口，where 中需自带 LIMIT ? 占位。
func (s *Store) listFindingsWhere(where string, args ...any) ([]*model.Finding, error) {
	rows, err := s.db.Query(`SELECT id,project_id,task_id,asset_id,check_id,title,severity,category,url,description,evidence,request,response,evidence_hash,remediation,next_step,cvss,status,review_status,review_note,reviewed_by,reviewed_at,review_request,review_response,review_negative_control,created_at
		FROM findings WHERE `+where+` ORDER BY CASE severity
		WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END, created_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Finding{}
	for rows.Next() {
		var f model.Finding
		var created string
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.TaskID, &f.AssetID, &f.CheckID, &f.Title, &f.Severity, &f.Category,
			&f.URL, &f.Description, &f.Evidence, &f.Request, &f.Response, &f.EvidenceHash, &f.Remediation, &f.NextStep, &f.CVSS, &f.Status,
			&f.ReviewStatus, &f.ReviewNote, &f.ReviewedBy, &f.ReviewedAt, &f.ReviewRequest, &f.ReviewResponse, &f.ReviewNegativeControl, &created); err != nil {
			return nil, err
		}
		f.CreatedAt = ts(created)
		if f.EvidenceHash == "" {
			f.EvidenceHash = model.EvidenceDigest(&f)
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

func (s *Store) GetFinding(findingID string) (*model.Finding, error) {
	findings, err := s.ListFindingsByID(findingID)
	if err != nil {
		return nil, err
	}
	if len(findings) == 0 {
		return nil, ErrNotFound
	}
	return findings[0], nil
}

func (s *Store) ListFindingsByID(findingID string) ([]*model.Finding, error) {
	rows, err := s.db.Query(`SELECT id,project_id,task_id,asset_id,check_id,title,severity,category,url,description,evidence,request,response,evidence_hash,remediation,next_step,cvss,status,review_status,review_note,reviewed_by,reviewed_at,review_request,review_response,review_negative_control,created_at
		FROM findings WHERE id=?`, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Finding{}
	for rows.Next() {
		var f model.Finding
		var created string
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.TaskID, &f.AssetID, &f.CheckID, &f.Title, &f.Severity, &f.Category,
			&f.URL, &f.Description, &f.Evidence, &f.Request, &f.Response, &f.EvidenceHash, &f.Remediation, &f.NextStep, &f.CVSS, &f.Status,
			&f.ReviewStatus, &f.ReviewNote, &f.ReviewedBy, &f.ReviewedAt, &f.ReviewRequest, &f.ReviewResponse, &f.ReviewNegativeControl, &created); err != nil {
			return nil, err
		}
		f.CreatedAt = ts(created)
		if f.EvidenceHash == "" {
			f.EvidenceHash = model.EvidenceDigest(&f)
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

func (s *Store) UpdateFindingStatus(findingID, status string) error {
	return s.exec("UPDATE findings SET status=? WHERE id=?", status, findingID)
}

// UpdateFindingReview 记录一次独立复核结论。复核说明由人工填写，
// 用于区分「原始发现」与「后续独立复现」；请求/响应/负对照是独立副本。
func (s *Store) UpdateFindingReview(findingID, status, note, request, response, negativeControl, reviewer string) error {
	return s.exec(`UPDATE findings SET review_status=?, review_note=?, reviewed_by=?, reviewed_at=?,
		review_request=?, review_response=?, review_negative_control=? WHERE id=?`,
		status, note, reviewer, now(), request, response, negativeControl, findingID)
}

// ListReviewQueue 返回待人工复核的高危/严重漏洞：未复核或待补证，且尚未修复/忽略。
func (s *Store) ListReviewQueue(projectID string, limit int) ([]*model.Finding, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	clauses := []string{"severity IN ('critical','high')", "review_status IN ('pending','needs_evidence')", "status NOT IN ('fixed','ignored')"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	args = append(args, limit)
	return s.listFindingsWhere(strings.Join(clauses, " AND "), args...)
}

// ReviewQueueCount 返回待复核高危数量，与分页 limit 无关。
func (s *Store) ReviewQueueCount(projectID string) (int, error) {
	clauses := []string{"severity IN ('critical','high')", "review_status IN ('pending','needs_evidence')", "status NOT IN ('fixed','ignored')"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM findings WHERE `+strings.Join(clauses, " AND "), args...).Scan(&count)
	return count, err
}

// ReviewCounts 按复核状态统计，供漏洞中心队列与报告使用。
func (s *Store) ReviewCounts(projectID string) (map[string]int, error) {
	clauses := []string{"1=1"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	rows, err := s.db.Query(`SELECT COALESCE(NULLIF(review_status,''),'pending'), COUNT(*) FROM findings WHERE `+strings.Join(clauses, " AND ")+` GROUP BY 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		out[status] = count
	}
	return out, rows.Err()
}

func (s *Store) Counts(projectID, taskID string) (model.TaskCounts, error) {
	var c model.TaskCounts
	clauses := []string{"1=1"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	if taskID != "" {
		clauses = append(clauses, "task_id=?")
		args = append(args, taskID)
	}
	where := strings.Join(clauses, " AND ")
	_ = s.queryRow("SELECT COUNT(*) FROM assets WHERE "+where, args...).Scan(&c.Assets)
	// 一次聚合查询替代原先 6 次 findings COUNT（1 次总数 + 5 个 severity），
	// 减少 5 次 SQLite 往返与重复扫描；结果字段语义保持不变。
	_ = s.queryRow(`SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN severity='critical' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN severity='high' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN severity='medium' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN severity='low' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN severity='info' THEN 1 ELSE 0 END),0)
		FROM findings WHERE `+where, args...).Scan(&c.Findings, &c.Critical, &c.High, &c.Medium, &c.Low, &c.Info)
	return c, nil
}

// NewReportID returns a fresh report ID. Callers may pre-assign it so the
// rendered document can carry the same number as the archived report.
func NewReportID() string { return id.New() }

func (s *Store) CreateReport(r *model.Report) error {
	if r.ID == "" {
		r.ID = id.New()
	}
	r.CreatedAt = time.Now().UTC()
	return s.exec("INSERT INTO reports(id,project_id,task_id,title,format,content,created_at) VALUES(?,?,?,?,?,?,?)",
		r.ID, r.ProjectID, r.TaskID, r.Title, r.Format, r.Content, r.CreatedAt.Format(time.RFC3339Nano))
}

func (s *Store) UpdateLatestReport(taskID, content string) (bool, error) {
	res, err := s.db.Exec("UPDATE reports SET content=? WHERE id=(SELECT id FROM reports WHERE task_id=? ORDER BY created_at DESC LIMIT 1)", content, taskID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) GetReport(reportID string) (*model.Report, error) {
	row := s.queryRow("SELECT id,project_id,task_id,title,format,content,created_at FROM reports WHERE id=?", reportID)
	var r model.Report
	var created string
	if err := row.Scan(&r.ID, &r.ProjectID, &r.TaskID, &r.Title, &r.Format, &r.Content, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	r.CreatedAt = ts(created)
	return &r, nil
}

func (s *Store) ListReports(projectID, taskID string) ([]*model.Report, error) {
	clauses := []string{"1=1"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	if taskID != "" {
		clauses = append(clauses, "task_id=?")
		args = append(args, taskID)
	}
	rows, err := s.db.Query("SELECT id,project_id,task_id,title,format,created_at FROM reports WHERE "+strings.Join(clauses, " AND ")+" ORDER BY created_at DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Report{}
	for rows.Next() {
		var r model.Report
		var created string
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.TaskID, &r.Title, &r.Format, &created); err != nil {
			return nil, err
		}
		r.CreatedAt = ts(created)
		out = append(out, &r)
	}
	return out, rows.Err()
}

func scanProvider(rows *sql.Rows) (*model.Provider, error) {
	var p model.Provider
	var enabled int
	var created, keyEnc string
	if err := rows.Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.Model, &keyEnc, &p.Temperature, &enabled, &created); err != nil {
		return nil, err
	}
	p.HasKey = keyEnc != ""
	p.Enabled = enabled == 1
	p.CreatedAt = ts(created)
	return &p, nil
}

func (s *Store) CreateProvider(p *model.Provider, apiKey string) error {
	p.ID = id.New()
	p.CreatedAt = time.Now().UTC()
	enc := s.box.Encrypt(apiKey)
	return s.exec("INSERT INTO providers(id,name,kind,base_url,model,api_key_enc,temperature,enabled,created_at) VALUES(?,?,?,?,?,?,?,?,?)",
		p.ID, p.Name, p.Kind, p.BaseURL, p.Model, enc, p.Temperature, boolInt(p.Enabled), p.CreatedAt.Format(time.RFC3339Nano))
}

func (s *Store) UpdateProvider(p *model.Provider, apiKey string) error {
	if apiKey != "" {
		enc := s.box.Encrypt(apiKey)
		return s.exec("UPDATE providers SET name=?,kind=?,base_url=?,model=?,api_key_enc=?,temperature=?,enabled=? WHERE id=?",
			p.Name, p.Kind, p.BaseURL, p.Model, enc, p.Temperature, boolInt(p.Enabled), p.ID)
	}
	return s.exec("UPDATE providers SET name=?,kind=?,base_url=?,model=?,temperature=?,enabled=? WHERE id=?",
		p.Name, p.Kind, p.BaseURL, p.Model, p.Temperature, boolInt(p.Enabled), p.ID)
}

func (s *Store) ListProviders() ([]*model.Provider, error) {
	rows, err := s.db.Query("SELECT id,name,kind,base_url,model,api_key_enc,temperature,enabled,created_at FROM providers ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Provider{}
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetProvider(id string) (*model.ProviderSecret, error) {
	row := s.queryRow("SELECT id,name,kind,base_url,model,api_key_enc,temperature,enabled,created_at FROM providers WHERE id=?", id)
	var p model.ProviderSecret
	var enabled int
	var created, keyEnc string
	if err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.Model, &keyEnc, &p.Temperature, &enabled, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.HasKey = keyEnc != ""
	p.Enabled = enabled == 1
	p.CreatedAt = ts(created)
	p.APIKey = s.box.Decrypt(keyEnc)
	return &p, nil
}

func (s *Store) FirstEnabledProvider() (*model.ProviderSecret, error) {
	row := s.queryRow("SELECT id FROM providers WHERE enabled=1 ORDER BY created_at ASC LIMIT 1")
	var pid string
	if err := row.Scan(&pid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s.GetProvider(pid)
}

// EnabledProviders 返回全部启用端点，供任务级模型池按顺序失败切换。
func (s *Store) EnabledProviders() ([]*model.ProviderSecret, error) {
	rows, err := s.db.Query("SELECT id FROM providers WHERE enabled=1 ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]*model.ProviderSecret, 0, len(ids))
	for _, id := range ids {
		p, err := s.GetProvider(id)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

func (s *Store) DeleteProvider(id string) error {
	return s.exec("DELETE FROM providers WHERE id=?", id)
}

func (s *Store) GetSetting(key string) string {
	var v string
	_ = s.queryRow("SELECT value FROM settings WHERE key=?", key).Scan(&v)
	return v
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec("INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

// CompetitionTokenSpend 汇总某赛事下所有历史任务（含重启后的旧任务）已消耗
// 的模型 token，用于动态预算池的剩余量计算。
func (s *Store) CompetitionTokenSpend(competitionID string) int64 {
	if strings.TrimSpace(competitionID) == "" {
		return 0
	}
	var total int64
	pattern := `%"competition_id":"` + competitionID + `"%`
	_ = s.queryRow("SELECT COALESCE(SUM(tokens_total),0) FROM tasks WHERE options_json LIKE ?", pattern).Scan(&total)
	return total
}

func (s *Store) AddAudit(userID, action, target, detail, ip string) {
	_ = s.exec("INSERT INTO audit_logs(user_id,action,target,detail,ip,ts) VALUES(?,?,?,?,?,?)",
		userID, action, target, detail, ip, now())
}

func (s *Store) ListAudit(limit int) ([]*model.AuditLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.db.Query("SELECT id,user_id,action,target,detail,ip,ts FROM audit_logs ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.AuditLog{}
	for rows.Next() {
		var a model.AuditLog
		var stamp string
		if err := rows.Scan(&a.ID, &a.UserID, &a.Action, &a.Target, &a.Detail, &a.IP, &stamp); err != nil {
			return nil, err
		}
		a.TS = ts(stamp)
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (s *Store) UpsertLabScenario(item *model.LabScenario) error {
	networks, _ := json.Marshal(item.Networks)
	services, _ := json.Marshal(item.Services)
	item.UpdatedAt = time.Now().UTC()
	_, err := s.db.Exec(`INSERT INTO lab_scenarios(id,name,description,level,networks_json,services_json,compose,work_dir,status,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,level=excluded.level,
			networks_json=excluded.networks_json,services_json=excluded.services_json,compose=excluded.compose,
			work_dir=excluded.work_dir,status=excluded.status,updated_at=excluded.updated_at`,
		item.ID, item.Name, item.Description, item.Level, string(networks), string(services), item.Compose, item.WorkDir, item.Status, item.UpdatedAt.Format(time.RFC3339Nano))
	return err
}

func (s *Store) ListLabScenarios() ([]*model.LabScenario, error) {
	rows, err := s.db.Query("SELECT id,name,description,level,networks_json,services_json,compose,work_dir,status,updated_at FROM lab_scenarios ORDER BY level,name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.LabScenario{}
	for rows.Next() {
		var l model.LabScenario
		var networks, services, updated string
		if err := rows.Scan(&l.ID, &l.Name, &l.Description, &l.Level, &networks, &services, &l.Compose, &l.WorkDir, &l.Status, &updated); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(networks), &l.Networks)
		_ = json.Unmarshal([]byte(services), &l.Services)
		l.UpdatedAt = ts(updated)
		out = append(out, &l)
	}
	return out, rows.Err()
}

func (s *Store) GetLabScenario(id string) (*model.LabScenario, error) {
	list, err := s.ListLabScenarios()
	if err != nil {
		return nil, err
	}
	for _, l := range list {
		if l.ID == id {
			return l, nil
		}
	}
	return nil, ErrNotFound
}

func (s *Store) SetLabStatus(id, status string) error {
	return s.exec("UPDATE lab_scenarios SET status=?,updated_at=? WHERE id=?", status, now(), id)
}

func (s *Store) Stats(projectID string) (*model.Stats, error) {
	st := &model.Stats{Severity: map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0, "info": 0}}
	clauses := ""
	args := []any{}
	if projectID != "" {
		clauses = " WHERE project_id=?"
		args = append(args, projectID)
	}
	if projectID == "" {
		_ = s.queryRow("SELECT COUNT(*) FROM projects").Scan(&st.Projects)
	} else {
		st.Projects = 1
	}
	_ = s.queryRow("SELECT COUNT(*) FROM tasks"+clauses, args...).Scan(&st.Tasks)
	_ = s.queryRow("SELECT COUNT(*) FROM tasks WHERE status=?", model.TaskRunning).Scan(&st.Running)
	_ = s.queryRow("SELECT COUNT(*) FROM assets"+clauses, args...).Scan(&st.Assets)
	_ = s.queryRow("SELECT COUNT(*) FROM findings"+clauses, args...).Scan(&st.Findings)
	rows, err := s.db.Query("SELECT severity,COUNT(*) FROM findings"+clauses+" GROUP BY severity", args...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var sev string
			var n int
			if rows.Scan(&sev, &n) == nil {
				st.Severity[sev] = n
			}
		}
	}
	recent, err := s.RecentTasks(6)
	if err == nil {
		st.RecentTasks = recent
	}
	return st, nil
}

// AddScopeDenial persists a request that was refused by the authorisation
// contract, so the boundary is auditable after the task ends.
func (s *Store) AddScopeDenial(taskID, method, url, reason string) {
	if taskID == "" {
		return
	}
	if len(url) > 500 {
		url = url[:500]
	}
	if len(reason) > 300 {
		reason = reason[:300]
	}
	_ = s.exec(`INSERT INTO scope_denials(task_id,method,url,reason,ts) VALUES(?,?,?,?,?)`,
		taskID, method, url, reason, time.Now().UTC().Format(time.RFC3339Nano))
}

// ScopeDenials returns the most recent denials for a task plus the total count.
func (s *Store) ScopeDenials(taskID string, limit int) ([]model.ScopeDenial, int, error) {
	rows, err := s.db.Query(`SELECT id,task_id,method,url,reason,ts FROM scope_denials WHERE task_id=? ORDER BY id DESC LIMIT ?`, taskID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.ScopeDenial{}
	for rows.Next() {
		var d model.ScopeDenial
		var tsText string
		if err := rows.Scan(&d.ID, &d.TaskID, &d.Method, &d.URL, &d.Reason, &tsText); err != nil {
			return nil, 0, err
		}
		d.CreatedAt = tsOf(tsText)
		out = append(out, d)
	}
	var total int
	_ = s.queryRow(`SELECT COUNT(*) FROM scope_denials WHERE task_id=?`, taskID).Scan(&total)
	return out, total, rows.Err()
}

func tsOf(v string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t
	}
	return time.Time{}
}
