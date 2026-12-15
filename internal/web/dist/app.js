'use strict';

const ICONS = {
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  activity: '<polyline points="3 12 7 12 10 4 14 20 17 12 21 12"/>',
  server: '<rect x="3" y="4" width="18" height="6" rx="2"/><rect x="3" y="14" width="18" height="6" rx="2"/><line x1="7" y1="7" x2="7.01" y2="7"/><line x1="7" y1="17" x2="7.01" y2="17"/>',
  shield: '<path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="M9 12l2 2 4-4"/>',
  file: '<path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z"/><polyline points="14 3 14 9 20 9"/><line x1="8" y1="13" x2="16" y2="13"/><line x1="8" y1="17" x2="13" y2="17"/>',
  flask: '<path d="M9 3h6"/><path d="M10 3v6L5 19a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2L14 9V3"/><line x1="7" y1="15" x2="17" y2="15"/>',
  cpu: '<rect x="6" y="6" width="12" height="12" rx="2"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.88l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.88-.34 1.7 1.7 0 0 0-1 1.55V21a2 2 0 1 1-4 0v-.09a1.7 1.7 0 0 0-1.1-1.55 1.7 1.7 0 0 0-1.88.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.7 1.7 0 0 0 .34-1.88 1.7 1.7 0 0 0-1.55-1H3a2 2 0 1 1 0-4h.09a1.7 1.7 0 0 0 1.55-1.1 1.7 1.7 0 0 0-.34-1.88l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.7 1.7 0 0 0 1.88.34H9.1a1.7 1.7 0 0 0 1-1.55V3a2 2 0 1 1 4 0v.09a1.7 1.7 0 0 0 1 1.55 1.7 1.7 0 0 0 1.88-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.88V9.1a1.7 1.7 0 0 0 1.55 1H21a2 2 0 1 1 0 4h-.09a1.7 1.7 0 0 0-1.55 1z"/>',
  search: '<circle cx="11" cy="11" r="7"/><line x1="16.5" y1="16.5" x2="21" y2="21"/>',
  plus: '<line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>',
  play: '<polygon points="7 4 20 12 7 20 7 4"/>',
  stop: '<rect x="6" y="6" width="12" height="12" rx="2"/>',
  refresh: '<path d="M21 12a9 9 0 1 1-2.64-6.36"/><polyline points="21 3 21 9 15 9"/>',
  download: '<path d="M12 3v12"/><polyline points="7 10 12 15 17 10"/><path d="M4 20h16"/>',
  x: '<line x1="6" y1="6" x2="18" y2="18"/><line x1="18" y1="6" x2="6" y2="18"/>',
  trash: '<polyline points="3 6 5 6 21 6"/><path d="M8 6V4h8v2"/><path d="M6 6l1 15h10l1-15"/>',
  edit: '<path d="M4 20h4L20 8l-4-4L4 16z"/><path d="M14 6l4 4"/>',
  key: '<circle cx="8" cy="14" r="4"/><path d="M11 11l9-9M17 5l3 3M14 8l3 3"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3c3 3.5 3 14 0 18-3-4-3-14.5 0-18z"/>',
  zap: '<polygon points="13 2 4 14 11 14 10 22 20 10 13 10 13 2"/>',
  target: '<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="5"/><circle cx="12" cy="12" r="1"/>',
  menu: '<line x1="4" y1="7" x2="20" y2="7"/><line x1="4" y1="12" x2="20" y2="12"/><line x1="4" y1="17" x2="20" y2="17"/>',
  logout: '<path d="M10 4H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/>',
  chevron: '<polyline points="9 6 15 12 9 18"/>',
  alert: '<path d="M12 3L2 21h20z"/><line x1="12" y1="9" x2="12" y2="14"/><line x1="12" y1="17" x2="12.01" y2="17"/>',
  check: '<polyline points="4 12 9 17 20 6"/>',
  clock: '<circle cx="12" cy="12" r="9"/><polyline points="12 7 12 12 16 14"/>',
  layers: '<polygon points="12 3 21 8 12 13 3 8 12 3"/><polyline points="3 13 12 18 21 13"/><polyline points="3 18 12 23 21 18"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21c1.5-4 4.5-6 8-6s6.5 2 8 6"/>',
  terminal: '<rect x="3" y="4" width="18" height="16" rx="2"/><polyline points="7 9 10 12 7 15"/><line x1="13" y1="15" x2="17" y2="15"/>',
  spark: '<path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z"/><path d="M19 16l.9 2.1L22 19l-2.1.9L19 22l-.9-2.1L16 19l2.1-.9z"/>',
  arrow: '<line x1="19" y1="12" x2="5" y2="12"/><polyline points="11 18 5 12 11 6"/>',
  database: '<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v6c0 1.7 3.6 3 8 3s8-1.3 8-3V5"/><path d="M4 11v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
  copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  send: '<line x1="22" y1="2" x2="11" y2="13"/><polygon points="22 2 15 22 11 13 2 9 22 2"/>',
  route: '<circle cx="6" cy="19" r="2.5"/><circle cx="18" cy="5" r="2.5"/><path d="M8.5 19H14a3.5 3.5 0 0 0 0-7H9a3.5 3.5 0 0 1 0-7h6.5"/>',
  flag: '<path d="M5 21V3"/><path d="M5 4h12l-2 4 2 4H5"/>',
  lock: '<rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>',
  trophy: '<path d="M8 4h8v5a4 4 0 0 1-8 0z"/><path d="M8 5H4v2a4 4 0 0 0 4 4"/><path d="M16 5h4v2a4 4 0 0 1-4 4"/><path d="M12 13v5"/><path d="M8 21h8"/>'
};

function icon(name, cls = '') {
  return '<svg class="' + cls + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">' + (ICONS[name] || '') + '</svg>';
}

const app = document.getElementById('app');
document.body.insertAdjacentHTML('beforeend', '<div id="modal-root"></div><div id="drawer-root"></div><div id="toast-root" class="toast-root"></div><div id="command-root"></div>');
const modalRoot = document.getElementById('modal-root');
const drawerRoot = document.getElementById('drawer-root');
const toastRoot = document.getElementById('toast-root');
const commandRoot = document.getElementById('command-root');

const state = {
  user: null,
  bootstrap: null,
  route: { page: 'dashboard', id: '', tab: '' },
  projects: [],
  project: null,
  tasks: [],
  task: null,
  projectTab: 'overview',
  taskTab: 'logs',
  logs: [],
  logCursor: 0,
  es: null,
  checks: null,
  checksDefaults: [],
  settingsTab: 'providers',
  activity: [],
  researched: {},
  chat: { conversations: [], current: null, messages: [], providers: [], projects: [], running: false, runId: null, streamEl: null, streamText: '' }
};

function esc(v) {
  return String(v == null ? '' : v).replace(/[&<>"']/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
  });
}

function fmtTime(v) {
  if (!v) return '—';
  const d = new Date(v);
  if (isNaN(d.getTime())) return '—';
  return d.toLocaleString('zh-CN', { hour12: false, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
}

function relTime(v) {
  if (!v) return '—';
  const d = new Date(v);
  if (isNaN(d.getTime())) return '—';
  const diff = Date.now() - d.getTime();
  if (diff < 60000) return '刚刚';
  if (diff < 3600000) return Math.floor(diff / 60000) + ' 分钟前';
  if (diff < 86400000) return Math.floor(diff / 3600000) + ' 小时前';
  if (diff < 604800000) return Math.floor(diff / 86400000) + ' 天前';
  return fmtTime(v);
}

function sevLabel(s) {
  return { critical: '严重', high: '高危', medium: '中危', low: '低危', info: '信息' }[s] || s || '信息';
}
function statusLabel(s) {
  return { queued: '排队中', running: '运行中', done: '已完成', failed: '失败', stopped: '已停止', canceled: '已取消', open: '待复核', confirmed: '已确认', fixed: '已修复', ignored: '已忽略' }[s] || s;
}
function modeLabel(m) {
  return { recon: '侦察', full: '全量', ai: 'AI 自主' }[m] || m;
}
function stageLabel(s) {
  return { queued: '排队', init: '初始化', scope: '范围校验', subdomain: '子域枚举', ports: '端口扫描', http: 'Web 识别', crawl: '爬虫分析', paths: '路径探测', checks: '漏洞检测', nuclei: '模板扫描', ai: 'AI 研判', report: '报告生成', done: '完成', failed: '失败', stopped: '已停止' }[s] || s;
}
function sevBadge(s) { return '<span class="badge sev-' + esc(s || 'info') + '"><i class="bd"></i>' + sevLabel(s) + '</span>'; }
function statusBadge(s) { return '<span class="badge status-' + esc(s || 'open') + '"><i class="bd"></i>' + statusLabel(s) + '</span>'; }
function reviewLabel(s) {
  return { pending: '未复核', verified: '已独立验证', not_reproduced: '本轮未复现', needs_evidence: '待补证' }[s] || '未复核';
}
function reviewBadge(s) {
  const tone = s === 'verified' ? 'color:#34d399;border-color:rgba(52,211,153,.35)' : s === 'not_reproduced' ? 'color:#fb7185;border-color:rgba(251,113,133,.35)' : s === 'needs_evidence' ? 'color:#fbbf24;border-color:rgba(251,191,36,.35)' : '';
  return '<span class="badge badge-ghost" style="' + tone + '">' + reviewLabel(s) + '</span>';
}
function modeBadge(m) { return '<span class="badge badge-violet">' + modeLabel(m) + '</span>'; }
function techChips(list) {
  if (!list || !list.length) return '';
  return '<div class="chips">' + list.slice(0, 6).map(function (t) { return '<span class="chip">' + esc(t) + '</span>'; }).join('') + '</div>';
}

function loadingHTML(text) {
  return '<div class="loading-page"><div class="spinner"></div><div>' + esc(text || '正在加载数据...') + '</div></div>';
}
function emptyBlock(title, sub, ic) {
  return '<div class="empty">' + icon(ic || 'layers') + '<div class="empty-title">' + esc(title) + '</div><div class="empty-sub">' + esc(sub || '') + '</div></div>';
}
function errorPage(msg) {
  return '<div class="page"><div class="card"><div class="card-body">' + emptyBlock('加载失败', msg, 'alert') + '<div style="text-align:center"><button class="btn" id="retry-btn">重试</button></div></div></div></div>';
}

function toast(msg, type) {
  type = type || 'info';
  const ic = type === 'ok' ? 'check' : type === 'err' ? 'alert' : 'zap';
  const el = document.createElement('div');
  el.className = 'toast ' + type;
  el.innerHTML = icon(ic, 'ti') + '<div>' + esc(msg) + '</div>';
  toastRoot.appendChild(el);
  setTimeout(function () {
    el.style.opacity = '0';
    el.style.transform = 'translateY(8px)';
    el.style.transition = '0.3s';
    setTimeout(function () { el.remove(); }, 320);
  }, type === 'err' ? 6000 : 3800);
}

async function api(path, options) {
  options = options || {};
  const opts = Object.assign({ credentials: 'same-origin' }, options);
  opts.headers = Object.assign({}, options.headers || {});
  if (opts.body && typeof opts.body !== 'string') {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch('/api' + path, opts);
  if (res.status === 401) {
    state.user = null;
    renderLogin('会话已失效，请重新登录');
    throw new Error('未登录');
  }
  const ct = res.headers.get('content-type') || '';
  const data = ct.indexOf('json') >= 0 ? await res.json() : await res.text();
  if (!res.ok) throw new Error((data && data.error) || ('HTTP ' + res.status));
  return data;
}

function go(hash) {
  if (location.hash !== hash) location.hash = hash;
  scheduleRoute();
}

let routeTimer = null;
function scheduleRoute() {
  if (routeTimer) clearTimeout(routeTimer);
  routeTimer = setTimeout(function () { route(); }, 20);
}

function parseRoute() {
  const raw = location.hash.replace(/^#\/?/, '');
  const parts = raw.split('/');
  return { page: parts[0] || 'dashboard', id: parts[1] || '', tab: parts[2] || '' };
}

/* ---------------- auth ---------------- */

function authVisual() {
  return '<div class="login-visual">' +
    '<div class="scanline"></div>' +
    '<div class="login-brand">' +
      '<div class="login-logo">' + icon('target') + '</div>' +
      '<div><div class="login-title">黯穹</div><div class="login-sub">ANQIONG · OFFENSIVE SECURITY</div></div>' +
    '</div>' +
    '<div class="login-tag">全链自动化<br><em>渗透作战平台</em></div>' +
    '<div class="login-desc">从资产侦察、漏洞检测、AI 研判到证据报告的完整闭环。内置范围校验与操作审计，为授权安全测试而生。</div>' +
    '<div class="login-features">' +
      '<div class="feature-box"><b>多阶段扫描引擎</b><span>端口 / 指纹 / 路径 / 插件 / Nuclei</span></div>' +
      '<div class="feature-box"><b>AI 自主研判</b><span>攻击链推理与低风险验证</span></div>' +
      '<div class="feature-box"><b>攻击面图谱</b><span>资产与漏洞的可视化关联</span></div>' +
      '<div class="feature-box"><b>靶场编排</b><span>Docker 竞赛网络与 DC 虚拟机</span></div>' +
    '</div>' +
  '</div>';
}

function renderLogin(message) {
  state.user = null;
  if (state.es) { state.es.close(); state.es = null; }
  document.title = '登录 · 黯穹 ANQIONG';
  app.innerHTML = '<div class="login-screen">' + authVisual() +
    '<div class="login-form-wrap"><div class="login-card">' +
      '<h1>进入作战控制台</h1><div class="lsub">使用平台账号登录 · 仅限已授权目标</div>' +
      '<div class="login-err ' + (message ? 'show' : '') + '" id="auth-err">' + esc(message || '') + '</div>' +
      '<form id="login-form">' +
        '<div class="field"><label>账号</label><input class="input" id="login-user" autocomplete="username" placeholder="admin" required></div>' +
        '<div class="field"><label>密码</label><input class="input" id="login-pass" type="password" autocomplete="current-password" placeholder="输入密码" required></div>' +
        '<button class="btn btn-primary" type="submit" id="login-btn">登录平台</button>' +
      '</form>' +
      '<div class="login-foot">继续使用即表示你已获得目标系统的书面测试授权。<br>未经授权的扫描与攻击行为可能违反法律法规。</div>' +
    '</div></div></div>';
  const form = document.getElementById('login-form');
  form.addEventListener('submit', async function (e) {
    e.preventDefault();
    const btn = document.getElementById('login-btn');
    btn.disabled = true; btn.innerHTML = '<span class="spinner"></span> 验证中';
    try {
      const user = await api('/login', { method: 'POST', body: { username: document.getElementById('login-user').value.trim(), password: document.getElementById('login-pass').value } });
      state.user = user;
      renderShell();
      route();
    } catch (err) {
      const box = document.getElementById('auth-err');
      box.textContent = err.message; box.classList.add('show');
      btn.disabled = false; btn.textContent = '登录平台';
    }
  });
  setTimeout(function () { const el = document.getElementById('login-user'); if (el) el.focus(); }, 50);
}

function renderSetup(message) {
  document.title = '初始化 · 黯穹 ANQIONG';
  app.innerHTML = '<div class="login-screen">' + authVisual() +
    '<div class="login-form-wrap"><div class="login-card">' +
      '<h1>初始化平台</h1><div class="lsub">创建第一个管理员账号 · 使用启动日志中的初始化令牌</div>' +
      '<div class="login-err ' + (message ? 'show' : '') + '" id="auth-err">' + esc(message || '') + '</div>' +
      '<form id="setup-form">' +
        '<div class="field"><label>初始化令牌</label><input class="input mono" id="setup-token" placeholder="终端启动日志中打印的令牌" required></div>' +
        '<div class="field"><label>管理员账号</label><input class="input" id="setup-user" placeholder="至少 3 个字符" required></div>' +
        '<div class="field"><label>密码</label><input class="input" id="setup-pass" type="password" placeholder="至少 8 位" required></div>' +
        '<div class="field"><label>确认密码</label><input class="input" id="setup-pass2" type="password" required></div>' +
        '<button class="btn btn-primary" type="submit" id="setup-btn">创建并进入</button>' +
      '</form>' +
      '<div class="login-foot">初始化令牌位于服务启动日志，或数据目录下的 setup-token 文件。<br>平台不会上传任何测试数据到外部。</div>' +
    '</div></div></div>';
  document.getElementById('setup-form').addEventListener('submit', async function (e) {
    e.preventDefault();
    const p1 = document.getElementById('setup-pass').value;
    const p2 = document.getElementById('setup-pass2').value;
    if (p1 !== p2) { const box = document.getElementById('auth-err'); box.textContent = '两次输入的密码不一致'; box.classList.add('show'); return; }
    const btn = document.getElementById('setup-btn');
    btn.disabled = true; btn.innerHTML = '<span class="spinner"></span> 创建中';
    try {
      const user = await api('/setup', { method: 'POST', body: {
        token: document.getElementById('setup-token').value.trim(),
        username: document.getElementById('setup-user').value.trim(),
        password: p1
      }});
      state.user = user;
      renderShell();
      route();
      toast('平台初始化完成', 'ok');
    } catch (err) {
      const box = document.getElementById('auth-err');
      box.textContent = err.message; box.classList.add('show');
      btn.disabled = false; btn.textContent = '创建并进入';
    }
  });
}

/* ---------------- shell ---------------- */

const NAV = [
  { page: 'dashboard', label: '作战总览', icon: 'grid' },
  { page: 'chat', label: 'AI 助手', icon: 'spark' },
  { page: 'competition', label: '赛事中心', icon: 'target' },
  { page: 'projects', label: '项目空间', icon: 'folder' },
  { page: 'tasks', label: '扫描任务', icon: 'activity' },
  { page: 'supervisor', label: '任务守护', icon: 'shield' },
  { page: 'manual', label: '作战手册', icon: 'target' },
  { page: 'assets', label: '资产测绘', icon: 'server' },
  { page: 'findings', label: '漏洞中心', icon: 'shield' },
  { page: 'chains', label: '利用链', icon: 'route' },
  { page: 'reports', label: '报告中心', icon: 'file' },
  { group: '作战资源' },
  { page: 'awareness', label: '意识演练', icon: 'send' },
  { page: 'remote', label: '远程控制台', icon: 'terminal' },
  { page: 'labstudio', label: '赛题工坊', icon: 'flask' },
  { page: 'lab', label: '靶场编排', icon: 'flask' },
  { page: 'settings', label: '模型与设置', icon: 'settings' },
  { page: 'audit', label: '审计日志', icon: 'clock' }
];

function renderShell() {
  const initials = (state.user && state.user.username ? state.user.username.slice(0, 1) : 'Z').toUpperCase();
  app.innerHTML =
    '<div class="layout">' +
      '<div class="sidebar-backdrop" id="sidebar-backdrop"></div>' +
      '<aside class="sidebar" id="sidebar">' +
        '<div class="brand"><div class="brand-mark">' + icon('target') + '</div><div><div class="brand-name">黯穹</div><div class="brand-sub">ANQIONG</div></div></div>' +
        '<nav class="nav" id="nav">' + NAV.map(function (n) {
          if (n.group) return '<div class="nav-group">' + n.group + '</div>';
          return '<a class="nav-item" data-page="' + n.page + '" href="#/' + n.page + '"><span class="nav-icon">' + icon(n.icon) + '</span><span>' + n.label + '</span></a>';
        }).join('') + '</nav>' +
        '<div class="sidebar-footer">' +
          '<div class="user-chip"><div class="avatar">' + esc(initials) + '</div><div class="user-meta"><div class="user-name">' + esc(state.user.username) + '</div><div class="user-role">' + (state.user.role === 'admin' ? '系统管理员' : '操作员') + '</div></div>' +
          '<button class="logout-btn" id="logout-btn" title="退出登录">' + icon('logout') + '</button></div>' +
          '<div class="side-version"><span>ANQIONG v' + esc((state.bootstrap && state.bootstrap.version) || '1.0.0') + '</span><span>SEC-OPS</span></div>' +
        '</div>' +
      '</aside>' +
      '<div class="main">' +
        '<header class="topbar">' +
          '<button class="btn btn-icon menu-btn" id="menu-btn">' + icon('menu') + '</button>' +
          '<div><div class="page-title" id="page-title">作战总览</div><div class="page-crumb" id="page-crumb">DASHBOARD</div></div>' +
          '<div class="topbar-right">' +
            '<button class="btn btn-icon" id="reload-btn" title="强制刷新前端资源">' + icon('refresh') + '</button>' +
            '<button class="cmd-trigger" id="cmd-trigger">' + icon('search') + '<span>搜索或跳转</span><kbd>Ctrl K</kbd></button>' +
            '<span class="live" id="live"><span class="live-dot"></span><span>实时链路</span></span>' +
            '<button class="btn btn-sm" id="new-project-btn">' + icon('plus') + ' 新建项目</button>' +
            '<div class="avatar" title="' + esc(state.user.username) + '">' + esc(initials) + '</div>' +
          '</div>' +
        '</header>' +
        '<main class="view" id="view"></main>' +
      '</div>' +
    '</div>';
  document.getElementById('logout-btn').addEventListener('click', async function () {
    try { await api('/logout', { method: 'POST' }); } catch (e) {}
    renderLogin();
  });
  document.getElementById('new-project-btn').addEventListener('click', function () { openProjectModal(null); });
  document.getElementById('reload-btn').addEventListener('click', function () { location.href = '/?v=' + Date.now() + (location.hash || '#/dashboard'); });
  document.getElementById('cmd-trigger').addEventListener('click', openCommandPalette);
  if (!state.cmdBound) {
    state.cmdBound = true;
    document.addEventListener('keydown', function (e) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        openCommandPalette();
      } else if (e.key === 'Escape' && commandRoot.innerHTML) {
        closeCommandPalette();
      }
    });
  }
  const sidebarEl = document.getElementById('sidebar');
  const backdropEl = document.getElementById('sidebar-backdrop');
  const closeSidebar = function () { sidebarEl.classList.remove('open'); backdropEl.classList.remove('show'); };
  document.getElementById('menu-btn').addEventListener('click', function () {
    sidebarEl.classList.toggle('open');
    backdropEl.classList.toggle('show', sidebarEl.classList.contains('open'));
  });
  backdropEl.addEventListener('click', closeSidebar);
  sidebarEl.querySelectorAll('.nav-item').forEach(function (item) { item.addEventListener('click', closeSidebar); });
  if (!state.hashBound) {
    state.hashBound = true;
    document.addEventListener('click', function (e) {
      const anchor = e.target && e.target.closest ? e.target.closest('a[href^="#/"]') : null;
      if (!anchor) return;
      e.preventDefault();
      const target = anchor.getAttribute('href');
      closeSidebar();
      if (location.hash !== target) location.hash = target;
      scheduleRoute();
    });
  }
  if (!state.routeBound) {
    state.routeBound = true;
    window.addEventListener('hashchange', scheduleRoute);
  }
  connectEvents();
  markNav();
}

function markNav() {
  const page = state.route.page;
  document.querySelectorAll('.nav-item').forEach(function (el) {
    el.classList.toggle('active', el.getAttribute('data-page') === page);
  });
}

function setCrumb(title, crumb) {
  const t = document.getElementById('page-title');
  const c = document.getElementById('page-crumb');
  if (t) t.textContent = title;
  if (c) c.textContent = crumb || '';
  document.title = title + ' · 黯穹 ANQIONG';
}

async function route() {
  if (!state.user) return;
  state.route = parseRoute();
  closeDrawer(); closeModal();
  const view = document.getElementById('view');
  if (!view) return;
  const sidebar = document.getElementById('sidebar');
  if (sidebar) sidebar.classList.remove('open');
  const backdrop = document.getElementById('sidebar-backdrop');
  if (backdrop) backdrop.classList.remove('show');
  markNav();
  view.innerHTML = loadingHTML();
  try {
    const r = state.route;
    if (r.page === 'dashboard') await pageDashboard();
    else if (r.page === 'chat') await pageChat(r.id);
    else if (r.page === 'competition') await pageCompetition(r.id);
    else if (r.page === 'projects') await pageProjects();
    else if (r.page === 'project') await pageProject(r.id);
    else if (r.page === 'tasks') await pageTasks();
    else if (r.page === 'task') await pageTask(r.id);
    else if (r.page === 'supervisor') await pageSupervisor();
    else if (r.page === 'manual') await pageManual();
    else if (r.page === 'awareness') await pageAwareness();
    else if (r.page === 'remote') await pageRemote();
    else if (r.page === 'labstudio') await pageLabStudio();
    else if (r.page === 'assets') await pageAssets();
    else if (r.page === 'findings') await pageFindings();
    else if (r.page === 'chains') await pageChains();
    else if (r.page === 'chain') await pageChain(r.id);
    else if (r.page === 'reports') await pageReports();
    else if (r.page === 'lab') await pageLab();
    else if (r.page === 'settings') await pageSettings(r.id || 'providers');
    else if (r.page === 'audit') await pageAudit();
    else { setCrumb('未找到页面', '404'); view.innerHTML = errorPage('页面不存在'); }
  } catch (e) {
    if (e && e.message === '未登录') return;
    view.innerHTML = errorPage(e.message || '未知错误');
    const retry = document.getElementById('retry-btn');
    if (retry) retry.addEventListener('click', route);
  }
}

/* ---------------- SSE ---------------- */

function connectEvents() {
  if (state.es) { state.es.close(); state.es = null; }
  const live = document.getElementById('live');
  const es = new EventSource('/api/events');
  state.es = es;
  es.onopen = function () { if (live) { live.classList.add('online'); live.classList.remove('offline'); } };
  es.onerror = function () { if (live) { live.classList.remove('online'); live.classList.add('offline'); } };
  const types = ['log', 'task', 'progress', 'finding', 'asset', 'ai', 'report', 'chat', 'goal'];
  types.forEach(function (t) {
    es.addEventListener(t, function (e) {
      let evt;
      try { evt = JSON.parse(e.data); } catch (_) { return; }
      handleEvent(evt);
    });
  });
}

function handleEvent(evt) {
  if (evt.type === 'chat' && evt.data && typeof handleChatEvent === 'function') {
    handleChatEvent(evt.data);
  }
  if (evt.type === 'finding' && evt.data) {
    pushActivity({ type: 'finding', key: 'finding:' + evt.data.id, text: '[' + sevLabel(evt.data.severity) + '] ' + evt.data.title, tone: evt.data.severity, icon: 'shield', findingId: evt.data.id, ts: evt.ts });
  } else if (evt.type === 'task' && evt.data && evt.data.status) {
    const name = evt.data.name || (state.task && state.task.name) || evt.task_id;
    pushActivity({ type: 'task', key: 'task:' + evt.task_id + ':' + evt.data.status, text: '任务' + statusLabel(evt.data.status) + '：' + name, tone: evt.data.status === 'failed' ? 'critical' : 'info', icon: 'activity', ts: evt.ts });
  } else if (evt.type === 'report' && evt.data) {
    pushActivity({ type: 'report', key: 'report:' + (evt.data.id || evt.task_id), text: '报告已生成：' + (evt.data.title || '渗透测试报告'), tone: 'low', icon: 'file', ts: evt.ts });
  }
  const onTask = state.route.page === 'task' && state.task && evt.task_id === state.task.id;
  if (onTask) {
    if (evt.type === 'log' && evt.data) appendLogEntry(evt.data);
    if (evt.type === 'progress' && evt.data) updateProgress(evt.data);
    if (evt.type === 'task') {
      const d = evt.data || {};
      const st = d.status || '';
      if (st) updateTaskStatusBadge(st);
      if (d.ai === 'done') loadTaskAI();
      if (st === 'done' || st === 'failed' || st === 'stopped') {
        setTimeout(function () { softReloadTask(); }, 700);
      }
    }
    if (evt.type === 'finding' && evt.data) {
      toast('[' + sevLabel(evt.data.severity) + '] ' + evt.data.title, 'err');
      if (state.taskTab === 'findings') loadTaskTab(state.taskTab);
    }
    if (evt.type === 'goal' && state.taskTab === 'overview' && !(document.activeElement && document.activeElement.id === 'goal-new-text')) loadTaskTab('overview');
    if (evt.type === 'report') {
      if (state.taskTab === 'report') loadTaskTab('report');
    }
  } else if (evt.type === 'finding' && evt.data && (evt.data.severity === 'critical' || evt.data.severity === 'high')) {
    toast('[' + sevLabel(evt.data.severity) + '] ' + evt.data.title, 'err');
  }
}

function updateTaskStatusBadge(st) {
  const el = document.getElementById('task-status-badge');
  if (el) el.innerHTML = statusBadge(st);
  const stop = document.getElementById('stop-task-btn');
  const restart = document.getElementById('restart-task-btn');
  if (stop) stop.classList.toggle('hidden', st !== 'running' && st !== 'queued');
  if (restart) restart.classList.toggle('hidden', st === 'running' || st === 'queued');
  if (state.task) state.task.status = st;
}

function stageSkipped(stage) {
  const o = (state.task && state.task.options) || {};
  if (stage === 'nuclei') return !o.nuclei;
  if (stage === 'ai') return !o.ai;
  if (stage === 'crawl') return o.crawl === false;
  if (stage === 'subdomain') return o.subdomain === false;
  return false;
}

function updateProgress(d) {
  const bar = document.getElementById('task-progress-fill');
  const pct = document.getElementById('task-progress-pct');
  const stage = document.getElementById('task-progress-stage');
  if (bar) bar.style.width = (d.progress || 0) + '%';
  if (pct) pct.textContent = (d.progress || 0) + '%';
  if (stage) stage.textContent = stageLabel(d.stage || '');
  document.querySelectorAll('.stage').forEach(function (el) {
    const s = el.getAttribute('data-stage');
    el.classList.remove('active', 'done', 'skipped');
    if (stageSkipped(s)) { el.classList.add('skipped'); return; }
    const order = ['scope', 'subdomain', 'ports', 'http', 'crawl', 'paths', 'checks', 'nuclei', 'ai', 'report', 'done'];
    const cur = order.indexOf(d.stage);
    const idx = order.indexOf(s);
    if (cur >= 0 && idx >= 0 && idx < cur) el.classList.add('done');
    if (s === d.stage) el.classList.add('active');
  });
}

function appendLogEntry(log) {
  if (!log || !log.id) return;
  if (log.id <= state.logCursor) return;
  state.logCursor = log.id;
  state.logs.push(log);
  if (state.taskTab !== 'logs') return;
  const box = document.getElementById('log-console');
  if (!box) return;
  const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 80;
  box.insertAdjacentHTML('beforeend', logLineHTML(log));
  if (atBottom) box.scrollTop = box.scrollHeight;
}

function logLineHTML(log) {
  const cls = (log.level || 'info').toLowerCase();
  const t = new Date(log.ts);
  const time = isNaN(t.getTime()) ? '--:--:--' : t.toLocaleTimeString('zh-CN', { hour12: false });
  return '<div class="log-line ' + esc(cls) + '"><span class="log-time">' + time + '</span><span class="log-level ' + esc(cls) + '">' + esc(cls) + '</span><span class="log-msg">' + esc(log.message) + '</span></div>';
}

/* ---------------- modal / drawer ---------------- */

function openModal(html, wide) {
  const cls = wide === 'xwide' ? 'xwide' : (wide ? 'wide' : '');
  modalRoot.innerHTML = '<div class="modal-mask"><div class="modal ' + cls + '">' + html + '</div></div>';
  const mask = modalRoot.querySelector('.modal-mask');
  mask.addEventListener('click', function (e) { if (e.target === mask) closeModal(); });
  modalRoot.querySelectorAll('[data-close]').forEach(function (el) { el.addEventListener('click', closeModal); });
}
function closeModal() { modalRoot.innerHTML = ''; }

function confirmAction(title, text, okText, fn) {
  openModal('<div class="modal-head"><div class="modal-title">' + esc(title) + '</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="alert red">' + esc(text) + '</div></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-danger" id="confirm-ok">' + esc(okText || '确认') + '</button></div>');
  document.getElementById('confirm-ok').addEventListener('click', async function () {
    this.disabled = true;
    try { await fn(); closeModal(); } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

async function openFinding(id) {
  let f;
  try { f = await api('/findings/' + id); } catch (e) { toast(e.message, 'err'); return; }
  drawerRoot.innerHTML = '<div class="drawer-mask"></div><aside class="drawer">' +
    '<div class="drawer-head"><div class="flex" style="justify-content:space-between;align-items:flex-start"><div>' + sevBadge(f.severity) + ' <span class="badge badge-ghost">' + esc(f.check_id) + '</span></div><button class="btn btn-icon drawer-close" id="drawer-close">' + icon('x') + '</button></div>' +
    '<div style="font-size:17px;font-weight:800;margin-top:10px;line-height:1.4">' + esc(f.title) + '</div>' +
    '<div class="mono small muted" style="margin-top:6px;word-break:break-all">' + esc(f.url) + '</div></div>' +
    '<div class="drawer-body">' +
      '<div class="grid-2 mb-16"><div class="info-item"><div class="k">严重级别</div><div class="v">' + sevBadge(f.severity) + '</div></div><div class="info-item"><div class="k">处理状态</div><div class="v">' + statusBadge(f.status) + '</div></div></div>' +
      '<dl class="kv mb-16"><dt>分类</dt><dd>' + esc(f.category || '未分类') + '</dd><dt>CVSS</dt><dd>' + (f.cvss ? f.cvss.toFixed(1) : '—') + '</dd><dt>发现时间</dt><dd>' + fmtTime(f.created_at) + '</dd><dt>目标</dt><dd>' + esc(f.url) + '</dd></dl>' +
      (f.description ? '<div class="detail-section"><h4>漏洞描述</h4><p>' + esc(f.description) + '</p></div>' : '') +
      (f.evidence ? '<div class="detail-section"><h4>证据</h4><div class="evidence">' + esc(f.evidence) + '</div></div>' : '') +
      (f.remediation ? '<div class="detail-section"><h4>修复建议</h4><p>' + esc(f.remediation) + '</p></div>' : '') +
      (f.next_step ? '<div class="detail-section"><h4>下一步验证</h4><p>' + esc(f.next_step) + '</p></div>' : '') +
      '<div class="detail-section"><h4>证据完整性</h4>' +
        '<div class="info-note"><div class="tiny muted mb-8">SHA-256 证据哈希在发现写入时生成，用于核对证据是否被修改。</div>' +
        '<div class="mono small" id="evidence-hash" style="word-break:break-all">' + esc(f.evidence_hash || '未记录') + '</div>' +
        '<div class="actions mt-12"><button class="btn btn-sm" id="verify-evidence">' + icon('shield') + ' 校验证据</button><span class="small muted" id="verify-result"></span></div></div>' +
      '</div>' +
      '<div class="detail-section"><h4>独立复核</h4><div class="info-note">' +
        '<div class="tiny muted mb-8">把「原始发现」和「独立复现」分开。已独立验证需附新的复现请求/命令输出或负对照，不能只引用原始发现。</div>' +
        (f.reviewed_by || f.reviewed_at ? '<div class="tiny muted mb-8">上次复核：' + esc(f.reviewed_by || '未记录') + ' · ' + esc(fmtTime(f.reviewed_at)) + '</div>' : '') +
        '<select class="select" id="review-status" style="width:160px">' +
          ['pending', 'verified', 'not_reproduced', 'needs_evidence'].map(function (s) { return '<option value="' + s + '"' + ((f.review_status || 'pending') === s ? ' selected' : '') + '>' + reviewLabel(s) + '</option>'; }).join('') +
        '</select>' +
        '<textarea class="input mt-8" id="review-note" rows="3" placeholder="复核说明：复现请求/命令输出、基线或未复现原因（至少 8 个字）">' + esc(f.review_note || '') + '</textarea>' +
        '<details class="mt-8"><summary class="small muted">复核证据副本（已独立验证至少填请求或响应；可选负对照）</summary>' +
          '<textarea class="input mt-8" id="review-request" rows="3" placeholder="复核请求副本：独立发出、与原始发现不同的请求">' + esc(f.review_request || '') + '</textarea>' +
          '<textarea class="input mt-8" id="review-response" rows="3" placeholder="复核响应副本：状态行、关键响应头/正文">' + esc(f.review_response || '') + '</textarea>' +
          '<textarea class="input mt-8" id="review-negative-control" rows="2" placeholder="负对照：不存在的路径/无权限身份等应失败的请求">' + esc(f.review_negative_control || '') + '</textarea>' +
        '</details>' +
        '<div class="actions mt-12"><button class="btn btn-sm btn-primary" id="review-save">' + icon('check') + ' 保存复核结论</button><span class="small muted" id="review-result">' + reviewBadge(f.review_status) + '</span></div>' +
      '</div></div>' +
      '<div class="detail-section"><h4>利用链</h4><div class="info-note">漏洞确认只是链的起点。建立利用链后继续记录每次尝试与证据，链未收口前项目不可交付。</div>' +
        '<div class="actions mt-12"><button class="btn btn-sm btn-primary" id="chain-open">' + icon('route') + ' 建立利用链</button><span class="small muted" id="chain-status"></span></div></div>' +
      '<div class="detail-section"><h4>标记状态</h4>' +
        ((f.severity === 'high' || f.severity === 'critical') && f.review_status !== 'verified' ? '<div class="info-note mb-8" style="color:#fbbf24">该漏洞为高危/严重，需先在「独立复核」标记为已独立验证，才能确认。</div>' : '') +
        '<div class="actions">' +
        ['open', 'confirmed', 'fixed', 'ignored'].map(function (s) { return '<button class="btn btn-sm ' + (f.status === s ? 'btn-primary' : '') + '" data-fstatus="' + s + '">' + statusLabel(s) + '</button>'; }).join('') +
      '</div></div>' +
    '</div></aside>';
  document.getElementById('drawer-close').addEventListener('click', closeDrawer);
  document.getElementById('verify-evidence').addEventListener('click', async function () {
    const out = document.getElementById('verify-result');
    try {
      const v = await api('/findings/' + f.id + '/verify');
      out.textContent = v.valid ? '校验通过' : '校验不一致：证据可能已被修改';
      out.style.color = v.valid ? '#34d399' : '#fb7185';
      const hashEl = document.getElementById('evidence-hash');
      if (hashEl) hashEl.textContent = v.computed || f.evidence_hash || '未记录';
    } catch (e) { out.textContent = e.message; out.style.color = '#fb7185'; }
  });
  document.getElementById('review-save').addEventListener('click', async function () {
    const status = document.getElementById('review-status').value;
    const note = document.getElementById('review-note').value.trim();
    const request = document.getElementById('review-request').value.trim();
    const response = document.getElementById('review-response').value.trim();
    const negativeControl = document.getElementById('review-negative-control').value.trim();
    const out = document.getElementById('review-result');
    this.disabled = true;
    try {
      const updated = await api('/findings/' + f.id + '/review', { method: 'POST', body: { status: status, note: note, review_request: request, review_response: response, review_negative_control: negativeControl } });
      f.review_status = updated.review_status;
      f.review_note = updated.review_note;
      f.reviewed_by = updated.reviewed_by;
      f.reviewed_at = updated.reviewed_at;
      f.review_request = updated.review_request;
      f.review_response = updated.review_response;
      f.review_negative_control = updated.review_negative_control;
      out.innerHTML = reviewBadge(updated.review_status);
      toast('复核结论已保存：' + reviewLabel(updated.review_status), 'ok');
    } catch (e) { toast(e.message, 'err'); }
    this.disabled = false;
  });
  const chainBtn = document.getElementById('chain-open');
  if (chainBtn) {
    api('/chains?limit=1000&project_id=' + encodeURIComponent(f.project_id)).then(function (list) {
      const existing = (list || []).find(function (c) { return c.finding_id === f.id; });
      if (existing) {
        chainBtn.textContent = '打开利用链';
        chainBtn.addEventListener('click', function () { closeDrawer(); go('#/chain/' + existing.id); });
        const st = document.getElementById('chain-status');
        if (st) st.textContent = (existing.status === 'open' ? '进行中 · ' : existing.status === 'closed' ? '已收口 · ' : '已放弃 · ') + existing.depth_label;
      } else {
        chainBtn.addEventListener('click', function () { openChainModal(f); });
      }
    }).catch(function () {
      chainBtn.addEventListener('click', function () { openChainModal(f); });
    });
  }
  drawerRoot.querySelector('.drawer-mask').addEventListener('click', closeDrawer);
  drawerRoot.querySelectorAll('[data-fstatus]').forEach(function (btn) {
    btn.addEventListener('click', async function () {
      const st = btn.getAttribute('data-fstatus');
      try {
        await api('/findings/' + f.id, { method: 'PATCH', body: { status: st } });
        f.status = st;
        toast('状态已更新为「' + statusLabel(st) + '」', 'ok');
        drawerRoot.querySelectorAll('[data-fstatus]').forEach(function (b) { b.classList.remove('btn-primary'); });
        btn.classList.add('btn-primary');
        const badges = document.querySelectorAll('[data-finding-badge="' + f.id + '"]');
        badges.forEach(function (b) { b.outerHTML = statusBadge(st).replace('<span ', '<span data-finding-badge="' + f.id + '" '); });
      } catch (e) { toast(e.message, 'err'); }
    });
  });
}
function closeDrawer() { drawerRoot.innerHTML = ''; }

/* ---------------- command palette ---------------- */

function commandItems() {
  const items = [
    { label: '打开 AI 助手', hint: '对话', icon: 'spark', run: function () { go('#/chat'); } },
    { label: '新建 AI 对话', hint: '对话', icon: 'plus', run: function () { newChatConversation(); } },
    { label: '新建授权项目', hint: '动作', icon: 'plus', run: function () { openProjectModal(null); } },
    { label: '新建扫描任务', hint: '动作', icon: 'play', run: function () { openTaskModal(state.projects[0], state.projects); } },
    { label: '启动靶场 / 导入项目', hint: '靶场', icon: 'flask', run: function () { go('#/lab'); } },
    { label: '配置模型端点', hint: '设置', icon: 'cpu', run: function () { go('#/settings/providers'); } },
    { label: '强制刷新前端资源', hint: '动作', icon: 'refresh', run: function () { location.href = '/?v=' + Date.now() + (location.hash || '#/dashboard'); } }
  ];
  NAV.filter(function (n) { return !n.group; }).forEach(function (n) {
    items.push({ label: n.label, hint: '页面', icon: n.icon, run: function () { go('#/' + n.page); } });
  });
  state.projects.forEach(function (p) {
    items.push({ label: p.name, hint: '项目 · ' + (p.finding_count || 0) + ' 漏洞', icon: 'folder', run: function () { go('#/project/' + p.id); } });
  });
  return items;
}

function openCommandPalette() {
  if (!state.projects.length) {
    api('/projects').then(function (ps) { state.projects = ps; openCommandPalette(); }).catch(function () {});
        return;
  }
  const items = commandItems();
  let filtered = items.slice();
  let active = 0;
  commandRoot.innerHTML = '<div class="cmd-mask"><div class="cmd">' +
    '<div class="cmd-input">' + icon('search') + '<input id="cmd-input" placeholder="搜索页面、项目或动作..." autocomplete="off"><kbd>ESC</kbd></div>' +
    '<div class="cmd-list" id="cmd-list"></div>' +
    '<div class="cmd-foot"><span>↑↓ 选择</span><span>Enter 执行</span><span>Ctrl K 随时打开</span></div>' +
    '</div></div>';
  const mask = commandRoot.querySelector('.cmd-mask');
  const input = document.getElementById('cmd-input');
  const list = document.getElementById('cmd-list');
  const setActive = function (idx) {
    if (!filtered.length) return;
    active = (idx + filtered.length) % filtered.length;
    list.querySelectorAll('.cmd-item').forEach(function (el, i) { el.classList.toggle('active', i === active); });
    const cur = list.querySelectorAll('.cmd-item')[active];
    if (cur) cur.scrollIntoView({ block: 'nearest' });
  };
  const render = function () {
    const q = input.value.trim().toLowerCase();
    filtered = items.filter(function (i) { return (i.label + ' ' + i.hint).toLowerCase().indexOf(q) >= 0; });
    active = 0;
    list.innerHTML = filtered.length ? filtered.map(function (i, idx) {
      return '<button class="cmd-item ' + (idx === 0 ? 'active' : '') + '" data-idx="' + idx + '"><span class="cmd-ic">' + icon(i.icon) + '</span><span class="cmd-label">' + esc(i.label) + '</span><span class="cmd-hint">' + esc(i.hint) + '</span></button>';
    }).join('') : '<div class="cmd-empty">没有匹配结果</div>';
    list.querySelectorAll('.cmd-item').forEach(function (el) {
      el.addEventListener('click', function () {
        const item = filtered[parseInt(el.getAttribute('data-idx'), 10)];
        closeCommandPalette();
        if (item) item.run();
      });
    });
  };
  mask.addEventListener('click', function (e) { if (e.target === mask) closeCommandPalette(); });
  input.addEventListener('input', render);
  input.addEventListener('keydown', function (e) {
    if (e.key === 'ArrowDown') { e.preventDefault(); setActive(active + 1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setActive(active - 1); }
    else if (e.key === 'Enter') { e.preventDefault(); const item = filtered[active]; closeCommandPalette(); if (item) item.run(); }
    else if (e.key === 'Escape') { closeCommandPalette(); }
  });
  render();
  setTimeout(function () { input.focus(); }, 30);
}

function closeCommandPalette() { commandRoot.innerHTML = ''; }

/* ---------------- markdown / graph ---------------- */

function stripInline(s) {
  return s.replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
    .replace(/`([^`]+)`/g, '<code>$1</code>')
    .replace(/\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)/g, '<a href="$2" target="_blank" rel="noopener">$1</a>')
    .replace(/\*(.+?)\*/g, '<em>$1</em>');
}
function splitRow(line) {
  let s = line.trim();
  if (s.startsWith('|')) s = s.slice(1);
  if (s.endsWith('|')) s = s.slice(0, -1);
  return s.split('|').map(function (x) { return x.trim(); });
}
function mdRender(src) {
  const lines = esc(src || '').split(/\r?\n/);
  const out = [];
  let inCode = false, codeBuf = [], inList = false, listType = 'ul';
  function flushList() { if (inList) { out.push('</' + listType + '>'); inList = false; } }
  for (let i = 0; i < lines.length; i++) {
    let line = lines[i];
    if (/^\s*```/.test(line)) {
      if (inCode) { out.push('<pre><code>' + codeBuf.join('\n') + '</code></pre>'); codeBuf = []; inCode = false; }
      else { flushList(); inCode = true; }
      continue;
    }
    if (inCode) { codeBuf.push(line); continue; }
    if (!line.trim()) { flushList(); continue; }
    if (line.indexOf('|') >= 0 && i + 1 < lines.length && /^[\s|:\-]+$/.test(lines[i + 1]) && lines[i + 1].indexOf('-') >= 0) {
      flushList();
      const head = splitRow(line);
      const rows = [];
      i += 2;
      while (i < lines.length && lines[i].indexOf('|') >= 0 && lines[i].trim()) { rows.push(splitRow(lines[i])); i++; }
      i--;
      out.push('<table><thead><tr>' + head.map(function (c) { return '<th>' + stripInline(c) + '</th>'; }).join('') + '</tr></thead><tbody>' +
        rows.map(function (r) { return '<tr>' + head.map(function (_, j) { return '<td>' + stripInline(r[j] || '') + '</td>'; }).join('') + '</tr>'; }).join('') + '</tbody></table>');
      continue;
    }
    let m = line.match(/^(#{1,6})\s+(.*)$/);
    if (m) { flushList(); out.push('<h' + m[1].length + '>' + stripInline(m[2]) + '</h' + m[1].length + '>'); continue; }
    if (/^\s*---+$/.test(line)) { flushList(); out.push('<hr>'); continue; }
    if (/^\s*&gt;\s?/.test(line)) {
      flushList();
      const quote = [line.replace(/^\s*&gt;\s?/, '')];
      while (i + 1 < lines.length && /^\s*&gt;\s?/.test(lines[i + 1])) {
        i++;
        quote.push(lines[i].replace(/^\s*&gt;\s?/, ''));
      }
      out.push('<blockquote>' + quote.map(function (q) { return stripInline(q.replace(/\s{2,}$/, '')); }).join('<br>') + '</blockquote>');
      continue;
    }
    m = line.match(/^\s*[-*+]\s+(.*)$/);
    if (m) { if (!inList || listType !== 'ul') { flushList(); out.push('<ul>'); inList = true; listType = 'ul'; } out.push('<li>' + stripInline(m[1]) + '</li>'); continue; }
    m = line.match(/^\s*\d+\.\s+(.*)$/);
    if (m) { if (!inList || listType !== 'ol') { flushList(); out.push('<ol>'); inList = true; listType = 'ol'; } out.push('<li>' + stripInline(m[1]) + '</li>'); continue; }
    flushList();
    out.push('<p>' + stripInline(line) + '</p>');
  }
  if (inCode) out.push('<pre><code>' + codeBuf.join('\n') + '</code></pre>');
  flushList();
  return out.join('\n');
}

function sevColor(s) {
  return { critical: '#fb7185', high: '#fb923c', medium: '#fbbf24', low: '#60a5fa', info: '#6f86a3' }[s] || '#6f86a3';
}

function riskScoreCounts(critical, high, medium, low) {
  return Math.min(100, Math.round(critical * 30 + high * 12 + medium * 4 + low * 1));
}
function riskScoreMap(sev) {
  return riskScoreCounts(sev.critical || 0, sev.high || 0, sev.medium || 0, sev.low || 0);
}
function riskColor(score) {
  if (score >= 70) return '#fb7185';
  if (score >= 40) return '#fbbf24';
  if (score >= 15) return '#60a5fa';
  return '#34d399';
}
function riskLabel(score) {
  if (score >= 70) return '极高风险';
  if (score >= 40) return '高风险';
  if (score >= 15) return '中等风险';
  return '低风险';
}

const CHAIN_STAGES = [
  { key: 'recon', label: '侦察 / 暴露面', checks: ['git_exposure', 'env_exposure', 'backup_files', 'dir_listing', 'actuator', 'swagger', 'phpinfo', 'server_status', 'druid', 'pprof', 'sensitive_files', 'js_secret', 'security_headers', 'cors', 'security_cookies', 'waf_detect'] },
  { key: 'access', label: '初始访问', checks: ['weak_basic', 'weak_form_login', 'admin_panel', 'shiro', 'thinkphp'] },
  { key: 'exploit', label: '验证 / 利用', checks: ['reflected_xss', 'sqli_error', 'path_traversal', 'open_redirect', 'graphql', 'docker_api', 'elasticsearch'] },
  { key: 'impact', label: '高危影响', checks: ['docker_api', 'elasticsearch', 'actuator', 'js_secret'] }
];

function buildChain(findings) {
  const stages = CHAIN_STAGES.map(function (s) { return { key: s.key, label: s.label, items: [] }; });
  (findings || []).forEach(function (f) {
    stages.forEach(function (stage) {
      const def = CHAIN_STAGES.find(function (x) { return x.key === stage.key; });
      if (def.checks.indexOf(f.check_id) >= 0) stage.items.push(f);
    });
  });
  stages.forEach(function (stage) {
    stage.items.sort(function (a, b) { return (severityOrder[a.severity] || 4) - (severityOrder[b.severity] || 4); });
    stage.count = stage.items.length;
  });
  return stages;
}
const severityOrder = { critical: 0, high: 1, medium: 2, low: 3, info: 4 };

function chainHTML(findings) {
  const stages = buildChain(findings);
  if (!stages.some(function (s) { return s.count > 0; })) {
    return '<div class="empty" style="padding:24px">' + '<div class="empty-sub">暂无可映射到攻击链的漏洞，继续扩大侦察覆盖。</div></div>';
  }
  return '<div class="chain-grid">' + stages.map(function (stage) {
    return '<div class="chain-col ' + (stage.count ? 'has' : '') + '"><div class="chain-head"><span class="chain-dot"></span><span>' + stage.label + '</span><b>' + stage.count + '</b></div><div class="chain-items">' +
      (stage.items.length ? stage.items.slice(0, 3).map(function (f) {
        return '<div class="chain-item" data-finding-id="' + esc(f.id) + '"><i class="dot ' + esc(f.severity) + '"></i><span>' + esc(f.title) + '</span></div>';
      }).join('') : '<div class="chain-empty">—</div>') + '</div></div>';
  }).join('') + '</div>';
}

function pushActivity(item, render) {
  if (!item || !item.text) return;
  const key = item.key || (item.type + ':' + item.text);
  if (state.activity.some(function (x) { return x.key === key; })) return;
  state.activity.unshift({ key: key, type: item.type || 'info', text: item.text, tone: item.tone || 'info', icon: item.icon || 'zap', findingId: item.findingId || '', ts: item.ts || new Date().toISOString() });
  if (state.activity.length > 40) state.activity.length = 40;
  if (render !== false && state.route && state.route.page === 'dashboard') renderActivityFeed();
}

function renderActivityFeed() {
  const el = document.getElementById('activity-feed');
  if (!el) return;
  if (!state.activity.length) {
    el.innerHTML = '<div class="feed-empty">等待任务事件...</div>';
    return;
  }
  el.innerHTML = state.activity.slice(0, 10).map(function (item) {
    return '<div class="feed-item ' + (item.findingId ? 'clickable' : '') + '" ' + (item.findingId ? 'data-finding-id="' + esc(item.findingId) + '"' : '') + '>' +
      '<span class="feed-icon tone-' + esc(item.tone) + '">' + icon(item.icon) + '</span>' +
      '<div class="feed-main"><div class="feed-text">' + esc(item.text) + '</div><div class="feed-time">' + relTime(item.ts) + '</div></div></div>';
  }).join('');
  el.querySelectorAll('[data-finding-id]').forEach(function (row) {
    row.addEventListener('click', function () { openFinding(row.getAttribute('data-finding-id')); });
  });
}

function seedActivity(findings, tasks) {
  if (state.activity.length) return;
  (findings || []).slice(0, 5).forEach(function (f) {
    pushActivity({ type: 'finding', key: 'finding:' + f.id, text: '[' + sevLabel(f.severity) + '] ' + f.title, tone: f.severity, icon: 'shield', findingId: f.id, ts: f.created_at }, false);
  });
  (tasks || []).slice(0, 3).forEach(function (t) {
    pushActivity({ type: 'task', key: 'task:' + t.id + ':' + t.status, text: '任务' + statusLabel(t.status) + '：' + t.name, tone: 'info', icon: 'activity', ts: t.created_at }, false);
  });
}

function animateCounters(root) {
  const scope = root || document;
  if (window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  scope.querySelectorAll('[data-count]').forEach(function (el) {
    const target = parseInt(el.getAttribute('data-count'), 10) || 0;
    if (target === 0) { el.textContent = '0'; return; }
    const started = performance.now();
    const duration = 650;
    const tick = function (now) {
      const p = Math.min(1, (now - started) / duration);
      const eased = 1 - Math.pow(1 - p, 3);
      el.textContent = String(Math.round(target * eased));
      if (p < 1) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
}

function graphCoverageHTML(cov) {
  if (!cov) return '';
  const rate = cov.assets ? Math.round((cov.covered || 0) * 100 / cov.assets) : 0;
  return '<div class="toolbar" style="margin-bottom:10px"><span class="badge badge-ghost">资产 ' + (cov.assets || 0) + '</span>' +
    '<span class="badge badge-cyan">有发现 ' + (cov.covered || 0) + '</span>' +
    '<span class="badge">未发现 ' + (cov.uncovered || 0) + '</span>' +
    '<span class="small muted">发现覆盖率 ' + rate + '% · 覆盖率表示资产是否已产生可复核发现，不等同于完整测试覆盖。</span></div>';
}

function renderGraph(containerId, graph) {
  const el = document.getElementById(containerId);
  if (!el) return;
  const nodes = (graph.nodes || []).slice(0, 90);
  const edges = (graph.edges || []).slice(0, 400);
  if (!nodes.length) { el.innerHTML = graphCoverageHTML(graph.coverage) + emptyBlock('暂无图谱数据', '执行一次扫描后生成资产与漏洞关联图', 'layers'); return; }
  const W = 1000, H = 620, cx = 500, cy = 305;
  const groups = { project: [], host: [], port: [], url: [], path: [], finding: [] };
  nodes.forEach(function (n) { (groups[n.type] || (groups[n.type] = [])).push(n); });
  const pos = {};
  const ringDefs = [
    ['host', 125, 0],
    ['port', 215, 0.5],
    ['url', 300, 0],
    ['path', 385, 0.5],
    ['finding', 385, 0.5]
  ];
  groups.project.forEach(function (n) { pos[n.id] = { x: cx, y: cy }; });
  ringDefs.forEach(function (def) {
    const arr = groups[def[0]] || [];
    const r = def[1];
    const offset = def[2] * 0.9;
    arr.forEach(function (n, i) {
      const a = -Math.PI / 2 + (i / Math.max(1, arr.length)) * Math.PI * 2 + offset;
      pos[n.id] = { x: cx + Math.cos(a) * r, y: cy + Math.sin(a) * r };
    });
  });
  let svg = '<svg class="graph-svg" viewBox="0 0 ' + W + ' ' + H + '" preserveAspectRatio="xMidYMid meet">';
  svg += '<defs><radialGradient id="g-core"><stop offset="0" stop-color="#22d3ee"/><stop offset="1" stop-color="#7c5cff"/></radialGradient>' +
    '<filter id="glow"><feGaussianBlur stdDeviation="4" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs>';
  svg += '<g opacity="0.35">';
  edges.forEach(function (e) {
    const a = pos[e.source], b = pos[e.target];
    if (!a || !b) return;
    svg += '<line x1="' + a.x.toFixed(1) + '" y1="' + a.y.toFixed(1) + '" x2="' + b.x.toFixed(1) + '" y2="' + b.y.toFixed(1) + '" stroke="rgba(120,180,255,0.22)" stroke-width="0.7"/>';
  });
  svg += '</g>';
  nodes.forEach(function (n) {
    const p = pos[n.id];
    if (!p) return;
    let r = 4, fill = '#6f86a3', stroke = 'rgba(255,255,255,0.2)', label = n.label || n.id;
    if (n.type === 'project') { r = 15; fill = 'url(#g-core)'; stroke = '#9ef7ff'; }
    else if (n.type === 'host') { r = 8; fill = '#3b82f6'; stroke = '#93c5fd'; }
    else if (n.type === 'port') { r = 4; fill = '#64748b'; stroke = 'rgba(148,163,184,0.6)'; }
    else if (n.type === 'url') { r = 6; fill = '#22d3ee'; stroke = '#a5f3fc'; }
    else if (n.type === 'path') { r = 3; fill = '#475569'; stroke = 'rgba(148,163,184,0.35)'; }
    else if (n.type === 'endpoint') { r = 4; fill = '#38bdf8'; stroke = '#7dd3fc'; }
    else if (n.type === 'finding') { r = 6; fill = sevColor(n.severity); stroke = '#fff'; }
    const uncovered = n.status === 'uncovered';
    if (uncovered) { fill = '#1e293b'; stroke = '#475569'; }
    const shortLabel = label.length > 26 ? label.slice(0, 25) + '…' : label;
    const anchor = p.x < cx ? 'end' : 'start';
    const dx = p.x < cx ? -10 : 10;
    const showLabel = n.type === 'project' || n.type === 'host' || n.type === 'url' || n.type === 'finding' || n.type === 'endpoint';
    svg += '<g class="gnode" data-node="' + esc(n.id) + '" data-type="' + esc(n.type) + '" data-status="' + esc(n.status || '') + '" style="cursor:pointer;opacity:' + (uncovered ? '0.58' : '1') + '">';
    svg += '<circle cx="' + p.x.toFixed(1) + '" cy="' + p.y.toFixed(1) + '" r="' + r + '" fill="' + fill + '" stroke="' + stroke + '" stroke-width="1.2"' + (n.type === 'project' || n.type === 'finding' ? ' filter="url(#glow)"' : '') + '/>';
    if (showLabel) svg += '<text x="' + (p.x + dx).toFixed(1) + '" y="' + (p.y + 3).toFixed(1) + '" text-anchor="' + anchor + '" font-size="' + (n.type === 'project' ? 12 : 9) + '" fill="' + (n.type === 'finding' ? sevColor(n.severity) : (uncovered ? '#64748b' : '#9fb3c8')) + '">' + esc(shortLabel) + '</text>';
    svg += '<title>' + esc(label + (uncovered ? ' · 未产生发现' : '')) + '</title></g>';
  });
  svg += '</svg>';
  el.innerHTML = graphCoverageHTML(graph.coverage) + svg;
  el.querySelectorAll('.gnode').forEach(function (g) {
    g.addEventListener('click', function () {
      const id = g.getAttribute('data-node');
      const type = g.getAttribute('data-type');
      const node = nodes.find(function (n) { return n.id === id; });
      const info = document.getElementById('graph-info');
      if (info) info.innerHTML = '<span class="badge badge-ghost">' + esc(type) + '</span> <span class="mono small">' + esc(node ? node.label : id) + '</span>';
      if (type === 'finding') openFinding(id.split(':')[1]);
    });
  });
}

/* ---------------- project / task modals ---------------- */

function openProjectModal(project) {
  const isEdit = !!project;
  openModal(
    '<div class="modal-head"><div class="modal-title">' + (isEdit ? '编辑项目' : '新建授权项目') + '</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><form id="project-form">' +
      '<div class="form-grid">' +
        '<div class="field"><label>项目名称</label><input class="input" id="p-name" placeholder="如：某集团内网攻防演练" value="' + esc(project ? project.name : '') + '" required></div>' +
        '<div class="field"><label>客户 / 单位</label><input class="input" id="p-client" placeholder="客户名称" value="' + esc(project ? project.client : '') + '"></div>' +
        '<div class="field full"><label>授权目标（每行一个）</label><textarea class="textarea" id="p-targets" placeholder="192.168.56.0/24&#10;http://10.0.0.10:8080&#10;example.internal" required>' + esc(project ? project.targets.join('\n') : '') + '</textarea><div class="hint">支持 IP、CIDR、域名与 URL。任务只能使用项目范围内的目标。</div></div>' +
        '<div class="field full"><label>授权依据</label><input class="input" id="p-basis" placeholder="合同编号 / 授权书 / 比赛通知 / 内部演练审批" value="' + esc(project ? project.authorization_basis : '') + '" required></div>' +
        '<div class="field"><label>授权强度</label><select class="select" id="p-strength">' +
          '<option value="read" ' + (project && project.mandate_strength === 'read' ? 'selected' : '') + '>read · 只读侦察（GET/HEAD）</option>' +
          '<option value="active" ' + (!project || project.mandate_strength !== 'read' && project.mandate_strength !== 'exploit' ? 'selected' : '') + '>active · 主动探测（禁止 DELETE）</option>' +
          '<option value="exploit" ' + (project && project.mandate_strength === 'exploit' ? 'selected' : '') + '>exploit · 允许利用/写入</option>' +
        '</select><div class="hint">超出强度的请求会被执行层直接拒绝并记入审计。</div></div>' +
        '<div class="field"><label>授权有效期</label><input class="input" id="p-expiry" type="date" value="' + (project && project.mandate_expires_at ? esc(String(project.mandate_expires_at).slice(0, 10)) : '') + '"><div class="hint">留空表示不设到期；到期后任务无法启动。</div></div>' +
        '<label class="check full"><input type="checkbox" id="p-pathscoped" ' + (project && project.path_scoped ? 'checked' : '') + '><span><span class="t">启用路径级范围约束</span><span class="d">目标含路径时（如 https://host/auth/login），只允许该路径及其子路径，避免扫到范围外的目录。</span></span></label>' +
        '<div class="field full"><label>项目说明</label><textarea class="textarea" id="p-desc" placeholder="测试背景、限制条件、禁止项..." style="min-height:70px">' + esc(project ? project.description : '') + '</textarea></div>' +
        '<label class="check full"><input type="checkbox" id="p-auth" ' + (!isEdit || project.authorized ? '' : '') + ' required><span><span class="t">我确认已获得目标系统的书面测试授权</span><span class="d">平台仅允许对授权范围内的目标执行安全测试；所有操作会记录审计日志。</span></span></label>' +
      '</div></form></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="p-save">' + (isEdit ? '保存修改' : '创建项目') + '</button></div>'
  );
  if (isEdit) document.getElementById('p-auth').checked = true;
  document.getElementById('p-save').addEventListener('click', async function () {
    const targets = document.getElementById('p-targets').value.split(/\n/).map(function (s) { return s.trim(); }).filter(Boolean);
    if (!targets.length) { toast('请填写至少一个授权目标', 'err'); return; }
    if (!document.getElementById('p-auth').checked) { toast('必须确认书面授权', 'err'); return; }
    const body = {
      name: document.getElementById('p-name').value.trim(),
      client: document.getElementById('p-client').value.trim(),
      description: document.getElementById('p-desc').value.trim(),
      authorization_basis: document.getElementById('p-basis').value.trim(),
      authorized: true,
      targets: targets,
      mandate_strength: document.getElementById('p-strength').value,
      mandate_expires_at: document.getElementById('p-expiry').value,
      path_scoped: document.getElementById('p-pathscoped').checked
    };
    this.disabled = true;
    try {
      const saved = await api(isEdit ? '/projects/' + project.id : '/projects', { method: isEdit ? 'PUT' : 'POST', body: body });
      closeModal(); toast(isEdit ? '项目已更新' : '项目已创建', 'ok');
      if (isEdit) { state.project = saved; route(); } else { go('#/project/' + saved.id); }
    } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

async function ensureChecks() {
  if (state.checks) return;
  const meta = await api('/meta/checks');
  state.checks = meta.checks || [];
  state.checksDefaults = meta.defaults || [];
}

async function openTaskModal(project, projects) {
  await ensureChecks();
  if (!project && (!projects || !projects.length)) {
    try { projects = await api('/projects'); state.projects = projects; } catch (e) { toast(e.message, 'err'); return; }
  }
  projects = projects || state.projects;
  if (!project) project = projects[0];
  if (!project) { toast('请先创建授权项目', 'err'); return; }
  const checkList = state.checks.map(function (c) {
    return '<label class="check-mini"><input type="checkbox" class="chk-item" value="' + esc(c.id) + '"><span>' + esc(c.name) + '</span><span class="cat">' + esc(c.category || '') + '</span></label>';
  }).join('');
  openModal(
    '<div class="modal-head"><div class="modal-title">新建扫描任务</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><form id="task-form">' +
      '<div class="form-grid">' +
        (projects && projects.length > 1 ? '<div class="field full"><label>所属项目</label><select class="select" id="t-project">' + projects.map(function (p) { return '<option value="' + p.id + '" ' + (p.id === project.id ? 'selected' : '') + '>' + esc(p.name) + '</option>'; }).join('') + '</select></div>' : '<input type="hidden" id="t-project" value="' + project.id + '">') +
        '<div class="field"><label>任务名称</label><input class="input" id="t-name" placeholder="留空自动生成"></div>' +
        '<div class="field"><label>任务模式</label><select class="select" id="t-mode"><option value="recon">侦察模式 · 只做资产发现</option><option value="full" selected>全量模式 · 检测与验证</option><option value="ai">AI 自主 · 全量 + 智能研判</option></select></div>' +
        '<div class="field full"><label>测试目标（每行一个）</label><textarea class="textarea" id="t-targets" required>' + esc(project.targets.join('\n')) + '</textarea><div class="hint">目标必须在项目授权范围内，否则任务会被拒绝。</div></div>' +
        '<div class="field"><label>端口策略</label><select class="select" id="t-ports"><option value="top">常用端口（Top 180）</option><option value="full">全端口 1-65535</option><option value="custom">自定义端口</option><option value="web">Web 常用端口</option></select></div>' +
        '<div class="field"><label>自定义端口</label><input class="input mono" id="t-custom" placeholder="80,443,8000-8100" disabled></div>' +
        '<div class="field"><label>扫描强度</label><select class="select" id="t-intensity"><option value="quiet">安静 · 低速率</option><option value="normal" selected>标准 · 推荐</option><option value="aggressive">激进 · 快速</option></select></div>' +
        '<div class="field"><label>请求超时（秒）</label><input class="input" id="t-timeout" type="number" min="1" max="30" value="4"></div>' +
        '<div class="field full"><div class="grid-2">' +
          '<div class="switch-row"><span><b class="small">Web 识别</b><div class="tiny muted">HTTP 指纹、标题、TLS</div></span><label class="switch"><input type="checkbox" id="t-http" checked><span></span></label></div>' +
          '<div class="switch-row"><span><b class="small">路径探测</b><div class="tiny muted">敏感路径与备份文件</div></span><label class="switch"><input type="checkbox" id="t-paths" checked><span></span></label></div>' +
          '<div class="switch-row"><span><b class="small">爬虫 / JS 分析</b><div class="tiny muted">端点发现与前端密钥提取</div></span><label class="switch"><input type="checkbox" id="t-crawl" checked><span></span></label></div>' +
          '<div class="switch-row"><span><b class="small">子域枚举</b><div class="tiny muted">仅对域名目标生效</div></span><label class="switch"><input type="checkbox" id="t-subdomain" checked><span></span></label></div>' +
          '<div class="switch-row"><span><b class="small">被动子域源</b><div class="tiny muted">crt.sh / HackerTarget / OTX，默认关闭</div></span><label class="switch"><input type="checkbox" id="t-passive-subdomain"><span></span></label></div>' +
          '<div class="switch-row"><span><b class="small">主动验证</b><div class="tiny muted">XSS / SQLi / 路径穿越</div></span><label class="switch"><input type="checkbox" id="t-active" checked><span></span></label></div>' +
          '<div class="switch-row"><span><b class="small">Nuclei</b><div class="tiny muted">需要本机安装 nuclei</div></span><label class="switch"><input type="checkbox" id="t-nuclei"><span></span></label></div>' +
          '<div class="switch-row"><span><b class="small">AI 研判</b><div class="tiny muted">需要配置模型端点</div></span><label class="switch"><input type="checkbox" id="t-ai" checked><span></span></label></div>' +
        '</div></div>' +
        '<div class="field full"><details><summary class="small muted" style="cursor:pointer">高级：指定检测项（默认按模式自动选择）</summary>' +
          '<div class="actions mt-8 mb-12"><button type="button" class="btn btn-xs" id="chk-safe">安全默认</button><button type="button" class="btn btn-xs" id="chk-all">全选</button><button type="button" class="btn btn-xs" id="chk-none">清空</button></div>' +
          '<div class="checks-grid" id="checks-grid">' + checkList + '</div></details></div>' +
      '</div></form></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="t-save">启动任务</button></div>', true
  );
  const portsSel = document.getElementById('t-ports');
  portsSel.addEventListener('change', function () { document.getElementById('t-custom').disabled = portsSel.value !== 'custom'; });
  document.getElementById('t-mode').addEventListener('change', function () {
    const recon = this.value === 'recon';
    ['t-crawl', 't-subdomain', 't-active'].forEach(function (id) { document.getElementById(id).checked = !recon; });
    document.getElementById('t-passive-subdomain').checked = false;
    document.getElementById('t-ai').checked = this.value === 'ai';
  });
  const projSel = document.getElementById('t-project');
  if (projSel && projSel.tagName === 'SELECT') {
    projSel.addEventListener('change', function () {
      const p = projects.find(function (x) { return x.id === projSel.value; });
      if (p) document.getElementById('t-targets').value = p.targets.join('\n');
    });
  }
  document.getElementById('chk-safe').addEventListener('click', function () {
    document.querySelectorAll('.chk-item').forEach(function (c) { c.checked = state.checksDefaults.indexOf(c.value) >= 0; });
  });
  document.getElementById('chk-all').addEventListener('click', function () {
    document.querySelectorAll('.chk-item').forEach(function (c) { c.checked = true; });
  });
  document.getElementById('chk-none').addEventListener('click', function () {
    document.querySelectorAll('.chk-item').forEach(function (c) { c.checked = false; });
  });
  document.getElementById('t-save').addEventListener('click', async function () {
    const pid = document.getElementById('t-project').value;
    const targets = document.getElementById('t-targets').value.split(/\n/).map(function (s) { return s.trim(); }).filter(Boolean);
    if (!targets.length) { toast('请填写测试目标', 'err'); return; }
    const checks = Array.from(document.querySelectorAll('.chk-item:checked')).map(function (c) { return c.value; });
    const mode = document.getElementById('t-mode').value;
    const ports = document.getElementById('t-ports').value;
    const body = {
      name: document.getElementById('t-name').value.trim(),
      mode: mode,
      options: {
        targets: targets,
        ports: ports === 'web' ? 'top' : ports,
        custom_ports: document.getElementById('t-custom').value.trim(),
        http_probe: document.getElementById('t-http').checked,
        path_scan: document.getElementById('t-paths').checked,
        checks: checks,
        nuclei: document.getElementById('t-nuclei').checked,
        ai: document.getElementById('t-ai').checked,
        crawl: document.getElementById('t-crawl').checked,
        subdomain: document.getElementById('t-subdomain').checked,
        passive_subdomain: document.getElementById('t-passive-subdomain').checked,
        active_checks: document.getElementById('t-active').checked,
        intensity: document.getElementById('t-intensity').value,
        timeout: parseInt(document.getElementById('t-timeout').value, 10) || 4,
        max_hosts: 64
      }
    };
    if (ports === 'web') { body.options.ports = 'top'; body.options.custom_ports = '80,81,443,3000,5000,7001,8000,8080,8081,8088,8090,8443,8888,9000,9090,9200,15672'; }
    this.disabled = true; this.innerHTML = '<span class="spinner"></span> 启动中';
    try {
      const task = await api('/projects/' + pid + '/tasks', { method: 'POST', body: body });
      closeModal(); toast('任务已创建并开始执行', 'ok');
      go('#/task/' + task.id);
    } catch (e) { toast(e.message, 'err'); this.disabled = false; this.textContent = '启动任务'; }
  });
}

async function boot() {
  try {
    const b = await fetch('/api/bootstrap', { credentials: 'same-origin' }).then(function (r) { return r.json(); });
    state.bootstrap = b;
    if (b.needs_setup) { renderSetup(); return; }
    state.user = await api('/me');
    renderShell();
    if (!location.hash) location.hash = '#/dashboard';
    route();
  } catch (e) {
    if (!state.user) renderLogin();
  }
}
