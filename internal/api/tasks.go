package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"anqiong/internal/engine"
	"anqiong/internal/model"
	"anqiong/internal/scan"
	"anqiong/internal/store"
)

func defaultOptions(opts *model.TaskOptions, mode string) {
	if opts.Ports == "" && opts.CustomPorts == "" {
		opts.Ports = "top"
	}
	if opts.Timeout <= 0 || opts.Timeout > 30 {
		opts.Timeout = 4
	}
	if opts.Intensity == "" {
		opts.Intensity = "normal"
	}
	switch opts.Intensity {
	case "quiet", "normal", "aggressive":
	default:
		opts.Intensity = "normal"
	}
	if opts.MaxHosts <= 0 || opts.MaxHosts > 256 {
		opts.MaxHosts = 64
	}
	if mode == "recon" {
		opts.AI = false
	}
	if mode == "ai" {
		opts.AI = true
	}
	if opts.Crawl == nil {
		v := mode != "recon"
		opts.Crawl = &v
	}
	if opts.Subdomain == nil {
		v := mode != "recon"
		opts.Subdomain = &v
	}
	if opts.ActiveChecks == nil {
		v := mode != "recon"
		opts.ActiveChecks = &v
	}
}

func (s *Server) handleProjectTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.st.ListTasks(r.PathValue("id"), 200)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	tasks, err := s.st.ListTasks(r.URL.Query().Get("project_id"), limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	project, err := s.st.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	if !project.Authorized {
		fail(w, http.StatusForbidden, "项目未确认授权，禁止创建测试任务")
		return
	}
	var in struct {
		Name    string            `json:"name"`
		Mode    string            `json:"mode"`
		Options model.TaskOptions `json:"options"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = "full"
	}
	switch mode {
	case "recon", "full", "ai":
	default:
		fail(w, http.StatusBadRequest, "无效任务模式")
		return
	}
	targets := normalizeTargets(in.Options.Targets)
	if len(targets) == 0 {
		targets = project.Targets
	}
	if err := validateTaskTargets(project, targets); err != nil {
		fail(w, http.StatusBadRequest, "任务目标越界: "+err.Error())
		return
	}
	if len(targets) == 0 {
		fail(w, http.StatusBadRequest, "没有可用目标")
		return
	}
	in.Options.Targets = targets
	defaultOptions(&in.Options, mode)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = fmt.Sprintf("%s 扫描 %s", modeName(mode), time.Now().Format("01-02 15:04"))
	}
	user := currentUser(r)
	task := &model.Task{
		ProjectID: project.ID, Name: name, Mode: mode, Options: in.Options, CreatedBy: user.ID,
	}
	if err := s.st.CreateTask(task); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "task.create", task.ID, name)
	_ = s.engine.Start(task.ID)
	writeJSON(w, http.StatusCreated, task)
}

func validateTaskTargets(project *model.Project, targets []string) error {
	scope, err := scan.ValidateProjectTargets(project)
	if err != nil {
		return err
	}
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if strings.Contains(t, "://") {
			// HTTP targets keep the strict http/https CheckURL gate. Remote
			// access targets such as stress test SSH challenges use other
			// schemes (ssh://user@host:port); validate their host and port
			// against the same authorized project scope instead of rejecting
			// every non-HTTP scheme and leaving the challenge unschedulable.
			u, err := url.Parse(t)
			if err != nil || u.Hostname() == "" {
				return fmt.Errorf("无效目标: %s", t)
			}
			if strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https") {
				if err := scope.CheckURL(t); err != nil {
					return err
				}
				continue
			}
			host := u.Hostname()
			if p := u.Port(); p != "" {
				port, err := strconv.Atoi(p)
				if err != nil {
					return fmt.Errorf("无效端口: %s", t)
				}
				if err := scope.CheckHostPort(host, port); err != nil {
					return err
				}
			} else if err := scope.CheckHost(host); err != nil {
				return err
			}
			continue
		}
		if err := scope.CheckHost(t); err != nil {
			return err
		}
	}
	return nil
}

// chainSnapshot loads the chain ledger for a project/task and summarises the
// delivery gate, so reports never claim completion while a chain is still open.
func (s *Server) chainSnapshot(projectID, taskID string) ([]*model.Chain, model.DeliveryGate) {
	return engine.SnapshotChains(s.st, projectID, taskID)
}

// reportIDForTask returns the archived report ID for a task, or a fresh one
// when no report exists yet, so the document number matches the stored record.
func (s *Server) reportIDForTask(taskID string) string {
	if reports, err := s.st.ListReports("", taskID); err == nil && len(reports) > 0 {
		return reports[0].ID
	}
	return store.NewReportID()
}

func modeName(mode string) string {
	switch mode {
	case "recon":
		return "侦察"
	case "ai":
		return "AI 自主"
	default:
		return "全量"
	}
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	counts, _ := s.st.Counts(task.ProjectID, task.ID)
	task.Counts = counts
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	if task.Status == model.TaskRunning {
		fail(w, http.StatusConflict, "任务正在运行，请先停止")
		return
	}
	if err := s.st.DeleteTask(task.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "task.delete", task.ID, task.Name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStopTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	s.engine.Stop(task.ID)
	s.audit(r, "task.stop", task.ID, task.Name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

func (s *Server) handleRestartTask(w http.ResponseWriter, r *http.Request) {
	old, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	project, err := s.st.GetProject(old.ProjectID)
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	if err := validateTaskTargets(project, old.Options.Targets); err != nil {
		fail(w, http.StatusBadRequest, "复测目标越界: "+err.Error())
		return
	}
	user := currentUser(r)
	task := &model.Task{
		ProjectID: project.ID, Name: old.Name + " · 复测", Mode: old.Mode, Options: old.Options, CreatedBy: user.ID,
	}
	if err := s.st.CreateTask(task); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "task.restart", task.ID, task.Name)
	_ = s.engine.Start(task.ID)
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleAnalyzeTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	project, err := s.st.GetProject(task.ProjectID)
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	if !project.Authorized {
		fail(w, http.StatusForbidden, "项目未确认授权")
		return
	}
	if _, err := s.st.FirstEnabledProvider(); err != nil {
		fail(w, http.StatusBadRequest, "尚未启用可用模型，请先在「设置 → 模型」添加并启用一个 OpenAI 兼容端点")
		return
	}
	s.aiMu.Lock()
	if s.analyzing[task.ID] {
		s.aiMu.Unlock()
		fail(w, http.StatusConflict, "该任务已有智能分析在进行")
		return
	}
	s.analyzing[task.ID] = true
	s.aiMu.Unlock()
	go func() {
		defer func() {
			s.aiMu.Lock()
			delete(s.analyzing, task.ID)
			s.aiMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		logf := func(level, format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			entry, err := s.st.AddLog(task.ID, level, "ai", msg)
			if err == nil && entry != nil {
				s.hub.Publish(model.Event{Type: "log", TaskID: task.ID, ProjectID: project.ID, Data: entry})
			}
		}
		summary, err := s.ai.Analyze(ctx, project, task, logf)
		if err != nil {
			logf("warn", "智能分析失败: %v", err)
			return
		}
		_ = s.st.SetTaskAISummary(task.ID, summary)
		logf("ai", "智能分析完成")
		latest, _ := s.st.GetTask(task.ID)
		if latest == nil {
			latest = task
		}
		assets, _ := s.st.ListAssets(project.ID, task.ID, "", 2000)
		findings, _ := s.st.ListFindings(project.ID, task.ID, "", "", "", 2000)
		chains, gate := s.chainSnapshot(project.ID, task.ID)
		research, _ := s.st.GetResearch(project.ID, task.ID)
		content := engine.BuildReportDocument(project, latest, s.reportIDForTask(task.ID), assets, findings, chains, gate, s.scopeAudit(task.ID), research)
		updated, err := s.st.UpdateLatestReport(task.ID, content)
		if err != nil {
			logf("warn", "报告更新失败: %v", err)
		} else if !updated {
			_ = s.st.CreateReport(&model.Report{
				ProjectID: project.ID, TaskID: task.ID, Title: project.Name + " 渗透测试报告",
				Format: "markdown", Content: content,
			})
		} else {
			logf("ai", "报告已同步 AI 研判结论")
		}
		s.hub.Publish(model.Event{Type: "task", TaskID: task.ID, ProjectID: project.ID, Data: map[string]string{"ai": "done"}})
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func (s *Server) scopeAudit(taskID string) *model.ScopeAudit {
	denials, total, err := s.st.ScopeDenials(taskID, 12)
	if err != nil {
		return nil
	}
	return &model.ScopeAudit{Total: total, Recent: denials}
}

func (s *Server) handleTaskDenials(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	denials, total, err := s.st.ScopeDenials(taskID, 200)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": denials})
}

func (s *Server) handleTaskReport(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	reports, err := s.st.ListReports("", taskID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(reports) == 0 {
		fail(w, http.StatusNotFound, "报告尚未生成")
		return
	}
	report, err := s.st.GetReport(reports[0].ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleRegenerateReport(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	task, err := s.st.GetTask(taskID)
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	project, err := s.st.GetProject(task.ProjectID)
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	assets, _ := s.st.ListAssets(project.ID, task.ID, "", 2000)
	findings, _ := s.st.ListFindings(project.ID, task.ID, "", "", "", 2000)
	chains, gate := s.chainSnapshot(project.ID, task.ID)
	reportID := s.reportIDForTask(task.ID)
	research, _ := s.st.GetResearch(project.ID, task.ID)
	content := engine.BuildReportDocument(project, task, reportID, assets, findings, chains, gate, s.scopeAudit(task.ID), research)
	updated, err := s.st.UpdateLatestReport(task.ID, content)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !updated {
		report := &model.Report{ID: reportID, ProjectID: project.ID, TaskID: task.ID, Title: project.Name + " 渗透测试报告", Format: "markdown", Content: content}
		if err := s.st.CreateReport(report); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.audit(r, "report.regenerate", task.ID, "重新生成报告")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
