package api

import (
	"strings"
	"testing"

	"anqiong/internal/model"
	"anqiong/internal/store"
)

func TestPriorTaskHandoffCarriesBriefAndRecentActions(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting("task_brief:prev-task", `{"facts":["入口是 10.0.0.1:80 的 Pluck CMS","在 http_raw 响应中获取 flag: flag{test-secret-123}"],"excluded":["admin/admin 默认口令失败"],"next":["尝试 update.php 写点"]}`); err != nil {
		t.Fatal(err)
	}
	id, err := st.BeginAttempt("proj-1", "prev-task", "http_request", `{"method":"GET","url":"http://10.0.0.1/admin.php"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(id, "HTTP 200 admin page", "ok", 20); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st}
	ch := &model.CompetitionChallenge{ProjectID: "proj-1", TaskID: "prev-task", Status: model.ChallengeSolving}
	out := s.priorTaskHandoff("proj-1", ch)
	for _, want := range []string{"上一轮同题任务交接", "Pluck CMS", "admin/admin 默认口令失败", "update.php", "http_request", "HTTP 200 admin page"} {
		if !strings.Contains(out, want) {
			t.Fatalf("handoff missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "test-secret-123") {
		t.Fatalf("handoff must redact previously submitted flag value:\n%s", out)
	}
	ch.Status = model.ChallengeSolved
	if got := s.priorTaskHandoff("proj-1", ch); got != "" {
		t.Fatalf("solved challenge should not carry handoff: %s", got)
	}
}
