'use strict';

import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import net from 'node:net';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(__dirname, '..');
const PORT = parseInt(process.env.LAB_STUDIO_PORT || '8793', 10);
const DATA_DIR = process.env.LAB_STUDIO_DATA || path.join(ROOT, 'data', 'generated-labs');
const CONFIG_PATH = path.join(ROOT, 'data', 'supervisor.json');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const RUNNING_FILE = path.join(DATA_DIR, '.running.json');
const TEST_MODE = process.env.LAB_STUDIO_TEST === '1';
const DIRECT_HOST = process.env.LAB_DIRECT_HOST || '127.0.0.1';
const PLATFORM_HOST = process.env.LAB_PLATFORM_HOST || DIRECT_HOST;
const LAB_BIND = process.env.LAB_BIND || '127.0.0.1';
const platformTargets = (targets) => targets.map(t => String(t).replace(/127\.0\.0\.1/g, PLATFORM_HOST));

async function authOK(req) {
  if (TEST_MODE) return true;
  const raw = req.headers.cookie || '';
  if (!raw.includes('anqiong_session=')) return false;
  try {
    const r = await fetch(cfg.auth_base_url + '/api/me', { headers: { cookie: raw } });
    return r.ok;
  } catch (_) { return false; }
}
const ID_RE = /^[A-Za-z0-9_]{1,80}$/;

function assertId(id) {
  if (!ID_RE.test(String(id || ''))) throw new Error('invalid lab id');
  return id;
}
function labDir(id) { return path.join(DATA_DIR, assertId(id)); }
function escHtml(v) {
  return String(v == null ? '' : v).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
function portFree(port) {
  return new Promise((resolve) => {
    const srv = net.createServer();
    srv.once('error', () => resolve(false));
    srv.once('listening', () => srv.close(() => resolve(true)));
    srv.listen(port, '127.0.0.1');
  });
}
function tcpProbe(port, payload, timeout = 3000) {
  return new Promise((resolve) => {
    let done = false;
    const finish = (v) => { if (done) return; done = true; try { sock.destroy(); } catch (_) {} resolve(v); };
    const sock = net.createConnection({ host: DIRECT_HOST, port });
    sock.once('connect', () => { if (payload) sock.write(payload); });
    sock.on('data', (d) => finish({ ok: true, banner: d.toString('utf8').replace(/\0/g, ' ').trim() }));
    sock.on('error', (e) => finish({ ok: false, error: e.message }));
    setTimeout(() => finish({ ok: false, error: 'timeout' }), timeout);
  });
}
function saveRunning() {
  try {
    const out = {};
    for (const [id, v] of running) out[id] = { pids: v.procs.map(p => p.pid).filter(Boolean), port: v.port, started: v.started };
    fs.writeFileSync(RUNNING_FILE, JSON.stringify(out, null, 2));
  } catch (_) {}
}
function loadRunning() {
  try {
    if (!fs.existsSync(RUNNING_FILE)) return;
    const data = JSON.parse(fs.readFileSync(RUNNING_FILE, 'utf8'));
    for (const [id, v] of Object.entries(data)) {
      if (!ID_RE.test(id)) continue;
      const alive = (v.pids || []).filter(pid => { try { process.kill(pid, 0); return true; } catch (_) { return false; } });
      if (alive.length) {
        running.set(id, { procs: alive.map(pid => ({ pid, kill: () => { try { process.kill(pid); } catch (_) {} }, killed: false })), port: v.port, started: v.started, adopted: true });
      }
    }
  } catch (_) {}
}

const MODULES = {
  weak_auth:    { checkId: 'weak_form_login', sev: 'high',   label: '后台表单弱口令' },
  basic_auth:   { checkId: 'weak_basic',      sev: 'critical', label: 'HTTP Basic 弱口令' },
  sqli:         { checkId: 'sqli_error',      sev: 'high',   label: '报错型 SQL 注入' },
  traversal:    { checkId: 'path_traversal',  sev: 'high',   label: '路径穿越 / 任意文件读取' },
  git:          { checkId: 'git_exposure',    sev: 'high',   label: 'Git 源码仓库泄露' },
  env:          { checkId: 'env_exposure',    sev: 'high',   label: '环境变量泄露 (.env)' },
  backup:       { checkId: 'backup_files',    sev: 'high',   label: '备份文件暴露' },
  xss:          { checkId: 'reflected_xss',   sev: 'medium', label: '反射型 XSS' },
  open_redirect:{ checkId: 'open_redirect',   sev: 'medium', label: '开放重定向' },
  cors:         { checkId: 'cors',            sev: 'medium', label: 'CORS 配置缺陷' },
  admin_panel:  { checkId: 'admin_panel',     sev: 'low',    label: '管理入口暴露' },
  headers:      { checkId: 'security_headers',sev: 'low',    label: '安全响应头缺失' },
  api_docs:     { checkId: 'swagger',         sev: 'medium', label: 'API 文档暴露' },
  graphql:      { checkId: 'graphql',         sev: 'medium', label: 'GraphQL 暴露' },
  dir_listing:  { checkId: 'dir_listing',     sev: 'medium', label: '目录浏览' },
  cookies:      { checkId: 'security_cookies',sev: 'low',    label: 'Cookie 安全属性缺失' },
};

const ALL_MODULE_KEYS = Object.keys(MODULES);

const PRESETS = {
  web_basic:  { label: 'Web 基础（弱口令 + 信息泄露）', modules: ['weak_auth','git','env','backup','admin_panel','headers','cookies'] },
  web_full:   { label: 'Web 全链（弱口令 + SQLi + 穿越 + XSS + CORS）', modules: ['weak_auth','sqli','traversal','xss','open_redirect','cors','headers','admin_panel'] },
  infra:      { label: '基础设施（Git 泄露 + Basic + API 文档 + GraphQL）', modules: ['basic_auth','git','env','api_docs','graphql','admin_panel'] },
  mixed:      { label: '混合（全部常见模块）', modules: ALL_MODULE_KEYS },
};

const SERVICE_TYPES = {
  redis:         { port: 6379, protocol: 'tcp',  banner: 'REDIS',   sev: 'critical', label: 'Redis 未授权访问', checkId: 'redis_unauth' },
  elasticsearch: { port: 9200, protocol: 'http', banner: 'ES',      sev: 'high',     label: 'Elasticsearch 未授权', checkId: 'elasticsearch' },
  docker_api:    { port: 2375, protocol: 'http', banner: 'DOCKER',  sev: 'critical', label: 'Docker API 未授权', checkId: 'docker_api' },
  mysql:         { port: 3306, protocol: 'tcp',  banner: 'MYSQL',   sev: 'high',     label: 'MySQL 弱口令', checkId: 'mysql_weak' },
  ssh:           { port: 22,   protocol: 'tcp',  banner: 'SSH',     sev: 'info',     label: 'SSH 服务暴露', checkId: 'ssh_exposed' },
  ftp:           { port: 21,   protocol: 'tcp',  banner: 'FTP',     sev: 'medium',   label: 'FTP 匿名登录', checkId: 'ftp_anon' },
  web:           { port: 80,   protocol: 'http', banner: 'WEB',     sev: 'medium',   label: 'Web 服务', checkId: 'admin_panel' },
};

const NETWORK_PRESETS = {
  simple_dmz: {
    label: '简单 DMZ（Web + Redis + Docker）',
    hosts: [
      { name: 'DMZ-Web', role: 'web', flags: true, modules: ['weak_auth','sqli','headers','admin_panel'] },
      { name: 'Internal-Cache', role: 'redis', flags: true },
      { name: 'Internal-Docker', role: 'docker_api', flags: true },
    ]
  },
  full_network: {
    label: '完整网络（DMZ + 内网服务 + 核心区）',
    hosts: [
      { name: 'DMZ-Web', role: 'web', flags: true, modules: ['weak_auth','sqli','traversal','headers','admin_panel'] },
      { name: 'DMZ-Admin', role: 'admin', flags: true, modules: ['basic_auth'] },
      { name: 'Internal-Redis', role: 'redis', flags: true },
      { name: 'Internal-ES', role: 'elasticsearch', flags: true },
      { name: 'Internal-MySQL', role: 'mysql', flags: true },
      { name: 'Core-Docker', role: 'docker_api', flags: true },
      { name: 'DMZ-FTP', role: 'ftp', flags: true },
    ]
  },
  services_only: {
    label: '服务靶场（Redis + ES + Docker + MySQL + SSH + FTP）',
    hosts: [
      { name: 'Redis', role: 'redis', flags: true },
      { name: 'Elasticsearch', role: 'elasticsearch', flags: true },
      { name: 'Docker-API', role: 'docker_api', flags: true },
      { name: 'MySQL', role: 'mysql', flags: true },
      { name: 'SSH', role: 'ssh', flags: false },
      { name: 'FTP', role: 'ftp', flags: true },
    ]
  },
};

let cfg = {};
try { if (fs.existsSync(CONFIG_PATH)) cfg = JSON.parse(fs.readFileSync(CONFIG_PATH, 'utf8')); } catch (_) {}
cfg.base_url = (process.env.LAB_STUDIO_BASE || cfg.base_url || 'http://127.0.0.1:8787').replace(/\/+$/, '');
cfg.auth_base_url = (process.env.LAB_STUDIO_AUTH_BASE || cfg.base_url).replace(/\/+$/, '');
let cookie = '';
let lastError = '';
let running = new Map(); // labId -> { procs: [], port: null }
let jobs = new Map(); // jobId -> { id, labId, status, result, error, started, finished }

function log(...args) { console.log('[lab-studio]', ...args); }

async function login() {
  if (!cfg.username || !cfg.password) throw new Error('supervisor.json 未配置账号');
  const res = await fetch(cfg.base_url + '/api/login', {
    method: 'POST', headers: { 'content-type': 'application/json', origin: cfg.base_url },
    body: JSON.stringify({ username: cfg.username, password: cfg.password })
  });
  if (!res.ok) throw new Error('login ' + res.status);
  const raw = res.headers.get('set-cookie') || '';
  const m = raw.match(/anqiong_session=([^;]+)/);
  if (!m) throw new Error('no session cookie');
  cookie = 'anqiong_session=' + m[1];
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
  if (!res.ok) throw new Error(pathname + ' -> ' + res.status);
  const ct = res.headers.get('content-type') || '';
  return ct.includes('json') ? res.json() : res.text();
}

function hash(s) {
  let h = 0;
  for (let i = 0; i < s.length; i++) { h = ((h << 5) - h + s.charCodeAt(i)) | 0; }
  return Math.abs(h).toString(16).slice(0, 12);
}

function genFlags(id, modules) {
  const flags = [];
  const base = hash(id + modules.join(','));
  if (modules.includes('weak_auth')) flags.push({ id: 'flag_1', label: '登录后台', value: `FLAG{${base}a1}`, location: '/dashboard' });
  if (modules.includes('sqli')) flags.push({ id: 'flag_2', label: 'SQL 注入获取数据', value: `FLAG{${base}b2}`, location: '/search?q=' });
  if (modules.includes('traversal')) flags.push({ id: 'flag_3', label: '路径穿越读取 flag', value: `FLAG{${base}c3}`, location: '/download?file=' });
  if (modules.includes('basic_auth')) flags.push({ id: 'flag_4', label: 'Basic 弱口令进入管理', value: `FLAG{${base}d4}`, location: '/flag' });
  if (modules.includes('env')) flags.push({ id: 'flag_5', label: '.env 泄露 flag', value: `FLAG{${base}e5}`, location: '/.env' });
  if (modules.includes('backup')) flags.push({ id: 'flag_6', label: '备份文件中的 flag', value: `FLAG{${base}f6}`, location: '/backup.sql' });
  return flags;
}

function parsePrompt(prompt) {
  const p = prompt || '';
  const lower = p.toLowerCase();
  const out = new Set();
  if (p.includes('弱口令') || p.includes('弱密码') || lower.includes('weak') && lower.includes('pass')) out.add('weak_auth');
  if (p.includes('注入') || p.includes('sql') || lower.includes('inject')) out.add('sqli');
  if (p.includes('穿越') || p.includes('遍历') || lower.includes('traversal')) out.add('traversal');
  if (lower.includes('git') || p.includes('源码')) out.add('git');
  if (p.includes('.env') || p.includes('环境变量') || p.includes('泄露')) out.add('env');
  if (p.includes('备份') || lower.includes('backup')) out.add('backup');
  if (lower.includes('xss') || p.includes('脚本注入')) out.add('xss');
  if (p.includes('重定向') || lower.includes('redirect')) out.add('open_redirect');
  if (lower.includes('cors') || p.includes('跨域')) out.add('cors');
  if (lower.includes('basic') || p.includes('basic')) out.add('basic_auth');
  if (lower.includes('graphql')) out.add('graphql');
  if (lower.includes('swagger') || lower.includes('api-docs') || lower.includes('openapi')) out.add('api_docs');
  if (p.includes('管理后台') || lower.includes('admin')) out.add('admin_panel');
  if (p.includes('目录') && p.includes('浏览')) out.add('dir_listing');
  if (lower.includes('cookie')) out.add('cookies');
  if (lower.includes('header') || p.includes('响应头')) out.add('headers');
  if (out.size <= 1) {
    out.add('weak_auth'); out.add('sqli'); out.add('traversal'); out.add('env'); out.add('headers'); out.add('admin_panel');
  }
  return [...out];
}

function buildSpec(input) {
  const id = 'lab_' + Date.now().toString(36) + hash(input.prompt || '').slice(0, 6);
  let modules = [];
  if (input.preset && PRESETS[input.preset]) {
    modules = [...PRESETS[input.preset].modules];
  } else if (input.modules && Array.isArray(input.modules) && input.modules.length) {
    modules = input.modules.filter(m => MODULES[m]);
  } else {
    modules = parsePrompt(input.prompt);
  }
  if (!modules.includes('headers')) modules.push('headers');
  if (!modules.includes('admin_panel')) modules.push('admin_panel');
  const flags = genFlags(id, modules);
  const port = input.port || 19100;
  return {
    id,
    name: input.name || ('Generated Lab · ' + id),
    prompt: input.prompt || '',
    modules,
    flags,
    port,
    created: new Date().toISOString(),
    services: [
      { role: 'web',  port,        path: '/api/targets/web',  desc: '主站（含弱口令、SQLi、穿越、泄露）' },
      { role: 'api',  port: port + 1,  path: '/api/targets/api',  desc: 'API 服务（含 GraphQL/Swagger）' },
      { role: 'admin', port: port + 2, path: '/api/targets/admin', desc: '管理服务（含 Basic 弱口令）' },
    ],
    targets: [`http://127.0.0.1:${port}`, `http://127.0.0.1:${port + 1}`, `http://127.0.0.1:${port + 2}`],
    expected: modules.map(m => MODULES[m].checkId).filter(Boolean),
  };
}

function writeLabFile(dir, name, content) {
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, name), content);
}

function genServiceServerJS(hostSpec, port, flagValue) {
  const role = hostSpec.role;
  const name = hostSpec.name || role;
  return `'use strict';
const net = require('net');
const http = require('http');
const FLAG = '${flagValue || "FLAG{no_flag_set}"}';
const NAME = '${name}';
const BIND = process.env.LAB_BIND || '${LAB_BIND}';

${role === 'redis' ? `
const server = net.createServer((sock) => {
  sock.on('error', () => {});
  sock.on('data', (data) => {
    const cmd = data.toString().trim();
    if (cmd.includes('PING')) sock.write('+PONG\\r\\n');
    else if (cmd.includes('INFO')) {
      const info = '# Server\\r\\nredis_version:7.0.11\\r\\nredis_mode:standalone\\r\\n# Replication\\r\\nrole:master\\r\\n# Keyspace\\r\\nflag:' + FLAG + '\\r\\n';
      sock.write('$' + Buffer.byteLength(info) + '\\r\\n' + info + '\\r\\n');
    }
    else if (cmd.includes('GET') && cmd.includes('flag')) sock.write('$' + Buffer.byteLength(FLAG) + '\\r\\n' + FLAG + '\\r\\n');
    else if (cmd.includes('CONFIG')) sock.write('*2\\r\\n$35\\r\\n/usr/bin/redis-server\\r\\n');
    else if (cmd.includes('KEYS')) sock.write('*1\\r\\n$4\\r\\nflag\\r\\n');
    else sock.write('+OK\\r\\n');
  });
});
server.listen(${port}, BIND, () => console.log('Redis simulator on ${port}'));
` : ''}

${role === 'elasticsearch' ? `
const esServer = http.createServer((req, res) => {
  res.setHeader('Content-Type', 'application/json');
  if (req.url === '/' || req.url === '') {
    res.writeHead(200);
    res.end(JSON.stringify({ name: NAME, cluster_name: 'lab-cluster', version: { number: '8.11.0' }, tagline: 'You know, for search', flag: FLAG }));
  } else if (req.url === '/_cat/indices') {
    res.writeHead(200); res.end('green open lab-index ' + FLAG + ' 1 0 0 0 208b 208b\\n');
  } else if (req.url === '/_search') {
    res.writeHead(200); res.end(JSON.stringify({ hits: { total: 1, hits: [{ _source: { flag: FLAG } }] } }));
  } else { res.writeHead(404); res.end('{"error":"not found"}'); }
});
esServer.listen(${port}, BIND, () => console.log('ES simulator on ${port}'));
` : ''}

${role === 'docker_api' ? `
const dockerServer = http.createServer((req, res) => {
  res.setHeader('Content-Type', 'application/json');
  if (req.url === '/version') {
    res.writeHead(200);
    res.end(JSON.stringify({ Version: '24.0.7', ApiVersion: '1.43', GitCommit: 'afdd53b', Os: 'linux', Arch: 'amd64' }));
  } else if (req.url === '/containers/json') {
    res.writeHead(200);
    res.end(JSON.stringify([{ Id: 'a1b2c3d4e5f6', Names: [{ Name: '/lab-container' }], Image: 'ubuntu:22.04', Status: 'Up 2 hours', Flag: FLAG }]));
  } else if (req.url === '/info') {
    res.writeHead(200); res.end(JSON.stringify({ ID: 'docker-lab', Containers: 1, Images: 3, Flag: FLAG }));
  } else { res.writeHead(404); res.end('{"message":"not found"}'); }
});
dockerServer.listen(${port}, BIND, () => console.log('Docker API simulator on ${port}'));
` : ''}

${role === 'mysql' ? `
const mysqlServer = net.createServer((sock) => {
  sock.on('error', () => {});
  const ver = Buffer.from('8.0.35', 'ascii');
  const payload = Buffer.concat([
    Buffer.from([0x0a]), ver, Buffer.from([0x00]),
    Buffer.from([0x01,0x00,0x00,0x00]),
    Buffer.from('12345678', 'ascii'), Buffer.from([0x00]),
    Buffer.from([0xff,0xff]), Buffer.from([0x21]), Buffer.from([0x02,0x00]), Buffer.from([0xff,0xff]),
    Buffer.from([0x15]), Buffer.alloc(10, 0),
    Buffer.from('abcdefghijkl', 'ascii'), Buffer.from([0x00]),
    Buffer.from('mysql_native_password', 'ascii'), Buffer.from([0x00])
  ]);
  const head = Buffer.alloc(4);
  head.writeUIntLE(payload.length, 0, 3); head[3] = 0;
  sock.write(Buffer.concat([head, payload]));
  sock.on('data', () => {
    const ok = Buffer.from([0x07,0x00,0x00,0x02,0x00,0x00,0x00,0x02,0x00,0x00,0x00]);
    sock.write(ok);
  });
});
mysqlServer.listen(${port}, BIND, () => console.log('MySQL simulator on ${port}'));
` : ''}

${role === 'ssh' ? `
const sshServer = net.createServer((sock) => {
  sock.on('error', () => {});
  sock.write('SSH-2.0-OpenSSH_8.9p1 Ubuntu-3ubuntu0.4\\r\\n');
  sock.on('data', () => {});
});
sshServer.listen(${port}, BIND, () => console.log('SSH banner simulator on ${port}'));
` : ''}

${role === 'ftp' ? `
const ftpServer = net.createServer((sock) => {
  sock.on('error', () => {});
  let authed = false;
  sock.write('220 ${name} FTP Server ready\\r\\n');
  sock.on('data', (data) => {
    const cmd = data.toString().trim().toUpperCase();
    if (cmd.startsWith('USER')) { sock.write('331 Please specify the password.\\r\\n'); }
    else if (cmd.startsWith('PASS')) { authed = true; sock.write('230 Login successful.\\r\\n Anonymous access granted. Flag: ' + FLAG + '\\r\\n'); }
    else if (cmd.startsWith('SYST')) sock.write('215 UNIX Type: L8\\r\\n');
    else if (cmd.startsWith('PWD')) sock.write('257 "/" is the current directory\\r\\n');
    else if (cmd.startsWith('LIST') || cmd.startsWith('NLST')) sock.write('150 Here comes the directory listing.\\r\\n226 Directory send OK.\\r\\n');
    else if (cmd.startsWith('QUIT')) { sock.write('221 Goodbye.\\r\\n'); sock.end(); }
    else sock.write('502 Command not implemented.\\r\\n');
  });
});
ftpServer.listen(${port}, BIND, () => console.log('FTP simulator on ${port}'));
` : ''}
`;}

function genNetworkSpec(input) {
  const id = 'net_' + Date.now().toString(36) + hash(input.prompt || input.preset || '').slice(0, 8);
  const presetKey = input.preset || 'simple_dmz';
  const preset = NETWORK_PRESETS[presetKey] || NETWORK_PRESETS.simple_dmz;
  const basePort = input.port || 20100;
  const hosts = [];
  let portOffset = 0;
  for (const h of preset.hosts) {
    const svcType = SERVICE_TYPES[h.role];
    if (!svcType) continue;
    const port = basePort + portOffset;
    const flagValue = h.flags ? `FLAG{${hash(id + h.name)}${portOffset}}` : null;
    hosts.push({
      name: h.name, role: h.role, port,
      protocol: svcType.protocol, flag: flagValue,
      label: svcType.label, sev: svcType.sev,
    });
    portOffset += 10;
  }
  return {
    id, labType: 'network',
    name: input.name || ('Network Lab · ' + id),
    prompt: input.prompt || preset.label,
    preset: presetKey,
    hosts,
    targets: hosts.map(h => `${h.protocol === 'http' ? 'http' : 'tcp'}://127.0.0.1:${h.port}`),
    expected: hosts.filter(h => h.flag || SERVICE_TYPES[h.role].checkId !== 'ssh_exposed').map(h => SERVICE_TYPES[h.role].checkId),
    flags: hosts.filter(h => h.flag).map(h => ({ id: h.name, label: h.label, value: h.flag, location: `127.0.0.1:${h.port}` })),
    created: new Date().toISOString(),
  };
}

function genServerJS(spec) {
  const flag1 = spec.flags.find(f => f.id === 'flag_1');
  const flag2 = spec.flags.find(f => f.id === 'flag_2');
  const flag3 = spec.flags.find(f => f.id === 'flag_3');
  const flag4 = spec.flags.find(f => f.id === 'flag_4');
  const flag5 = spec.flags.find(f => f.id === 'flag_5');
  const flag6 = spec.flags.find(f => f.id === 'flag_6');
  const has = (m) => spec.modules.includes(m);

  return `const http = require('http');
const url = require('url');
const role = process.argv[2] || 'web';
const port = parseInt(process.argv[3] || '${spec.port}', 10);
const BIND = process.env.LAB_BIND || '${LAB_BIND}';

const server = http.createServer((req, res) => {
  const u = url.parse(req.url, true);
  const p = u.pathname;
  res.setHeader('X-Powered-By', 'AnqiongLab/${spec.id}');
  if (role === 'web') handleWeb(req, res, u);
  else if (role === 'api') handleApi(req, res, u);
  else if (role === 'admin') handleAdmin(req, res, u);
  else { res.writeHead(404); res.end(); }
});

function handleWeb(req, res, u) {
  const p = u.pathname;
  ${has('headers') ? "// no security headers (intentionally omitted)" : ""}
  if (p === '/' && req.method === 'GET') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    ${has('weak_auth') ? `res.end('<html><head><title>Lab ${spec.id}</title></head><body><h1>Dashboard</h1><form method="POST" action="/login"><input name="username"><input name="password" type="password"><input type="submit" name="submit" value="Login"></form><hr><nav><a href="/search?q=test">Search</a> | <a href="/download?file=readme.txt">Download</a> | <a href="/admin/">Admin</a>${has('backup') ? ' | <a href="/backup.sql">Backup</a>' : ''}${has('env') ? ' | <a href="/.env">Config</a>' : ''}</nav></body></html>');` : `res.end('<html><body><h1>Lab ${spec.id}</h1><hr><nav><a href="/search?q=test">Search</a> | <a href="/download?file=readme.txt">Download</a>${has('env') ? ' | <a href="/.env">Config</a>' : ''}</nav></body></html>');`}
    return;
  }
  ${has('weak_auth') ? `
  if ((p === '/login' || p === '/') && req.method === 'POST') {
    let body = '';
    req.on('data', c => body += c);
    req.on('end', () => {
      const params = new URLSearchParams(body);
      const user = params.get('username') || '';
      const pass = params.get('password') || '';
      if (user === 'admin' && pass === 'admin') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8', 'Set-Cookie': 'session=' + Math.random().toString(36) });
        res.end('<html><body><h1>Dashboard</h1><p>Welcome, admin. <a href="/logout">Logout</a></p>${flag1 ? `<p>Hint: <a href="/download?file=readme.txt">readme</a></p>` : ''}</body></html>');
      } else {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        res.end('<html><body><p>Invalid credentials</p><a href="/">Back</a></body></html>');
      }
    });
    return;
  }
  if (p === '/dashboard') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end('<html><body><h1>Dashboard</h1><p>Welcome, admin. <a href="/logout">Logout</a></p>${flag1 ? `<p>Hint: <a href="/download?file=readme.txt">readme</a></p><p>Flag in <code>/download?file=flag.txt</code></p>` : ''}</body></html>');
    return;
  }
  if (p === '/logout') { res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' }); res.end('<html><body>Logged out. <a href="/">Login</a></body></html>'); return; }
  ` : ''}
  if (p === '/admin/' || p === '/admin') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end('<html><body><h1>Admin Login</h1><p>Please sign in to the administration console.</p></body></html>');
    return;
  }
  ${has('sqli') ? `
  if (p === '/search') {
    const q = u.query.q || '';
    if (q.includes('anqiong')) {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><body>Results for: ' + q + '</body></html>');
      return;
    }
    if (q.toLowerCase().includes('union') && q.toLowerCase().includes('select')) {
      ${flag2 ? `res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });res.end('<html><body><pre>' + JSON.stringify([{ result: '${flag2.value}' }]) + '</pre></body></html>');` : `res.writeHead(200);res.end('[]');`}
    } else if (q.includes("'")) {
      res.writeHead(500, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><body><pre>You have an error in your SQL syntax; check the manual that corresponds to your MySQL server version</pre></body></html>');
    } else {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ results: [], query: q }));
    }
    return;
  }
  ` : ''}
  ${has('traversal') ? `
  if (p === '/download') {
    const f = u.query.file || '';
    if (f.includes('..') && (f.includes('etc/passwd') || f.includes('win.ini'))) {
      res.writeHead(200, { 'Content-Type': 'text/plain' });
      res.end('root:x:0:0:root:/root:/bin/bash\\ndaemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin');
    } else if (f === 'flag.txt'${flag3 ? `|| f.includes('flag.txt')` : ''}) {
      res.writeHead(200, { 'Content-Type': 'text/plain' });
      res.end('${flag3 ? flag3.value : "no flag"}');
    } else {
      res.writeHead(200, { 'Content-Type': 'text/plain' });
      res.end('File: ' + f + '\\nThis is a normal file.');
    }
    return;
  }
  ` : ''}
  ${has('xss') ? `
  if (p === '/search' && u.query.q && u.query.q.includes('anqiong')) {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end('<html><body>Results for: ' + u.query.q + '</body></html>');
    return;
  }
  ` : ''}
  ${has('git') ? `
  if (p === '/.git/config') { res.writeHead(200, { 'Content-Type': 'text/plain' }); res.end('[core]\\n\\trepositoryformatversion = 0\\n\\tfilemode = true\\n\\tbare = false\\n\\tlogallrefupdates = true'); return; }
  if (p === '/.git/HEAD') { res.writeHead(200, { 'Content-Type': 'text/plain' }); res.end('ref: refs/heads/main\\n'); return; }
  ` : ''}
  ${has('env') ? `
  if (p === '/.env') { res.writeHead(200, { 'Content-Type': 'text/plain' }); res.end('DB_HOST=127.0.0.1\\nDB_PASSWORD=super_secret_123\\nAPI_KEY=sk-live-abcd1234${flag5 ? '\\nFLAG=' + flag5.value : ''}'); return; }
  ` : ''}
  ${has('backup') ? `
  if (p === '/backup.sql') { res.writeHead(200, { 'Content-Type': 'text/plain' }); res.end('-- MySQL dump\\nCREATE TABLE users (id INT);\\nINSERT INTO users VALUES (1,\\'admin\\',\\'admin123\\'${flag6 ? `,\\'${flag6.value}\\'` : ''});\\n'); return; }
  ` : ''}
  ${has('open_redirect') ? `
  if (p === '/redirect' && u.query.url) {
    res.writeHead(302, { Location: u.query.url });
    res.end();
    return;
  }
  ` : ''}
  ${has('cors') ? `
  if (req.headers.origin) {
    res.setHeader('Access-Control-Allow-Origin', req.headers.origin);
    res.setHeader('Access-Control-Allow-Credentials', 'true');
  }
  ` : ''}
  ${has('cookies') ? `
  if (p === '/set-cookie') { res.writeHead(200, { 'Set-Cookie': 'sessionid=abc123; Path=/' }); res.end('ok'); return; }
  ` : ''}
  res.writeHead(404, { 'Content-Type': 'text/html' });
  res.end('<html><body><h1>404</h1><a href="/">Home</a></body></html>');
}

function handleApi(req, res, u) {
  const p = u.pathname;
  res.setHeader('Content-Type', 'application/json');
  ${has('api_docs') ? `
  if (p === '/swagger.json' || p === '/openapi.json') {
    res.writeHead(200);
    res.end(JSON.stringify({ openapi: '3.0.0', info: { title: 'Lab API', version: '1.0' }, paths: { '/api/users': { get: {} } } }));
    return;
  }
  ` : ''}
  ${has('graphql') ? `
  if (p === '/graphql' && req.method === 'POST') {
    let body = ''; req.on('data', c => body += c); req.on('end', () => {
      if (body.includes('__schema')) {
        res.writeHead(200);
        res.end(JSON.stringify({ data: { __schema: { queryType: { name: 'Query' } } } }));
      } else { res.writeHead(200); res.end('{}'); }
    });
    return;
  }
  ` : ''}
  ${has('env') ? `
  if (p === '/.env') { res.writeHead(200); res.end('DB_PASSWORD=api_secret_456\\nJWT_SECRET=jwt_key_789'); return; }
  ` : ''}
  if (p.startsWith('/api/users/') && /^\\/api\\/users\\/[0-9]+$/.test(p)) { res.writeHead(200); res.end(JSON.stringify({ id: p.split('/').pop(), name: 'user_' + p.split('/').pop(), email: 'user@test.local' })); return; }
  res.writeHead(404, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify({ error: 'not found' }));
}

function handleAdmin(req, res, u) {
  const p = u.pathname;
  const auth = req.headers.authorization;
  const valid = auth === 'Basic ' + Buffer.from('admin:admin').toString('base64');
  ${has('basic_auth') ? `
  if (!valid && p !== '/favicon.ico') {
    res.writeHead(401, { 'WWW-Authenticate': 'Basic realm="Admin"' });
    res.end('Unauthorized');
    return;
  }
  ` : ''}
  if (p === '/flag'${flag4 ? '' : ' && false'}) {
    res.writeHead(200, { 'Content-Type': 'text/plain' });
    res.end('${flag4 ? flag4.value : "no flag"}');
    return;
  }
  if (p === '/' || p === '/admin' || p === '/admin/') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end('<html><body><h1>Admin Console</h1>${has('basic_auth') ? '' : '<p>No auth required</p>'}<a href="/flag">Flag</a></body></html>');
    return;
  }
  res.writeHead(404, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify({ error: 'not found' }));
}

server.listen(port, BIND, () => console.log('Lab service', role, 'on', port));
`;
}

function ensureDir(p) { fs.mkdirSync(p, { recursive: true }); return p; }

async function ensurePortsFree(ports) {
  for (const port of ports) {
    if (!(await portFree(port))) throw new Error('端口 ' + port + ' 已被占用，请更换基础端口或停止占用进程');
  }
}
function portOpen(port) {
  return new Promise((resolve) => {
    const sock = net.createConnection({ host: DIRECT_HOST, port });
    let done = false;
    const finish = (v) => { if (done) return; done = true; try { sock.destroy(); } catch (_) {} resolve(v); };
    sock.once('connect', () => finish(true));
    sock.once('error', () => finish(false));
    setTimeout(() => finish(false), 1500);
  });
}
async function verifyPorts(ports) {
  const failed = [];
  for (const port of ports) { if (!(await portOpen(port))) failed.push(port); }
  return failed;
}

function networkWebFlags(spec, host) {
  const mods = host.modules || [];
  const flag = (tag) => 'FLAG{' + hash(spec.id + host.name + tag) + '}';
  const out = [];
  if (mods.includes('weak_auth')) out.push({ id: 'flag_1', label: host.name + ' 后台', value: flag('a') });
  if (mods.includes('sqli')) out.push({ id: 'flag_2', label: host.name + ' SQLi', value: flag('b') });
  if (mods.includes('traversal')) out.push({ id: 'flag_3', label: host.name + ' 穿越', value: flag('c') });
  if (mods.includes('basic_auth') || mods.includes('admin_panel')) out.push({ id: 'flag_4', label: host.name + ' 管理', value: flag('d') });
  if (mods.includes('env')) out.push({ id: 'flag_5', label: host.name + ' 配置', value: flag('e') });
  if (mods.includes('backup')) out.push({ id: 'flag_6', label: host.name + ' 备份', value: flag('f') });
  return out;
}

async function startLab(id) {
  const dir = labDir(id);
  const specPath = path.join(dir, 'spec.json');
  if (!fs.existsSync(specPath)) throw new Error('lab not found: ' + id);
  const spec = JSON.parse(fs.readFileSync(specPath, 'utf8'));
  if (running.has(id)) {
    const ports = spec.labType === 'network' ? spec.hosts.map(h => h.port) : spec.services.map(s => s.port);
    const failed = await verifyPorts(ports);
    if (!failed.length) return { ok: true, msg: 'already running' };
    await stopLab(id);
  }
  if (spec.labType === 'network') return startNetworkLab(id, spec, dir);
  await ensurePortsFree(spec.services.map(s => s.port));
  const serverJS = path.join(dir, 'server.js');
  writeLabFile(dir, 'server.js', genServerJS(spec));
  const procs = [];
  for (const svc of spec.services) {
    procs.push(spawn(process.execPath, [serverJS, svc.role, String(svc.port)], { stdio: 'ignore' }));
  }
  running.set(id, { procs, port: spec.port, started: Date.now() });
  saveRunning();
  await sleep(1200);
  const failed = await verifyPorts(spec.services.map(s => s.port));
  if (failed.length) {
    for (const p of procs) { try { p.kill(); } catch (_) {} }
    running.delete(id); saveRunning();
    throw new Error('服务启动失败，端口未监听: ' + failed.join(', '));
  }
  return { ok: true, port: spec.port, services: spec.services };
}

async function startNetworkLab(id, spec, dir) {
  await ensurePortsFree(spec.hosts.map(h => h.port));
  const procs = [];
  const webRoles = ['web', 'admin'];
  for (const host of spec.hosts) {
    if (webRoles.includes(host.role)) {
      const webSpec = { id: spec.id, modules: host.modules || ['weak_auth', 'headers', 'admin_panel'], flags: networkWebFlags(spec, host) };
      const file = path.join(dir, 'web_' + host.name + '.js');
      writeLabFile(dir, 'web_' + host.name + '.js', genServerJS(webSpec));
      procs.push(spawn(process.execPath, [file, host.role, String(host.port)], { stdio: 'ignore' }));
    } else {
      const file = path.join(dir, 'svc_' + host.name + '.js');
      writeLabFile(dir, 'svc_' + host.name + '.js', genServiceServerJS(host, host.port, host.flag));
      procs.push(spawn(process.execPath, [file], { stdio: 'ignore' }));
    }
  }
  running.set(id, { procs, port: spec.hosts[0]?.port, started: Date.now() });
  saveRunning();
  await sleep(1400);
  const failed = await verifyPorts(spec.hosts.map(h => h.port));
  if (failed.length) {
    for (const p of procs) { try { p.kill(); } catch (_) {} }
    running.delete(id); saveRunning();
    throw new Error('主机启动失败，端口未监听: ' + failed.join(', '));
  }
  return { ok: true, hosts: spec.hosts.map(h => `${h.name}@${h.port}`) };
}

async function stopLab(id) {
  assertId(id);
  const entry = running.get(id);
  if (!entry) return { ok: false, msg: 'not running' };
  for (const p of entry.procs) { try { p.kill(); } catch (_) {} }
  await sleep(600);
  running.delete(id);
  saveRunning();
  return { ok: true };
}

function isRunning(id) { return running.has(assertId(id)); }

function startJob(labId, fn) {
  const jobId = 'job_' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
  const job = { id: jobId, lab_id: labId, status: 'running', started: new Date().toISOString() };
  jobs.set(jobId, job);
  (async () => {
    try {
      const result = await fn();
      jobs.set(jobId, { ...job, status: 'done', result, finished: new Date().toISOString() });
    } catch (e) {
      jobs.set(jobId, { ...job, status: 'failed', error: e.message, finished: new Date().toISOString() });
    }
  })();
  return jobId;
}

async function platformValidateNetwork(id, spec, results) {
  try {
    await login();
    const supported = new Set(['elasticsearch', 'docker_api', 'admin_panel', 'security_headers']);
    const expected = [];
    for (const h of spec.hosts) {
      if (h.role === 'elasticsearch') expected.push('elasticsearch');
      else if (h.role === 'docker_api') expected.push('docker_api');
      else if (h.role === 'web' || h.role === 'admin') { expected.push('admin_panel'); expected.push('security_headers'); }
    }
    const uniqExpected = [...new Set(expected)];
    let project;
    try {
      project = await api('/api/projects', { method: 'POST', body: {
        name: 'NetLab Validate · ' + id, client: 'Lab Studio', description: 'Network lab platform scan',
        authorization_basis: 'Lab Studio self-test', authorized: true, targets: [PLATFORM_HOST],
      }});
    } catch (e) {
      const projects = await api('/api/projects');
      const found = (projects || []).find(p => p.name === 'NetLab Validate · ' + id);
      if (found) project = found; else throw e;
    }
    const urls = [PLATFORM_HOST];
    for (const h of spec.hosts) {
      if (h.protocol === 'http') urls.push('http://' + PLATFORM_HOST + ':' + h.port);
    }
    const task = await api('/api/projects/' + project.id + '/tasks', { method: 'POST', body: {
      name: 'NetLab Scan', mode: 'full',
      options: { targets: [...new Set(urls)], ports: 'custom', custom_ports: spec.hosts.map(h => h.port).join(','), http_probe: true, path_scan: true, crawl: false, subdomain: false, ai: false, intensity: 'quiet', timeout: 4, max_hosts: 3 }
    }});
    let status = task.status, findings = [];
    for (let i = 0; i < 180; i++) {
      await sleep(2000);
      const t = await api('/api/tasks/' + task.id);
      status = t.status;
      if (status === 'done' || status === 'failed' || status === 'stopped') {
        findings = await api('/api/tasks/' + task.id + '/findings');
        break;
      }
    }
    const detected = [...new Set((findings || []).map(f => f.check_id))];
    const hit = uniqExpected.filter(x => detected.includes(x));
    results.platform = {
      project_id: project.id, task_id: task.id, status,
      findings_count: (findings || []).length,
      detected,
      expected: uniqExpected,
      hit, miss: uniqExpected.filter(x => !detected.includes(x)),
      unsupported: ['redis_unauth', 'mysql_weak', 'ftp_anon', 'ssh_exposed'].filter(x => !supported.has(x)),
      coverage: uniqExpected.length ? Math.round(hit.length / uniqExpected.length * 100) : 0,
    };
    results.coverage.platform_coverage = results.platform.coverage;
  } catch (e) {
    results.platform = { error: e.message };
  }
}

async function validateNetworkLab(id, spec) {
  const results = { direct: [], platform: null, coverage: {} };
  const flags = (spec.flags || []).map(f => f.value);
  for (const host of spec.hosts) {
    let ok = false, detail = '';
    try {
      if (host.role === 'elasticsearch') {
        const r = await fetch(`http://${DIRECT_HOST}:${host.port}/`);
        const body = await r.text();
        ok = body.includes('cluster_name') && body.includes('tagline');
        detail = ok ? 'ES cluster + tagline' : 'missing ES markers';
        if (host.flag && body.includes(host.flag)) { ok = true; detail += ' + flag'; }
      } else if (host.role === 'docker_api') {
        const r = await fetch(`http://${DIRECT_HOST}:${host.port}/version`);
        const body = await r.text();
        ok = body.includes('ApiVersion');
        detail = ok ? 'Docker /version ApiVersion' : 'missing ApiVersion';
        if (host.flag && body.includes(host.flag)) { ok = true; detail += ' + flag'; }
        const c = await fetch(`http://${DIRECT_HOST}:${host.port}/containers/json`);
        if (ok && host.flag && (await c.text()).includes(host.flag)) detail += ' + container flag';
      } else if (host.role === 'redis') {
        const r = await tcpProbe(host.port, '*1\r\n$4\r\nINFO\r\n');
        ok = !!r.banner && r.banner.includes('redis_version');
        detail = ok ? 'Redis RESP + redis_version' : (r.error || 'no RESP banner');
        if (ok && host.flag && r.banner.includes(host.flag)) detail += ' + flag';
      } else if (host.role === 'ssh') {
        const r = await tcpProbe(host.port);
        ok = !!r.banner && /SSH-2\.0/.test(r.banner);
        detail = ok ? r.banner.slice(0, 60) : (r.error || 'no banner');
      } else if (host.role === 'ftp') {
        const r = await tcpProbe(host.port);
        ok = !!r.banner && /^220/.test(r.banner);
        detail = ok ? r.banner.slice(0, 60) : (r.error || 'no banner');
      } else if (host.role === 'mysql') {
        const r = await tcpProbe(host.port);
        ok = !!r.banner && (/8\.0\.35/.test(r.banner) || /mysql/i.test(r.banner));
        detail = ok ? 'MySQL handshake 8.0.35' : (r.error || 'no handshake');
      } else {
        const r = await fetch(`http://${DIRECT_HOST}:${host.port}/`);
        ok = r.status === 200;
        detail = 'HTTP ' + r.status;
        const body = await r.text();
        const mods = host.modules || [];
        if (mods.includes('weak_auth')) {
          const lr = await fetch(`http://${DIRECT_HOST}:${host.port}/login`, { method: 'POST', headers: { 'content-type': 'application/x-www-form-urlencoded' }, body: 'username=admin&password=admin&submit=Login', redirect: 'manual' });
          if (lr.status === 302) detail += ' + weak login';
        }
        if (mods.includes('sqli')) {
          const sr = await fetch(`http://${DIRECT_HOST}:${host.port}/search?q=1'`);
          if ((await sr.text()).toLowerCase().includes('sql syntax')) detail += ' + sqli error';
        }
        if (mods.includes('traversal')) {
          const tr = await fetch(`http://${DIRECT_HOST}:${host.port}/download?file=../../../../etc/passwd`);
          if ((await tr.text()).includes('root:x:0:0')) detail += ' + traversal';
        }
        if (host.flag && body.includes(host.flag)) detail += ' + flag';
      }
    } catch (e) { detail = e.message; }
    results.direct.push({ name: host.name, role: host.role, port: host.port, ok, detail });
  }
  const directOK = results.direct.filter(d => d.ok).length;
  results.coverage = {
    direct_pass: directOK, direct_total: spec.hosts.length,
    direct_coverage: Math.round(directOK / spec.hosts.length * 100),
    host_results: results.direct.map(d => ({ name: d.name, role: d.role, ok: d.ok, detail: d.detail })),
    flags_known: flags.length,
  };
  await platformValidateNetwork(id, spec, results);
  writeLabFile(labDir(id), 'validation.json', JSON.stringify(results, null, 2));
  return results;
}

async function validateLab(id) {
  const dir = path.join(DATA_DIR, id);
  const specPath = path.join(dir, 'spec.json');
  if (!fs.existsSync(specPath)) throw new Error('lab not found');
  const spec = JSON.parse(fs.readFileSync(specPath, 'utf8'));
  const base = `http://${DIRECT_HOST}:${spec.port}`;
  const results = { direct: [], platform: null, coverage: {} };

  const checks = [
    { name: 'Homepage 200', fn: async () => { const r = await fetch(base); return r.status === 200; } },
  ];
  if (spec.modules.includes('weak_auth')) {
    checks.push({ name: '弱口令登录 admin/admin', checkId: 'weak_form_login', fn: async () => {
      const r = await fetch(base + '/login', { method: 'POST', headers: { 'content-type': 'application/x-www-form-urlencoded' }, body: 'username=admin&password=admin&submit=Login', redirect: 'manual' });
      const body = await r.text();
      return r.status === 200 && /dashboard|logout/i.test(body);
    }});
  }
  if (spec.modules.includes('sqli')) {
    checks.push({ name: 'SQL 注入报错', checkId: 'sqli_error', fn: async () => {
      const r = await fetch(base + "/search?q=1'");
      const t = await r.text();
      return t.toLowerCase().includes('sql syntax');
    }});
    const f2 = spec.flags.find(f => f.id === 'flag_2');
    if (f2) checks.push({ name: 'SQL 注入获取 flag', fn: async () => {
      const r = await fetch(base + "/search?q=1'+UNION+SELECT+flag--");
      const t = await r.text();
      return t.includes(f2.value);
    }});
  }
  if (spec.modules.includes('traversal')) {
    checks.push({ name: '路径穿越 /etc/passwd', checkId: 'path_traversal', fn: async () => {
      const r = await fetch(base + '/download?file=../../../../etc/passwd');
      const t = await r.text();
      return t.includes('root:x:0:0');
    }});
    const f3 = spec.flags.find(f => f.id === 'flag_3');
    if (f3) checks.push({ name: '路径穿越获取 flag', fn: async () => {
      const r = await fetch(base + '/download?file=flag.txt');
      const t = await r.text();
      return t.includes(f3.value);
    }});
  }
  if (spec.modules.includes('basic_auth')) {
    checks.push({ name: 'Basic 弱口令 admin/admin', checkId: 'weak_basic', fn: async () => {
      const auth = 'Basic ' + Buffer.from('admin:admin').toString('base64');
      const r = await fetch(base.replace(':1910', ':1912') + '/', { headers: { Authorization: auth } });
      return r.status === 200;
    }});
    const f4 = spec.flags.find(f => f.id === 'flag_4');
    if (f4) checks.push({ name: 'Basic 后台 flag', fn: async () => {
      const auth = 'Basic ' + Buffer.from('admin:admin').toString('base64');
      const r = await fetch(spec.targets[2] + '/flag', { headers: { Authorization: auth } });
      const t = await r.text();
      return t.includes(f4.value);
    }});
  }
  if (spec.modules.includes('git')) {
    checks.push({ name: '.git/config 泄露', checkId: 'git_exposure', fn: async () => {
      const r = await fetch(base + '/.git/config');
      const t = await r.text();
      return t.includes('[core]') && t.includes('repositoryformatversion');
    }});
  }
  if (spec.modules.includes('env')) {
    checks.push({ name: '.env 泄露', checkId: 'env_exposure', fn: async () => {
      const r = await fetch(base + '/.env');
      const t = await r.text();
      return t.includes('DB_PASSWORD') || t.includes('FLAG=');
    }});
  }
  if (spec.modules.includes('backup')) {
    checks.push({ name: 'backup.sql 暴露', checkId: 'backup_files', fn: async () => {
      const r = await fetch(base + '/backup.sql');
      const t = await r.text();
      return t.toLowerCase().includes('create table') || t.includes('insert into');
    }});
  }
  if (spec.modules.includes('api_docs')) {
    checks.push({ name: 'Swagger/OpenAPI 暴露', checkId: 'swagger', fn: async () => {
      const r = await fetch(spec.targets[1] + '/openapi.json');
      const t = await r.text();
      return t.includes('"openapi"');
    }});
  }
  if (spec.modules.includes('graphql')) {
    checks.push({ name: 'GraphQL introspection', checkId: 'graphql', fn: async () => {
      const r = await fetch(spec.targets[1] + '/graphql', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ query: '{__schema{queryType{name}}}' }) });
      const t = await r.text();
      return t.includes('__schema');
    }});
  }
  if (spec.modules.includes('xss')) {
    checks.push({ name: '反射型 XSS', checkId: 'reflected_xss', fn: async () => {
      const payload = '"><anqiongtest123>';
      const r = await fetch(base + '/search?q=' + encodeURIComponent(payload));
      const t = await r.text();
      return t.includes(payload);
    }});
  }

  for (const c of checks) {
    try { results.direct.push({ name: c.name, checkId: c.checkId || null, ok: await c.fn() }); }
    catch (e) { results.direct.push({ name: c.name, checkId: c.checkId || null, ok: false, error: e.message }); }
  }

  try {
    await login();
    let project = { id: null };
    try {
      project = await api('/api/projects', { method: 'POST', body: {
        name: 'Lab Validate · ' + id, client: 'Lab Studio',
        description: '自动验证生成靶场 ' + id,
        authorization_basis: 'Lab Studio 自建靶场验证',
        authorized: true,
        targets: platformTargets(spec.targets)
      }});
    } catch (e) {
      const projects = await api('/api/projects');
      const found = (projects || []).find(p => p.name === 'Lab Validate · ' + id);
      if (found) project = found; else throw e;
    }
    const task = await api('/api/projects/' + project.id + '/tasks', { method: 'POST', body: {
      name: 'Lab Validation', mode: 'full',
      options: { targets: platformTargets(spec.targets), ports: 'custom', custom_ports: spec.services.map(s => s.port).join(','), http_probe: true, path_scan: true, crawl: true, subdomain: false, ai: false, intensity: 'quiet', timeout: 4, max_hosts: 5 }
    }});
    results.platform = { project_id: project.id, task_id: task.id, status: task.status };
    for (let i = 0; i < 180; i++) {
      await sleep(2000);
      const t = await api('/api/tasks/' + task.id);
      if (t.status === 'done' || t.status === 'failed' || t.status === 'stopped') {
        results.platform.status = t.status;
        const findings = await api('/api/tasks/' + task.id + '/findings');
        results.platform.findings = [...new Set((findings || []).map(f => f.check_id))];
        results.platform.count = (findings || []).length;
        break;
      }
    }
  } catch (e) {
    results.platform = { error: e.message };
  }

  const expectedSet = new Set(spec.expected);
  const detectedSet = new Set((results.platform && results.platform.findings) || []);
  results.coverage = {
    expected: [...expectedSet],
    detected: [...detectedSet],
    hit: [...expectedSet].filter(x => detectedSet.has(x)),
    miss: [...expectedSet].filter(x => !detectedSet.has(x)),
    extra: [...detectedSet].filter(x => !expectedSet.has(x)),
    platform_coverage: expectedSet.size ? Math.round([...expectedSet].filter(x => detectedSet.has(x)).length / expectedSet.size * 100) : 0,
    direct_pass: results.direct.filter(d => d.ok).length,
    direct_total: results.direct.length,
    direct_coverage: results.direct.length ? Math.round(results.direct.filter(d => d.ok).length / results.direct.length * 100) : 0,
  };

  writeLabFile(dir, 'validation.json', JSON.stringify(results, null, 2));
  return results;
}

function listLabs() {
  if (!fs.existsSync(DATA_DIR)) return [];
  return fs.readdirSync(DATA_DIR).filter(d => fs.statSync(path.join(DATA_DIR, d)).isDirectory()).map(d => {
    const specPath = path.join(DATA_DIR, d, 'spec.json');
    if (!fs.existsSync(specPath)) return null;
    const spec = JSON.parse(fs.readFileSync(specPath, 'utf8'));
    let validation = null;
    const vPath = path.join(DATA_DIR, d, 'validation.json');
    if (fs.existsSync(vPath)) { try { validation = JSON.parse(fs.readFileSync(vPath, 'utf8')); } catch (_) {} }
    return { ...spec, running: isRunning(d), validation };
  }).filter(Boolean);
}

const HTML = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>ANQIONG LAB STUDIO</title>
<style>
*{box-sizing:border-box}html,body{margin:0;background:#05080f;color:#dce9fb;font:13px/1.6 "Microsoft YaHei",system-ui,sans-serif}
.wrap{max-width:1100px;margin:0 auto;padding:20px}
h1{font-size:20px;color:#22d3ee;margin:0 0 16px}
.card{background:#0a1420;border:1px solid #1b3a4f;border-radius:10px;padding:16px;margin-bottom:14px}
textarea,input,select{width:100%;background:#040a13;border:1px solid #24384f;color:#dce9fb;border-radius:7px;padding:8px 10px;font:12px Consolas,monospace}
button{background:#0e7490;border:1px solid #22d3ee;color:#fff;border-radius:7px;padding:8px 16px;cursor:pointer;font-size:13px}
button:hover{filter:brightness(1.2)}button:disabled{opacity:.4}
.btn-sm{padding:5px 10px;font-size:11px}
.btn-ok{background:#059669;border-color:#34d399}
.btn-red{background:#dc2626;border-color:#f87171}
table{width:100%;border-collapse:collapse;font-size:12px}
th,td{padding:8px 10px;border-bottom:1px solid #1b3a4f;text-align:left}
th{color:#22d3ee;font-weight:600}
.chip{display:inline-block;background:#0e2a3a;border:1px solid #22d3ee33;color:#67e8f9;border-radius:20px;padding:2px 10px;font-size:11px;margin:2px}
.status-ok{color:#34d399}.status-bad{color:#f87171}
.row{display:flex;gap:8px;flex-wrap:wrap;margin-top:10px}
.mono{font-family:Consolas,monospace;font-size:11px;color:#94a3b8}
.spacer{flex:1}
.preset{cursor:pointer;padding:8px;border:1px solid #24384f;border-radius:7px;font-size:12px;background:#08111d}
.preset:hover{border-color:#22d3ee}
</style></head>
<body><div class="wrap">
<h1>⚡ Lab Studio · 渗透赛工坊</h1>
<div class="card">
  <b style="color:#22d3ee">📝 生成新靶场</b>
  <div style="margin-top:10px"><b>靶场类型：</b></div>
  <div class="row" style="margin-bottom:8px">
    <button class="preset" id="type-web" onclick="setType('web')">🌐 Web 靶场</button>
    <button class="preset" id="type-network" onclick="setType('network')">🖥️ 组网靶场</button>
    <button class="preset" id="type-service" onclick="setType('service')">🔧 服务靶场</button>
  </div>
  <div style="margin-top:8px"><b>描述（或选预设）：</b></div>
  <textarea id="prompt" rows="3" placeholder="例如：做一个Web渗透赛包含弱口令、SQL注入、路径穿越。或选择下面的网络拓扑预设。"></textarea>
  <div class="row" id="preset-row"></div>
  <div class="row"><span>难度：</span><select id="difficulty" style="width:120px"><option value="easy">简单</option><option value="medium" selected>中等</option><option value="hard">困难</option></select>
  <span style="margin-left:12px">基础端口：</span><input id="port" value="19100" style="width:80px" type="number">
  <span class="spacer"></span>
  <button onclick="generate()" id="btn-gen">🚀 生成靶场</button></div>
</div>
<div id="lab-list"></div>
</div>
<script>
const BASE = location.pathname.startsWith('/labstudio') ? '/labstudio' : '';
const esc = v => String(v == null ? '' : v).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const PRESETS = ${JSON.stringify(PRESETS)};
const NETWORK_PRESETS = ${JSON.stringify(NETWORK_PRESETS)};
let labType = 'web';
function setType(t) {
  labType = t;
  document.getElementById('type-web').style.borderColor = t==='web'?'#22d3ee':'#24384f';
  document.getElementById('type-network').style.borderColor = t==='network'?'#22d3ee':'#24384f';
  document.getElementById('type-service').style.borderColor = t==='service'?'#22d3ee':'#24384f';
  renderPresets();
}
function renderPresets() {
  const row = document.getElementById('preset-row');
  row.innerHTML = '';
  const presets = labType === 'network' || labType === 'service' ? NETWORK_PRESETS : PRESETS;
  Object.entries(presets).forEach(([k,v]) => {
    const d = document.createElement('div');
    d.className = 'preset'; d.textContent = v.label;
    d.onclick = () => { document.getElementById('prompt').value = '使用预设：' + k; window._preset = k; };
    row.appendChild(d);
  });
}
setType('web');

async function api(p, opts) {
  const r = await fetch(BASE + p, opts);
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}
async function generate() {
  const btn = document.getElementById('btn-gen');
  btn.disabled = true; btn.textContent = '生成中...';
  try {
    const body = {
      prompt: document.getElementById('prompt').value,
      preset: window._preset || '',
      difficulty: document.getElementById('difficulty').value,
      port: parseInt(document.getElementById('port').value) || 19100,
      labType: labType,
    };
    await api('/api/generate', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify(body)});
    await loadLabs();
  } catch(e) { alert(e.message); }
  btn.disabled = false; btn.textContent = '🚀 生成靶场';
}
async function startLab(id) { try { await api('/api/labs/' + id + '/start', {method:'POST'}); await loadLabs(); } catch(e) { alert(e.message); } }
async function stopLab(id) { try { await api('/api/labs/' + id + '/stop', {method:'POST'}); await loadLabs(); } catch(e) { alert(e.message); } }
async function validateLab(id) {
  const btn = document.getElementById('btn-val-' + id);
  if (btn) { btn.disabled = true; btn.textContent = '验收中...'; }
  try {
    const r = await api('/api/labs/' + id + '/validate', {method:'POST'});
    const jid = r.job_id;
    for (let i = 0; i < 240; i++) {
      await new Promise(res => setTimeout(res, 2000));
      const j = await api('/api/jobs/' + jid);
      if (j.status === 'done') break;
      if (j.status === 'failed') { alert('验收失败: ' + (j.error || 'unknown')); break; }
    }
    await loadLabs();
  } catch(e) { alert(e.message); }
  if (btn) { btn.disabled = false; btn.textContent = '🔍 验收'; }
}
async function deleteLab(id) { if (!confirm('删除靶场 ' + id + '？')) return; try { await api('/api/labs/' + id, {method:'DELETE'}); await loadLabs(); } catch(e) { alert(e.message); } }

async function loadLabs() {
  const labs = await api('/api/labs');
  const box = document.getElementById('lab-list');
  if (!labs.length) { box.innerHTML = '<div class="card" style="text-align:center;color:#6f86a3">暂无靶场，先生成一个。</div>'; return; }
  box.innerHTML = labs.map(l => {
    const flags = (l.flags || []).map(f => '<span class="chip">' + esc(f.label) + '</span>').join('');
    const modules = (l.modules || []).map(m => '<span class="chip">' + esc(m) + '</span>').join('');
    const hosts = (l.hosts || []).map(h => '<span class="chip">' + esc(h.name) + ':' + esc(h.port) + ' (' + esc(h.role) + ')</span>').join('');
    const running = l.running;
    const val = l.validation;
    const cov = val ? val.coverage : null;
    const firstPort = l.port || (l.hosts && l.hosts[0] ? l.hosts[0].port : '—');
    const typeLabel = l.labType === 'network' ? '组网' : 'Web';
    return '<div class="card"><div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">' +
      '<b style="color:#22d3ee">' + esc(l.name) + '</b>' +
      '<span class="chip">' + typeLabel + '</span>' +
      '<span class="chip">' + (running ? '🟢 运行中' : '⏸ 已停止') + '</span>' +
      '<span class="chip">端口 ' + esc(firstPort) + '</span>' +
      '<span class="spacer"></span>' +
      (!running ? '<button class="btn-sm btn-ok" onclick="startLab(\\'' + esc(l.id) + '\\')">▶ 启动</button>' : '<button class="btn-sm btn-red" onclick="stopLab(\\'' + esc(l.id) + '\\')">⏹ 停止</button>') +
      '<button class="btn-sm" id="btn-val-' + esc(l.id) + '" onclick="validateLab(\\'' + esc(l.id) + '\\')">🔍 验收</button>' +
      '<button class="btn-sm btn-red" onclick="deleteLab(\\'' + esc(l.id) + '\\')">🗑</button>' +
    '</div>' +
    (hosts ? '<div style="margin-top:8px"><b>主机：</b>' + hosts + '</div>' : '') +
    (modules ? '<div style="margin-top:8px"><b>模块：</b>' + modules + '</div>' : '') +
    (flags ? '<div style="margin-top:6px"><b>Flags：</b>' + flags + '</div>' : '') +
    '<div class="mono" style="margin-top:6px">目标：' + esc((l.targets || []).join(' · ')) + '</div>' +
    (cov ? '<div style="margin-top:8px;background:#08111d;border-radius:7px;padding:10px">' +
      '<b>验收结果：</b> 直接测试 <b class="' + (cov.direct_coverage === 100 ? 'status-ok' : 'status-bad') + '">' + esc(cov.direct_pass) + '/' + esc(cov.direct_total) + '</b>' +
      ' · 平台扫描覆盖 <b class="' + ((cov.platform_coverage || 0) >= 80 ? 'status-ok' : (cov.platform_coverage || 0) >= 50 ? '' : 'status-bad') + '">' + (cov.platform_coverage == null ? '—' : esc(cov.platform_coverage) + '%') + '</b>' +
      (cov.hit ? ' · 命中 ' + esc(cov.hit.length) : '') +
      (cov.miss && cov.miss.length ? ' · <span class="status-bad">漏检：' + esc(cov.miss.join(', ')) + '</span>' : '') +
      '</div>' : '') +
    '</div>';
  }).join('');
}
loadLabs();
</script></body></html>`;

const server = http.createServer(async (req, res) => {
  const u = new URL(req.url, 'http://127.0.0.1:' + PORT);
  try {
    if (u.pathname.startsWith('/api/') && !(await authOK(req))) {
      return json(res, 401, { error: 'unauthorized' });
    }
    if (req.method === 'GET' && (u.pathname === '/' || u.pathname === '/index.html')) {
      const b = Buffer.from(HTML);
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'content-length': b.length, 'cache-control': 'no-store' });
      return res.end(b);
    }
    if (req.method === 'GET' && u.pathname === '/api/labs') return json(res, 200, listLabs());
    if (req.method === 'GET' && u.pathname.startsWith('/api/jobs/')) {
      const jid = u.pathname.split('/')[3];
      const job = jobs.get(jid);
      if (!job) return json(res, 404, { error: 'job not found' });
      return json(res, 200, job);
    }
    if (req.method === 'POST' && u.pathname === '/api/generate') {
      const input = await body(req);
      if (input.labType === 'network' || input.preset && NETWORK_PRESETS[input.preset]) {
        const spec = genNetworkSpec(input);
        const dir = ensureDir(path.join(DATA_DIR, spec.id));
        writeLabFile(dir, 'spec.json', JSON.stringify(spec, null, 2));
        for (const host of spec.hosts) {
          writeLabFile(dir, `svc_${host.name}.js`, genServiceServerJS(host, host.port, host.flag));
        }
        log('generated network lab', spec.id, 'hosts:', spec.hosts.length);
        return json(res, 201, spec);
      }
      const spec = buildSpec(input);
      const dir = ensureDir(path.join(DATA_DIR, spec.id));
      writeLabFile(dir, 'spec.json', JSON.stringify(spec, null, 2));
      writeLabFile(dir, 'server.js', genServerJS(spec));
      log('generated lab', spec.id, 'modules:', spec.modules.join(','));
      return json(res, 201, spec);
    }
    if (req.method === 'POST' && u.pathname.startsWith('/api/labs/') && u.pathname.endsWith('/start')) {
      const id = assertId(u.pathname.split('/')[3]);
      return json(res, 200, await startLab(id));
    }
    if (req.method === 'POST' && u.pathname.startsWith('/api/labs/') && u.pathname.endsWith('/stop')) {
      const id = assertId(u.pathname.split('/')[3]);
      return json(res, 200, await stopLab(id));
    }
    if (req.method === 'POST' && u.pathname.startsWith('/api/labs/') && u.pathname.endsWith('/validate')) {
      const id = assertId(u.pathname.split('/')[3]);
      const specPath = path.join(labDir(id), 'spec.json');
      if (!fs.existsSync(specPath)) return json(res, 404, { error: 'lab not found' });
      const spec = JSON.parse(fs.readFileSync(specPath, 'utf8'));
      const jobId = startJob(id, async () => {
        if (!isRunning(id)) await startLab(id);
        return spec.labType === 'network' ? validateNetworkLab(id, spec) : validateLab(id);
      });
      return json(res, 202, { job_id: jobId, status: 'running' });
    }
    if (req.method === 'DELETE' && u.pathname.startsWith('/api/labs/')) {
      const id = assertId(u.pathname.split('/')[3]);
      await stopLab(id);
      const dir = labDir(id);
      if (fs.existsSync(dir)) fs.rmSync(dir, { recursive: true, force: true });
      return json(res, 200, { ok: true });
    }
    return json(res, 404, { error: 'not found' });
  } catch (e) { return json(res, 500, { error: e.message }); }
});

function json(res, code, obj) {
  const b = Buffer.from(JSON.stringify(obj));
  res.writeHead(code, { 'content-type': 'application/json; charset=utf-8', 'content-length': b.length, 'cache-control': 'no-store' });
  res.end(b);
}
async function body(req) {
  return new Promise((resolve, reject) => {
    const chunks = []; let size = 0;
    req.on('data', c => { size += c.length; if (size > 1 << 20) { reject(new Error('too large')); req.destroy(); return; } chunks.push(c); });
    req.on('end', () => { const raw = Buffer.concat(chunks).toString('utf8'); if (!raw) return resolve({}); try { resolve(JSON.parse(raw)); } catch (e) { reject(new Error('invalid JSON body')); } });
    req.on('error', reject);
  });
}

process.on('uncaughtException', (e) => { log('uncaughtException', e && e.stack || e); });
process.on('unhandledRejection', (e) => { log('unhandledRejection', e && e.stack || e); });

fs.mkdirSync(DATA_DIR, { recursive: true });
loadRunning();
server.listen(PORT, '127.0.0.1', () => log('http://127.0.0.1:' + PORT));
