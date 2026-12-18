package arena

import (
	"strings"
	"sync"
)

// FlagLedger 是一道题的 flag 账本：已知 flag 总数、已接受集合、已提交判定、
// 提示扣分与 reset 状态。多 flag 题只有在已接受数达到 FlagCount 时才算完成；
// 中途拿到一个 flag 也会立即提交并按部分得分记入总分。
type FlagLedger struct {
	mu           sync.Mutex
	ChallengeID  string
	FlagCount    int
	Accepted     []string
	Verdicts     map[string]string // flag -> accepted | rejected | duplicate
	Awarded      int
	HintSpent    int
	ResetUsed    bool
	ResetPenalty int
	HintsBought  []string
}

func NewFlagLedger(ch Challenge) *FlagLedger {
	count := ch.FlagCount
	if count <= 0 {
		count = 1 // 平台未给出总数时按单 flag 题处理
	}
	return &FlagLedger{ChallengeID: ch.ID, FlagCount: count, Verdicts: map[string]string{}}
}

// Complete 报告该题是否已拿满所有 flag。
func (l *FlagLedger) Complete() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.FlagCount > 0 && len(l.Accepted) >= l.FlagCount
}

// Remaining 返回尚未拿到的 flag 数量。
func (l *FlagLedger) Remaining() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.FlagCount - len(l.Accepted)
	if n < 0 {
		n = 0
	}
	return n
}

// AcceptedCount 返回已接受的 flag 数。
func (l *FlagLedger) AcceptedCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.Accepted)
}

// Verdict 返回某个 flag 最近的判定（未知返回空串）。
func (l *FlagLedger) Verdict(flag string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Verdicts[normalizeFlag(flag)]
}

// AlreadyKnown 表示该 flag 已经提交并被平台接受过，无需重复联网提交。
func (l *FlagLedger) AlreadyKnown(flag string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Verdicts[normalizeFlag(flag)] == "accepted"
}

func (l *FlagLedger) record(flag string, res *SubmitResult) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := normalizeFlag(flag)
	if res == nil {
		return
	}
	if res.Accepted {
		if l.Verdicts[f] != "accepted" {
			l.Accepted = append(l.Accepted, f)
			l.Verdicts[f] = "accepted"
			l.Awarded += res.Awarded
		}
		return
	}
	if res.Duplicate {
		l.Verdicts[f] = "duplicate"
		return
	}
	l.Verdicts[f] = "rejected"
}

func (l *FlagLedger) recordHint(hintID string, price int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.HintSpent += price
	l.HintsBought = append(l.HintsBought, hintID)
}

func (l *FlagLedger) recordReset(penalty int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ResetUsed = true
	l.ResetPenalty += penalty
}

func normalizeFlag(f string) string { return strings.TrimSpace(f) }

// ---------------------------------------------------------------------------
// 提示宝箱决策（纯函数，方便单测与回放评估）
// ---------------------------------------------------------------------------

// HintContext 是买入提示时的决策上下文。
type HintContext struct {
	ElapsedRatio   float64 // 已用时间 / 本题时间上限（0..1），平台时间不可得时为 0
	ModelRequests  int     // 已消耗的模型请求数
	StaleRounds    int     // 连续无新证据轮数
	Accepted       int     // 已拿到的 flag 数
	FlagCount      int
	Price          int // 本档提示价格（扣分）
	ChallengeScore int // 本题总分（0 表示平台未给出，按比例规则不可用时跳过比例上限）
	HintSpent      int // 本题已花在提示上的扣分
}

// ShouldBuyHint 判定是否购买某档提示。原则：完成度权重最大，卡住时该买就买；
// 但提示直接扣总分，所以只在「已投入较长时间/轮次仍无进展」且价格相对题分
// 可接受、累计提示花费不超过上限时买。买完后由调用方立即注入当前任务。
func ShouldBuyHint(offer HintOffer, c HintContext) (bool, string) {
	if offer.ID == "" {
		return false, "提示报价缺少 id"
	}
	if !offer.Available {
		return false, "提示尚未开放购买"
	}
	if c.FlagCount > 0 && c.Accepted >= c.FlagCount {
		return false, "本题 flag 已全部拿到，无需提示"
	}
	if offer.Price < 0 {
		return false, "提示价格非法"
	}
	if offer.Price == 0 {
		return true, "免费提示直接领取"
	}
	// 时机：至少满足其一，避免开局乱花钱。
	if c.ElapsedRatio < 0.45 && c.ModelRequests < 18 && c.StaleRounds < 3 {
		return false, "投入尚浅，先自行攻坚"
	}
	if c.ChallengeScore > 0 {
		const maxSingle = 0.15
		const maxTotal = 0.25
		if float64(offer.Price) > float64(c.ChallengeScore)*maxSingle {
			return false, "单价超过本题分值 15% 上限"
		}
		if float64(c.HintSpent+offer.Price) > float64(c.ChallengeScore)*maxTotal {
			return false, "累计提示花费将超过本题分值 25% 上限"
		}
		// 已拿到部分 flag 时更保守：若只是因为「时间过了一半」而非明确卡住
		// （请求数/无进展轮次达标），不买较贵的提示；明确卡住时照买。
		stuck := c.ModelRequests >= 18 || c.StaleRounds >= 3
		if c.Accepted > 0 && !stuck && c.ElapsedRatio < 0.6 && float64(offer.Price) > float64(c.ChallengeScore)*0.08 {
			return false, "已拿到部分 flag，先保守推进"
		}
	}
	if c.HintSpent > 0 && c.ElapsedRatio < 0.35 && c.StaleRounds < 5 {
		return false, "已购买过提示，避免连续扫货"
	}
	return true, "时机与价格均可接受"
}

// ---------------------------------------------------------------------------
// reset 决策：一题仅一次、立即扣分且不返还，只在环境确实损坏时使用
// ---------------------------------------------------------------------------

type ResetContext struct {
	ResetAvailable         bool // 平台仍允许 reset
	ResetUsed              bool
	HealthBroken           bool // 有明确证据（入口持续拒绝连接/5xx/环境异常）表明环境损坏
	ConsecutiveUnreachable int  // 连续不可达次数
	Accepted               int  // 已拿到 flag 数
	ElapsedRatio           float64
}

// ShouldReset 判定是否请求平台重建赛题环境。策略失败绝不 reset。
func ShouldReset(c ResetContext) (bool, string) {
	if !c.ResetAvailable {
		return false, "平台未提供 reset 或已不可用"
	}
	if c.ResetUsed {
		return false, "本题 reset 机会已用完"
	}
	broken := c.HealthBroken || c.ConsecutiveUnreachable >= 5
	if !broken {
		return false, "没有环境损坏证据（不能因策略失败 reset）"
	}
	if c.Accepted > 0 && !c.HealthBroken {
		return false, "已得部分 flag 且仅表现为不可达，继续等待/排查优先"
	}
	return true, "环境损坏证据充分，执行唯一一次 reset"
}
