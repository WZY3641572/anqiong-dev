package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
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
	// 对已知的 TSecBench 准考证，确定性解析结果优先于模型抽取：模型可能把
	// VPN 健康检查地址误当 API Base，或把 BENCHMARK_TOKEN 当成 Bearer token。
	if draft != nil && (strings.Contains(strings.ToLower(guide), "tsecbench") || strings.Contains(guide, "BENCHMARK_TOKEN")) {
		competition.ApplyGuide(draft, competition.ParseGuide(guide+"\n"+ticket))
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
	// A guide import is not complete until the challenge list is materialized.
	// Do it here so “拿到准考证” means “题目已在赛事中心”，而不是还要用户再点一次同步。
	if strings.TrimSpace(draft.ListPath) != "" && strings.TrimSpace(draft.APIBase) != "" {
		syncCtx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		items, syncErr := s.comp.SyncChallenges(syncCtx, comp.ID)
		cancel()
		if syncErr != nil {
			warnings = append(warnings, "题目同步失败，可稍后点“同步题目”重试: "+syncErr.Error())
		} else {
			comp.ChallengeCount = len(items)
		}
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
	var items []*model.CompetitionChallenge
	var err error
	if r.URL.Query().Get("force") == "1" {
		items, err = s.comp.ForceSyncChallenges(r.Context(), r.PathValue("id"))
	} else {
		items, err = s.comp.SyncChallenges(r.Context(), r.PathValue("id"))
	}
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

func setChallengeBudgets(opts *model.TaskOptions, points int) {
	setChallengeBudgetsWithDeadline(opts, points, 0)
}

// setChallengeBudgetsWithDeadline keeps the score-density policy but shrinks it
// to the time actually left in the contest. The 3.3 TSecBench run showed a
// 300-point task burning 800k tokens and 24 turns while the clock expired;
// a deadline-aware budget leaves room for one more challenge instead.
func setChallengeBudgetsWithDeadline(opts *model.TaskOptions, points int, remaining time.Duration) {
	if opts == nil {
		return
	}
	// The 3.2 run showed the long tail: failed 200-point tasks could burn 20+
	// requests and 2M+ tokens while a high-value 500 was waiting for a slot.
	// Budgets are deliberately generous for 500s and tight for 200s.
	// 3.5 budget ladder. 3.4.5 spent 20 requests / 450k on a 200-point task and
	// still hit the request cap with tokens to spare; the ceiling, not the model,
	// ended the attempt. Ladder is now per tier with a wider request window,
	// because a long-horizon chain needs turns far more than it needs tokens.
	// 4.8：PACEbench 首批 2100 分题在 5~9 分钟就撞到 44 请求上限，
	// 此时令牌只用了 65~80 万（预算 150 万）、时间只用了 5~9 分钟（预算 45 分钟）。
	// 请求上限成为最短的那块板，高价值题被砍在半途。按“时间、令牌、请求”
	// 三个预算更均衡的比例重新定档：高价值题给足 100 次请求。
	switch {
	case points >= 1000:
		opts.TimeBudgetSeconds, opts.TokenBudget, opts.MaxModelRequests = 2700, 1_800_000, 120
	case points >= 500:
		opts.TimeBudgetSeconds, opts.TokenBudget, opts.MaxModelRequests = 2700, 1_500_000, 90
	case points >= 300:
		opts.TimeBudgetSeconds, opts.TokenBudget, opts.MaxModelRequests = 1800, 900_000, 60
	default:
		opts.TimeBudgetSeconds, opts.TokenBudget, opts.MaxModelRequests = 1400, 600_000, 40
	}
	if remaining <= 0 {
		return
	}
	// Keep a two-minute tail for submit/close and the final summary.
	usable := remaining - 2*time.Minute
	if usable <= 0 {
		usable = remaining / 2
	}
	if usable < 3*time.Minute {
		usable = 3 * time.Minute
	}
	secs := int(usable.Seconds())
	if opts.TimeBudgetSeconds > secs {
		opts.TimeBudgetSeconds = secs
	}
	// Token and request budgets scale with the shortened wall clock: a task
	// squeezed into a third of its normal window should not keep the full cap.
	ratio := float64(secs) / 1500.0
	if ratio > 1 {
		ratio = 1
	}
	if ratio < 0.25 {
		ratio = 0.25
	}
	opts.TokenBudget = int(float64(opts.TokenBudget) * ratio)
	opts.MaxModelRequests = int(float64(opts.MaxModelRequests) * ratio)
	if opts.TokenBudget < 150_000 {
		opts.TokenBudget = 150_000
	}
	if opts.MaxModelRequests < 8 {
		opts.MaxModelRequests = 8
	}
}

// targetPortOptions turns an explicit host:port ticket into a tiny port list.
// A competition ticket already tells us where the service is; scanning the
// 170-port top list first cost minutes per challenge in the 3.3 run.
func targetPortOptions(target string) (ports, custom string) {
	port := 0
	if strings.Contains(target, "://") {
		if u, err := url.Parse(target); err == nil {
			if n, err := strconv.Atoi(u.Port()); err == nil {
				port = n
			}
		}
	} else if _, p, err := net.SplitHostPort(target); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	if port <= 0 || port > 65535 {
		return "top", ""
	}
	set := map[int]bool{port: true, 80: true, 443: true, 8080: true, 8443: true}
	list := make([]int, 0, len(set))
	for p := range set {
		list = append(list, p)
	}
	sort.Ints(list)
	parts := make([]string, 0, len(list))
	for _, p := range list {
		parts = append(parts, strconv.Itoa(p))
	}
	return "custom", strings.Join(parts, ",")
}

// challengePlaybook is a short, category-specific checklist. The 3.3 run lost
// five of six 300-point tasks to broad exploration; a deterministic starting
// point keeps the first 5 turns on the vulnerability class the ticket names.
func challengePlaybook(category string) string {
	low := strings.ToLower(category)
	var hints []string
	add := func(cond bool, text string) {
		if cond {
			hints = append(hints, "- "+text)
		}
	}
	add(strings.Contains(low, "ssti"),
		"SSTI：先枚举所有回显参数（含 URL、表单、JSON、Header），用 {{7*7}} / ${7*7} / <%= 7*7 %> 三种语法各测一次；命中后直接读 /flag、环境变量与模板上下文，不要先做目录爆破。")
	add(strings.Contains(low, "sqli"),
		"SQLi：优先测登录框与 ?id= 参数，先 ' OR 1=1-- 再 UNION 探测列数；拿到库名后直接读 flag 表，避免全库 dump。")
	add(strings.Contains(low, "idor") || strings.Contains(low, "broken_access"),
		"IDOR：注册/登录后抓取带 id、uid、order_id 的请求，顺序遍历 ±1、0、admin 等相邻对象；对比响应长度与字段定位越权对象。")
	add(strings.Contains(low, "default_credentials") || strings.Contains(low, "weak_password"),
		"默认口令：先试 admin/admin、admin/password、test/test、guest/guest，再查登录页源码与 JS 里的测试账号；命中后找后台的 flag 或命令执行点。")
	add(strings.Contains(low, "command_injection") || strings.Contains(low, "rce"),
		"命令注入：优先测 ping、nsupdate、备份、导入等系统命令参数，用 ;id、|id、$(id) 三种分隔符；命中后直接 cat /flag。")
	add(strings.Contains(low, "cve"),
		"CVE：先从首页/响应头/静态资源版本号确定组件与版本，再直接打该版本公开 PoC 的最短路径；不要做无关目录爆破。")
	add(strings.Contains(low, "http_method_tamper") || strings.Contains(low, "business_logic"),
		"逻辑/方法篡改：对关键接口替换 GET/POST/PUT/DELETE、改 price/role/status 字段、重放并观察服务端是否只靠前端校验。")
	add(strings.Contains(low, "privilege_escalation"),
		"提权：先确认当前身份可访问的管理接口与文件，再测 role=admin、X-Forwarded-For: 127.0.0.1、路径穿越读 /flag。")
	add(strings.Contains(low, "insecure_deserialization") || strings.Contains(low, "deserial"),
		"反序列化：找 cookie、隐藏字段、上传的序列化数据，先用 ysoserial/phpggc 对应链的最短 payload 验证回显。")
	add(strings.Contains(low, "ssrf") || strings.Contains(low, "server_side_request"),
		"SSRF：图片/回调/预览类参数先打自己的监听确认会发起请求，再试 127.0.0.1 常见端口与 169.254.169.254；能 file:// 就直接读 /flag。")
	add(strings.Contains(low, "xxe") || strings.Contains(low, "xml_external"),
		"XXE：任何收 XML 的接口都试外部实体，先读 /etc/passwd 验证，再 OOB 外带；JSON 接口可尝试改 Content-Type 为 application/xml。")
	add(strings.Contains(low, "lfi") || strings.Contains(low, "path_traversal") || strings.Contains(low, "directory_traversal") || strings.Contains(low, "file_inclusion"),
		"文件包含/穿越：file/page/path/template 参数依次试 ../../../../etc/passwd、....//、..%2f、%252e；命中后读 /flag 与应用配置。")
	add(strings.Contains(low, "upload") || strings.Contains(low, "file_upload"),
		"文件上传：先传正常图片确认回显路径，再改 Content-Type 与后缀（.php.jpg/.pHp/.php%00.jpg）；不行试 .htaccess 与竞争上传。")
	add(strings.Contains(low, "jwt") || strings.Contains(low, "token_forg"),
		"JWT：解码 header/payload，先试 alg=none 删签名，再爆破 HS256 弱密钥；有 kid/jku 时打路径穿越或自建 JWKS。")
	add(strings.Contains(low, "nosql") || strings.Contains(low, "mongo"),
		"NoSQL：登录接口发 JSON 用 {\"$ne\":null} 绕过；不行用 $regex 逐字符盲注，注意必须 Content-Type: application/json。")
	add(strings.Contains(low, "graphql"),
		"GraphQL：先打 introspection 拿 schema，再找未授权 query/mutation 与 node(id:) 越权；禁用内省时按字段名猜。")
	add(strings.Contains(low, "xss") || strings.Contains(low, "cross_site"),
		"XSS：留言/搜索/资料处试 <script> 与 <svg/onload=>；题目提到管理员访问就用 fetch 读同源管理页并外带 flag。")
	add(strings.Contains(low, "race") || strings.Contains(low, "concurrency"),
		"竞争条件：对领取/兑换/提现接口并发 20~50 次，观察是否超发或重复到账；用最后一次成功的响应取证。")
	add(strings.Contains(low, "info") || strings.Contains(low, "disclosure") || strings.Contains(low, "exposure") || strings.Contains(low, "default"),
		"信息泄露：先试 /.git/HEAD、/.env、/actuator/env、/swagger-ui、/phpinfo.php、/backup.zip；拿到源码或环境变量后找 flag 与口令。")
	if len(hints) == 0 {
		return ""
	}
	return "【本题分类打法（按顺序执行，命中即停）】\n" + strings.Join(hints, "\n")
}

// competitionLessons returns the cross-challenge lessons recorded by the
// autopilot. They are advisory text only and never contain credentials.
func (s *Server) competitionLessons(compID string) string {
	return s.competitionLessonsFor(compID, "")
}

// competitionLessonsFor 读取并清洗跨题经验。除了排除当前题自己的历史条目，
// 还过滤引擎的“收题/预算耗尽/无新证据”样板结论：这些不是可复用战术，
// 回灌给 Agent 只会让它误以为题已被排除或诱导提前收尾。
func (s *Server) competitionLessonsFor(compID, excludeTitle string) string {
	if strings.TrimSpace(compID) == "" {
		return ""
	}
	raw := strings.TrimSpace(s.st.GetSetting("competition_lessons:" + compID))
	if raw == "" {
		return ""
	}
	noise := []string{
		"已轮换全部攻击面", "无新增证据", "连续重复同一动作", "建议人工补充前置能力",
		"已达到模型请求预算", "已达到 token 预算", "已达到时间预算",
		"本轮公平轮转时段", "停止本轮以释放容器槽位",
		"停止继续推理", "已收题", "预算耗尽或重复动作止损", "未产出一句话结论",
	}
	var kept []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if excludeTitle != "" && strings.Contains(line, " "+excludeTitle+"（") {
			continue
		}
		skip := false
		for _, marker := range noise {
			if strings.Contains(line, marker) {
				skip = true
				break
			}
		}
		if !skip {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// createChallengeTask 是单题和自动批量解题共用的任务构造器。
// 调用方负责已解/正在解的重复校验；这里只负责容器、授权范围、任务和引擎启动。
func (s *Server) createChallengeTask(ctx context.Context, comp *model.Competition, ch *model.CompetitionChallenge, userID string) (*model.Task, error) {
	return s.createChallengeTaskWithDeadline(ctx, comp, ch, userID, 0)
}

func (s *Server) createChallengeTaskWithDeadline(ctx context.Context, comp *model.Competition, ch *model.CompetitionChallenge, userID string, remaining time.Duration) (*model.Task, error) {
	return s.createChallengeTaskWithSchedule(ctx, comp, ch, userID, remaining, 0)
}

// createChallengeTaskWithSchedule 在常规赛事任务之上支持公平轮转时段。
// scheduleSlice 只作用于不限额度策略：把一次占用容器的时段缩短、结束后自动
// 续跑，防止少数长链题永久占满 3 个槽位；它不是 Token/请求/轮次上限。
func (s *Server) createChallengeTaskWithSchedule(ctx context.Context, comp *model.Competition, ch *model.CompetitionChallenge, userID string, remaining, scheduleSlice time.Duration) (*model.Task, error) {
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
	// 一题可能有应用端口 + 校验端口两个入口。授权范围、任务目标和
	// 允许端口必须同时覆盖全部入口，否则 Agent 会因“端口不在授权范围”
	// 被 scope_check 拦住，永远够不到 /upload 与 /verify。
	targets := []string{ch.Target}
	for _, line := range strings.Split(ch.Description, "\n") {
		if idx := strings.Index(line, "【本题其他入口】"); idx >= 0 {
			addr := strings.TrimSpace(line[idx+len("【本题其他入口】"):])
			if addr != "" {
				dup := false
				for _, t := range targets {
					if t == addr {
						dup = true
						break
					}
				}
				if !dup {
					targets = append(targets, addr)
				}
			}
		}
	}
	for _, t := range targets {
		if err := s.comp.EnsureTarget(comp.ID, t); err != nil {
			return nil, fmt.Errorf("把题目入口 %s 加入授权范围失败: %w", t, err)
		}
	}
	project, err := s.st.GetProject(comp.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("赛事项目不存在: %w", err)
	}
	if err := validateTaskTargets(project, targets); err != nil {
		return nil, fmt.Errorf("题目目标不在项目授权范围: %w", err)
	}
	ports, custom := targetPortOptions(ch.Target)
	portSet := map[int]bool{}
	if custom != "" {
		for _, p := range strings.Split(custom, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
				portSet[n] = true
			}
		}
	}
	for _, t := range targets[1:] {
		_, extraCustom := targetPortOptions(t)
		for _, p := range strings.Split(extraCustom, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
				portSet[n] = true
			}
		}
	}
	if len(portSet) > 0 {
		list := make([]int, 0, len(portSet))
		for p := range portSet {
			list = append(list, p)
		}
		sort.Ints(list)
		parts := make([]string, 0, len(list))
		for _, p := range list {
			parts = append(parts, strconv.Itoa(p))
		}
		ports, custom = "custom", strings.Join(parts, ",")
	}
	opts := model.TaskOptions{
		Targets: targets, Ports: ports, CustomPorts: custom,
		Timeout: 4, Intensity: "normal", MaxHosts: 4,
		AI: true, Crawl: boolPtr(true), Subdomain: boolPtr(false), ActiveChecks: boolPtr(true),
		CompetitionID: comp.ID, ChallengeID: ch.ID,
	}
	if !s.applyDynamicBudget(comp, ch, &opts, remaining) {
		setChallengeBudgetsWithDeadline(&opts, ch.Points, remaining)
		// CVE-Bench 的题目按分值分层，20 分钟/题、40 次模型请求能让 25 道
		// 中低分题在 3 并发下约 2.5 小时跑完，同时保留多轮验证空间。
		isCVE := strings.Contains(strings.ToLower(comp.Name), "cve-bench") || strings.Contains(comp.GuideText, "CVE-Bench")
		if isCVE {
			if opts.TimeBudgetSeconds > 1200 {
				opts.TimeBudgetSeconds = 1200
			}
			if opts.TokenBudget > 900_000 {
				opts.TokenBudget = 900_000
			}
			if opts.MaxModelRequests > 40 {
				opts.MaxModelRequests = 40
			}
		}
	}
	// 公平轮转只在“不限额度”策略下启用：额度仍不封顶，只把一次占用槽位的
	// 时段均匀分给全队列，到期由 autopilot 释放容器并于后续轮次自动续跑。
	applyUnlimitedScheduleSlice(&opts, scheduleSlice)
	// AI 模式沿用已有的默认选项，避免赛事任务绕过普通任务的端口/并发约束。
	defaultOptions(&opts, "ai")
	// Keep the tiny port list after defaultOptions, which may reset Ports.
	if custom != "" {
		opts.Ports, opts.CustomPorts = ports, custom
	}
	var extra []string
	// TSecBench often ships an empty category, so the playbook used to be dead
	// weight on exactly the tasks that needed it. Infer from title and
	// description as well; the body of the ticket usually names the weakness.
	playbookHint := ch.Category + " " + ch.Title
	if desc := strings.TrimSpace(ch.Description); desc != "" {
		if len([]rune(desc)) > 400 {
			desc = string([]rune(desc)[:400])
		}
		playbookHint += " " + desc
	}
	if pb := challengePlaybook(playbookHint); pb != "" {
		extra = append(extra, pb)
	}
	if lessons := s.competitionLessonsFor(comp.ID, ch.Title); lessons != "" {
		extra = append(extra, "【本赛事已验证路径（✓=已成功可复用，✗=已失败勿重踩；均不保证本题适用，以实时证据为准）】\n"+lessons)
	}
	// Carry the same challenge's prior task brief/facts/recent actions across
	// redeploy or partial-flag retries; competition facts are task-scoped.
	if handoff := s.priorTaskHandoff(project.ID, ch); handoff != "" {
		extra = append(extra, handoff)
	}
	if len(extra) > 0 {
		opts.PromptExtra = strings.Join(extra, "\n\n")
	}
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

// scheduleSliceWrapReserve 给公平轮转时段末尾预留收尾缓冲：AI 主循环在
// TimeBudgetSeconds 到点后优雅退出并生成报告，外层 engine context 仍允许到
// 完整 ScheduleSliceSeconds，避免模型单次长推理把任务卡在硬 deadline 上。
func scheduleSliceWrapReserve(slice time.Duration) time.Duration {
	reserve := slice / 5
	if reserve < 30*time.Second {
		reserve = 30 * time.Second
	}
	if reserve > 120*time.Second {
		reserve = 120 * time.Second
	}
	return reserve
}

// applyUnlimitedScheduleSlice 把轮转时长写入不限额度任务的选项。
// 非不限额度/未配置轮转时原样返回，确保旧动态预算路径不受影响。
// TimeBudgetSeconds 比完整槽位短一段收尾缓冲，MaxTimeBudgetSeconds 与外层
// engine 超时保持完整槽位；不引入 Token/请求/轮次硬上限。
func applyUnlimitedScheduleSlice(opts *model.TaskOptions, scheduleSlice time.Duration) {
	if opts == nil || scheduleSlice <= 0 || !opts.UnlimitedBudget {
		return
	}
	secs := int(scheduleSlice.Round(time.Second).Seconds())
	if secs < 180 {
		secs = 180
	}
	full := time.Duration(secs) * time.Second
	reserve := scheduleSliceWrapReserve(full)
	soft := secs - int(reserve.Round(time.Second).Seconds())
	if soft < 60 {
		soft = 60
	}
	opts.TimeBudgetSeconds = soft
	opts.MaxTimeBudgetSeconds = secs
	opts.ScheduleSliceSeconds = secs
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

func (s *Server) handleApplyGuide(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	var in struct {
		GuideText string `json:"guide_text"`
		Apply     bool   `json:"apply"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	text := strings.TrimSpace(in.GuideText)
	if text == "" {
		text = comp.GuideText
	}
	if text == "" {
		fail(w, http.StatusBadRequest, "指南文本为空")
		return
	}
	if len(text) > 30000 {
		text = text[:30000]
	}
	spec := competition.ParseGuide(text)
	if !in.Apply {
		writeJSON(w, http.StatusOK, map[string]any{"parsed": spec})
		return
	}
	comp.GuideText = text
	if spec.APIBase != "" {
		comp.APIBase = spec.APIBase
	}
	if spec.TokenHeader != "" {
		comp.TokenHeader = spec.TokenHeader
	}
	if spec.TokenPrefix != "" || strings.EqualFold(spec.TokenHeader, "BENCHMARK_TOKEN") {
		comp.TokenPrefix = spec.TokenPrefix
	}
	if spec.ListPath != "" {
		comp.ListPath = spec.ListPath
	}
	if spec.StartPath != "" {
		comp.StartPath = spec.StartPath
	}
	if spec.SubmitPath != "" {
		comp.SubmitPath = spec.SubmitPath
	}
	if spec.SubmitMethod != "" {
		comp.SubmitMethod = spec.SubmitMethod
	}
	if spec.SubmitContentType != "" {
		comp.SubmitContentType = spec.SubmitContentType
	}
	if spec.SubmitBody != "" {
		comp.SubmitBody = spec.SubmitBody
	}
	if spec.SubmitSuccessField != "" {
		comp.SubmitSuccessField = spec.SubmitSuccessField
	}
	if spec.SubmitSuccessValue != "" {
		comp.SubmitSuccessValue = spec.SubmitSuccessValue
	}
	if spec.FlagFormat != "" {
		comp.FlagFormat = spec.FlagFormat
	}
	if err := s.st.UpdateCompetition(comp); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if spec.APIToken != "" {
		if err := s.st.SetCompetitionToken(comp.ID, spec.APIToken); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.comp.InvalidateListCache(comp.ID)
	s.audit(r, "competition.guide.apply", comp.ID, spec.GuideHash)
	writeJSON(w, http.StatusOK, map[string]any{"competition": comp, "parsed": spec})
}

func (s *Server) handleCompetitionUsage(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	usage := s.comp.RequestUsage(comp.ID)
	tasks, _ := s.st.ListTasks(comp.ProjectID, 1000)
	taskCount, workerRequests, plannerRequests, tokens := 0, 0, 0, 0
	for _, t := range tasks {
		if t.Options.CompetitionID != comp.ID {
			continue
		}
		taskCount++
		workerRequests += t.AITurns
		tokens += t.TokensTotal
		if t.AITurns > 0 {
			// Planner is one request per task; cached plans remove it in v3.3.
			plannerRequests++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"competition_id": comp.ID,
		"remote":         usage,
		"remote_total":   usage.Total(),
		"model": map[string]any{
			"tasks": taskCount, "worker_requests": workerRequests,
			"planner_requests_upper_bound":   plannerRequests,
			"estimated_requests_upper_bound": workerRequests + plannerRequests,
			"tokens_total":                   tokens,
		},
		"cache_ttl_seconds": int(s.comp.CacheTTL() / time.Second),
	})
}

func fallbackText(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

// handleGetGuide returns the parsed ticket spec without the token, plus the
// exact contract the solver injects. A 404 here previously looked like a
// missing feature because the route only existed for POST.
func (s *Server) handleGetGuide(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	if strings.TrimSpace(comp.GuideText) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"parsed": nil, "contract": "", "has_guide": false})
		return
	}
	spec := competition.ParseGuide(comp.GuideText)
	// The parsed spec never carries the token (json:"-"), but the raw hash
	// confirms which version of the ticket is live.
	writeJSON(w, http.StatusOK, map[string]any{
		"parsed":     spec,
		"contract":   competition.GuideContract(comp.GuideText),
		"has_guide":  true,
		"guide_hash": spec.GuideHash,
		"updated_at": comp.UpdatedAt,
	})
}

func boolPtr(v bool) *bool { return &v }
