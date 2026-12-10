package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"anqiong/internal/competition"
	"anqiong/internal/model"
)

type competitionInput struct {
	Name               string `json:"name"`
	Platform           string `json:"platform"`
	ProjectID          string `json:"project_id"`
	APIBase            string `json:"api_base"`
	APIToken           string `json:"api_token"`
	TokenHeader        string `json:"token_header"`
	TokenPrefix        string `json:"token_prefix"`
	ListPath           string `json:"list_path"`
	StartPath          string `json:"start_path"`
	SubmitPath         string `json:"submit_path"`
	SubmitMethod       string `json:"submit_method"`
	SubmitContentType  string `json:"submit_content_type"`
	SubmitBody         string `json:"submit_body"`
	SubmitSuccessField string `json:"submit_success_field"`
	SubmitSuccessValue string `json:"submit_success_value"`
	FlagFormat         string `json:"flag_format"`
	GuideText          string `json:"guide_text"`
	VPNConfig          string `json:"vpn_config"`
	VPNUsername        string `json:"vpn_username"`
	VPNPassword        string `json:"vpn_password"`
	CIDR               string `json:"cidr"`
}

func (in competitionInput) draft() *model.CompetitionDraft {
	return &model.CompetitionDraft{
		Name: in.Name, Platform: in.Platform, APIBase: in.APIBase, APIToken: in.APIToken,
		TokenHeader: in.TokenHeader, TokenPrefix: in.TokenPrefix, ListPath: in.ListPath,
		StartPath: in.StartPath, SubmitPath: in.SubmitPath, SubmitMethod: in.SubmitMethod,
		SubmitContentType: in.SubmitContentType, SubmitBody: in.SubmitBody,
		SubmitSuccessField: in.SubmitSuccessField, SubmitSuccessValue: in.SubmitSuccessValue,
		FlagFormat: in.FlagFormat, GuideText: in.GuideText, CIDR: in.CIDR,
	}
}

func (s *Server) handleListCompetitions(w http.ResponseWriter, r *http.Request) {
	items, err := s.st.ListCompetitions()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, c := range items {
		if status, lastErr, _ := s.comp.VPNRuntime(c.ID); status != "" {
			c.VPNStatus = status
			if lastErr != "" {
				c.VPNLastError = lastErr
			}
		}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateCompetition(w http.ResponseWriter, r *http.Request) {
	var in competitionInput
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if strings.TrimSpace(in.VPNConfig) != "" {
		if _, _, err := competition.ParseVPN(in.VPNConfig, in.CIDR); err != nil {
			fail(w, http.StatusBadRequest, "VPN 配置解析失败: "+err.Error())
			return
		}
	}
	user := currentUser(r)
	draft := in.draft()
	if strings.TrimSpace(in.ProjectID) != "" {
		project, err := s.st.GetProject(in.ProjectID)
		if err != nil {
			fail(w, http.StatusNotFound, "项目不存在")
			return
		}
		header := fallbackText(in.TokenHeader, "Authorization")
		prefix := strings.TrimSpace(in.TokenPrefix)
		if prefix == "" && strings.EqualFold(header, "Authorization") {
			prefix = "Bearer"
		}
		comp := &model.Competition{
			Name: fallbackText(in.Name, "赛事 "+time.Now().Format("01-02 15:04")), Platform: fallbackText(in.Platform, "TSecBench"),
			ProjectID: project.ID, APIBase: in.APIBase, TokenHeader: header,
			TokenPrefix: prefix, ListPath: in.ListPath, StartPath: in.StartPath,
			SubmitPath: in.SubmitPath, SubmitMethod: fallbackText(in.SubmitMethod, "POST"),
			SubmitContentType: fallbackText(in.SubmitContentType, "application/json"), SubmitBody: in.SubmitBody,
			SubmitSuccessField: in.SubmitSuccessField, SubmitSuccessValue: in.SubmitSuccessValue,
			FlagFormat: in.FlagFormat, GuideText: in.GuideText, Status: model.CompetitionReady, CreatedBy: user.ID,
		}
		if err := s.st.CreateCompetition(comp, in.APIToken); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		if strings.TrimSpace(in.VPNConfig) != "" {
			if _, err := s.comp.ImportVPN(comp.ID, "赛事 VPN", in.VPNConfig, in.CIDR, in.VPNUsername, in.VPNPassword); err != nil {
				fail(w, http.StatusBadRequest, "VPN 配置解析失败: "+err.Error())
				return
			}
		}
		s.audit(r, "competition.create", comp.ID, comp.Name)
		writeJSON(w, http.StatusCreated, comp)
		return
	}
	comp, err := s.comp.CreateFromDraft(r.Context(), draft, in.VPNConfig, in.VPNUsername, in.VPNPassword, user.ID)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "competition.create", comp.ID, comp.Name)
	writeJSON(w, http.StatusCreated, comp)
}

func (s *Server) handleIntakeCompetition(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CompetitionInput competitionInput `json:"competition"`
		GuideText        string           `json:"guide_text"`
		TicketText       string           `json:"ticket_text"`
		VPNConfig        string           `json:"vpn_config"`
		VPNUsername      string           `json:"vpn_username"`
		VPNPassword      string           `json:"vpn_password"`
		ProviderID       string           `json:"provider_id"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	guide, ticket, vpn := in.GuideText, in.TicketText, in.VPNConfig
	if guide == "" {
		guide = in.CompetitionInput.GuideText
	}
	if vpn == "" {
		vpn = in.CompetitionInput.VPNConfig
	}
	var provider *model.ProviderSecret
	if in.ProviderID != "" {
		if p, err := s.st.GetProvider(in.ProviderID); err == nil {
			provider = p
		}
	}
	var draft *model.CompetitionDraft
	var err error
	warnings := []string{}
	if s.ai == nil {
		draft = competition.DraftFromText(guide, ticket, vpn)
		warnings = append(warnings, "AI 引擎未启用，已使用文本规则解析")
	} else {
		draft, err = s.ai.ExtractCompetitionDraft(r.Context(), provider, guide, ticket, vpn)
		if err != nil {
			draft = competition.DraftFromText(guide, ticket, vpn)
			warnings = append(warnings, "AI 解析失败，已使用文本规则兜底: "+err.Error())
		}
	}
	// 用户显式填写的字段优先于模型抽取，避免模型误改接口路径。
	if strings.TrimSpace(in.CompetitionInput.APIBase) != "" {
		draft.APIBase = in.CompetitionInput.APIBase
	}
	if strings.TrimSpace(in.CompetitionInput.APIToken) != "" {
		draft.APIToken = in.CompetitionInput.APIToken
	}
	if strings.TrimSpace(in.CompetitionInput.Name) != "" {
		draft.Name = in.CompetitionInput.Name
	}
	if strings.TrimSpace(in.CompetitionInput.SubmitPath) != "" {
		draft.SubmitPath = in.CompetitionInput.SubmitPath
	}
	if strings.TrimSpace(in.CompetitionInput.ListPath) != "" {
		draft.ListPath = in.CompetitionInput.ListPath
	}
	if strings.TrimSpace(in.CompetitionInput.StartPath) != "" {
		draft.StartPath = in.CompetitionInput.StartPath
	}
	if strings.TrimSpace(in.CompetitionInput.CIDR) != "" {
		draft.CIDR = in.CompetitionInput.CIDR
	}
	user := currentUser(r)
	comp, err := s.comp.CreateFromDraft(r.Context(), draft, vpn, in.VPNUsername, in.VPNPassword, user.ID)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "competition.intake", comp.ID, comp.Name)
	writeJSON(w, http.StatusCreated, map[string]any{"competition": comp, "warnings": warnings})
}

func (s *Server) handleGetCompetition(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	writeJSON(w, http.StatusOK, comp)
}

func (s *Server) handleUpdateCompetition(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	var in struct {
		Name               *string `json:"name"`
		Platform           *string `json:"platform"`
		APIBase            *string `json:"api_base"`
		APIToken           *string `json:"api_token"`
		TokenHeader        *string `json:"token_header"`
		TokenPrefix        *string `json:"token_prefix"`
		ListPath           *string `json:"list_path"`
		StartPath          *string `json:"start_path"`
		SubmitPath         *string `json:"submit_path"`
		SubmitMethod       *string `json:"submit_method"`
		SubmitContentType  *string `json:"submit_content_type"`
		SubmitBody         *string `json:"submit_body"`
		SubmitSuccessField *string `json:"submit_success_field"`
		SubmitSuccessValue *string `json:"submit_success_value"`
		FlagFormat         *string `json:"flag_format"`
		GuideText          *string `json:"guide_text"`
		Status             *string `json:"status"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if in.Name != nil {
		comp.Name = *in.Name
	}
	if in.Platform != nil {
		comp.Platform = *in.Platform
	}
	if in.APIBase != nil {
		comp.APIBase = *in.APIBase
	}
	if in.TokenHeader != nil {
		comp.TokenHeader = *in.TokenHeader
	}
	if in.TokenPrefix != nil {
		comp.TokenPrefix = *in.TokenPrefix
	}
	if in.ListPath != nil {
		comp.ListPath = *in.ListPath
	}
	if in.StartPath != nil {
		comp.StartPath = *in.StartPath
	}
	if in.SubmitPath != nil {
		comp.SubmitPath = *in.SubmitPath
	}
	if in.SubmitMethod != nil {
		comp.SubmitMethod = *in.SubmitMethod
	}
	if in.SubmitContentType != nil {
		comp.SubmitContentType = *in.SubmitContentType
	}
	if in.SubmitBody != nil {
		comp.SubmitBody = *in.SubmitBody
	}
	if in.SubmitSuccessField != nil {
		comp.SubmitSuccessField = *in.SubmitSuccessField
	}
	if in.SubmitSuccessValue != nil {
		comp.SubmitSuccessValue = *in.SubmitSuccessValue
	}
	if in.FlagFormat != nil {
		comp.FlagFormat = *in.FlagFormat
	}
	if in.GuideText != nil {
		comp.GuideText = *in.GuideText
	}
	if in.Status != nil {
		comp.Status = *in.Status
	}
	if in.APIToken != nil {
		if err := s.st.SetCompetitionToken(comp.ID, strings.TrimSpace(*in.APIToken)); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.st.UpdateCompetition(comp); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "competition.update", comp.ID, comp.Name)
	writeJSON(w, http.StatusOK, comp)
}

func (s *Server) handleDeleteCompetition(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	if comp.VPNStatus == model.VPNRunning {
		_ = s.comp.DisconnectVPN(comp.ID)
	}
	if err := s.st.DeleteCompetition(comp.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "competition.delete", comp.ID, comp.Name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListChallenges(w http.ResponseWriter, r *http.Request) {
	items, err := s.st.ListChallenges(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateChallenge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExternalID  string `json:"external_id"`
		Title       string `json:"title"`
		Category    string `json:"category"`
		Difficulty  string `json:"difficulty"`
		Points      int    `json:"points"`
		Description string `json:"description"`
		Target      string `json:"target"`
		FlagFormat  string `json:"flag_format"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		fail(w, http.StatusBadRequest, "题目名称不能为空")
		return
	}
	if _, err := s.st.GetCompetition(r.PathValue("id")); err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	ch := &model.CompetitionChallenge{
		CompetitionID: r.PathValue("id"), ExternalID: in.ExternalID, Title: in.Title,
		Category: in.Category, Difficulty: in.Difficulty, Points: in.Points, Description: in.Description,
		Target: in.Target, FlagFormat: in.FlagFormat, Status: model.ChallengeImported,
	}
	if err := s.st.UpsertChallenge(ch); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "challenge.create", ch.ID, ch.Title)
	writeJSON(w, http.StatusCreated, ch)
}

func (s *Server) handleImportTargets(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Targets []string `json:"targets"`
		Replace bool     `json:"replace"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(in.Targets) == 0 {
		fail(w, http.StatusBadRequest, "targets 不能为空")
		return
	}
	targets, err := s.comp.ImportTargets(r.PathValue("id"), in.Targets, in.Replace)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	uid := ""
	if u := currentUser(r); u != nil {
		uid = u.ID
	}
	s.st.AddAudit(uid, "competition.targets", r.PathValue("id"), strings.Join(in.Targets, ","), r.RemoteAddr)
	writeJSON(w, http.StatusOK, map[string]any{"targets": targets})
}

func (s *Server) handleSyncChallenges(w http.ResponseWriter, r *http.Request) {
	items, err := s.comp.SyncChallenges(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, "competition.sync", r.PathValue("id"), fmt.Sprintf("%d challenges", len(items)))
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) handleImportVPN(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Config   string `json:"config"`
		CIDR     string `json:"cidr"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	profile, err := s.comp.ImportVPN(r.PathValue("id"), in.Name, in.Config, in.CIDR, in.Username, in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "competition.vpn.import", profile.ID, profile.RemoteHost)
	writeJSON(w, http.StatusCreated, profile)
}

func (s *Server) handleGetVPN(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	profile, _ := s.st.GetVPNProfileByCompetition(comp.ID)
	status, lastError, logTail := s.comp.VPNRuntime(comp.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"competition_id": comp.ID, "profile": profile, "status": status,
		"last_error": lastError, "log_tail": logTail, "vpn_remote": comp.VPNRemote,
		"vpn_cidr": comp.VPNCIDR, "connected_at": comp.VPNConnectedAt,
	})
}

func (s *Server) handleConnectVPN(w http.ResponseWriter, r *http.Request) {
	if err := s.comp.ConnectVPN(r.Context(), r.PathValue("id")); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, "competition.vpn.connect", r.PathValue("id"), "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": model.VPNRunning})
}

func (s *Server) handleDisconnectVPN(w http.ResponseWriter, r *http.Request) {
	if err := s.comp.DisconnectVPN(r.PathValue("id")); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "competition.vpn.disconnect", r.PathValue("id"), "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": model.VPNStopped})
}

func (s *Server) handleStartChallenge(w http.ResponseWriter, r *http.Request) {
	ch, err := s.comp.StartChallenge(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func (s *Server) handleCloseChallenge(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.comp.CloseChallenge(r.Context(), id); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, "challenge.close", id, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSolveChallenge(w http.ResponseWriter, r *http.Request) {
	ch, err := s.st.GetChallenge(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "题目不存在")
		return
	}
	comp, err := s.st.GetCompetition(ch.CompetitionID)
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	if ch.Status == model.ChallengeSolved {
		fail(w, http.StatusBadRequest, "该题已解，不需要重复解题")
		return
	}
	if ch.Status == model.ChallengeSolving && ch.TaskID != "" {
		fail(w, http.StatusConflict, "该题已有 AI 解题任务在运行")
		return
	}
	task, err := s.createChallengeTask(r.Context(), comp, ch, currentUser(r).ID)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, "challenge.solve", ch.ID, ch.Title)
	writeJSON(w, http.StatusAccepted, task)
}

// createChallengeTask 是单题和自动批量解题共用的任务构造器。
// 调用方负责已解/正在解的重复校验；这里只负责容器、授权范围、任务和引擎启动。
func (s *Server) createChallengeTask(ctx context.Context, comp *model.Competition, ch *model.CompetitionChallenge, userID string) (*model.Task, error) {
	if strings.TrimSpace(ch.Target) == "" {
		started, err := s.comp.StartChallenge(ctx, ch.ID)
		if err != nil {
			return nil, fmt.Errorf("题目未启动且自动启动失败: %w", err)
		}
		ch = started
	}
	if strings.TrimSpace(ch.Target) == "" {
		return nil, fmt.Errorf("题目没有目标地址，请先启动容器或手动填写")
	}
	if err := s.comp.EnsureTarget(comp.ID, ch.Target); err != nil {
		return nil, fmt.Errorf("把题目目标加入项目授权范围失败: %w", err)
	}
	project, err := s.st.GetProject(comp.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("赛事项目不存在: %w", err)
	}
	if err := validateTaskTargets(project, []string{ch.Target}); err != nil {
		return nil, fmt.Errorf("题目目标不在项目授权范围: %w", err)
	}
	opts := model.TaskOptions{
		Targets: []string{ch.Target}, Ports: "top", Timeout: 4, Intensity: "normal", MaxHosts: 4,
		AI: true, Crawl: boolPtr(true), Subdomain: boolPtr(false), ActiveChecks: boolPtr(true),
		CompetitionID: comp.ID, ChallengeID: ch.ID,
	}
	// AI 模式沿用已有的默认选项，避免赛事任务绕过普通任务的端口/并发约束。
	defaultOptions(&opts, "ai")
	task := &model.Task{ProjectID: project.ID, Name: "赛事解题 · " + ch.Title, Mode: "ai", Options: opts, CreatedBy: userID}
	if err := s.st.CreateTask(task); err != nil {
		return nil, err
	}
	_ = s.st.SetChallengeTask(ch.ID, task.ID, model.ChallengeSolving)
	if err := s.engine.Start(task.ID); err != nil {
		_ = s.st.SetChallengeTask(ch.ID, task.ID, model.ChallengeFailed)
		return nil, err
	}
	return task, nil
}

func (s *Server) handleSubmitFlag(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Flag string `json:"flag"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	ch, err := s.st.GetChallenge(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "题目不存在")
		return
	}
	sub, err := s.comp.SubmitFlag(r.Context(), ch.CompetitionID, ch.ID, in.Flag)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, "challenge.submit", ch.ID, sub.Verdict)
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) handleChallengeSubmissions(w http.ResponseWriter, r *http.Request) {
	items, err := s.st.ListSubmissions(r.PathValue("id"), 100)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func fallbackText(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

func boolPtr(v bool) *bool { return &v }
