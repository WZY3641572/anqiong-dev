CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'admin',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	client TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	authorization_basis TEXT NOT NULL DEFAULT '',
	authorized INTEGER NOT NULL DEFAULT 0,
	targets_json TEXT NOT NULL DEFAULT '[]',
	mandate_strength TEXT NOT NULL DEFAULT 'active',
	mandate_expires_at TEXT NOT NULL DEFAULT '',
	path_scoped INTEGER NOT NULL DEFAULT 0,
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tasks (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	name TEXT NOT NULL,
	mode TEXT NOT NULL DEFAULT 'full',
	status TEXT NOT NULL DEFAULT 'queued',
	stage TEXT NOT NULL DEFAULT '',
	progress INTEGER NOT NULL DEFAULT 0,
	options_json TEXT NOT NULL DEFAULT '{}',
	summary TEXT NOT NULL DEFAULT '',
	ai_summary TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	counts_json TEXT NOT NULL DEFAULT '{}',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	started_at TEXT,
	finished_at TEXT,
	tokens_prompt INTEGER NOT NULL DEFAULT 0,
	tokens_completion INTEGER NOT NULL DEFAULT 0,
	tokens_total INTEGER NOT NULL DEFAULT 0,
	ai_turns INTEGER NOT NULL DEFAULT 0,
	ai_tool_calls INTEGER NOT NULL DEFAULT 0,
	resume_cursor TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_tasks_project ON tasks(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS task_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id TEXT NOT NULL,
	level TEXT NOT NULL DEFAULT 'info',
	source TEXT NOT NULL DEFAULT 'engine',
	message TEXT NOT NULL,
	ts TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_logs_task ON task_logs(task_id, id);

CREATE TABLE IF NOT EXISTS task_attempts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL,
	tool TEXT NOT NULL,
	args TEXT NOT NULL DEFAULT '',
	result TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'ok',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_attempts_task ON task_attempts(task_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_attempts_project ON task_attempts(project_id, id DESC);

CREATE TABLE IF NOT EXISTS assets (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	value TEXT NOT NULL,
	host TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 0,
	url TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	tech_json TEXT NOT NULL DEFAULT '[]',
	meta_json TEXT NOT NULL DEFAULT '{}',
	first_seen TEXT NOT NULL,
	last_seen TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_assets_unique ON assets(project_id, kind, value);
CREATE INDEX IF NOT EXISTS idx_assets_task ON assets(task_id);

CREATE TABLE IF NOT EXISTS findings (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL,
	asset_id TEXT NOT NULL DEFAULT '',
	check_id TEXT NOT NULL,
	title TEXT NOT NULL,
	severity TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	evidence TEXT NOT NULL DEFAULT '',
	request TEXT NOT NULL DEFAULT '',
	response TEXT NOT NULL DEFAULT '',
	evidence_hash TEXT NOT NULL DEFAULT '',
	remediation TEXT NOT NULL DEFAULT '',
	next_step TEXT NOT NULL DEFAULT '',
	cvss REAL NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'open',
	review_status TEXT NOT NULL DEFAULT 'pending',
	review_note TEXT NOT NULL DEFAULT '',
	reviewed_by TEXT NOT NULL DEFAULT '',
	reviewed_at TEXT NOT NULL DEFAULT '',
	review_request TEXT NOT NULL DEFAULT '',
	review_response TEXT NOT NULL DEFAULT '',
	review_negative_control TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_findings_unique ON findings(project_id, check_id, url, title);
CREATE INDEX IF NOT EXISTS idx_findings_task ON findings(task_id);

CREATE TABLE IF NOT EXISTS reports (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL,
	title TEXT NOT NULL,
	format TEXT NOT NULL DEFAULT 'markdown',
	content TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS providers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'openai',
    base_url TEXT NOT NULL,
    model TEXT NOT NULL,
    api_key_enc TEXT NOT NULL DEFAULT '',
    temperature REAL NOT NULL DEFAULT 0.2,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS conversations (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL DEFAULT '新对话',
    project_id TEXT NOT NULL DEFAULT '',
    provider_id TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_conversations_updated ON conversations(updated_at DESC);

CREATE TABLE IF NOT EXISTS chat_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id TEXT NOT NULL,
    role TEXT NOT NULL,
    content TEXT NOT NULL DEFAULT '',
    meta_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_chat_messages_conversation ON chat_messages(conversation_id, id);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	target TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	ts TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_logs(id DESC);

CREATE TABLE IF NOT EXISTS scope_denials (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id TEXT NOT NULL DEFAULT '',
	method TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	ts TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_scope_denials_task ON scope_denials(task_id, id);

CREATE TABLE IF NOT EXISTS awareness_campaigns (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	name TEXT NOT NULL,
	subject TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	template TEXT NOT NULL DEFAULT 'notice',
	base_url TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'ready',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_awareness_campaigns_project ON awareness_campaigns(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS awareness_targets (
	id TEXT PRIMARY KEY,
	campaign_id TEXT NOT NULL,
	email TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	department TEXT NOT NULL DEFAULT '',
	token TEXT NOT NULL UNIQUE,
	clicked_at TEXT,
	reported_at TEXT,
	created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_awareness_targets_unique ON awareness_targets(campaign_id, email);
CREATE INDEX IF NOT EXISTS idx_awareness_targets_campaign ON awareness_targets(campaign_id);

CREATE TABLE IF NOT EXISTS awareness_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	campaign_id TEXT NOT NULL,
	target_id TEXT NOT NULL,
	type TEXT NOT NULL,
	ip_hash TEXT NOT NULL DEFAULT '',
	ua_hash TEXT NOT NULL DEFAULT '',
	ts TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_awareness_events_unique ON awareness_events(target_id, type);
CREATE INDEX IF NOT EXISTS idx_awareness_events_campaign ON awareness_events(campaign_id, id);

CREATE TABLE IF NOT EXISTS chains (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL DEFAULT '',
	finding_id TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	depth INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'open',
	close_reason TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	closed_at TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_chains_finding ON chains(finding_id) WHERE finding_id <> '';
CREATE INDEX IF NOT EXISTS idx_chains_project ON chains(project_id, status);

CREATE TABLE IF NOT EXISTS chain_attempts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	chain_id TEXT NOT NULL,
	depth INTEGER NOT NULL DEFAULT 0,
	payload TEXT NOT NULL DEFAULT '',
	evidence TEXT NOT NULL DEFAULT '',
	verdict TEXT NOT NULL DEFAULT 'unclear',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_chain_attempts_chain ON chain_attempts(chain_id, id);

CREATE TABLE IF NOT EXISTS lab_scenarios (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	level TEXT NOT NULL DEFAULT 'basic',
	networks_json TEXT NOT NULL DEFAULT '[]',
	services_json TEXT NOT NULL DEFAULT '[]',
	compose TEXT NOT NULL DEFAULT '',
	work_dir TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'stopped',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS facts (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL DEFAULT '',
	statement TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT '',
	confidence TEXT NOT NULL DEFAULT 'medium',
	status TEXT NOT NULL DEFAULT 'observed',
	evidence TEXT NOT NULL DEFAULT '',
	version INTEGER NOT NULL DEFAULT 1,
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_facts_project ON facts(project_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_facts_task ON facts(task_id);

CREATE TABLE IF NOT EXISTS capabilities (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'other',
	identity TEXT NOT NULL DEFAULT '',
	entry TEXT NOT NULL DEFAULT '',
	evidence TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active',
	expires_at TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_capabilities_project ON capabilities(project_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_capabilities_task ON capabilities(task_id);

CREATE TABLE IF NOT EXISTS intents (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	action TEXT NOT NULL DEFAULT '',
	precondition TEXT NOT NULL DEFAULT '',
	stop_condition TEXT NOT NULL DEFAULT '',
	negative_control TEXT NOT NULL DEFAULT '',
	requires_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'planned',
	blocked_reason TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_intents_project ON intents(project_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_intents_task ON intents(task_id);

-- 任务总览：指挥员在任务运行中追加的短句目标/约束，以及 Agent 自行拆出的子任务。
CREATE TABLE IF NOT EXISTS task_goals (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	task_id TEXT NOT NULL,
	text TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'goal',
	status TEXT NOT NULL DEFAULT 'pending',
	source TEXT NOT NULL DEFAULT 'user',
	note TEXT NOT NULL DEFAULT '',
	ref TEXT NOT NULL DEFAULT '',
	sort INTEGER NOT NULL DEFAULT 0,
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_task_goals_task ON task_goals(task_id, sort, created_at);

-- 赛事域：外部比赛上下文、VPN 配置、题目、flag 提交与聊天附件。
CREATE TABLE IF NOT EXISTS competitions (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	platform TEXT NOT NULL DEFAULT '',
	project_id TEXT NOT NULL DEFAULT '',
	api_base TEXT NOT NULL DEFAULT '',
	api_token_enc TEXT NOT NULL DEFAULT '',
	token_header TEXT NOT NULL DEFAULT 'Authorization',
	token_prefix TEXT NOT NULL DEFAULT 'Bearer',
	list_path TEXT NOT NULL DEFAULT '',
	start_path TEXT NOT NULL DEFAULT '',
	submit_path TEXT NOT NULL DEFAULT '',
	submit_method TEXT NOT NULL DEFAULT 'POST',
	submit_content_type TEXT NOT NULL DEFAULT 'application/json',
	submit_body TEXT NOT NULL DEFAULT '',
	submit_success_field TEXT NOT NULL DEFAULT '',
	submit_success_value TEXT NOT NULL DEFAULT '',
	flag_format TEXT NOT NULL DEFAULT '',
	guide_text TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'ready',
	vpn_profile_id TEXT NOT NULL DEFAULT '',
	vpn_status TEXT NOT NULL DEFAULT 'stopped',
	vpn_remote TEXT NOT NULL DEFAULT '',
	vpn_cidr TEXT NOT NULL DEFAULT '',
	vpn_connected_at TEXT NOT NULL DEFAULT '',
	vpn_last_error TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_competitions_updated ON competitions(updated_at DESC);

CREATE TABLE IF NOT EXISTS vpn_profiles (
	id TEXT PRIMARY KEY,
	competition_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	remote_host TEXT NOT NULL DEFAULT '',
	remote_port INTEGER NOT NULL DEFAULT 0,
	protocol TEXT NOT NULL DEFAULT '',
	cidr TEXT NOT NULL DEFAULT '',
	config_enc TEXT NOT NULL DEFAULT '',
	credentials_enc TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'stopped',
	last_error TEXT NOT NULL DEFAULT '',
	connected_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_vpn_profiles_competition ON vpn_profiles(competition_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS competition_challenges (
	id TEXT PRIMARY KEY,
	competition_id TEXT NOT NULL,
	external_id TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT '',
	difficulty TEXT NOT NULL DEFAULT '',
	points INTEGER NOT NULL DEFAULT 0,
	flag_count INTEGER NOT NULL DEFAULT 1,
	correct_flag_count INTEGER NOT NULL DEFAULT 0,
	description TEXT NOT NULL DEFAULT '',
	target TEXT NOT NULL DEFAULT '',
	flag_format TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'imported',
	container_id TEXT NOT NULL DEFAULT '',
	task_id TEXT NOT NULL DEFAULT '',
	project_id TEXT NOT NULL DEFAULT '',
	flag_preview TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_competition_challenges_external ON competition_challenges(competition_id, external_id);
CREATE INDEX IF NOT EXISTS idx_competition_challenges_status ON competition_challenges(competition_id, status);

CREATE TABLE IF NOT EXISTS competition_submissions (
	id TEXT PRIMARY KEY,
	competition_id TEXT NOT NULL,
	challenge_id TEXT NOT NULL,
	flag_preview TEXT NOT NULL DEFAULT '',
	flag_hash TEXT NOT NULL DEFAULT '',
	verdict TEXT NOT NULL DEFAULT 'unknown',
	message TEXT NOT NULL DEFAULT '',
	http_status INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_competition_submissions_challenge ON competition_submissions(challenge_id, created_at DESC);

CREATE TABLE IF NOT EXISTS chat_attachments (
	id TEXT PRIMARY KEY,
	conversation_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'text',
	content TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_chat_attachments_conversation ON chat_attachments(conversation_id, created_at DESC);

-- API Token：scoped Bearer token，供 CI/CD 与外部集成调用。
-- 仅保存 token 的哈希（与会话同一 hashToken 算法），明文只在创建时返回一次。
CREATE TABLE IF NOT EXISTS api_tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	prefix TEXT NOT NULL DEFAULT '',
	scope TEXT NOT NULL DEFAULT 'read',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_used_at TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL DEFAULT '',
	revoked INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_api_tokens_hash ON api_tokens(token_hash);
