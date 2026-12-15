package store

import (
	"testing"

	"anqiong/internal/model"
)

func TestTaskGoalsCRUD(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	g1 := &model.TaskGoal{ProjectID: "p1", TaskID: "t1", Text: "只验证 /admin 越权", Kind: model.GoalKindGoal, Source: "user", CreatedBy: "u1"}
	if err := st.InsertTaskGoal(g1); err != nil {
		t.Fatal(err)
	}
	g2 := &model.TaskGoal{ProjectID: "p1", TaskID: "t1", Text: "不要爆破", Kind: model.GoalKindConstraint, Source: "user"}
	if err := st.InsertTaskGoal(g2); err != nil {
		t.Fatal(err)
	}
	if g1.ID == "" || g1.Status != model.GoalPending || g1.Sort != 10 {
		t.Fatalf("unexpected defaults: %+v", g1)
	}
	if g2.Sort != 20 {
		t.Fatalf("sort should append, got %d", g2.Sort)
	}

	goals, err := st.ListTaskGoals("t1")
	if err != nil || len(goals) != 2 {
		t.Fatalf("goals=%d err=%v", len(goals), err)
	}
	if goals[0].ID != g1.ID || goals[1].Kind != model.GoalKindConstraint {
		t.Fatalf("ordering/kind wrong: %+v", goals)
	}

	g1.Status = model.GoalDone
	g1.Note = "payload 返回 200 且越权读到他人订单"
	if err := st.UpdateTaskGoal(g1); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetTaskGoal(g1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.GoalDone || got.Note == "" {
		t.Fatalf("update not applied: %+v", got)
	}

	// 目标不能串任务：t2 下不应看到 t1 的账本。
	other := &model.TaskGoal{ProjectID: "p1", TaskID: "t2", Text: "另一任务目标"}
	if err := st.InsertTaskGoal(other); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListTaskGoals("t2"); len(list) != 1 {
		t.Fatalf("cross-task leak: %d", len(list))
	}

	if err := st.DeleteTaskGoal(g2.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListTaskGoals("t1"); len(list) != 1 {
		t.Fatalf("delete failed: %d", len(list))
	}
}