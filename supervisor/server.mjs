'use strict';

import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(__dirname, '..');
const PORT = parseInt(process.env.SUPERVISOR_PORT || '8792', 10);
const CONFIG_PATH = process.env.SUPERVISOR_CONFIG || path.join(ROOT, 'data', 'supervisor.json');
const STATE_PATH = process.env.SUPERVISOR_STATE || path.join(ROOT, 'data', 'supervisor-state.json');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const DEFAULT = {
  base_url: 'http://127.0.0.1:8787',
  username: '',
  password: '',
  poll_ms: 5000,
  stall_ms: 600000,
  max_restarts: 3,
  restart_interrupted: true
};

let cfg = Object.assign({}, DEFAULT);
try {
  if (fs.existsSync(CONFIG_PATH)) cfg = Object.assign(cfg, JSON.parse(fs.readFileSync(CONFIG_PATH, 'utf8')));
} catch (e) { console.error('[supervisor] config:', e.message); }
cfg.base_url = String(cfg.base_url || '').replace(/\/+$/, '');
cfg.poll_ms = Math.max(2000, parseInt(cfg.poll_ms, 10) || 5000);
cfg.stall_ms = Math.max(60000, parseInt(cfg.stall_ms, 10) || 600000);
cfg.max_restarts = Math.max(0, parseInt(cfg.max_restarts, 10) || 3);

let cookie = '';
let lastError = '';
let lastPoll = null;
let polling = false;
let restarts = 0;
let events = [];
let tasks = {};

function logEvent(kind, text, taskId) {
  const e = { ts: new Date().toISOString(), kind, text, task_id: taskId || '' };
  events.unshift(e);
  events = events.slice(0, 200);
  console.log('[supervisor]', kind, text, taskId || '');
}

function loadState() {
  try {
    if (!fs.existsSync(STATE_PATH)) return;
    const s = JSON.parse(fs.readFileSync(STATE_PATH, 'utf8'));
    tasks = s.tasks || {};
    restarts = s.restarts || 0;
    events = s.events || [];
  } catch (_) {}
}
function saveState() {
  try {
    fs.mkdirSync(path.dirname(STATE_PATH), { recursive: true });
    fs.writeFileSync(STATE_PATH, JSON.stringify({ tasks, restarts, events, updated_at: new Date().toISOString() }, null, 2));
  } catch (_) {}
}

async function login() {
  if (!cfg.username || !cfg.password) throw new Error('supervisor.json 未配置 username/password');
  const res = await fetch(cfg.base_url + '/api/login', {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin: cfg.base_url },
    body: JSON.stringify({ username: cfg.username, password: cfg.password })
  });
  if (!res.ok) throw new Error('login ' + res.status + ': ' + (await res.text()).slice(0, 200));
  const raw = res.headers.get('set-cookie') || '';
  const m = raw.match(/anqiong_session=([^;]+)/);
  if (!m) throw new Error('login response has no session cookie');
  cookie = 'anqiong_session=' + m[1];
  lastError = '';
}

async function api(pathname, options = {}) {
  const opts = Object.assign({}, options);
  opts.headers = Object.assign({}, options.headers || {}, { cookie });
  if (opts.body && typeof opts.body !== 'string') {
    opts.headers['content-type'] = 'application/json';
    opts.body = JSON.stringify(opts.body);
  }
  if (opts.method && opts.method !== 'GET') opts.headers.origin = cfg.base_url;
  let res = await fetch(cfg.base_url + pathname, opts);
  if (res.status === 401) {
    await login();
    opts.headers.cookie = cookie;
    res = await fetch(cfg.base_url + pathname, opts);
  }
  if (!res.ok) throw new Error(pathname + ' -> ' + res.status + ': ' + (await res.text()).slice(0, 200));
  const ct = res.headers.get('content-type') || '';
  return ct.includes('json') ? res.json() : res.text();
}

function interrupted(t) {
  const text = ((t.error || '') + ' ' + (t.summary || '')).toLowerCase();
  return /服务重启|任务中断|任务执行异常|panic/.test(text);
}

async function restartTask(t, st, reason) {
  if (!st) st = tasks[t.id] = { root: t.id, attempts: 0 };
  if (st.blocked) return false;
  if (st.restarting_at && Date.now() - st.restarting_at < 30000) return false;
  if ((st.attempts || 0) >= cfg.max_restarts) {
    st.blocked = true;
    st.last_action = 'blocked: max attempts';
    saveState();
    logEvent('blocked', '达到最大自动重启次数，停止拉起', t.id);
    return false;
  }
  st.restarting_at = Date.now();
  try {
    if (t.status === 'running') {
      await api('/api/tasks/' + t.id + '/stop', { method: 'POST' });
      await sleep(500);
    }
    const nt = await api('/api/tasks/' + t.id + '/restart', { method: 'POST' });
    if (!nt || !nt.id) throw new Error('restart returned no task');
    restarts++;
    st.handled = true;
    st.last_action = 'restarted -> ' + nt.id + ' (' + reason + ')';
    st.restarted_at = Date.now();
    tasks[nt.id] = {
      root: st.root || t.id,
      parent: t.id,
      attempts: (st.attempts || 0) + 1,
      last_log_id: 0,
      last_log_at: Date.now(),
      last_action: 'auto-started (' + reason + ')',
      created_at: Date.now()
    };
    saveState();
    logEvent('restart', '自动拉起: ' + t.name + ' -> ' + nt.id + ' (' + reason + ')', t.id);
    return true;
  } catch (e) {
    st.last_action = 'restart failed: ' + e.message;
    lastError = e.message;
    saveState();
    logEvent('error', '拉起失败: ' + e.message, t.id);
    return false;
  } finally {
    st.restarting_at = 0;
  }
}

async function checkRunning(t) {
  let st = tasks[t.id];
  if (!st) {
    st = tasks[t.id] = { root: t.id, attempts: 0, last_log_id: 0, last_log_at: Date.now(), last_action: 'watching' };
  }
  st.status = t.status;
  st.stage = t.stage;
  st.progress = t.progress;
  st.name = t.name;
  st.project_id = t.project_id;
  st.seen_at = Date.now();
  try {
    const logs = await api('/api/tasks/' + t.id + '/logs?after=' + (st.last_log_id || 0) + '&limit=1000');
    if (Array.isArray(logs) && logs.length) {
      st.last_log_id = logs[logs.length - 1].id;
      st.last_log_at = Date.now();
    }
  } catch (_) {}
  if (Date.now() - (st.last_log_at || 0) > cfg.stall_ms) {
    await restartTask(t, st, 'stalled');
  }
}

async function poll() {
  if (polling) return;
  polling = true;
  try {
    if (!cookie) await login();
    const list = await api('/api/tasks?limit=200');
    lastPoll = new Date().toISOString();
    lastError = '';
    for (const t of list || []) {
      if (!t || !t.id) continue;
      if (t.status === 'running') {
        await checkRunning(t);
      } else {
        const st = tasks[t.id] || (tasks[t.id] = { root: t.id, attempts: 0 });
        st.status = t.status;
        st.stage = t.stage;
        st.progress = t.progress;
        st.name = t.name;
        st.seen_at = Date.now();
        if (t.status === 'queued' && !st.handled) {
          const born = Date.parse(t.created_at || '');
          if (born && Date.now() - born > cfg.stall_ms) {
            await restartTask(t, st, 'queued-stale');
          }
          continue;
        }
        if (t.status === 'failed' && cfg.restart_interrupted && interrupted(t) && !st.handled) {
          await restartTask(t, st, 'interrupted');
        }
      }
    }
    saveState();
  } catch (e) {
    lastError = e.message;
    if (/401|login|session/i.test(e.message)) cookie = '';
    logEvent('error', e.message);
  } finally {
    polling = false;
  }
}

function publicStatus() {
  const list = Object.values(tasks).sort((a, b) => (b.seen_at || 0) - (a.seen_at || 0));
  return {
    ok: !!lastPoll && !lastError,
    base_url: cfg.base_url,
    username: cfg.username,
    poll_ms: cfg.poll_ms,
    stall_ms: cfg.stall_ms,
    max_restarts: cfg.max_restarts,
    last_poll: lastPoll,
    last_error: lastError,
    restarts,
    events: events.slice(0, 50),
    tasks: list
  };
}

const HTML = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>ANQIONG SUPERVISOR</title>
<style>body{margin:0;background:#05080f;color:#dce9fb;font:13px/1.6 "Microsoft YaHei",system-ui,sans-serif;padding:18px}
h1{font-size:18px;color:#22d3ee;margin:0 0 10px}pre{background:#08111d;border:1px solid #1b2a3f;border-radius:10px;padding:14px;overflow:auto;font:12px Consolas,monospace;color:#bcd6f2}</style></head>
<body><h1>ANQIONG SUPERVISOR</h1><div>自动拉起中断/卡死任务；状态页在平台「任务守护」。</div><pre id="s">loading...</pre>
<script>setInterval(async()=>{const r=await fetch('/api/status');document.getElementById('s').textContent=JSON.stringify(await r.json(),null,2)},3000);</script></body></html>`;

const server = http.createServer(async (req, res) => {
  const u = new URL(req.url, 'http://127.0.0.1:' + PORT);
  if (req.method === 'GET' && (u.pathname === '/' || u.pathname === '/index.html')) {
    const b = Buffer.from(HTML);
    res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'content-length': b.length, 'cache-control': 'no-store' });
    return res.end(b);
  }
  if (req.method === 'GET' && u.pathname === '/api/status') {
    const b = Buffer.from(JSON.stringify(publicStatus()));
    res.writeHead(200, { 'content-type': 'application/json; charset=utf-8', 'content-length': b.length, 'cache-control': 'no-store' });
    return res.end(b);
  }
  if (req.method === 'POST' && u.pathname === '/api/poll') {
    await poll();
    const b = Buffer.from(JSON.stringify(publicStatus()));
    res.writeHead(200, { 'content-type': 'application/json; charset=utf-8', 'content-length': b.length, 'cache-control': 'no-store' });
    return res.end(b);
  }
  res.writeHead(404, { 'content-type': 'text/plain' }); res.end('not found');
});

loadState();
server.listen(PORT, '127.0.0.1', () => {
  console.log('[supervisor] http://127.0.0.1:' + PORT + ' -> ' + cfg.base_url);
  poll();
  setInterval(poll, cfg.poll_ms);
});
