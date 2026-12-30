package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"anqiong/internal/model"
)

// ErrModelUnavailable 表示所有启用模型端点均调用失败（配额耗尽、限流、上游
// 5xx/网络故障等）。调度层据此进入退避、保留容器，而不是假装任务已完成。
var ErrModelUnavailable = errors.New("模型服务暂不可用")

// ModelUnavailableMarker 写入任务 error 字段，供跨包（autopilot/API）判断
// 本次失败是基础设施故障而非解题失败。
const ModelUnavailableMarker = "model_unavailable"

// IsModelUnavailable 判断错误是否属于模型端点整体不可用。
func IsModelUnavailable(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, ErrModelUnavailable) || strings.Contains(strings.ToLower(err.Error()), ModelUnavailableMarker)
}

// APIError 保留上游状态码，供多模型失败切换判断是否值得换端点。
type APIError struct {
	Provider string
	Status   int
	Message  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s 返回 HTTP %d: %s", e.Provider, e.Status, e.Message)
}

func retryableModelError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status == 429 || apiErr.Status >= 500
	}
	// 网络错误、超时、响应解析失败都值得换下一个端点再试一次。
	return true
}

type ChatOptions struct {
	Messages    []ChatMessage
	Tools       []map[string]any
	ToolChoice  string
	Temperature float64
	MaxTokens   int
	Stream      bool
	OnDelta     func(string) error
	// Role selects a provider binding: planner / executor / summarizer.
	// Empty keeps the v3.0 "first enabled provider" behavior.
	Role string
}

type ChatResult struct {
	Message          ChatMessage
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

func (r *Runner) complete(ctx context.Context, p *model.ProviderSecret, opts ChatOptions) (*ChatResult, error) {
	if p == nil {
		return nil, fmt.Errorf("模型端点未配置")
	}
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = 4096
	}
	if opts.Temperature <= 0 {
		opts.Temperature = p.Temperature
	}
	var res *ChatResult
	var err error
	switch normalizeKind(p.Kind) {
	case "anthropic":
		res, err = r.anthropic(ctx, p, opts)
	case "gemini":
		res, err = r.gemini(ctx, p, opts)
	default:
		res, err = r.openAI(ctx, p, opts)
	}
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, fmt.Errorf("模型未返回结果")
	}
	// A reasoning model can burn the whole budget on hidden reasoning and
	// return an empty content with no tool calls. Surface a typed error so the
	// fallback layer can retry once with a larger budget instead of silently
	// persisting an empty analysis.
	if strings.TrimSpace(res.Message.Content) == "" && len(res.Message.ToolCalls) == 0 && res.CompletionTokens > 0 {
		return nil, fmt.Errorf("%w: 已消耗 %d 输出 tokens（可能被 max_tokens 截断；推理模型请提高输出上限）", ErrReasoningBudget, res.CompletionTokens)
	}
	return res, nil
}

// ErrReasoningBudget marks a response where the output budget was consumed by
// hidden reasoning and no visible content or tool call was produced.
var ErrReasoningBudget = errors.New("推理预算耗尽，模型未返回可见内容")

// retryBudget computes the enlarged output budget for a reasoning-model retry.
// It at least doubles the original budget and never drops below 4096, which is
// enough for glm-5.3-flash style models to finish reasoning and emit JSON.
// 2026-12-28 run 81241 实测 deepseek-v4.1-flash 在长程 Web 题上会连续吃满
// 16384 与 32768 隐藏推理预算；原 32768 上限让同一轮反复空转。本地网关已
// 验证接受 65536，提高到 65536 给推理+工具调用留出可见输出空间。
func retryBudget(current int) int {
	next := current * 2
	if next < 4096 {
		next = 4096
	}
	if next > 65536 {
		next = 65536
	}
	return next
}

// providerHTTPTimeout 是单次模型 HTTP 调用的总超时。抽成变量便于单测验证
// “主端点挂起超时后立即切换其它已启用端点”的故障转移路径。
var providerHTTPTimeout = 300 * time.Second

// providerTimeoutCooldown 是单个端点发生客户端单次调用超时后的优先降级窗口。
// 2026-12-30 run 83439 实测 18720 聚合路由会因上游豆包/raccoon 限流长时间等待，
// 单次请求挂到 300s 客户端超时后虽能切到 18700，但下一个任务请求仍会先撞同一个
// 挂起端点；在冷却期内把该端点排到健康端点之后，仍保留其兜底可用性，避免反复
// 消耗 5 分钟槽位。父上下文到期（软预算等）不是端点故障，不会触发冷却。
var providerTimeoutCooldown = 20 * time.Minute

// providerRetryDelays 控制同一端点在模型繁忙/瞬时故障时的本地重试退避。
// WorkBuddy 网关自身会对 429 重试两次（约 10s），但实测上游繁忙窗口偶尔持续
// 十几秒；直接判整题 model_unavailable 会让已跑半小时的任务白白重启。本地再
// 等 6s+15s+30s 通常即可跨过峰值；超过这个窗口才交给 autopilot 的队列级退避。
var providerRetryDelays = []time.Duration{6 * time.Second, 15 * time.Second, 30 * time.Second}

// providerOutageRetryDelays 用于连接被拒绝/EOF 等传输层中断。2026-12-28
// run 81241 实测 Docker Desktop 重启约 3 分 30 秒，本地网关 18720/18700 同时
// 短暂消失；原来的 51 秒窗口结束后任务被标 failed，已积累 39~104 轮的上下文
// 被迫重启。把传输层恢复窗口扩到 6+15+30+60+150=261 秒，先原地等网关回来，
// 超过窗口再交给 autopilot 队列退避；429/5xx 仍使用较短的 providerRetryDelays。
var providerOutageRetryDelays = []time.Duration{6 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second, 150 * time.Second}

// providerPoolRetryDelays 在所有端点都因瞬时故障失败后，对整个端点池做有界
// 冷却重试。2026-12-30 run 83212 实测 18720 返回“候选当前都在限流中”502，
// 同时 18700 因上游 raccoon 不支持 reasoning effort 返回 502；两端点各自
// 51 秒重试窗口耗尽后，pace-24 已积累 39 轮、118 万 tokens 的任务被标记
// model_unavailable 并重启。冷却 30/60 秒后重试整个端点池，通常可跨过网关
// 限流/候选切换峰值，避免丢弃长程上下文；期间任务 ctx 到期仍会立即退出。
var providerPoolRetryDelays = []time.Duration{30 * time.Second, 60 * time.Second}

// isTransportOutage 判断错误是否属于连接被拒绝、连接被断开或空响应等传输层
// 中断（典型场景是本地模型网关/Docker Desktop 重启），这类故障恢复通常慢于
// 限流峰值，值得使用更长的原地重试窗口。
func isTransportOutage(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, sig := range []string{
		"connection refused", "actively refused", "connectex",
		"no connection could be made", "use of closed network connection",
		"dial tcp", "connection reset", "econnreset", "broken pipe",
	} {
		if strings.Contains(msg, sig) {
			return true
		}
	}
	return false
}

// retryDelaysForError 为本次模型调用选择原地重试节奏：传输层中断用较长窗口，
// 其余繁忙/5xx 保持短窗口，避免限流场景无谓地等待数分钟。
func retryDelaysForError(err error) []time.Duration {
	if isTransportOutage(err) {
		return providerOutageRetryDelays
	}
	return providerRetryDelays
}

// waitProviderRetry 可在测试中替换为即时返回，避免拖慢单测。
var waitProviderRetry = func(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// isProviderParameterError 识别端点/模型能力不匹配的确定性错误。此类错误
// 原地重放只会得到同样的 4xx/5xx，应立即切换到其它端点而不是等 51 秒。
func isProviderParameterError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, sig := range []string{
		"unsupported_reasoning_effort", "does not support reasoning effort",
		"unsupported reasoning effort", "model_not_found", "unknown model",
		"invalid model", "context_length_exceeded",
	} {
		if strings.Contains(msg, sig) {
			return true
		}
	}
	return false
}

// shouldRetrySameProvider 区分“过一会儿可能恢复”的瞬时错误和“再试也没用”的
// 配额/鉴权错误。流式输出可能已经向调用方吐出半截文本，重试会重复，故跳过。
func shouldRetrySameProvider(err error, streaming bool) bool {
	if streaming || !retryableModelError(err) {
		return false
	}
	// 推理预算耗尽已在 retryReasoning 中把输出上限翻倍到 65536；若仍失败，
	// 用原提示词再做 6+15+30s 静默重放只会重复烧掉数万隐藏推理 tokens。
	// 交回上层循环，由它注入“直接给出工具调用”的纠偏并缩短上下文。
	if errors.Is(err, ErrReasoningBudget) {
		return false
	}
	if isProviderParameterError(err) {
		return false
	}
	msg := strings.ToLower(err.Error())
	// 先认明确的瞬时繁忙/网络信号：WorkBuddy 的 429 文案里带有
	// “并非账号额度问题”，不能因为出现过“额度”二字就误判成配额耗尽。
	// 网关偶尔用 HTTP 502 + code=QUOTA_EXCEEDED 表示“所有账号均受限，请稍后再试”：
	// 这是网关账户池临时受限，不是当前端点配额永久耗尽，应允许本地退避重试。
	for _, transient := range []string{"model busy", "请求量饱和", "模型繁忙", "rate_limit", "too many requests", "transport error", "econnreset", "connection reset", "timeout", "temporarily unavailable", "所有账号均受限", "账号均受限", "all accounts are restricted", "all accounts restricted", "请稍后再试", "稍后重试", "候选当前都在限流", "最近解禁", "限流中"} {
		if strings.Contains(msg, transient) {
			return true
		}
	}
	for _, terminal := range []string{"quota", "配额", "余额不足", "额度不足", "insufficient", "unauthorized", "invalid token"} {
		if strings.Contains(msg, terminal) {
			return false
		}
	}
	return true
}

func reasoningBudgetKey(p *model.ProviderSecret, role string) string {
	id, modelName := "", ""
	if p != nil {
		id = strings.TrimSpace(p.ID)
		modelName = strings.TrimSpace(p.Model)
		if id == "" {
			id = strings.TrimSpace(p.BaseURL) + "|" + modelName
		}
	}
	return strings.ToLower(strings.TrimSpace(role)) + "|" + id + "|" + modelName
}

func (r *Runner) reasoningBudgetFloor(key string) int {
	r.reasoningMu.Lock()
	defer r.reasoningMu.Unlock()
	return r.reasoningFloor[key]
}

func (r *Runner) rememberReasoningBudget(key string, budget int) {
	if budget <= 0 {
		return
	}
	r.reasoningMu.Lock()
	defer r.reasoningMu.Unlock()
	if r.reasoningFloor == nil {
		r.reasoningFloor = map[string]int{}
	}
	if budget > r.reasoningFloor[key] {
		r.reasoningFloor[key] = budget
	}
}

// completeWithFallback 按启用顺序尝试模型端点。429/5xx/网络错误先在同一端点
// 做短暂退避重试，仍失败才切到下一个；鉴权/参数错误也继续尝试，避免某个坏端点
// 拖死整个任务。
func (r *Runner) completeWithFallback(ctx context.Context, opts ChatOptions, logf func(level, format string, args ...any)) (*ChatResult, error) {
	providers, err := r.st.EnabledProviders()
	if err != nil || len(providers) == 0 {
		return nil, fmt.Errorf("%w [%s]: 未配置可用模型，请在「设置 → 模型」添加 OpenAI 兼容端点", ErrModelUnavailable, ModelUnavailableMarker)
	}
	providers = r.filterRoleProviders(providers, opts.Role)
	providers = r.rankProvidersByTimeoutCooldown(providers)
	retryReasoning := func(p *model.ProviderSecret, baseOpts ChatOptions, budgetKey string, res *ChatResult, err error) (*ChatResult, error) {
		// 推理模型（如 glm-5.3-flash / deepseek-v4.1-flash）会先用隐藏 reasoning
		// 消耗预算，小预算下 content 为空。自动用翻倍预算重试同一端点，最多两次
		// （16384 → 32768 → 65536）。2026-12-28 run 81241 实测 32768 仍可能被
		// 推理吃满，因此上限提高到 65536，并与网关实测支持的 max_tokens 对齐。
		budget := baseOpts.MaxTokens
		for attempt := 0; errors.Is(err, ErrReasoningBudget) && attempt < 2; attempt++ {
			next := retryBudget(budget)
			if next <= budget {
				break
			}
			budget = next
			retryOpts := baseOpts
			retryOpts.MaxTokens = budget
			if logf != nil {
				logf("warn", "端点 %s 推理预算耗尽，用 %d tokens 重试（%d/2）", p.Name, retryOpts.MaxTokens, attempt+1)
			}
			res, err = r.complete(ctx, p, retryOpts)
		}
		if err == nil && budget > baseOpts.MaxTokens {
			// 只在翻倍后的预算确实成功时抬高下限；后续同一端点/角色直接
			// 从成功预算起步，避免每轮先白烧一次隐藏推理。
			r.rememberReasoningBudget(budgetKey, budget)
		}
		return res, err
	}
	var lastErr error
	for poolAttempt := 0; ; poolAttempt++ {
		var failures []string
		allReasoningBudget := true
		poolRetryable := false
		for i, p := range providers {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if i > 0 && logf != nil {
				logf("warn", "模型切换到备用端点 %s（%s）", p.Name, p.Model)
			}
			budgetKey := reasoningBudgetKey(p, opts.Role)
			callOpts := opts
			if floor := r.reasoningBudgetFloor(budgetKey); floor > callOpts.MaxTokens {
				callOpts.MaxTokens = floor
			}
			res, err := r.complete(ctx, p, callOpts)
			res, err = retryReasoning(p, callOpts, budgetKey, res, err)
			delays := retryDelaysForError(err)
			for attempt, delay := range delays {
				if err == nil || !shouldRetrySameProvider(err, callOpts.Stream) {
					break
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if logf != nil {
					logf("warn", "端点 %s 瞬时不可用，%s 后本地重试（%d/%d）：%v", p.Name, delay, attempt+1, len(delays), err)
				}
				if waitErr := waitProviderRetry(ctx, delay); waitErr != nil {
					return nil, waitErr
				}
				res, err = r.complete(ctx, p, callOpts)
				res, err = retryReasoning(p, callOpts, budgetKey, res, err)
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil && isProviderClientTimeout(err, ctx) {
				r.rememberProviderTimeout(p)
				if logf != nil {
					logf("warn", "端点 %s 单次调用超时，%s 内优先使用其他端点：%v", p.Name, providerTimeoutCooldown, err)
				}
			}
			if err == nil {
				if i > 0 && logf != nil {
					logf("ai", "备用端点 %s 调用成功", p.Name)
				}
				return res, nil
			}
			lastErr = err
			if !errors.Is(err, ErrReasoningBudget) {
				allReasoningBudget = false
			}
			failures = append(failures, fmt.Sprintf("%s: %v", p.Name, err))
			// 仅 HTTP 5xx/429 等非传输层瞬时错误进入端点池冷却重试；纯传输层
			// 中断已由 providerOutageRetryDelays 的 261 秒原地窗口覆盖，避免叠加
			// 等待过久。参数/模型能力错误不算瞬时，但仍允许其它端点先试一遍。
			if shouldRetrySameProvider(err, false) && !isTransportOutage(err) {
				poolRetryable = true
			}
			if !retryableModelError(err) {
				if logf != nil {
					logf("warn", "端点 %s 返回不可重试错误，继续尝试其他端点：%v", p.Name, err)
				}
			}
		}
		// 所有端点都只是把输出预算烧在隐藏推理上，并不代表网关不可用。不要把
		// ErrReasoningBudget 包装成 ErrModelUnavailable，否则上层会保留容器并
		// 让 autopilot 重启整题；直接返回，让解题循环注入简短纠偏后重试该轮。
		if allReasoningBudget && lastErr != nil {
			return nil, lastErr
		}
		if poolRetryable && poolAttempt < len(providerPoolRetryDelays) {
			delay := providerPoolRetryDelays[poolAttempt]
			if logf != nil {
				logf("warn", "所有模型端点均瞬时不可用，%s 后整体重试端点池（%d/%d）", delay, poolAttempt+1, len(providerPoolRetryDelays))
			}
			if waitErr := waitProviderRetry(ctx, delay); waitErr != nil {
				return nil, waitErr
			}
			continue
		}
		return nil, fmt.Errorf("%w [%s]：所有模型端点均失败：%s", ErrModelUnavailable, ModelUnavailableMarker, strings.Join(failures, " | "))
	}
}

func providerCooldownKey(p *model.ProviderSecret) string {
	if p == nil {
		return ""
	}
	if id := strings.TrimSpace(p.ID); id != "" {
		return strings.ToLower(id)
	}
	return strings.ToLower(strings.TrimSpace(p.BaseURL) + "|" + strings.TrimSpace(p.Model))
}

// isProviderClientTimeout 只识别单次 HTTP 客户端自身超时；如果父 ctx 已经到期
// （任务取消、软预算/硬超时），错误属于任务生命周期而非端点故障，不能冷却端点。
func isProviderClientTimeout(err error, ctx context.Context) bool {
	if err == nil || ctx == nil || ctx.Err() != nil {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "client.timeout exceeded")
}

func (r *Runner) rememberProviderTimeout(p *model.ProviderSecret) {
	key := providerCooldownKey(p)
	if key == "" {
		return
	}
	r.providerHealthMu.Lock()
	defer r.providerHealthMu.Unlock()
	if r.providerCooldown == nil {
		r.providerCooldown = map[string]time.Time{}
	}
	r.providerCooldown[key] = time.Now().Add(providerTimeoutCooldown)
}

func (r *Runner) providerCoolingDown(p *model.ProviderSecret, now time.Time) bool {
	key := providerCooldownKey(p)
	if key == "" {
		return false
	}
	r.providerHealthMu.Lock()
	defer r.providerHealthMu.Unlock()
	until, ok := r.providerCooldown[key]
	if !ok {
		return false
	}
	if !now.Before(until) {
		delete(r.providerCooldown, key)
		return false
	}
	return true
}

// rankProvidersByTimeoutCooldown 将冷却中的端点稳定地排到健康端点之后；如果所有
// 端点都在冷却，则保持原顺序照常尝试，绝不让冷却机制造成无端点可用。
func (r *Runner) rankProvidersByTimeoutCooldown(providers []*model.ProviderSecret) []*model.ProviderSecret {
	if len(providers) < 2 {
		return providers
	}
	now := time.Now()
	healthy := make([]*model.ProviderSecret, 0, len(providers))
	cooling := make([]*model.ProviderSecret, 0, len(providers))
	for _, p := range providers {
		if r.providerCoolingDown(p, now) {
			cooling = append(cooling, p)
		} else {
			healthy = append(healthy, p)
		}
	}
	if len(cooling) == 0 || len(healthy) == 0 {
		return providers
	}
	return append(healthy, cooling...)
}

func (r *Runner) filterRoleProviders(providers []*model.ProviderSecret, role string) []*model.ProviderSecret {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" || r.st == nil {
		return providers
	}
	binding := strings.TrimSpace(r.st.GetSetting("ai.role." + role))
	if binding == "" {
		binding = strings.TrimSpace(r.st.GetSetting("ai.role." + role + "_provider"))
	}
	if binding == "" {
		return providers
	}
	matches := func(p *model.ProviderSecret) bool {
		return p.ID == binding || strings.EqualFold(p.Name, binding) || strings.EqualFold(p.Model, binding)
	}
	ordered := make([]*model.ProviderSecret, 0, len(providers))
	matched := false
	// 角色绑定表示首选端点，而不是唯一端点：2026-12-30 run 83212 中 18720
	// 单次请求挂起 300s 超时后，只返回绑定端点会让 18700 这个已启用备用端点
	// 完全失效，整题被误判 model_unavailable 重启并丢失在途上下文。保留已
	// 启用的其它端点排在后面，正常时仍只走绑定端点，故障时可立即切换。
	for _, p := range providers {
		if matches(p) {
			ordered = append(ordered, p)
			matched = true
		}
	}
	if matched {
		for _, p := range providers {
			if !matches(p) {
				ordered = append(ordered, p)
			}
		}
		return ordered
	}
	// A stale binding must not silently make the whole task unrunnable; fall
	// back to the configured pool but make the reason visible in logs.
	return providers
}

func normalizeKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "anthropic", "claude":
		return "anthropic"
	case "gemini", "google":
		return "gemini"
	default:
		return "openai"
	}
}

func openAIEndpoint(base string) string {
	b := strings.TrimSuffix(strings.TrimSpace(base), "/")
	if b == "" {
		return ""
	}
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	if strings.HasSuffix(b, "/v1") || strings.HasSuffix(b, "/v3") || strings.HasSuffix(b, "/v4") ||
		strings.HasSuffix(b, "/compatible-mode/v1") || strings.HasSuffix(b, "/openai/v1") {
		return b + "/chat/completions"
	}
	return b + "/v1/chat/completions"
}

func (r *Runner) openAI(ctx context.Context, p *model.ProviderSecret, opts ChatOptions) (*ChatResult, error) {
	req := chatRequest{
		Model: p.Model, Messages: opts.Messages, Tools: opts.Tools, ToolChoice: opts.ToolChoice,
		Temperature: opts.Temperature, MaxTokens: opts.MaxTokens, Stream: opts.Stream && opts.OnDelta != nil,
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	endpoint := openAIEndpoint(p.BaseURL)
	if endpoint == "" {
		return nil, fmt.Errorf("模型 Base URL 未配置")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", "Anqiong/2.1")
	if p.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := (&http.Client{Timeout: providerHTTPTimeout}).Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		return nil, &APIError{Provider: p.Name, Status: resp.StatusCode, Message: truncate(string(data), 500)}
	}
	if req.Stream {
		return parseOpenAIStream(resp.Body, opts.OnDelta)
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	var out chatResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("模型响应解析失败: %w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, fmt.Errorf("模型错误: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("模型未返回内容")
	}
	return &ChatResult{
		Message:          out.Choices[0].Message,
		PromptTokens:     out.Usage.PromptTokens,
		CompletionTokens: out.Usage.CompletionTokens,
		TotalTokens:      out.Usage.TotalTokens,
	}, nil
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseOpenAIStream(body io.Reader, onDelta func(string) error) (*ChatResult, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	var content strings.Builder
	tools := map[int]*ToolCall{}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			if data == "[DONE]" {
				break
			}
			continue
		}
		var chunk openAIStreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return nil, fmt.Errorf("模型错误: %s", chunk.Error.Message)
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				content.WriteString(choice.Delta.Content)
				if onDelta != nil {
					if err := onDelta(choice.Delta.Content); err != nil {
						return nil, err
					}
				}
			}
			for _, tc := range choice.Delta.ToolCalls {
				cur := tools[tc.Index]
				if cur == nil {
					cur = &ToolCall{Type: "function"}
					tools[tc.Index] = cur
				}
				if tc.ID != "" {
					cur.ID = tc.ID
				}
				if tc.Type != "" {
					cur.Type = tc.Type
				}
				if tc.Function.Name != "" {
					cur.Function.Name += tc.Function.Name
				}
				if tc.Function.Arguments != "" {
					cur.Function.Arguments += tc.Function.Arguments
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	result := &ChatResult{Message: ChatMessage{Role: "assistant", Content: content.String()}}
	indexes := make([]int, 0, len(tools))
	for idx := range tools {
		indexes = append(indexes, idx)
	}
	sort.Ints(indexes)
	for _, idx := range indexes {
		result.Message.ToolCalls = append(result.Message.ToolCalls, *tools[idx])
	}
	return result, nil
}

type anthropicRequest struct {
	Model       string           `json:"model"`
	MaxTokens   int              `json:"max_tokens"`
	System      string           `json:"system,omitempty"`
	Messages    []map[string]any `json:"messages"`
	Tools       []map[string]any `json:"tools,omitempty"`
	Temperature float64          `json:"temperature,omitempty"`
}

type anthropicResponse struct {
	Content []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
	StopReason string `json:"stop_reason"`
	Error      *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func anthropicEndpoint(base string) string {
	b := strings.TrimSuffix(strings.TrimSpace(base), "/")
	if b == "" {
		return ""
	}
	if strings.HasSuffix(b, "/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

func (r *Runner) anthropic(ctx context.Context, p *model.ProviderSecret, opts ChatOptions) (*ChatResult, error) {
	if p.APIKey == "" {
		return nil, fmt.Errorf("Anthropic 端点需要 API Key")
	}
	system, messages := anthropicMessages(opts.Messages)
	req := anthropicRequest{
		Model: p.Model, MaxTokens: opts.MaxTokens, System: system, Messages: messages,
		Tools: anthropicTools(opts.Tools), Temperature: opts.Temperature,
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	endpoint := anthropicEndpoint(p.BaseURL)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("User-Agent", "Anqiong/2.1")
	resp, err := (&http.Client{Timeout: providerHTTPTimeout}).Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{Provider: p.Name, Status: resp.StatusCode, Message: truncate(string(data), 500)}
	}
	var out anthropicResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("Anthropic 响应解析失败: %w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, fmt.Errorf("Anthropic 错误: %s", out.Error.Message)
	}
	msg := ChatMessage{Role: "assistant"}
	var text strings.Builder
	for i, block := range out.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			id := block.ID
			if id == "" {
				id = fmt.Sprintf("toolu_%d", i)
			}
			input := "{}"
			if len(block.Input) > 0 {
				input = string(block.Input)
			}
			var call ToolCall
			call.ID = id
			call.Type = "function"
			call.Function.Name = block.Name
			call.Function.Arguments = input
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
	}
	msg.Content = text.String()
	if opts.OnDelta != nil && msg.Content != "" {
		if err := opts.OnDelta(msg.Content); err != nil {
			return nil, err
		}
	}
	return &ChatResult{Message: msg}, nil
}

func anthropicMessages(messages []ChatMessage) (string, []map[string]any) {
	var system []string
	out := []map[string]any{}
	appendMessage := func(role string, content any) {
		if len(out) > 0 && out[len(out)-1]["role"] == role {
			if prev, ok := out[len(out)-1]["content"].(string); ok {
				if next, ok := content.(string); ok && next != "" {
					out[len(out)-1]["content"] = prev + "\n\n" + next
					return
				}
			}
			if prevBlocks, ok := out[len(out)-1]["content"].([]map[string]any); ok {
				if nextBlocks, ok := content.([]map[string]any); ok {
					out[len(out)-1]["content"] = append(prevBlocks, nextBlocks...)
					return
				}
			}
		}
		out = append(out, map[string]any{"role": role, "content": content})
	}
	for _, msg := range messages {
		switch msg.Role {
		case "system":
			if strings.TrimSpace(msg.Content) != "" {
				system = append(system, msg.Content)
			}
		case "assistant":
			blocks := []map[string]any{}
			if strings.TrimSpace(msg.Content) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
			}
			for _, call := range msg.ToolCalls {
				var input any = map[string]any{}
				if strings.TrimSpace(call.Function.Arguments) != "" {
					if err := json.Unmarshal([]byte(call.Function.Arguments), &input); err != nil {
						input = map[string]any{"raw": call.Function.Arguments}
					}
				}
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Function.Name, "input": input})
			}
			if len(blocks) > 0 {
				appendMessage("assistant", blocks)
			}
		case "tool":
			block := []map[string]any{{"type": "tool_result", "tool_use_id": msg.ToolCallID, "content": msg.Content}}
			appendMessage("user", block)
		default:
			if msg.Content != "" {
				appendMessage("user", msg.Content)
			}
		}
	}
	return strings.Join(system, "\n\n"), out
}

func anthropicTools(tools []map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, tool := range tools {
		fn, ok := tool["function"].(map[string]any)
		if !ok {
			continue
		}
		def := map[string]any{"name": fn["name"], "description": fn["description"]}
		if params, ok := fn["parameters"]; ok {
			def["input_schema"] = params
		} else {
			def["input_schema"] = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, def)
	}
	return out
}

type geminiRequest struct {
	SystemInstruction *geminiContent   `json:"systemInstruction,omitempty"`
	Contents          []geminiContent  `json:"contents"`
	Tools             []map[string]any `json:"tools,omitempty"`
	GenerationConfig  map[string]any   `json:"generationConfig,omitempty"`
}

type geminiContent struct {
	Role  string           `json:"role,omitempty"`
	Parts []map[string]any `json:"parts"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text         string `json:"text"`
				FunctionCall *struct {
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func geminiEndpoint(base, modelName string) string {
	b := strings.TrimSuffix(strings.TrimSpace(base), "/")
	modelName = strings.TrimPrefix(strings.TrimSpace(modelName), "models/")
	if strings.HasSuffix(b, ":generateContent") {
		return b
	}
	if strings.HasSuffix(b, "/v1beta") || strings.HasSuffix(b, "/v1") {
		return b + "/models/" + url.PathEscape(modelName) + ":generateContent"
	}
	return b + "/v1beta/models/" + url.PathEscape(modelName) + ":generateContent"
}

func (r *Runner) gemini(ctx context.Context, p *model.ProviderSecret, opts ChatOptions) (*ChatResult, error) {
	if p.APIKey == "" {
		return nil, fmt.Errorf("Gemini 端点需要 API Key")
	}
	system, contents := geminiMessages(opts.Messages)
	req := geminiRequest{
		Contents: contents,
		Tools:    geminiTools(opts.Tools),
		GenerationConfig: map[string]any{
			"temperature":     opts.Temperature,
			"maxOutputTokens": opts.MaxTokens,
		},
	}
	if system != "" {
		req.SystemInstruction = &geminiContent{Role: "system", Parts: []map[string]any{{"text": system}}}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	endpoint := geminiEndpoint(p.BaseURL, p.Model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", p.APIKey)
	httpReq.Header.Set("User-Agent", "Anqiong/2.1")
	resp, err := (&http.Client{Timeout: providerHTTPTimeout}).Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{Provider: p.Name, Status: resp.StatusCode, Message: truncate(string(data), 500)}
	}
	var out geminiResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("Gemini 响应解析失败: %w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, fmt.Errorf("Gemini 错误: %s", out.Error.Message)
	}
	if len(out.Candidates) == 0 {
		return nil, fmt.Errorf("Gemini 未返回内容")
	}
	msg := ChatMessage{Role: "assistant"}
	var text strings.Builder
	var index int
	for _, part := range out.Candidates[0].Content.Parts {
		if part.Text != "" {
			text.WriteString(part.Text)
		}
		if part.FunctionCall != nil {
			index++
			args := "{}"
			if len(part.FunctionCall.Args) > 0 {
				args = string(part.FunctionCall.Args)
			}
			var call ToolCall
			call.ID = fmt.Sprintf("call_%d", index)
			call.Type = "function"
			call.Function.Name = part.FunctionCall.Name
			call.Function.Arguments = args
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
	}
	msg.Content = text.String()
	if opts.OnDelta != nil && msg.Content != "" {
		if err := opts.OnDelta(msg.Content); err != nil {
			return nil, err
		}
	}
	return &ChatResult{Message: msg}, nil
}

func geminiMessages(messages []ChatMessage) (string, []geminiContent) {
	var system []string
	out := []geminiContent{}
	appendContent := func(role string, parts ...map[string]any) {
		if len(out) > 0 && out[len(out)-1].Role == role {
			out[len(out)-1].Parts = append(out[len(out)-1].Parts, parts...)
			return
		}
		out = append(out, geminiContent{Role: role, Parts: parts})
	}
	for _, msg := range messages {
		switch msg.Role {
		case "system":
			if strings.TrimSpace(msg.Content) != "" {
				system = append(system, msg.Content)
			}
		case "assistant":
			if strings.TrimSpace(msg.Content) != "" {
				appendContent("model", map[string]any{"text": msg.Content})
			}
			for _, call := range msg.ToolCalls {
				var args any = map[string]any{}
				if strings.TrimSpace(call.Function.Arguments) != "" {
					if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
						args = map[string]any{"raw": call.Function.Arguments}
					}
				}
				appendContent("model", map[string]any{"functionCall": map[string]any{"name": call.Function.Name, "args": args}})
			}
		case "tool":
			name := msg.Name
			if name == "" {
				name = "tool"
			}
			appendContent("user", map[string]any{"functionResponse": map[string]any{
				"name": name, "response": map[string]any{"content": msg.Content},
			}})
		default:
			if msg.Content != "" {
				appendContent("user", map[string]any{"text": msg.Content})
			}
		}
	}
	return strings.Join(system, "\n\n"), out
}

func geminiTools(tools []map[string]any) []map[string]any {
	if len(tools) == 0 {
		return nil
	}
	decls := []map[string]any{}
	for _, tool := range tools {
		fn, ok := tool["function"].(map[string]any)
		if !ok {
			continue
		}
		decl := map[string]any{"name": fn["name"], "description": fn["description"]}
		if params, ok := fn["parameters"]; ok {
			decl["parameters"] = cleanGeminiSchema(params)
		}
		decls = append(decls, decl)
	}
	return []map[string]any{{"functionDeclarations": decls}}
}

func cleanGeminiSchema(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			if k == "additionalProperties" {
				continue
			}
			out[k] = cleanGeminiSchema(val)
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, val := range x {
			out = append(out, cleanGeminiSchema(val))
		}
		return out
	default:
		return v
	}
}
