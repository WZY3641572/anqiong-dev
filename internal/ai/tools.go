package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"anqiong/internal/competition"
	"anqiong/internal/model"
	"anqiong/internal/scan"
)

type toolHandler func(ctx context.Context, args json.RawMessage) (string, bool, string)

type toolExecution struct {
	result  string
	done    bool
	summary string
}

// flexStringMap accepts either a JSON object or a JSON-encoded string that
// contains an object. DeepSeek V4.1 Flash intermittently emits nested tool
// arguments such as form/headers as escaped JSON strings instead of objects;
// rejecting them with a generic "参数错误" used to discard otherwise valid
// login/CSRF POST attempts (run 82084 pace-12/18/24).
type flexStringMap map[string]string

func (m *flexStringMap) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || string(raw) == "null" {
		*m = nil
		return nil
	}
	if raw[0] == '"' {
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return err
		}
		raw = bytes.TrimSpace([]byte(encoded))
		if len(raw) == 0 {
			*m = nil
			return nil
		}
	}
	if raw[0] != '{' {
		return fmt.Errorf("must be a JSON object")
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return err
	}
	out := make(map[string]string, len(generic))
	for k, v := range generic {
		switch tv := v.(type) {
		case string:
			out[k] = tv
		case float64:
			out[k] = strconv.FormatFloat(tv, 'f', -1, 64)
		case bool:
			out[k] = strconv.FormatBool(tv)
		case nil:
			out[k] = ""
		default:
			b, _ := json.Marshal(tv)
			out[k] = string(b)
		}
	}
	*m = out
	return nil
}

type Registry struct {
	defs     []map[string]any
	handlers map[string]toolHandler

	// taskID binds brief persistence to the running task.
	taskID string
	// policy 是统一工具网关的策略门（v4.6.0）：任何工具在分发到 handler 之前
	// 先过这里。nil 表示不启用。
	policy func(name, args string) error

	httpMu    sync.Mutex
	httpCache map[string]httpCacheEntry
}

type httpCacheEntry struct {
	at     time.Time
	result string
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
	// v4.6.0 统一网关策略门：先于 handler 执行，不依赖单个工具自觉检查。
	if r.policy != nil {
		if err := r.policy(name, args); err != nil {
			return "ERROR: 策略拒绝: " + err.Error(), false, ""
		}
	}
	if err := ctx.Err(); err != nil {
		return "ERROR: 工具执行已取消或超时: " + err.Error(), false, ""
	}
	// Run the handler in a goroutine and also watch ctx. Some tools do network
	// I/O where a remote peer can hold a stream open; without this guard a
	// single handler that ignores cancellation can block the whole task well
	// past its hard deadline and occupy an autopilot slot forever.
	outCh := make(chan toolExecution, 1)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				outCh <- toolExecution{result: fmt.Sprintf("ERROR: 工具执行异常: %v", rec)}
			}
		}()
		res, d, s := handler(ctx, json.RawMessage(args))
		outCh <- toolExecution{result: res, done: d, summary: s}
	}()
	select {
	case out := <-outCh:
		return out.result, out.done, out.summary
	case <-ctx.Done():
		return "ERROR: 工具执行已取消或超时: " + ctx.Err().Error(), false, ""
	}
}

const httpCacheTTL = 20 * time.Second

func httpCacheKey(method, rawURL string, headers map[string]string) string {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(method)
	b.WriteString(" ")
	b.WriteString(rawURL)
	for _, k := range keys {
		b.WriteString("\n")
		b.WriteString(strings.ToLower(k))
		b.WriteString(":")
		b.WriteString(headers[k])
	}
	return b.String()
}

func (r *Registry) cachedHTTP(key string) (string, bool) {
	r.httpMu.Lock()
	defer r.httpMu.Unlock()
	entry, ok := r.httpCache[key]
	if !ok || time.Since(entry.at) > httpCacheTTL {
		return "", false
	}
	return entry.result, true
}

func (r *Registry) storeHTTP(key, result string) {
	r.httpMu.Lock()
	defer r.httpMu.Unlock()
	if len(r.httpCache) > 64 {
		for k := range r.httpCache {
			delete(r.httpCache, k)
			if len(r.httpCache) <= 48 {
				break
			}
		}
	}
	r.httpCache[key] = httpCacheEntry{at: time.Now(), result: result}
}

func (r *Registry) clearHTTPCache() {
	r.httpMu.Lock()
	r.httpCache = map[string]httpCacheEntry{}
	r.httpMu.Unlock()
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

func (r *Runner) tools(scope *scan.Scope, project *model.Project, task *model.Task, logf func(level, format string, args ...any), budget ...*taskBudgetCtl) *Registry {
	reg := &Registry{handlers: map[string]toolHandler{}, httpCache: map[string]httpCacheEntry{}, policy: toolGatewayPolicy}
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
		if it.Status == model.IntentRunning {
			return "意图已处于 running 状态（" + it.ID + "），无需重复开始；直接调用动作工具并传入该 intent_id 即可。", false, ""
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
		// v4.1: 先取本任务记录。整场赛事是一个 project，项目级汇总会混入其他题目的
		// 事实与凭据（实测单次返回 39KB，且诱导模型把 A 题口令套到 B 题）。
		state, err := r.st.GetResearch(project.ID, task.ID)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		scope := "task"
		if len(state.Facts) == 0 && len(state.Capabilities) == 0 && len(state.Intents) == 0 {
			state, err = r.st.GetResearch(project.ID, "")
			if err != nil {
				return "ERROR: " + err.Error(), false, ""
			}
			scope = "project"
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
		facts := make([]map[string]string, 0, len(state.Facts))
		for _, f := range state.Facts {
			facts = append(facts, map[string]string{"id": f.ID, "status": f.Status, "statement": clip(f.Statement, 220)})
		}
		caps := make([]map[string]string, 0, len(state.Capabilities))
		for _, c := range state.Capabilities {
			caps = append(caps, map[string]string{"id": c.ID, "status": c.Status, "name": clip(c.Name, 80), "kind": c.Kind, "entry": clip(c.Entry, 120)})
		}
		plans := make([]map[string]string, 0, len(state.Intents))
		for _, in := range state.Intents {
			plans = append(plans, map[string]string{"id": in.ID, "status": in.Status, "title": clip(in.Title, 100), "blocked_reason": clip(in.BlockedReason, 100)})
		}
		out := map[string]any{"scope": scope, "facts": facts, "capabilities": caps, "intents": plans,
			"counts": state.FactStatus, "intent_status": state.IntentStatus, "blocked_capabilities": state.Blocked,
			"blocked_intents": state.BlockedPlans}
		if scope == "project" {
			out["warning"] = "本任务暂无独立记录，以上为项目级汇总，可能来自其他目标；其中的口令/会话/路径不可直接套用到当前目标。"
		}
		return clip(toJSON(out), 9000), false, ""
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

	// v4.6.0：执行轨迹全文检索（对标 ARTEX「worker 可检索其他 worker 轨迹」）。
	// 没写成事实的报错、路径、响应片段也能按关键词找回，不必重复请求。
	reg.defs = append(reg.defs, toolDef("search_attempts", "定向回查当前任务及同题历史任务的工具调用与响应（跨 worker、跨版本重启、跨同题任务，最多回溯 1600 条）。支持按回执号精确回查（query 填 R33644，多个用逗号/斜杠分隔）；交接引用 R 号时优先按回执号取回原始证据。仅在确知要找某个具体报错/路径/参数时使用；每轮最多 1~2 次，同一关键词不要重复检索；禁止用猜测性关键词刷检索。",
		map[string]any{
			"query": map[string]any{"type": "string", "description": "具体关键词（不区分大小写，匹配工具名/参数/响应），或回执号如 R33644"},
			"limit": map[string]any{"type": "integer", "description": "最多返回条数，默认 6，最大 12"},
		}, []string{"query"}))
	reg.handlers["search_attempts"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if strings.TrimSpace(in.Query) == "" {
			return "ERROR: query 不能为空", false, ""
		}
		if in.Limit <= 0 {
			in.Limit = 6
		}
		if in.Limit > 12 {
			in.Limit = 12
		}
		searchTaskIDs := []string{task.ID}
		if task.Options.CompetitionID != "" && task.Options.ChallengeID != "" {
			if siblings, err := r.st.ListTasks(project.ID, 500); err == nil {
				for _, sib := range siblings {
					if sib == nil || sib.ID == task.ID {
						continue
					}
					if sib.Options.CompetitionID == task.Options.CompetitionID &&
						sib.Options.ChallengeID == task.Options.ChallengeID {
						searchTaskIDs = append(searchTaskIDs, sib.ID)
					}
				}
			}
		}
		hits, err := r.st.SearchAttemptsForTasks(searchTaskIDs, in.Query, in.Limit)
		if err != nil {
			return "ERROR: 检索失败: " + err.Error(), false, ""
		}
		if len(hits) == 0 {
			return "未找到匹配的历史尝试。", false, ""
		}
		type hit struct {
			Receipt string `json:"receipt"`
			Tool    string `json:"tool"`
			Args    string `json:"args"`
			Result  string `json:"result"`
			Status  string `json:"status"`
		}
		out := make([]hit, 0, len(hits))
		for _, a := range hits {
			out = append(out, hit{
				Receipt: fmt.Sprintf("R%d", a.ID), Tool: a.Tool,
				Args:   clipRunes(strings.ReplaceAll(a.Args, "\n", " "), 160),
				Result: clipRunes(strings.ReplaceAll(a.Result, "\n", " "), 400),
				Status: a.Status,
			})
		}
		return clip(toJSON(out), 3600), false, ""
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

	reg.defs = append(reg.defs, toolDef("read_competition_guide",
		"读取当前赛事的指南/准考证执行契约。返回 API 基址、并发上限、flag 格式、VPN 健康检查、地址生命周期和规则摘录；绝不会返回赛事 token。执行契约已注入上下文，只有需要核对完整规则时才调用，不要为了“先读一遍”额外发模型请求。",
		map[string]any{}, nil))
	reg.handlers["read_competition_guide"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		compID := strings.TrimSpace(task.Options.CompetitionID)
		if compID == "" {
			return "当前任务不是赛事任务，没有参赛指南。", false, ""
		}
		comp, err := r.st.GetCompetition(compID)
		if err != nil {
			return "读取赛事指南失败: " + err.Error(), false, ""
		}
		if strings.TrimSpace(comp.GuideText) == "" {
			return "赛事未配置指南；只按题面、目标和 flag 格式执行。", false, ""
		}
		raw := competition.RedactGuide(comp.GuideText)
		return competition.GuideContract(comp.GuideText) + "\n\n指南原文（token 已脱敏，仅供理解）：\n" + truncate(raw, 6000), false, ""
	}

	reg.defs = append(reg.defs, toolDef("http_request", "对授权范围内 URL 发起 HTTP 请求。支持全方法（GET/HEAD/OPTIONS/POST/PUT/PATCH/DELETE）、自定义头、原始 body、base64 body 与 multipart 文件上传；Cookie 由会话 jar 自动保持。101 协议升级只返回握手响应头，不读取持续升级流；需要 WebSocket/双工帧交互时用 http_raw。",
		map[string]any{
			"method":       map[string]any{"type": "string", "enum": []string{"GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE"}},
			"url":          map[string]any{"type": "string"},
			"headers":      map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
			"body":         map[string]any{"type": "string", "description": "请求 body，最大 64KB"},
			"body_base64":  map[string]any{"type": "string", "description": "二进制 body 的 base64；与 body 二选一"},
			"content_type": map[string]any{"type": "string", "description": "Content-Type，可留空"},
			"form":         map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "表单文本字段；默认 multipart，传统登录页请配 form_encoding=urlencoded"},
			"form_encoding": map[string]any{"type": "string", "enum": []string{"multipart", "urlencoded"},
				"description": "form 编码方式。HTML <form method=post> 默认是 application/x-www-form-urlencoded，必须选 urlencoded；只有上传文件或明确要求 multipart 时才用 multipart"},
			"files": map[string]any{"type": "array", "items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"field":          map[string]any{"type": "string"},
					"filename":       map[string]any{"type": "string"},
					"content_base64": map[string]any{"type": "string"},
				},
				"required": []string{"field", "filename", "content_base64"},
			}},
			"follow_redirects": map[string]any{"type": "boolean", "description": "默认 true；设为 false 可保存 3xx 原始响应"},
			"intent_id":        map[string]any{"type": "string", "description": "本任务已有 Planner 意图时必填；先 start_intent"},
		}, []string{"method", "url"}))
	reg.handlers["http_request"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Method       string        `json:"method"`
			URL          string        `json:"url"`
			Headers      flexStringMap `json:"headers"`
			Body         string        `json:"body"`
			BodyBase64   string        `json:"body_base64"`
			ContentType  string        `json:"content_type"`
			Form         flexStringMap `json:"form"`
			FormEncoding string        `json:"form_encoding"`
			Files        []struct {
				Field         string `json:"field"`
				Filename      string `json:"filename"`
				ContentBase64 string `json:"content_base64"`
			} `json:"files"`
			FollowRedirects *bool  `json:"follow_redirects"`
			IntentID        string `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误（" + err.Error() + "）；form/headers 必须传 JSON 对象，不要传字符串化 JSON；参数过长或模型截断时改用 http_raw 原始请求", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		method := strings.ToUpper(strings.TrimSpace(in.Method))
		switch method {
		case "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE":
		default:
			return "ERROR: 不允许的 HTTP 方法", false, ""
		}
		if err := scope.CheckURL(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		if err := portAllowed(in.URL); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		headers := map[string]string{}
		for k, v := range in.Headers {
			headers[k] = v
		}
		if strings.TrimSpace(in.ContentType) != "" {
			headers["Content-Type"] = in.ContentType
		}
		var body []byte
		// v4.1: 传统 HTML 表单只认 application/x-www-form-urlencoded。
		// 之前 form 永远走 multipart，服务端读不到 username/password，
		// 实测把一道正确口令的弱口令题打成失败。现在默认 urlencoded，
		// 仅当带文件或显式要求 multipart 时才用 multipart。
		lowCT := strings.ToLower(in.ContentType)
		useMultipart := len(in.Files) > 0 || strings.EqualFold(strings.TrimSpace(in.FormEncoding), "multipart") ||
			strings.Contains(lowCT, "multipart/form-data")
		if len(in.Form) > 0 && !useMultipart {
			vals := url.Values{}
			for k, v := range in.Form {
				vals.Set(k, v)
			}
			body = []byte(vals.Encode())
			headers["Content-Type"] = "application/x-www-form-urlencoded"
		} else if len(in.Form) > 0 || len(in.Files) > 0 {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			for k, v := range in.Form {
				_ = mw.WriteField(k, v)
			}
			for _, f := range in.Files {
				data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(f.ContentBase64))
				if err != nil {
					return "ERROR: 文件 base64 解码失败: " + err.Error(), false, ""
				}
				if len(data) > 1024*1024 {
					return "ERROR: 单个上传文件超过 1MB", false, ""
				}
				part, err := mw.CreateFormFile(f.Field, f.Filename)
				if err != nil {
					return "ERROR: multipart 构造失败: " + err.Error(), false, ""
				}
				_, _ = part.Write(data)
			}
			_ = mw.Close()
			body = buf.Bytes()
			headers["Content-Type"] = mw.FormDataContentType()
		} else if strings.TrimSpace(in.BodyBase64) != "" {
			var err error
			body, err = base64.StdEncoding.DecodeString(strings.TrimSpace(in.BodyBase64))
			if err != nil {
				return "ERROR: body_base64 解码失败: " + err.Error(), false, ""
			}
		} else if in.Body != "" {
			body = []byte(in.Body)
		}
		if len(body) > 64*1024 {
			return "ERROR: 请求 body 超过 64KB", false, ""
		}
		cacheKey := ""
		switch method {
		case "GET", "HEAD", "OPTIONS":
			if len(body) == 0 {
				cacheKey = httpCacheKey(method, in.URL, headers)
				if cached, ok := reg.cachedHTTP(cacheKey); ok {
					return "[CACHE HIT 20s] 相同请求在 20 秒内已完成，未重复访问目标。\n" + cached, false, ""
				}
			}
		default:
			// Login/state-changing requests invalidate the short-lived read
			// cache: a cached pre-login page must not be served after login.
			reg.clearHTTPCache()
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		follow := true
		if in.FollowRedirects != nil {
			follow = *in.FollowRedirects
		}
		var resp *scan.Response
		var err error
		if follow {
			resp, err = fetcher.Do(ctx, method, in.URL, headers, body, 512*1024)
		} else {
			resp, err = fetcher.DoNoRedirect(ctx, method, in.URL, headers, body, 512*1024)
		}
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		header := scan.HeaderBlock(resp.Headers)
		cookies := fetcher.Cookies(resp.URL)
		cookieText := ""
		if len(cookies) > 0 {
			var lines []string
			for _, c := range cookies {
				lines = append(lines, c.Name+"="+c.Value)
			}
			cookieText = "\n[cookie jar] " + strings.Join(lines, "; ")
		}
		bodyText := truncate(string(resp.Body), 12000)
		if resp.Status == http.StatusSwitchingProtocols {
			bodyText = "[101 Switching Protocols：已收到协议升级握手，框架关闭了持续升级流，不等待后续帧。需要 WebSocket/双工交互时请改用 http_raw 发送单次握手或帧并遵守超时；不要用 http_request 读取升级流。]\n" + bodyText
		}
		resultText := fmt.Sprintf("HTTP %d（%s）\n%s%s\n\n%s", resp.Status, resp.Duration.Round(time.Millisecond), header, cookieText, bodyText)
		if cacheKey != "" {
			reg.storeHTTP(cacheKey, resultText)
		}
		return resultText, false, ""
	}

	reg.defs = append(reg.defs, toolDef("http_raw",
		"重放一段原始 HTTP/1.1 请求报文（首行 + headers + body）。用于保留手工构造的分段、畸形 header、特殊编码。url 只提供 scheme/host；报文中的路径与 Host 会按原样发送。",
		map[string]any{
			"url":       map[string]any{"type": "string", "description": "目标基地址，例如 http://10.0.0.5"},
			"raw":       map[string]any{"type": "string", "description": "完整原始请求，例如 POST /login HTTP/1.1\\r\\nHost: ...\\r\\n\\r\\n..."},
			"intent_id": map[string]any{"type": "string", "description": "本任务已有 Planner 意图时必填"},
		}, []string{"url", "raw"}))
	reg.handlers["http_raw"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			URL      string `json:"url"`
			Raw      string `json:"raw"`
			IntentID string `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		_, target, _, _, err := parseRawRequest(in.URL, in.Raw)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if err := scope.CheckURL(target); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		if err := portAllowed(target); err != nil {
			return "ERROR: 越界拒绝: " + err.Error(), false, ""
		}
		raw := normalizeRawRequest(in.Raw)
		if host := rawHost(raw); host != "" {
			if err := scope.CheckHost(host); err != nil {
				return "ERROR: Host 越界拒绝: " + err.Error(), false, ""
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		resp, err := fetcher.DoRaw(ctx, target, raw, 512*1024)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		return fmt.Sprintf("HTTP %d（%s）\n%s\n\n%s", resp.Status, resp.Duration.Round(time.Millisecond), scan.HeaderBlock(resp.Headers), truncate(string(resp.Body), 12000)), false, ""
	}

	reg.defs = append(reg.defs, toolDef("cookie_jar", "查看当前任务 HTTP 会话中某个 URL 的 Cookie（不发送请求）。",
		map[string]any{"url": map[string]any{"type": "string"}}, []string{"url"}))
	reg.handlers["cookie_jar"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(args, &in)
		cookies := fetcher.Cookies(in.URL)
		if len(cookies) == 0 {
			return "（空）", false, ""
		}
		payload, _ := json.Marshal(cookies)
		return string(payload), false, ""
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

	if task.Options.CompetitionID != "" && task.Options.ChallengeID != "" && r.flags != nil && !submitDisabled() {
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
				if chNow, _ := r.st.GetChallenge(task.Options.ChallengeID); chNow != nil && chNow.FlagCount > 1 && chNow.AcceptedFlags < chNow.FlagCount {
					remain := chNow.FlagCount - chNow.AcceptedFlags
					if remain < 1 {
						remain = 1
					}
					return string(payload) + fmt.Sprintf("\n【多 flag 题尚未集齐】已提交 %d/%d，还剩 %d 个。不要停止，继续在同一目标寻找其余 flag。", chNow.AcceptedFlags, chNow.FlagCount, remain), false, ""
				}
				return string(payload), true, "flag 已提交并被赛事平台接受。"
			}
			return string(payload), false, ""
		}
	}

	r.registerExecTools(reg, scope, task, intentGate, logf)
	// Retrieval and local computation are the two capabilities that separate the
	// top of the leaderboard from the middle; both are stateless and safe to
	// expose on every task.
	r.registerKnowledge(reg)
	r.registerRedteamSkill(reg)
	r.registerCompute(reg)
	if len(budget) > 0 && budget[0] != nil {
		registerBudgetTool(reg, task, budget[0], logf)
	}
	return reg
}

func parseRawRequest(baseURL, raw string) (method, target string, headers map[string]string, body string, err error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", "", nil, "", fmt.Errorf("url 必须是 http(s)://host[:port] 形式")
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	headBody := strings.SplitN(raw, "\n\n", 2)
	lines := strings.Split(headBody[0], "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return "", "", nil, "", fmt.Errorf("原始请求为空")
	}
	first := strings.Fields(lines[0])
	if len(first) < 2 {
		return "", "", nil, "", fmt.Errorf("首行格式必须是 METHOD PATH HTTP/1.1")
	}
	method = strings.ToUpper(first[0])
	pathPart := first[1]
	switch method {
	case "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE":
	default:
		return "", "", nil, "", fmt.Errorf("不支持的 HTTP 方法 %s", method)
	}
	if strings.HasPrefix(pathPart, "http://") || strings.HasPrefix(pathPart, "https://") {
		target = pathPart
	} else {
		target = base.Scheme + "://" + base.Host + pathPart
	}
	headers = map[string]string{}
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.Index(line, ":")
		if idx <= 0 {
			return "", "", nil, "", fmt.Errorf("非法 header 行: %s", line)
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		switch strings.ToLower(k) {
		case "host", "content-length", "connection":
			// Let net/http frame the request; keeping stale values would
			// create a second, conflicting framing layer.
			continue
		}
		headers[k] = v
	}
	if len(headBody) == 2 {
		body = headBody[1]
	}
	return method, target, headers, body, nil
}

// normalizeRawRequest makes the header block CRLF-safe while preserving the
// body bytes exactly. Model JSON often contains LF-only headers; Go's
// http.ReadResponse expects a proper request line and headers.
func normalizeRawRequest(raw string) string {
	idx := strings.Index(raw, "\r\n\r\n")
	sep := "\r\n\r\n"
	if idx < 0 {
		idx = strings.Index(raw, "\n\n")
		sep = "\n\n"
	}
	if idx < 0 {
		head := strings.ReplaceAll(raw, "\r\n", "\n")
		head = strings.ReplaceAll(head, "\n", "\r\n")
		return head + "\r\n\r\n"
	}
	head := raw[:idx]
	body := raw[idx+len(sep):]
	head = strings.ReplaceAll(head, "\r\n", "\n")
	head = strings.ReplaceAll(head, "\n", "\r\n")
	return head + "\r\n\r\n" + body
}

// rawHost returns the Host header of a raw request; an empty value means
// "use the URL host". It deliberately does not rewrite the request.
func rawHost(raw string) string {
	idx := strings.Index(raw, "\r\n\r\n")
	if idx < 0 {
		idx = strings.Index(raw, "\n\n")
	}
	if idx >= 0 {
		raw = raw[:idx]
	}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(line[:idx]), "host") {
			return strings.TrimSpace(line[idx+1:])
		}
	}
	return ""
}

// intentDependencyError 检查意图依赖的能力是否仍然 active。旧意图里可能残留
// Planner 写进来的工具名（如 http_request），先经 cleanRequires 剔除再判定。
func (r *Runner) intentDependencyError(in *model.Intent) error {
	if len(cleanRequires(in.Requires)) == 0 {
		return nil
	}
	caps, err := r.st.ListCapabilities(in.ProjectID, "", 200)
	if err != nil {
		return fmt.Errorf("读取能力失败: %w", err)
	}
	for _, req := range cleanRequires(in.Requires) {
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

// clip 按字符（rune）截断，避免中文被字节切断；用于把工具返回值压到可控体积。
func clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
