package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"anqiong/internal/model"
)

// taskBudgetCtl 管理单个赛事任务的动态预算状态（v4.9.0）。
// 与旧的硬预算不同：软 token/请求线只触发一次“思考提醒”，由 Agent 自己判断
// 是否调用 request_budget 向赛事池申请追加；真正的时间上限仍受平台单题 60
// 分钟限制，但允许在接近解出时通过工具临时延长。
type taskBudgetCtl struct {
	mu               sync.Mutex
	baseTime         time.Duration
	maxTime          time.Duration
	granted          time.Duration
	pending          time.Duration
	softTokens       int
	softRequests     int
	softTokensScale  float64
	softReqScale     float64
	nextTokenNudge   int
	nextRequestNudge int
	lastTimePct      int
	extensions       int
	maxExtraPerCall  time.Duration
	poolTotal        int64
	poolRemaining    int64
	unlimited        bool
	scheduleSlice    time.Duration
}

func newTaskBudgetCtl(task *model.Task) *taskBudgetCtl {
	if task == nil {
		return &taskBudgetCtl{softTokensScale: 1, softReqScale: 1}
	}
	opts := task.Options
	b := &taskBudgetCtl{
		baseTime:        time.Duration(opts.TimeBudgetSeconds) * time.Second,
		maxTime:         time.Duration(opts.MaxTimeBudgetSeconds) * time.Second,
		softTokens:      opts.SoftTokenBudget,
		softRequests:    opts.SoftRequestBudget,
		softTokensScale: 1,
		softReqScale:    1,
		maxExtraPerCall: 30 * time.Minute,
		poolTotal:       opts.BudgetPoolTotal,
		poolRemaining:   opts.BudgetPoolRemaining,
		unlimited:       opts.UnlimitedBudget,
		scheduleSlice:   time.Duration(opts.ScheduleSliceSeconds) * time.Second,
	}
	if b.maxTime < b.baseTime {
		b.maxTime = b.baseTime
	}
	if b.softTokens > 0 {
		b.nextTokenNudge = int(float64(b.softTokens) * 0.8)
		if b.nextTokenNudge < 1 {
			b.nextTokenNudge = 1
		}
	}
	if b.softRequests > 0 {
		b.nextRequestNudge = int(float64(b.softRequests) * 0.8)
		if b.nextRequestNudge < 1 {
			b.nextRequestNudge = 1
		}
	}
	return b
}

// effectiveAITimeBudget 把公平轮转的软预算对齐到引擎外层 context 的硬 deadline。
// v4.12.2 的收尾缓冲是从 AI 主循环开始计时，但端口扫描、Planner 等启动耗时也
// 消耗外层任务超时；实测 pace-25 启动耗时 122 秒吃光了 120 秒缓冲，软预算比硬
// deadline 晚 2 秒，仍被 context deadline exceeded 截断。这里以“外层剩余时间 -
// 轮转收尾缓冲”为上限，让 AI 无论启动耗时多少都在硬 deadline 前进入优雅收尾。
func effectiveAITimeBudget(ctx context.Context, opts model.TaskOptions) time.Duration {
	budget := time.Duration(opts.TimeBudgetSeconds) * time.Second
	if opts.ScheduleSliceSeconds <= 0 || opts.TimeBudgetSeconds <= 0 {
		return budget
	}
	slice := time.Duration(opts.ScheduleSliceSeconds) * time.Second
	reserve := slice - budget
	if reserve <= 0 {
		return budget
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return budget
	}
	remaining := time.Until(deadline) - reserve
	if remaining <= 0 {
		// 正向的小值确保主循环首轮即命中软预算停止分支；若返回 0，
		// 主循环会把 0 当成“未设置时间预算”继续发起模型请求。
		return time.Nanosecond
	}
	if remaining < budget {
		return remaining
	}
	return budget
}

func (b *taskBudgetCtl) softTokenTarget() int {
	if b == nil || b.softTokens <= 0 {
		return 0
	}
	return int(float64(b.softTokens) * b.softTokensScale)
}

func (b *taskBudgetCtl) softRequestTarget() int {
	if b == nil || b.softRequests <= 0 {
		return 0
	}
	return int(float64(b.softRequests) * b.softReqScale)
}

// promptBlock 是启动时注入 system 的动态预算说明，让 Agent 从第一轮就知道
// 软预算不是硬停线，并掌握主动申请追加的工具。
func (b *taskBudgetCtl) promptBlock() string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.unlimited {
		if b.scheduleSlice > 0 {
			return fmt.Sprintf("【不限额度·公平轮转时段】\n"+
				"- 本题不设 Token、模型请求次数硬上限，整题可在赛事剩余时间内续跑；本时段只是 3 个容器槽位之间的公平轮转，约 %s 后保存交接、释放槽位给其他题目，之后自动续跑。\n"+
				"- 请把本时段用于最高收益链路：快速信息收集→基于证据的漏洞假设→单次最小验证→利用→取 flag并立即提交。优先一条命令批量确认，避免大范围扫描、逐字符盲爆和无证据重复请求。\n"+
				"- 时段 75%%/90%%/95%% 会提醒收束：先用 update_brief 固化已确认事实、已排除死路和下一步，再提交所有已验证候选；交接会被下一时段直接继承，不要从头重做。\n", formatBudgetDuration(b.scheduleSlice))
		}
		msg := "【渗透测试不限额度模式】\n- 本题不设 Token、模型请求次数与单题时长硬上限，只受赛事剩余总时长约束；无需调用 request_budget。\n"
		if b.maxTime > 0 {
			msg += fmt.Sprintf("- 本任务启动时距赛事时间线约 %s（已预留提交/收尾缓冲）。请按剩余时间安排节奏：临近截止时优先完成当前已验证利用链并立即提交 flag，避免开启未经验证的长链路。\n", formatBudgetDuration(b.maxTime))
		}
		msg += "- 请依据实时证据持续推进、验证并提交 flag；出现连续无新证据时主动更换攻击面，禁止机械重复请求。"
		return msg
	}
	if b.softTokens <= 0 && b.maxTime <= b.baseTime && !b.unlimited {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("【动态预算（思考后自主调度，不是硬停）】\n")
	if b.poolTotal > 0 {
		sb.WriteString(fmt.Sprintf("- 本场总预算池：参考公开榜单前 10 Token 均值，共 %d tokens；本任务启动时剩余池约 %d tokens。\n", b.poolTotal, b.poolRemaining))
	}
	if b.softTokens > 0 {
		sb.WriteString(fmt.Sprintf("- 本题软预算参考：约 %d tokens / %d 次模型请求。这是提醒线，不是停止线；系统不会在软线处掐断你。\n", b.softTokenTarget(), b.softRequestTarget()))
	}
	if b.maxTime > b.baseTime {
		sb.WriteString(fmt.Sprintf("- 本题时间基线 %s，平台单题上限 %s；接近 75%%/90%% 时系统会提醒。\n", b.baseTime, b.maxTime))
	}
	sb.WriteString("- 当你有明确证据表明已经接近解出（已拿到部分 flag、已验证入口、已有清晰的下一步验证路径）或仍有高价值未完成攻击面时，主动调用 request_budget(extra_minutes, reason) 申请追加；由赛事总池按剩余池动态调度。\n")
	sb.WriteString("- 若只是重复同一路径、没有新证据，应换攻击面或记录排除项，不要用申请预算来延续机械重试。\n")
	return sb.String()
}

// checkpoint 在软 token/请求线或时间 75%/90% 时给出一次“思考提醒”，不停止任务。
func (b *taskBudgetCtl) checkpoint(usedTokens, usedReq int, elapsed, timeBudget time.Duration) string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.unlimited {
		// 不限额度模式不设 Token/请求提醒，但赛事总时长仍有效；只在 75%/90%/95%
		// 各提醒一次，帮助 Agent 在截止或轮转前收束到已验证利用链并提交 flag。
		if timeBudget <= 0 {
			return ""
		}
		pct := int(float64(elapsed) / float64(timeBudget) * 100)
		left := timeBudget - elapsed
		if left < 0 {
			left = 0
		}
		var note string
		if b.scheduleSlice > 0 {
			// 公平轮转时段的 75%/90%/95% 提醒用于保存交接与释放槽位，不改变
			// Token/请求额度，也不宣称整道题结束（稍后自动续跑）。
			switch {
			case pct >= 95 && b.lastTimePct < 95:
				note = fmt.Sprintf("本轮槽位时段即将轮转（剩余约 %s）。立即停止开新链路：先调用 update_brief 固化已确认事实、已排除死路和下一步，并提交所有已验证候选；下一时段会自动从交接续跑。", formatBudgetDuration(left))
				b.lastTimePct = 95
			case pct >= 90 && b.lastTimePct < 90:
				note = fmt.Sprintf("本轮槽位时段只剩约 %s（已用 %d%%）。不要开启新链路；先 update_brief 写好交接并提交当前 flag 候选，把剩余验证留给下一时段。", formatBudgetDuration(left), pct)
				b.lastTimePct = 90
			case pct >= 75 && b.lastTimePct < 75:
				note = fmt.Sprintf("本轮槽位时段已用 %d%%（剩余约 %s）。请停止扩大扫描面，集中完成当前最有证据的 1 条利用链；无新证据立即换攻击面并用 update_brief 记录排除项。", pct, formatBudgetDuration(left))
				b.lastTimePct = 75
			}
			if note == "" {
				return ""
			}
			return "【公平轮转时段提醒】\n" + note
		}
		switch {
		case pct >= 95 && b.lastTimePct < 95:
			note = fmt.Sprintf("本任务赛事时间线即将耗尽（剩余约 %s）。请立即停止开启新链路，优先提交当前所有已验证候选并收束。", formatBudgetDuration(left))
			b.lastTimePct = 95
		case pct >= 90 && b.lastTimePct < 90:
			note = fmt.Sprintf("赛事剩余时间约 %s（已用 %d%%）。请优先沿已验证利用链直接取 flag 并提交，避免新增长期枚举或大范围扫描。", formatBudgetDuration(left), pct)
			b.lastTimePct = 90
		case pct >= 75 && b.lastTimePct < 75:
			note = fmt.Sprintf("赛事剩余时间约 %s（已用 %d%%）。请收紧探索范围，优先高收益验证与取 flag，不要开启未经验证的长链路。", formatBudgetDuration(left), pct)
			b.lastTimePct = 75
		}
		if note == "" {
			return ""
		}
		return "【赛事时间提醒】\n" + note
	}
	var notes []string
	if b.softTokens > 0 {
		target := b.softTokenTarget()
		if b.nextTokenNudge > 0 && usedTokens >= b.nextTokenNudge {
			notes = append(notes, fmt.Sprintf("已用 %d tokens，达到本题软预算 %d 的提醒线（不是硬上限）。请思考：若当前路径已接近解出/有明确未完成攻击面/还需处理多 flag，立即调用 request_budget(extra_minutes, reason) 申请追加并说明证据；若只是重复无新证据的探测，换攻击面或收束结论。", usedTokens, target))
			next := usedTokens + maxInt(target/3, 50_000)
			b.nextTokenNudge = next
		}
	}
	if b.softRequests > 0 {
		target := b.softRequestTarget()
		if b.nextRequestNudge > 0 && usedReq >= b.nextRequestNudge {
			notes = append(notes, fmt.Sprintf("模型请求已达 %d 次，接近/超过本题软请求参考 %d（本周不硬性限制请求数）。请评估剩余攻击面的价值：接近解出则 request_budget，确认无解则整理结论。", usedReq, target))
			b.nextRequestNudge = usedReq + maxInt(target/3, 40)
		}
	}
	limit := b.baseTime + b.granted
	if limit > 0 && b.maxTime > 0 {
		pct := int(float64(elapsed) / float64(limit) * 100)
		canExtend := b.maxTime > limit+30*time.Second
		if pct >= 75 && b.lastTimePct < 75 {
			if canExtend {
				notes = append(notes, fmt.Sprintf("本题已用时间约 %d%%（剩余约 %s）。若已接近解出或多 flag 尚缺且仍有明确验证路径，调用 request_budget(extra_minutes, reason) 申请延长（最多可到 %s）；请求次数/token 本周不设硬上限。", pct, (limit-elapsed).Round(time.Second), b.maxTime))
			} else {
				notes = append(notes, fmt.Sprintf("本题已用时间约 %d%%（剩余约 %s），已接近平台单题时间上限。请优先完成当前验证并提交 flag，不要在未验证方向上重开长链路。", pct, (limit-elapsed).Round(time.Second)))
			}
			b.lastTimePct = 75
		} else if pct >= 90 && b.lastTimePct < 90 {
			notes = append(notes, fmt.Sprintf("本题已用时间约 %d%%（剩余约 %s），即将到达本轮时间线。请立即收束：能提交的 flag 先提交；如已确认快解出且有具体下一步，可 request_budget；否则输出当前结论。", pct, (limit-elapsed).Round(time.Second)))
			b.lastTimePct = 90
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return "【动态预算·思考提醒】\n" + strings.Join(notes, "\n")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func formatBudgetDuration(d time.Duration) string {
	if d <= 0 {
		return "0 秒"
	}
	if d >= time.Minute {
		mins := int(d / time.Minute)
		secs := int((d % time.Minute) / time.Second)
		if secs == 0 {
			return fmt.Sprintf("%d 分钟", mins)
		}
		return fmt.Sprintf("%d 分 %d 秒", mins, secs)
	}
	return fmt.Sprintf("%d 秒", int(d/time.Second))
}

// grant 审批一次追加请求：从本题剩余可延长时间里切一段；同时把软 token/请求
// 提醒线上调 25%，表示赛事池愿意给这条已证明有希望的路线更多资源。
func (b *taskBudgetCtl) grant(extraMinutes int, reason string) (time.Duration, error) {
	if b == nil {
		return 0, fmt.Errorf("动态预算未启用")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.unlimited {
		return 0, fmt.Errorf("当前为渗透测试不限额度模式，无需申请追加；请直接继续推进并提交 flag")
	}
	if b.maxTime <= 0 || b.maxTime <= b.baseTime {
		return 0, fmt.Errorf("本任务未设置可追加的时间上限")
	}
	remainingExt := b.maxTime - b.baseTime - b.granted
	if remainingExt < 30*time.Second {
		return 0, fmt.Errorf("本题追加时间已达单题上限 %s，无法再延长；请直接收束并提交现有成果", b.maxTime)
	}
	req := time.Duration(extraMinutes) * time.Minute
	if req <= 0 {
		req = 15 * time.Minute
	}
	if req > b.maxExtraPerCall {
		req = b.maxExtraPerCall
	}
	if req > remainingExt {
		req = remainingExt
	}
	if req < 30*time.Second {
		req = remainingExt
	}
	b.granted += req
	b.pending += req
	b.extensions++
	if b.softTokens > 0 {
		b.softTokensScale += 0.25
		target := b.softTokenTarget()
		if b.nextTokenNudge < target*4/5 {
			b.nextTokenNudge = target * 4 / 5
		}
		if b.nextTokenNudge <= 0 {
			b.nextTokenNudge = target
		}
	}
	if b.softRequests > 0 {
		b.softReqScale += 0.25
		target := b.softRequestTarget()
		if b.nextRequestNudge < target*4/5 {
			b.nextRequestNudge = target * 4 / 5
		}
	}
	b.lastTimePct = 0
	return req, nil
}

// takeExtraTime 把刚批准的追加时间交给主循环的 timeBudget。必须在工具执行后调用。
func (b *taskBudgetCtl) takeExtraTime() time.Duration {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.pending
	b.pending = 0
	return d
}

// remainingExtension 返回当前还允许追加的时间，用于工具回执。
func (b *taskBudgetCtl) remainingExtension() time.Duration {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.maxTime <= b.baseTime {
		return 0
	}
	left := b.maxTime - b.baseTime - b.granted
	if left < 0 {
		left = 0
	}
	return left
}

func registerBudgetTool(reg *Registry, task *model.Task, b *taskBudgetCtl, logf func(level, format string, args ...any)) {
	if reg == nil || b == nil {
		return
	}
	reg.defs = append(reg.defs, toolDef("request_budget",
		"动态预算追加工具：当本题已接近解出（已拿部分 flag、入口已验证、下一步验证路径明确）或仍有高价值未完成攻击面时，向赛事总预算池申请追加时间/软预算。不要用它延续无新证据的机械重试。",
		map[string]any{
			"extra_minutes": map[string]any{"type": "integer", "description": "希望追加的分钟数，1-30；按剩余池与单题上限实际批准"},
			"reason":        map[string]any{"type": "string", "description": "具体证据与接下来要验证的路径（必填）"},
		}, []string{"extra_minutes", "reason"}))
	reg.handlers["request_budget"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			ExtraMinutes int    `json:"extra_minutes"`
			Reason       string `json:"reason"`
		}
		_ = json.Unmarshal(args, &in)
		if strings.TrimSpace(in.Reason) == "" {
			return "ERROR: reason 必填：请写明已获得的证据与接下来要验证的具体路径", false, ""
		}
		granted, err := b.grant(in.ExtraMinutes, in.Reason)
		if err != nil {
			payload, _ := json.Marshal(map[string]any{"ok": false, "message": err.Error(), "remaining_extension_seconds": int(b.remainingExtension().Seconds())})
			return string(payload), false, ""
		}
		payload, _ := json.Marshal(map[string]any{
			"ok":                          true,
			"granted_seconds":             int(granted.Seconds()),
			"granted_minutes":             int(granted.Minutes()),
			"remaining_extension_seconds": int(b.remainingExtension().Seconds()),
			"soft_token_target":           b.softTokenTarget(),
			"soft_request_target":         b.softRequestTarget(),
			"note":                        "已从赛事动态预算池临时调度追加额度；继续沿 reason 中的路径推进并尽早提交 flag，额度用完前不会因软预算被硬停。",
		})
		if logf != nil {
			logf("ai", "动态预算追加批准：+%s（reason=%s）", granted.Round(time.Second), truncate(in.Reason, 160))
		}
		return string(payload), false, ""
	}
}
