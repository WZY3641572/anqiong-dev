package competition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"anqiong/internal/judge"
	"anqiong/internal/model"
	"anqiong/internal/scan"
	"anqiong/internal/store"
)

type Manager struct {
	st   *store.Store
	vpn  *VPNManager
	http *http.Client

	listMu    sync.Mutex
	listCache map[string]*listCacheEntry
	syncMu    sync.Mutex
	targetMu  sync.Mutex
	reqMu     sync.Mutex
	reqStats  map[string]*RequestStats
}

// RequestStats is the per-competition remote API budget. It makes the cost of
// a run visible instead of hiding it in an external orchestrator log.
type RequestStats struct {
	ListRequests   int       `json:"list_requests"`
	StartRequests  int       `json:"start_requests"`
	CloseRequests  int       `json:"close_requests"`
	SubmitRequests int       `json:"submit_requests"`
	CacheHits      int       `json:"cache_hits"`
	StaleFallbacks int       `json:"stale_fallbacks"`
	LastRemoteAt   time.Time `json:"last_remote_at,omitempty"`
}

func (s RequestStats) Total() int {
	return s.ListRequests + s.StartRequests + s.CloseRequests + s.SubmitRequests
}

type listCacheEntry struct {
	at       time.Time
	lastUsed time.Time
}

const (
	defaultListCacheTTL = 60 * time.Second
	staleFallbackTTL    = 30 * time.Minute
)

func NewManager(st *store.Store, dataDir string) *Manager {
	return &Manager{
		st: st, vpn: NewVPNManager(dataDir),
		// 容器冷启动实测可达 30-60 秒，20 秒会把已成功启动的题目误判为失败并留下孤儿容器。
		http:      &http.Client{Timeout: 90 * time.Second},
		listCache: map[string]*listCacheEntry{}, reqStats: map[string]*RequestStats{},
	}
}

func (m *Manager) cacheTTL() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("ANQIONG_COMPETITION_CACHE_SECONDS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 5 && n <= 600 {
			return time.Duration(n) * time.Second
		}
	}
	return defaultListCacheTTL
}

func (m *Manager) incRequest(competitionID, field string) {
	m.reqMu.Lock()
	defer m.reqMu.Unlock()
	st := m.reqStats[competitionID]
	if st == nil {
		st = &RequestStats{}
		m.reqStats[competitionID] = st
	}
	switch field {
	case "list":
		st.ListRequests++
	case "start":
		st.StartRequests++
	case "close":
		st.CloseRequests++
	case "submit":
		st.SubmitRequests++
	case "cache":
		st.CacheHits++
	case "stale":
		st.StaleFallbacks++
	}
	if field != "cache" && field != "stale" {
		st.LastRemoteAt = time.Now().UTC()
	}
}

// RequestUsage returns a copy so callers cannot mutate live counters.
func (m *Manager) RequestUsage(competitionID string) RequestStats {
	m.reqMu.Lock()
	defer m.reqMu.Unlock()
	if st := m.reqStats[competitionID]; st != nil {
		return *st
	}
	return RequestStats{}
}

func (m *Manager) invalidateListCache(competitionID string) {
	m.listMu.Lock()
	delete(m.listCache, competitionID)
	m.listMu.Unlock()
}

// InvalidateListCache lets the API layer drop a stale list after the user
// applies a new ticket/token or manually closes a container.
func (m *Manager) InvalidateListCache(competitionID string) {
	m.invalidateListCache(competitionID)
}

func (m *Manager) CacheTTL() time.Duration { return m.cacheTTL() }

func (m *Manager) VPN() *VPNManager { return m.vpn }

// CreateFromDraft 从 AI/正则抽取的草案创建赛事与项目。
// 项目授权范围只包含准考证中明确出现的资产；题目容器启动后再按题目地址追加。
func (m *Manager) CreateFromDraft(ctx context.Context, draft *model.CompetitionDraft, vpnRaw, vpnUser, vpnPass, createdBy string) (*model.Competition, error) {
	if draft == nil {
		return nil, fmt.Errorf("赛事草案为空")
	}
	name := strings.TrimSpace(draft.Name)
	if name == "" {
		name = "赛事 " + time.Now().Format("01-02 15:04")
	}
	var vpnProfile *model.VPNProfile
	var vpnConfig string
	if strings.TrimSpace(vpnRaw) != "" {
		profile, cfg, err := ParseVPN(vpnRaw, draft.CIDR)
		if err != nil {
			return nil, fmt.Errorf("VPN 配置解析失败: %w", err)
		}
		vpnProfile, vpnConfig = profile, cfg
	}
	project := &model.Project{
		Name: name, Client: fallback(draft.Platform, "外部赛事"), Description: "由准考证/参赛指南自动创建的赛事项目",
		AuthorizationBasis: fallback(draft.Platform, "TSecBench") + " 准考证/参赛指南", Authorized: true,
		Targets: extractInitialTargets(draft), MandateStrength: "exploit", PathScoped: false, CreatedBy: createdBy,
	}
	if strings.TrimSpace(draft.AuthorizationBasis) != "" {
		project.AuthorizationBasis = draft.AuthorizationBasis
	}
	if err := m.st.CreateProject(project); err != nil {
		return nil, fmt.Errorf("创建赛事项目失败: %w", err)
	}
	// TSecBench 用 BENCHMARK_TOKEN 请求头且原始 token（不带 Bearer）。空
	// token_prefix 不能再被 fallback 成 "Bearer"，否则同步题目固定 404
	// task_not_found（2026-12-17 实测）。
	tokenHeader := fallback(draft.TokenHeader, "Authorization")
	tokenPrefix := fallback(draft.TokenPrefix, "Bearer")
	if strings.EqualFold(strings.TrimSpace(tokenHeader), "BENCHMARK_TOKEN") {
		tokenPrefix = strings.TrimSpace(draft.TokenPrefix)
	}
	comp := &model.Competition{
		Name: name, Platform: fallback(draft.Platform, "TSecBench"), ProjectID: project.ID,
		APIBase: strings.TrimSpace(draft.APIBase), TokenHeader: tokenHeader,
		TokenPrefix: tokenPrefix, ListPath: strings.TrimSpace(draft.ListPath),
		StartPath: strings.TrimSpace(draft.StartPath), SubmitPath: strings.TrimSpace(draft.SubmitPath),
		SubmitMethod: fallback(draft.SubmitMethod, "POST"), SubmitContentType: fallback(draft.SubmitContentType, "application/json"),
		SubmitBody: strings.TrimSpace(draft.SubmitBody), SubmitSuccessField: draft.SubmitSuccessField,
		SubmitSuccessValue: draft.SubmitSuccessValue, FlagFormat: strings.TrimSpace(draft.FlagFormat),
		GuideText: truncate(draft.GuideText, 20000), Status: model.CompetitionReady, CreatedBy: createdBy,
	}
	if comp.APIBase == "" {
		comp.APIBase = firstURL(draft.GuideText)
	}
	if err := m.st.CreateCompetition(comp, strings.TrimSpace(draft.APIToken)); err != nil {
		_ = m.st.DeleteProject(project.ID)
		return nil, fmt.Errorf("创建赛事失败: %w", err)
	}
	if vpnProfile != nil {
		vpnProfile.CompetitionID = comp.ID
		if err := m.st.CreateVPNProfile(vpnProfile, vpnConfig, vpnUser, vpnPass); err != nil {
			return comp, fmt.Errorf("保存 VPN 配置失败: %w", err)
		}
		comp.VPNProfileID = vpnProfile.ID
		comp.VPNStatus = model.VPNStopped
		comp.VPNRemote = vpnProfile.RemoteHost + ":" + strconv.Itoa(vpnProfile.RemotePort)
		comp.VPNCIDR = vpnProfile.CIDR
		_ = m.st.UpdateCompetition(comp)
	}
	for _, ch := range draft.Challenges {
		if strings.TrimSpace(ch.Title) == "" {
			continue
		}
		item := &model.CompetitionChallenge{
			CompetitionID: comp.ID, ExternalID: ch.ExternalID, Title: strings.TrimSpace(ch.Title),
			Category: ch.Category, Difficulty: ch.Difficulty, Points: ch.Points, Description: ch.Description,
			Target: ch.Target, FlagFormat: fallback(ch.FlagFormat, comp.FlagFormat), Status: model.ChallengeImported,
		}
		_ = m.st.UpsertChallenge(item)
	}
	return comp, nil
}

func extractInitialTargets(draft *model.CompetitionDraft) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, target := range draft.Targets {
		if t := strings.TrimSpace(target); t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, ch := range draft.Challenges {
		if t := strings.TrimSpace(ch.Target); t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, match := range ipv4RE.FindAllString(draft.GuideText, -1) {
		if !seen[match] {
			seen[match] = true
			out = append(out, match)
		}
	}
	return out
}

func fallback(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n...[truncated]"
}

func firstURL(text string) string {
	for _, match := range urlRE.FindAllString(text, -1) {
		if !strings.Contains(match, "openvpn") {
			return strings.TrimRight(match, ".,);")
		}
	}
	return ""
}

var (
	urlRE      = regexp.MustCompile(`https?://[^\s<>"']+`)
	ipv4RE     = regexp.MustCompile(`\b(?:10|172|192)\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)
	tokenRE    = regexp.MustCompile(`(?i)(?:api[_-]?token|token|api[_-]?key|authorization)\s*[:=]\s*(?:bearer\s+)?([A-Za-z0-9._\-]{16,})`)
	cidrRE     = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}/\d{1,2}\b`)
	flagFmtRE  = regexp.MustCompile(`(?i)(?:flag|ctf|actf)\{[^}\s]{0,64}\}`)
	endpointRE = regexp.MustCompile(`(?i)(?:GET|POST|PUT|PATCH)\s+(/[A-Za-z0-9_./{}:\-]+)`)
)

// DraftFromText 是不依赖模型的兜底抽取：URL、token、网段、flag 前缀和行内题目。
func DraftFromText(guide, ticket, vpnRaw string) *model.CompetitionDraft {
	text := guide + "\n" + ticket
	d := &model.CompetitionDraft{Name: "TSecBench 赛事", Platform: "TSecBench", GuideText: truncate(text, 20000)}
	// 确定性解析优先：尤其是 BENCHMARK_BASE_URL，不能被 VPN 健康检查地址抢走。
	spec := ParseGuide(text)
	ApplyGuide(d, spec)
	if d.APIBase == "" {
		if u := firstURL(text); u != "" {
			d.APIBase = u
		}
	}
	if d.APIToken == "" {
		if tok := tokenRE.FindStringSubmatch(text); len(tok) > 1 {
			d.APIToken = tok[1]
		}
	}
	if d.CIDR == "" {
		if cidr := cidrRE.FindString(text); cidr != "" {
			d.CIDR = cidr
		}
	}
	// 指南里常见的 "POST /api/.../start" 行；按关键词归到列表/启动/提交。
	for _, m := range endpointRE.FindAllStringSubmatch(text, -1) {
		if len(m) < 2 {
			continue
		}
		path := strings.TrimRight(m[1], ".,;")
		low := strings.ToLower(path)
		switch {
		case strings.Contains(low, "submit") || strings.Contains(low, "flag"):
			d.SubmitPath = path
		case strings.Contains(low, "start") || strings.Contains(low, "launch") || strings.Contains(low, "instance"):
			d.StartPath = path
		case strings.Contains(low, "challenge") || strings.Contains(low, "list") || strings.Contains(low, "question"):
			d.ListPath = path
		}
	}
	if d.FlagFormat == "" {
		if ff := flagFmtRE.FindString(text); ff != "" {
			d.FlagFormat = strings.ReplaceAll(ff, "}", "{...}")
		}
	}
	if d.CIDR == "" {
		d.CIDR = "10.0.0.0/8"
	}
	// 支持“题目名 | 地址”或“题目名：http://...”的简单清单。
	for _, line := range strings.Split(guide, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || len(line) > 300 {
			continue
		}
		fields := strings.FieldsFunc(line, func(r rune) bool { return r == '|' || r == '\t' })
		if len(fields) < 2 {
			continue
		}
		title := strings.TrimSpace(fields[0])
		addr := strings.TrimSpace(fields[1])
		if title == "" || (!strings.HasPrefix(addr, "http") && !ipv4RE.MatchString(addr)) {
			continue
		}
		d.Challenges = append(d.Challenges, model.CompetitionChallengeDraft{Title: title, Target: addr})
	}
	return d
}

// ---------------- 赛事平台适配 ----------------

func (m *Manager) authHeaders(comp *model.CompetitionSecret) map[string]string {
	h := map[string]string{"Accept": "application/json"}
	if comp.APIToken != "" {
		key := fallback(comp.TokenHeader, "Authorization")
		prefix := strings.TrimSpace(comp.TokenPrefix)
		if prefix != "" {
			h[key] = prefix + " " + comp.APIToken
		} else {
			h[key] = comp.APIToken
		}
	}
	return h
}

func joinURL(base, path string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if path == "" {
		return base
	}
	return base + "/" + strings.TrimLeft(path, "/")
}

func replacePath(path, externalID string) string {
	path = strings.ReplaceAll(path, "{{unique_code}}", externalID)
	path = strings.ReplaceAll(path, "{unique_code}", externalID)
	path = strings.ReplaceAll(path, "<unique_code>", externalID)
	path = strings.ReplaceAll(path, "{{challenge_id}}", externalID)
	path = strings.ReplaceAll(path, "{challenge_id}", externalID)
	path = strings.ReplaceAll(path, "<challenge_id>", externalID)
	path = strings.ReplaceAll(path, "{{task_id}}", externalID)
	path = strings.ReplaceAll(path, "{task_id}", externalID)
	path = strings.ReplaceAll(path, "<task_id>", externalID)
	path = strings.ReplaceAll(path, "{{code}}", externalID)
	path = strings.ReplaceAll(path, "{code}", externalID)
	path = strings.ReplaceAll(path, "<code>", externalID)
	path = strings.ReplaceAll(path, "{{id}}", externalID)
	path = strings.ReplaceAll(path, "{id}", externalID)
	path = strings.ReplaceAll(path, "<id>", externalID)
	return path
}

// firstAddress accepts both the scalar address returned by CTFd-style APIs
// and the array returned by TSecBench's container API.
func firstAddress(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		for _, item := range x {
			if s := firstAddress(item); s != "" {
				return s
			}
		}
	case []string:
		for _, item := range x {
			if s := strings.TrimSpace(item); s != "" {
				return s
			}
		}
	}
	return ""
}

// pickPrimary 从多个入口中选出真正可访问的 Web 入口。TSecBench 的
// container_addr 顺序不保证第一个是应用端口（可能先是数据库/代理端口）。
func pickPrimary(addrs []string) string {
	if len(addrs) <= 1 {
		if len(addrs) == 1 {
			return addrs[0]
		}
		return ""
	}
	client := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	best, bestScore := addrs[0], -1
	for _, addr := range addrs {
		score := 0
		resp, err := client.Get("http://" + addr + "/")
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				score = 1000 + len(body)
				low := strings.ToLower(string(body))
				if strings.Contains(low, "<html") || strings.Contains(low, "<!doctype") {
					score += 5000
				}
			} else {
				score = resp.StatusCode
			}
		}
		if score > bestScore {
			best, bestScore = addr, score
		}
	}
	return best
}
func allAddresses(v any) []string {
	out := []string{}
	seen := map[string]bool{}
	var walk func(any)
	walk = func(x any) {
		switch v := x.(type) {
		case string:
			s := strings.TrimSpace(v)
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		case []any:
			for _, item := range v {
				walk(item)
			}
		case []string:
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(v)
	return out
}

func (m *Manager) SyncChallenges(ctx context.Context, competitionID string) ([]*model.CompetitionChallenge, error) {
	return m.syncChallenges(ctx, competitionID, false)
}

// ForceSyncChallenges bypasses the 60s list cache. UI “同步题目” and a new
// competition bootstrap use this; autopilot itself never polls the remote list.
func (m *Manager) ForceSyncChallenges(ctx context.Context, competitionID string) ([]*model.CompetitionChallenge, error) {
	return m.syncChallenges(ctx, competitionID, true)
}

func (m *Manager) syncChallenges(ctx context.Context, competitionID string, force bool) ([]*model.CompetitionChallenge, error) {
	m.listMu.Lock()
	entry := m.listCache[competitionID]
	if !force && entry != nil && time.Since(entry.at) < m.cacheTTL() {
		entry.lastUsed = time.Now()
		m.listMu.Unlock()
		m.incRequest(competitionID, "cache")
		return m.st.ListChallenges(competitionID)
	}
	m.listMu.Unlock()

	// One network fetch per competition at a time. Concurrent UI clicks and
	// autopilot bootstrap share the same result instead of multiplying calls.
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	m.listMu.Lock()
	entry = m.listCache[competitionID]
	if !force && entry != nil && time.Since(entry.at) < m.cacheTTL() {
		entry.lastUsed = time.Now()
		m.listMu.Unlock()
		m.incRequest(competitionID, "cache")
		return m.st.ListChallenges(competitionID)
	}
	m.listMu.Unlock()

	comp, err := m.st.GetCompetitionSecret(competitionID)
	if err != nil {
		return nil, err
	}
	path := fallback(comp.ListPath, "/api/challenges")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, joinURL(comp.APIBase, path), nil)
	if err != nil {
		return nil, err
	}
	for k, v := range m.authHeaders(comp) {
		req.Header.Set(k, v)
	}
	m.incRequest(competitionID, "list")
	resp, err := m.http.Do(req)
	if err != nil {
		if stale := m.staleList(competitionID); len(stale) > 0 {
			m.incRequest(competitionID, "stale")
			return stale, nil
		}
		return nil, fmt.Errorf("请求赛事题目列表失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if stale := m.staleList(competitionID); len(stale) > 0 {
			m.incRequest(competitionID, "stale")
			return stale, nil
		}
		return nil, fmt.Errorf("题目列表返回 HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	items := extractItems(body)
	created := []*model.CompetitionChallenge{}
	for _, item := range items {
		ext := str(field(item, "unique_code", "external_id", "challenge_id", "id", "uuid", "slug"))
		title := str(field(item, "title", "name"))
		if ext == "" {
			ext = title
		}
		if title == "" {
			title = ext
		}
		if title == "" {
			continue
		}
		desc := str(field(item, "description", "desc", "content"))
		category := str(field(item, "category", "type", "kind"))
		if entry, ok := lookupOpenBook(ext); ok {
			if desc == "" {
				desc = entry.Description
			}
			if category == "" {
				category = strings.Join(entry.Tags, ", ")
			}
		}
		if desc == "" {
			desc = "黑盒 Web 靶场 " + title + "。从目标地址自主侦察漏洞并取回 flag；不要猜测。"
		}
		target := firstAddress(field(item, "container_addr", "address", "target", "url", "host", "endpoint"))
		status := model.ChallengeImported
		containerStatus := strings.ToLower(str(field(item, "container_status", "status")))
		if b, ok := field(item, "is_completed").(bool); ok && b {
			status = model.ChallengeSolved
		} else {
			switch containerStatus {
			case "available", "ready", "running":
				status = model.ChallengeRunning
			case "pending", "starting", "start_pending":
				status = model.ChallengeStarting
			case "stop_pending", "stopped", "closed":
				status = model.ChallengeImported
			default:
				// Legacy APIs without container_status: a non-empty address is
				// only a weak hint that the container may be up.
				if target != "" {
					status = model.ChallengeRunning
				}
			}
		}
		flagCount := intField(item, "flag_count", "total_flag_count")
		if flagCount <= 0 {
			flagCount = 1
		}
		ch := &model.CompetitionChallenge{
			CompetitionID: competitionID, ExternalID: ext, Title: title,
			Category:      category,
			Difficulty:    str(field(item, "difficulty", "level")),
			Points:        intField(item, "total_score", "points", "score", "value"),
			FlagCount:     flagCount,
			AcceptedFlags: intField(item, "correct_flag_count"),
			Description:   desc,
			Target:        target,
			FlagFormat:    fallback(str(field(item, "flag_format", "flag_type")), comp.FlagFormat),
			Status:        status,
		}
		if err := m.st.UpsertChallenge(ch); err != nil {
			continue
		}
		// On conflict the database keeps the existing row id; return the real
		// id so callers can immediately start/close that challenge.
		if existing, err := m.st.GetChallengeByExternal(competitionID, ext); err == nil && existing != nil {
			ch.ID = existing.ID
			ch.CreatedAt = existing.CreatedAt
		}
		// Upsert deliberately keeps a prior non-empty target; when the platform
		// says the container is stopped/pending, clear that stale address now.
		// Address reuse across challenges is the exact failure mode TSecBench
		// warns about.
		if target == "" {
			_ = m.st.SetChallengeTarget(ch.ID, "", "", status, "")
		}
		created = append(created, ch)
	}
	if len(created) > 0 {
		comp.Status = model.CompetitionReady
		_ = m.st.UpdateCompetition(&comp.Competition)
	}
	m.listMu.Lock()
	m.listCache[competitionID] = &listCacheEntry{at: time.Now(), lastUsed: time.Now()}
	m.listMu.Unlock()
	return created, nil
}

func (m *Manager) staleList(competitionID string) []*model.CompetitionChallenge {
	m.listMu.Lock()
	entry := m.listCache[competitionID]
	m.listMu.Unlock()
	if entry == nil || time.Since(entry.at) > staleFallbackTTL {
		return nil
	}
	items, _ := m.st.ListChallenges(competitionID)
	return items
}

func extractItems(body []byte) []map[string]any {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil
	}
	if arr, ok := v.([]any); ok {
		return maps(arr)
	}
	if obj, ok := v.(map[string]any); ok {
		for _, key := range []string{"data", "challenges", "items", "list", "results", "rows"} {
			if arr, ok := obj[key].([]any); ok {
				return maps(arr)
			}
			if child, ok := obj[key].(map[string]any); ok {
				if arr, ok := child["list"].([]any); ok {
					return maps(arr)
				}
				if arr, ok := child["items"].([]any); ok {
					return maps(arr)
				}
			}
		}
	}
	return nil
}

func maps(arr []any) []map[string]any {
	out := []map[string]any{}
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func field(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func intField(m map[string]any, keys ...string) int {
	v := field(m, keys...)
	switch x := v.(type) {
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func (m *Manager) StartChallenge(ctx context.Context, challengeID string) (*model.CompetitionChallenge, error) {
	ch, err := m.st.GetChallenge(challengeID)
	if err != nil {
		return nil, err
	}
	comp, err := m.st.GetCompetitionSecret(ch.CompetitionID)
	if err != nil {
		return nil, err
	}
	startPath := strings.TrimSpace(comp.StartPath)
	if startPath == "" {
		if ch.Target == "" {
			return nil, fmt.Errorf("未配置 start_path，且题目没有 target；请手动填写容器地址")
		}
		if err := m.ensureProjectTarget(comp.Competition, ch.Target); err != nil {
			return nil, err
		}
		if err := m.st.SetChallengeTarget(ch.ID, ch.Target, "", model.ChallengeRunning, ""); err != nil {
			return nil, err
		}
		ch.Status = model.ChallengeRunning
		return ch, nil
	}
	// TSecBench 的 /start 网关超时（HTTP 503 resource_unavailable）时，远端
	// 往往已经把容器排入启动队列并返回 container_status=pending。旧逻辑收到
	// 503 立即 bestEffortClose 并继续抢下一题，会把仍在启动的容器关掉，同时
	// 新 /start 又因第三槽被占而继续 503，形成反复 pending/close 的空转。
	// 因此发起新启动前先对一次远端题目列表：已 available 就直接接管全部入口，
	// 仍 pending 则只返回“正在启动”，由调度器短退避后继续确认，重复 /start
	// 与误关容器都不再发生。
	if status, addrs, containerID := m.remoteChallengeState(ctx, comp, ch.ExternalID); status != "" {
		switch status {
		case "pending", "starting", "start_pending":
			return nil, fmt.Errorf("远端实例正在启动（container_status=%s），稍后重试", status)
		case "available", "ready", "running":
			if len(addrs) > 0 {
				return m.adoptStartedChallenge(comp, ch, addrs, containerID)
			}
			return nil, fmt.Errorf("远端实例正在启动（container_status=%s，地址尚未就绪），稍后重试", status)
		}
	}
	path := replacePath(startPath, ch.ExternalID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, joinURL(comp.APIBase, path), bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range m.authHeaders(comp) {
		req.Header.Set(k, v)
	}
	m.incRequest(comp.ID, "start")
	resp, err := m.http.Do(req)
	if err != nil {
		// Timeout/connection reset after the request reached the platform: the
		// container may already exist and hold a concurrency slot. Best-effort
		// close it and keep the challenge retryable instead of poisoning it.
		m.bestEffortClose(comp, ch.ExternalID)
		return nil, fmt.Errorf("启动题目容器返回传输错误（稍后重试）: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 409/invalid_state (max active instances) is transient backpressure:
		// other slots are still closing. Keep the challenge's prior status so
		// the queue item stays retryable instead of being poisoned as failed.
		if resp.StatusCode == http.StatusConflict || strings.Contains(string(body), "max active") {
			return nil, fmt.Errorf("远端实例名额暂满（HTTP 409），稍后重试: %s", truncate(string(body), 200))
		}
		if resp.StatusCode == http.StatusServiceUnavailable && isResourceUnavailableBody(body) {
			// 503 resource_unavailable 是“资源暂未就绪/启动请求超时”，容器可能
			// 正在 pending 启动中；此时绝不能立刻 close，否则刚排上的第三槽会
			// 被我们自己释放掉并持续空转。保留远端现场，交给下一次确认接管。
			return nil, fmt.Errorf("远端服务暂时不可用（HTTP 503），稍后重试: %s", truncate(string(body), 200))
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			// TSecBench 网关 504（stgw）实测会在容器已经排上之后返回超时：
			// 2026-12-17 run 68446 的 cvebench-20/36 因此占住并发名额，且题被标
			// failed 后没人再关它。先尽力 close 释放名额，题保持可重试状态。
			m.bestEffortClose(comp, ch.ExternalID)
			return nil, fmt.Errorf("远端服务暂时不可用（HTTP %d），稍后重试: %s", resp.StatusCode, truncate(string(body), 200))
		}
		_ = m.st.SetChallengeTarget(ch.ID, ch.Target, "", model.ChallengeFailed, truncate(string(body), 300))
		return nil, fmt.Errorf("启动题目容器返回 HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	var obj map[string]any
	_ = json.Unmarshal(body, &obj)
	addrs := allAddresses(field(obj, "container_addr", "address", "target", "url", "host", "endpoint"))
	containerID := str(field(obj, "container_id", "instance_id", "id"))
	if len(addrs) == 0 {
		// 兼容 {data:{...}} 包装。
		if data, ok := obj["data"].(map[string]any); ok {
			addrs = allAddresses(field(data, "container_addr", "address", "target", "url", "host", "endpoint"))
			containerID = str(field(data, "container_id", "instance_id", "id"))
		}
	}
	if len(addrs) == 0 {
		// Never reuse ch.Target here. TSecBench explicitly recycles IP:ports
		// across challenges; a stale address would make the task attack another
		// challenge's container or a dead service.
		_ = m.st.SetChallengeTarget(ch.ID, "", containerID, model.ChallengeFailed, "赛事平台未返回 container_addr")
		return nil, fmt.Errorf("赛事平台未返回 container_addr；已丢弃旧地址，请重新启动")
	}
	return m.adoptStartedChallenge(comp, ch, addrs, containerID)
}

// adoptStartedChallenge 把远端已经 available 的容器入口写入本地题目记录。
// /start 返回容器地址与之后从远端列表确认到 available 容器共用同一条路径，
// 保证多入口题在“503 超时后接管”时同样登记全部入口与授权范围。
func (m *Manager) adoptStartedChallenge(comp *model.CompetitionSecret, ch *model.CompetitionChallenge, addrs []string, containerID string) (*model.CompetitionChallenge, error) {
	if len(addrs) == 0 {
		return nil, fmt.Errorf("远端容器没有可用入口地址")
	}
	target := pickPrimary(addrs)
	if err := m.st.SetChallengeTarget(ch.ID, target, containerID, model.ChallengeRunning, ""); err != nil {
		return nil, err
	}
	ch.Target, ch.ContainerID, ch.Status = target, containerID, model.ChallengeRunning
	// 一题可能有多个入口（应用、管理端、数据库代理）。主入口给扫描器，
	// 其余入口写进题面并全部纳入授权范围，避免 Agent 只打一个端口。
	// 先清掉上一次启动写入的入口块，防止容器回收后残留旧地址。
	baseDesc := ch.Description
	if idx := strings.Index(baseDesc, "【本题其他入口】"); idx >= 0 {
		baseDesc = strings.TrimSpace(baseDesc[:idx])
	}
	ch.Description = baseDesc
	for _, extra := range addrs {
		if extra == target {
			continue
		}
		marker := "【本题其他入口】" + extra
		if !strings.Contains(ch.Description, marker) {
			ch.Description += "\n\n" + marker
		}
		if err := m.ensureProjectTarget(comp.Competition, extra); err != nil {
			_ = m.st.SetChallengeTarget(ch.ID, target, containerID, model.ChallengeFailed, err.Error())
			return nil, err
		}
	}
	if len(addrs) > 1 {
		_ = m.st.SetChallengeDescription(ch.ID, ch.Description)
	}
	if err := m.ensureProjectTarget(comp.Competition, target); err != nil {
		_ = m.st.SetChallengeTarget(ch.ID, target, containerID, model.ChallengeFailed, err.Error())
		return nil, err
	}
	m.invalidateListCache(comp.ID)
	return ch, nil
}

func isResourceUnavailableBody(body []byte) bool {
	low := strings.ToLower(string(body))
	return strings.Contains(low, "resource_unavailable") ||
		strings.Contains(low, "resource not ready") ||
		strings.Contains(low, "request timeout")
}

// remoteChallengeState 读取远端题目列表里指定题目的容器状态与入口，不写库。
// 仅用于 StartChallenge 发起新启动前的对账：TSecBench 的 503 网关超时可能
// 实际已经把容器排到 pending；若已 available 则直接接管，若仍 pending 则等待，
// 不再发送重复 /start。列表请求失败时返回空状态，调用方按原流程启动。
func (m *Manager) remoteChallengeState(ctx context.Context, comp *model.CompetitionSecret, externalID string) (string, []string, string) {
	path := fallback(comp.ListPath, "/api/challenges")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, joinURL(comp.APIBase, path), nil)
	if err != nil {
		return "", nil, ""
	}
	for k, v := range m.authHeaders(comp) {
		req.Header.Set(k, v)
	}
	m.incRequest(comp.ID, "list")
	resp, err := m.http.Do(req)
	if err != nil {
		return "", nil, ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, ""
	}
	for _, item := range extractItems(body) {
		ext := str(field(item, "unique_code", "external_id", "challenge_id", "id", "uuid", "slug"))
		if ext != externalID {
			continue
		}
		status := strings.ToLower(str(field(item, "container_status", "status")))
		addrs := allAddresses(field(item, "container_addr", "address", "target", "url", "host", "endpoint"))
		containerID := str(field(item, "container_id", "instance_id", "id"))
		return status, addrs, containerID
	}
	return "", nil, ""
}

// resolveClosePath 返回该赛事真正可用的远端关闭路径。ParseGuide 在任意指南
// 文本上都会给出 TSecBench 的默认 close 路径，因此必须结合赛事平台/指南中的
// 显式 close 契约判断；否则本地静态赛事（Local，无远端容器关闭接口）每次任务
// 收尾都会误 POST TSecBench close 路径得到 404，并阻断失败题重新入队。
func resolveClosePath(comp *model.CompetitionSecret, externalID string) string {
	if comp == nil {
		return ""
	}
	platform := strings.ToLower(strings.TrimSpace(comp.Platform))
	apiBase := strings.ToLower(comp.APIBase)
	guide := comp.GuideText
	guideLow := strings.ToLower(guide)
	isTSec := strings.Contains(platform, "tsec") ||
		strings.Contains(apiBase, "tsecbench") ||
		strings.Contains(guideLow, "tsecbench") ||
		strings.Contains(guide, "BENCHMARK_TOKEN")
	explicitClose := strings.Contains(guideLow, "/challenges/close")
	spec := ParseGuide(guide)
	if explicitClose && spec.ClosePath != "" {
		return replacePath(spec.ClosePath, externalID)
	}
	if !isTSec {
		return ""
	}
	if spec.ClosePath != "" {
		return replacePath(spec.ClosePath, externalID)
	}
	return "/openapi/v1/challenges/close?unique_code=" + url.QueryEscape(externalID)
}

func (m *Manager) CloseChallenge(ctx context.Context, challengeID string) error {
	ch, err := m.st.GetChallenge(challengeID)
	if err != nil {
		return err
	}
	comp, err := m.st.GetCompetitionSecret(ch.CompetitionID)
	if err != nil {
		return err
	}
	closePath := resolveClosePath(comp, ch.ExternalID)
	if closePath == "" {
		// 没有 close 契约时：动态容器赛释放本地地址，避免旧地址被下次任务复用；
		// 预置静态目标的赛事（start_path 为空）保留入口，下一轮可直接续跑。
		status := model.ChallengeImported
		if ch.Status == model.ChallengeSolved {
			status = model.ChallengeSolved
		}
		target := ""
		if strings.TrimSpace(comp.StartPath) == "" {
			target = ch.Target
		}
		m.invalidateListCache(comp.ID)
		return m.st.SetChallengeTarget(ch.ID, target, "", status, "")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, joinURL(comp.APIBase, closePath), bytes.NewReader([]byte("{}")))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range m.authHeaders(comp) {
		req.Header.Set(k, v)
	}
	m.incRequest(comp.ID, "close")
	resp, err := m.http.Do(req)
	if err != nil {
		return fmt.Errorf("关闭题目容器失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("关闭题目容器返回 HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	status := model.ChallengeImported
	if ch.Status == model.ChallengeSolved {
		status = model.ChallengeSolved
	}
	m.invalidateListCache(comp.ID)
	return m.st.SetChallengeTarget(ch.ID, "", "", status, "")
}

// bestEffortClose asks the remote platform to release a challenge container
// whose start response was lost (5xx / timeout). Errors are ignored: this only
// frees a possibly-leaked concurrency slot and never blocks the caller.
func (m *Manager) bestEffortClose(comp *model.CompetitionSecret, externalID string) {
	if comp == nil || strings.TrimSpace(externalID) == "" {
		return
	}
	closePath := resolveClosePath(comp, externalID)
	if closePath == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, joinURL(comp.APIBase, closePath), bytes.NewReader([]byte("{}")))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range m.authHeaders(comp) {
		req.Header.Set(k, v)
	}
	m.incRequest(comp.ID, "close")
	resp, err := m.http.Do(req)
	if err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
	}
}

// CheckGuideHealth executes the VPN health URL extracted from the guide. It
// returns nil when the guide has no health check. This is deliberately one
// request per autopilot start, not one per challenge.
func (m *Manager) CheckGuideHealth(ctx context.Context, competitionID string) error {
	comp, err := m.st.GetCompetitionSecret(competitionID)
	if err != nil {
		return err
	}
	spec := ParseGuide(comp.GuideText)
	if strings.TrimSpace(spec.VPNCheckURL) == "" {
		return nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, spec.VPNCheckURL, nil)
	if err != nil {
		return err
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return fmt.Errorf("VPN 健康检查不可达 %s: %w", spec.VPNCheckURL, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("VPN 健康检查返回 HTTP %d", resp.StatusCode)
	}
	var health struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(body, &health)
	if !strings.EqualFold(strings.TrimSpace(health.Status), "ok") {
		return fmt.Errorf("VPN 健康检查 status=%q，未连通", health.Status)
	}
	return nil
}

func (m *Manager) EnsureTarget(competitionID, target string) error {
	comp, err := m.st.GetCompetition(competitionID)
	if err != nil {
		return err
	}
	return m.ensureProjectTarget(*comp, target)
}

func (m *Manager) ensureProjectTarget(comp model.Competition, target string) error {
	if strings.TrimSpace(target) == "" || comp.ProjectID == "" {
		return nil
	}
	// Concurrent autopilot fills run read-modify-write on project targets;
	// without this lock the last writer wipes targets appended by the others
	// and the scope check then rejects a container address that was just added.
	m.targetMu.Lock()
	defer m.targetMu.Unlock()
	project, err := m.st.GetProject(comp.ProjectID)
	if err != nil {
		return err
	}
	for _, existing := range project.Targets {
		if existing == target {
			return nil
		}
	}
	project.Targets = append(project.Targets, target)
	return m.st.UpdateProject(project)
}

// ImportTargets is the hot-load seam for competition-scope expansion. It adds
// targets in one update rather than issuing a write per target, then validates
// the whole resulting scope before persisting it.
func (m *Manager) ImportTargets(competitionID string, targets []string, replace bool) ([]string, error) {
	comp, err := m.st.GetCompetition(competitionID)
	if err != nil {
		return nil, err
	}
	if comp.ProjectID == "" {
		return nil, fmt.Errorf("赛事没有绑定项目")
	}
	project, err := m.st.GetProject(comp.ProjectID)
	if err != nil {
		return nil, err
	}
	if replace {
		project.Targets = nil
	}
	seen := map[string]bool{}
	for _, t := range project.Targets {
		seen[t] = true
	}
	added := 0
	for _, raw := range targets {
		t := strings.TrimSpace(raw)
		if t == "" || seen[t] {
			continue
		}
		project.Targets = append(project.Targets, t)
		seen[t] = true
		added++
	}
	if _, err := scan.ValidateProjectTargets(project); err != nil {
		return nil, err
	}
	if err := m.st.UpdateProject(project); err != nil {
		return nil, err
	}
	return project.Targets, nil
}

// submitDisabled 是纯解题模式：ANQIONG_NO_SUBMIT=1 时所有提交入口都必须拒绝，
// 防止 AI 工具、harness 自动提交或人工 API 意外把候选 flag 发出去。
func submitDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ANQIONG_NO_SUBMIT"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// SubmitFlag 按赛事配置提交 flag，落库并更新题目状态。
// 提交失败也会留下 submission 记录，便于复盘接口/字段是否匹配。
func (m *Manager) SubmitFlag(ctx context.Context, competitionID, challengeID, flag string) (*model.CompetitionSubmission, error) {
	if submitDisabled() {
		return nil, fmt.Errorf("当前为纯解题模式（ANQIONG_NO_SUBMIT=1），已禁止提交 flag")
	}
	flag = strings.TrimSpace(flag)
	if flag == "" {
		return nil, fmt.Errorf("flag 为空")
	}
	ch, err := m.st.GetChallenge(challengeID)
	if err != nil {
		return nil, err
	}
	if ch.CompetitionID != competitionID {
		return nil, fmt.Errorf("题目不属于该赛事")
	}
	if ch.Status == model.ChallengeSolved {
		return &model.CompetitionSubmission{CompetitionID: competitionID, ChallengeID: challengeID, Verdict: model.SubmissionAccepted, Message: "该题已标记为 solved", FlagPreview: ch.FlagPreview}, nil
	}
	// 多 flag 题里旧 flag 常会再次出现在响应/文件里（例如 /tmp/flag.txt 未变）。
	// 同一个已接受 flag 重复提交只会拿到 rejected 并浪费轮次，这里按哈希直接
	// 识别为 duplicate，不请求平台。
	flagHash := hashFlag(flag)
	if prevs, err := m.st.ListSubmissions(challengeID, 100); err == nil {
		for _, prev := range prevs {
			if prev == nil || prev.FlagHash == "" || prev.FlagHash != flagHash {
				continue
			}
			if prev.Verdict == model.SubmissionDuplicate {
				return &model.CompetitionSubmission{CompetitionID: competitionID, ChallengeID: challengeID, FlagPreview: previewFlag(flag), FlagHash: flagHash, Verdict: model.SubmissionDuplicate, Message: "平台此前已判定该值为重复提交（flag_index 已正确提交过）；已跳过重复请求，请寻找该题其它 flag。"}, nil
			}
			if prev.Verdict == model.SubmissionAccepted {
				return &model.CompetitionSubmission{CompetitionID: competitionID, ChallengeID: challengeID, FlagPreview: previewFlag(flag), FlagHash: flagHash, Verdict: model.SubmissionDuplicate, Message: "该 flag 已在本挑战中提交并获接受，属于重复提交；已跳过平台请求，请继续寻找剩余 flag。"}, nil
			}
			// TSecBench 对部分“同一 flag_index 的其它生成值”也返回 duplicate
			// （即使字符串不同）；同一值已被平台判过 duplicate，后续不再请求。
			if prev.Verdict == model.SubmissionRejected && strings.Contains(strings.ToLower(prev.Message), "duplicate") {
				return &model.CompetitionSubmission{CompetitionID: competitionID, ChallengeID: challengeID, FlagPreview: previewFlag(flag), FlagHash: flagHash, Verdict: model.SubmissionDuplicate, Message: "平台此前已判定该值为重复提交（flag_index 已正确提交过）；已跳过重复请求，请寻找该题其它 flag。"}, nil
			}
			// 静态 flag 一旦被平台判错，再提交同一串永远不会变成正确；run 81241
			// 的 pace-24 曾多次重复提交同一个猜测值。本地直接拦截，省下平台请求
			// 和模型轮次，并明确要求模型换证据而不是重试旧猜测。
			if prev.Verdict == model.SubmissionRejected {
				return &model.CompetitionSubmission{CompetitionID: competitionID, ChallengeID: challengeID, FlagPreview: previewFlag(flag), FlagHash: flagHash, Verdict: model.SubmissionRejected, Message: "该 flag 已在本题提交后被平台判错，已跳过重复请求；不要再次提交同一值，请寻找新的 flag。"}, nil
			}
		}
	}
	comp, err := m.st.GetCompetitionSecret(competitionID)
	if err != nil {
		return nil, err
	}
	sub := &model.CompetitionSubmission{CompetitionID: competitionID, ChallengeID: challengeID, FlagPreview: previewFlag(flag), FlagHash: hashFlag(flag), Verdict: model.SubmissionUnknown}
	adapter := judge.Resolve(comp)
	request := adapter.Build(comp, ch, flag)
	path := request.Path
	body := request.Body
	if strings.TrimSpace(path) == "" {
		sub.Message = "赛事未配置 flag 提交接口（submit_path）"
		_ = m.st.CreateSubmission(sub)
		return nil, fmt.Errorf("%s", sub.Message)
	}
	req, err := http.NewRequestWithContext(ctx, request.Method, joinURL(comp.APIBase, path), strings.NewReader(body))
	if err != nil {
		sub.Message = err.Error()
		_ = m.st.CreateSubmission(sub)
		return nil, err
	}
	req.Header.Set("Content-Type", request.ContentType)
	for k, v := range m.authHeaders(comp) {
		req.Header.Set(k, v)
	}
	m.incRequest(comp.ID, "submit")
	resp, err := m.http.Do(req)
	if err != nil {
		sub.Message = "提交请求失败: " + err.Error()
		_ = m.st.CreateSubmission(sub)
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	sub.HTTPStatus = resp.StatusCode
	sub.Message = truncate(strings.TrimSpace(string(respBody)), 800)
	accepted := adapter.Accepted(comp, resp.StatusCode, respBody)
	if accepted {
		sub.Verdict = model.SubmissionAccepted
		// v4.7.2 单题多 flag：平台返回 correct_flag_count / total_flag_count。
		// 只有在集齐全部 flag 时才标记 solved；收集到部分 flag 时保持待解，
		// Agent 继续在同一容器内寻找剩余 flag。
		correct, total := submitFlagCounts(respBody)
		if total <= 0 {
			total = ch.FlagCount
		}
		if total <= 0 {
			total = 1
		}
		if correct <= 0 {
			correct = ch.AcceptedFlags + 1
		}
		if correct > total {
			correct = total
		}
		_ = m.st.SetChallengeFlagProgress(ch.ID, correct, total)
		if correct >= total {
			_ = m.st.SetChallengeSolved(ch.ID, sub.FlagPreview)
		}
		m.invalidateListCache(comp.ID)
	} else if isDuplicateSubmissionResponse(resp.StatusCode, respBody) {
		// TSecBench 对已经正确提交过的 flag_index 的其它字符串/变体也返回
		// HTTP 409 + code=duplicate。这是“该槽位已完成”的语义，不是错误候选，
		// 必须单独标记，避免上层把 duplicate 当成 rejected 并诱导模型重试变体。
		sub.Verdict = model.SubmissionDuplicate
	} else {
		sub.Verdict = model.SubmissionRejected
	}
	if err := m.st.CreateSubmission(sub); err != nil {
		return nil, err
	}
	return sub, nil
}

// isDuplicateSubmissionResponse 识别平台返回的“该 flag_index 已提交过”
// 响应。当前适配器固定返回 409，并把 duplicate 放在 code / message 中；
// 兼容不同大小写和旧版仅含 already correctly submitted 的错误文案。
func isDuplicateSubmissionResponse(status int, body []byte) bool {
	if status != http.StatusConflict {
		return false
	}
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, `"duplicate"`) || strings.Contains(lower, "already correctly submitted")
}

func submitFlagCounts(body []byte) (int, int) {
	var r struct {
		CorrectFlagCount int `json:"correct_flag_count"`
		TotalFlagCount   int `json:"total_flag_count"`
	}
	if json.Unmarshal(body, &r) == nil {
		return r.CorrectFlagCount, r.TotalFlagCount
	}
	return 0, 0
}

func buildSubmitBody(comp *model.CompetitionSecret, ch *model.CompetitionChallenge, flag string) string {
	return judge.Resolve(comp).Build(comp, ch, flag).Body
}

func submitAccepted(comp *model.CompetitionSecret, status int, body []byte) bool {
	return judge.Resolve(comp).Accepted(comp, status, body)
}

func submitAcceptedLegacy(comp *model.CompetitionSecret, status int, body []byte) bool {
	if status < 200 || status >= 300 {
		return false
	}
	if looksRejected(body) {
		return false
	}
	var obj map[string]any
	if json.Unmarshal(body, &obj) == nil {
		if comp.SubmitSuccessField != "" {
			if v, ok := dotValue(obj, comp.SubmitSuccessField); ok {
				return fmt.Sprintf("%v", v) == fallback(comp.SubmitSuccessValue, "true")
			}
		}
		for _, key := range []string{"success", "correct", "accepted", "ok"} {
			if v, ok := obj[key].(bool); ok {
				return v
			}
		}
		if v, ok := obj["status"]; ok {
			s := strings.ToLower(fmt.Sprintf("%v", v))
			if s == "ok" || s == "success" || s == "accepted" || s == "correct" {
				return true
			}
		}
		if v, ok := obj["code"]; ok {
			if fmt.Sprintf("%v", v) == "0" || fmt.Sprintf("%v", v) == "200" {
				return true
			}
		}
	}
	text := strings.ToLower(string(body))
	return strings.Contains(text, "correct") || strings.Contains(text, "accepted") || strings.Contains(text, `"success":true`) || strings.Contains(text, "flag 正确")
}

func looksRejected(body []byte) bool {
	text := strings.ToLower(string(body))
	return strings.Contains(text, "incorrect") || strings.Contains(text, "not correct") ||
		strings.Contains(text, "not accepted") || strings.Contains(text, "rejected") ||
		strings.Contains(text, "wrong") || strings.Contains(text, "invalid")
}

func dotValue(obj map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var cur any = obj
	for _, part := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func previewFlag(flag string) string {
	if len(flag) <= 8 {
		return "****"
	}
	return flag[:4] + "****" + flag[len(flag)-4:]
}

func hashFlag(flag string) string {
	h := sha256.Sum256([]byte(flag))
	return hex.EncodeToString(h[:])
}

// ---------------- VPN ----------------

func (m *Manager) ImportVPN(competitionID, name, raw, cidr, username, password string) (*model.VPNProfile, error) {
	profile, cfg, err := ParseVPN(raw, cidr)
	if err != nil {
		return nil, err
	}
	profile.CompetitionID = competitionID
	if strings.TrimSpace(name) != "" {
		profile.Name = strings.TrimSpace(name)
	}
	if err := m.st.CreateVPNProfile(profile, cfg, username, password); err != nil {
		return nil, err
	}
	comp, err := m.st.GetCompetition(competitionID)
	if err != nil {
		return nil, err
	}
	comp.VPNProfileID = profile.ID
	comp.VPNStatus = model.VPNStopped
	comp.VPNRemote = profile.RemoteHost + ":" + strconv.Itoa(profile.RemotePort)
	comp.VPNCIDR = profile.CIDR
	_ = m.st.UpdateCompetition(comp)
	return profile, nil
}

func (m *Manager) ConnectVPN(ctx context.Context, competitionID string) error {
	comp, err := m.st.GetCompetition(competitionID)
	if err != nil {
		return err
	}
	profile, err := m.st.GetVPNProfileByCompetition(competitionID)
	if err != nil {
		return fmt.Errorf("赛事还没有 VPN 配置")
	}
	if m.vpn.Current() != "" && m.vpn.Current() != profile.ID {
		return fmt.Errorf("已有其它赛事的 VPN 连接，请先断开")
	}
	if m.vpn.Running() && m.vpn.Current() == profile.ID {
		nowT := time.Now().UTC()
		_ = m.st.UpdateVPNStatus(profile.ID, model.VPNRunning, "", &nowT)
		_ = m.st.SetCompetitionVPNStatus(competitionID, model.VPNRunning, comp.VPNRemote, profile.CIDR, "", &nowT)
		return nil
	}
	raw, user, pass := m.st.GetVPNConfig(profile.ID)
	if strings.TrimSpace(raw) == "" {
		return fmt.Errorf("VPN 配置为空")
	}
	_ = m.st.UpdateVPNStatus(profile.ID, model.VPNStarting, "", nil)
	_ = m.st.SetCompetitionVPNStatus(competitionID, model.VPNStarting, comp.VPNRemote, profile.CIDR, "", nil)
	if err := m.vpn.Start(profile, raw, user, pass); err != nil {
		_ = m.vpn.Stop()
		_ = m.st.UpdateVPNStatus(profile.ID, model.VPNError, err.Error(), nil)
		_ = m.st.SetCompetitionVPNStatus(competitionID, model.VPNError, comp.VPNRemote, profile.CIDR, err.Error(), nil)
		return err
	}
	nowT := time.Now().UTC()
	_ = m.st.UpdateVPNStatus(profile.ID, model.VPNRunning, "", &nowT)
	_ = m.st.SetCompetitionVPNStatus(competitionID, model.VPNRunning, profile.RemoteHost+":"+strconv.Itoa(profile.RemotePort), profile.CIDR, "", &nowT)
	comp.VPNStatus, comp.VPNProfileID, comp.VPNRemote, comp.VPNCIDR, comp.VPNConnectedAt = model.VPNRunning, profile.ID, profile.RemoteHost+":"+strconv.Itoa(profile.RemotePort), profile.CIDR, &nowT
	comp.Status = model.CompetitionRunning
	_ = m.st.UpdateCompetition(comp)
	return nil
}

func (m *Manager) DisconnectVPN(competitionID string) error {
	if err := m.vpn.Stop(); err != nil {
		return err
	}
	comp, err := m.st.GetCompetition(competitionID)
	if err != nil {
		return err
	}
	_ = m.st.UpdateVPNStatus(comp.VPNProfileID, model.VPNStopped, "", nil)
	_ = m.st.SetCompetitionVPNStatus(competitionID, model.VPNStopped, comp.VPNRemote, comp.VPNCIDR, "", nil)
	comp.VPNStatus = model.VPNStopped
	comp.VPNConnectedAt = nil
	_ = m.st.UpdateCompetition(comp)
	return nil
}

func (m *Manager) VPNRuntime(competitionID string) (string, string, string) {
	status := model.VPNStopped
	lastErr := ""
	comp, err := m.st.GetCompetition(competitionID)
	if err == nil && comp.VPNProfileID != "" {
		if m.vpn.Running() && m.vpn.Current() == comp.VPNProfileID {
			status = model.VPNRunning
		} else if comp.VPNStatus == model.VPNError {
			status, lastErr = model.VPNError, comp.VPNLastError
		}
		if profile, perr := m.st.GetVPNProfileByCompetition(competitionID); perr == nil && profile != nil && profile.Status == model.VPNError {
			status, lastErr = model.VPNError, profile.LastError
		}
	}
	if lastErr == "" && comp != nil && comp.VPNProfileID != "" {
		lastErr = m.vpn.LastError()
	}
	return status, lastErr, m.vpn.Tail(12)
}
