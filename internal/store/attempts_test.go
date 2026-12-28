package store

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClipTextUTF8Safe(t *testing.T) {
	s := strings.Repeat("中", 10) // 30 bytes, 3 bytes per rune
	out := clipText(s, 10)
	if !utf8.ValidString(out) {
		t.Fatalf("clipText produced invalid UTF-8: %q", out)
	}
	if !strings.HasSuffix(out, "…") || !strings.HasPrefix(out, "中") {
		t.Fatalf("unexpected clipped text: %q", out)
	}
	if clipText("short", 100) != "short" {
		t.Fatalf("short text should be unchanged")
	}
}

func TestAttemptReceiptLifecycle(t *testing.T) {
	st := newTestStore(t)

	id, err := st.BeginAttempt("p1", "t1", "http_request", `{"method":"GET","url":"http://127.0.0.1:8080/"}`)
	if err != nil || id <= 0 {
		t.Fatalf("begin attempt: id=%d err=%v", id, err)
	}
	// 派发后、回执前保持 pending。
	list, err := st.ListAttempts("t1", 10)
	if err != nil || len(list) != 1 || list[0].Status != "pending" || list[0].ID != id {
		t.Fatalf("pending attempt missing: %+v err=%v", list, err)
	}
	// 模拟进程在工具执行中途退出：下次运行标记为 pending_reconcile。
	n, err := st.MarkStaleAttempts("t1")
	if err != nil || n != 1 {
		t.Fatalf("mark stale: n=%d err=%v", n, err)
	}
	rec, err := st.ListReconcileAttempts("t1", 5)
	if err != nil || len(rec) != 1 || rec[0].ID != id {
		t.Fatalf("reconcile attempts: %+v err=%v", rec, err)
	}

	// 新调用：正常回执带终态与耗时。
	id2, err := st.BeginAttempt("p1", "t1", "http_request", `{"method":"GET","url":"http://127.0.0.1:8080/admin"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(id2, "HTTP 200 admin panel", "ok", 42); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListAttempts("t1", 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("list attempts: %+v err=%v", list, err)
	}
	if list[0].ID != id2 || list[0].Status != "ok" || list[0].DurationMs != 42 {
		t.Fatalf("receipt not persisted: %+v", list[0])
	}
	if !strings.Contains(list[0].Result, "admin panel") {
		t.Fatalf("result not persisted: %+v", list[0])
	}
}

func TestSearchAttempts(t *testing.T) {
	st := newTestStore(t)
	id, err := st.BeginAttempt("p1", "t1", "http_request", `{"url":"http://10.0.0.5/login"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(id, "HTTP 500: sqlite3.OperationalError near 'OR'", "ok", 12); err != nil {
		t.Fatal(err)
	}
	id2, err := st.BeginAttempt("p1", "t1", "port_scan", `{"host":"10.0.0.5"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(id2, "22 open, 80 open", "ok", 8); err != nil {
		t.Fatal(err)
	}

	hits, err := st.SearchAttempts("t1", "SQLITE3", 8)
	if err != nil || len(hits) != 1 || hits[0].ID != id {
		t.Fatalf("search case-insensitive result failed: %+v err=%v", hits, err)
	}
	hits, err = st.SearchAttempts("t1", "port_scan", 8)
	if err != nil || len(hits) != 1 || hits[0].ID != id2 {
		t.Fatalf("search tool name failed: %+v err=%v", hits, err)
	}
	hits, err = st.SearchAttempts("t1", "login", 1)
	if err != nil || len(hits) != 1 {
		t.Fatalf("search args failed: %+v err=%v", hits, err)
	}
	hits, err = st.SearchAttempts("t1", "不存在的关键词", 8)
	if err != nil || len(hits) != 0 {
		t.Fatalf("expected no hit: %+v err=%v", hits, err)
	}
	// 不同任务互不串扰。
	hits, _ = st.SearchAttempts("t-other", "sqlite", 8)
	if len(hits) != 0 {
		t.Fatalf("cross-task leak: %+v", hits)
	}
}

func TestSearchAttemptsForTasksAcrossSiblingTasks(t *testing.T) {
	st := newTestStore(t)
	oldID, err := st.BeginAttempt("p1", "t-old", "port_scan", `{"host":"10.0.0.5","ports":"5050"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(oldID, "5050 closed; 80 open", "ok", 20); err != nil {
		t.Fatal(err)
	}
	otherID, err := st.BeginAttempt("p1", "t-other", "port_scan", `{"host":"10.0.0.9","ports":"5050"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(otherID, "5050 unrelated challenge", "ok", 20); err != nil {
		t.Fatal(err)
	}
	hits, err := st.SearchAttemptsForTasks([]string{"t-current", "t-old"}, "5050", 8)
	if err != nil || len(hits) != 1 || hits[0].ID != oldID || hits[0].TaskID != "t-old" {
		t.Fatalf("sibling task hit missing/unexpected: %+v err=%v", hits, err)
	}
	hits, err = st.SearchAttemptsForTasks([]string{"t-current"}, "5050", 8)
	if err != nil || len(hits) != 0 {
		t.Fatalf("current task should not see unlisted sibling: %+v err=%v", hits, err)
	}
	// 不允许通过显式列表串到不同题任务。
	hits, err = st.SearchAttemptsForTasks([]string{"t-other"}, "5050", 8)
	if err != nil || len(hits) != 1 || hits[0].ID != otherID {
		t.Fatalf("explicit task set search failed: %+v err=%v", hits, err)
	}
}
