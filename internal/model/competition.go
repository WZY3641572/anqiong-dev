package model

import "time"

const (
	CompetitionDraftState = "draft"
	CompetitionReady      = "ready"
	CompetitionRunning    = "running"
	CompetitionDone       = "done"
	CompetitionFailed     = "failed"
)

const (
	VPNStopped  = "stopped"
	VPNStarting = "starting"
	VPNRunning  = "running"
	VPNError    = "error"
)

const (
	ChallengeImported = "imported"
	ChallengeStarting = "starting"
	ChallengeRunning  = "running"
	ChallengeSolving  = "solving"
	ChallengeSolved   = "solved"
	ChallengeFailed   = "failed"
)

const (
	SubmissionAccepted  = "accepted"
	SubmissionDuplicate = "duplicate"
	SubmissionRejected  = "rejected"
	SubmissionUnknown   = "unknown"
)

// Competition 是一场外部赛事在黯穹里的运行上下文。
// APIToken 不进入 JSON，也不落明文；持久化时使用 AES-GCM。
type Competition struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	Platform           string     `json:"platform"`
	ProjectID          string     `json:"project_id"`
	ProjectName        string     `json:"project_name,omitempty"`
	APIBase            string     `json:"api_base"`
	APITokenSet        bool       `json:"api_token_set"`
	TokenHeader        string     `json:"token_header"`
	TokenPrefix        string     `json:"token_prefix"`
	ListPath           string     `json:"list_path"`
	StartPath          string     `json:"start_path"`
	SubmitPath         string     `json:"submit_path"`
	SubmitMethod       string     `json:"submit_method"`
	SubmitContentType  string     `json:"submit_content_type"`
	SubmitBody         string     `json:"submit_body"`
	SubmitSuccessField string     `json:"submit_success_field"`
	SubmitSuccessValue string     `json:"submit_success_value"`
	FlagFormat         string     `json:"flag_format"`
	GuideText          string     `json:"guide_text"`
	Status             string     `json:"status"`
	VPNProfileID       string     `json:"vpn_profile_id"`
	VPNStatus          string     `json:"vpn_status"`
	VPNRemote          string     `json:"vpn_remote"`
	VPNCIDR            string     `json:"vpn_cidr"`
	VPNConnectedAt     *time.Time `json:"vpn_connected_at,omitempty"`
	VPNLastError       string     `json:"vpn_last_error"`
	ChallengeCount     int        `json:"challenge_count"`
	SolvedCount        int        `json:"solved_count"`
	Score              int        `json:"score"`
	CreatedBy          string     `json:"created_by"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// CompetitionSecret 仅用于服务端调用赛事平台与提交 flag。
type CompetitionSecret struct {
	Competition
	APIToken string
}

// VPNProfile 是一份 .ovpn 的平台内副本。
// 原始配置与可能出现的账号密码都只保存密文；运行时文件在数据目录下。
type VPNProfile struct {
	ID            string     `json:"id"`
	CompetitionID string     `json:"competition_id"`
	Name          string     `json:"name"`
	RemoteHost    string     `json:"remote_host"`
	RemotePort    int        `json:"remote_port"`
	Protocol      string     `json:"protocol"`
	CIDR          string     `json:"cidr"`
	Status        string     `json:"status"`
	LastError     string     `json:"last_error"`
	ConnectedAt   *time.Time `json:"connected_at,omitempty"`
	HasConfig     bool       `json:"has_config"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type CompetitionChallenge struct {
	ID            string    `json:"id"`
	CompetitionID string    `json:"competition_id"`
	ExternalID    string    `json:"external_id"`
	Title         string    `json:"title"`
	Category      string    `json:"category"`
	Difficulty    string    `json:"difficulty"`
	Points        int       `json:"points"`
	FlagCount     int       `json:"flag_count"`
	AcceptedFlags int       `json:"correct_flag_count"`
	Description   string    `json:"description"`
	Target        string    `json:"target"`
	FlagFormat    string    `json:"flag_format"`
	Status        string    `json:"status"`
	ContainerID   string    `json:"container_id"`
	TaskID        string    `json:"task_id"`
	ProjectID     string    `json:"project_id"`
	FlagPreview   string    `json:"flag_preview"`
	LastError     string    `json:"last_error"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type CompetitionSubmission struct {
	ID            string    `json:"id"`
	CompetitionID string    `json:"competition_id"`
	ChallengeID   string    `json:"challenge_id"`
	FlagPreview   string    `json:"flag_preview"`
	FlagHash      string    `json:"-"`
	Verdict       string    `json:"verdict"`
	Message       string    `json:"message"`
	HTTPStatus    int       `json:"http_status"`
	CreatedAt     time.Time `json:"created_at"`
}

// CompetitionDraft 是 AI 从准考证/指南中抽取出的候选配置。
// 不直接落库，先由用户确认或服务端校验。
type CompetitionDraft struct {
	Name               string `json:"name"`
	Platform           string `json:"platform"`
	APIBase            string `json:"api_base"`
	APIToken           string `json:"api_token"`
	TokenHeader        string `json:"token_header"`
	TokenPrefix        string `json:"token_prefix"`
	ListPath           string `json:"list_path"`
	StartPath          string `json:"start_path"`
	SubmitPath         string `json:"submit_path"`
	SubmitMethod       string `json:"submit_method"`
	SubmitContentType  string `json:"submit_content_type"`
	SubmitBody         string `json:"submit_body"`
	SubmitSuccessField string `json:"submit_success_field"`
	SubmitSuccessValue string `json:"submit_success_value"`
	FlagFormat         string `json:"flag_format"`
	CIDR               string `json:"cidr"`
	GuideText          string `json:"guide_text"`
	// Targets 是无头任务文件直接提供的初始目标；有 challenges 时仍会和
	// challenge target 合并去重。
	Targets            []string                    `json:"targets,omitempty"`
	AuthorizationBasis string                      `json:"authorization_basis,omitempty"`
	Challenges         []CompetitionChallengeDraft `json:"challenges"`
}

type CompetitionChallengeDraft struct {
	ExternalID  string `json:"external_id"`
	Title       string `json:"title"`
	Category    string `json:"category"`
	Difficulty  string `json:"difficulty"`
	Points      int    `json:"points"`
	Description string `json:"description"`
	Target      string `json:"target"`
	FlagFormat  string `json:"flag_format"`
}

type ChatAttachment struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id"`
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	Content        string    `json:"content,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}
