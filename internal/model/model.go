package model

import "time"

const (
	TaskQueued   = "queued"
	TaskRunning  = "running"
	TaskDone     = "done"
	TaskFailed   = "failed"
	TaskStopped  = "stopped"
	TaskCanceled = "canceled"
)

const (
	FindingOpen      = "open"
	FindingConfirmed = "confirmed"
	FindingFixed     = "fixed"
	FindingIgnored   = "ignored"
)

// 独立复核状态：把「确认漏洞」与「独立复现」分开，避免原始发现自证。
const (
	FindingReviewPending       = "pending"
	FindingReviewVerified      = "verified"
	FindingReviewNotReproduced = "not_reproduced"
	FindingReviewNeedsEvidence = "needs_evidence"
)

type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
}

// APIToken 是供 CI/CD 与外部集成使用的 scoped Bearer 令牌。
// 明文只在创建时返回，持久化的只有哈希。
type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scope      string     `json:"scope"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	Revoked    bool       `json:"revoked"`
}

type ScopeDenial struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	Method    string    `json:"method"`
	URL       string    `json:"url"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

type ScopeAudit struct {
	Total  int           `json:"total"`
	Recent []ScopeDenial `json:"recent"`
}

type Project struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Client             string   `json:"client"`
	Description        string   `json:"description"`
	AuthorizationBasis string   `json:"authorization_basis"`
	Authorized         bool     `json:"authorized"`
	Targets            []string `json:"targets"`
	// Mandate is the machine-checkable authorisation contract for the project.
	// Strength limits HTTP methods (read = GET/HEAD only, active = no DELETE,
	// exploit = unrestricted). ExpiresAt stops scans once the engagement ends.
	// PathScoped restricts requests to the path prefixes named by Targets.
	MandateStrength  string     `json:"mandate_strength"`
	MandateExpiresAt *time.Time `json:"mandate_expires_at,omitempty"`
	PathScoped       bool       `json:"path_scoped"`
	CreatedBy        string     `json:"created_by"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	TaskCount        int        `json:"task_count"`
	AssetCount       int        `json:"asset_count"`
	FindingCount     int        `json:"finding_count"`
	CriticalCount    int        `json:"critical_count"`
	HighCount        int        `json:"high_count"`
}

type TaskCounts struct {
	Assets   int `json:"assets"`
	Findings int `json:"findings"`
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Info     int `json:"info"`
}

type Task struct {
	ID          string      `json:"id"`
	ProjectID   string      `json:"project_id"`
	ProjectName string      `json:"project_name,omitempty"`
	Name        string      `json:"name"`
	Mode        string      `json:"mode"`
	Status      string      `json:"status"`
	Stage       string      `json:"stage"`
	Progress    int         `json:"progress"`
	Options     TaskOptions `json:"options"`
	Summary     string      `json:"summary"`
	AISummary   string      `json:"ai_summary"`
	Error       string      `json:"error"`
	Counts      TaskCounts  `json:"counts"`
	CreatedBy   string      `json:"created_by"`
	CreatedAt   time.Time   `json:"created_at"`
	StartedAt   *time.Time  `json:"started_at,omitempty"`
	FinishedAt  *time.Time  `json:"finished_at,omitempty"`
	// AI 用量与断点信息用于成本核算和重启续跑，不影响原有任务字段。
	TokensPrompt     int    `json:"tokens_prompt"`
	TokensCompletion int    `json:"tokens_completion"`
	TokensTotal      int    `json:"tokens_total"`
	AITurns          int    `json:"ai_turns"`
	AIToolCalls      int    `json:"ai_tool_calls"`
	ResumeCursor     string `json:"resume_cursor,omitempty"`
}

type TaskOptions struct {
	Targets          []string `json:"targets"`
	Ports            string   `json:"ports"`
	CustomPorts      string   `json:"custom_ports"`
	HTTPProbe        bool     `json:"http_probe"`
	PathScan         bool     `json:"path_scan"`
	Checks           []string `json:"checks"`
	Nuclei           bool     `json:"nuclei"`
	AI               bool     `json:"ai"`
	Intensity        string   `json:"intensity"`
	Timeout          int      `json:"timeout"`
	MaxHosts         int      `json:"max_hosts"`
	Crawl            *bool    `json:"crawl,omitempty"`
	Subdomain        *bool    `json:"subdomain,omitempty"`
	PassiveSubdomain *bool    `json:"passive_subdomain,omitempty"`
	ActiveChecks     *bool    `json:"active_checks,omitempty"`
	// 赛事上下文：任务从哪个赛事/题目发起。存在时 AI 会拿到题面、目标和 flag 格式，
	// 并可调用 submit_flag 将验证通过的 flag 回传赛事平台。
	CompetitionID string `json:"competition_id,omitempty"`
	ChallengeID   string `json:"challenge_id,omitempty"`
	// TimeBudgetSeconds / TokenBudget 由无头 autopilot 或赛事队列设置。
	// 0 表示沿用平台既有的固定上限，保持旧任务行为不变。
	TimeBudgetSeconds int `json:"time_budget_seconds,omitempty"`
	TokenBudget       int `json:"token_budget,omitempty"`
	// MaxModelRequests caps chat-completion requests for one competition task.
	// It includes the planner and the final summarizer, so it is deliberately
	// a hard outer bound, not "worker turns".
	MaxModelRequests int `json:"max_model_requests,omitempty"`
	// 动态预算（v4.9.0）：UnlimitedBudget 时 TokenBudget/MaxModelRequests 只作为
	// 软参考，不硬停；SoftTokenBudget/SoftRequestBudget 由赛事总预算池按难度
	// 权重动态分配，接近软上限时由 Agent 自行判断是否调用 request_budget 追加。
	UnlimitedBudget      bool `json:"unlimited_budget,omitempty"`
	SoftTokenBudget      int  `json:"soft_token_budget,omitempty"`
	SoftRequestBudget    int  `json:"soft_request_budget,omitempty"`
	MaxTimeBudgetSeconds int  `json:"max_time_budget_seconds,omitempty"`
	// ScheduleSliceSeconds 标记本任务处于自动队列的公平轮转时段：到时释放
	// 容器槽位、保存交接并在稍后自动续跑。它不是额度上限，Token/请求仍不硬停。
	ScheduleSliceSeconds int   `json:"schedule_slice_seconds,omitempty"`
	BudgetPoolTotal      int64 `json:"budget_pool_total,omitempty"`
	BudgetPoolRemaining  int64 `json:"budget_pool_remaining,omitempty"`
	// WorkerTurnLimit 是单个一次性 worker 允许连续推理的最大轮数（v4.5）。
	// 0 表示默认：普通任务 6 轮，赛事任务 8 轮；到点换新 worker 并重置上下文。
	WorkerTurnLimit int  `json:"worker_turn_limit,omitempty"`
	Resume          bool `json:"resume,omitempty"`
	// PromptExtra carries competition-level lessons and a category playbook
	// into the solver prompt. It is written by the platform, not by a user
	// request, and never contains credentials.
	PromptExtra string `json:"prompt_extra,omitempty"`
}

type TaskLog struct {
	ID      int64     `json:"id"`
	TaskID  string    `json:"task_id"`
	Level   string    `json:"level"`
	Source  string    `json:"source"`
	Message string    `json:"message"`
	TS      time.Time `json:"ts"`
}

// TaskAttempt is the durable "what did we already try" record. It survives a
// process restart, so an autopilot task resumed tomorrow can see yesterday's
// failed paths instead of replaying the same request forever.
type TaskAttempt struct {
	ID        int64  `json:"id"`
	ProjectID string `json:"project_id"`
	TaskID    string `json:"task_id"`
	Tool      string `json:"tool"`
	Args      string `json:"args"`
	Result    string `json:"result"`
	// Status 是 v4.6.0 执行回执终态：pending（已登记未回执）/ ok / denied / error / timeout / pending_reconcile（上次中断待核对）。
	Status     string    `json:"status,omitempty"`
	DurationMs int64     `json:"duration_ms,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type Asset struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	TaskID    string    `json:"task_id"`
	Kind      string    `json:"kind"`
	Value     string    `json:"value"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	Tech      []string  `json:"tech"`
	Meta      string    `json:"meta"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// 研究事实状态：observed 只代表观察到，不能自证 verified；refuted/stale 保留修订痕迹。
const (
	FactObserved = "observed"
	FactVerified = "verified"
	FactRefuted  = "refuted"
	FactStale    = "stale"
)

// 能力状态：active 可用，blocked 被人工/工具阻断，expired 由到期时间自动判定。
const (
	CapabilityActive  = "active"
	CapabilityBlocked = "blocked"
	CapabilityExpired = "expired"
)

const (
	CapabilityKindIdentity   = "identity"
	CapabilityKindSession    = "session"
	CapabilityKindAccess     = "access"
	CapabilityKindCredential = "credential"
	CapabilityKindNetwork    = "network"
	CapabilityKindOther      = "other"
)

const (
	IntentPlanned   = "planned"
	IntentBlocked   = "blocked"
	IntentRunning   = "running"
	IntentDone      = "done"
	IntentFailed    = "failed"
	IntentAbandoned = "abandoned"
)

type Intent struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"project_id"`
	TaskID          string    `json:"task_id"`
	Title           string    `json:"title"`
	Action          string    `json:"action"`
	Precondition    string    `json:"precondition,omitempty"`
	StopCondition   string    `json:"stop_condition,omitempty"`
	NegativeControl string    `json:"negative_control,omitempty"`
	Requires        []string  `json:"requires,omitempty"`
	Status          string    `json:"status"`
	BlockedReason   string    `json:"blocked_reason,omitempty"`
	Note            string    `json:"note,omitempty"`
	CreatedBy       string    `json:"created_by"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// 任务目标：任务总览页维护的短句目标/约束。与 Planner 的 intent 不同，
// 它不参与能力闸门，只负责「指挥员说要做这件事」以及完成状态的可见性。
const (
	GoalKindGoal       = "goal"
	GoalKindConstraint = "constraint"

	GoalPending = "pending"
	GoalActive  = "active"
	GoalDone    = "done"
	GoalFailed  = "failed"
	GoalDropped = "dropped"
)

type TaskGoal struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	TaskID    string `json:"task_id"`
	Text      string `json:"text"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Source    string `json:"source"`
	Note      string `json:"note,omitempty"`
	// Ref 指向 Planner 意图 ID：Agent 自动拆出的子任务靠它回写状态。
	Ref       string    `json:"ref,omitempty"`
	Sort      int       `json:"sort"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Fact struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	TaskID     string    `json:"task_id"`
	Statement  string    `json:"statement"`
	Source     string    `json:"source"`
	Confidence string    `json:"confidence"`
	Status     string    `json:"status"`
	Evidence   string    `json:"evidence,omitempty"`
	Version    int       `json:"version"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Capability struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"project_id"`
	TaskID    string     `json:"task_id"`
	Name      string     `json:"name"`
	Kind      string     `json:"kind"`
	Identity  string     `json:"identity,omitempty"`
	Entry     string     `json:"entry,omitempty"`
	Evidence  string     `json:"evidence,omitempty"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// EffectiveStatus 把“已过期但库中仍为 active”的能力即时降级为 expired。
func (c *Capability) EffectiveStatus() string {
	if c.Status == CapabilityActive && c.ExpiresAt != nil && !c.ExpiresAt.IsZero() && time.Now().After(*c.ExpiresAt) {
		return CapabilityExpired
	}
	if c.Status == "" {
		return CapabilityBlocked
	}
	return c.Status
}

func (c *Capability) Active() bool { return c.EffectiveStatus() == CapabilityActive }

type ResearchState struct {
	Facts        []*Fact        `json:"facts"`
	Capabilities []*Capability  `json:"capabilities"`
	Intents      []*Intent      `json:"intents"`
	FactStatus   map[string]int `json:"fact_status"`
	CapStatus    map[string]int `json:"capability_status"`
	IntentStatus map[string]int `json:"intent_status"`
	Blocked      int            `json:"blocked_capabilities"`
	BlockedPlans int            `json:"blocked_intents"`
}

type Finding struct {
	ID           string  `json:"id"`
	ProjectID    string  `json:"project_id"`
	TaskID       string  `json:"task_id"`
	AssetID      string  `json:"asset_id"`
	CheckID      string  `json:"check_id"`
	Title        string  `json:"title"`
	Severity     string  `json:"severity"`
	Category     string  `json:"category"`
	URL          string  `json:"url"`
	Description  string  `json:"description"`
	Evidence     string  `json:"evidence"`
	Request      string  `json:"request"`
	Response     string  `json:"response"`
	EvidenceHash string  `json:"evidence_hash,omitempty"`
	Remediation  string  `json:"remediation"`
	NextStep     string  `json:"next_step"`
	CVSS         float64 `json:"cvss"`
	Status       string  `json:"status"`
	// 独立复核闭环：复核状态、说明、复核人与时间。
	// 原始发现不能自证；verified 需由独立请求/命令或新证据支撑。
	ReviewStatus string `json:"review_status"`
	ReviewNote   string `json:"review_note,omitempty"`
	ReviewedBy   string `json:"reviewed_by,omitempty"`
	ReviewedAt   string `json:"reviewed_at,omitempty"`
	// 复核证据副本：独立于原始发现保存，便于证明复核不是复读原请求。
	ReviewRequest         string    `json:"review_request,omitempty"`
	ReviewResponse        string    `json:"review_response,omitempty"`
	ReviewNegativeControl string    `json:"review_negative_control,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
}

type Report struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	TaskID    string    `json:"task_id"`
	Title     string    `json:"title"`
	Format    string    `json:"format"`
	Content   string    `json:"content,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Provider struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	BaseURL     string    `json:"base_url"`
	Model       string    `json:"model"`
	Temperature float64   `json:"temperature"`
	HasKey      bool      `json:"has_key"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
}

type Conversation struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	ProjectID    string    `json:"project_id"`
	ProviderID   string    `json:"provider_id"`
	CreatedBy    string    `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	MessageCount int       `json:"message_count"`
}

type ChatMessageRecord struct {
	ID             int64     `json:"id"`
	ConversationID string    `json:"conversation_id"`
	Role           string    `json:"role"`
	Content        string    `json:"content"`
	Meta           string    `json:"meta,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type ProviderSecret struct {
	Provider
	APIKey string `json:"-"`
}

type AuditLog struct {
	ID     int64     `json:"id"`
	UserID string    `json:"user_id"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail"`
	IP     string    `json:"ip"`
	TS     time.Time `json:"ts"`
}

type Stats struct {
	Projects    int            `json:"projects"`
	Tasks       int            `json:"tasks"`
	Running     int            `json:"running"`
	Assets      int            `json:"assets"`
	Findings    int            `json:"findings"`
	Severity    map[string]int `json:"severity"`
	RecentTasks []*Task        `json:"recent_tasks"`
}

type LabScenario struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Level       string       `json:"level"`
	Networks    []string     `json:"networks"`
	Services    []LabService `json:"services"`
	Status      string       `json:"status"`
	Compose     string       `json:"-"`
	WorkDir     string       `json:"-"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

type LabService struct {
	Name    string   `json:"name"`
	Role    string   `json:"role"`
	Image   string   `json:"image"`
	Ports   []string `json:"ports"`
	Targets []string `json:"targets"`
}

type Event struct {
	Type      string      `json:"type"`
	TaskID    string      `json:"task_id,omitempty"`
	ProjectID string      `json:"project_id,omitempty"`
	TS        time.Time   `json:"ts"`
	Data      interface{} `json:"data,omitempty"`
}
