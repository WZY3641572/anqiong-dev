package api

import (
	"fmt"
	"net/http"
	"strings"

	"anqiong/internal/model"
)

type chainInput struct {
	FindingID string `json:"finding_id"`
	TaskID    string `json:"task_id"`
	Title     string `json:"title"`
	Depth     int    `json:"depth"`
}

func (s *Server) handleListChains(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	chains, err := s.st.ListChains(q.Get("project_id"), q.Get("task_id"), q.Get("status"), queryInt(q.Get("limit"), 500))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, c := range chains {
		attempts, blocked, exploited, last, _ := s.st.ChainStats(c.ID)
		c.AttemptCount, c.BlockedCount, c.ExploitedCount, c.LastVerdict = attempts, blocked, exploited, last
		c.IdleStreak, _ = s.st.IdleStreak(c.ID)
		c.StopLoss = c.IdleStreak >= 3
		c.HardStop = c.IdleStreak >= 6
	}
	writeJSON(w, http.StatusOK, chains)
}

func (s *Server) handleCreateChain(w http.ResponseWriter, r *http.Request) {
	var in chainInput
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.FindingID = strings.TrimSpace(in.FindingID)
	if in.FindingID == "" {
		fail(w, http.StatusBadRequest, "必须关联一个已确认漏洞")
		return
	}
	finding, err := s.st.GetFinding(in.FindingID)
	if err != nil {
		fail(w, http.StatusNotFound, "漏洞不存在")
		return
	}
	if searching, err := s.st.GetChainByFinding(finding.ID); err == nil && searching != nil && searching.ID != "" {
		fail(w, http.StatusConflict, "该漏洞已有利用链: "+searching.ID)
		return
	}
	project, err := s.st.GetProject(finding.ProjectID)
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	if !project.Authorized {
		fail(w, http.StatusForbidden, "项目未确认授权，禁止创建利用链")
		return
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = finding.Title
	}
	if len(title) > 200 {
		title = title[:200]
	}
	depth := in.Depth
	if depth < 0 || depth > model.MaxChainDepth {
		depth = 0
	}
	user := currentUser(r)
	c := &model.Chain{
		ProjectID: project.ID, TaskID: finding.TaskID, FindingID: finding.ID,
		Title: title, Depth: depth, Status: model.ChainOpen, CreatedBy: user.ID,
	}
	if in.TaskID != "" {
		c.TaskID = strings.TrimSpace(in.TaskID)
	}
	if err := s.st.CreateChain(c); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "chain.create", c.ID, c.Title)
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleGetChain(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.GetChain(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "利用链不存在")
		return
	}
	attempts, blocked, exploited, last, _ := s.st.ChainStats(c.ID)
	c.AttemptCount, c.BlockedCount, c.ExploitedCount, c.LastVerdict = attempts, blocked, exploited, last
	c.IdleStreak, _ = s.st.IdleStreak(c.ID)
	c.StopLoss = c.IdleStreak >= 3
	c.HardStop = c.IdleStreak >= 6
	list, err := s.st.ListChainAttempts(c.ID, 300)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chain": c, "attempts": list, "steps": model.ChainDepthSteps, "min_blocked_variants": model.MinBlockedVariants})
}

type chainAttemptInput struct {
	Depth    int    `json:"depth"`
	Payload  string `json:"payload"`
	Evidence string `json:"evidence"`
	Verdict  string `json:"verdict"`
	Note     string `json:"note"`
}

func (s *Server) handleAddChainAttempt(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.GetChain(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "利用链不存在")
		return
	}
	if c.Status != model.ChainOpen {
		fail(w, http.StatusConflict, "利用链已收口，需先重新打开")
		return
	}
	var in chainAttemptInput
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if in.Depth < 0 || in.Depth > model.MaxChainDepth {
		fail(w, http.StatusBadRequest, "链深度需为 0-6")
		return
	}
	switch in.Verdict {
	case model.VerdictExploited, model.VerdictBlocked, model.VerdictUnclear:
	default:
		fail(w, http.StatusBadRequest, "verdict 必须是 exploited / blocked / unclear")
		return
	}
	in.Payload = strings.TrimSpace(in.Payload)
	in.Evidence = strings.TrimSpace(in.Evidence)
	if in.Verdict == model.VerdictExploited && in.Evidence == "" {
		fail(w, http.StatusBadRequest, "打穿必须填写证据（请求/响应/命令输出）")
		return
	}
	if len(in.Payload) > 4000 || len(in.Evidence) > 20000 || len(in.Note) > 2000 {
		fail(w, http.StatusBadRequest, "内容过长")
		return
	}
	attempt := &model.ChainAttempt{
		ChainID: c.ID, Depth: in.Depth, Payload: in.Payload, Evidence: in.Evidence,
		Verdict: in.Verdict, Note: strings.TrimSpace(in.Note),
	}
	if err := s.st.AddChainAttempt(attempt); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if in.Verdict == model.VerdictExploited && in.Depth > c.Depth {
		_ = s.st.UpdateChainDepth(c.ID, in.Depth)
		c.Depth = in.Depth
	}
	attempts, blocked, exploited, last, _ := s.st.ChainStats(c.ID)
	c.AttemptCount, c.BlockedCount, c.ExploitedCount, c.LastVerdict = attempts, blocked, exploited, last
	c.DepthLabel = model.DepthLabel(c.Depth)
	s.audit(r, "chain.attempt", c.ID, fmt.Sprintf("depth=%d verdict=%s", in.Depth, in.Verdict))
	writeJSON(w, http.StatusCreated, map[string]any{"attempt": attempt, "chain": c})
}

type chainCloseInput struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (s *Server) handleCloseChain(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.GetChain(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "利用链不存在")
		return
	}
	if c.Status != model.ChainOpen {
		fail(w, http.StatusConflict, "利用链已收口")
		return
	}
	var in chainCloseInput
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = model.ChainClosed
	}
	if status != model.ChainClosed && status != model.ChainDropped {
		fail(w, http.StatusBadRequest, "status 必须是 closed 或 dropped")
		return
	}
	reason := strings.TrimSpace(in.Reason)
	attempts, _, exploited, last, err := s.st.ChainStats(c.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if status == model.ChainClosed && c.Depth < model.MaxChainDepth && exploited == 0 {
		fail(w, http.StatusBadRequest, "链上还没有任何打穿记录，不能标记为已完成；请用 dropped 说明放弃原因")
		return
	}
	if status == model.ChainDropped {
		if reason == "" {
			fail(w, http.StatusBadRequest, "放弃利用链必须填写原因")
			return
		}
		if last == model.VerdictBlocked {
			depth := c.Depth
			if d, err := s.st.LastAttemptDepth(c.ID); err == nil {
				depth = d
			}
			variants, err := s.st.BlockedVariantsAtDepth(c.ID, depth)
			if err != nil {
				fail(w, http.StatusInternalServerError, err.Error())
				return
			}
			if variants < model.MinBlockedVariants {
				fail(w, http.StatusBadRequest, fmt.Sprintf("深度 %d 被拦截时至少要试满 %d 个不同变体才能收口，当前 %d 个", depth, model.MinBlockedVariants, variants))
				return
			}
		}
	}
	if status == model.ChainClosed && reason == "" {
		reason = "链已走到可复核的终点"
	}
	if err := s.st.CloseChain(c.ID, status, reason); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	c.Status = status
	c.CloseReason = reason
	s.audit(r, "chain.close", c.ID, status+" · "+reason+" · attempts="+fmt.Sprint(attempts))
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleReopenChain(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.GetChain(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "利用链不存在")
		return
	}
	if err := s.st.ReopenChain(c.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "chain.reopen", c.ID, "重新打开利用链")
	writeJSON(w, http.StatusOK, map[string]string{"status": model.ChainOpen})
}

func (s *Server) handleDeliveryGate(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	if _, err := s.st.GetProject(projectID); err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	chains, err := s.st.ListChains(projectID, r.URL.Query().Get("task_id"), "", 1000)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, gate := s.chainSnapshot(projectID, r.URL.Query().Get("task_id"))
	gate.Chains = len(chains)
	if gate.Open > 0 && len(gate.Blocking) > 0 {
		for i := range gate.Blocking {
			gate.Blocking[i].Reason = "利用链未收口，漏洞确认不等于交付完成"
		}
	}
	writeJSON(w, http.StatusOK, gate)
}
