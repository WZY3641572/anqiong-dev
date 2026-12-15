package api

import (
	"net/http"
	"strings"

	"anqiong/internal/model"
)

// 任务总览：指挥员在任务运行中不断用短句追加目标/约束，不新建任务。
// 与 Planner 的 intents 分开存放——intents 是模型自己的攻击假设，
// goals 是人的直接意图，两者的生命周期与可见性都不同。

const (
	goalTextMaxLen = 300
	goalNoteMaxLen = 300
	goalListMax    = 200
)

func (s *Server) goalTaskOrFail(w http.ResponseWriter, r *http.Request) *model.Task {
	task, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return nil
	}
	return task
}

func (s *Server) publishGoalEvent(g *model.TaskGoal) {
	if s.hub == nil || g == nil {
		return
	}
	s.hub.Publish(model.Event{Type: "goal", TaskID: g.TaskID, ProjectID: g.ProjectID,
		Data: map[string]any{"id": g.ID, "status": g.Status, "text": g.Text, "source": g.Source}})
}

// resumeTaskForGoal 保证「追加目标后任务真的会动」。运行中/排队中的任务
// 什么都不做；已停止的需要先回队列，否则 engine.Start 会直接放弃。
func (s *Server) resumeTaskForGoal(task *model.Task) string {
	if s.engine == nil {
		return "no-engine"
	}
	if s.engine.IsRunning(task.ID) {
		return "running"
	}
	latest, err := s.st.GetTask(task.ID)
	if err != nil {
		return "error"
	}
	switch latest.Status {
	case model.TaskQueued:
		_ = s.engine.Start(task.ID)
		return "queued"
	case model.TaskStopped, model.TaskCanceled:
		if err := s.st.RequeueTask(task.ID); err != nil {
			return "error"
		}
		_ = s.engine.Start(task.ID)
		return "resumed"
	case model.TaskRunning:
		_ = s.engine.Start(task.ID)
		return "resumed"
	default: // done / failed：目标变了就再跑一次，brief 会带上既有结论
		_ = s.engine.Start(task.ID)
		return "restarted"
	}
}

func (s *Server) handleListTaskGoals(w http.ResponseWriter, r *http.Request) {
	task := s.goalTaskOrFail(w, r)
	if task == nil {
		return
	}
	goals, err := s.st.ListTaskGoals(task.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(goals) > goalListMax {
		goals = goals[:goalListMax]
	}
	writeJSON(w, http.StatusOK, map[string]any{"goals": goals, "running": s.engine != nil && s.engine.IsRunning(task.ID)})
}

func (s *Server) handleCreateTaskGoal(w http.ResponseWriter, r *http.Request) {
	task := s.goalTaskOrFail(w, r)
	if task == nil {
		return
	}
	var in struct {
		Text string `json:"text"`
		Kind string `json:"kind"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, http.StatusBadRequest, "目标内容不能为空")
		return
	}
	if len([]rune(text)) > goalTextMaxLen {
		fail(w, http.StatusBadRequest, "目标太长了，控制在 300 字以内")
		return
	}
	kind := strings.TrimSpace(in.Kind)
	if kind != model.GoalKindConstraint {
		kind = model.GoalKindGoal
	}
	user := currentUser(r)
	createdBy := "system"
	if user != nil && user.ID != "" {
		createdBy = user.ID
	}
	goals, _ := s.st.ListTaskGoals(task.ID)
	if len(goals) >= goalListMax {
		fail(w, http.StatusBadRequest, "目标数量已达上限，请先清理已完成项")
		return
	}
	for _, g := range goals {
		if g.Kind == kind && strings.EqualFold(strings.TrimSpace(g.Text), text) &&
			(g.Status == model.GoalPending || g.Status == model.GoalActive) {
			fail(w, http.StatusConflict, "已有相同的未完成目标")
			return
		}
	}
	g := &model.TaskGoal{ProjectID: task.ProjectID, TaskID: task.ID, Text: text, Kind: kind,
		Source: "user", CreatedBy: createdBy}
	if err := s.st.InsertTaskGoal(g); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	action := s.resumeTaskForGoal(task)
	if entry, err := s.st.AddLog(task.ID, "info", "user", "指挥员追加目标："+text); err == nil && entry != nil && s.hub != nil {
		s.hub.Publish(model.Event{Type: "log", TaskID: task.ID, ProjectID: task.ProjectID, Data: entry})
	}
	s.publishGoalEvent(g)
	s.audit(r, "task.goal.create", task.ID, text)
	writeJSON(w, http.StatusCreated, map[string]any{"goal": g, "action": action})
}

func (s *Server) handleUpdateTaskGoal(w http.ResponseWriter, r *http.Request) {
	task := s.goalTaskOrFail(w, r)
	if task == nil {
		return
	}
	g, err := s.st.GetTaskGoal(r.PathValue("gid"))
	if err != nil || g.TaskID != task.ID {
		fail(w, http.StatusNotFound, "目标不存在")
		return
	}
	var in struct {
		Text   *string `json:"text"`
		Kind   *string `json:"kind"`
		Status *string `json:"status"`
		Note   *string `json:"note"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if in.Text != nil {
		text := strings.TrimSpace(*in.Text)
		if text == "" {
			fail(w, http.StatusBadRequest, "目标内容不能为空")
			return
		}
		if len([]rune(text)) > goalTextMaxLen {
			fail(w, http.StatusBadRequest, "目标太长了，控制在 300 字以内")
			return
		}
		g.Text = text
	}
	if in.Kind != nil {
		if strings.TrimSpace(*in.Kind) == model.GoalKindConstraint {
			g.Kind = model.GoalKindConstraint
		} else {
			g.Kind = model.GoalKindGoal
		}
	}
	if in.Status != nil {
		switch strings.TrimSpace(*in.Status) {
		case model.GoalPending, model.GoalActive, model.GoalDone, model.GoalFailed, model.GoalDropped:
			g.Status = strings.TrimSpace(*in.Status)
		default:
			fail(w, http.StatusBadRequest, "非法状态")
			return
		}
	}
	if in.Note != nil {
		g.Note = trimRunes(strings.TrimSpace(*in.Note), goalNoteMaxLen)
	}
	if err := s.st.UpdateTaskGoal(g); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.publishGoalEvent(g)
	s.audit(r, "task.goal.update", task.ID, g.ID+" "+g.Status)
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleDeleteTaskGoal(w http.ResponseWriter, r *http.Request) {
	task := s.goalTaskOrFail(w, r)
	if task == nil {
		return
	}
	g, err := s.st.GetTaskGoal(r.PathValue("gid"))
	if err != nil || g.TaskID != task.ID {
		fail(w, http.StatusNotFound, "目标不存在")
		return
	}
	if err := s.st.DeleteTaskGoal(g.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.hub != nil {
		s.hub.Publish(model.Event{Type: "goal", TaskID: task.ID, ProjectID: task.ProjectID,
			Data: map[string]any{"id": g.ID, "status": "deleted"}})
	}
	s.audit(r, "task.goal.delete", task.ID, g.ID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func trimRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}