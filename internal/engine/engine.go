package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"anqiong/internal/ai"
	"anqiong/internal/config"
	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/scan"
	"anqiong/internal/store"
)

type AIAnalyzer interface {
	Analyze(ctx context.Context, project *model.Project, task *model.Task, logf func(level, format string, args ...any)) (string, error)
}

type Manager struct {
	cfg     *config.Config
	st      *store.Store
	hub     *events.Hub
	ai      AIAnalyzer
	sem     chan struct{}
	mu      sync.Mutex
	running map[string]context.CancelFunc
	pending map[string]bool
}

func NewManager(cfg *config.Config, st *store.Store, hub *events.Hub) *Manager {
	n := config.MaxConcurrentTasks
	if n <= 0 {
		n = 3
	}
	return &Manager{
		cfg:     cfg,
		st:      st,
		hub:     hub,
		sem:     make(chan struct{}, n),
		running: map[string]context.CancelFunc{},
		pending: map[string]bool{},
	}
}

func (m *Manager) SetAI(a AIAnalyzer) { m.ai = a }

func (m *Manager) Recover() {
	tasks, err := m.st.ListTasks("", 200)
	if err != nil {
		return
	}
	resume := []string{}
	for _, t := range tasks {
		if t.Status != model.TaskRunning {
			continue
		}
		if t.Options.Resume && t.Options.CompetitionID != "" {
			if err := m.st.RequeueTask(t.ID); err == nil {
				resume = append(resume, t.ID)
				continue
			}
		}
		_ = m.st.FinishTask(t.ID, model.TaskFailed, "", "服务重启，任务中断")
		if t.Options.CompetitionID != "" && t.Options.ChallengeID != "" {
			_ = m.st.SetChallengeTask(t.Options.ChallengeID, t.ID, model.ChallengeFailed)
		}
	}
	for _, id := range resume {
		_ = m.Start(id)
	}
}

func (m *Manager) Start(taskID string) error {
	task, err := m.st.GetTask(taskID)
	if err != nil {
		return err
	}
	if task.Status == model.TaskRunning {
		m.mu.Lock()
		_, exists := m.running[taskID]
		m.mu.Unlock()
		if exists {
			return nil
		}
	}
	m.mu.Lock()
	if m.pending[taskID] {
		m.mu.Unlock()
		return nil
	}
	m.pending[taskID] = true
	m.mu.Unlock()
	go func() {
		m.sem <- struct{}{}
		defer func() { <-m.sem }()
		m.mu.Lock()
		delete(m.pending, taskID)
		m.mu.Unlock()
		latest, err := m.st.GetTask(taskID)
		if err != nil || latest.Status == model.TaskStopped || latest.Status == model.TaskCanceled {
			return
		}
		m.run(taskID)
	}()
	return nil
}

func (m *Manager) Stop(taskID string) {
	m.mu.Lock()
	cancel, ok := m.running[taskID]
	m.mu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
	_ = m.st.StopTask(taskID)
	m.hub.Publish(model.Event{Type: "task", TaskID: taskID, Data: map[string]string{"status": model.TaskStopped}})
}

func (m *Manager) IsRunning(taskID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.running[taskID]
	return ok
}

func shouldUpdateChallengeAfterTask(ch *model.CompetitionChallenge, taskID string) bool {
	if ch == nil || ch.Status == model.ChallengeSolved {
		return false
	}
	return ch.TaskID == "" || ch.TaskID == taskID
}

// scanHostWithStartupRetry 对赛事容器刚启动时的空扫描结果做短延迟复扫。
// 只影响首轮结果为 0 个开放端口的主机，不改变正常扫描路径；等待可被任务
// context 取消，避免关闭任务时额外拖延收尾。实测容器从启动到监听可达
// 10~20 秒（pace-17 首扫后 9 秒仍为 0），因此最多复扫 3 轮、每轮间隔 4 秒。
const startupScanRetries = 3

func scanHostWithStartupRetry(ctx context.Context, host string, ports []int, wait time.Duration, scanFn func([]int) []scan.PortResult, logf func(string, string, ...any)) []scan.PortResult {
	results := scanFn(ports)
	if len(results) > 0 || wait <= 0 {
		return results
	}
	for attempt := 1; attempt <= startupScanRetries; attempt++ {
		if ctx.Err() != nil {
			return results
		}
		logf("warn", "扫描 %s 未发现开放端口，疑似赛事容器刚启动，等待 %s 后复扫（%d/%d）", host, wait.Round(time.Second), attempt, startupScanRetries)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return results
		case <-timer.C:
		}
		results = scanFn(ports)
		if len(results) > 0 {
			return results
		}
	}
	return results
}

func taskTimeoutForOptions(opts model.TaskOptions) time.Duration {
	taskTimeout := 60 * time.Minute
	if opts.CompetitionID == "" {
		return taskTimeout
	}
	taskTimeout = 90 * time.Minute
	if opts.TimeBudgetSeconds > 0 {
		taskTimeout = time.Duration(opts.TimeBudgetSeconds) * time.Second
	}
	// 动态预算允许 Agent 在接近解出时通过 request_budget 延长到单题上限。
	// 外层 context 必须覆盖 MaxTimeBudgetSeconds，否则 AI 内部时间线批准了
	// 追加，engine 的 baseCtx 仍会在原基线到点时以 context deadline exceeded
	// 把任务硬杀（v4.9.9 前 pace-19 2/3 在 50 分钟整被切断的根因）。
	if opts.MaxTimeBudgetSeconds > 0 {
		if maxTimeout := time.Duration(opts.MaxTimeBudgetSeconds) * time.Second; maxTimeout > taskTimeout {
			taskTimeout = maxTimeout
		}
	}
	// Never let a corrupt task file pin a worker forever.
	if taskTimeout > 8*time.Hour {
		taskTimeout = 8 * time.Hour
	}
	if taskTimeout < time.Minute {
		taskTimeout = time.Minute
	}
	return taskTimeout
}

func (m *Manager) run(taskID string) {
	taskTimeout := 60 * time.Minute
	if t, err := m.st.GetTask(taskID); err == nil {
		taskTimeout = taskTimeoutForOptions(t.Options)
	}
	baseCtx, cancel := context.WithTimeout(context.Background(), taskTimeout)
	defer cancel()
	m.mu.Lock()
	m.running[taskID] = cancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.running, taskID)
		m.mu.Unlock()
	}()

	task, err := m.st.GetTask(taskID)
	if err != nil {
		return
	}
	project, err := m.st.GetProject(task.ProjectID)
	if err != nil {
		return
	}
	_ = m.st.StartTask(taskID)
	m.publishTask(task, model.TaskRunning)

	logf := func(level, format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		entry, err := m.st.AddLog(taskID, level, "engine", msg)
		if err == nil && entry != nil {
			m.hub.Publish(model.Event{Type: "log", TaskID: taskID, ProjectID: project.ID, Data: entry})
		}
	}
	stage := func(name string, progress int, title string) {
		_ = m.st.SetTaskProgress(taskID, name, progress)
		_ = m.st.SetResumeCursor(taskID, name)
		m.hub.Publish(model.Event{Type: "progress", TaskID: taskID, ProjectID: project.ID,
			Data: map[string]any{"stage": name, "progress": progress, "title": title}})
		if title != "" {
			logf("stage", "── %s ──", title)
		}
	}

	modelOutage := false
	finish := func(status, summary, errMsg string) {
		counts, _ := m.st.Counts(project.ID, taskID)
		_ = m.st.SetTaskCounts(taskID, counts)
		_ = m.st.FinishTask(taskID, status, summary, errMsg)
		if task.Options.CompetitionID != "" && task.Options.ChallengeID != "" {
			if ch, err := m.st.GetChallenge(task.Options.ChallengeID); err == nil && shouldUpdateChallengeAfterTask(ch, taskID) {
				// 仅当赛事题目仍指向本任务时才更新状态，避免迟到/幽灵旧任务
				// 收尾时覆盖 autopilot 已经创建的接替任务归属。
				if modelOutage {
					// 模型基础设施故障不是题目失败：保留 solving 与容器，交给
					// autopilot 退避后继续同一容器，避免误关容器、误记失败经验。
					_ = m.st.SetChallengeTask(ch.ID, taskID, model.ChallengeSolving)
				} else {
					_ = m.st.SetChallengeTask(ch.ID, taskID, model.ChallengeFailed)
				}
			}
		}
		latest, _ := m.st.GetTask(taskID)
		if latest != nil {
			m.hub.Publish(model.Event{Type: "task", TaskID: taskID, ProjectID: project.ID, Data: latest})
		}
	}

	defer func() {
		if r := recover(); r != nil {
			logf("error", "任务执行异常: %v", r)
			finish(model.TaskFailed, "", fmt.Sprintf("任务异常: %v", r))
		}
	}()

	if !project.Authorized {
		logf("error", "项目未确认书面授权，拒绝执行")
		finish(model.TaskFailed, "", "项目未确认书面授权")
		return
	}
	scope, err := scan.NewScope(project)
	if err != nil {
		logf("error", "授权范围校验失败: %v", err)
		finish(model.TaskFailed, "", err.Error())
		return
	}
	scope.Deny = func(method, raw, reason string) {
		m.st.AddScopeDenial(task.ID, method, raw, reason)
		logf("warn", "越界拦截: %s %s（%s）", method, raw, reason)
	}
	if scope.PathScoped {
		logf("info", "路径约束已启用：仅允许 %s", strings.Join(scope.Paths, " , "))
	}
	logf("info", "授权强度：%s；到期时间：%s", scope.Strength, mandateExpiryText(project))
	stage("scope", 4, "目标范围与授权校验")
	targets := task.Options.Targets
	if len(targets) == 0 {
		targets = project.Targets
	}
	for _, raw := range targets {
		if strings.Contains(raw, "://") {
			if err := scope.CheckRequest("GET", raw); err != nil {
				logf("error", "目标越界: %v", err)
				finish(model.TaskFailed, "", err.Error())
				return
			}
			continue
		}
		if err := scope.CheckHost(raw); err != nil {
			logf("error", "目标越界: %v", err)
			finish(model.TaskFailed, "", err.Error())
			return
		}
	}
	logf("info", "任务：%s | 模式：%s | 授权依据：%s", task.Name, task.Mode, fallback(project.AuthorizationBasis, "未填写"))
	logf("info", "授权范围：%s", strings.Join(project.Targets, ", "))

	maxHosts := task.Options.MaxHosts
	if maxHosts <= 0 || maxHosts > 256 {
		maxHosts = 64
	}
	stage("scope", 8, "解析目标主机")
	hosts, err := scan.ExpandHosts(baseCtx, targets, maxHosts)
	if err != nil {
		logf("error", "目标解析失败: %v", err)
		finish(model.TaskFailed, "", err.Error())
		return
	}
	if len(hosts) == 0 {
		logf("error", "没有可扫描主机")
		finish(model.TaskFailed, "", "没有可扫描主机")
		return
	}
	explicitURLs := []string{}
	seenHosts := map[string]bool{}
	for _, h := range hosts {
		seenHosts[strings.ToLower(h)] = true
	}
	for _, raw := range targets {
		if strings.Contains(raw, "://") {
			u, err := url.Parse(raw)
			if err == nil && u.Hostname() != "" {
				explicitURLs = append(explicitURLs, raw)
				if !seenHosts[strings.ToLower(u.Hostname())] {
					hosts = append(hosts, u.Hostname())
					seenHosts[strings.ToLower(u.Hostname())] = true
				}
			}
		}
	}
	if optBool(task.Options.Subdomain, task.Mode != "recon") {
		stage("subdomain", 10, "子域枚举")
		domains := scan.ExtractDomains(targets)
		added := 0
		for _, domain := range domains {
			if baseCtx.Err() != nil || len(hosts) >= 96 {
				break
			}
			subs := scan.EnumerateSubdomains(baseCtx, domain, 80)
			if optBool(task.Options.PassiveSubdomain, false) {
				passive := scan.EnumerateSubdomainsPassive(baseCtx, domain, 60)
				logf("subdomain", "被动子域源返回 %d 条（%s）", len(passive), domain)
				subs = append(subs, passive...)
			}
			for _, sub := range subs {
				key := strings.ToLower(sub)
				if seenHosts[key] {
					continue
				}
				if err := scope.CheckHost(sub); err != nil {
					continue
				}
				seenHosts[key] = true
				hosts = append(hosts, sub)
				added++
				logf("subdomain", "子域发现: %s", sub)
				if added >= 40 || len(hosts) >= 96 {
					break
				}
			}
		}
		logf("info", "子域枚举完成，新增 %d 个主机", added)
	}
	logf("info", "共 %d 个主机、%d 个显式 URL 目标", len(hosts), len(explicitURLs))

	portSpec := task.Options.Ports
	if task.Options.CustomPorts != "" {
		portSpec = task.Options.CustomPorts
	}
	ports, err := scan.ParsePorts(portSpec)
	if err != nil {
		logf("error", "端口配置错误: %v", err)
		finish(model.TaskFailed, "", err.Error())
		return
	}
	portSet := map[int]bool{}
	for _, p := range ports {
		portSet[p] = true
	}
	addedPorts := []int{}
	for _, raw := range targets {
		port := 0
		if strings.Contains(raw, "://") {
			if u, err := url.Parse(raw); err == nil && u.Port() != "" {
				if n, err := strconv.Atoi(u.Port()); err == nil {
					port = n
				}
			}
		} else if _, p, err := net.SplitHostPort(raw); err == nil {
			if n, err := strconv.Atoi(p); err == nil {
				port = n
			}
		}
		if port > 0 && port <= 65535 && !portSet[port] {
			portSet[port] = true
			addedPorts = append(addedPorts, port)
		}
	}
	if len(addedPorts) > 0 {
		for p := range portSet {
			ports = append(ports, p)
		}
		sort.Ints(ports)
		logf("info", "已合并目标中显式指定的端口: %v", addedPorts)
	}
	if len(ports) > 2000 && len(hosts) > 4 {
		logf("warn", "全端口扫描对 %d 个主机开销过大，已回退到常用端口", len(hosts))
		ports = scan.TopPorts()
	}
	timeout := time.Duration(task.Options.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	intensity := task.Options.Intensity
	concurrency := 128
	switch intensity {
	case "quiet", "low":
		concurrency = 64
	case "aggressive", "high":
		concurrency = 256
	}
	logf("info", "端口范围 %d 个，超时 %s，强度 %s", len(ports), timeout, fallback(intensity, "normal"))

	assets := []*model.Asset{}
	assetMu := sync.Mutex{}
	addAsset := func(a *model.Asset) *model.Asset {
		a.ProjectID = project.ID
		a.TaskID = taskID
		realID, err := m.st.UpsertAsset(a)
		if err != nil {
			logf("warn", "资产入库失败: %v", err)
			return a
		}
		a.ID = realID
		assetMu.Lock()
		assets = append(assets, a)
		assetMu.Unlock()
		m.hub.Publish(model.Event{Type: "asset", TaskID: taskID, ProjectID: project.ID, Data: a})
		return a
	}

	stage("ports", 12, "端口扫描")
	openPorts := map[string][]scan.PortResult{}
	var portsMu sync.Mutex
	for _, host := range hosts {
		if baseCtx.Err() != nil {
			break
		}
		addAsset(&model.Asset{Kind: "host", Value: host, Host: host, Meta: "{}"})
		logf("info", "扫描 %s ...", host)
		scanOnce := func(ps []int) []scan.PortResult {
			return scan.ScanHost(baseCtx, host, ps, timeout, concurrency, func(p scan.PortResult) {
				logf("open", "%s:%d %s %s", p.Host, p.Port, p.Service, truncate(p.Banner, 80))
			})
		}
		var results []scan.PortResult
		if task.Options.CompetitionID != "" {
			// 赛事轮转会在任务启动前刚拉起容器，端口监听可能晚 1~3 秒就绪。
			// 首轮扫到 0 开放会误导 AI 以为无攻击面，因此仅对赛事任务做一次
			// 短暂等待后的复扫；普通任务保持原行为。
			results = scanHostWithStartupRetry(baseCtx, host, ports, 4*time.Second, scanOnce, logf)
		} else {
			results = scanOnce(ports)
		}
		portsMu.Lock()
		openPorts[host] = results
		portsMu.Unlock()
		for _, r := range results {
			meta, _ := json.Marshal(map[string]any{"service": r.Service, "banner": r.Banner})
			addAsset(&model.Asset{Kind: "port", Value: host + ":" + strconv.Itoa(r.Port), Host: host, Port: r.Port,
				Meta: string(meta), Tech: []string{r.Service}})
		}
		logf("info", "%s 开放 %d 个端口", host, len(results))
	}
	if baseCtx.Err() != nil {
		logf("warn", "任务已停止")
		finish(model.TaskStopped, "任务已手动停止", "")
		return
	}

	webTargets := map[string]*scan.WebTarget{}
	webAssets := map[string]*model.Asset{}
	if task.Options.HTTPProbe {
		stage("http", 32, "Web 服务识别与指纹")
		fetcher := scan.NewFetcher(scope, timeout, intensity)
		probeQueue := [][2]string{}
		queued := map[string]bool{}
		addProbe := func(host string, port int, explicitScheme string) {
			schemes := []string{"http"}
			if explicitScheme != "" {
				schemes = []string{explicitScheme}
			} else if port == 443 || port == 8443 || port == 9443 {
				schemes = []string{"https"}
			}
			for _, scheme := range schemes {
				raw := fmt.Sprintf("%s://%s", scheme, netJoin(host, port))
				if (scheme == "https" && port == 443) || (scheme == "http" && port == 80) {
					raw = fmt.Sprintf("%s://%s", scheme, host)
				}
				if !queued[raw] {
					queued[raw] = true
					probeQueue = append(probeQueue, [2]string{raw, scheme})
				}
			}
		}
		for _, raw := range explicitURLs {
			u, _ := url.Parse(raw)
			if u != nil {
				host := u.Hostname()
				port := 0
				if p := u.Port(); p != "" {
					fmt.Sscanf(p, "%d", &port)
				}
				rawBase := fmt.Sprintf("%s://%s", u.Scheme, netJoin(host, port))
				if (u.Scheme == "https" && port == 443) || (u.Scheme == "http" && port == 80) {
					rawBase = fmt.Sprintf("%s://%s", u.Scheme, host)
				}
				if !queued[rawBase] {
					queued[rawBase] = true
					probeQueue = append(probeQueue, [2]string{rawBase, u.Scheme})
				}
			}
		}
		for host, results := range openPorts {
			for _, r := range results {
				if isWebPort(r.Port) || strings.Contains(r.Service, "http") {
					addProbe(host, r.Port, "")
				}
			}
		}
		if len(probeQueue) > 120 {
			probeQueue = probeQueue[:120]
		}
		for _, item := range probeQueue {
			if baseCtx.Err() != nil {
				break
			}
			t, _, err := scan.Probe(baseCtx, fetcher, item[0])
			if err != nil {
				logf("debug", "Web 探测失败 %s: %v", item[0], err)
				continue
			}
			base := scan.BaseURL(t.FinalURL)
			if _, exists := webTargets[base]; exists {
				continue
			}
			webTargets[base] = t
			meta, _ := json.Marshal(map[string]any{"status": t.Status, "server": t.Server, "powered_by": t.PoweredBy, "tls": t.TLS, "favicon_hash": t.FaviconHash, "tech_details": t.TechDetails})
			asset := addAsset(&model.Asset{Kind: "url", Value: base, Host: hostOf(base), Port: portOf(base), URL: t.FinalURL,
				Title: t.Title, Tech: t.Tech, Meta: string(meta)})
			webAssets[base] = asset
			logf("web", "发现 Web: %s [%d] %s %s", base, t.Status, truncate(t.Title, 60), strings.Join(t.Tech, ","))
		}
		logf("info", "共识别 %d 个 Web 服务", len(webTargets))
	}

	endpointsByBase := map[string][]string{}
	if optBool(task.Options.Crawl, task.Mode != "recon") && len(webTargets) > 0 {
		stage("crawl", 46, "爬虫与前端代码分析")
		fetcher := scan.NewFetcher(scope, timeout, intensity)
		bases := make([]string, 0, len(webTargets))
		for base := range webTargets {
			bases = append(bases, base)
		}
		sort.Strings(bases)
		if len(bases) > 20 {
			bases = bases[:20]
		}
		totalEndpoints := 0
		totalSecrets := 0
		for _, base := range bases {
			if baseCtx.Err() != nil {
				break
			}
			result := scan.Crawl(baseCtx, fetcher, base, 12, 1, 12)
			for _, ep := range result.Endpoints {
				endpointsByBase[base] = append(endpointsByBase[base], ep)
				addAsset(&model.Asset{Kind: "endpoint", Value: ep, Host: hostOf(base), Port: portOf(base), URL: ep, Title: ep})
			}
			totalEndpoints += len(result.Endpoints)
			logf("info", "%s 爬取 %d 页、%d 个 JS、%d 个端点、%d 个敏感项",
				base, len(result.Pages), len(result.JSFiles), len(result.Endpoints), len(result.Secrets))
			for _, secret := range result.Secrets {
				reqDump, respDump := fetcher.Exchange(secret.Source)
				f := &model.Finding{
					ProjectID: project.ID, TaskID: taskID, AssetID: assetID(webAssets[base]),
					CheckID: "js_secret", Title: "前端代码硬编码敏感信息: " + secret.Kind,
					Severity: "high", Category: "信息泄露", URL: secret.Source,
					Description: "前端 JavaScript 中发现疑似硬编码密钥或凭据，任何访问者均可读取并复用。",
					Evidence:    fmt.Sprintf("来源: %s\n类型: %s\n值: %s", secret.Source, secret.Kind, secret.Redacted),
					Remediation: "立即轮换该密钥，移除前端硬编码，改用后端短期令牌或受限的公开配置。",
					NextStep:    "确认密钥所属平台与权限范围，检查调用日志与滥用情况；在授权范围内验证最小权限。",
					Request:     reqDump, Response: respDump,
					CVSS: 7.5, Status: model.FindingOpen,
				}
				created, err := m.st.InsertFinding(f)
				if err != nil {
					logf("warn", "前端敏感信息入库失败: %v", err)
					continue
				}
				if created {
					totalSecrets++
					logf("finding", "[高危] %s @ %s", f.Title, f.URL)
					m.hub.Publish(model.Event{Type: "finding", TaskID: taskID, ProjectID: project.ID, Data: f})
				}
			}
		}
		logf("info", "爬虫阶段完成：%d 个端点、%d 条前端敏感信息", totalEndpoints, totalSecrets)
	}

	if task.Options.PathScan && len(webTargets) > 0 {
		stage("paths", 54, "敏感路径与备份文件探测")
		fetcher := scan.NewFetcher(scope, timeout, intensity)
		bases := make([]string, 0, len(webTargets))
		for base := range webTargets {
			bases = append(bases, base)
		}
		sort.Strings(bases)
		if len(bases) > 20 {
			bases = bases[:20]
		}
		totalHits := 0
		for _, base := range bases {
			if baseCtx.Err() != nil {
				break
			}
			hits := scan.DiscoverPaths(baseCtx, fetcher, base, 8, func(h scan.PathHit) {
				if h.Status == 200 || h.Status == 401 || h.Status == 403 || h.Status == 500 {
					meta, _ := json.Marshal(map[string]any{"status": h.Status, "content_type": h.ContentType, "length": h.Length})
					addAsset(&model.Asset{Kind: "path", Value: h.URL, Host: hostOf(base), Port: portOf(base), URL: h.URL,
						Title: h.Path, Meta: string(meta)})
				}
			})
			totalHits += len(hits)
			logf("info", "%s 命中 %d 个路径", base, len(hits))
		}
		logf("info", "路径探测完成，共 %d 个响应", totalHits)
	}

	if task.Options.HTTPProbe && len(webTargets) > 0 {
		stage("checks", 70, "漏洞检测插件执行")
		checkIDs := task.Options.Checks
		if len(checkIDs) == 0 {
			if task.Mode == "recon" {
				checkIDs = scan.DefaultCheckIDs()
			} else {
				for _, c := range scan.AllChecks() {
					checkIDs = append(checkIDs, c.ID)
				}
			}
		}
		activeEnabled := optBool(task.Options.ActiveChecks, task.Mode != "recon")
		validChecks := []string{}
		for _, cid := range checkIDs {
			check, ok := scan.CheckByID(cid)
			if !ok {
				continue
			}
			if check.Active && !activeEnabled {
				continue
			}
			validChecks = append(validChecks, cid)
		}
		bases := make([]string, 0, len(webTargets))
		for base := range webTargets {
			bases = append(bases, base)
		}
		sort.Strings(bases)
		if len(bases) > 25 {
			bases = bases[:25]
		}
		logf("info", "对 %d 个 Web 资产执行 %d 个检查项", len(bases), len(validChecks))
		findingCount := 0
		for _, base := range bases {
			if baseCtx.Err() != nil {
				break
			}
			asset := webAssets[base]
			for _, cid := range validChecks {
				if baseCtx.Err() != nil {
					break
				}
				ctx, cancel := context.WithTimeout(baseCtx, 120*time.Second)
				findings, err := scan.RunCheck(ctx, project, task, asset, base, cid, timeout, intensity, endpointsByBase[base], logf)
				cancel()
				if err != nil {
					logf("debug", "检查 %s @ %s 失败: %v", cid, base, err)
					continue
				}
				for _, f := range findings {
					created, err := m.st.InsertFinding(f)
					if err != nil {
						logf("warn", "漏洞入库失败: %v", err)
						continue
					}
					if created {
						findingCount++
						logf("finding", "[%s] %s @ %s", severityName(f.Severity), f.Title, f.URL)
						m.hub.Publish(model.Event{Type: "finding", TaskID: taskID, ProjectID: project.ID, Data: f})
					}
				}
			}
		}
		logf("info", "检测阶段新增 %d 条漏洞", findingCount)
	}

	if task.Options.Nuclei {
		stage("nuclei", 80, "Nuclei 模板扫描")
		binary := scan.FindNuclei(m.st.GetSetting("nuclei_path"))
		if binary == "" {
			logf("warn", "未检测到 nuclei 可执行文件，跳过。可在设置页配置路径。")
		} else {
			bases := make([]string, 0, len(webTargets))
			for base := range webTargets {
				bases = append(bases, base)
			}
			sort.Strings(bases)
			if len(bases) > 8 {
				bases = bases[:8]
			}
			for _, base := range bases {
				logf("info", "nuclei 扫描 %s", base)
				results, err := scan.RunNuclei(baseCtx, binary, base, 8*time.Minute, func(line string) {
					logf("debug", "nuclei: %s", line)
				})
				if err != nil {
					logf("warn", "nuclei 执行异常: %v", err)
				}
				for _, r := range results {
					sev := normalizeNucleiSeverity(r.Severity)
					f := &model.Finding{
						ProjectID: project.ID, TaskID: taskID, AssetID: assetID(webAssets[base]), CheckID: "nuclei:" + r.TemplateID,
						Title: r.Name, Severity: sev, Category: "Nuclei 模板", URL: r.MatchedAt,
						Description: fallback(r.Description, "Nuclei 模板命中："+r.TemplateID),
						Evidence:    strings.Join(r.Extracted, "\n"), Remediation: r.Remediation,
						NextStep: "人工复核模板命中结果，确认可利用性与影响范围。",
						Status:   model.FindingOpen,
					}
					if f.Title == "" {
						f.Title = r.TemplateID
					}
					if created, err := m.st.InsertFinding(f); err == nil && created {
						logf("finding", "[%s] %s @ %s", severityName(sev), f.Title, f.URL)
						m.hub.Publish(model.Event{Type: "finding", TaskID: taskID, ProjectID: project.ID, Data: f})
					}
				}
			}
		}
	}

	if task.Options.AI {
		stage("ai", 88, "AI 智能研判")
		if m.ai == nil {
			logf("warn", "未配置 AI 模型，跳过智能研判")
		} else {
			aiTimeout := 8 * time.Minute
			if task.Options.CompetitionID != "" {
				// A challenge can legitimately need a long chain: login page →
				// Swagger → jobs → parameter injection. The base context already
				// carries the task-level time budget, so do not add another
				// arbitrary 45-minute guillotine here.
				aiTimeout = taskTimeout
				if aiTimeout > 8*time.Hour {
					aiTimeout = 8 * time.Hour
				}
			}
			aiCtx, aiCancel := context.WithTimeout(baseCtx, aiTimeout)
			summary, err := m.ai.Analyze(aiCtx, project, task, logf)
			aiCancel()
			if err != nil {
				logf("warn", "AI 研判失败: %v", err)
				if ai.IsModelUnavailable(err) {
					modelOutage = true
					finish(model.TaskFailed, "模型服务暂不可用，保留容器等待调度层退避重试", ai.ModelUnavailableMarker+": "+err.Error())
					return
				}
				if baseCtx.Err() != nil {
					finish(model.TaskStopped, "任务已停止或超时", err.Error())
					return
				}
				// 非端点不可用的 AI 错误也不能伪装成 done：旧版继续生成报告并
				// TaskDone，autopilot 会误以为一轮解题正常结束，立刻新开任务
				// 从零重扫。明确标记 failed 并带上错误，让调度层记录问题/续跑。
				finish(model.TaskFailed, "AI 研判失败，等待下一轮接手", "AI 研判失败: "+err.Error())
				return
			} else if strings.TrimSpace(summary) != "" {
				_ = m.st.SetTaskAISummary(taskID, summary)
				logf("ai", "AI 研判完成，已生成分析结论")
			}
		}
	}

	if baseCtx.Err() != nil {
		finish(model.TaskStopped, "任务已手动停止", "")
		return
	}

	stage("report", 95, "生成报告")
	latest, _ := m.st.GetTask(taskID)
	allAssets, _ := m.st.ListAssets(project.ID, taskID, "", 2000)
	allFindings, _ := m.st.ListFindings(project.ID, taskID, "", "", "", 2000)
	research, _ := m.st.GetResearch(project.ID, taskID)
	if latest == nil {
		latest = task
	}
	chains, gate := SnapshotChains(m.st, project.ID, taskID)
	denials, deniedTotal, _ := m.st.ScopeDenials(taskID, 12)
	audit := &model.ScopeAudit{Total: deniedTotal, Recent: denials}
	report := &model.Report{ID: store.NewReportID(), ProjectID: project.ID, TaskID: taskID, Title: project.Name + " 渗透测试报告",
		Format: "markdown"}
	report.Content = BuildReportDocument(project, latest, report.ID, allAssets, allFindings, chains, gate, audit, research)
	if err := m.st.CreateReport(report); err != nil {
		logf("warn", "报告入库失败: %v", err)
	} else {
		m.hub.Publish(model.Event{Type: "report", TaskID: taskID, ProjectID: project.ID, Data: report})
	}
	counts, _ := m.st.Counts(project.ID, taskID)
	summary := fmt.Sprintf("完成：%d 个资产，%d 个漏洞（严重 %d / 高危 %d / 中危 %d / 低危 %d）。报告已归档。",
		counts.Assets, counts.Findings, counts.Critical, counts.High, counts.Medium, counts.Low)
	logf("info", "%s", summary)
	finish(model.TaskDone, summary, "")
}

func (m *Manager) publishTask(t *model.Task, status string) {
	if t == nil {
		return
	}
	m.hub.Publish(model.Event{Type: "task", TaskID: t.ID, ProjectID: t.ProjectID, Data: map[string]any{
		"id": t.ID, "status": status, "stage": t.Stage, "progress": t.Progress,
	}})
}

func isWebPort(port int) bool {
	switch port {
	case 80, 81, 443, 3000, 5000, 5601, 7001, 8000, 8001, 8008, 8009, 8010, 8080, 8081, 8082, 8083, 8085,
		8086, 8088, 8090, 8161, 8180, 8200, 8300, 8443, 8500, 8787, 8880, 8888, 8899, 8983, 9000, 9001,
		9042, 9090, 9091, 9200, 9300, 9443, 10000, 10250, 15672, 50070, 50075:
		return true
	}
	return false
}

func netJoin(host string, port int) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + strconv.Itoa(port)
	}
	return host + ":" + strconv.Itoa(port)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func portOf(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return 0
	}
	if p := u.Port(); p != "" {
		n, _ := strconv.Atoi(p)
		return n
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

func assetID(a *model.Asset) string {
	if a == nil {
		return ""
	}
	return a.ID
}

func normalizeNucleiSeverity(s string) string {
	switch strings.ToLower(s) {
	case "critical":
		return "critical"
	case "high":
		return "high"
	case "medium":
		return "medium"
	case "low":
		return "low"
	default:
		return "info"
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func optBool(v *bool, def bool) bool {
	if v == nil {
		return def
	}
	return *v
}
