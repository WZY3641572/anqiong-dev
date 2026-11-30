package api

import (
	"net/http"
	"strings"

	"anqiong/internal/model"
	"anqiong/internal/scan"
)

type projectInput struct {
	Name               string   `json:"name"`
	Client             string   `json:"client"`
	Description        string   `json:"description"`
	AuthorizationBasis string   `json:"authorization_basis"`
	Authorized         bool     `json:"authorized"`
	Targets            []string `json:"targets"`
}

func normalizeTargets(list []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range list {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		if len(raw) > 500 {
			continue
		}
		key := strings.ToLower(raw)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, raw)
		if len(out) >= 200 {
			break
		}
	}
	return out
}

func validateTargetList(targets []string) error {
	if len(targets) == 0 {
		return errText("至少需要填写一个授权目标")
	}
	project := &model.Project{Authorized: true, Targets: targets}
	_, err := scan.ValidateProjectTargets(project)
	return err
}

type errText string

func (e errText) Error() string { return string(e) }

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.st.ListProjects()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, projects)
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var in projectInput
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 {
		fail(w, http.StatusBadRequest, "项目名称至少 2 个字符")
		return
	}
	if !in.Authorized {
		fail(w, http.StatusBadRequest, "必须确认已获得书面授权")
		return
	}
	if len(strings.TrimSpace(in.AuthorizationBasis)) < 4 {
		fail(w, http.StatusBadRequest, "请填写授权依据（合同/授权书/比赛通知等）")
		return
	}
	in.Targets = normalizeTargets(in.Targets)
	if err := validateTargetList(in.Targets); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	user := currentUser(r)
	project := &model.Project{
		Name: in.Name, Client: in.Client, Description: in.Description,
		AuthorizationBasis: in.AuthorizationBasis, Authorized: true,
		Targets: in.Targets, CreatedBy: user.ID,
	}
	if err := s.st.CreateProject(project); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "project.create", project.ID, project.Name)
	writeJSON(w, http.StatusCreated, project)
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	project, err := s.st.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	project, err := s.st.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	var in projectInput
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 {
		fail(w, http.StatusBadRequest, "项目名称至少 2 个字符")
		return
	}
	if !in.Authorized {
		fail(w, http.StatusBadRequest, "必须确认已获得书面授权")
		return
	}
	if len(strings.TrimSpace(in.AuthorizationBasis)) < 4 {
		fail(w, http.StatusBadRequest, "请填写授权依据")
		return
	}
	in.Targets = normalizeTargets(in.Targets)
	if err := validateTargetList(in.Targets); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	project.Name = in.Name
	project.Client = in.Client
	project.Description = in.Description
	project.AuthorizationBasis = in.AuthorizationBasis
	project.Authorized = true
	project.Targets = in.Targets
	if err := s.st.UpdateProject(project); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "project.update", project.ID, project.Name)
	writeJSON(w, http.StatusOK, project)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	project, err := s.st.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	tasks, _ := s.st.ListTasks(project.ID, 500)
	for _, t := range tasks {
		if t.Status == model.TaskRunning {
			fail(w, http.StatusConflict, "项目存在运行中的任务，请先停止")
			return
		}
	}
	if err := s.st.DeleteProject(project.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "project.delete", project.ID, project.Name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
