package store

import (
	"path/filepath"
	"testing"

	"anqiong/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(dir, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestStoreCRUD(t *testing.T) {
	st := newTestStore(t)
	user, err := st.CreateUser("admin", "hash", "admin")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if st.CountUsers() != 1 {
		t.Fatal("user count mismatch")
	}
	got, err := st.GetUserByUsername("admin")
	if err != nil || got.ID != user.ID {
		t.Fatalf("get user: %v", err)
	}
	if _, err := st.GetUserByUsername("missing"); err != ErrNotFound {
		t.Fatalf("expected not found, got %v", err)
	}

	project := &model.Project{
		Name: "测试项目", Authorized: true, AuthorizationBasis: "lab",
		Targets: []string{"127.0.0.1"}, CreatedBy: user.ID,
	}
	if err := st.CreateProject(project); err != nil {
		t.Fatalf("create project: %v", err)
	}
	loaded, err := st.GetProject(project.ID)
	if err != nil || len(loaded.Targets) != 1 || loaded.Targets[0] != "127.0.0.1" {
		t.Fatalf("get project: %v %+v", err, loaded)
	}

	task := &model.Task{ProjectID: project.ID, Name: "扫描", Mode: "full", Options: model.TaskOptions{Ports: "top"}, CreatedBy: user.ID}
	if err := st.CreateTask(task); err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := st.StartTask(task.ID); err != nil {
		t.Fatalf("start task: %v", err)
	}
	if _, err := st.AddLog(task.ID, "info", "engine", "hello"); err != nil {
		t.Fatalf("add log: %v", err)
	}
	logs, err := st.ListLogs(task.ID, 0, 10)
	if err != nil || len(logs) != 1 || logs[0].Message != "hello" {
		t.Fatalf("list logs: %v %+v", err, logs)
	}
	if err := st.RecordAttempt(project.ID, task.ID, "http_request", `{"method":"GET"}`, "HTTP 404"); err != nil {
		t.Fatalf("record attempt: %v", err)
	}
	attempts, err := st.ListAttempts(task.ID, 10)
	if err != nil || len(attempts) != 1 || attempts[0].Tool != "http_request" || attempts[0].Result != "HTTP 404" {
		t.Fatalf("list attempts: %v %+v", err, attempts)
	}

	a1 := &model.Asset{ProjectID: project.ID, TaskID: task.ID, Kind: "host", Value: "127.0.0.1", Host: "127.0.0.1", Meta: "{}"}
	id1, err := st.UpsertAsset(a1)
	if err != nil {
		t.Fatalf("upsert asset: %v", err)
	}
	a2 := &model.Asset{ProjectID: project.ID, TaskID: task.ID, Kind: "host", Value: "127.0.0.1", Host: "127.0.0.1", Meta: "{}"}
	id2, err := st.UpsertAsset(a2)
	if err != nil || id1 != id2 {
		t.Fatalf("asset dedupe failed: %v %s %s", err, id1, id2)
	}
	assets, _ := st.ListAssets(project.ID, task.ID, "", 10)
	if len(assets) != 1 {
		t.Fatalf("asset count mismatch: %d", len(assets))
	}

	f := &model.Finding{ProjectID: project.ID, TaskID: task.ID, AssetID: id1, CheckID: "git_exposure", Title: "Git 泄露", Severity: "high", URL: "http://127.0.0.1/.git/config", Status: model.FindingOpen}
	created, err := st.InsertFinding(f)
	if err != nil || !created {
		t.Fatalf("insert finding: %v", err)
	}
	dup := *f
	dup.ID = ""
	created, err = st.InsertFinding(&dup)
	if err != nil || !created {
		t.Fatalf("duplicate finding should upsert: %v", err)
	}
	findings, _ := st.ListFindings(project.ID, task.ID, "", "", "", 10)
	if len(findings) != 1 {
		t.Fatalf("finding dedupe failed: %d", len(findings))
	}
	if findings[0].ReviewStatus != model.FindingReviewPending {
		t.Fatalf("new finding should be pending review, got %q", findings[0].ReviewStatus)
	}
	queue, err := st.ListReviewQueue(project.ID, 10)
	if err != nil || len(queue) != 1 {
		t.Fatalf("pending high finding should be in review queue: %d %v", len(queue), err)
	}
	reviewCounts, err := st.ReviewCounts(project.ID)
	if err != nil || reviewCounts[model.FindingReviewPending] != 1 {
		t.Fatalf("pending review count = %d %v", reviewCounts[model.FindingReviewPending], err)
	}
	if err := st.UpdateFindingReview(findings[0].ID, model.FindingReviewVerified, "使用独立请求重新复现，返回 200 且包含 .git/config", "GET /.git/config HTTP/1.1\nHost: 127.0.0.1", "HTTP/1.1 200 OK\n[core]", "GET /.git/nonexistent HTTP/1.1 返回 404", "admin"); err != nil {
		t.Fatalf("update finding review: %v", err)
	}
	reviewed, err := st.GetFinding(findings[0].ID)
	if err != nil || reviewed.ReviewStatus != model.FindingReviewVerified || reviewed.ReviewedBy != "admin" || reviewed.ReviewedAt == "" ||
		reviewed.ReviewRequest == "" || reviewed.ReviewResponse == "" || reviewed.ReviewNegativeControl == "" {
		t.Fatalf("review not persisted: %+v %v", reviewed, err)
	}
	queue, err = st.ListReviewQueue(project.ID, 10)
	if err != nil || len(queue) != 0 {
		t.Fatalf("verified finding should leave review queue: %d %v", len(queue), err)
	}
	reviewCounts, err = st.ReviewCounts(project.ID)
	if err != nil || reviewCounts[model.FindingReviewVerified] != 1 {
		t.Fatalf("verified review count = %d %v", reviewCounts[model.FindingReviewVerified], err)
	}
	counts, err := st.Counts(project.ID, task.ID)
	if err != nil || counts.Assets != 1 || counts.Findings != 1 || counts.High != 1 {
		t.Fatalf("counts mismatch: %+v %v", counts, err)
	}

	report := &model.Report{ProjectID: project.ID, TaskID: task.ID, Title: "报告", Format: "markdown", Content: "# 报告"}
	if err := st.CreateReport(report); err != nil {
		t.Fatalf("create report: %v", err)
	}
	if _, err := st.GetReport(report.ID); err != nil {
		t.Fatalf("get report: %v", err)
	}

	stats, err := st.Stats(project.ID)
	if err != nil || stats.Assets != 1 || stats.Findings != 1 || stats.Severity["high"] != 1 {
		t.Fatalf("stats mismatch: %+v %v", stats, err)
	}
}

func TestProviderEncryption(t *testing.T) {
	st := newTestStore(t)
	p := &model.Provider{Name: "mock", BaseURL: "http://127.0.0.1/v1", Model: "m", Temperature: 0.2, Enabled: true}
	if err := st.CreateProvider(p, "super-secret-key"); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	secret, err := st.GetProvider(p.ID)
	if err != nil || secret.APIKey != "super-secret-key" {
		t.Fatalf("decrypt provider key: %v", err)
	}
	list, _ := st.ListProviders()
	if len(list) != 1 || !list[0].HasKey {
		t.Fatalf("provider list mismatch: %+v", list)
	}
}
