package ai

import (
	"strings"
	"testing"
	"time"

	"anqiong/internal/model"
	"anqiong/internal/store"
)

func TestRenderGoalsKeepsOpenAndConstraint(t *testing.T) {
	goals := []*model.TaskGoal{
		{ID: "g1", Text: "确认 /admin 是否需要鉴权", Kind: model.GoalKindGoal, Status: model.GoalActive},
		{ID: "g2", Text: "拿到数据库凭据", Kind: model.GoalKindGoal, Status: model.GoalDone, Note: "config.php 泄露"},
		{ID: "c1", Text: "不要使用爆破", Kind: model.GoalKindConstraint, Status: model.GoalPending},
	}
	block := renderGoals(goals)
	for _, want := range []string{"【任务目标", "g1", "进行中", "g2", "已完成", "已结束，不要重复做", "不要使用爆破", "约束"} {
		if !strings.Contains(block, want) {
			t.Fatalf("block missing %q:\n%s", want, block)
		}
	}
	if renderGoals(nil) != "" {
		t.Fatal("empty goals should render nothing")
	}
}

func TestGoalChangeDirectiveOnlyOpen(t *testing.T) {
	goals := []*model.TaskGoal{
		{ID: "g1", Text: "验证上传点", Kind: model.GoalKindGoal, Status: model.GoalPending},
		{ID: "g2", Text: "已完成的旧目标", Kind: model.GoalKindGoal, Status: model.GoalDone},
		{ID: "c1", Text: "只读", Kind: model.GoalKindConstraint, Status: model.GoalPending},
	}
	d := goalChangeDirective(goals)
	if !strings.Contains(d, "g1") || strings.Contains(d, "g2") {
		t.Fatalf("directive should list only open goals:\n%s", d)
	}
	if d = goalChangeDirective(goals[1:2]); d != "" {
		t.Fatalf("no open goal should mean no directive, got %q", d)
	}
}

func TestGoalsRevisionChangesWithStatus(t *testing.T) {
	now := time.Now()
	goals := []*model.TaskGoal{{ID: "g1", Status: model.GoalPending, UpdatedAt: now}}
	a := goalsRevision(goals)
	goals[0].Status = model.GoalDone
	b := goalsRevision(goals)
	if a == b {
		t.Fatal("revision must change when a goal is completed")
	}
}

func TestMirrorAndSyncPlannerGoals(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := NewRunner(nil, st, nil)
	project := &model.Project{Name: "p", Targets: []string{"127.0.0.1"}, Authorized: true}
	if err := st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ProjectID: project.ID, Name: "t", Mode: "ai"}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	in := &model.Intent{ProjectID: project.ID, TaskID: task.ID, Title: "验证上传点是否存在任意文件写入", Status: model.IntentPlanned, CreatedBy: "planner"}
	if err := st.InsertIntent(in); err != nil {
		t.Fatal(err)
	}
	logf := func(level, format string, args ...any) {}
	r.mirrorIntentGoal(project, task, in, logf)
	r.mirrorIntentGoal(project, task, in, logf) // 重复调用不能产生第二条

	goals, err := st.ListTaskGoals(task.ID)
	if err != nil || len(goals) != 1 {
		t.Fatalf("goals=%d err=%v", len(goals), err)
	}
	if goals[0].Source != "agent" || goals[0].Ref != in.ID || goals[0].Status != model.GoalPending {
		t.Fatalf("unexpected mirror: %+v", goals[0])
	}

	// intent 完成后，子任务在下一轮同步为已完成，并带上证据。
	in.Status = model.IntentDone
	in.Note = "upload 返回 200，verify 回显 flag"
	if err := st.UpdateIntent(in); err != nil {
		t.Fatal(err)
	}
	goals = r.syncPlannerGoals(task, goals)
	if goals[0].Status != model.GoalDone || goals[0].Note == "" {
		t.Fatalf("sync failed: %+v", goals[0])
	}
}
