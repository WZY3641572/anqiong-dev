package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"anqiong/internal/model"
)

func (s *Server) handleProjectResearch(w http.ResponseWriter, r *http.Request) {
	project, err := s.st.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	if taskID != "" {
		if _, err := s.taskInProject(project.ID, taskID); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	state, err := s.st.GetResearch(project.ID, taskID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleCreateFact(w http.ResponseWriter, r *http.Request) {
	project, err := s.st.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	var in struct {
		TaskID     string `json:"task_id"`
		Statement  string `json:"statement"`
		Source     string `json:"source"`
		Confidence string `json:"confidence"`
		Status     string `json:"status"`
		Evidence   string `json:"evidence"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.Statement = strings.TrimSpace(in.Statement)
	if in.Statement == "" {
		fail(w, http.StatusBadRequest, "事实内容不能为空")
		return
	}
	if len(in.Statement) > 4000 || len(in.Evidence) > 8192 || len(in.Source) > 1000 {
		fail(w, http.StatusBadRequest, "事实内容或证据过长")
		return
	}
	status := normalizeFactStatus(in.Status, model.FactObserved)
	if status == model.FactVerified && strings.TrimSpace(in.Evidence) == "" {
		fail(w, http.StatusBadRequest, "标记 verified 必须附带证据")
		return
	}
	if in.TaskID != "" {
		if _, err := s.taskInProject(project.ID, in.TaskID); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	f := &model.Fact{
		ProjectID: project.ID, TaskID: in.TaskID, Statement: in.Statement, Source: strings.TrimSpace(in.Source),
		Confidence: normalizeConfidence(in.Confidence), Status: status,
		Evidence: in.Evidence, CreatedBy: currentUser(r).ID,
	}
	if err := s.st.InsertFact(f); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "fact.create", f.ID, f.Statement)
	s.publishResearch(project.ID, f.TaskID, "fact", "create", f.ID, f.Status)
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) handleUpdateFact(w http.ResponseWriter, r *http.Request) {
	f, err := s.st.GetFact(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "事实不存在")
		return
	}
	var in struct {
		Statement  *string `json:"statement"`
		Source     *string `json:"source"`
		Confidence *string `json:"confidence"`
		Status     *string `json:"status"`
		Evidence   *string `json:"evidence"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if in.Statement != nil {
		v := strings.TrimSpace(*in.Statement)
		if v == "" {
			fail(w, http.StatusBadRequest, "事实内容不能为空")
			return
		}
		if len(v) > 4000 {
			fail(w, http.StatusBadRequest, "事实内容过长")
			return
		}
		f.Statement = v
	}
	if in.Source != nil {
		f.Source = strings.TrimSpace(*in.Source)
	}
	if in.Confidence != nil {
		f.Confidence = normalizeConfidence(*in.Confidence)
	}
	if in.Status != nil {
		f.Status = normalizeFactStatus(*in.Status, f.Status)
	}
	if in.Evidence != nil {
		if len(*in.Evidence) > 8192 {
			fail(w, http.StatusBadRequest, "证据过长")
			return
		}
		f.Evidence = *in.Evidence
	}
	if f.Status == model.FactVerified && strings.TrimSpace(f.Evidence) == "" {
		fail(w, http.StatusBadRequest, "标记 verified 必须附带证据")
		return
	}
	if err := s.st.UpdateFact(f); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "fact.update", f.ID, f.Status)
	s.publishResearch(f.ProjectID, f.TaskID, "fact", "update", f.ID, f.Status)
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) handleDeleteFact(w http.ResponseWriter, r *http.Request) {
	f, err := s.st.GetFact(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "事实不存在")
		return
	}
	if err := s.st.DeleteFact(f.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "fact.delete", f.ID, f.Statement)
	s.publishResearch(f.ProjectID, f.TaskID, "fact", "delete", f.ID, f.Status)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleCreateCapability(w http.ResponseWriter, r *http.Request) {
	project, err := s.st.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	var in struct {
		TaskID    string `json:"task_id"`
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		Identity  string `json:"identity"`
		Entry     string `json:"entry"`
		Evidence  string `json:"evidence"`
		Status    string `json:"status"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(w, http.StatusBadRequest, "能力名称不能为空")
		return
	}
	if len(in.Name) > 500 || len(in.Identity) > 2000 || len(in.Entry) > 2000 || len(in.Evidence) > 8192 {
		fail(w, http.StatusBadRequest, "能力字段过长")
		return
	}
	if in.TaskID != "" {
		if _, err := s.taskInProject(project.ID, in.TaskID); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	expires, err := parseExpiry(in.ExpiresAt)
	if err != nil {
		fail(w, http.StatusBadRequest, "到期时间格式无效，使用 RFC3339 或 YYYY-MM-DDTHH:MM")
		return
	}
	c := &model.Capability{
		ProjectID: project.ID, TaskID: in.TaskID, Name: in.Name, Kind: normalizeCapabilityKind(in.Kind),
		Identity: strings.TrimSpace(in.Identity), Entry: strings.TrimSpace(in.Entry), Evidence: in.Evidence,
		Status: normalizeCapabilityStatus(in.Status, model.CapabilityActive), ExpiresAt: expires, CreatedBy: currentUser(r).ID,
	}
	if err := s.st.InsertCapability(c); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	c.Status = c.EffectiveStatus()
	s.audit(r, "capability.create", c.ID, c.Name)
	s.publishResearch(project.ID, c.TaskID, "capability", "create", c.ID, c.EffectiveStatus())
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleUpdateCapability(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.GetCapability(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "能力不存在")
		return
	}
	var in struct {
		Name      *string `json:"name"`
		Kind      *string `json:"kind"`
		Identity  *string `json:"identity"`
		Entry     *string `json:"entry"`
		Evidence  *string `json:"evidence"`
		Status    *string `json:"status"`
		ExpiresAt *string `json:"expires_at"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			fail(w, http.StatusBadRequest, "能力名称不能为空")
			return
		}
		c.Name = v
	}
	if in.Kind != nil {
		c.Kind = normalizeCapabilityKind(*in.Kind)
	}
	if in.Identity != nil {
		c.Identity = strings.TrimSpace(*in.Identity)
	}
	if in.Entry != nil {
		c.Entry = strings.TrimSpace(*in.Entry)
	}
	if in.Evidence != nil {
		if len(*in.Evidence) > 8192 {
			fail(w, http.StatusBadRequest, "证据过长")
			return
		}
		c.Evidence = *in.Evidence
	}
	if in.Status != nil {
		c.Status = normalizeCapabilityStatus(*in.Status, c.Status)
	}
	if in.ExpiresAt != nil {
		expires, err := parseExpiry(*in.ExpiresAt)
		if err != nil {
			fail(w, http.StatusBadRequest, "到期时间格式无效")
			return
		}
		c.ExpiresAt = expires
	}
	if err := s.st.UpdateCapability(c); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "capability.update", c.ID, c.Name+" · "+c.Status)
	s.publishResearch(c.ProjectID, c.TaskID, "capability", "update", c.ID, c.EffectiveStatus())
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteCapability(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.GetCapability(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "能力不存在")
		return
	}
	if err := s.st.DeleteCapability(c.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "capability.delete", c.ID, c.Name)
	s.publishResearch(c.ProjectID, c.TaskID, "capability", "delete", c.ID, c.Status)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) taskInProject(projectID, taskID string) (*model.Task, error) {
	task, err := s.st.GetTask(taskID)
	if err != nil {
		return nil, fmt.Errorf("任务不存在")
	}
	if task.ProjectID != projectID {
		return nil, fmt.Errorf("任务不属于该项目")
	}
	return task, nil
}

func (s *Server) publishResearch(projectID, taskID, kind, action, resID, status string) {
	if s.hub == nil {
		return
	}
	s.hub.Publish(model.Event{Type: "research", TaskID: taskID, ProjectID: projectID, Data: map[string]any{
		"kind": kind, "action": action, "id": resID, "status": status,
	}})
}

func normalizeFactStatus(v, def string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case model.FactObserved, model.FactVerified, model.FactRefuted, model.FactStale:
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return def
	}
}

func normalizeConfidence(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "low", "medium", "high":
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return "medium"
	}
}

func normalizeCapabilityKind(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case model.CapabilityKindIdentity, model.CapabilityKindSession, model.CapabilityKindAccess,
		model.CapabilityKindCredential, model.CapabilityKindNetwork:
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return model.CapabilityKindOther
	}
}

func normalizeCapabilityStatus(v, def string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case model.CapabilityActive, model.CapabilityBlocked, model.CapabilityExpired:
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return def
	}
}

func parseExpiry(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			u := t.UTC()
			return &u, nil
		}
	}
	return nil, fmt.Errorf("invalid time")
}
