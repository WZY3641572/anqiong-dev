package model

import "time"

const (
	ChainOpen    = "open"
	ChainClosed  = "closed"
	ChainDropped = "dropped"
)

const (
	VerdictExploited = "exploited"
	VerdictBlocked   = "blocked"
	VerdictUnclear   = "unclear"
)

// ChainDepthSteps describes the exploitation ladder. Depth 0 is "finding
// confirmed"; every further step is evidence that the impact was actually
// reached, not just suspected.
var ChainDepthSteps = []string{
	"0 漏洞确认",
	"1 读取敏感数据",
	"2 认证绕过",
	"3 写入业务数据",
	"4 上传成功",
	"5 命令/代码执行",
	"6 横向移动",
}

const MaxChainDepth = 6

// MinBlockedVariants is the hard rule: a step cannot be closed as "blocked"
// until at least this many distinct payload variants were tried.
const MinBlockedVariants = 3

type Chain struct {
	ID             string     `json:"id"`
	ProjectID      string     `json:"project_id"`
	TaskID         string     `json:"task_id"`
	FindingID      string     `json:"finding_id"`
	Title          string     `json:"title"`
	Depth          int        `json:"depth"`
	DepthLabel     string     `json:"depth_label"`
	Status         string     `json:"status"`
	AttemptCount   int        `json:"attempt_count"`
	BlockedCount   int        `json:"blocked_count"`
	ExploitedCount int        `json:"exploited_count"`
	LastVerdict    string     `json:"last_verdict"`
	IdleStreak     int        `json:"idle_streak"`
	StopLoss       bool       `json:"stop_loss"`
	HardStop       bool       `json:"hard_stop"`
	CloseReason    string     `json:"close_reason"`
	CreatedBy      string     `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	ClosedAt       *time.Time `json:"closed_at,omitempty"`
}

type ChainAttempt struct {
	ID        int64     `json:"id"`
	ChainID   string    `json:"chain_id"`
	Depth     int       `json:"depth"`
	Payload   string    `json:"payload"`
	Evidence  string    `json:"evidence"`
	Verdict   string    `json:"verdict"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

type GateItem struct {
	ChainID  string `json:"chain_id"`
	Title    string `json:"title"`
	Depth    int    `json:"depth"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Attempts int    `json:"attempts"`
}

type DeliveryGate struct {
	ProjectID   string     `json:"project_id"`
	Chains      int        `json:"chains"`
	Open        int        `json:"open"`
	Closed      int        `json:"closed"`
	Dropped     int        `json:"dropped"`
	Exploited   int        `json:"exploited"`
	Blocked     int        `json:"blocked"`
	Deliverable bool       `json:"deliverable"`
	Reasons     []string   `json:"reasons"`
	Blocking    []GateItem `json:"blocking"`
}

func DepthLabel(d int) string {
	if d < 0 || d >= len(ChainDepthSteps) {
		return "未知深度"
	}
	return ChainDepthSteps[d]
}
