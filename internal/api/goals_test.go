package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"anqiong/internal/config"
	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/store"
)

func goalTestServer(t *testing.T) (*Server, *store.Store, *model.Task, *model.User) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user, err := st.CreateUser("commander", "hash", "admin")
	if err != nil {
		t.Fatal(err)
	}
	p := &model.Project{Name: "p", Targets: []string{"127.0.0.1"}, Authorized: true}
	if err := st.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ProjectID: p.ID, Name: "t", Mode: "ai", CreatedBy: user.ID}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	s := NewServer(&config.Config{DataDir: dir}, st, events.NewHub(), nil, nil, nil)
	return s, st, task, user
}

func goalRequest(method, path string, body string, user *model.User) *http.Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	return r.WithContext(context.WithValue(r.Context(), userKey, user))
}

func TestTaskGoalAPIAddListUpdate(t *testing.T) {
	s, st, task, user := goalTestServer(t)

	// 追加目标：指挥员短句 → pending，任务未运行时尝试拉起（本测试没有 engine，返回 no-engine）。
	rec := httptest.NewRecorder()
	r := goalRequest("POST", "/api/tasks/"+task.ID+"/goals", `{"text":"只验证 /admin 的越权，不要扫全站"}`, user)
	r.SetPathValue("id", task.ID)
	s.handleCreateTaskGoal(rec, r)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Goal   model.TaskGoal `json:"goal"`
		Action string         `json:"action"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Goal.ID == "" || created.Goal.Status != model.GoalPending || created.Goal.Source != "user" {
		t.Fatalf("unexpected goal: %+v", created.Goal)
	}

	// 重复的未完成目标必须被拒绝，避免指挥员连点造成噪声。
	rec = httptest.NewRecorder()
	r = goalRequest("POST", "/api/tasks/"+task.ID+"/goals", `{"text":"只验证 /admin 的越权，不要扫全站"}`, user)
	r.SetPathValue("id", task.ID)
	s.handleCreateTaskGoal(rec, r)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate should conflict, got %d", rec.Code)
	}

	// 空文本被拒绝。
	rec = httptest.NewRecorder()
	r = goalRequest("POST", "/api/tasks/"+task.ID+"/goals", `{"text":"   "}`, user)
	r.SetPathValue("id", task.ID)
	s.handleCreateTaskGoal(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("blank should be bad request, got %d", rec.Code)
	}

	// 约束单独归类。
	rec = httptest.NewRecorder()
	r = goalRequest("POST", "/api/tasks/"+task.ID+"/goals", `{"text":"不要爆破","kind":"constraint"}`, user)
	r.SetPathValue("id", task.ID)
	s.handleCreateTaskGoal(rec, r)
	if rec.Code != http.StatusCreated {
		t.Fatalf("constraint create status=%d", rec.Code)
	}
	var cons struct {
		Goal model.TaskGoal `json:"goal"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cons)
	if cons.Goal.Kind != model.GoalKindConstraint {
		t.Fatalf("kind=%s", cons.Goal.Kind)
	}

	// 列出来两条，按 sort 升序。
	rec = httptest.NewRecorder()
	r = goalRequest("GET", "/api/tasks/"+task.ID+"/goals", "", user)
	r.SetPathValue("id", task.ID)
	s.handleListTaskGoals(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d", rec.Code)
	}
	var listed struct {
		Goals   []*model.TaskGoal `json:"goals"`
		Running bool              `json:"running"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if len(listed.Goals) != 2 || listed.Running {
		t.Fatalf("listed=%d running=%v", len(listed.Goals), listed.Running)
	}

	// 标记完成 —— 这是 Agent 与指挥员共用的唯一状态入口。
	rec = httptest.NewRecorder()
	r = goalRequest("PATCH", "/api/tasks/"+task.ID+"/goals/"+created.Goal.ID, `{"status":"done","note":"payload 返回 200，越权读到他人订单"}`, user)
	r.SetPathValue("id", task.ID)
	r.SetPathValue("gid", created.Goal.ID)
	s.handleUpdateTaskGoal(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := st.GetTaskGoal(created.Goal.ID)
	if err != nil || got.Status != model.GoalDone || got.Note == "" {
		t.Fatalf("not persisted: %+v err=%v", got, err)
	}

	// 非法状态被拒绝。
	rec = httptest.NewRecorder()
	r = goalRequest("PATCH", "/api/tasks/"+task.ID+"/goals/"+created.Goal.ID, `{"status":"whatever"}`, user)
	r.SetPathValue("id", task.ID)
	r.SetPathValue("gid", created.Goal.ID)
	s.handleUpdateTaskGoal(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid status should 400, got %d", rec.Code)
	}

	// 跨任务访问必须 404。
	other := &model.Task{ProjectID: task.ProjectID, Name: "t2", Mode: "ai", CreatedBy: user.ID}
	if err := st.CreateTask(other); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	r = goalRequest("DELETE", "/api/tasks/"+other.ID+"/goals/"+created.Goal.ID, "", user)
	r.SetPathValue("id", other.ID)
	r.SetPathValue("gid", created.Goal.ID)
	s.handleDeleteTaskGoal(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-task delete should 404, got %d", rec.Code)
	}

	// 归属任务的删除成功。
	rec = httptest.NewRecorder()
	r = goalRequest("DELETE", "/api/tasks/"+task.ID+"/goals/"+created.Goal.ID, "", user)
	r.SetPathValue("id", task.ID)
	r.SetPathValue("gid", created.Goal.ID)
	s.handleDeleteTaskGoal(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status=%d", rec.Code)
	}
}