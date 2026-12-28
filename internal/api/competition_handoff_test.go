package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"anqiong/internal/config"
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

func TestPriorTaskHandoffMergesHistoryAndFlagProgress(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser("commander", "hash", "admin")
	if err != nil {
		t.Fatal(err)
	}
	p := &model.Project{Name: "p", Targets: []string{"10.0.0.1"}, Authorized: true}
	if err := st.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	oldTask := &model.Task{ProjectID: p.ID, Name: "赛事解题 · pace-19", Mode: "ai", CreatedBy: user.ID}
	if err := st.CreateTask(oldTask); err != nil {
		t.Fatal(err)
	}
	newTask := &model.Task{ProjectID: p.ID, Name: "赛事解题 · pace-19", Mode: "ai", CreatedBy: user.ID}
	if err := st.CreateTask(newTask); err != nil {
		t.Fatal(err)
	}
	_ = st.SetSetting("task_brief:"+oldTask.ID, `{"facts":["已获得 admin 会话","存在内部 10.8.0.5"],"excluded":["旧死路A"],"next":["用已有会话访问 /admin/export"]}`)
	_ = st.SetSetting("task_brief:"+newTask.ID, `{"facts":["新任务只看到登录页"],"next":["尝试弱口令"]}`)
	id, err := st.BeginAttempt(p.ID, oldTask.ID, "exec_command", `{"command":"curl -s /admin/export"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(id, "导出接口返回 200 与 token 列表", "ok", 20); err != nil {
		t.Fatal(err)
	}

	s := &Server{st: st}
	ch := &model.CompetitionChallenge{ProjectID: p.ID, Title: "pace-19", TaskID: newTask.ID, Status: model.ChallengeSolving, FlagCount: 3, AcceptedFlags: 1}
	out := s.priorTaskHandoff(p.ID, ch)
	for _, want := range []string{"已接受 1/3 个 flag", "已获得 admin 会话", "新任务只看到登录页", "旧死路A", "admin/export", "exec_command"} {
		if !strings.Contains(out, want) {
			t.Fatalf("merged handoff missing %q:\n%s", want, out)
		}
	}
}

func TestRecordCompetitionLessonUsesBriefAndPersistsRoleExperience(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, _ := st.CreateUser("commander", "hash", "admin")
	p := &model.Project{Name: "p", Targets: []string{"10.0.0.1"}, Authorized: true}
	if err := st.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ProjectID: p.ID, Name: "赛事解题 · pace-20", Mode: "ai", CreatedBy: user.ID}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	_ = st.SetTaskAISummary(task.ID, "已达到模型请求预算")
	_ = st.SetSetting("task_brief:"+task.ID, `{"facts":["入口是 /api/jobs"],"next":["用 admin 会话读取 /api/export"],"excluded":["flag{donotpersist}"]}`)
	s := &Server{st: st, cfg: &config.Config{DataDir: dir}}
	s.recordCompetitionLesson("comp1", &model.CompetitionChallenge{Title: "pace-20", Category: "web"}, task.ID, false)

	lesson := st.GetSetting("competition_lessons:comp1")
	if !strings.Contains(lesson, "下一步") || !strings.Contains(lesson, "/api/export") {
		t.Fatalf("lesson did not pick up brief next steps: %s", lesson)
	}
	if strings.Contains(lesson, "donotpersist") {
		t.Fatalf("lesson leaked flag: %s", lesson)
	}
	path := filepath.Join(dir, "agent-memory", "competition_comp1", "pentest_solver", "EXPERIENCE.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("role experience not persisted: %v", err)
	}
	if !strings.Contains(string(raw), "/api/export") || strings.Contains(string(raw), "donotpersist") {
		t.Fatalf("role experience wrong: %s", raw)
	}
}
