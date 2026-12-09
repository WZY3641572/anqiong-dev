package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"anqiong/internal/model"
	"anqiong/internal/scan"
)

type toolHandler func(ctx context.Context, args json.RawMessage) (string, bool, string)

type Registry struct {
	defs     []map[string]any
	handlers map[string]toolHandler
}

func (r *Registry) Definitions() []map[string]any { return r.defs }

func (r *Registry) Execute(ctx context.Context, name, args string) (result string, done bool, summary string) {
	handler, ok := r.handlers[name]
	if !ok {
		return "ERROR: 未知工具 " + name, false, ""
	}
	if strings.TrimSpace(args) == "" {
		args = "{}"
	}
	defer func() {
		if rec := recover(); rec != nil {
			result = fmt.Sprintf("ERROR: 工具执行异常: %v", rec)
			done = false
			summary = ""
		}
	}()
	return handler(ctx, json.RawMessage(args))
}

func toolDef(name, desc string, props map[string]any, required []string) map[string]any {
	params := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		params["required"] = required
	}
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name": name, "description": desc, "parameters": params,
		},
	}
}

func (r *Runner) tools(scope *scan.Scope, project *model.Project, task *model.Task, logf func(level, format string, args ...any)) *Registry {
	reg := &Registry{handlers: map[string]toolHandler{}}
	fetcher := scan.NewFetcher(scope, 8*time.Second, "quiet")
	taskPorts, taskPortLimited := taskPortSet(task)
	portAllowed := func(rawURL string) error {
		if !taskPortLimited {
			return nil
		}
		p := urlPort(rawURL)
		if p == 0 || !taskPorts[p] {
			return fmt.Errorf("端口 %d 不在本任务授权端口范围（任务仅允许 %s）", p, portsText(taskPorts))
		}
		return nil
	}
	// 工具级能力闸门：只要本任务由 Planner 登记过意图，动作工具就必须带上
	// 已经 start_intent 且依赖能力仍 active 的 intent_id。
	intentGate := func(rawID string) error {
		intents, err := r.st.ListIntents(project.ID, task.ID, 50)
		if err != nil {
			return fmt.Errorf("读取意图失败: %w", err)
		}
		if len(intents) == 0 {
			return nil
		}
		if strings.TrimSpace(rawID) == "" {
			return fmt.Errorf("本任务已有 Planner 意图，执行动作前必须传入 intent_id；先调用 start_intent")
		}
		in, err := r.st.GetIntent(strings.TrimSpace(rawID))
		if err != nil || in.ProjectID != project.ID || in.TaskID != task.ID {
			return fmt.Errorf("意图不存在或不属于当前任务")
		}
		if in.Status != model.IntentRunning {
			return fmt.Errorf("意图 %s 当前状态为 %s，先调用 start_intent", in.Title, in.Status)
		}
		return r.intentDependencyError(in)
	}

	getAssets := func(kind string, limit int) ([]*model.Asset, error) {
		if limit <= 0 || limit > 100 {
			limit = 60
		}
		assets, err := r.st.ListAssets(project.ID, "", "", 300)
		if err != nil {
			return nil, err
		}
		out := []*model.Asset{}
		for _, a := range assets {
			if kind != "" && a.Kind != kind {
				continue
			}
			out = append(out, a)
			if len(out) >= limit {
				break
			}
		}
		return out, nil
	}
	reg.defs = append(reg.defs, toolDef("get_assets", "查询项目资产。kind 可选 host/port/url/path。",
		map[string]any{
			"kind":  map[string]any{"type": "string", "description": "资产类型，可留空"},
			"limit": map[string]any{"type": "integer", "description": "返回数量上限"},
		}, nil))
	reg.handlers["get_assets"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Kind  string `json:"kind"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(args, &in)
		assets, err := getAssets(in.Kind, in.Limit)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		return toJSON(assets), false, ""
	}

	reg.defs = append(reg.defs, toolDef("get_findings", "查询项目漏洞，可按严重级别过滤。",
		map[string]any{
			"severity": map[string]any{"type": "string", "description": "critical/high/medium/low/info，可留空"},
			"limit":    map[string]any{"type": "integer"},
		}, nil))
	reg.handlers["get_findings"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Severity string `json:"severity"`
			Limit    int    `json:"limit"`
		}
		_ = json.Unmarshal(args, &in)
		limit := in.Limit
		if limit <= 0 || limit > 100 {
			limit = 60
		}
		findings, err := r.st.ListFindings(project.ID, "", in.Severity, "", "", limit)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		return toJSON(findings), false, ""
	}

	reg.defs = append(reg.defs, toolDef("list_intents", "查询本任务的 Planner 意图及其状态。执行动作前先找对应 intent_id。",
		map[string]any{"limit": map[string]any{"type": "integer"}}, nil))
	reg.handlers["list_intents"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(args, &in)
		limit := in.Limit
		if limit <= 0 || limit > 100 {
			limit = 50
		}
		intents, err := r.st.ListIntents(project.ID, task.ID, limit)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		return toJSON(intents), false, ""
	}

	reg.defs = append(reg.defs, toolDef("start_intent", "开始一条 Planner 意图。会重新检查 requires 能力；blocked/expired 能力会让意图转为 blocked，动作不得执行。",
		map[string]any{"id": map[string]any{"type": "string"}}, []string{"id"}))
	reg.handlers["start_intent"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(args, &in)
		it, err := r.st.GetIntent(strings.TrimSpace(in.ID))
		if err != nil || it.ProjectID != project.ID || it.TaskID != task.ID {
			return "ERROR: 意图不存在或不属于当前任务", false, ""
		}
		if it.Status == model.IntentDone || it.Status == model.IntentFailed || it.Status == model.IntentAbandoned {
			return "ERROR: 意图已经结束（" + it.Status + "）", false, ""
		}
		if err := r.intentDependencyError(it); err != nil {
			it.Status = model.IntentBlocked
			it.BlockedReason = err.Error()
			_ = r.st.UpdateIntent(it)
			if r.hub != nil {
				r.hub.Publish(model.Event{Type: "intent", TaskID: task.ID, ProjectID: project.ID, Data: map[string]any{"id": it.ID, "status": it.Status, "reason": err.Error()}})
			}
			return "ERROR: 意图被能力闸门阻断: " + err.Error(), false, ""
		}
		it.Status = model.IntentRunning
		it.BlockedReason = ""
		if err := r.st.UpdateIntent(it); err != nil {
			return "ERROR: 更新意图失败: " + err.Error(), false, ""
		}
		if r.hub != nil {
			r.hub.Publish(model.Event{Type: "intent", TaskID: task.ID, ProjectID: project.ID, Data: map[string]any{"id": it.ID, "status": it.Status}})
		}
		logf("ai", "开始意图: %s", it.Title)
		return "已开始意图 " + it.ID + "；调用动作工具时传入该 intent_id", false, ""
	}

	reg.defs = append(reg.defs, toolDef("finish_intent", "结束一条意图，记录 done/failed/abandoned 与结论备注。",
		map[string]any{
			"id":     map[string]any{"type": "string"},
			"status": map[string]any{"type": "string", "enum": []string{"done", "failed", "abandoned"}},
			"note":   map[string]any{"type": "string"},
		}, []string{"id", "status"}))
	reg.handlers["finish_intent"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Note   string `json:"note"`
		}
		_ = json.Unmarshal(args, &in)
		it, err := r.st.GetIntent(strings.TrimSpace(in.ID))
		if err != nil || it.ProjectID != project.ID || it.TaskID != task.ID {
			return "ERROR: 意图不存在或不属于当前任务", false, ""
		}
		status := strings.ToLower(strings.TrimSpace(in.Status))
		if status != model.IntentDone && status != model.IntentFailed && status != model.IntentAbandoned {
			return "ERROR: 状态只能是 done/failed/abandoned", false, ""
		}
		it.Status = status
		it.Note = strings.TrimSpace(in.Note)
		if err := r.st.UpdateIntent(it); err != nil {
			return "ERROR: 更新意图失败: " + err.Error(), false, ""
		}
		if r.hub != nil {
			r.hub.Publish(model.Event{Type: "intent", TaskID: task.ID, ProjectID: project.ID, Data: map[string]any{"id": it.ID, "status": it.Status}})
		}
		logf("ai", "结束意图[%s]: %s", status, it.Title)
		return "意图已更新为 " + status, false, ""
	}

	reg.defs = append(reg.defs, toolDef("list_research", "查询项目事实与能力状态。执行动作前先看这里；blocked/expired 能力不能作为前提。",
		map[string]any{"limit": map[string]any{"type": "integer"}}, nil))
	reg.handlers["list_research"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(args, &in)
		limit := in.Limit
		if limit <= 0 || limit > 120 {
			limit = 80
		}
		state, err := r.st.GetResearch(project.ID, "")
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if len(state.Facts) > limit {
			state.Facts = state.Facts[:limit]
		}
		if len(state.Capabilities) > limit {
			state.Capabilities = state.Capabilities[:limit]
		}
		if len(state.Intents) > limit {
			state.Intents = state.Intents[:limit]
		}
		return toJSON(map[string]any{"facts": state.Facts, "capabilities": state.Capabilities, "intents": state.Intents,
			"counts": state.FactStatus, "intent_status": state.IntentStatus, "blocked_capabilities": state.Blocked,
			"blocked_intents": state.BlockedPlans}), false, ""
	}

	reg.defs = append(reg.defs, toolDef("record_fact", "记录一条观察到的事实（observed）或已被证据推翻的事实（refuted）。不能自证 verified；verified 由人工复核。",
		map[string]any{
			"statement":  map[string]any{"type": "string", "description": "一句话事实，必须具体可核验"},
			"source":     map[string]any{"type": "string", "description": "来源，例如工具名/URL/请求"},
			"confidence": map[string]any{"type": "string", "enum": []string{"low", "medium", "high"}},
			"evidence":   map[string]any{"type": "string", "description": "关键证据，不写明文凭据"},
			"status":     map[string]any{"type": "string", "enum": []string{"observed", "refuted"}},
		}, []string{"statement", "source"}))
	reg.handlers["record_fact"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Statement  string `json:"statement"`
			Source     string `json:"source"`
			Confidence string `json:"confidence"`
			Evidence   string `json:"evidence"`
			Status     string `json:"status"`
		}
		if err := json.Unmarshal(args, &in); err != nil || strings.TrimSpace(in.Statement) == "" {
			return "ERROR: statement 不能为空", false, ""
		}
		if len(in.Statement) > 4000 || len(in.Evidence) > 8192 {
			return "ERROR: 事实或证据过长", false, ""
		}
		status := model.FactObserved
		if strings.EqualFold(strings.TrimSpace(in.Status), model.FactRefuted) {
			status = model.FactRefuted
		}
		confidence := strings.ToLower(strings.TrimSpace(in.Confidence))
		if confidence != "low" && confidence != "medium" && confidence != "high" {
			confidence = "medium"
		}
		f := &model.Fact{ProjectID: project.ID, TaskID: task.ID, Statement: strings.TrimSpace(in.Statement),
			Source: strings.TrimSpace(in.Source), Confidence: confidence, Status: status,
			Evidence: in.Evidence, CreatedBy: "ai"}
		if err := r.st.InsertFact(f); err != nil {
			return "ERROR: 入库失败: " + err.Error(), false, ""
		}
		if r.hub != nil {
			r.hub.Publish(model.Event{Type: "research", TaskID: task.ID, ProjectID: project.ID, Data: map[string]any{
				"kind": "fact", "action": "create", "id": f.ID, "status": f.Status,
			}})
		}
		logf("ai", "记录事实[%s]: %s", f.Status, f.Statement)
		return "已记录事实 " + f.ID, false, ""
	}

	reg.defs = append(reg.defs, toolDef("record_capability", "记录一个已验证可用的身份/会话/访问能力。只记录能力标识与入口，不记录明文口令或 token；默认 active。",
		map[string]any{
			"name":       map[string]any{"type": "string"},
			"kind":       map[string]any{"type": "string", "enum": []string{"identity", "session", "access", "credential", "network", "other"}},
			"identity":   map[string]any{"type": "string", "description": "身份描述，例如 admin/普通用户"},
			"entry":      map[string]any{"type": "string", "description": "入口，例如登录 URL/Cookie 名"},
			"evidence":   map[string]any{"type": "string", "description": "能力验证证据，不写明文凭据"},
			"expires_at": map[string]any{"type": "string", "description": "可选，RFC3339 或 YYYY-MM-DDTHH:MM"},
		}, []string{"name", "kind", "evidence"}))
	reg.handlers["record_capability"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Name      string `json:"name"`
			Kind      string `json:"kind"`
			Identity  string `json:"identity"`
			Entry     string `json:"entry"`
			Evidence  string `json:"evidence"`
			ExpiresAt string `json:"expires_at"`
		}
		if err := json.Unmarshal(args, &in); err != nil || strings.TrimSpace(in.Name) == "" {
			return "ERROR: name 不能为空", false, ""
		}
		if len(in.Evidence) > 8192 {
			return "ERROR: 证据过长", false, ""
		}
		expires, err := parseToolExpiry(in.ExpiresAt)
		if err != nil {
			return "ERROR: expires_at 格式无效", false, ""
		}
		kind := strings.ToLower(strings.TrimSpace(in.Kind))
		switch kind {
		case model.CapabilityKindIdentity, model.CapabilityKindSession, model.CapabilityKindAccess,
			model.CapabilityKindCredential, model.CapabilityKindNetwork, model.CapabilityKindOther:
		default:
			kind = model.CapabilityKindOther
		}
		c := &model.Capability{ProjectID: project.ID, TaskID: task.ID, Name: strings.TrimSpace(in.Name),
			Kind: kind, Identity: strings.TrimSpace(in.Identity), Entry: strings.TrimSpace(in.Entry),
			Evidence: in.Evidence, Status: model.CapabilityActive, ExpiresAt: expires, CreatedBy: "ai"}
		if err := r.st.InsertCapability(c); err != nil {
			return "ERROR: 入库失败: " + err.Error(), false, ""
		}
		if r.hub != nil {
			r.hub.Publish(model.Event{Type: "research", TaskID: task.ID, ProjectID: project.ID, Data: map[string]any{
				"kind": "capability", "action": "create", "id": c.ID, "status": c.EffectiveStatus(),
			}})
		}
		logf("ai", "记录能力[%s]: %s", c.Kind, c.Name)
		return "已记录能力 " + c.ID, false, ""
	}

	reg.defs = append(reg.defs, toolDef("block_capability", "把已失效的能力标记为 blocked，并写明原因；后续动作不得再依赖它。",
		map[string]any{
			"id":     map[string]any{"type": "string"},
			"reason": map[string]any{"type": "string"},
		}, []string{"id", "reason"}))
	reg.handlers["block_capability"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(args, &in)
		c, err := r.st.GetCapability(strings.TrimSpace(in.ID))
		if err != nil || c.ProjectID != project.ID {
			return "ERROR: 能力不存在或不属于当前项目", false, ""
		}
		if strings.TrimSpace(in.Reason) == "" {
			return "ERROR: reason 不能为空", false, ""
		}
		c.Status = model.CapabilityBlocked
		c.Evidence = strings.TrimSpace(c.Evidence + "\n[blocked] " + in.Reason)
		if err := r.st.UpdateCapability(c); err != nil {
			return "ERROR: 更新失败: " + err.Error(), false, ""
		}
		logf("warn", "能力已阻断: %s（%s）", c.Name, in.Reason)
		return "已阻断能力 " + c.Name, false, ""
	}

	reg.defs = append(reg.defs, toolDef("http_request", "对授权范围内 URL 发起低风险 HTTP 请求（仅 GET/HEAD/OPTIONS/POST），用于验证指纹、未授权访问与信息泄露。",
		map[string]any{
			"method":    map[string]any{"type": "string", "enum": []string{"GET", "HEAD", "OPTIONS", "POST"}},
			"url":       map[string]any{"type": "string"},
			"headers":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
			"body":      map[string]any{"type": "string", "description": "POST body，最大 8KB"},
			"intent_id": map[string]any{"type": "string", "description": "本任务已有 Planner 意图时必填；先 start_intent"},
		}, []string{"method", "url"}))
	reg.handlers["http_request"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Method   string            `json:"method"`
			URL      string            `json:"url"`
			Headers  map[string]string `json:"headers"`
			Body     string            `json:"body"`
			IntentID string            `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		method := strings.ToUpper(in.Method)
		switch method {
		case "GET", "HEAD", "OPTIONS", "POST":
		default:
			return "ERROR: 不允许的 HTTP 方法", false, ""
		}
		if len(in.Body) > 8192 {
			in.Body = in.Body[:8192]
		}
		if err := scope.CheckURL(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		if err := portAllowed(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		resp, err := fetcher.Do(ctx, method, in.URL, in.Headers, []byte(in.Body), 256*1024)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		header := scan.HeaderBlock(resp.Headers)
		return fmt.Sprintf("HTTP %d\n%s\n\n%s", resp.Status, header, truncate(string(resp.Body), 6000)), false, ""
	}

	reg.defs = append(reg.defs, toolDef("port_scan", "对授权范围内主机做 TCP 连接扫描，最多 200 个端口。",
		map[string]any{
			"host":      map[string]any{"type": "string"},
			"ports":     map[string]any{"type": "string", "description": "如 80,443,8000-8100 或 top"},
			"intent_id": map[string]any{"type": "string", "description": "本任务已有 Planner 意图时必填；先 start_intent"},
		}, []string{"host"}))
	reg.handlers["port_scan"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Host     string `json:"host"`
			Ports    string `json:"ports"`
			IntentID string `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		if err := scope.CheckHost(in.Host); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		ports, err := scan.ParsePorts(in.Ports)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if len(ports) > 200 {
			ports = ports[:200]
		}
		allowed := make([]int, 0, len(ports))
		rejected := make([]string, 0, len(ports))
		for _, p := range ports {
			if taskPortLimited && !taskPorts[p] {
				rejected = append(rejected, strconv.Itoa(p))
				continue
			}
			if err := scope.CheckHostPort(in.Host, p); err != nil {
				rejected = append(rejected, strconv.Itoa(p))
				continue
			}
			allowed = append(allowed, p)
		}
		if len(allowed) == 0 {
			return "ERROR: 端口不在授权范围: " + strings.Join(rejected, ","), false, ""
		}
		ports = allowed
		if len(rejected) > 0 {
			logf("warn", "端口扫描跳过未授权端口: %s", strings.Join(rejected, ","))
		}
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		results := scan.ScanHost(ctx, in.Host, ports, 2*time.Second, 128, nil)
		return toJSON(results), false, ""
	}

	reg.defs = append(reg.defs, toolDef("path_scan", "对授权范围内 Web 根地址做内置敏感路径探测（约 90 条路径）。",
		map[string]any{
			"url":       map[string]any{"type": "string"},
			"intent_id": map[string]any{"type": "string", "description": "本任务已有 Planner 意图时必填；先 start_intent"},
		}, []string{"url"}))
	reg.handlers["path_scan"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			URL      string `json:"url"`
			IntentID string `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		if err := scope.CheckURL(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		if err := portAllowed(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		defer cancel()
		hits := scan.DiscoverPaths(ctx, fetcher, scan.BaseURL(in.URL), 6, nil)
		sort.Slice(hits, func(i, j int) bool { return hits[i].Status < hits[j].Status })
		if len(hits) > 50 {
			hits = hits[:50]
		}
		return toJSON(hits), false, ""
	}

	reg.defs = append(reg.defs, toolDef("run_checks", "对授权范围内 URL 执行平台内置漏洞检查。checks 可留空表示全部安全检查。",
		map[string]any{
			"url":       map[string]any{"type": "string"},
			"checks":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"timeout":   map[string]any{"type": "integer", "description": "请求超时秒数"},
			"intent_id": map[string]any{"type": "string", "description": "本任务已有 Planner 意图时必填；先 start_intent"},
		}, []string{"url"}))
	reg.handlers["run_checks"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			URL      string   `json:"url"`
			Checks   []string `json:"checks"`
			Timeout  int      `json:"timeout"`
			IntentID string   `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		if err := scope.CheckURL(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		if err := portAllowed(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		ids := in.Checks
		if len(ids) == 0 {
			ids = scan.DefaultCheckIDs()
		}
		if len(ids) > 12 {
			ids = ids[:12]
		}
		timeout := time.Duration(in.Timeout) * time.Second
		if timeout <= 0 {
			timeout = 8 * time.Second
		}
		summaries := []map[string]any{}
		for _, cid := range ids {
			if _, ok := scan.CheckByID(cid); !ok {
				continue
			}
			cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
			findings, err := scan.RunCheck(cctx, project, task, nil, in.URL, cid, timeout, "quiet", nil, logf)
			cancel()
			if err != nil {
				continue
			}
			for _, f := range findings {
				created, err := r.st.InsertFinding(f)
				if err == nil && created {
					r.hub.Publish(model.Event{Type: "finding", TaskID: task.ID, ProjectID: project.ID, Data: f})
					summaries = append(summaries, map[string]any{"severity": f.Severity, "title": f.Title, "url": f.URL, "evidence": truncate(f.Evidence, 400)})
				}
			}
		}
		return toJSON(summaries), false, ""
	}

	reg.defs = append(reg.defs, toolDef("record_finding", "记录一条经你验证的漏洞。必须提供标题、级别、URL 与证据。",
		map[string]any{
			"title":       map[string]any{"type": "string"},
			"severity":    map[string]any{"type": "string", "enum": []string{"critical", "high", "medium", "low", "info"}},
			"url":         map[string]any{"type": "string"},
			"description": map[string]any{"type": "string"},
			"evidence":    map[string]any{"type": "string"},
			"remediation": map[string]any{"type": "string"},
			"next_step":   map[string]any{"type": "string"},
			"cvss":        map[string]any{"type": "number"},
			"intent_id":   map[string]any{"type": "string", "description": "本任务已有 Planner 意图时必填；先 start_intent"},
		}, []string{"title", "severity", "url", "evidence"}))
	reg.handlers["record_finding"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Title       string  `json:"title"`
			Severity    string  `json:"severity"`
			URL         string  `json:"url"`
			Description string  `json:"description"`
			Evidence    string  `json:"evidence"`
			Remediation string  `json:"remediation"`
			NextStep    string  `json:"next_step"`
			CVSS        float64 `json:"cvss"`
			IntentID    string  `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		if in.Title == "" {
			return "ERROR: 标题不能为空", false, ""
		}
		if in.URL == "" && len(project.Targets) > 0 {
			in.URL = project.Targets[0]
		}
		if in.URL != "" {
			if err := scope.CheckURL(in.URL); err != nil {
				return "ERROR: 越界拒绝: " + err.Error(), false, ""
			}
			if err := portAllowed(in.URL); err != nil {
				return "ERROR: 越界拒绝: " + err.Error(), false, ""
			}
		}
		reqDump, respDump := fetcher.Exchange(in.URL)
		f := &model.Finding{
			ProjectID: project.ID, TaskID: task.ID, CheckID: "ai:analyst", Title: in.Title,
			Severity: normalizeSev(in.Severity), Category: "智能研判", URL: in.URL,
			Description: in.Description, Evidence: in.Evidence, Remediation: in.Remediation,
			NextStep: in.NextStep, CVSS: in.CVSS, Status: model.FindingOpen,
			Request: reqDump, Response: respDump,
		}
		created, err := r.st.InsertFinding(f)
		if err != nil {
			return "ERROR: 入库失败: " + err.Error(), false, ""
		}
		if created {
			r.hub.Publish(model.Event{Type: "finding", TaskID: task.ID, ProjectID: project.ID, Data: f})
			logf("finding", "[%s] %s @ %s (AI)", sevName(f.Severity), f.Title, f.URL)
		}
		return "已记录: " + f.Title, false, ""
	}

	reg.defs = append(reg.defs, toolDef("save_note", "保存一条分析笔记到任务日志，供后续参考。",
		map[string]any{"content": map[string]any{"type": "string"}}, []string{"content"}))
	reg.handlers["save_note"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Content string `json:"content"`
		}
		_ = json.Unmarshal(args, &in)
		logf("ai", "研判笔记: %s", in.Content)
		return "已保存", false, ""
	}

	reg.defs = append(reg.defs, toolDef("finish", "完成研判并提交最终中文结论。",
		map[string]any{"summary": map[string]any{"type": "string"}}, []string{"summary"}))
	reg.handlers["finish"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Summary string `json:"summary"`
		}
		_ = json.Unmarshal(args, &in)
		if strings.TrimSpace(in.Summary) == "" {
			return "ERROR: summary 不能为空", false, ""
		}
		return "已提交", true, in.Summary
	}

	if task.Options.CompetitionID != "" && task.Options.ChallengeID != "" && r.flags != nil {
		reg.defs = append(reg.defs, toolDef("submit_flag", "将本题拿到的 flag 提交到赛事平台。只有从题目响应/文件/回显中真实取得 flag 才能调用；禁止猜测。",
			map[string]any{"flag": map[string]any{"type": "string", "description": "完整 flag 字符串"}}, []string{"flag"}))
		reg.handlers["submit_flag"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
			var in struct {
				Flag string `json:"flag"`
			}
			_ = json.Unmarshal(args, &in)
			in.Flag = strings.TrimSpace(in.Flag)
			if in.Flag == "" {
				return "ERROR: flag 不能为空", false, ""
			}
			sub, err := r.flags.SubmitFlag(ctx, task.Options.CompetitionID, task.Options.ChallengeID, in.Flag)
			if err != nil {
				return "ERROR: 提交失败: " + err.Error(), false, ""
			}
			payload, _ := json.Marshal(map[string]any{"verdict": sub.Verdict, "message": sub.Message, "flag_preview": sub.FlagPreview})
			if sub.Verdict == model.SubmissionAccepted {
				return string(payload), true, "flag 已提交并被赛事平台接受。"
			}
			return string(payload), false, ""
		}
	}

	return reg
}

func (r *Runner) intentDependencyError(in *model.Intent) error {
	if len(in.Requires) == 0 {
		return nil
	}
	caps, err := r.st.ListCapabilities(in.ProjectID, "", 200)
	if err != nil {
		return fmt.Errorf("读取能力失败: %w", err)
	}
	for _, req := range in.Requires {
		req = strings.TrimSpace(req)
		if req == "" {
			continue
		}
		var found *model.Capability
		for _, c := range caps {
			if strings.EqualFold(req, c.ID) || strings.EqualFold(req, c.Name) ||
				(len(c.Name) > 2 && strings.Contains(strings.ToLower(req), strings.ToLower(c.Name))) {
				found = c
				break
			}
		}
		if found == nil {
			return fmt.Errorf("依赖能力不存在：%s", req)
		}
		if !found.Active() {
			return fmt.Errorf("依赖能力 %s 已 %s", found.Name, found.EffectiveStatus())
		}
	}
	return nil
}

func parseToolExpiry(raw string) (*time.Time, error) {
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

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "ERROR: 序列化失败"
	}
	return string(b)
}

func normalizeSev(s string) string {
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

func sevName(s string) string {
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

func taskPortSet(task *model.Task) (map[int]bool, bool) {
	if task == nil {
		return nil, false
	}
	spec := strings.TrimSpace(task.Options.CustomPorts)
	if spec == "" {
		spec = strings.TrimSpace(task.Options.Ports)
	}
	low := strings.ToLower(spec)
	if spec == "" || low == "top" || low == "all" || low == "full" {
		return nil, false
	}
	ports, err := scan.ParsePorts(spec)
	if err != nil || len(ports) == 0 {
		return nil, false
	}
	set := make(map[int]bool, len(ports))
	for _, p := range ports {
		set[p] = true
	}
	return set, true
}

func portsText(set map[int]bool) string {
	vals := make([]int, 0, len(set))
	for p := range set {
		vals = append(vals, p)
	}
	sort.Ints(vals)
	parts := make([]string, 0, len(vals))
	for _, p := range vals {
		parts = append(parts, strconv.Itoa(p))
	}
	return strings.Join(parts, "/")
}

func urlPort(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return 0
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}
