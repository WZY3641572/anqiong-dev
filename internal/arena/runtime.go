package arena

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Session 是一道进行中题目的会话语境。Solver 通过它提交 flag（多 flag 账本
// 自动去重/记分）、买入提示、在环境损坏时申请唯一一次 reset。
type Session struct {
	Challenge Challenge
	Ledger    *FlagLedger

	sched Scheduler
	logf  func(level, format string, args ...any)

	submitMu       sync.Mutex
	hintMu         sync.Mutex
	attemptedHints map[string]bool

	mu               sync.Mutex
	onHint           func(text string)
	modelRequests    int
	staleRounds      int
	remainingSeconds int // -1 表示平台未给出
	startedAt        time.Time
	closed           bool
}

func newSession(ch Challenge, sched Scheduler, logf func(string, string, ...any), onHint func(string)) *Session {
	if logf == nil {
		logf = func(string, string, ...any) {}
	}
	return &Session{
		Challenge: *ch.clone(), Ledger: NewFlagLedger(ch), sched: sched, logf: logf,
		attemptedHints: map[string]bool{}, onHint: onHint,
		remainingSeconds: -1, startedAt: time.Now(),
	}
}

// SetHintSink 设置提示正文的注入回调。运行时把它接到 AI 会话的热注入通道：
// 买到的提示必须立刻进入当前任务上下文，否则等于白扣分。
func (s *Session) SetHintSink(fn func(text string)) {
	s.mu.Lock()
	s.onHint = fn
	s.mu.Unlock()
}

// UpdateProgress 让求解器上报当前模型请求数与连续无新证据轮数，供提示决策使用。
func (s *Session) UpdateProgress(modelRequests, staleRounds int) {
	s.mu.Lock()
	s.modelRequests, s.staleRounds = modelRequests, staleRounds
	s.mu.Unlock()
}

func (s *Session) setRemaining(sec int) {
	if sec < 0 {
		return
	}
	s.mu.Lock()
	s.remainingSeconds = sec
	s.mu.Unlock()
}

// SubmitFlag 提交一个候选 flag（幂等：已接受的直接短路）。返回的 SubmitResult
// 会写回账本；多 flag 题按平台返回逐旗记分。
func (s *Session) SubmitFlag(ctx context.Context, flag string) (*SubmitResult, error) {
	flag = normalizeFlag(flag)
	if flag == "" {
		return nil, fmt.Errorf("flag 为空")
	}
	s.submitMu.Lock()
	defer s.submitMu.Unlock()
	if s.Ledger.AlreadyKnown(flag) {
		return &SubmitResult{Accepted: true, Duplicate: true, Message: "该 flag 已被接受，跳过重复提交"}, nil
	}
	res, err := s.sched.SubmitFlag(ctx, s.Challenge.ID, flag)
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = &SubmitResult{}
	}
	s.Ledger.record(flag, res)
	if res.Accepted {
		s.logf("ai", "flag 被接受（%s）：本题已拿 %d/%d，奖励 %d", clip(flag, 64), s.Ledger.AcceptedCount(), s.Ledger.FlagCount, res.Awarded)
	} else {
		s.logf("warn", "flag 未被接受（%s）：%s", clip(flag, 64), clip(res.Message, 200))
	}
	return res, nil
}

// TryBuyHint 按策略判定并购买某档提示，返回 (是否购买, 提示正文, 原因)。
// 同一档只会尝试一次，避免平台反复报价导致重复扣分。
func (s *Session) TryBuyHint(ctx context.Context, offer HintOffer) (bool, string, string) {
	s.hintMu.Lock()
	if s.attemptedHints[offer.ID] {
		s.hintMu.Unlock()
		return false, "", "该档提示已尝试购买"
	}
	hc := s.hintContext(offer)
	ok, reason := ShouldBuyHint(offer, hc)
	if !ok {
		s.hintMu.Unlock()
		return false, "", reason
	}
	s.attemptedHints[offer.ID] = true
	s.hintMu.Unlock()
	text, err := s.sched.BuyHint(ctx, s.Challenge.ID, offer.ID)
	if err != nil {
		s.logf("warn", "购买提示 %s 失败：%v", offer.ID, err)
		return false, "", "购买失败: " + err.Error()
	}
	s.Ledger.recordHint(offer.ID, offer.Price)
	s.logf("warn", "已购买提示 %s（价格 %d，本题累计提示扣分 %d）", offer.ID, offer.Price, s.Ledger.HintSpent)
	if strings.TrimSpace(text) != "" {
		s.mu.Lock()
		sink := s.onHint
		s.mu.Unlock()
		if sink != nil {
			sink(text)
		}
	}
	return true, text, reason
}

func (s *Session) hintContext(offer HintOffer) HintContext {
	s.mu.Lock()
	req, stale, rem := s.modelRequests, s.staleRounds, s.remainingSeconds
	started := s.startedAt
	s.mu.Unlock()
	ratio := 0.0
	if limit := s.Challenge.timeLimit(); limit > 0 {
		if rem >= 0 {
			ratio = 1 - float64(rem)/float64(int(limit.Seconds()))
		} else {
			ratio = time.Since(started).Seconds() / limit.Seconds()
		}
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
	}
	return HintContext{
		ElapsedRatio: ratio, ModelRequests: req, StaleRounds: stale,
		Accepted: s.Ledger.AcceptedCount(), FlagCount: s.Ledger.FlagCount,
		Price: offer.Price, ChallengeScore: s.Challenge.Score, HintSpent: s.Ledger.HintSpent,
	}
}

// TryReset 按策略判定并请求平台重建赛题环境。一题仅有一次机会，立即扣分。
func (s *Session) TryReset(ctx context.Context, rc ResetContext) (bool, string) {
	rc.ResetUsed = s.Ledger.ResetUsed
	rc.Accepted = s.Ledger.AcceptedCount()
	ok, reason := ShouldReset(rc)
	if !ok {
		return false, reason
	}
	res, err := s.sched.ResetChallenge(ctx, s.Challenge.ID)
	if err != nil {
		s.logf("warn", "reset 请求失败：%v", err)
		return false, "reset 请求失败: " + err.Error()
	}
	if res == nil || !res.OK {
		msg := reason
		if res != nil {
			msg = res.Message
		}
		return false, "平台拒绝 reset: " + msg
	}
	s.Ledger.recordReset(res.Penalty)
	s.logf("warn", "已执行 reset（扣分 %d，一题仅一次）", res.Penalty)
	return true, res.Message
}

// ---------------------------------------------------------------------------
// Runtime：单题串行状态机
// ---------------------------------------------------------------------------

type RuntimeConfig struct {
	PollInterval     time.Duration
	HintPollInterval time.Duration
	MaxAttempts      int  // 同一题未完成时最多求解尝试次数（默认 1，避免重复烧 token）
	RetryIfQuickFail bool // 求解器快速异常退出且剩余时间充足时允许一次重试
}

func (c *RuntimeConfig) normalize() {
	if c.PollInterval <= 0 {
		c.PollInterval = 5 * time.Second
	}
	if c.HintPollInterval <= 0 {
		c.HintPollInterval = 30 * time.Second
	}
	if c.MaxAttempts <= 0 {
		if c.RetryIfQuickFail {
			c.MaxAttempts = 2
		} else {
			c.MaxAttempts = 1
		}
	}
}

type Runtime struct {
	sched  Scheduler
	solver Solver
	cfg    RuntimeConfig
	logf   func(level, format string, args ...any)

	// OnHint 把买到的提示正文热注入给当前求解器（AI 任务）。
	OnHint func(text string)
	// OnEvolve 在每题结束后调用（等下一题的空档，不计时），用于沉淀技巧卡。
	OnEvolve func(sess *Session)

	mu          sync.Mutex
	current     *Session
	lastSettled string
	attempts    map[string]int
	solvedCount int
}

func NewRuntime(sched Scheduler, solver Solver, cfg RuntimeConfig, logf func(level, format string, args ...any)) *Runtime {
	if logf == nil {
		logf = func(string, string, ...any) {}
	}
	cfg.normalize()
	return &Runtime{sched: sched, solver: solver, cfg: cfg, logf: logf, attempts: map[string]int{}}
}

// Current 返回正在求解的会话（供外部健康检查/注入提示使用）。
func (rt *Runtime) Current() *Session {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.current
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Run 按「平台状态 → 收题 → 求解（期间轮询提示报价/切题） → 结算 → 进化」
// 循环推进。所有时间与轮次信息以平台 State 返回为准。
func (rt *Runtime) Run(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		st, err := rt.sched.State(ctx)
		if err != nil {
			rt.logf("warn", "拉取赛事状态失败：%v", err)
			if !sleepCtx(ctx, rt.cfg.PollInterval) {
				return nil
			}
			continue
		}
		if st == nil {
			if !sleepCtx(ctx, rt.cfg.PollInterval) {
				return nil
			}
			continue
		}
		switch strings.ToLower(st.Status) {
		case "finished", "ended", "complete", "completed":
			rt.logf("ai", "赛事已结束，arena 运行时退出（本次共完成 %d 题）", rt.solvedCount)
			return nil
		}
		if st.Challenge == nil || strings.TrimSpace(st.Challenge.ID) == "" {
			if !sleepCtx(ctx, rt.cfg.PollInterval) {
				return nil
			}
			continue
		}
		ch := *st.Challenge.clone()
		rt.mu.Lock()
		skip := ch.ID == rt.lastSettled
		rt.mu.Unlock()
		if skip {
			if !sleepCtx(ctx, rt.cfg.PollInterval) {
				return nil
			}
			continue
		}
		if err := rt.solveOne(ctx, ch, st); err != nil {
			rt.logf("warn", "题目 %s 求解异常：%v", ch.ID, err)
		}
	}
}

func (rt *Runtime) solveOne(ctx context.Context, ch Challenge, st *TeamState) error {
	if ch.FlagCount <= 0 {
		ch.FlagCount = 1
	}
	sess := newSession(ch, rt.sched, rt.logf, func(text string) {
		if rt.OnHint != nil {
			rt.OnHint(text)
		}
	})
	sess.setRemaining(st.RemainingSeconds)
	rt.mu.Lock()
	rt.current = sess
	rt.attempts[ch.ID]++
	attempt := rt.attempts[ch.ID]
	rt.mu.Unlock()
	defer func() {
		rt.mu.Lock()
		rt.current = nil
		rt.mu.Unlock()
	}()

	rt.logf("ai", "收到题目 %s（%s）：flag 总数 %d，限时 %ds，第 %d 次尝试", ch.ID, ch.Title, ch.FlagCount, ch.TimeLimitSeconds, attempt)

	solveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	hintDone := make(chan struct{})
	go rt.hintWatcher(solveCtx, sess, hintDone)

	started := time.Now()
	solveErr := rt.solver.Solve(solveCtx, sess)
	cancel()
	<-hintDone

	rt.mu.Lock()
	rt.lastSettled = ch.ID
	if sess.Ledger.Complete() {
		rt.solvedCount++
	}
	rt.mu.Unlock()
	rt.logf("ai", "题目 %s 结算：已接受 %d/%d flag，耗时 %s，提示扣分 %d，reset=%v（solver err=%v）",
		ch.ID, sess.Ledger.AcceptedCount(), sess.Ledger.FlagCount, time.Since(started).Round(time.Second),
		sess.Ledger.HintSpent, sess.Ledger.ResetUsed, solveErr)
	if rt.OnEvolve != nil {
		rt.OnEvolve(sess)
	}
	return solveErr
}

// hintWatcher 在求解期间按轮询间隔拉取平台状态：更新剩余时间、拿到新报价
// 就按策略决定是否购买。题目被平台切走（challenge id 变化或剩余时间为 0）
// 时停止，不干扰 solver 的收尾。
func (rt *Runtime) hintWatcher(ctx context.Context, sess *Session, done chan struct{}) {
	defer close(done)
	if rt.cfg.HintPollInterval <= 0 {
		return
	}
	t := time.NewTicker(rt.cfg.HintPollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if sess.Ledger.Complete() {
			return
		}
		st, err := rt.sched.State(ctx)
		if err != nil || st == nil {
			continue
		}
		if st.Challenge == nil || st.Challenge.ID != sess.Challenge.ID {
			return // 已被切题
		}
		if st.RemainingSeconds == 0 && st.Status != "" && st.Status != "active" {
			return
		}
		sess.setRemaining(st.RemainingSeconds)
		for _, offer := range st.Hints {
			if sess.Ledger.Complete() {
				return
			}
			if bought, text, reason := sess.TryBuyHint(ctx, offer); bought {
				rt.logf("ai", "提示已注入：%s（%s）", clip(text, 120), reason)
			}
		}
	}
}
