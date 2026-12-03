package api

import (
	"net/http"
	"strconv"
	"strings"

	"anqiong/internal/model"
)

func (s *Server) handleAllFindings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	findings, err := s.st.ListFindings(q.Get("project_id"), q.Get("task_id"), q.Get("severity"), q.Get("status"), q.Get("q"), queryInt(q.Get("limit"), 500))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, findings)
}

func (s *Server) handleAllAssets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	assets, err := s.st.ListAssets(q.Get("project_id"), q.Get("task_id"), q.Get("q"), queryInt(q.Get("limit"), 500))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if kind := q.Get("kind"); kind != "" {
		filtered := assets[:0]
		for _, a := range assets {
			if a.Kind == kind {
				filtered = append(filtered, a)
			}
		}
		assets = filtered
	}
	writeJSON(w, http.StatusOK, assets)
}

func (s *Server) handleProjectAssets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := queryInt(q.Get("limit"), 500)
	assets, err := s.st.ListAssets(r.PathValue("id"), q.Get("task_id"), q.Get("q"), limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if kind := q.Get("kind"); kind != "" {
		filtered := assets[:0]
		for _, a := range assets {
			if a.Kind == kind {
				filtered = append(filtered, a)
			}
		}
		assets = filtered
	}
	writeJSON(w, http.StatusOK, assets)
}

func (s *Server) handleTaskAssets(w http.ResponseWriter, r *http.Request) {
	task, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	q := r.URL.Query()
	assets, err := s.st.ListAssets(task.ProjectID, task.ID, q.Get("q"), queryInt(q.Get("limit"), 1000))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, assets)
}

func (s *Server) handleProjectFindings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := queryInt(q.Get("limit"), 500)
	findings, err := s.st.ListFindings(r.PathValue("id"), q.Get("task_id"), q.Get("severity"), q.Get("status"), q.Get("q"), limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, findings)
}

func (s *Server) handleTaskFindings(w http.ResponseWriter, r *http.Request) {
	task, err := s.st.GetTask(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	q := r.URL.Query()
	findings, err := s.st.ListFindings(task.ProjectID, task.ID, q.Get("severity"), q.Get("status"), q.Get("q"), queryInt(q.Get("limit"), 1000))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, findings)
}

func (s *Server) handleGetFinding(w http.ResponseWriter, r *http.Request) {
	finding, err := s.st.GetFinding(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "漏洞不存在")
		return
	}
	writeJSON(w, http.StatusOK, finding)
}

func (s *Server) handleVerifyFindingEvidence(w http.ResponseWriter, r *http.Request) {
	finding, err := s.st.GetFinding(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "漏洞不存在")
		return
	}
	computed := model.EvidenceDigest(finding)
	valid := finding.EvidenceHash == "" || strings.EqualFold(finding.EvidenceHash, computed)
	writeJSON(w, http.StatusOK, map[string]any{
		"id": finding.ID, "stored": finding.EvidenceHash, "computed": computed,
		"legacy": finding.EvidenceHash == "", "valid": valid,
	})
}

func (s *Server) handleReviewFinding(w http.ResponseWriter, r *http.Request) {
	finding, err := s.st.GetFinding(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "漏洞不存在")
		return
	}
	var in struct {
		Status          string `json:"status"`
		Note            string `json:"note"`
		Request         string `json:"review_request"`
		Response        string `json:"review_response"`
		NegativeControl string `json:"review_negative_control"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	switch in.Status {
	case model.FindingReviewPending, model.FindingReviewVerified, model.FindingReviewNotReproduced, model.FindingReviewNeedsEvidence:
	default:
		fail(w, http.StatusBadRequest, "无效复核状态")
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	in.Request = strings.TrimSpace(in.Request)
	in.Response = strings.TrimSpace(in.Response)
	in.NegativeControl = strings.TrimSpace(in.NegativeControl)
	if in.Status == model.FindingReviewPending {
		// 重置复核结论时一并清空证据副本，避免「未复核」却残留旧结论。
		in.Note, in.Request, in.Response, in.NegativeControl = "", "", "", ""
	}
	if in.Status != model.FindingReviewPending && len([]rune(in.Note)) < 8 {
		fail(w, http.StatusBadRequest, "复核说明至少 8 个字：请写明复现请求、命令输出或未复现原因")
		return
	}
	if in.Status == model.FindingReviewVerified {
		if finding.EvidenceHash == "" {
			fail(w, http.StatusBadRequest, "该发现没有可校验的原始证据，不能标记为已独立验证")
			return
		}
		if in.Request == "" && in.Response == "" {
			fail(w, http.StatusBadRequest, "已独立验证需附新的复核请求或响应副本，不能只引用原始发现")
			return
		}
	}
	if len(in.Request) > 8192 || len(in.Response) > 8192 || len(in.NegativeControl) > 8192 {
		fail(w, http.StatusBadRequest, "复核证据副本单段不能超过 8KB")
		return
	}
	user := currentUser(r)
	reviewer := ""
	if user != nil {
		reviewer = user.Username
	}
	if err := s.st.UpdateFindingReview(finding.ID, in.Status, in.Note, in.Request, in.Response, in.NegativeControl, reviewer); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "finding.review", finding.ID, in.Status)
	updated, err := s.st.GetFinding(finding.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleReviewQueue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	projectID := strings.TrimSpace(q.Get("project_id"))
	limit := 200
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	items, err := s.st.ListReviewQueue(projectID, limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	counts, err := s.st.ReviewCounts(projectID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	highOpen, err := s.st.ReviewQueueCount(projectID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "counts": counts, "high_open": highOpen})
}

func (s *Server) handleUpdateFinding(w http.ResponseWriter, r *http.Request) {
	finding, err := s.st.GetFinding(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "漏洞不存在")
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	switch in.Status {
	case model.FindingOpen, model.FindingConfirmed, model.FindingFixed, model.FindingIgnored:
	default:
		fail(w, http.StatusBadRequest, "无效状态")
		return
	}
	if in.Status == model.FindingConfirmed && (finding.Severity == "critical" || finding.Severity == "high") && finding.ReviewStatus != model.FindingReviewVerified {
		fail(w, http.StatusConflict, "高危/严重漏洞需先完成独立复核（复核结论=已独立验证），不能直接确认")
		return
	}
	if err := s.st.UpdateFindingStatus(finding.ID, in.Status); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if in.Status == model.FindingConfirmed && (finding.Severity == "critical" || finding.Severity == "high" || finding.Severity == "medium") {
		if _, err := s.st.GetChainByFinding(finding.ID); err != nil {
			if project, perr := s.st.GetProject(finding.ProjectID); perr == nil && project.Authorized {
				user := currentUser(r)
				c := &model.Chain{ProjectID: project.ID, TaskID: finding.TaskID, FindingID: finding.ID, Title: finding.Title, Depth: 0, Status: model.ChainOpen, CreatedBy: user.ID}
				if err := s.st.CreateChain(c); err == nil {
					s.audit(r, "chain.autoopen", c.ID, "确认中高危漏洞时自动开链")
				}
			}
		}
	}
	s.audit(r, "finding.status", finding.ID, in.Status)
	writeJSON(w, http.StatusOK, map[string]string{"status": in.Status})
}

func (s *Server) handleListReports(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	reports, err := s.st.ListReports(q.Get("project_id"), q.Get("task_id"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, reports)
}

func (s *Server) handleGetReport(w http.ResponseWriter, r *http.Request) {
	report, err := s.st.GetReport(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "报告不存在")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleDownloadReport(w http.ResponseWriter, r *http.Request) {
	report, err := s.st.GetReport(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "报告不存在")
		return
	}
	filename := "anqiong-report-" + report.ID + ".md"
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	_, _ = w.Write([]byte(report.Content))
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil || user.Role != "admin" {
		fail(w, http.StatusForbidden, "需要管理员权限")
		return
	}
	logs, err := s.st.ListAudit(300)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

type graphNode struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Severity string `json:"severity,omitempty"`
	Meta     string `json:"meta,omitempty"`
	Status   string `json:"status,omitempty"`
	Findings int    `json:"findings,omitempty"`
}

type graphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label,omitempty"`
}

type graphCoverage struct {
	Assets    int            `json:"assets"`
	Covered   int            `json:"covered"`
	Uncovered int            `json:"uncovered"`
	Findings  int            `json:"findings"`
	ByType    map[string]int `json:"by_type"`
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	project, err := s.st.GetProject(projectID)
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	taskID := r.URL.Query().Get("task_id")
	assets, _ := s.st.ListAssets(projectID, taskID, "", 1200)
	findings, _ := s.st.ListFindings(projectID, taskID, "", "", "", 600)
	nodes := []graphNode{}
	edges := []graphEdge{}
	findingsByAsset := map[string]int{}
	for _, f := range findings {
		if f.AssetID != "" {
			findingsByAsset[f.AssetID]++
		}
	}
	coverage := graphCoverage{Findings: len(findings), ByType: map[string]int{}}
	root := graphNode{ID: "project", Label: project.Name, Type: "project"}
	nodes = append(nodes, root)
	seen := map[string]bool{"project": true}
	addNode := func(n graphNode) bool {
		if seen[n.ID] {
			return false
		}
		seen[n.ID] = true
		nodes = append(nodes, n)
		return true
	}
	hostNodes := map[string]string{}
	portNodes := map[string]string{}
	urlNodes := map[string]string{}
	for _, a := range assets {
		switch a.Kind {
		case "host":
			id := "host:" + a.Value
			hostNodes[a.Value] = id
			if addNode(graphNode{ID: id, Label: a.Value, Type: "host"}) {
				edges = append(edges, graphEdge{Source: "project", Target: id, Label: "目标"})
			}
		case "port":
			id := "asset:" + a.ID
			portNodes[a.Value] = id
			label := a.Value
			if len(a.Tech) > 0 {
				label += " " + a.Tech[0]
			}
			status := "uncovered"
			if findingsByAsset[a.ID] > 0 {
				status = "covered"
			}
			if addNode(graphNode{ID: id, Label: label, Type: "port", Status: status, Findings: findingsByAsset[a.ID]}) {
				if h, ok := hostNodes[a.Host]; ok {
					edges = append(edges, graphEdge{Source: h, Target: id, Label: "端口"})
				} else {
					edges = append(edges, graphEdge{Source: "project", Target: id, Label: "端口"})
				}
			}
		case "url":
			id := "asset:" + a.ID
			urlNodes[a.Value] = id
			label := a.Value
			if a.Title != "" {
				label = a.Title + " · " + a.Value
			}
			status := "uncovered"
			if findingsByAsset[a.ID] > 0 {
				status = "covered"
			}
			if addNode(graphNode{ID: id, Label: label, Type: "url", Meta: strings.Join(a.Tech, ","), Status: status, Findings: findingsByAsset[a.ID]}) {
				if h, ok := hostNodes[a.Host]; ok {
					edges = append(edges, graphEdge{Source: h, Target: id, Label: "Web"})
				}
				portKey := a.Host + ":" + strconv.Itoa(a.Port)
				if p, ok := portNodes[portKey]; ok {
					edges = append(edges, graphEdge{Source: p, Target: id, Label: "服务"})
				}
			}
		case "path", "endpoint":
			id := "asset:" + a.ID
			nodeType := "path"
			edgeLabel := "路径"
			if a.Kind == "endpoint" {
				nodeType = "endpoint"
				edgeLabel = "接口"
			}
			status := "uncovered"
			if findingsByAsset[a.ID] > 0 {
				status = "covered"
			}
			if addNode(graphNode{ID: id, Label: a.Value, Type: nodeType, Status: status, Findings: findingsByAsset[a.ID]}) {
				parent := ""
				for base, pid := range urlNodes {
					if strings.HasPrefix(a.URL, base) {
						parent = pid
						break
					}
				}
				if parent == "" {
					if h, ok := hostNodes[a.Host]; ok {
						parent = h
					}
				}
				if parent != "" {
					edges = append(edges, graphEdge{Source: parent, Target: id, Label: edgeLabel})
				}
			}
		}
	}
	for _, a := range assets {
		coverage.Assets++
		coverage.ByType[a.Kind]++
		if findingsByAsset[a.ID] > 0 {
			coverage.Covered++
		} else {
			coverage.Uncovered++
		}
	}
	for _, f := range findings {
		id := "finding:" + f.ID
		label := "[" + severityLabel(f.Severity) + "] " + f.Title
		if addNode(graphNode{ID: id, Label: label, Type: "finding", Severity: f.Severity}) {
			parent := ""
			for base, nid := range urlNodes {
				if strings.HasPrefix(f.URL, base) {
					parent = nid
					break
				}
			}
			if parent == "" && len(f.URL) > 0 {
				for host, hid := range hostNodes {
					if strings.Contains(f.URL, host) {
						parent = hid
						break
					}
				}
			}
			if parent != "" {
				edges = append(edges, graphEdge{Source: parent, Target: id, Label: "漏洞"})
			} else {
				edges = append(edges, graphEdge{Source: "project", Target: id, Label: "漏洞"})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "edges": edges, "coverage": coverage})
}

func severityLabel(s string) string {
	switch s {
	case "critical":
		return "严重"
	case "high":
		return "高危"
	case "medium":
		return "中危"
	case "low":
		return "低危"
	}
	return "信息"
}

func queryInt(v string, def int) int {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return def
}
