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
	finished_at TEXT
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
	remediation TEXT NOT NULL DEFAULT '',
	next_step TEXT NOT NULL DEFAULT '',
	cvss REAL NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'open',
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
