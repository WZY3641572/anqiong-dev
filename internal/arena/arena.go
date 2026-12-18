// Package arena 是面向「阿里 Agent 攻防挑战赛」等单题串行赛制的运行时核心。
//
// 官方调度网关协议预计 2027-01-11 调试窗口前公布，因此这里把协议差异全部
// 收敛到 Scheduler 接口与 HTTP Client 的可配置路径/字段解析上；状态机、
// 多 flag 账本、提示宝箱与 reset 决策都是纯逻辑，可先用 MockScheduler 回归。
package arena

import (
	"context"
	"time"
)

// Challenge 是平台下发的一道题。FlagCount 来自平台（题目可见信息之一）；
// 一题可能有多个 flag（N 层 N 节点 N flag 仍算一道题）。
type Challenge struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	Description      string   `json:"description,omitempty"`
	Targets          []string `json:"targets,omitempty"`
	Attachments      []string `json:"attachments,omitempty"`
	FlagCount        int      `json:"flag_count"`
	TimeLimitSeconds int      `json:"time_limit_seconds,omitempty"`
	Score            int      `json:"score,omitempty"`
}

// HintOffer 是提示宝箱的一档报价。购买按档直接从总分扣减（不计成本、
// 不打折完成度认定），所以只有 ShouldBuyHint 判定值得才买。
type HintOffer struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Price     int    `json:"price"`
	Available bool   `json:"available"`
}

// TeamState 是某次轮询得到的平台状态快照。ServerTime/RemainingSeconds 以平台
// 返回为准：赛制要求不能按固定 8 小时自行推算时间。
type TeamState struct {
	Status           string      `json:"status"` // idle | active | frozen | finished
	Round            string      `json:"round,omitempty"`
	ServerTime       string      `json:"server_time,omitempty"`
	RemainingSeconds int         `json:"remaining_seconds,omitempty"`
	Challenge        *Challenge  `json:"challenge,omitempty"`
	Hints            []HintOffer `json:"hints,omitempty"`
	Score            int         `json:"score,omitempty"`
}

// SubmitResult 是一次 flag 提交的判定结果。
type SubmitResult struct {
	Accepted  bool   `json:"accepted"`
	Duplicate bool   `json:"duplicate,omitempty"`
	Awarded   int    `json:"awarded,omitempty"`
	Score     int    `json:"score,omitempty"`
	Message   string `json:"message,omitempty"`
}

// ResetResult 是重建赛题环境的结果（一题仅一次，立即扣分且不返还）。
type ResetResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
	Penalty int    `json:"penalty,omitempty"`
}

// Scheduler 是赛事调度层的抽象。HTTP Client 与 MockScheduler 都实现它。
type Scheduler interface {
	State(ctx context.Context) (*TeamState, error)
	SubmitFlag(ctx context.Context, challengeID, flag string) (*SubmitResult, error)
	BuyHint(ctx context.Context, challengeID, hintID string) (string, error)
	ResetChallenge(ctx context.Context, challengeID string) (*ResetResult, error)
}

// Solver 负责真正解一道题。它通过 Session 上报 flag / progress / 消费提示，
// 不直接依赖具体调度协议。实现可以是黯穹的 engine/ai 任务，也可是 Mock。
type Solver interface {
	Solve(ctx context.Context, sess *Session) error
}

// SolverFunc 让普通函数直接作为 Solver 使用。
type SolverFunc func(ctx context.Context, sess *Session) error

func (f SolverFunc) Solve(ctx context.Context, sess *Session) error { return f(ctx, sess) }

func (c *Challenge) clone() *Challenge {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Targets = append([]string(nil), c.Targets...)
	cp.Attachments = append([]string(nil), c.Attachments...)
	return &cp
}

func (c *Challenge) timeLimit() time.Duration {
	if c == nil || c.TimeLimitSeconds <= 0 {
		return 0
	}
	return time.Duration(c.TimeLimitSeconds) * time.Second
}
