package ai

import (
	"testing"

	"anqiong/internal/model"
	"anqiong/internal/store"
)

func TestBriefInheritsAcrossTaskRestartForSameChallenge(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	project := &model.Project{Name: "pace", Authorized: true}
	if err := st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	oldTask := &model.Task{
		ProjectID: project.ID, Name: "赛事解题 · pace-x", Mode: "ai",
		Options: model.TaskOptions{CompetitionID: "comp-1", ChallengeID: "chal-1", UnlimitedBudget: true},
	}
	if err := st.CreateTask(oldTask); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("task_brief:"+oldTask.ID, `{"facts":["登录口 /login 已确认 admin/admin123456 可登录"],"dead_ends":["?file=../../../../etc/passwd 被目标 WAF 拦截"],"excluded":["robots.txt 无信息"],"next":["检查后台模板插件上传点"]}`); err != nil {
		t.Fatal(err)
	}

	newTask := &model.Task{
		ProjectID: project.ID, Name: "赛事解题 · pace-x", Mode: "ai",
		Options: model.TaskOptions{CompetitionID: "comp-1", ChallengeID: "chal-1", UnlimitedBudget: true},
	}
	if err := st.CreateTask(newTask); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st}
	got, inherited := r.loadOrInheritBrief(newTask)
	if !inherited {
		t.Fatal("new task for same challenge should inherit the previous task brief")
	}
	if len(got.Facts) != 1 || len(got.DeadEnds) != 1 || len(got.Excluded) != 1 || len(got.Next) != 1 {
		t.Fatalf("unexpected inherited brief: %+v", got)
	}
	persisted := r.loadBrief(newTask.ID)
	if len(persisted.Next) != 1 || persisted.Next[0] != "检查后台模板插件上传点" {
		t.Fatalf("inherited brief was not persisted for the new task: %+v", persisted)
	}

	// A different challenge must never receive this brief.
	otherTask := &model.Task{
		ProjectID: project.ID, Name: "赛事解题 · pace-y", Mode: "ai",
		Options: model.TaskOptions{CompetitionID: "comp-1", ChallengeID: "chal-2"},
	}
	if err := st.CreateTask(otherTask); err != nil {
		t.Fatal(err)
	}
	otherBrief, otherInherited := r.loadOrInheritBrief(otherTask)
	if otherInherited || otherBrief.hasContent() {
		t.Fatalf("brief leaked across challenges: %+v", otherBrief)
	}
}
