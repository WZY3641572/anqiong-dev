package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"anqiong/internal/ai"
	"anqiong/internal/competition"
	"anqiong/internal/config"
	"anqiong/internal/engine"
	"anqiong/internal/events"
	"anqiong/internal/lab"
	"anqiong/internal/model"
	"anqiong/internal/pentest"
	"anqiong/internal/store"
)

type ctxKey string

const (
	userKey       ctxKey = "user"
	tokenScopeKey ctxKey = "token_scope"
	tokenIDKey    ctxKey = "token_id"
)

type Server struct {
	cfg       *config.Config
	st        *store.Store
	hub       *events.Hub
	engine    *engine.Manager
	lab       *lab.Manager
	ai        *ai.Runner
	comp      *competition.Manager
	mux       *http.ServeMux
	loginMu   sync.Mutex
	loginHits map[string][]time.Time
	aiMu      sync.Mutex
	analyzing map[string]bool
	chatMu    sync.Mutex
	chatRuns  map[string]string
	autoMu    sync.Mutex
	autos     map[string]*autopilotState
	autosStop map[string]context.CancelFunc
}

func NewServer(cfg *config.Config, st *store.Store, hub *events.Hub, eng *engine.Manager, labMgr *lab.Manager, aiRunner *ai.Runner) *Server {
	dataDir := "data"
	if cfg != nil && cfg.DataDir != "" {
		dataDir = cfg.DataDir
	}
	comp := competition.NewManager(st, dataDir)
	st.ResetRunningVPNStatuses()
	if aiRunner != nil {
		aiRunner.SetFlagSubmitter(comp)
	}
	s := &Server{
		cfg: cfg, st: st, hub: hub, engine: eng, lab: labMgr, ai: aiRunner, comp: comp,
		mux: http.NewServeMux(), loginHits: map[string][]time.Time{}, analyzing: map[string]bool{},
		chatRuns: map[string]string{}, autos: map[string]*autopilotState{}, autosStop: map[string]context.CancelFunc{},
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.recoverer(s.securityHeaders(s.mux))
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /api/bootstrap", s.handleBootstrap)
	m.HandleFunc("POST /api/setup", s.handleSetup)
	m.HandleFunc("POST /api/login", s.handleLogin)
	m.HandleFunc("POST /api/logout", s.auth(s.handleLogout))
	m.HandleFunc("GET /api/me", s.auth(s.handleMe))
	m.HandleFunc("POST /api/account/password", s.auth(s.handleChangePassword))
	m.HandleFunc("GET /api/stats", s.auth(s.handleStats))
	m.HandleFunc("GET /api/meta/checks", s.auth(s.handleChecksMeta))
	m.HandleFunc("GET /api/pentest/plugins", s.auth(s.handlePentestPlugins))
	m.HandleFunc("GET /api/pentest/skills", s.auth(s.handlePentestSkills))
	m.HandleFunc("GET /api/pentest/skills/{name}", s.auth(s.handlePentestSkill))
	m.HandleFunc("GET /api/events", s.auth(s.handleEvents))

	m.HandleFunc("GET /api/projects", s.auth(s.handleListProjects))
	m.HandleFunc("POST /api/projects", s.auth(s.handleCreateProject))
	m.HandleFunc("GET /api/projects/{id}", s.auth(s.handleGetProject))
	m.HandleFunc("PUT /api/projects/{id}", s.auth(s.handleUpdateProject))
	m.HandleFunc("DELETE /api/projects/{id}", s.auth(s.handleDeleteProject))
	m.HandleFunc("GET /api/projects/{id}/tasks", s.auth(s.handleProjectTasks))
	m.HandleFunc("POST /api/projects/{id}/tasks", s.auth(s.handleCreateTask))
	m.HandleFunc("GET /api/projects/{id}/assets", s.auth(s.handleProjectAssets))
	m.HandleFunc("GET /api/projects/{id}/findings", s.auth(s.handleProjectFindings))
	m.HandleFunc("GET /api/projects/{id}/graph", s.auth(s.handleGraph))
	m.HandleFunc("GET /api/projects/{id}/research", s.auth(s.handleProjectResearch))
	m.HandleFunc("POST /api/projects/{id}/facts", s.auth(s.handleCreateFact))
	m.HandleFunc("POST /api/projects/{id}/capabilities", s.auth(s.handleCreateCapability))
	m.HandleFunc("PATCH /api/facts/{id}", s.auth(s.handleUpdateFact))
	m.HandleFunc("DELETE /api/facts/{id}", s.auth(s.handleDeleteFact))
	m.HandleFunc("PATCH /api/capabilities/{id}", s.auth(s.handleUpdateCapability))
	m.HandleFunc("DELETE /api/capabilities/{id}", s.auth(s.handleDeleteCapability))

	m.HandleFunc("GET /api/competitions", s.auth(s.handleListCompetitions))
	m.HandleFunc("POST /api/competitions", s.auth(s.handleCreateCompetition))
	m.HandleFunc("POST /api/competitions/intake", s.auth(s.handleIntakeCompetition))
	m.HandleFunc("GET /api/competitions/{id}", s.auth(s.handleGetCompetition))
	m.HandleFunc("PUT /api/competitions/{id}", s.auth(s.handleUpdateCompetition))
	m.HandleFunc("DELETE /api/competitions/{id}", s.auth(s.handleDeleteCompetition))
	m.HandleFunc("GET /api/competitions/{id}/challenges", s.auth(s.handleListChallenges))
	m.HandleFunc("POST /api/competitions/{id}/challenges", s.auth(s.handleCreateChallenge))
	m.HandleFunc("POST /api/competitions/{id}/targets", s.auth(s.handleImportTargets))
	m.HandleFunc("POST /api/competitions/{id}/sync", s.auth(s.handleSyncChallenges))
	m.HandleFunc("POST /api/competitions/{id}/guide", s.auth(s.handleApplyGuide))
	m.HandleFunc("GET /api/competitions/{id}/guide", s.auth(s.handleGetGuide))
	m.HandleFunc("GET /api/competitions/{id}/usage", s.auth(s.handleCompetitionUsage))
	m.HandleFunc("GET /api/competitions/{id}/budget-policy", s.auth(s.handleGetBudgetPolicy))
	m.HandleFunc("PUT /api/competitions/{id}/budget-policy", s.auth(s.handleSetBudgetPolicy))
	m.HandleFunc("GET /api/competitions/{id}/autopilot", s.auth(s.handleAutopilotStatus))
	m.HandleFunc("POST /api/competitions/{id}/autopilot", s.auth(s.handleStartAutopilot))
	m.HandleFunc("POST /api/competitions/{id}/autopilot/stop", s.auth(s.handleStopAutopilot))
	m.HandleFunc("POST /api/competitions/{id}/vpn", s.auth(s.handleImportVPN))
	m.HandleFunc("POST /api/competitions/{id}/vpn/connect", s.auth(s.handleConnectVPN))
	m.HandleFunc("POST /api/competitions/{id}/vpn/disconnect", s.auth(s.handleDisconnectVPN))
	m.HandleFunc("GET /api/competitions/{id}/vpn", s.auth(s.handleGetVPN))
	m.HandleFunc("POST /api/challenges/{id}/start", s.auth(s.handleStartChallenge))
	m.HandleFunc("POST /api/challenges/{id}/close", s.auth(s.handleCloseChallenge))
	m.HandleFunc("POST /api/challenges/{id}/solve", s.auth(s.handleSolveChallenge))
	m.HandleFunc("POST /api/challenges/{id}/submit", s.auth(s.handleSubmitFlag))
	m.HandleFunc("GET /api/challenges/{id}/submissions", s.auth(s.handleChallengeSubmissions))

	m.HandleFunc("GET /api/tasks", s.auth(s.handleListTasks))
	m.HandleFunc("GET /api/tasks/{id}", s.auth(s.handleGetTask))
	m.HandleFunc("DELETE /api/tasks/{id}", s.auth(s.handleDeleteTask))
	m.HandleFunc("POST /api/tasks/{id}/stop", s.auth(s.handleStopTask))
	m.HandleFunc("POST /api/tasks/{id}/restart", s.auth(s.handleRestartTask))
	m.HandleFunc("POST /api/tasks/{id}/analyze", s.auth(s.handleAnalyzeTask))
	m.HandleFunc("GET /api/tasks/{id}/logs", s.auth(s.handleTaskLogs))
	m.HandleFunc("GET /api/tasks/{id}/denials", s.auth(s.handleTaskDenials))
	m.HandleFunc("GET /api/tasks/{id}/stream", s.auth(s.handleEvents))
	m.HandleFunc("GET /api/tasks/{id}/report", s.auth(s.handleTaskReport))
	m.HandleFunc("POST /api/tasks/{id}/report/regenerate", s.auth(s.handleRegenerateReport))
	m.HandleFunc("GET /api/tasks/{id}/assets", s.auth(s.handleTaskAssets))
	m.HandleFunc("GET /api/tasks/{id}/findings", s.auth(s.handleTaskFindings))
	m.HandleFunc("GET /api/tasks/{id}/goals", s.auth(s.handleListTaskGoals))
	m.HandleFunc("POST /api/tasks/{id}/goals", s.auth(s.handleCreateTaskGoal))
	m.HandleFunc("PATCH /api/tasks/{id}/goals/{gid}", s.auth(s.handleUpdateTaskGoal))
	m.HandleFunc("DELETE /api/tasks/{id}/goals/{gid}", s.auth(s.handleDeleteTaskGoal))

	m.HandleFunc("GET /api/findings/{id}", s.auth(s.handleGetFinding))
	m.HandleFunc("PATCH /api/findings/{id}", s.auth(s.handleUpdateFinding))
	m.HandleFunc("GET /api/findings/review-queue", s.auth(s.handleReviewQueue))
	m.HandleFunc("GET /api/findings/{id}/verify", s.auth(s.handleVerifyFindingEvidence))
	m.HandleFunc("POST /api/findings/{id}/review", s.auth(s.handleReviewFinding))
	m.HandleFunc("GET /api/findings", s.auth(s.handleAllFindings))
	m.HandleFunc("GET /api/assets", s.auth(s.handleAllAssets))

	m.HandleFunc("GET /api/awareness/campaigns", s.auth(s.handleListAwarenessCampaigns))
	m.HandleFunc("POST /api/awareness/campaigns", s.auth(s.handleCreateAwarenessCampaign))
	m.HandleFunc("GET /api/awareness/campaigns/{id}", s.auth(s.handleGetAwarenessCampaign))
	m.HandleFunc("DELETE /api/awareness/campaigns/{id}", s.auth(s.handleDeleteAwarenessCampaign))
	m.HandleFunc("GET /api/awareness/campaigns/{id}/export", s.auth(s.handleAwarenessExport))
	m.HandleFunc("GET /api/awareness/campaigns/{id}/report", s.auth(s.handleAwarenessReport))
	m.HandleFunc("GET /a/{token}", s.handleAwarenessLanding)
	m.HandleFunc("POST /a/{token}/report", s.handleAwarenessReported)

	m.HandleFunc("GET /api/chains", s.auth(s.handleListChains))
	m.HandleFunc("POST /api/chains", s.auth(s.handleCreateChain))
	m.HandleFunc("GET /api/chains/{id}", s.auth(s.handleGetChain))
	m.HandleFunc("POST /api/chains/{id}/attempts", s.auth(s.handleAddChainAttempt))
	m.HandleFunc("POST /api/chains/{id}/close", s.auth(s.handleCloseChain))
	m.HandleFunc("POST /api/chains/{id}/reopen", s.auth(s.handleReopenChain))
	m.HandleFunc("GET /api/projects/{id}/gate", s.auth(s.handleDeliveryGate))

	m.HandleFunc("GET /api/reports", s.auth(s.handleListReports))
	m.HandleFunc("GET /api/reports/{id}", s.auth(s.handleGetReport))
	m.HandleFunc("GET /api/reports/{id}/download", s.auth(s.handleDownloadReport))

	m.HandleFunc("GET /api/providers", s.auth(s.handleListProviders))
	m.HandleFunc("POST /api/providers", s.auth(s.handleCreateProvider))
	m.HandleFunc("PUT /api/providers/{id}", s.auth(s.handleUpdateProvider))
	m.HandleFunc("DELETE /api/providers/{id}", s.auth(s.handleDeleteProvider))
	m.HandleFunc("POST /api/providers/{id}/test", s.auth(s.handleTestProvider))

	m.HandleFunc("GET /api/conversations", s.auth(s.handleListConversations))
	m.HandleFunc("POST /api/conversations", s.auth(s.handleCreateConversation))
	m.HandleFunc("GET /api/conversations/{id}", s.auth(s.handleGetConversation))
	m.HandleFunc("PUT /api/conversations/{id}", s.auth(s.handleUpdateConversation))
	m.HandleFunc("DELETE /api/conversations/{id}", s.auth(s.handleDeleteConversation))
	m.HandleFunc("POST /api/conversations/{id}/messages", s.auth(s.handleChatMessage))
	m.HandleFunc("POST /api/conversations/{id}/attachments", s.auth(s.handleUploadAttachment))

	m.HandleFunc("GET /api/settings", s.auth(s.handleGetSettings))
	m.HandleFunc("PUT /api/settings", s.auth(s.handleUpdateSettings))
	m.HandleFunc("GET /api/tools", s.auth(s.handleTools))
	m.HandleFunc("GET /api/tokens", s.admin(s.handleListTokens))
	m.HandleFunc("POST /api/tokens", s.admin(s.handleCreateToken))
	m.HandleFunc("POST /api/tokens/{id}/revoke", s.admin(s.handleRevokeToken))
	m.HandleFunc("DELETE /api/tokens/{id}", s.admin(s.handleDeleteToken))

	m.HandleFunc("GET /api/lab/scenarios", s.auth(s.handleListLab))
	m.HandleFunc("POST /api/lab/scenarios/{id}/start", s.auth(s.handleStartLab))
	m.HandleFunc("POST /api/lab/scenarios/{id}/stop", s.auth(s.handleStopLab))
	m.HandleFunc("POST /api/lab/scenarios/{id}/import", s.auth(s.handleImportLab))

	m.HandleFunc("GET /api/audit", s.auth(s.handleAudit))
	m.HandleFunc("/", s.handleSPA)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v\n%s", rec, debug.Stack())
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "服务器内部错误"})
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		// Bearer API Token（供 CI/CD 与外部集成）；Cookie 会话保持原行为。
		if authz := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			plain := strings.TrimSpace(authz[7:])
			tok, err := s.st.ResolveAPIToken(plain)
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "API Token 无效: " + err.Error()})
				return
			}
			// Token 以创建者身份执行，但没有真人会话；role 以 token scope 约束。
			role := "operator"
			if tok.Scope == "admin" {
				role = "admin"
			}
			// 只读 token 只能做安全的方法；写操作需要 write/admin scope。
			if tok.Scope == "read" && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
				fail(w, http.StatusForbidden, "只读 Token 不能执行写操作")
				return
			}
			user := &model.User{ID: tok.CreatedBy, Username: "token:" + tok.Prefix, Role: role}
			ctx = context.WithValue(ctx, tokenScopeKey, tok.Scope)
			ctx = context.WithValue(ctx, tokenIDKey, tok.ID)
			ctx = context.WithValue(ctx, userKey, user)
			next(w, r.WithContext(ctx))
			return
		}
		cookie, err := r.Cookie("anqiong_session")
		if err != nil || cookie.Value == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
			return
		}
		user, _, err := s.st.GetSession(hashToken(cookie.Value))
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "会话已失效"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					writeJSON(w, http.StatusForbidden, map[string]string{"error": "跨站请求被拒绝"})
					return
				}
			}
		}
		ctx = context.WithValue(ctx, userKey, user)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request) {
		user := currentUser(r)
		if user == nil || user.Role != "admin" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "需要管理员权限"})
			return
		}
		next(w, r)
	})
}

func currentUser(r *http.Request) *model.User {
	if u, ok := r.Context().Value(userKey).(*model.User); ok {
		return u
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	return dec.Decode(v)
}

func (s *Server) clientIP(r *http.Request) string {
	peer := r.RemoteAddr
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	if !s.trustedProxy(peer) {
		return peer
	}
	xff := r.Header.Get("X-Forwarded-For")
	if xff == "" {
		return peer
	}
	parts := strings.Split(xff, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		ip := strings.TrimSpace(parts[i])
		if ip == "" {
			continue
		}
		if !s.trustedProxy(ip) {
			return ip
		}
	}
	return peer
}

func (s *Server) trustedProxy(ip string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	for _, raw := range s.cfg.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.Contains(raw, "/") {
			if _, ipnet, err := net.ParseCIDR(raw); err == nil && ipnet.Contains(parsed) {
				return true
			}
			continue
		}
		if other := net.ParseIP(raw); other != nil && other.Equal(parsed) {
			return true
		}
	}
	return false
}

func (s *Server) audit(r *http.Request, action, target, detail string) {
	user := currentUser(r)
	uid := ""
	if user != nil {
		uid = user.ID
	}
	s.st.AddAudit(uid, action, target, detail, s.clientIP(r))
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "version": s.cfg.Version, "time": time.Now().UTC(),
	})
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup": s.st.CountUsers() == 0,
		"version":     s.cfg.Version,
		"build":       s.cfg.BuildTime,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("anqiong_session"); err == nil {
		_ = s.st.DeleteSession(hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "anqiong_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, currentUser(r))
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		fail(w, http.StatusNotFound, "接口不存在")
		return
	}
	s.serveSPA(w, r)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	projectID := r.URL.Query().Get("project_id")
	stats, err := s.st.Stats(projectID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleChecksMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"checks":   allChecks(),
		"defaults": defaultChecks(),
		"plugins":  pentest.Plugins(),
	})
}

func (s *Server) handleTaskLogs(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	var after int64
	fmt.Sscanf(r.URL.Query().Get("after"), "%d", &after)
	logs, err := s.st.ListLogs(taskID, after, 500)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "不支持流式响应")
		return
	}
	filter := r.PathValue("id")
	if filter == "" {
		filter = r.URL.Query().Get("task_id")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	subID, ch := s.hub.Subscribe()
	defer s.hub.Unsubscribe(subID)
	fmt.Fprintf(w, "event: hello\ndata: {\"ok\":true}\n\n")
	flusher.Flush()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			if filter != "" && evt.TaskID != filter {
				continue
			}
			data, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Type, data)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
