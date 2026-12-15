'use strict';

function statCard(ic, label, value, foot, cls, goto) {
  const link = goto ? ' data-goto="' + esc(goto) + '"' : '';
  return '<div class="stat-card ' + (cls || '') + (goto ? ' clickable' : '') + '"' + link + '><div class="stat-top"><span class="stat-label">' + esc(label) + '</span><span class="stat-icon">' + icon(ic) + '</span></div>' +
    '<div class="stat-value" data-count="' + esc(value) + '">' + esc(value) + '</div><div class="stat-foot">' + esc(foot || '') + '</div></div>';
}

function taskTable(tasks, compact) {
  if (!tasks || !tasks.length) return emptyBlock('暂无任务', '创建一个扫描任务开始作业', 'activity');
  return '<div class="table-wrap"><table class="table"><thead><tr><th>任务</th><th>模式</th><th>状态</th><th>进度</th><th>创建时间</th></tr></thead><tbody>' +
    tasks.map(function (t) {
      return '<tr class="row-click" data-task-id="' + esc(t.id) + '"><td><div class="cell-title">' + esc(t.name) + '</div><div class="cell-sub">' + esc(t.project_name || (state.project && state.project.name) || '') + '</div></td>' +
        '<td>' + modeBadge(t.mode) + '</td><td>' + statusBadge(t.status) + '</td>' +
        '<td><div style="min-width:110px"><div class="progress"><div class="progress-bar" style="width:' + (t.progress || 0) + '%"></div></div><div class="tiny muted" style="margin-top:3px">' + esc(stageLabel(t.stage)) + ' · ' + (t.progress || 0) + '%</div></div></td>' +
        '<td class="muted">' + relTime(t.created_at) + '</td></tr>';
    }).join('') + '</tbody></table></div>';
}

function bindTaskRows(root) {
  root.querySelectorAll('[data-task-id]').forEach(function (el) {
    el.addEventListener('click', function () { go('#/task/' + el.getAttribute('data-task-id')); });
  });
}

function findingRows(findings, showProject) {
  if (!findings || !findings.length) return emptyBlock('暂无漏洞记录', '任务完成后检测结果会在这里汇总', 'shield');
  return '<div class="table-wrap"><table class="table"><thead><tr><th>级别</th><th>漏洞</th><th>检查项</th><th>状态</th><th>复核</th><th>发现时间</th></tr></thead><tbody>' +
    findings.map(function (f) {
      return '<tr class="row-click" data-finding-id="' + esc(f.id) + '"><td>' + sevBadge(f.severity) + '</td>' +
        '<td><div class="cell-title">' + esc(f.title) + '</div><div class="cell-sub mono">' + esc(f.url) + '</div></td>' +
        '<td><span class="chip">' + esc(f.check_id) + '</span></td>' +
        '<td><span data-finding-badge="' + esc(f.id) + '">' + statusBadge(f.status) + '</span></td>' +
        '<td>' + reviewBadge(f.review_status) + '</td>' +
        '<td class="muted">' + relTime(f.created_at) + '</td></tr>';
    }).join('') + '</tbody></table></div>';
}

function bindFindingRows(root) {
  root.querySelectorAll('[data-finding-id]').forEach(function (el) {
    el.addEventListener('click', function () { openFinding(el.getAttribute('data-finding-id')); });
  });
}

function kindLabel(k) {
  return { host: '主机', port: '端口', url: 'Web', path: '路径', endpoint: '接口', tech: '指纹' }[k] || k;
}

function assetTable(assets) {
  if (!assets || !assets.length) return emptyBlock('暂无资产', '扫描完成后会记录主机、端口与 Web 资产', 'server');
  return '<div class="table-wrap"><table class="table"><thead><tr><th>类型</th><th>资产</th><th>标题 / 指纹</th><th>端口</th><th>最近发现</th></tr></thead><tbody>' +
    assets.map(function (a) {
      return '<tr class="row-click" data-asset-id="' + esc(a.id) + '"><td><span class="badge badge-ghost">' + kindLabel(a.kind) + '</span></td>' +
        '<td><div class="cell-title mono" style="font-size:11.5px">' + esc(a.url || a.value) + '</div>' + (a.title ? '<div class="cell-sub">' + esc(a.title) + '</div>' : '') + '</td>' +
        '<td>' + techChips(a.tech) + '</td><td class="mono muted">' + (a.port || '—') + '</td><td class="muted">' + relTime(a.last_seen) + '</td></tr>';
    }).join('') + '</tbody></table></div>';
}

function bindAssetRows(root) {
  root.querySelectorAll('[data-asset-id]').forEach(function (el) {
    el.addEventListener('click', function () {
      const id = el.getAttribute('data-asset-id');
      const row = el;
      const title = row.querySelector('.cell-title');
      const sub = row.querySelector('.cell-sub');
      openModal('<div class="modal-head"><div class="modal-title">资产详情</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body">' +
        '<dl class="kv"><dt>资产</dt><dd>' + esc(title ? title.textContent : '') + '</dd><dt>标题</dt><dd>' + esc(sub ? sub.textContent : '—') + '</dd><dt>ID</dt><dd>' + esc(id) + '</dd></dl>' +
        '<div class="info-note mt-16">完整资产元数据可在项目「攻击面图谱」中查看关联关系。</div></div>' +
        '<div class="modal-foot"><button class="btn" data-close>关闭</button></div>');
    });
  });
}

/* ---------------- dashboard ---------------- */

async function pageDashboard() {
  setCrumb('作战总览', 'DASHBOARD');
  const results = await Promise.all([api('/stats'), api('/projects'), api('/findings?limit=300')]);
  const stats = results[0], projects = results[1], findings = results[2] || [];
  state.projects = projects;
  const sev = stats.severity || {};
  const total = stats.findings || 0;
  const score = riskScoreMap(sev);
  const color = riskColor(score);
  const recent = stats.recent_tasks || [];
  const latest = findings.slice(0, 6);
  const hour = new Date().getHours();
  const greet = hour < 6 ? '凌晨好' : hour < 12 ? '上午好' : hour < 18 ? '下午好' : '晚上好';
  seedActivity(findings, recent);
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page">' +
    '<div class="hero hero-ops"><div class="hero-inner">' +
      '<div class="hero-copy"><div class="eyebrow">OPERATION OVERVIEW / LIVE</div><h2>' + greet + '，<em>' + esc(state.user.username) + '</em></h2>' +
        '<p>全链作战引擎已就绪。侦察、爬虫、主动验证、AI 研判与证据归档，在同一条攻击链上推进。</p>' +
        '<div class="hero-actions"><button class="btn" id="hero-new">' + icon('plus') + ' 新建项目</button><button class="btn btn-primary" id="hero-scan">' + icon('play') + ' 快速扫描</button><button class="btn btn-violet" id="hero-lab">' + icon('flask') + ' 靶场</button></div>' +
      '</div>' +
      '<div class="radar-wrap"><div class="radar"><span class="radar-ring r1"></span><span class="radar-ring r2"></span><span class="radar-ring r3"></span><span class="radar-cross h"></span><span class="radar-cross v"></span><span class="radar-sweep"></span><span class="radar-core"></span><i class="radar-blip b1"></i><i class="radar-blip b2"></i><i class="radar-blip b3"></i><i class="radar-blip b4"></i><i class="radar-blip b5"></i></div><div class="radar-caption"><span class="status-pulse"></span> LIVE ATTACK SURFACE</div></div>' +
    '</div><div class="hero-kpis">' +
      '<div class="hero-kpi clickable" data-goto="#/tasks"><b data-count="' + (stats.running || 0) + '">0</b><span>运行中任务</span></div>' +
      '<div class="hero-kpi clickable" data-goto="#/findings"><b data-count="' + ((sev.critical || 0) + (sev.high || 0)) + '">0</b><span>严重 / 高危</span></div>' +
      '<div class="hero-kpi clickable" data-goto="#/assets"><b data-count="' + (stats.assets || 0) + '">0</b><span>资产总量</span></div>' +
      '<div class="hero-kpi clickable" data-goto="#/projects"><b data-count="' + projects.length + '">0</b><span>授权项目</span></div>' +
    '</div></div>' +
    '<div class="info-note mb-16 manual-entry-note"><b>黑盒作战：</b>先建资产与入口，再最小验证、拿立足点、做横向。<a href="#/manual">作战手册</a>提供通用打法索引；平台默认不自动下发扫描，是否自动取决于授权与通道。</div>' +
    '<div class="stat-grid">' +
      statCard('folder', '项目空间', stats.projects || 0, '已授权的测试项目', '', '#/projects') +
      statCard('server', '资产总量', stats.assets || 0, '主机 / 端口 / Web / 接口 / 路径', 'violet', '#/assets') +
      statCard('shield', '漏洞总数', stats.findings || 0, '自动检测与 AI 研判', 'red', '#/findings') +
      statCard('activity', '运行中', stats.running || 0, '引擎并发任务', 'green', '#/tasks') +
    '</div>' +
    '<div class="ops-strip" id="ops-strip"></div>' +
    '<div class="dash-main"><div class="stack">' +
      '<div class="card"><div class="card-head"><div class="card-title">' + icon('layers') + ' 攻击链态势</div><span class="tiny muted">点击条目打开证据</span></div><div class="card-body">' + chainHTML(findings) + '</div></div>' +
      '<div class="card"><div class="card-head"><div class="card-title">' + icon('activity') + ' 最近任务</div><button class="btn btn-sm" id="dash-all-tasks">全部任务</button></div><div class="card-body tight">' + taskTable(recent) + '</div></div>' +
    '</div><div class="stack">' +
      '<div class="card risk-card"><div class="card-head"><div class="card-title">' + icon('target') + ' 综合风险</div><span class="badge" style="color:' + color + ';border-color:' + color + '55;background:' + color + '18">' + riskLabel(score) + '</span></div><div class="card-body">' +
        '<div class="risk-gauge" style="--risk-color:' + color + '"><svg viewBox="0 0 120 70"><path class="gauge-track" d="M10 60 A50 50 0 0 1 110 60"/><path class="gauge-value" d="M10 60 A50 50 0 0 1 110 60" style="stroke-dasharray:157;stroke-dashoffset:' + (157 - score * 1.57).toFixed(1) + '"/></svg><div class="risk-score"><b data-count="' + score + '">0</b><span>RISK SCORE</span></div></div>' +
        '<div class="sev-legend" style="margin-top:10px">' + ['critical', 'high', 'medium', 'low', 'info'].map(function (s) { return '<div class="sev-line"><span class="dot ' + s + '"></span><span>' + sevLabel(s) + '</span><b>' + (sev[s] || 0) + '</b></div>'; }).join('') + '</div>' +
      '</div></div>' +
      '<div class="card"><div class="card-head"><div class="card-title">' + icon('zap') + ' 实时活动</div><span class="status-pulse"></span></div><div class="card-body tight"><div class="feed" id="activity-feed"></div></div></div>' +
    '</div></div>' +
    '<div class="two-col">' +
      '<div class="card"><div class="card-head"><div class="card-title">' + icon('shield') + ' 最新发现</div><button class="btn btn-sm" id="dash-all-findings">漏洞中心</button></div><div class="card-body tight">' + findingRows(latest) + '</div></div>' +
      '<div class="card"><div class="card-head"><div class="card-title">' + icon('spark') + ' 快速作业</div></div><div class="card-body"><div class="quick-grid">' +
        '<button class="quick-action" id="q-new-task">' + icon('play') + '<b>新建扫描</b><span>授权目标一键开测</span></button>' +
        '<button class="quick-action" id="q-manual">' + icon('target') + '<b>作战手册</b><span>通用方法论 + 案例库</span></button>' +
        '<button class="quick-action" id="q-lab">' + icon('flask') + '<b>启动靶场</b><span>Docker / DC 虚拟机</span></button>' +
        '<button class="quick-action" id="q-ai">' + icon('cpu') + '<b>模型配置</b><span>本地 Ollama 已就绪</span></button>' +
        '<button class="quick-action" id="q-reports">' + icon('file') + '<b>报告中心</b><span>归档与下载</span></button>' +
      '</div><div class="divider"></div><div class="info-note">28 项内置检测 · 爬虫 / JS 密钥提取 · 子域枚举 · 反射 XSS / SQLi / 路径穿越 · AI 攻击链研判</div></div></div>' +
    '</div>' +
  '</div>';
  document.getElementById('hero-new').addEventListener('click', function () { openProjectModal(null); });
  document.getElementById('hero-scan').addEventListener('click', function () { openTaskModal(projects[0], projects); });
  document.getElementById('hero-lab').addEventListener('click', function () { go('#/lab'); });
  document.getElementById('dash-all-tasks').addEventListener('click', function () { go('#/tasks'); });
  document.getElementById('dash-all-findings').addEventListener('click', function () { go('#/findings'); });
  document.getElementById('q-new-task').addEventListener('click', function () { openTaskModal(projects[0], projects); });
  document.getElementById('q-manual').addEventListener('click', function () { go('#/manual'); });
  document.getElementById('q-lab').addEventListener('click', function () { go('#/lab'); });
  document.getElementById('q-ai').addEventListener('click', function () { go('#/settings/providers'); });
  document.getElementById('q-reports').addEventListener('click', function () { go('#/reports'); });
  bindTaskRows(view); bindFindingRows(view);
  view.querySelectorAll('[data-goto]').forEach(function (el) {
    el.addEventListener('click', function () { go(el.getAttribute('data-goto')); });
  });
  renderActivityFeed();
  animateCounters(view);
  loadOpsStrip();
}

async function loadOpsStrip() {
  const box = document.getElementById('ops-strip');
  if (!box) return;
  let sup = null, remote = null;
  try { const r = await fetch('/supervisor/api/status', { cache: 'no-store' }); if (r.ok) sup = await r.json(); } catch (_) {}
  try { const r = await fetch('/remote/api/status', { cache: 'no-store' }); if (r.ok) remote = await r.json(); } catch (_) {}
  if (!CASES.length) {
    try { const r = await fetch('/cases.json', { cache: 'no-store' }); if (r.ok) { const list = await r.json(); if (Array.isArray(list)) CASES = list; } } catch (_) {}
  }
  const totalFlags = CASES.reduce(function (n, c) { return n + (c.flags || 0); }, 0);
  const supOK = !!(sup && sup.ok);
  const supText = supOK ? '在线' : '未连接';
  const supFoot = supOK ? ('自动拉起 ' + (sup.restarts || 0) + ' 次 · 巡检 ' + (sup.last_poll ? relTime(sup.last_poll) : '—')) : '启动 scripts/start-supervisor.cmd';
  const remoteOpen = !!(remote && remote.open);
  box.innerHTML = '<a class="ops-card" href="#/supervisor"><div class="ops-k">' + icon('shield') + ' 任务自愈<span class="ops-dot ' + (supOK ? 'on' : 'off') + '"></span></div><div class="ops-v">' + supText + '</div><div class="ops-s">' + esc(supFoot) + '</div></a>' +
    '<a class="ops-card" href="#/remote"><div class="ops-k">' + icon('terminal') + ' 远程通道<span class="ops-dot ' + (remoteOpen ? 'on' : '') + '"></span></div><div class="ops-v">' + (remoteOpen ? '已连接' : '待命') + '</div><div class="ops-s">Guacamole / VNC / RDP Web · 单向跳板</div></a>' +
    '<a class="ops-card" href="#/manual"><div class="ops-k">' + icon('layers') + ' 经验库<span class="ops-dot on"></span></div><div class="ops-v">' + CASES.length + ' 场 · ' + totalFlags + ' flag</div><div class="ops-s">战术手册 + 案例索引 · 数据驱动，不写死题目</div></a>';
}

/* ---------------- projects ---------------- */

async function pageProjects() {
  setCrumb('项目空间', 'PROJECTS');
  const projects = await api('/projects');
  state.projects = projects;
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">ENGAGEMENTS</div><h1>项目空间</h1><div class="sub">以项目为边界管理授权、任务、资产与报告。</div></div><div class="actions"><button class="btn btn-primary" id="proj-new">' + icon('plus') + ' 新建授权项目</button></div></div>' +
    (projects.length ? '<div class="project-grid">' + projects.map(function (p) {
      const critical = p.critical_count || 0, high = p.high_count || 0;
      const other = Math.max(0, (p.finding_count || 0) - critical - high);
      const score = riskScoreCounts(critical, high, other, 0);
      return '<div class="project-card" data-project-card="' + esc(p.id) + '"><div class="project-top"><div class="project-icon">' + icon('folder') + '</div><div style="min-width:0"><div class="project-name">' + esc(p.name) + '</div><div class="project-client">' + esc(p.client || '未填写客户') + '</div></div><div class="risk-ring" style="--score:' + score + ';--risk-color:' + riskColor(score) + '"><div><b>' + score + '</b><span>RISK</span></div></div></div>' +
        '<div class="project-desc">' + esc(p.description || '暂无项目说明') + '</div>' +
        '<div class="project-metrics"><span><b>' + (p.finding_count || 0) + '</b> 漏洞</span><span><b>' + (p.asset_count || 0) + '</b> 资产</span><span><b>' + (p.task_count || 0) + '</b> 任务</span></div>' +
        '<div class="chips">' + p.targets.slice(0, 3).map(function (t) { return '<span class="chip">' + esc(t) + '</span>'; }).join('') + (p.targets.length > 3 ? '<span class="chip">+' + (p.targets.length - 3) + '</span>' : '') + '</div>' +
        '<div class="project-foot"><span class="meta">' + (p.authorized ? '<span class="badge status-done">已授权</span>' : '<span class="badge status-failed">未授权</span>') + ' · 更新于 ' + relTime(p.updated_at) + '</span><div class="project-actions"><button class="btn btn-xs" data-edit="' + esc(p.id) + '">编辑</button><button class="btn btn-xs btn-primary" data-scan="' + esc(p.id) + '">扫描</button></div></div></div>';
    }).join('') + '</div>' : '<div class="card"><div class="card-body">' + emptyBlock('还没有项目', '创建授权项目后即可发起扫描任务', 'folder') + '<div style="text-align:center"><button class="btn btn-primary" id="proj-empty-new">创建第一个项目</button></div></div></div>') +
  '</div>';
  const openNew = function () { openProjectModal(null); };
  document.getElementById('proj-new').addEventListener('click', openNew);
  const en = document.getElementById('proj-empty-new'); if (en) en.addEventListener('click', openNew);
  view.querySelectorAll('[data-project-card]').forEach(function (card) {
    card.addEventListener('click', function (e) { if (e.target.closest('button')) return; go('#/project/' + card.getAttribute('data-project-card')); });
  });
  view.querySelectorAll('[data-edit]').forEach(function (btn) {
    btn.addEventListener('click', function () { const p = projects.find(function (x) { return x.id === btn.getAttribute('data-edit'); }); openProjectModal(p); });
  });
  view.querySelectorAll('[data-scan]').forEach(function (btn) {
    btn.addEventListener('click', function () { const p = projects.find(function (x) { return x.id === btn.getAttribute('data-scan'); }); openTaskModal(p, projects); });
  });
}

/* ---------------- project detail ---------------- */

async function pageProject(id) {
  if (!id) { go('#/projects'); return; }
  if (state.projectId !== id) { state.projectTab = 'overview'; state.projectId = id; }
  const results = await Promise.all([api('/projects/' + id), api('/stats?project_id=' + id)]);
  const project = results[0], stats = results[1];
  state.project = project;
  state.projectStats = stats;
  if (!state.projects.some(function (p) { return p.id === project.id; })) state.projects.push(project);
  setCrumb(project.name, 'PROJECT / ' + project.id.toUpperCase());
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="detail-head"><div><a href="#/projects" class="small muted">' + icon('arrow', '') + ' 返回项目空间</a><div class="detail-title">' + esc(project.name) + '</div>' +
    '<div class="detail-meta"><span class="badge status-done">已书面授权</span>' + (project.client ? '<span>' + esc(project.client) + '</span>' : '') + '<span>' + project.targets.length + ' 个目标</span><span class="detail-id">' + esc(project.id) + '</span></div></div>' +
    '<div class="detail-actions"><button class="btn" id="proj-edit">' + icon('edit') + ' 编辑</button><button class="btn btn-danger" id="proj-del">' + icon('trash') + '</button><button class="btn btn-primary" id="proj-task">' + icon('play') + ' 新建任务</button></div></div>' +
    '<div class="tabs" id="proj-tabs">' + [['overview', '概览'], ['tasks', '任务'], ['assets', '资产'], ['findings', '漏洞'], ['chains', '利用链'], ['graph', '攻击面图谱'], ['research', '研究状态'], ['reports', '报告']].map(function (t) {
      return '<button class="tab ' + (state.projectTab === t[0] ? 'active' : '') + '" data-ptab="' + t[0] + '">' + t[1] + '</button>';
    }).join('') + '</div><div id="project-tab-content">' + loadingHTML('加载项目数据...') + '</div></div>';
  document.getElementById('proj-edit').addEventListener('click', function () { openProjectModal(project); });
  document.getElementById('proj-del').addEventListener('click', function () {
    confirmAction('删除项目', '将删除项目下的全部任务、资产、漏洞与报告，且无法恢复。', '确认删除', async function () {
      await api('/projects/' + project.id, { method: 'DELETE' });
      toast('项目已删除', 'ok'); go('#/projects');
    });
  });
  document.getElementById('proj-task').addEventListener('click', function () { openTaskModal(project, [project]); });
  view.querySelectorAll('[data-ptab]').forEach(function (tab) {
    tab.addEventListener('click', function () {
      state.projectTab = tab.getAttribute('data-ptab');
      view.querySelectorAll('[data-ptab]').forEach(function (t) { t.classList.remove('active'); });
      tab.classList.add('active');
      loadProjectTab(project, stats);
    });
  });
  loadProjectTab(project, stats);
}

async function loadProjectTab(project, stats) {
  const box = document.getElementById('project-tab-content');
  if (!box) return;
  const tab = state.projectTab;
  try {
    if (tab === 'overview') {
      const overview = await Promise.all([api('/projects/' + project.id + '/tasks'), api('/projects/' + project.id + '/findings?limit=300')]);
      const tasks = overview[0], findings = overview[1] || [];
      const score = riskScoreMap(stats.severity || {});
      if (!document.getElementById('project-tab-content')) return;
      box.innerHTML = '<div class="stat-grid">' + statCard('server', '资产', stats.assets || 0, '主机、端口与 Web') + statCard('shield', '漏洞', stats.findings || 0, '待复核与已确认') + statCard('activity', '任务', stats.tasks || 0, '历史扫描任务') + statCard('clock', '运行中', stats.running || 0, '引擎状态', 'green') + '</div>' +
        '<div class="two-col"><div class="card"><div class="card-head"><div class="card-title">' + icon('target') + ' 授权目标</div><span class="badge badge-ghost">' + project.targets.length + '</span></div><div class="card-body"><div class="target-list">' + project.targets.map(function (t, i) { return '<div class="target-row"><span class="idx">' + String(i + 1).padStart(2, '0') + '</span><span class="val">' + esc(t) + '</span></div>'; }).join('') + '</div></div></div>' +
        '<div class="card"><div class="card-head"><div class="card-title">' + icon('file') + ' 授权与说明</div></div><div class="card-body"><div class="info-item mb-12"><div class="k">授权依据</div><div class="v">' + esc(project.authorization_basis) + '</div></div>' +
          '<div class="info-item mb-12"><div class="k">授权强度 / 有效期</div><div class="v">' + esc(project.mandate_strength || 'active') + (project.mandate_expires_at ? ' · 至 ' + fmtTime(project.mandate_expires_at) : ' · 未设到期') + (project.path_scoped ? ' · 路径约束' : '') + '</div></div>' +
          '<div class="info-item mb-12"><div class="k">项目说明</div><div class="v">' + esc(project.description || '暂无说明') + '</div></div>' +
          '<div class="info-item"><div class="k">创建时间</div><div class="v">' + fmtTime(project.created_at) + '</div></div></div></div></div>' +
        '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('layers') + ' 攻击链态势</div><span class="badge" style="color:' + riskColor(score) + ';border-color:' + riskColor(score) + '55;background:' + riskColor(score) + '18">风险分 ' + score + ' · ' + riskLabel(score) + '</span></div><div class="card-body">' + chainHTML(findings) + '</div></div>' +
        '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('activity') + ' 最近任务</div><button class="btn btn-sm" id="proj-tab-newtask">新建任务</button></div><div class="card-body tight">' + taskTable(tasks || []) + '</div></div>';
      const nt = document.getElementById('proj-tab-newtask'); if (nt) nt.addEventListener('click', function () { openTaskModal(project, [project]); });
      bindTaskRows(box);
      bindFindingRows(box);
      const statTargets = ['assets', 'findings', 'tasks'];
      box.querySelectorAll('.stat-card').forEach(function (card, idx) {
        if (!statTargets[idx]) return;
        card.classList.add('clickable');
        card.addEventListener('click', function () {
          const tabBtn = document.querySelector('[data-ptab="' + statTargets[idx] + '"]');
          if (tabBtn) tabBtn.click();
        });
      });
    } else if (tab === 'tasks') {
      const tasks = await api('/projects/' + project.id + '/tasks');
      if (!document.getElementById('project-tab-content')) return;
      box.innerHTML = '<div class="toolbar"><span class="muted small">共 ' + tasks.length + ' 个任务</span><span class="spacer"></span><button class="btn btn-sm btn-primary" id="proj-task-new">' + icon('plus') + ' 新建任务</button></div><div class="card"><div class="card-body tight">' + taskTable(tasks) + '</div></div>';
      const b = document.getElementById('proj-task-new'); if (b) b.addEventListener('click', function () { openTaskModal(project, [project]); });
      bindTaskRows(box);
    } else if (tab === 'chains') {
      const data = await Promise.all([api('/chains?project_id=' + encodeURIComponent(project.id)), api('/projects/' + encodeURIComponent(project.id) + '/gate')]);
      const chains = data[0] || [], gate = data[1] || { deliverable: true, open: 0 };
      if (!document.getElementById('project-tab-content')) return;
      const rows = chains.map(function (c) {
        return '<tr class="chain-row" data-pchain="' + esc(c.id) + '"><td><div class="cell-title">' + esc(c.title) + '</div><div class="cell-sub mono">' + esc(c.id) + '</div></td>' +
          '<td>' + chainDepthBar(c.depth, c.depth) + '<div class="tiny muted">' + esc(c.depth_label) + '</div></td>' +
          '<td>' + chainStatusBadge(c.status) + '</td><td class="mono small">' + (c.attempt_count || 0) + '</td>' +
          '<td class="small">' + (c.exploited_count || 0) + ' / ' + (c.blocked_count || 0) + '</td><td class="muted small nowrap">' + relTime(c.updated_at) + '</td></tr>';
      }).join('');
      box.innerHTML = (gate.deliverable
        ? '<div class="info-note"><b>交付闸门：通过。</b>所有利用链已收口或放弃。</div>'
        : '<div class="info-note warn-note"><b>交付闸门：未通过。</b>' + esc((gate.reasons || []).join('；') || '存在未收口利用链') + '。确认漏洞后必须继续沿链验证。</div>') +
        '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('route') + ' 利用链</div><span class="tiny muted">' + chains.length + ' 条 · 未收口 ' + (gate.open || 0) + '</span></div><div class="card-body tight">' +
        (chains.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>链</th><th>深度</th><th>状态</th><th>尝试</th><th>打穿/被拦</th><th>更新</th></tr></thead><tbody>' + rows + '</tbody></table></div>'
          : emptyBlock('还没有利用链', '在漏洞详情里点「建立利用链」开始记录。', 'route')) + '</div></div>';
      box.querySelectorAll('[data-pchain]').forEach(function (tr) {
        tr.addEventListener('click', function () { go('#/chain/' + tr.getAttribute('data-pchain')); });
      });
    } else if (tab === 'assets') {
      const assets = await api('/projects/' + project.id + '/assets?limit=800');
      if (!document.getElementById('project-tab-content')) return;
      box.innerHTML = '<div class="toolbar"><div class="search">' + icon('search') + '<input class="input" id="pa-q" placeholder="搜索资产 / URL / 指纹"></div><select class="select" id="pa-kind" style="width:150px"><option value="">全部类型</option><option value="host">主机</option><option value="port">端口</option><option value="url">Web</option><option value="endpoint">接口</option><option value="path">路径</option></select><span class="spacer"></span><span class="muted small">共 ' + assets.length + ' 条</span></div><div class="card"><div class="card-body tight" id="pa-table">' + assetTable(assets) + '</div></div>';
      const render = function () {
        const q = (document.getElementById('pa-q').value || '').toLowerCase();
        const kind = document.getElementById('pa-kind').value;
        const filtered = assets.filter(function (a) { return (!kind || a.kind === kind) && (!q || (a.value + ' ' + a.url + ' ' + a.title + ' ' + (a.tech || []).join(' ')).toLowerCase().indexOf(q) >= 0); });
        document.getElementById('pa-table').innerHTML = assetTable(filtered);
        bindAssetRows(document.getElementById('pa-table'));
      };
      document.getElementById('pa-q').addEventListener('input', render);
      document.getElementById('pa-kind').addEventListener('change', render);
      bindAssetRows(box);
    } else if (tab === 'findings') {
      const findings = await api('/projects/' + project.id + '/findings?limit=800');
      if (!document.getElementById('project-tab-content')) return;
      box.innerHTML = '<div class="toolbar"><div class="pill-filter" id="pf-sev">' + ['', 'critical', 'high', 'medium', 'low', 'info'].map(function (s) { return '<button class="pill ' + (s === '' ? 'active' : '') + '" data-sev="' + s + '">' + (s ? sevLabel(s) : '全部') + '</button>'; }).join('') + '</div><span class="spacer"></span><span class="muted small">共 ' + findings.length + ' 条</span></div><div class="card"><div class="card-body tight" id="pf-table">' + findingRows(findings) + '</div></div>';
      const render = function (sev) {
        const filtered = sev ? findings.filter(function (f) { return f.severity === sev; }) : findings;
        document.getElementById('pf-table').innerHTML = findingRows(filtered);
        bindFindingRows(document.getElementById('pf-table'));
      };
      box.querySelectorAll('[data-sev]').forEach(function (btn) {
        btn.addEventListener('click', function () {
          box.querySelectorAll('[data-sev]').forEach(function (b) { b.classList.remove('active'); });
          btn.classList.add('active');
          render(btn.getAttribute('data-sev'));
        });
      });
      bindFindingRows(box);
    } else if (tab === 'graph') {
      const graph = await api('/projects/' + project.id + '/graph');
      if (!document.getElementById('project-tab-content')) return;
      const tasks = await api('/projects/' + project.id + '/tasks');
      box.innerHTML = '<div class="card graph-card"><div class="card-head"><div class="card-title">' + icon('layers') + ' 攻击面关联图谱</div><div class="graph-tools"><select class="select" id="graph-task" style="width:180px"><option value="">全部任务</option>' + (tasks || []).map(function (t) { return '<option value="' + esc(t.id) + '">' + esc(t.name) + '</option>'; }).join('') + '</select><button class="btn btn-sm" id="graph-refresh">' + icon('refresh') + ' 刷新</button></div></div><div class="card-body"><div id="graph-svg-wrap"></div><div class="legend"><span><i style="background:#22d3ee"></i>项目</span><span><i style="background:#3b82f6"></i>主机</span><span><i style="background:#64748b"></i>端口</span><span><i style="background:#22d3ee"></i>Web</span><span><i style="background:#38bdf8"></i>接口</span><span><i style="background:#475569"></i>路径</span><span><i style="background:#fb7185"></i>严重</span><span><i style="background:#fb923c"></i>高危</span><span><i style="background:#fbbf24"></i>中危</span><span><i style="background:#334155;border:1px solid #64748b"></i>未产生发现</span></div><div id="graph-info" class="small muted" style="padding:10px 4px 0">点击节点查看详情，漏洞节点可直接打开证据抽屉；灰显资产表示当前范围内尚未产生可复核发现。</div></div></div>';
      renderGraph('graph-svg-wrap', graph);
      const graphTask = document.getElementById('graph-task');
      if (graphTask) graphTask.addEventListener('change', async function () {
        const q = graphTask.value ? '?task_id=' + encodeURIComponent(graphTask.value) : '';
        try { renderGraph('graph-svg-wrap', await api('/projects/' + project.id + '/graph' + q)); } catch (e) { toast(e.message, 'err'); }
      });
      const gr = document.getElementById('graph-refresh'); if (gr) gr.addEventListener('click', function () { loadProjectTab(project, stats); });
    } else if (tab === 'research') {
      const data = await api('/projects/' + project.id + '/research');
      if (!document.getElementById('project-tab-content')) return;
      const facts = data.facts || [], caps = data.capabilities || [], intents = data.intents || [];
      const verified = facts.filter(function (f) { return f.status === 'verified'; }).length;
      const active = caps.filter(function (c) { return c.status === 'active'; }).length;
      const blocked = caps.filter(function (c) { return c.status !== 'active'; }).length;
      const blockedIntents = intents.filter(function (i) { return i.status === 'blocked'; }).length;
      box.innerHTML = '<div class="stat-grid">' + statCard('spark', '研究事实', facts.length, '已复核 ' + verified, '', '') +
        statCard('key', '可用能力', active, '身份、会话与访问', 'green', '') +
        statCard('alert', '失效能力', blocked, 'blocked / expired', blocked ? 'red' : '', '') +
        statCard('route', 'Planner 意图', intents.length, '阻断 ' + blockedIntents, blockedIntents ? 'red' : '', '') + '</div>' +
        '<div class="info-note mt-16"><b>能力纪律：</b>只有 active 的能力可以作为动作前提；blocked/expired 能力会被 Planner 标记为阻断。事实 verified 只能由人工复核，AI 只能记录 observed/refuted。</div>' +
        '<div class="toolbar mt-16"><span class="muted small">研究状态只记录结论与证据摘要，不保存明文口令或 token。</span><span class="spacer"></span><button class="btn btn-sm" id="res-fact-new">' + icon('plus') + ' 记录事实</button><button class="btn btn-sm btn-primary" id="res-cap-new">' + icon('key') + ' 记录能力</button></div>' +
        '<div class="card mt-12"><div class="card-head"><div class="card-title">' + icon('spark') + ' 研究事实</div><span class="tiny muted">v = 修订版本</span></div><div class="card-body tight">' +
        (facts.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>事实</th><th>状态</th><th>置信度</th><th>更新</th><th></th></tr></thead><tbody>' +
          facts.map(function (f) {
            return '<tr><td><div class="cell-title">' + esc(f.statement) + '</div><div class="cell-sub">' + esc(f.source || '未填来源') + ' · v' + (f.version || 1) + '</div>' +
              (f.evidence ? '<div class="cell-sub mono">' + esc(String(f.evidence).slice(0, 180)) + '</div>' : '') + '</td>' +
              '<td>' + researchBadge(f.status) + '</td><td class="small">' + esc(f.confidence || 'medium') + '</td><td class="muted small nowrap">' + fmtTime(f.updated_at) + '</td>' +
              '<td class="td-actions"><select class="select" style="width:108px" data-fact-status="' + esc(f.id) + '">' +
              [['observed', '观察'], ['verified', '已复核'], ['refuted', '已推翻'], ['stale', '已过期']].map(function (s) { return '<option value="' + s[0] + '"' + (f.status === s[0] ? ' selected' : '') + '>' + s[1] + '</option>'; }).join('') +
              '</select> <button class="btn btn-xs" data-fact-del="' + esc(f.id) + '">删除</button></td></tr>';
          }).join('') + '</tbody></table></div>' : emptyBlock('还没有研究事实', 'AI 执行时会记录观察事实，也可以人工补录。', 'spark')) + '</div></div>' +
        '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('key') + ' 能力与访问状态</div><span class="tiny muted">到期即自动 expired</span></div><div class="card-body tight">' +
        (caps.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>能力</th><th>类型</th><th>身份 / 入口</th><th>状态</th><th>到期</th><th></th></tr></thead><tbody>' +
          caps.map(function (c) {
            return '<tr><td><div class="cell-title">' + esc(c.name) + '</div>' + (c.evidence ? '<div class="cell-sub mono">' + esc(String(c.evidence).slice(0, 160)) + '</div>' : '') + '</td>' +
              '<td><span class="badge badge-ghost">' + esc(c.kind || 'other') + '</span></td>' +
              '<td class="small">' + esc(c.identity || '—') + '<div class="cell-sub">' + esc(c.entry || '未填入口') + '</div></td>' +
              '<td>' + researchBadge(c.status) + '</td><td class="muted small nowrap">' + (c.expires_at ? fmtTime(c.expires_at) : '未设') + '</td>' +
              '<td class="td-actions"><select class="select" style="width:100px" data-cap-status="' + esc(c.id) + '">' +
              [['active', '可用'], ['blocked', '阻断']].map(function (s) { return '<option value="' + s[0] + '"' + (c.status === s[0] ? ' selected' : '') + '>' + s[1] + '</option>'; }).join('') +
              (c.status === 'expired' ? '<option value="expired" selected>已过期</option>' : '') +
              '</select> <button class="btn btn-xs" data-cap-del="' + esc(c.id) + '">删除</button></td></tr>';
          }).join('') + '</tbody></table></div>' : emptyBlock('还没有能力记录', '登录成功后记录身份/会话，Planner 才能给出依赖能力的验证顺序。', 'key')) + '</div></div>' +
        '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('route') + ' Planner 意图</div><span class="tiny muted">动作执行前必须 start_intent</span></div><div class="card-body tight">' +
        (intents.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>意图</th><th>状态</th><th>依赖能力</th><th>动作</th><th>更新</th></tr></thead><tbody>' +
          intents.map(function (it) {
            return '<tr><td><div class="cell-title">' + esc(it.title) + '</div><div class="cell-sub mono">' + esc(it.id) + '</div>' +
              (it.blocked_reason ? '<div class="cell-sub" style="color:#fb7185">' + esc(it.blocked_reason) + '</div>' : '') +
              (it.note ? '<div class="cell-sub">' + esc(it.note) + '</div>' : '') + '</td>' +
              '<td>' + researchBadge(it.status) + '</td><td class="small">' + esc((it.requires || []).join(' / ') || '无') + '</td>' +
              '<td class="small">' + esc(it.action || '—') + '</td><td class="muted small nowrap">' + fmtTime(it.updated_at) + '</td></tr>';
          }).join('') + '</tbody></table></div>' : emptyBlock('还没有 Planner 意图', 'AI 任务规划后会自动登记；这里可以看到阻断原因与执行状态。', 'route')) + '</div></div>';
      const fn = document.getElementById('res-fact-new'); if (fn) fn.addEventListener('click', function () { openFactModal(project); });
      const cn = document.getElementById('res-cap-new'); if (cn) cn.addEventListener('click', function () { openCapabilityModal(project); });
      box.querySelectorAll('[data-fact-status]').forEach(function (sel) {
        sel.addEventListener('change', async function () {
          try { await api('/facts/' + sel.getAttribute('data-fact-status'), { method: 'PATCH', body: { status: sel.value } }); toast('事实状态已更新', 'ok'); loadProjectTab(project, stats); } catch (e) { toast(e.message, 'err'); }
        });
      });
      box.querySelectorAll('[data-cap-status]').forEach(function (sel) {
        sel.addEventListener('change', async function () {
          try { await api('/capabilities/' + sel.getAttribute('data-cap-status'), { method: 'PATCH', body: { status: sel.value } }); toast('能力状态已更新', 'ok'); loadProjectTab(project, stats); } catch (e) { toast(e.message, 'err'); }
        });
      });
      box.querySelectorAll('[data-fact-del]').forEach(function (btn) {
        btn.addEventListener('click', function () {
          confirmAction('删除事实', '删除后 Planner 不再引用这条事实，且无法恢复。', '确认删除', async function () {
            await api('/facts/' + btn.getAttribute('data-fact-del'), { method: 'DELETE' });
            toast('事实已删除', 'ok'); loadProjectTab(project, stats);
          });
        });
      });
      box.querySelectorAll('[data-cap-del]').forEach(function (btn) {
        btn.addEventListener('click', function () {
          confirmAction('删除能力', '删除后依赖它的计划会失去前提，且无法恢复。', '确认删除', async function () {
            await api('/capabilities/' + btn.getAttribute('data-cap-del'), { method: 'DELETE' });
            toast('能力已删除', 'ok'); loadProjectTab(project, stats);
          });
        });
      });
    } else if (tab === 'reports') {
      const reports = await api('/reports?project_id=' + project.id);
      if (!document.getElementById('project-tab-content')) return;
      box.innerHTML = '<div class="card"><div class="card-head"><div class="card-title">' + icon('file') + ' 项目报告</div><span class="tiny muted">' + reports.length + ' 份</span></div><div class="card-body tight">' +
        (reports.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>报告</th><th>格式</th><th>生成时间</th><th></th></tr></thead><tbody>' + reports.map(function (r) {
          return '<tr><td><div class="cell-title">' + esc(r.title) + '</div><div class="cell-sub mono">' + esc(r.id) + '</div></td><td><span class="badge badge-ghost">' + esc(r.format) + '</span></td><td class="muted">' + fmtTime(r.created_at) + '</td><td class="td-actions"><button class="btn btn-xs" data-report="' + esc(r.id) + '">查看</button> <a class="btn btn-xs" href="/api/reports/' + esc(r.id) + '/download">下载</a></td></tr>';
        }).join('') + '</tbody></table></div>' : emptyBlock('暂无报告', '任务完成后自动生成报告', 'file')) + '</div></div>';
      box.querySelectorAll('[data-report]').forEach(function (b) { b.addEventListener('click', function () { openReportModal(b.getAttribute('data-report')); }); });
    }
  } catch (e) {
    box.innerHTML = errorPage(e.message);
    const r = document.getElementById('retry-btn'); if (r) r.addEventListener('click', function () { loadProjectTab(project, stats); });
  }
}

function researchBadge(status) {
  const map = {
    verified: ['已复核', '#34d399'], observed: ['观察', '#fbbf24'], refuted: ['已推翻', '#fb7185'], stale: ['已过期', '#94a3b8'],
    active: ['可用', '#34d399'], blocked: ['已阻断', '#fb7185'], expired: ['已过期', '#94a3b8'],
    planned: ['计划', '#22d3ee'], running: ['执行中', '#3b82f6'], done: ['完成', '#34d399'], failed: ['失败', '#fb7185'], abandoned: ['已放弃', '#94a3b8']
  };
  const item = map[status] || [status || '未知', '#94a3b8'];
  return '<span class="badge" style="color:' + item[1] + ';border-color:' + item[1] + '55;background:' + item[1] + '18">' + item[0] + '</span>';
}

function openFactModal(project) {
  openModal('<div class="modal-head"><div class="modal-title">记录研究事实</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="form-grid">' +
    '<div class="field full"><label>事实内容</label><textarea class="textarea" id="rf-statement" placeholder="例如：/admin 使用默认口令 admin/admin 登录成功"></textarea><div class="hint">只写可核验的结论，不写推测。</div></div>' +
    '<div class="field"><label>来源</label><input class="input" id="rf-source" placeholder="http_request / 手工验证 / URL"></div>' +
    '<div class="field"><label>置信度</label><select class="select" id="rf-confidence"><option value="low">低</option><option value="medium" selected>中</option><option value="high">高</option></select></div>' +
    '<div class="field full"><label>证据摘要</label><textarea class="textarea" id="rf-evidence" placeholder="请求/响应关键行；不要粘贴明文口令或 token"></textarea></div>' +
    '</div></div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="rf-save">保存事实</button></div>');
  document.getElementById('rf-save').addEventListener('click', async function () {
    this.disabled = true;
    try {
      await api('/projects/' + project.id + '/facts', { method: 'POST', body: {
        statement: document.getElementById('rf-statement').value,
        source: document.getElementById('rf-source').value,
        confidence: document.getElementById('rf-confidence').value,
        evidence: document.getElementById('rf-evidence').value
      } });
      closeModal(); toast('事实已记录', 'ok'); loadProjectTab(project, state.projectStats || { severity: {} });
    } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

function openCapabilityModal(project) {
  openModal('<div class="modal-head"><div class="modal-title">记录能力</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="form-grid">' +
    '<div class="field full"><label>能力名称</label><input class="input" id="rc-name" placeholder="例如：后台管理员会话"></div>' +
    '<div class="field"><label>类型</label><select class="select" id="rc-kind"><option value="identity">身份</option><option value="session">会话</option><option value="access">访问</option><option value="credential">凭据</option><option value="network">网络</option><option value="other">其他</option></select></div>' +
    '<div class="field"><label>到期时间（可选）</label><input class="input" type="datetime-local" id="rc-expires"></div>' +
    '<div class="field"><label>身份</label><input class="input" id="rc-identity" placeholder="admin / 普通用户 / 只读账号"></div>' +
    '<div class="field"><label>入口</label><input class="input" id="rc-entry" placeholder="/admin · Cookie 名 · VPN"></div>' +
    '<div class="field full"><label>验证证据</label><textarea class="textarea" id="rc-evidence" placeholder="登录成功响应/页面标题；不要粘贴明文口令或 token"></textarea></div>' +
    '</div></div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="rc-save">保存能力</button></div>');
  document.getElementById('rc-save').addEventListener('click', async function () {
    this.disabled = true;
    try {
      await api('/projects/' + project.id + '/capabilities', { method: 'POST', body: {
        name: document.getElementById('rc-name').value,
        kind: document.getElementById('rc-kind').value,
        identity: document.getElementById('rc-identity').value,
        entry: document.getElementById('rc-entry').value,
        evidence: document.getElementById('rc-evidence').value,
        expires_at: document.getElementById('rc-expires').value
      } });
      closeModal(); toast('能力已记录', 'ok'); loadProjectTab(project, state.projectStats || { severity: {} });
    } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

/* ---------------- tasks ---------------- */
async function pageTasks() {
  setCrumb('扫描任务', 'TASKS');
  const results = await Promise.all([api('/tasks?limit=200'), api('/projects')]);
  const tasks = results[0] || [], projects = results[1] || [];
  state.projects = projects; state.tasks = tasks;
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">OPERATIONS</div><h1>扫描任务</h1><div class="sub">实时查看任务阶段、日志与检测结果。</div></div><div class="actions"><button class="btn btn-primary" id="tasks-new">' + icon('plus') + ' 新建任务</button></div></div>' +
    '<div class="toolbar"><div class="pill-filter" id="task-filter">' + [['', '全部'], ['running', '运行中'], ['done', '已完成'], ['failed', '失败'], ['stopped', '已停止']].map(function (f) { return '<button class="pill ' + (f[0] === '' ? 'active' : '') + '" data-tfilter="' + f[0] + '">' + f[1] + '</button>'; }).join('') + '</div><span class="spacer"></span><span class="muted small">共 ' + tasks.length + ' 个任务</span></div>' +
    '<div class="card"><div class="card-body tight" id="tasks-table">' + taskTable(tasks) + '</div></div></div>';
  const render = function (status) {
    const filtered = status ? tasks.filter(function (t) { return t.status === status; }) : tasks;
    document.getElementById('tasks-table').innerHTML = taskTable(filtered);
    bindTaskRows(document.getElementById('tasks-table'));
  };
  view.querySelectorAll('[data-tfilter]').forEach(function (b) {
    b.addEventListener('click', function () {
      view.querySelectorAll('[data-tfilter]').forEach(function (x) { x.classList.remove('active'); });
      b.classList.add('active'); render(b.getAttribute('data-tfilter'));
    });
  });
  document.getElementById('tasks-new').addEventListener('click', function () {
    if (!projects.length) { openProjectModal(null); return; }
    openTaskModal(null, projects);
  });
  bindTaskRows(view);
}

/* ---------------- task detail ---------------- */

async function pageTask(id) {
  if (!id) { go('#/tasks'); return; }
  if (state.taskId !== id) { state.taskTab = 'overview'; state.taskId = id; state.logs = []; state.logCursor = 0; }
  const task = await api('/tasks/' + id);
  const project = await api('/projects/' + task.project_id);
  state.task = task; state.project = project;
  setCrumb(task.name, 'TASK / ' + task.id.toUpperCase());
  const stages = [['scope', '范围'], ['subdomain', '子域'], ['ports', '端口'], ['http', 'Web'], ['crawl', '爬虫'], ['paths', '路径'], ['checks', '检测'], ['nuclei', 'Nuclei'], ['ai', 'AI'], ['report', '报告']];
  const order = ['scope', 'subdomain', 'ports', 'http', 'crawl', 'paths', 'checks', 'nuclei', 'ai', 'report', 'done'];
  const cur = order.indexOf(task.stage);
  const view = document.getElementById('view');
  const taskScore = riskScoreCounts((task.counts && task.counts.critical) || 0, (task.counts && task.counts.high) || 0, (task.counts && task.counts.medium) || 0, (task.counts && task.counts.low) || 0);
  view.innerHTML = '<div class="page"><div class="detail-head"><div><a href="#/project/' + esc(task.project_id) + '" class="small muted">' + icon('arrow') + ' 返回项目</a><div class="detail-title">' + esc(task.name) + '</div>' +
    '<div class="detail-meta"><span id="task-status-badge">' + statusBadge(task.status) + '</span>' + modeBadge(task.mode) + '<span class="badge" style="color:' + riskColor(taskScore) + ';border-color:' + riskColor(taskScore) + '55;background:' + riskColor(taskScore) + '18">风险 ' + taskScore + '</span><span>' + esc(project.name) + '</span><span>' + fmtTime(task.created_at) + '</span><span class="detail-id">' + esc(task.id) + '</span></div></div>' +
    '<div class="detail-actions"><button class="btn ' + (task.status === 'running' || task.status === 'queued' ? '' : 'hidden') + '" id="stop-task-btn">' + icon('stop') + ' 停止</button>' +
    '<button class="btn ' + (task.status === 'running' || task.status === 'queued' ? 'hidden' : '') + '" id="restart-task-btn">' + icon('refresh') + ' 复测</button>' +
    '<button class="btn" id="analyze-task-btn">' + icon('spark') + ' AI 研判</button>' +
    '<button class="btn btn-danger" id="delete-task-btn">' + icon('trash') + '</button></div></div>' +
    '<div class="card mb-16"><div class="card-body"><div class="progress-meta"><span>当前阶段：<b id="task-progress-stage">' + esc(stageLabel(task.stage)) + '</b></span><span id="task-progress-pct">' + (task.progress || 0) + '%</span></div>' +
      '<div class="progress"><div class="progress-bar" id="task-progress-fill" style="width:' + (task.progress || 0) + '%"></div></div><div class="stages">' +
      stages.map(function (s) {
        const idx = order.indexOf(s[0]);
        let cls = task.status === 'done' ? 'done' : (s[0] === task.stage ? 'active' : (cur >= 0 && idx < cur ? 'done' : ''));
        if ((s[0] === 'nuclei' && !task.options.nuclei) || (s[0] === 'ai' && !task.options.ai) || (s[0] === 'crawl' && task.options.crawl === false) || (s[0] === 'subdomain' && task.options.subdomain === false)) cls = 'skipped';
        return '<div class="stage ' + cls + '" data-stage="' + s[0] + '"><span class="stage-dot"></span><span>' + s[1] + '</span></div>';
      }).join('') + '</div></div></div>' +
    '<div class="task-stats">' +
      '<div class="task-stat"><b data-count="' + ((task.counts && task.counts.assets) || 0) + '">0</b><span>资产</span></div>' +
      '<div class="task-stat"><b data-count="' + ((task.counts && task.counts.findings) || 0) + '">0</b><span>漏洞</span></div>' +
      '<div class="task-stat critical"><b data-count="' + ((task.counts && task.counts.critical) || 0) + '">0</b><span>严重</span></div>' +
      '<div class="task-stat high"><b data-count="' + ((task.counts && task.counts.high) || 0) + '">0</b><span>高危</span></div>' +
      '<div class="task-stat medium"><b data-count="' + ((task.counts && task.counts.medium) || 0) + '">0</b><span>中危</span></div>' +
    '</div>' +
    '<div class="tabs" id="task-tabs">' + [['overview', '总览'], ['logs', '实时日志'], ['findings', '漏洞'], ['assets', '资产'], ['ai', 'AI 分析'], ['report', '报告']].map(function (t) { return '<button class="tab ' + (state.taskTab === t[0] ? 'active' : '') + '" data-ttab="' + t[0] + '">' + t[1] + '</button>'; }).join('') + '</div><div id="task-tab-content">' + loadingHTML('加载任务数据...') + '</div></div>';
  document.getElementById('stop-task-btn').addEventListener('click', async function () {
    try { await api('/tasks/' + task.id + '/stop', { method: 'POST' }); toast('已发送停止指令', 'ok'); } catch (e) { toast(e.message, 'err'); }
  });
  document.getElementById('restart-task-btn').addEventListener('click', async function () {
    try { const t = await api('/tasks/' + task.id + '/restart', { method: 'POST' }); toast('复测任务已创建', 'ok'); go('#/task/' + t.id); } catch (e) { toast(e.message, 'err'); }
  });
  document.getElementById('analyze-task-btn').addEventListener('click', async function () {
    try { await api('/tasks/' + task.id + '/analyze', { method: 'POST' }); toast('AI 研判已启动，请查看实时日志', 'ok'); state.taskTab = 'ai'; markTaskTab(); loadTaskTab('ai'); } catch (e) { toast(e.message, 'err'); }
  });
  document.getElementById('delete-task-btn').addEventListener('click', function () {
    confirmAction('删除任务', '将删除任务日志、漏洞与报告记录，且无法恢复。', '确认删除', async function () {
      await api('/tasks/' + task.id, { method: 'DELETE' }); toast('任务已删除', 'ok'); go('#/tasks');
    });
  });
  view.querySelectorAll('[data-ttab]').forEach(function (tab) {
    tab.addEventListener('click', function () {
      state.taskTab = tab.getAttribute('data-ttab');
      markTaskTab();
      loadTaskTab(state.taskTab);
    });
  });
  loadTaskTab(state.taskTab);
  view.querySelectorAll('.task-stat').forEach(function (el, idx) {
    el.classList.add('clickable');
    el.addEventListener('click', function () {
      const tab = idx === 0 ? 'assets' : 'findings';
      state.taskTab = tab;
      markTaskTab();
      loadTaskTab(tab);
    });
  });
  animateCounters(view);
}

function markTaskTab() {
  document.querySelectorAll('[data-ttab]').forEach(function (t) { t.classList.toggle('active', t.getAttribute('data-ttab') === state.taskTab); });
}

function goalBadge(status) {
  const map = {
    pending: ['待处理', '#fbbf24'],
    active: ['进行中', '#22d3ee'],
    done: ['已完成', '#34d399'],
    failed: ['未达成', '#fb7185'],
    dropped: ['已放弃', '#94a3b8']
  };
  const m = map[status] || [status || '未知', '#94a3b8'];
  return '<span class="badge" style="color:' + m[1] + ';border-color:' + m[1] + '55;background:' + m[1] + '18">' + m[0] + '</span>';
}

function goalSourceTag(source) {
  return source === 'agent'
    ? '<span class="badge" title="智能体自行拆分的子任务">Agent 拆分</span>'
    : '<span class="badge badge-cyan" title="指挥员在总览页下发">指挥员</span>';
}

// 任务总览：指挥员可以在一句话级别持续补充目标，不必新建任务。
// 运行中的任务在下一轮读取，未运行的任务会被自动拉起。
async function loadOverviewTab(box, task) {
  const data = await api('/tasks/' + task.id + '/goals');
  if (!document.getElementById('task-tab-content')) return;
  const goals = (data && data.goals) || [];
  const running = !!(data && data.running);
  const items = goals.filter(function (g) { return g.kind !== 'constraint'; });
  const cons = goals.filter(function (g) { return g.kind === 'constraint'; });
  const openCount = items.filter(function (g) { return g.status === 'pending' || g.status === 'active'; }).length;
  const doneCount = items.filter(function (g) { return g.status === 'done'; }).length;
  const targets = (task.options && task.options.targets) || (state.project && state.project.targets) || [];

  const rowHTML = function (g) {
    const finished = g.status === 'done' || g.status === 'failed' || g.status === 'dropped';
    return '<tr><td><div class="cell-title">' + esc(g.text) + '</div><div class="cell-sub mono">' + esc(g.id) + '</div>' +
      (g.note ? '<div class="cell-sub">' + esc(g.note) + '</div>' : '') + '</td>' +
      '<td>' + goalBadge(g.status) + '</td><td>' + goalSourceTag(g.source) + '</td>' +
      '<td class="muted small nowrap">' + fmtTime(g.updated_at) + '</td>' +
      '<td class="td-actions"><button class="btn btn-xs" data-goal-done="' + esc(g.id) + '"' + (finished ? ' disabled' : '') + '>' + icon('check') + '</button>' +
      '<button class="btn btn-xs" data-goal-edit="' + esc(g.id) + '">编辑</button>' +
      '<button class="btn btn-xs" data-goal-del="' + esc(g.id) + '">删除</button></td></tr>';
  };

  box.innerHTML =
    '<div class="card mb-16"><div class="card-head"><div class="card-title">' + icon('flag') + ' 任务描述与目标</div>' +
      '<span class="badge ' + (running ? 'badge-cyan' : '') + '">' + (running ? '运行中 · 新目标下一轮生效' : '未运行 · 追加目标会自动拉起') + '</span></div>' +
      '<div class="card-body"><div class="small muted" style="line-height:1.9">任务：<b style="color:var(--text)">' + esc(task.name) + '</b> · 模式 ' + esc(task.mode) + ' · 已消耗 ' + (task.tokens_total || 0) + ' tokens</div>' +
      '<div class="small muted" style="line-height:1.9">目标：' + esc(targets.join(', ') || '—') + '</div>' +
      '<div class="small muted" style="line-height:1.9">目标账本：进行/待处理 <b style="color:#22d3ee">' + openCount + '</b> 条，已完成 <b style="color:#34d399">' + doneCount + '</b> 条。' +
      (running ? '运行中追加的短句会在下一轮注入智能体，完成后自动显示「已完成」。' : '任务未在运行，追加目标后会从当前进度继续。') + '</div>' +
      '<div class="flex" style="margin-top:10px;gap:8px;flex-wrap:wrap">' +
        '<input class="input" id="goal-new-text" placeholder="用一句话补充目标，例如：只验证 /admin 的越权，不要扫全站" style="flex:1;min-width:260px" maxlength="300">' +
        '<select class="select" id="goal-new-kind" style="width:110px"><option value="goal">目标</option><option value="constraint">约束</option></select>' +
        '<button class="btn btn-sm" id="goal-new-add">' + icon('plus') + ' 添加</button></div>' +
      '</div></div>' +
    '<div class="card mb-16"><div class="card-head"><div class="card-title">' + icon('target') + ' 目标与子任务</div>' +
      '<span class="tiny muted">做完一项标「完成」，智能体也会自己拆分与结项</span></div><div class="card-body tight">' +
      (items.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>目标</th><th>状态</th><th>来源</th><th>更新</th><th>操作</th></tr></thead><tbody>' +
        items.map(rowHTML).join('') + '</tbody></table></div>'
        : emptyBlock('还没有目标', '把总任务拆成可验证的短句随时补充；智能体会在下一轮读取并推进。', 'target')) + '</div></div>' +
    '<div class="card"><div class="card-head"><div class="card-title">' + icon('shield') + ' 操作约束</div><span class="tiny muted">只注入，不结项</span></div><div class="card-body tight">' +
      (cons.length ? '<div class="table-wrap"><table class="table"><tbody>' + cons.map(function (g) {
        return '<tr><td><div class="cell-title">' + esc(g.text) + '</div><div class="cell-sub mono">' + esc(g.id) + ' · ' + esc(g.source === 'agent' ? 'Agent' : '指挥员') + '</div></td>' +
          '<td class="td-actions"><button class="btn btn-xs" data-goal-edit="' + esc(g.id) + '">编辑</button><button class="btn btn-xs" data-goal-del="' + esc(g.id) + '">删除</button></td></tr>';
      }).join('') + '</tbody></table></div>'
        : emptyBlock('没有额外约束', '例如「不要爆破」「只做只读验证」，会随目标一起注入。', 'shield')) + '</div></div>';

  const reload = function () { loadOverviewTab(document.getElementById('task-tab-content'), state.task); };
  const addBtn = document.getElementById('goal-new-add');
  const postGoal = async function (text, kind) {
    addBtn.disabled = true;
    try {
      const res = await api('/tasks/' + task.id + '/goals', { method: 'POST', body: { text: text, kind: kind } });
      toast(res && res.action === 'running' ? '已下发，下一轮生效' : '已下发，任务已拉起', 'ok');
      reload();
    } catch (e) { toast(e.message, 'err'); addBtn.disabled = false; }
  };
  const submit = function () {
    const input = document.getElementById('goal-new-text');
    const text = (input.value || '').trim();
    if (!text) { toast('先写一句目标', 'err'); return; }
    const kind = document.getElementById('goal-new-kind').value;
    if (!running) {
      confirmAction('任务未运行', '添加目标后会立即重新拉起该任务并继续消耗模型额度。确认继续？', '添加并继续', function () { postGoal(text, kind); });
      return;
    }
    postGoal(text, kind);
  };
  if (addBtn) addBtn.addEventListener('click', submit);
  const inputEl = document.getElementById('goal-new-text');
  if (inputEl) inputEl.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') submit(); });

  box.querySelectorAll('[data-goal-done]').forEach(function (btn) {
    btn.addEventListener('click', async function () {
      try { await api('/tasks/' + task.id + '/goals/' + btn.getAttribute('data-goal-done'), { method: 'PATCH', body: { status: 'done', note: '指挥员标记完成' } }); toast('已标记完成', 'ok'); reload(); }
      catch (e) { toast(e.message, 'err'); }
    });
  });
  box.querySelectorAll('[data-goal-edit]').forEach(function (btn) {
    btn.addEventListener('click', async function () {
      const gid = btn.getAttribute('data-goal-edit');
      const old = goals.filter(function (g) { return g.id === gid; })[0];
      const text = window.prompt('修改目标内容', old ? old.text : '');
      if (text === null) return;
      if (!text.trim()) { toast('内容不能为空', 'err'); return; }
      try { await api('/tasks/' + task.id + '/goals/' + gid, { method: 'PATCH', body: { text: text.trim() } }); toast('已更新', 'ok'); reload(); }
      catch (e) { toast(e.message, 'err'); }
    });
  });
  box.querySelectorAll('[data-goal-del]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      confirmAction('删除目标', '删除后智能体不再看到这条目标，且无法恢复。', '确认删除', async function () {
        await api('/tasks/' + task.id + '/goals/' + btn.getAttribute('data-goal-del'), { method: 'DELETE' });
        toast('已删除', 'ok'); reload();
      });
    });
  });
}

async function loadTaskTab(tab) {
  const box = document.getElementById('task-tab-content');
  if (!box || !state.task) return;
  const task = state.task;
  try {
    if (tab === 'overview') {
      await loadOverviewTab(box, task);
    } else if (tab === 'logs') {
      box.innerHTML = '<div class="card"><div class="card-head"><div class="card-title">' + icon('terminal') + ' 实时日志</div><div class="flex"><span class="badge badge-cyan" id="log-count">' + state.logs.length + '</span><button class="btn btn-sm" id="log-refresh">' + icon('refresh') + '</button></div></div><div class="card-body"><div class="log-console" id="log-console"></div></div></div>';
      const con = document.getElementById('log-console');
      if (!state.logs.length) {
        const logs = await api('/tasks/' + task.id + '/logs?limit=1000');
        state.logs = logs || [];
        if (state.logs.length) state.logCursor = state.logs[state.logs.length - 1].id;
      }
      con.innerHTML = state.logs.map(logLineHTML).join('');
      con.scrollTop = con.scrollHeight;
      const counter = document.getElementById('log-count'); if (counter) counter.textContent = state.logs.length;
      const rf = document.getElementById('log-refresh'); if (rf) rf.addEventListener('click', async function () {
        const logs = await api('/tasks/' + task.id + '/logs?after=' + state.logCursor + '&limit=1000');
        if (logs && logs.length) { logs.forEach(function (l) { if (l.id > state.logCursor) { state.logs.push(l); state.logCursor = l.id; } }); con.insertAdjacentHTML('beforeend', logs.map(logLineHTML).join('')); con.scrollTop = con.scrollHeight; }
        const c = document.getElementById('log-count'); if (c) c.textContent = state.logs.length;
      });
    } else if (tab === 'findings') {
      const findings = await api('/tasks/' + task.id + '/findings');
      if (!document.getElementById('task-tab-content')) return;
      box.innerHTML = '<div class="toolbar"><span class="muted small">共 ' + findings.length + ' 条</span><span class="spacer"></span><button class="btn btn-sm" id="task-report-jump">查看报告</button></div><div class="card"><div class="card-body tight">' + findingRows(findings) + '</div></div>';
      bindFindingRows(box);
      const j = document.getElementById('task-report-jump'); if (j) j.addEventListener('click', function () { state.taskTab = 'report'; markTaskTab(); loadTaskTab('report'); });
    } else if (tab === 'assets') {
      const assets = await api('/tasks/' + task.id + '/assets');
      if (!document.getElementById('task-tab-content')) return;
      box.innerHTML = '<div class="toolbar"><span class="muted small">共 ' + assets.length + ' 条资产</span></div><div class="card"><div class="card-body tight">' + assetTable(assets) + '</div></div>';
      bindAssetRows(box);
    } else if (tab === 'ai') {
      const t = await api('/tasks/' + task.id);
      state.task = t;
      if (!document.getElementById('task-tab-content')) return;
      box.innerHTML = '<div class="card"><div class="card-head"><div class="card-title">' + icon('spark') + ' AI 智能研判</div><div class="flex"><span class="badge badge-cyan">' + (t.tokens_total || 0) + ' tokens</span><span class="badge">' + (t.ai_turns || 0) + ' 轮 / ' + (t.ai_tool_calls || 0) + ' 次工具</span><button class="btn btn-sm" id="ai-run">' + icon('play') + ' 启动研判</button></div></div><div class="card-body">' +
        (t.resume_cursor ? '<div class="muted small" style="margin-bottom:8px">断点：' + esc(t.resume_cursor) + '</div>' : '') +
        (t.ai_summary ? '<div class="md">' + mdRender(t.ai_summary) + '</div>' : '<div class="info-note">尚未生成 AI 分析。点击右上角「启动研判」，智能体将读取当前资产与漏洞，给出攻击链与下一步建议。需要在「模型与设置」中配置 OpenAI 兼容模型。</div>') + '</div></div>';
      const run = document.getElementById('ai-run'); if (run) run.addEventListener('click', async function () {
        try { await api('/tasks/' + task.id + '/analyze', { method: 'POST' }); toast('AI 研判已启动', 'ok'); } catch (e) { toast(e.message, 'err'); }
      });
    } else if (tab === 'report') {
      try {
        const report = await api('/tasks/' + task.id + '/report');
        if (!document.getElementById('task-tab-content')) return;
        box.innerHTML = '<div class="card"><div class="card-head"><div class="card-title">' + icon('file') + ' 渗透测试报告</div><div class="flex"><button class="btn btn-sm" id="report-regen">' + icon('refresh') + ' 重新生成</button><a class="btn btn-sm" href="/api/reports/' + esc(report.id) + '/download">' + icon('download') + ' 下载 Markdown</a></div></div><div class="card-body"><div class="md" style="max-height:760px;overflow:auto">' + mdRender(report.content) + '</div></div></div>';
        const regen = document.getElementById('report-regen'); if (regen) regen.addEventListener('click', async function () {
          this.disabled = true;
          try { await api('/tasks/' + task.id + '/report/regenerate', { method: 'POST' }); toast('报告已重新生成', 'ok'); loadTaskTab('report'); }
          catch (e) { toast(e.message, 'err'); this.disabled = false; }
        });
      } catch (e) {
        if (!document.getElementById('task-tab-content')) return;
        box.innerHTML = '<div class="card"><div class="card-body">' + emptyBlock('报告尚未生成', '任务完成后会自动生成报告；也可等待当前阶段结束。', 'file') + '</div></div>';
      }
    }
  } catch (e) {
    if (document.getElementById('task-tab-content')) box.innerHTML = errorPage(e.message);
  }
}

async function softReloadTask() {
  if (!state.task) return;
  try {
    const t = await api('/tasks/' + state.task.id);
    state.task = t;
    const badge = document.getElementById('task-status-badge');
    if (badge) badge.innerHTML = statusBadge(t.status);
    updateProgress({ stage: t.stage, progress: t.progress });
    document.querySelectorAll('.stage').forEach(function (el) {
      const order = ['scope', 'subdomain', 'ports', 'http', 'crawl', 'paths', 'checks', 'nuclei', 'ai', 'report', 'done'];
      const cur = order.indexOf(t.stage);
      const idx = order.indexOf(el.getAttribute('data-stage'));
      el.classList.remove('active', 'done', 'skipped');
      const st = el.getAttribute('data-stage');
      if ((st === 'nuclei' && !t.options.nuclei) || (st === 'ai' && !t.options.ai) || (st === 'crawl' && t.options.crawl === false) || (st === 'subdomain' && t.options.subdomain === false)) { el.classList.add('skipped'); return; }
      if (t.status === 'done') el.classList.add('done');
      else if (el.getAttribute('data-stage') === t.stage) el.classList.add('active');
      else if (cur >= 0 && idx >= 0 && idx < cur) el.classList.add('done');
    });
    if (state.taskTab === 'ai' && t.ai_summary) loadTaskTab('ai');
    if (state.taskTab === 'report' && t.status === 'done') loadTaskTab('report');
  } catch (e) {}
}

function loadTaskAI() {
  if (state.taskTab === 'ai') loadTaskTab('ai');
}

/* ---------------- global findings / assets ---------------- */

async function pageFindings() {
  setCrumb('漏洞中心', 'FINDINGS');
  const projects = await api('/projects');
  state.projects = projects;
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">VULNERABILITIES</div><h1>漏洞中心</h1><div class="sub">所有项目检测结果统一复核、标记状态并导出证据。</div></div></div>' +
    '<div class="info-note mb-16" id="f-review-summary" style="display:none"></div>' +
    '<div class="toolbar"><div class="search">' + icon('search') + '<input class="input" id="f-q" placeholder="搜索漏洞 / URL / 检查项"></div>' +
    '<select class="select" id="f-project" style="width:180px"><option value="">全部项目</option>' + projects.map(function (p) { return '<option value="' + esc(p.id) + '">' + esc(p.name) + '</option>'; }).join('') + '</select>' +
    '<select class="select" id="f-severity" style="width:130px"><option value="">全部级别</option>' + ['critical', 'high', 'medium', 'low', 'info'].map(function (s) { return '<option value="' + s + '">' + sevLabel(s) + '</option>'; }).join('') + '</select>' +
    '<select class="select" id="f-status" style="width:130px"><option value="">全部状态</option>' + ['open', 'confirmed', 'fixed', 'ignored'].map(function (s) { return '<option value="' + s + '">' + statusLabel(s) + '</option>'; }).join('') + '</select>' +
    '<select class="select" id="f-review" style="width:140px"><option value="">全部复核</option>' + ['pending', 'verified', 'not_reproduced', 'needs_evidence'].map(function (s) { return '<option value="' + s + '">' + reviewLabel(s) + '</option>'; }).join('') + '</select>' +
    '<button class="btn btn-sm" id="f-queue">待复核高危</button>' +
    '<span class="spacer"></span><span class="muted small" id="f-count"></span></div><div class="card"><div class="card-body tight" id="f-table">' + loadingHTML() + '</div></div></div>';
  let queueMode = false;
  const renderQueueSummary = async function () {
    const pid = document.getElementById('f-project').value;
    try {
      const q = await api('/findings/review-queue?limit=1' + (pid ? '&project_id=' + encodeURIComponent(pid) : ''));
      const box = document.getElementById('f-review-summary');
      if (box) {
        box.style.display = q.high_open ? '' : 'none';
        box.innerHTML = '待复核队列：高危/严重未独立验证 <strong>' + q.high_open + '</strong> 条（含未复核与待补证）。点「待复核高危」只看队列。';
      }
    } catch (e) { /* 摘要失败不阻塞列表 */ }
  };
  const render = async function () {
    const pid = document.getElementById('f-project').value;
    let findings;
    if (queueMode) {
      const q = await api('/findings/review-queue?limit=200' + (pid ? '&project_id=' + encodeURIComponent(pid) : ''));
      findings = q.items || [];
    } else {
      const params = new URLSearchParams();
      ['project', 'severity', 'status'].forEach(function (k) { const v = document.getElementById('f-' + k).value; if (v) params.set(k === 'project' ? 'project_id' : k, v); });
      const q = document.getElementById('f-q').value.trim(); if (q) params.set('q', q);
      params.set('limit', '800');
      findings = await api('/findings?' + params.toString());
      const review = document.getElementById('f-review').value;
      if (review) findings = (findings || []).filter(function (f) { return (f.review_status || 'pending') === review; });
    }
    const box = document.getElementById('f-table'); if (!box) return;
    document.getElementById('f-count').textContent = (queueMode ? '待复核高危 ' : '共 ') + findings.length + ' 条';
    box.innerHTML = findingRows(findings);
    bindFindingRows(box);
  };
  document.getElementById('f-project').addEventListener('change', function () { renderQueueSummary(); render(); });
  document.getElementById('f-severity').addEventListener('change', render);
  document.getElementById('f-status').addEventListener('change', render);
  document.getElementById('f-review').addEventListener('change', render);
  document.getElementById('f-queue').addEventListener('click', function () {
    queueMode = !queueMode;
    this.classList.toggle('btn-primary', queueMode);
    render();
  });
  let timer;
  document.getElementById('f-q').addEventListener('input', function () { clearTimeout(timer); timer = setTimeout(render, 300); });
  await renderQueueSummary();
  await render();
}

async function pageAssets() {
  setCrumb('资产测绘', 'ASSETS');
  const projects = await api('/projects');
  state.projects = projects;
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">ASSET INVENTORY</div><h1>资产测绘</h1><div class="sub">跨项目汇总主机、端口、Web 服务与路径资产。</div></div></div>' +
    '<div class="toolbar"><div class="search">' + icon('search') + '<input class="input" id="a-q" placeholder="搜索资产 / 标题 / 指纹"></div>' +
    '<select class="select" id="a-project" style="width:180px"><option value="">全部项目</option>' + projects.map(function (p) { return '<option value="' + esc(p.id) + '">' + esc(p.name) + '</option>'; }).join('') + '</select>' +
    '<select class="select" id="a-kind" style="width:130px"><option value="">全部类型</option><option value="host">主机</option><option value="port">端口</option><option value="url">Web</option><option value="endpoint">接口</option><option value="path">路径</option></select>' +
    '<span class="spacer"></span><span class="muted small" id="a-count"></span></div><div class="card"><div class="card-body tight" id="a-table">' + loadingHTML() + '</div></div></div>';
  const render = async function () {
    const params = new URLSearchParams();
    const pid = document.getElementById('a-project').value; if (pid) params.set('project_id', pid);
    const kind = document.getElementById('a-kind').value; if (kind) params.set('kind', kind);
    const q = document.getElementById('a-q').value.trim(); if (q) params.set('q', q);
    params.set('limit', '1000');
    const assets = await api('/assets?' + params.toString());
    const box = document.getElementById('a-table'); if (!box) return;
    document.getElementById('a-count').textContent = '共 ' + assets.length + ' 条';
    box.innerHTML = assetTable(assets);
    bindAssetRows(box);
  };
  document.getElementById('a-project').addEventListener('change', render);
  document.getElementById('a-kind').addEventListener('change', render);
  let timer;
  document.getElementById('a-q').addEventListener('input', function () { clearTimeout(timer); timer = setTimeout(render, 300); });
  await render();
}

/* ---------------- reports ---------------- */

async function pageReports() {
  setCrumb('报告中心', 'REPORTS');
  const reports = await api('/reports');
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">REPORTS</div><h1>报告中心</h1><div class="sub">任务完成后自动归档的渗透测试报告。</div></div></div>' +
    '<div class="card"><div class="card-body tight">' + (reports.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>报告</th><th>任务</th><th>格式</th><th>生成时间</th><th></th></tr></thead><tbody>' + reports.map(function (r) {
      return '<tr><td><div class="cell-title">' + esc(r.title) + '</div><div class="cell-sub mono">' + esc(r.id) + '</div></td><td class="mono small muted">' + esc(r.task_id) + '</td><td><span class="badge badge-ghost">' + esc(r.format) + '</span></td><td class="muted">' + fmtTime(r.created_at) + '</td><td class="td-actions"><button class="btn btn-xs" data-report="' + esc(r.id) + '">查看</button> <a class="btn btn-xs" href="/api/reports/' + esc(r.id) + '/download">下载</a></td></tr>';
    }).join('') + '</tbody></table></div>' : emptyBlock('暂无报告', '创建扫描任务，完成后自动生成报告', 'file')) + '</div></div></div>';
  view.querySelectorAll('[data-report]').forEach(function (b) { b.addEventListener('click', function () { openReportModal(b.getAttribute('data-report')); }); });
}

async function openReportModal(id) {
  try {
    const r = await api('/reports/' + id);
    openModal('<div class="modal-head"><div class="modal-title">' + esc(r.title) + '</div><div class="flex"><a class="btn btn-sm" href="/api/reports/' + esc(r.id) + '/download">' + icon('download') + ' 下载</a><button class="modal-close" data-close>' + icon('x') + '</button></div></div>' +
      '<div class="modal-body"><div class="md">' + mdRender(r.content) + '</div></div>', 'xwide');
  } catch (e) { toast(e.message, 'err'); }
}

/* ---------------- lab ---------------- */

function labStatusBadge(s) {
  if (s === 'running') return statusBadge('running');
  if (s === 'external') return '<span class="badge badge-ghost">外部靶场</span>';
  if (s === 'stopped') return '<span class="badge badge-ghost">未启动</span>';
  return statusBadge('queued');
}

async function pageLab() {
  setCrumb('靶场编排', 'LAB');
  const data = await api('/lab/scenarios');
  const scenarios = data.scenarios || [];
  const docker = data.docker || {};
  const view = document.getElementById('view');
  const levelName = { basic: '基础', advanced: '进阶', vm: '虚拟机' };
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">TRAINING RANGE</div><h1>靶场编排</h1><div class="sub">Docker 竞赛网络与 DC 虚拟机靶场，用于验证平台全链能力。</div></div><div class="actions"><button class="btn" id="lab-refresh">' + icon('refresh') + ' 检测环境</button></div></div>' +
    '<div class="docker-state ' + (docker.available ? 'ok' : 'bad') + '"><span class="dot"></span><div><b>' + (docker.available ? 'Docker 可用 · v' + esc(docker.version || '') : 'Docker 未就绪') + '</b><div class="tiny muted">' + (docker.available ? '靶场容器可一键启动与销毁' : esc(docker.error || '请安装 Docker Desktop 或 Docker Engine')) + '</div></div><span class="spacer" style="flex:1"></span><span class="chip">' + (docker.available ? 'docker compose' : '需安装') + '</span></div>' +
    (docker.available ? '' : '<div class="info-note warn-note mb-16">Windows 本机建议执行 <span class="mono">winget install Docker.DockerDesktop</span> 并启用 WSL2；Linux 服务器执行 <span class="mono">curl -fsSL https://get.docker.com | sh</span>。本平台也可直接扫描 VMware 中的 DC 虚拟机。</div>') +
    '<div class="lab-grid">' + scenarios.map(function (s) {
      const isVM = s.id === 'dc-vmware';
      return '<div class="lab-card"><div class="lab-head"><div class="lab-icon">' + icon(isVM ? 'server' : 'flask') + '</div><div style="min-width:0"><div class="flex"><b style="font-size:15px">' + esc(s.name) + '</b><span class="badge ' + (s.level === 'advanced' ? 'badge-violet' : 'badge-ghost') + '">' + (levelName[s.level] || s.level) + '</span></div><div class="tiny muted" style="margin-top:3px">' + esc((s.networks || []).join(' · ')) + '</div></div><div style="margin-left:auto">' + labStatusBadge(s.status) + '</div></div>' +
        '<div class="lab-body"><div class="small muted" style="min-height:56px">' + esc(s.description) + '</div><div class="lab-services">' + (s.services || []).map(function (svc) { return '<div class="lab-service"><span class="mono">' + esc((svc.ports || []).join(', ') || '—') + '</span><span>' + esc(svc.name) + '</span><span class="svc-role">' + esc(svc.role) + '</span></div>'; }).join('') + '</div></div>' +
        '<div class="lab-foot"><button class="btn btn-sm btn-primary" data-lab-start="' + esc(s.id) + '" title="' + (docker.available ? '启动靶场' : 'Docker 未就绪，点击查看说明') + '">' + icon('play') + ' 启动</button><button class="btn btn-sm" data-lab-stop="' + esc(s.id) + '" title="' + (docker.available ? '停止靶场' : 'Docker 未就绪，点击查看说明') + '">' + icon('stop') + ' 停止</button><span style="flex:1"></span><button class="btn btn-sm" data-lab-import="' + esc(s.id) + '">' + icon('plus') + ' 导入项目</button></div></div>';
    }).join('') + '</div></div>';
  document.getElementById('lab-refresh').addEventListener('click', function () { pageLab(); });
  view.querySelectorAll('[data-lab-start]').forEach(function (b) {
    b.addEventListener('click', async function () {
      const id = b.getAttribute('data-lab-start');
      if (id === 'dc-vmware') { toast('请使用 scripts/import-dc-range.ps1 在 VMware 中启动', 'err'); return; }
      if (!docker.available) { showDockerHelp(); return; }
      b.disabled = true; b.innerHTML = '<span class="spinner"></span> 启动中';
      try {
        const res = await api('/lab/scenarios/' + id + '/start', { method: 'POST' });
        toast(res.ok ? '靶场已启动' : '启动失败', res.ok ? 'ok' : 'err');
        if (!res.ok) showOutput('靶场启动输出', res.output || '', res.error);
        pageLab();
      } catch (e) { toast(e.message, 'err'); b.disabled = false; }
    });
  });
  view.querySelectorAll('[data-lab-stop]').forEach(function (b) {
    b.addEventListener('click', async function () {
      const id = b.getAttribute('data-lab-stop');
      if (id === 'dc-vmware') { toast('请在 VMware 中关闭 DC 虚拟机', 'err'); return; }
      if (!docker.available) { showDockerHelp(); return; }
      try {
        const res = await api('/lab/scenarios/' + id + '/stop', { method: 'POST' });
        toast(res.ok ? '靶场已停止' : '停止失败', res.ok ? 'ok' : 'err');
        if (!res.ok) showOutput('靶场停止输出', res.output || '', res.error);
        pageLab();
      } catch (e) { toast(e.message, 'err'); }
    });
  });
  view.querySelectorAll('[data-lab-import]').forEach(function (b) {
    b.addEventListener('click', function () { labImport(b.getAttribute('data-lab-import'), scenarios); });
  });
}

function showOutput(title, output, err) {
  openModal('<div class="modal-head"><div class="modal-title">' + esc(title) + '</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body">' + (err ? '<div class="alert red mb-12">' + esc(err) + '</div>' : '') + '<div class="evidence" style="max-height:420px">' + esc(output || '(无输出)') + '</div></div>' +
    '<div class="modal-foot"><button class="btn" data-close>关闭</button></div>');
}

function showDockerHelp() {
  openModal('<div class="modal-head"><div class="modal-title">Docker 尚未就绪</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="info-note mb-12">Docker Desktop 已安装、WSL2 功能已启用，但守护进程需要重启 Windows 后才会启动。</div>' +
    '<div class="step-list"><div class="step-item"><b>1</b><span>重启 Windows，等 Docker Desktop 自动启动</span></div>' +
    '<div class="step-item"><b>2</b><span>回到本页点击右上角「检测环境」，状态变为绿色</span></div>' +
    '<div class="step-item"><b>3</b><span>点击「启动」拉起靶场，或使用「导入项目」</span></div></div>' +
    '<div class="evidence mt-12">重启后如 Docker 仍未运行：\n1. 打开 Docker Desktop 并完成首次启动\n2. 管理员执行 wsl --update\n3. Linux 服务器执行 systemctl start docker</div></div>' +
    '<div class="modal-foot"><button class="btn" data-close>知道了</button></div>');
}

function labImport(id, scenarios) {
  const s = scenarios.find(function (x) { return x.id === id; });
  const isVM = id === 'dc-vmware';
  openModal('<div class="modal-head"><div class="modal-title">导入靶场项目 · ' + esc(s ? s.name : id) + '</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="info-note mb-16">' + (isVM ? '请先在 VMware 中启动 DC 虚拟机，使用仅主机网络，并填写扫描发现的 IP / URL（每行一个）。' : '将自动创建已授权的靶场项目，目标为映射到本机的容器端口。') + '</div>' +
    '<div class="field"><label>项目名称</label><input class="input" id="li-name" value="' + esc((s ? s.name : id) + ' 靶场') + '"></div>' +
    (isVM ? '<div class="field mt-12"><label>VM 目标（每行一个）</label><textarea class="textarea" id="li-targets" placeholder="192.168.56.10&#10;192.168.56.11"></textarea></div>' : '') +
    '</div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="li-ok">创建项目</button></div>');
  document.getElementById('li-ok').addEventListener('click', async function () {
    const body = { name: document.getElementById('li-name').value.trim() };
    if (isVM) body.targets = document.getElementById('li-targets').value.split(/\n/).map(function (x) { return x.trim(); }).filter(Boolean);
    this.disabled = true;
    try {
      const project = await api('/lab/scenarios/' + id + '/import', { method: 'POST', body: body });
      closeModal(); toast('靶场项目已创建', 'ok'); go('#/project/' + project.id);
    } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

/* ---------------- AI chat ---------------- */

async function pageCompetition(id) {
  setCrumb('赛事中心', 'COMPETITION OPS');
  const view = document.getElementById('view');
  view.innerHTML = loadingHTML();
  const items = await api('/competitions');
  state.competitions = items || [];
  let current = null;
  if (id) current = state.competitions.find(function (x) { return x.id === id; }) || null;
  if (!current && state.competitions.length) current = state.competitions[0];
  let challenges = [], vpn = null;
  if (current) {
    challenges = await api('/competitions/' + current.id + '/challenges');
    vpn = await api('/competitions/' + current.id + '/vpn');
  }
  renderCompetitionShell(current, challenges || [], vpn);
}

function renderCompetitionShell(current, challenges, vpn) {
  const view = document.getElementById('view');
  const list = state.competitions || [];
  const comp = current;
  const status = comp ? comp.status : '';
  const vpnStatus = vpn ? vpn.status : (comp ? comp.vpn_status : 'stopped');
  const cards = comp ? '<div class="stat-grid">' +
    statCard('target', '解题进度', (comp.solved_count || 0) + '/' + (comp.challenge_count || 0), '已解 / 全部', '', '') +
    statCard('zap', '赛事得分', comp.score || 0, '仅统计 solved', 'green', '') +
    statCard('globe', 'VPN', vpnStatusLabel(vpnStatus), comp.vpn_remote || '未导入', vpnStatus === 'running' ? 'green' : (vpnStatus === 'error' ? 'red' : ''), '') +
    statCard('lock', '提交接口', comp.submit_path ? '已配置' : '未配置', comp.flag_format || 'flag{...}', comp.submit_path ? 'green' : 'red', '') +
    '</div>' : '';
  const challengeHTML = comp ? (challenges.length ? '<div class="table-wrap"><table class="table comp-table"><thead><tr><th>题目 / 目标</th><th>分类/难度</th><th>分值</th><th>状态 / 操作</th></tr></thead><tbody>' +
    challenges.map(function (ch) {
      const solved = ch.status === 'solved';
      return '<tr><td><div class="cell-title">' + esc(ch.title) + '</div><div class="cell-sub mono">' + esc(ch.external_id || ch.id) + '</div>' +
        '<div class="cell-sub mono">' + esc(ch.target || '目标未下发') + '</div>' +
        (ch.description ? '<div class="cell-sub">' + esc((ch.description || '').slice(0, 140)) + '</div>' : '') + '</td>' +
        '<td class="small">' + esc(ch.category || '—') + '<br><span class="muted">' + esc(ch.difficulty || '—') + '</span></td>' +
        '<td><b>' + (ch.points || 0) + '</b></td>' +
        '<td>' + compBadge(ch.status) +
          '<div class="flex" style="gap:4px;margin-top:6px">' +
          (ch.target ? '' : '<button class="btn btn-xs" data-comp-action="start" data-cid="' + esc(ch.id) + '">启动</button>') +
          (ch.task_id ? '<button class="btn btn-xs" data-comp-action="task" data-tid="' + esc(ch.task_id) + '">任务</button>' : '') +
          (ch.target ? '<button class="btn btn-xs" data-comp-action="close" data-cid="' + esc(ch.id) + '">关闭</button>' : '') +
          (solved ? '' : '<button class="btn btn-xs btn-primary" data-comp-action="solve" data-cid="' + esc(ch.id) + '">AI 解题</button><button class="btn btn-xs" data-comp-action="submit" data-cid="' + esc(ch.id) + '">提交</button>') +
          '</div></td></tr>';
    }).join('') + '</tbody></table></div>' : emptyBlock('还没有题目', '在「AI 助手」上传准考证/指南与 .ovpn，或点击右上角同步题目接口。', 'flask')) : '';
  view.innerHTML = '<div class="page"><div class="page-head"><div><h1>赛事中心</h1><div class="page-sub">把准考证、VPN 与判题接口接进同一条解题链路</div></div><div style="display:flex;gap:8px;align-items:center">' +
    '<button class="btn" id="competition-import">' + icon('spark') + ' AI 导入赛事</button>' +
    '<button class="btn" id="competition-new">' + icon('plus') + ' 手动建赛</button>' +
    '<button class="btn btn-icon" id="competition-refresh" title="刷新">' + icon('refresh') + '</button></div></div>' +
    '<div style="display:grid;grid-template-columns:260px minmax(0,1fr);gap:16px;align-items:start">' +
      '<div class="card"><div class="card-head"><div class="card-title">赛事列表</div><span class="tiny muted">' + list.length + '</span></div><div class="card-body" style="padding:10px">' +
        (list.length ? list.map(function (c) {
          return '<a class="chat-conv ' + (comp && c.id === comp.id ? 'active' : '') + '" href="#/competition/' + esc(c.id) + '" style="display:flex;flex-direction:column;margin-bottom:6px"><b>' + esc(c.name) + '</b><span>' + (c.solved_count || 0) + '/' + (c.challenge_count || 0) + ' 题 · ' + (c.score || 0) + ' 分</span><span class="tiny muted">' + esc(c.platform || '赛事') + ' · VPN ' + vpnStatusLabel(c.vpn_status) + '</span></a>';
        }).join('') : '<div class="muted small">还没有赛事</div>') +
      '</div></div>' +
      '<div>' + (comp ? cards +
        '<div class="grid-2" style="margin-top:16px">' +
          '<div class="card"><div class="card-head"><div class="card-title">' + icon('globe') + ' VPN 通道</div><span class="badge ' + (vpnStatus === 'running' ? 'green' : (vpnStatus === 'error' ? 'red' : '')) + '">' + vpnStatusLabel(vpnStatus) + '</span></div><div class="card-body">' +
            (vpn && vpn.profile ? '<div class="kv"><span class="k">远端</span><span class="v mono">' + esc(vpn.profile.remote_host + ':' + vpn.profile.remote_port) + '</span></div><div class="kv"><span class="k">只路由</span><span class="v mono">' + esc(vpn.profile.cidr) + '</span></div>' : '<div class="muted small">尚未导入 .ovpn</div>') +
            (vpn && vpn.last_error ? '<div class="alert red" style="margin-top:10px">' + esc(vpn.last_error) + '</div>' : '') +
            (vpn && vpn.log_tail && vpnStatus === 'error' ? '<div class="code" style="max-height:90px;overflow:auto;margin-top:10px">' + esc(vpn.log_tail) + '</div>' : '') +
            '<div style="display:flex;gap:8px;margin-top:12px"><button class="btn btn-sm" id="vpn-import">' + icon('file') + ' 导入/替换 OVPN</button>' +
            (vpnStatus === 'running' ? '<button class="btn btn-sm btn-danger" id="vpn-disconnect">断开</button>' : '<button class="btn btn-sm btn-primary" id="vpn-connect">连接 VPN</button>') +
            '</div></div></div>' +
          '<div class="card"><div class="card-head"><div class="card-title">' + icon('settings') + ' 赛事接口</div><button class="btn btn-sm" id="comp-api">修改</button></div><div class="card-body">' +
            '<div class="kv"><span class="k">平台</span><span class="v">' + esc(comp.platform || '—') + '</span></div>' +
            '<div class="kv"><span class="k">API</span><span class="v mono">' + esc(comp.api_base || '未配置') + '</span></div>' +
            '<div class="kv"><span class="k">Token</span><span class="v">' + (comp.api_token_set ? '已配置' : '未配置') + '</span></div>' +
            '<div class="kv"><span class="k">提交</span><span class="v mono">' + esc(comp.submit_path || '未配置') + '</span></div>' +
            '<div class="kv"><span class="k">flag</span><span class="v mono">' + esc(comp.flag_format || '—') + '</span></div>' +
            '<div class="kv"><span class="k">API 用量</span><span class="v mono" id="comp-usage">读取中…</span></div>' +
            '<div style="display:flex;gap:8px" style="margin-top:12px"><button class="btn btn-sm" id="comp-sync">同步题目</button><button class="btn btn-sm" id="comp-guide-apply">解析指南</button><button class="btn btn-sm" id="comp-targets">导入目标</button><button class="btn btn-sm" id="add-challenge">手动加题</button></div></div></div>' +
        '</div>' +
        '<div class="card" style="margin-top:16px"><div class="card-head"><div class="card-title">' + icon('layers') + ' 题目</div><div class="flex"><span class="tiny muted" id="comp-auto-status"></span><button class="btn btn-sm" id="comp-auto">' + icon('spark') + ' 自动解题</button><button class="btn btn-sm" id="comp-auto-stop" style="display:none">停止</button><span class="tiny muted">' + challenges.length + ' 道</span></div></div><div class="card-body tight">' + challengeHTML + '</div></div>' : emptyBlock('还没有赛事', '在 AI 助手对话里上传准考证、参赛指南和 .ovpn，平台会自动建赛；也可以手动建赛。', 'flag')) +
      '</div></div></div>';
  bindCompetitionPage(comp);
  if (comp) refreshAutopilotStatus(comp.id);
}

function bindCompetitionPage(comp) {
  const imp = document.getElementById('competition-import');
  if (imp) imp.addEventListener('click', openCompetitionImportModal);
  const add = document.getElementById('competition-new');
  if (add) add.addEventListener('click', function () { openCompetitionImportModal(true); });
  const ref = document.getElementById('competition-refresh');
  if (ref) ref.addEventListener('click', function () { route(); });
  if (!comp) return;
  const vpnImport = document.getElementById('vpn-import');
  if (vpnImport) vpnImport.addEventListener('click', function () { openVPNModal(comp); });
  const connect = document.getElementById('vpn-connect');
  if (connect) connect.addEventListener('click', async function () {
    connect.disabled = true;
    try { await api('/competitions/' + comp.id + '/vpn/connect', { method: 'POST', body: {} }); toast('VPN 已连接', 'ok'); route(); } catch (e) { toast(e.message, 'err'); connect.disabled = false; }
  });
  const disconnect = document.getElementById('vpn-disconnect');
  if (disconnect) disconnect.addEventListener('click', async function () {
    if (!confirm('断开当前 VPN？')) return;
    try { await api('/competitions/' + comp.id + '/vpn/disconnect', { method: 'POST', body: {} }); toast('VPN 已断开', 'ok'); route(); } catch (e) { toast(e.message, 'err'); }
  });
  const apiBtn = document.getElementById('comp-api');
  if (apiBtn) apiBtn.addEventListener('click', function () { openCompetitionAPIModal(comp); });
  const sync = document.getElementById('comp-sync');
  if (sync) sync.addEventListener('click', async function () {
    sync.disabled = true;
    try { const res = await api('/competitions/' + comp.id + '/sync?force=1', { method: 'POST', body: {} }); toast('同步完成：' + (res.count || 0) + ' 道题', 'ok'); route(); } catch (e) { toast(e.message, 'err'); sync.disabled = false; }
  });
  const guideBtn = document.getElementById('comp-guide-apply');
  if (guideBtn) guideBtn.addEventListener('click', function () { openGuideApplyModal(comp); });
  refreshCompetitionUsage(comp.id);
  const targets = document.getElementById('comp-targets');
  if (targets) targets.addEventListener('click', async function () {
    const raw = prompt('导入到当前赛事授权范围的目标，每行一个（URL / IP / CIDR）：');
    if (!raw) return;
    const list = raw.split(/\n+/).map(function (x) { return x.trim(); }).filter(Boolean);
    if (!list.length) return;
    targets.disabled = true;
    try {
      const res = await api('/competitions/' + comp.id + '/targets', { method: 'POST', body: { targets: list } });
      toast('已更新授权范围：' + (res.targets || []).length + ' 个目标', 'ok');
    } catch (e) { toast(e.message, 'err'); }
    targets.disabled = false;
  });
  const addCh = document.getElementById('add-challenge');
  if (addCh) addCh.addEventListener('click', function () { openChallengeModal(comp); });
  const auto = document.getElementById('comp-auto');
  if (auto) auto.addEventListener('click', async function () {
    if (!confirm('将按分值顺序并发启动容器并调用 AI 解题（默认 3 路），耗时可能很长，确认开始？')) return;
    auto.disabled = true;
    try {
      const s = await api('/competitions/' + comp.id + '/autopilot', { method: 'POST', body: { max_concurrent: 3 } });
      toast('自动解题已启动：共 ' + (s.total || 0) + ' 题，已完成 ' + (s.done || 0) + ' 题', 'ok');
      refreshAutopilotStatus(comp.id);
    } catch (e) { toast(e.message, 'err'); auto.disabled = false; }
  });
  const autoStop = document.getElementById('comp-auto-stop');
  if (autoStop) autoStop.addEventListener('click', async function () {
    if (!confirm('停止当前自动解题队列？当前任务也会被停止。')) return;
    try { await api('/competitions/' + comp.id + '/autopilot/stop', { method: 'POST', body: {} }); toast('已发送停止指令', 'ok'); refreshAutopilotStatus(comp.id); }
    catch (e) { toast(e.message, 'err'); }
  });
  document.querySelectorAll('[data-comp-action]').forEach(function (btn) {
    btn.addEventListener('click', async function () {
      const action = btn.getAttribute('data-comp-action');
      if (action === 'task') { go('#/task/' + btn.getAttribute('data-tid')); return; }
      if (action === 'submit') { openFlagModal(btn.getAttribute('data-cid')); return; }
      const cid = btn.getAttribute('data-cid');
      btn.disabled = true;
      try {
        if (action === 'start') {
          const ch = await api('/challenges/' + cid + '/start', { method: 'POST', body: {} });
          toast('容器已启动：' + (ch.target || ''), 'ok');
          route();
        } else if (action === 'solve') {
          const task = await api('/challenges/' + cid + '/solve', { method: 'POST', body: {} });
          toast('已创建赛事解题任务', 'ok');
          go('#/task/' + task.id);
        } else if (action === 'close') {
          await api('/challenges/' + cid + '/close', { method: 'POST', body: {} });
          toast('已关闭题目容器', 'ok');
          route();
        }
      } catch (e) { toast(e.message, 'err'); btn.disabled = false; }
    });
  });
}

function vpnStatusLabel(s) { return s === 'running' ? '已连接' : s === 'starting' ? '连接中' : s === 'error' ? '连接失败' : '未连接'; }

async function refreshCompetitionUsage(competitionID) {
  const box = document.getElementById('comp-usage');
  if (!box) return;
  try {
    const u = await api('/competitions/' + competitionID + '/usage');
    const r = u.remote || {};
    const m = u.model || {};
    box.textContent = '远端 ' + (u.remote_total || 0) + ' 次（列表 ' + (r.list_requests || 0) +
      ' / 启动 ' + (r.start_requests || 0) + ' / 关闭 ' + (r.close_requests || 0) +
      ' / 提交 ' + (r.submit_requests || 0) + '，缓存命中 ' + (r.cache_hits || 0) +
      '）· 模型 ' + (m.estimated_requests_upper_bound || 0) + ' 次';
  } catch (e) { box.textContent = '读取失败'; }
}

function openGuideApplyModal(comp) {
  openModal('<div class="modal-head"><div class="modal-title">解析参赛指南 / 准考证</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="alert">粘贴新版准考证或完整指南。平台会优先采用确定性解析出的 API 地址、Token 请求头、start/submit/close 路径与 flag 格式；不会在这里显示 token。</div>' +
    '<label style="display:block;margin-top:12px">指南正文<textarea class="textarea" id="guide-apply-text" rows="14" placeholder="BENCHMARK_TOKEN: ...&#10;BENCHMARK_BASE_URL: https://...&#10;GET /openapi/v1/challenges ..."></textarea></label></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn" id="guide-apply-parse">仅解析预览</button><button class="btn btn-primary" id="guide-apply-save">解析并应用</button></div>', 'wide');
  const text = function () { return document.getElementById('guide-apply-text').value; };
  document.getElementById('guide-apply-parse').addEventListener('click', async function () {
    try {
      const res = await api('/competitions/' + comp.id + '/guide', { method: 'POST', body: { guide_text: text(), apply: false } });
      const p = res.parsed || {};
      toast('解析：' + (p.api_base || '无 API') + ' · ' + (p.token_header || '无请求头') + ' · 最多 ' + (p.max_concurrent || '?') + ' 路', 'ok');
    } catch (e) { toast(e.message, 'err'); }
  });
  document.getElementById('guide-apply-save').addEventListener('click', async function () {
    if (!text().trim()) { toast('请先粘贴指南', 'err'); return; }
    this.disabled = true;
    try {
      await api('/competitions/' + comp.id + '/guide', { method: 'POST', body: { guide_text: text(), apply: true } });
      toast('已应用新指南与凭证', 'ok');
      closeModal();
      route();
    } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

async function refreshAutopilotStatus(competitionID) {
  const box = document.getElementById('comp-auto-status');
  const startBtn = document.getElementById('comp-auto');
  const stopBtn = document.getElementById('comp-auto-stop');
  if (!box || !startBtn) return;
  try {
    const s = await api('/competitions/' + competitionID + '/autopilot');
    if (s.running) {
      box.textContent = '自动解题 ' + s.done + '/' + s.total + (s.active ? ' · 并发 ' + s.active + '/' + (s.max_concurrent || 3) : '') + (s.current_title ? ' · ' + s.current_title : '');
      startBtn.disabled = true;
      if (stopBtn) stopBtn.style.display = '';
    } else {
      box.textContent = s.total ? '上轮 ' + s.done + '/' + s.total : '';
      startBtn.disabled = false;
      if (stopBtn) stopBtn.style.display = 'none';
    }
    if (s.last_error) box.textContent = box.textContent + ' · ' + s.last_error;
  } catch (e) { /* 赛事页刚创建、状态接口暂不可用时不影响主流程 */ }
}

function compBadge(status) {
  const map = {
    imported: ['待启动', '#94a3b8'], starting: ['启动中', '#22d3ee'], running: ['进行中', '#3b82f6'],
    solving: ['AI 解题', '#a78bfa'], solved: ['已解', '#34d399'], failed: ['失败', '#fb7185']
  };
  const v = map[status] || [status || '未知', '#94a3b8'];
  return '<span class="badge" style="color:' + v[1] + ';border-color:' + v[1] + '55">' + esc(v[0]) + '</span>';
}

function openCompetitionImportModal(manual) {
  openModal('<div class="modal-head"><div class="modal-title">' + (manual ? '手动建赛' : 'AI 导入赛事') + '</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="form-grid">' +
    '<label>赛事名称<input class="input" id="comp-name" placeholder="TSecBench 2026"></label>' +
    '<label>平台<input class="input" id="comp-platform" placeholder="TSecBench" value="TSecBench"></label>' +
    '<label>API Base<input class="input" id="comp-api-base" placeholder="https://..."></label>' +
    '<label>API Token<input class="input" id="comp-api-token" placeholder="可留空，交给 AI 从指南抽取" autocomplete="off"></label>' +
    '<label>赛事网段<input class="input" id="comp-cidr" placeholder="10.0.0.0/8"></label>' +
    '</div>' +
    (manual ? '' : '<div class="alert" style="margin-top:12px">把准考证、参赛指南正文和 .ovpn 贴进来；AI 只做抽取，不会执行命令。建议脱敏个人信息。</div>') +
    '<label style="display:block;margin-top:12px">参赛指南 / 准考证文本<textarea class="textarea" id="comp-guide" rows="7" placeholder="粘贴指南正文，或选择文本文件..."></textarea></label>' +
    '<div style="display:flex;gap:8px;margin-top:6px"><input type="file" id="comp-guide-file" accept=".txt,.md,.json" style="display:none"><button class="btn btn-sm" id="comp-guide-pick">' + icon('file') + ' 选择指南文本</button></div>' +
    '<label style="display:block;margin-top:12px">VPN 配置（.ovpn）<textarea class="textarea mono" id="comp-vpn" rows="6" placeholder="client&#10;remote ..."></textarea></label>' +
    '<div style="display:flex;gap:8px;margin-top:6px"><input type="file" id="comp-vpn-file" accept=".ovpn,.txt" style="display:none"><button class="btn btn-sm" id="comp-vpn-pick">' + icon('file') + ' 选择 .ovpn</button></div>' +
    '</div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="comp-import-ok">' + (manual ? '创建赛事' : 'AI 解析并建赛') + '</button></div>', 'wide');
  const guideFile = document.getElementById('comp-guide-file');
  const vpnFile = document.getElementById('comp-vpn-file');
  document.getElementById('comp-guide-pick').addEventListener('click', function () { guideFile.click(); });
  document.getElementById('comp-vpn-pick').addEventListener('click', function () { vpnFile.click(); });
  guideFile.addEventListener('change', async function () { if (guideFile.files[0]) document.getElementById('comp-guide').value = await readFileText(guideFile.files[0]); });
  vpnFile.addEventListener('change', async function () { if (vpnFile.files[0]) document.getElementById('comp-vpn').value = await readFileText(vpnFile.files[0]); });
  document.getElementById('comp-import-ok').addEventListener('click', async function () {
    const btn = this; btn.disabled = true;
    const body = {
      competition: {
        name: document.getElementById('comp-name').value.trim(), platform: document.getElementById('comp-platform').value.trim(),
        api_base: document.getElementById('comp-api-base').value.trim(), api_token: document.getElementById('comp-api-token').value.trim(),
        cidr: document.getElementById('comp-cidr').value.trim()
      },
      guide_text: document.getElementById('comp-guide').value,
      ticket_text: '',
      vpn_config: document.getElementById('comp-vpn').value
    };
    try {
      let res;
      if (manual) {
        res = await api('/competitions', { method: 'POST', body: Object.assign({}, body.competition, {
          guide_text: body.guide_text, vpn_config: body.vpn_config
        }) });
        res = { competition: res };
      } else {
        res = await api('/competitions/intake', { method: 'POST', body: body });
      }
      closeModal();
      toast(manual ? '赛事已创建' : '赛事已接入', 'ok');
      go('#/competition/' + res.competition.id);
    } catch (e) { toast(e.message, 'err'); btn.disabled = false; }
  });
}

function openVPNModal(comp) {
  openModal('<div class="modal-head"><div class="modal-title">导入赛事 VPN</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="alert">平台会重写配置：去掉 redirect-gateway 和原有 route，只加赛事网段的 route-nopull，避免把服务器 SSH/业务流量带进隧道。</div>' +
    '<label style="display:block;margin-top:10px">OVPN 文本<textarea class="textarea mono" id="vpn-text" rows="10" placeholder="client&#10;remote ..."></textarea></label>' +
    '<div style="display:flex;gap:8px;margin-top:6px"><input type="file" id="vpn-file" accept=".ovpn,.txt" style="display:none"><button class="btn btn-sm" id="vpn-pick">' + icon('file') + ' 选择文件</button></div>' +
    '<div class="form-grid" style="margin-top:10px"><label>只路由网段<input class="input" id="vpn-cidr" value="' + esc(comp.vpn_cidr || '10.0.0.0/8') + '"></label>' +
    '<label>VPN 用户名<input class="input" id="vpn-user" autocomplete="off"></label><label>VPN 密码<input class="input" id="vpn-pass" type="password" autocomplete="off"></label></div>' +
    '</div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="vpn-ok">保存配置</button></div>', 'wide');
  const file = document.getElementById('vpn-file');
  document.getElementById('vpn-pick').addEventListener('click', function () { file.click(); });
  file.addEventListener('change', async function () { if (file.files[0]) document.getElementById('vpn-text').value = await readFileText(file.files[0]); });
  document.getElementById('vpn-ok').addEventListener('click', async function () {
    const btn = this; btn.disabled = true;
    try {
      await api('/competitions/' + comp.id + '/vpn', { method: 'POST', body: {
        name: '赛事 VPN', config: document.getElementById('vpn-text').value,
        cidr: document.getElementById('vpn-cidr').value.trim(),
        username: document.getElementById('vpn-user').value, password: document.getElementById('vpn-pass').value
      } });
      closeModal(); toast('VPN 配置已保存', 'ok'); route();
    } catch (e) { toast(e.message, 'err'); btn.disabled = false; }
  });
}

function openCompetitionAPIModal(comp) {
  openModal('<div class="modal-head"><div class="modal-title">赛事接口设置</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="form-grid">' +
    '<label>API Base<input class="input" id="api-base" value="' + esc(comp.api_base || '') + '"></label>' +
    '<label>Token<input class="input" id="api-token" type="password" placeholder="' + (comp.api_token_set ? '已配置，留空不修改' : '未配置') + '" autocomplete="off"></label>' +
    '<label>Token Header<input class="input" id="api-header" value="' + esc(comp.token_header || 'Authorization') + '"></label>' +
    '<label>Token Prefix<input class="input" id="api-prefix" value="' + esc(comp.token_prefix || 'Bearer') + '"></label>' +
    '<label>题目列表 Path<input class="input" id="api-list" value="' + esc(comp.list_path || '') + '" placeholder="/api/challenges"></label>' +
    '<label>启动容器 Path<input class="input" id="api-start" value="' + esc(comp.start_path || '') + '" placeholder="/api/challenges/{challenge_id}/start"></label>' +
    '<label>提交 flag Path<input class="input" id="api-submit" value="' + esc(comp.submit_path || '') + '" placeholder="/api/submit"></label>' +
    '<label>提交 Method<input class="input" id="api-method" value="' + esc(comp.submit_method || 'POST') + '"></label>' +
    '<label>Content-Type<input class="input" id="api-ctype" value="' + esc(comp.submit_content_type || 'application/json') + '"></label>' +
    '<label>flag 格式<input class="input" id="api-flag" value="' + esc(comp.flag_format || 'flag{...}') + '"></label>' +
    '</div><label style="display:block;margin-top:10px">提交 Body 模板<textarea class="textarea mono" id="api-body" rows="3">' + esc(comp.submit_body || '{"challenge_id":"{{challenge_id}}","flag":"{{flag}}"}') + '</textarea></label>' +
    '<div class="form-grid" style="margin-top:10px"><label>成功字段<input class="input" id="api-success-field" value="' + esc(comp.submit_success_field || '') + '" placeholder="success"></label><label>成功值<input class="input" id="api-success-value" value="' + esc(comp.submit_success_value || '') + '" placeholder="true"></label></div>' +
    '</div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="api-ok">保存</button></div>', 'wide');
  document.getElementById('api-ok').addEventListener('click', async function () {
    const btn = this; btn.disabled = true;
    const body = {
      api_base: document.getElementById('api-base').value.trim(),
      token_header: document.getElementById('api-header').value.trim(), token_prefix: document.getElementById('api-prefix').value.trim(),
      list_path: document.getElementById('api-list').value.trim(), start_path: document.getElementById('api-start').value.trim(),
      submit_path: document.getElementById('api-submit').value.trim(), submit_method: document.getElementById('api-method').value.trim(),
      submit_content_type: document.getElementById('api-ctype').value.trim(), flag_format: document.getElementById('api-flag').value.trim(),
      submit_body: document.getElementById('api-body').value.trim(), submit_success_field: document.getElementById('api-success-field').value.trim(),
      submit_success_value: document.getElementById('api-success-value').value.trim()
    };
    const token = document.getElementById('api-token').value.trim();
    if (token) body.api_token = token;
    try { await api('/competitions/' + comp.id, { method: 'PUT', body: body }); closeModal(); toast('赛事接口已更新', 'ok'); route(); }
    catch (e) { toast(e.message, 'err'); btn.disabled = false; }
  });
}

function openChallengeModal(comp) {
  openModal('<div class="modal-head"><div class="modal-title">手动添加题目</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="form-grid"><label>题目名<input class="input" id="ch-title"></label><label>外部 ID<input class="input" id="ch-ext" placeholder="可留空"></label>' +
    '<label>目标地址<input class="input" id="ch-target" placeholder="http://10.0.100.58 或 10.0.100.58:8080"></label><label>分值<input class="input" id="ch-points" type="number" value="200"></label>' +
    '<label>分类<input class="input" id="ch-category" placeholder="web/pwn/misc"></label><label>难度<input class="input" id="ch-diff" placeholder="easy"></label></div>' +
    '<label style="display:block;margin-top:10px">题面<textarea class="textarea" id="ch-desc" rows="4"></textarea></label></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="ch-ok">添加</button></div>', 'wide');
  document.getElementById('ch-ok').addEventListener('click', async function () {
    const btn = this; btn.disabled = true;
    try {
      await api('/competitions/' + comp.id + '/challenges', { method: 'POST', body: {
        title: document.getElementById('ch-title').value.trim(), external_id: document.getElementById('ch-ext').value.trim(),
        target: document.getElementById('ch-target').value.trim(), points: Number(document.getElementById('ch-points').value || 0),
        category: document.getElementById('ch-category').value.trim(), difficulty: document.getElementById('ch-diff').value.trim(),
        description: document.getElementById('ch-desc').value.trim()
      } });
      closeModal(); toast('题目已添加', 'ok'); route();
    } catch (e) { toast(e.message, 'err'); btn.disabled = false; }
  });
}

function openFlagModal(challengeID) {
  openModal('<div class="modal-head"><div class="modal-title">提交 flag</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><label style="display:block">flag<input class="input mono" id="flag-value" placeholder="flag{...}" autocomplete="off"></label></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="flag-ok">提交</button></div>');
  document.getElementById('flag-ok').addEventListener('click', async function () {
    const btn = this; btn.disabled = true;
    try {
      const sub = await api('/challenges/' + challengeID + '/submit', { method: 'POST', body: { flag: document.getElementById('flag-value').value.trim() } });
      toast('提交结果：' + sub.verdict + ' · ' + (sub.message || ''), sub.verdict === 'accepted' ? 'ok' : 'err');
      closeModal(); route();
    } catch (e) { toast(e.message, 'err'); btn.disabled = false; }
  });
}

function readFileText(file) {
  return new Promise(function (resolve, reject) {
    const reader = new FileReader();
    reader.onload = function () { resolve(reader.result || ''); };
    reader.onerror = reject;
    reader.readAsText(file);
  });
}

async function pageChat(id) {
  setCrumb('AI 助手', 'AI COPILOT');
  const view = document.getElementById('view');
  view.innerHTML = loadingHTML();
  const results = await Promise.all([api('/conversations'), api('/providers'), api('/projects')]);
  state.chat.conversations = results[0] || [];
  state.chat.providers = results[1] || [];
  state.chat.projects = results[2] || [];
  state.projects = state.chat.projects;
  state.chat.running = false;
  state.chat.runId = null;
  state.chat.streamEl = null;
  state.chat.streamText = '';
  state.chat.attachments = [];
  let current = null, messages = [];
  if (id) {
    try {
      const data = await api('/conversations/' + id);
      current = data.conversation;
      messages = data.messages || [];
    } catch (e) { toast('对话不存在或已删除', 'err'); }
  }
  if (!current && state.chat.conversations.length) {
    try {
      const data = await api('/conversations/' + state.chat.conversations[0].id);
      current = data.conversation;
      messages = data.messages || [];
    } catch (e) {}
  }
  state.chat.current = current;
  state.chat.messages = messages;
  renderChatShell();
}

function renderChatShell() {
  const c = state.chat.current;
  const providers = state.chat.providers;
  const projects = state.chat.projects;
  const providerID = c && c.provider_id ? c.provider_id : ((providers.find(function (p) { return p.enabled; }) || providers[0] || {}).id || '');
  const projectID = c ? c.project_id : '';
  const view = document.getElementById('view');
  view.innerHTML = '<div class="chat-page">' +
    '<aside class="chat-side">' +
      '<div class="chat-side-head"><div class="title">对话</div><button class="btn btn-sm btn-primary" id="chat-new">' + icon('plus') + ' 新对话</button></div>' +
      '<div class="chat-conv-list" id="chat-conv-list">' + chatConversationList() + '</div>' +
    '</aside>' +
    '<section class="chat-main">' +
      '<div class="chat-toolbar">' +
        '<div class="chat-title">' + esc(c ? c.title : '新对话') + '</div>' +
        '<select class="select" id="chat-provider" title="模型端点">' + (providers.length ? providers.map(function (p) {
          return '<option value="' + esc(p.id) + '" ' + (p.id === providerID ? 'selected' : '') + '>' + esc(p.name) + ' · ' + esc(p.model) + '</option>';
        }).join('') : '<option value="">未配置模型</option>') + '</select>' +
        '<select class="select" id="chat-project" title="项目上下文">' +
          '<option value="">不绑定项目</option>' + projects.map(function (p) {
            return '<option value="' + esc(p.id) + '" ' + (p.id === projectID ? 'selected' : '') + '>' + esc(p.name) + '</option>';
          }).join('') +
        '</select>' +
        '<span class="chat-status" id="chat-status">就绪</span>' +
        (c ? '<button class="btn btn-icon" id="chat-delete" title="删除对话">' + icon('trash') + '</button>' : '') +
      '</div>' +
      '<div class="chat-messages" id="chat-messages">' + chatMessagesHTML() + '</div>' +
      '<div id="chat-attach-list" style="display:flex;flex-wrap:wrap;gap:6px;padding:0 14px"></div>' +
      '<div class="chat-composer">' +
        '<input type="file" id="chat-file" multiple accept=".ovpn,.txt,.md,.json,.pdf" style="display:none">' +
        '<button class="btn btn-icon" id="chat-attach" title="上传准考证/指南/OVPN">' + icon('file') + '</button>' +
        '<textarea id="chat-input" rows="1" placeholder="问点什么，或上传准考证/指南/.ovpn 让 AI 建赛。Enter 发送，Shift+Enter 换行。"></textarea>' +
        '<button class="btn btn-primary" id="chat-send">' + icon('send') + ' 发送</button>' +
      '</div>' +
      '<div class="chat-hint">指令：<code>/projects</code> <code>/competition list</code> <code>/findings</code> <code>/scan &lt;项目ID&gt;</code> <code>/help</code> · 自然语言对话不会自动执行扫描</div>' +
    '</section>' +
  '</div>';
  bindChat();
}

function chatConversationList() {
  if (!state.chat.conversations.length) return '<div class="chat-empty" style="padding:24px 10px;font-size:12px">暂无对话</div>';
  const cur = state.chat.current;
  return state.chat.conversations.map(function (c) {
    return '<button class="chat-conv ' + (cur && cur.id === c.id ? 'active' : '') + '" data-conv="' + esc(c.id) + '"><b>' + esc(c.title || '新对话') + '</b><span>' + (c.message_count || 0) + ' 条 · ' + relTime(c.updated_at) + '</span></button>';
  }).join('');
}

function chatMessagesHTML() {
  if (!state.chat.messages.length) {
    return '<div class="chat-empty"><b>黯穹 AI 助手</b>可以结合项目态势回答问题、解释漏洞，或用指令下发扫描。<div class="chat-suggest">' +
      '<button data-suggest="/help">查看指令</button>' +
      '<button data-suggest="总结当前项目的攻击面和高危漏洞。">总结项目风险</button>' +
      '<button data-suggest="给我一个针对当前项目的下一步验证建议。">下一步建议</button>' +
    '</div></div>';
  }
  return state.chat.messages.map(function (m) {
    return chatMessageHTML(m.role, m.content);
  }).join('');
}

function chatMessageHTML(role, content, streaming) {
  const user = role === 'user';
  return '<div class="chat-msg ' + (user ? 'user' : 'assistant') + '">' +
    '<div class="chat-avatar">' + (user ? '我' : icon('spark')) + '</div>' +
    '<div class="chat-bubble ' + (streaming ? 'streaming' : '') + '">' + (user ? esc(content) : '<div class="md">' + mdRender(content || '') + '</div>') + '</div>' +
  '</div>';
}

function bindChat() {
  const c = state.chat.current;
  document.getElementById('chat-new').addEventListener('click', newChatConversation);
  bindChatConversationItems();
  const prov = document.getElementById('chat-provider');
  if (prov) prov.addEventListener('change', async function () {
    if (!state.chat.current) return;
    try {
      const updated = await api('/conversations/' + state.chat.current.id, { method: 'PUT', body: { provider_id: prov.value } });
      state.chat.current = updated;
      toast('已切换模型', 'ok');
    } catch (e) { toast(e.message, 'err'); }
  });
  const proj = document.getElementById('chat-project');
  if (proj) proj.addEventListener('change', async function () {
    if (!state.chat.current) return;
    try {
      const updated = await api('/conversations/' + state.chat.current.id, { method: 'PUT', body: { project_id: proj.value } });
      state.chat.current = updated;
      toast('已切换项目上下文', 'ok');
    } catch (e) { toast(e.message, 'err'); }
  });
  const del = document.getElementById('chat-delete');
  if (del) del.addEventListener('click', function () {
    confirmAction('删除对话', '删除后对话记录不可恢复。', '确认删除', async function () {
      await api('/conversations/' + state.chat.current.id, { method: 'DELETE' });
      toast('对话已删除', 'ok');
      go('#/chat');
    });
  });
  const send = document.getElementById('chat-send');
  const input = document.getElementById('chat-input');
  const fileInput = document.getElementById('chat-file');
  const attachBtn = document.getElementById('chat-attach');
  if (attachBtn && fileInput) {
    attachBtn.addEventListener('click', function () { fileInput.click(); });
    fileInput.addEventListener('change', async function () {
      for (const file of Array.from(fileInput.files || [])) {
        if (file.size > 2 * 1024 * 1024) { toast(file.name + ' 超过 2MB', 'err'); continue; }
        try {
          const conv = await ensureChatConversationForUpload();
          const content = await readFileText(file);
          const a = await api('/conversations/' + conv.id + '/attachments', { method: 'POST', body: { name: file.name, content: content } });
          state.chat.attachments.push(a);
        } catch (e) { toast('上传失败：' + e.message, 'err'); }
      }
      fileInput.value = '';
      renderChatAttachments();
    });
  }
  renderChatAttachments();
  if (send) send.addEventListener('click', sendChatMessage);
  if (input) {
    input.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendChatMessage(); }
    });
    input.addEventListener('input', function () {
      input.style.height = 'auto';
      input.style.height = Math.min(input.scrollHeight, 150) + 'px';
    });
  }
  document.querySelectorAll('[data-suggest]').forEach(function (b) {
    b.addEventListener('click', function () {
      if (input) { input.value = b.getAttribute('data-suggest'); input.focus(); }
    });
  });
  if (c) setTimeout(function () { if (input) input.focus(); }, 30);
}

async function ensureChatConversationForUpload() {
  if (state.chat.current) return state.chat.current;
  const p = (state.chat.providers.find(function (x) { return x.enabled; }) || state.chat.providers[0] || {});
  const c = await api('/conversations', { method: 'POST', body: { title: '赛事导入', provider_id: p.id || '' } });
  state.chat.current = c;
  state.chat.conversations.unshift(c);
  if (location.hash !== '#/chat/' + c.id) history.replaceState(null, '', '#/chat/' + c.id);
  const title = document.querySelector('.chat-toolbar .chat-title');
  if (title) title.textContent = c.title;
  return c;
}

function renderChatAttachments() {
  const box = document.getElementById('chat-attach-list');
  if (!box) return;
  const list = state.chat.attachments || [];
  box.innerHTML = list.map(function (a, i) {
    return '<span class="badge" style="display:inline-flex;align-items:center;gap:6px;padding:4px 8px">' + icon(a.kind === 'vpn' ? 'globe' : 'file') + esc(a.name) +
      '<button data-attach-remove="' + i + '" style="border:0;background:none;color:var(--muted);cursor:pointer;padding:0">' + icon('x') + '</button></span>';
  }).join('');
  box.querySelectorAll('[data-attach-remove]').forEach(function (b) {
    b.addEventListener('click', function () {
      state.chat.attachments.splice(Number(b.getAttribute('data-attach-remove')), 1);
      renderChatAttachments();
    });
  });
}

async function newChatConversation() {
  try {
    if (!state.chat.providers || !state.chat.providers.length) state.chat.providers = await api('/providers');
    if (!state.chat.projects || !state.chat.projects.length) state.chat.projects = await api('/projects');
    const p = state.chat.providers.find(function (x) { return x.enabled; }) || state.chat.providers[0];
    const c = await api('/conversations', { method: 'POST', body: { title: '新对话', provider_id: p ? p.id : '' } });
    state.chat.conversations.unshift(c);
    go('#/chat/' + c.id);
  } catch (e) { toast(e.message, 'err'); }
}

async function sendChatMessage() {
  if (state.chat.running) { toast('上一条回答还在生成', 'err'); return; }
  const input = document.getElementById('chat-input');
  const content = input ? input.value.trim() : '';
  const attachments = state.chat.attachments || [];
  if (!content && !attachments.length) return;
  if (!state.chat.providers.length && !attachments.length) { toast('请先在「模型与设置」添加模型端点', 'err'); return; }
  if (input) { input.value = ''; input.style.height = 'auto'; }
  let c = state.chat.current;
  try {
    if (!c) {
      const p = state.chat.providers.find(function (x) { return x.enabled; }) || state.chat.providers[0];
      c = await api('/conversations', { method: 'POST', body: { title: chatShortTitle(content || '赛事导入'), provider_id: p ? p.id : '' } });
      state.chat.current = c;
      state.chat.conversations.unshift(c);
      if (location.hash !== '#/chat/' + c.id) history.replaceState(null, '', '#/chat/' + c.id);
      renderChatShell();
    }
    const shown = content || '请读取附件并处理';
    state.chat.messages.push({ id: 0, role: 'user', content: shown, created_at: new Date().toISOString() });
    appendChatDOM('user', shown);
    state.chat.running = true;
    setChatStatus('AI 正在生成…');
    const res = await api('/conversations/' + c.id + '/messages', { method: 'POST', body: { content: content, attachment_ids: attachments.map(function (a) { return a.id; }) } });
    state.chat.attachments = [];
    renderChatAttachments();
    if (res.status === 'done') {
      state.chat.running = false;
      state.chat.messages.push(res.message);
      if (content.trim() === '/clear') {
        state.chat.messages = [res.message];
        document.getElementById('chat-messages').innerHTML = chatMessagesHTML();
      } else {
        appendChatDOM('assistant', res.message.content, res.message.id);
      }
      setChatStatus('就绪');
      refreshChatConversations();
      return;
    }
    state.chat.runId = res.run_id;
    setChatStatus('AI 正在生成…');
    const bubble = appendChatDOM('assistant', '', null, true);
    state.chat.streamEl = bubble;
    state.chat.streamText = '';
  } catch (e) {
    state.chat.running = false;
    setChatStatus('出错');
    appendChatDOM('assistant', '请求失败：' + e.message, null);
    toast(e.message, 'err');
  }
}

function appendChatDOM(role, content, id, streaming) {
  const box = document.getElementById('chat-messages');
  if (!box) return null;
  const empty = box.querySelector('.chat-empty');
  if (empty) empty.remove();
  const wrap = document.createElement('div');
  wrap.className = 'chat-msg ' + (role === 'user' ? 'user' : 'assistant');
  wrap.innerHTML = '<div class="chat-avatar">' + (role === 'user' ? '我' : icon('spark')) + '</div>' +
    '<div class="chat-bubble ' + (streaming ? 'streaming' : '') + '">' + (role === 'user' ? esc(content) : '<div class="md">' + mdRender(content || '') + '</div>') + '</div>';
  box.appendChild(wrap);
  box.scrollTop = box.scrollHeight;
  return wrap.querySelector('.chat-bubble');
}

function setChatStatus(text) {
  const el = document.getElementById('chat-status');
  if (el) el.textContent = text;
}

function handleChatEvent(data) {
  if (!data || state.route.page !== 'chat') return;
  const c = state.chat.current;
  if (!c || data.conversation_id !== c.id) return;
  if (data.status === 'delta') {
    if (!state.chat.streamEl) {
      state.chat.streamEl = appendChatDOM('assistant', '', null, true);
      state.chat.streamText = '';
    }
    state.chat.streamText += data.delta || '';
    state.chat.streamEl.innerHTML = '<div class="md">' + mdRender(state.chat.streamText) + '</div>';
    const box = document.getElementById('chat-messages');
    if (box) box.scrollTop = box.scrollHeight;
    return;
  }
  if (data.status === 'done' && data.message) {
    state.chat.running = false;
    state.chat.streamEl = null;
    state.chat.streamText = '';
    setChatStatus('就绪');
    const existing = state.chat.messages.some(function (m) { return m.id === data.message.id; });
    if (!existing) state.chat.messages.push(data.message);
    const box = document.getElementById('chat-messages');
    if (box) {
      box.innerHTML = chatMessagesHTML();
      box.scrollTop = box.scrollHeight;
    }
    refreshChatConversations();
    return;
  }
  if (data.status === 'error') {
    state.chat.running = false;
    state.chat.streamEl = null;
    setChatStatus('出错');
    appendChatDOM('assistant', '模型调用失败：' + (data.error || '未知错误'), null);
  }
}

async function refreshChatConversations() {
  try {
    state.chat.conversations = await api('/conversations');
    const list = document.getElementById('chat-conv-list');
    if (list) { list.innerHTML = chatConversationList(); bindChatConversationItems(); }
    const cur = state.chat.current;
    if (cur) {
      const fresh = state.chat.conversations.find(function (x) { return x.id === cur.id; });
      if (fresh && fresh.title) {
        state.chat.current.title = fresh.title;
        const title = document.querySelector('.chat-toolbar .chat-title');
        if (title) title.textContent = fresh.title;
      }
    }
  } catch (e) {}
}

function chatShortTitle(s) {
  s = s.replace(/\s+/g, ' ').trim();
  return s.length > 32 ? s.slice(0, 32) + '…' : s;
}

function bindChatConversationItems() {
  document.querySelectorAll('[data-conv]').forEach(function (b) {
    b.addEventListener('click', function () { go('#/chat/' + b.getAttribute('data-conv')); });
  });
}

/* ---------------- settings / audit ---------------- */

async function pageSettings(tab) {
  state.settingsTab = tab || 'providers';
  setCrumb('模型与设置', 'SETTINGS');
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">CONFIGURATION</div><h1>模型与设置</h1><div class="sub">管理 AI 模型、外部工具与平台策略。</div></div></div>' +
    '<div class="subnav">' + [['providers', '模型端点'], ['tools', '工具链'], ['platform', '平台信息']].map(function (t) { return '<a class="tab ' + (state.settingsTab === t[0] ? 'active' : '') + '" href="#/settings/' + t[0] + '">' + t[1] + '</a>'; }).join('') + '</div><div id="settings-content">' + loadingHTML() + '</div></div>';
  if (state.settingsTab === 'providers') await settingsProviders();
  else if (state.settingsTab === 'tools') await settingsTools();
  else await settingsPlatform();
}

async function settingsProviders() {
  const providers = await api('/providers');
  const box = document.getElementById('settings-content');
  if (!box) return;
  const kindLabel = function (k) { return { openai: 'OpenAI 兼容', anthropic: 'Anthropic', gemini: 'Gemini' }[k] || 'OpenAI 兼容'; };
  box.innerHTML = '<div class="toolbar"><span class="muted small">支持 OpenAI 兼容、Anthropic Messages、Google Gemini 三类协议；兼容 DeepSeek / Kimi / 通义 / 智谱 / OpenRouter / Ollama 等</span><span class="spacer"></span><button class="btn btn-primary" id="provider-add">' + icon('plus') + ' 添加模型</button></div>' +
    '<div class="card"><div class="card-body">' + (providers.length ? '<div class="provider-list">' + providers.map(function (p) {
      const local = /(^https?:\/\/)(127\.0\.0\.1|localhost)(:|\/)/.test(p.base_url);
      const keyBadge = p.has_key ? '<span class="badge badge-cyan">已配置密钥</span>' : ((local && (p.kind || 'openai') === 'openai') ? '<span class="badge badge-ghost">本地 · 无需密钥</span>' : '<span class="badge status-failed">缺少密钥</span>');
      return '<div class="provider-row"><div class="p-main"><div class="p-name">' + esc(p.name) + ' ' + (p.enabled ? '<span class="badge status-done">启用</span>' : '<span class="badge badge-ghost">停用</span>') + '<span class="badge badge-violet">' + esc(kindLabel(p.kind)) + '</span>' + keyBadge + '</div>' +
        '<div class="p-meta">' + esc(p.base_url) + ' · ' + esc(p.model) + ' · temp ' + p.temperature + '</div></div><div class="p-actions"><button class="btn btn-sm" data-ptest="' + esc(p.id) + '">测试</button><button class="btn btn-sm" data-pedit="' + esc(p.id) + '">编辑</button><button class="btn btn-sm btn-danger" data-pdel="' + esc(p.id) + '">删除</button></div></div>';
    }).join('') + '</div>' : emptyBlock('还没有模型端点', '添加一个云端 API 或本地 Ollama 端点即可启用 AI 对话与研判', 'cpu')) + '</div></div>' +
    '<div class="info-note mt-16">协议示例：OpenAI 兼容 <span class="mono">https://api.deepseek.com/v1</span>；Anthropic <span class="mono">https://api.anthropic.com</span>；Gemini <span class="mono">https://generativelanguage.googleapis.com</span>；本地 Ollama <span class="mono">http://127.0.0.1:11434/v1</span>。密钥使用 AES-GCM 加密存储，不会回显。</div>';
  document.getElementById('provider-add').addEventListener('click', function () { openProviderModal(null); });
  box.querySelectorAll('[data-pedit]').forEach(function (b) { b.addEventListener('click', function () { openProviderModal(providers.find(function (x) { return x.id === b.getAttribute('data-pedit'); })); }); });
  box.querySelectorAll('[data-pdel]').forEach(function (b) {
    b.addEventListener('click', function () {
      const p = providers.find(function (x) { return x.id === b.getAttribute('data-pdel'); });
      confirmAction('删除模型端点', '删除后使用该端点的 AI 研判将不可用。', '确认删除', async function () { await api('/providers/' + p.id, { method: 'DELETE' }); toast('已删除', 'ok'); settingsProviders(); });
    });
  });
  box.querySelectorAll('[data-ptest]').forEach(function (b) {
    b.addEventListener('click', async function () {
      b.disabled = true; b.innerHTML = '<span class="spinner"></span>';
      try {
        const r = await api('/providers/' + b.getAttribute('data-ptest') + '/test', { method: 'POST' });
        toast(r.ok ? '连接成功，模型可用' : ('连接失败：' + r.error), r.ok ? 'ok' : 'err');
      } catch (e) { toast(e.message, 'err'); }
      b.disabled = false; b.textContent = '测试';
    });
  });
}

const PROVIDER_PRESETS = [
  { label: '本地 Ollama · Qwen2.5 3B（当前可用）', kind: 'openai', name: 'Ollama · Qwen2.5 3B', url: 'http://127.0.0.1:11434/v1', model: 'qwen2.5:3b' },
  { label: '本地 Ollama · Qwen3 4B（需先 pull）', kind: 'openai', name: 'Ollama · Qwen3 4B', url: 'http://127.0.0.1:11434/v1', model: 'qwen3:4b' },
  { label: 'OpenAI · GPT-4o mini', kind: 'openai', name: 'OpenAI GPT-4o mini', url: 'https://api.openai.com/v1', model: 'gpt-4o-mini' },
  { label: 'DeepSeek · deepseek-chat', kind: 'openai', name: 'DeepSeek', url: 'https://api.deepseek.com/v1', model: 'deepseek-chat' },
  { label: 'Moonshot Kimi', kind: 'openai', name: 'Moonshot Kimi', url: 'https://api.moonshot.cn/v1', model: 'moonshot-v1-8k' },
  { label: 'Qwen · DashScope 兼容模式', kind: 'openai', name: 'Qwen DashScope', url: 'https://dashscope.aliyuncs.com/compatible-mode/v1', model: 'qwen-plus' },
  { label: '智谱 GLM-4-Flash', kind: 'openai', name: 'Zhipu GLM', url: 'https://open.bigmodel.cn/api/paas/v4', model: 'glm-4-flash' },
  { label: 'SiliconFlow', kind: 'openai', name: 'SiliconFlow', url: 'https://api.siliconflow.cn/v1', model: 'Qwen/Qwen2.5-7B-Instruct' },
  { label: 'OpenRouter', kind: 'openai', name: 'OpenRouter', url: 'https://openrouter.ai/api/v1', model: 'openai/gpt-4o-mini' },
  { label: 'Groq', kind: 'openai', name: 'Groq', url: 'https://api.groq.com/openai/v1', model: 'llama-3.1-8b-instant' },
  { label: 'Anthropic · Claude', kind: 'anthropic', name: 'Anthropic Claude', url: 'https://api.anthropic.com', model: 'claude-3-5-sonnet-latest' },
  { label: 'Google · Gemini', kind: 'gemini', name: 'Google Gemini', url: 'https://generativelanguage.googleapis.com', model: 'gemini-2.0-flash' }
];

function openProviderModal(p) {
  const isEdit = !!p;
  const kind = (p && p.kind) || 'openai';
  openModal('<div class="modal-head"><div class="modal-title">' + (isEdit ? '编辑模型端点' : '添加模型端点') + '</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
    '<div class="modal-body"><div class="form-grid">' +
      '<div class="field full"><label>快速预设</label><select class="select" id="pr-preset"><option value="-1">自定义 / 手动填写</option>' + PROVIDER_PRESETS.map(function (x, i) { return '<option value="' + i + '">' + esc(x.label) + '</option>'; }).join('') + '</select></div>' +
      '<div class="field"><label>协议</label><select class="select" id="pr-kind"><option value="openai" ' + (kind === 'openai' ? 'selected' : '') + '>OpenAI 兼容</option><option value="anthropic" ' + (kind === 'anthropic' ? 'selected' : '') + '>Anthropic Messages</option><option value="gemini" ' + (kind === 'gemini' ? 'selected' : '') + '>Google Gemini</option></select></div>' +
      '<div class="field"><label>显示名称</label><input class="input" id="pr-name" value="' + esc(p ? p.name : '') + '" placeholder="DeepSeek V3"></div>' +
      '<div class="field"><label>模型 ID</label><input class="input mono" id="pr-model" value="' + esc(p ? p.model : '') + '" placeholder="deepseek-chat"></div>' +
      '<div class="field full"><label>Base URL</label><input class="input mono" id="pr-url" value="' + esc(p ? p.base_url : '') + '" placeholder="https://api.deepseek.com/v1"></div>' +
      '<div class="field full"><label>API Key</label><input class="input mono" id="pr-key" type="password" placeholder="' + (isEdit ? '留空则保持原密钥不变' : 'sk-...（Ollama 本地端点可留空）') + '"></div>' +
      '<div class="field"><label>温度</label><input class="input" id="pr-temp" type="number" step="0.1" min="0" max="2" value="' + (p ? p.temperature : 0.3) + '"></div>' +
      '<div class="field"><label>启用</label><label class="check"><input type="checkbox" id="pr-enabled" ' + (!p || p.enabled ? 'checked' : '') + '><span class="t">允许 AI 使用此端点</span></label></div>' +
    '</div><div class="info-note mt-16">OpenAI 兼容走 <span class="mono">/chat/completions</span>；Anthropic 走 <span class="mono">/v1/messages</span>；Gemini 走 <span class="mono">/v1beta/models/&lt;model&gt;:generateContent</span>。测试按钮会发送一条最小请求验证协议与密钥。</div></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="pr-save">' + (isEdit ? '保存' : '添加') + '</button></div>');
  const preset = document.getElementById('pr-preset');
  preset.addEventListener('change', function () {
    const idx = parseInt(preset.value, 10);
    if (isNaN(idx) || idx < 0) return;
    const x = PROVIDER_PRESETS[idx];
    if (!x) return;
    document.getElementById('pr-kind').value = x.kind;
    document.getElementById('pr-name').value = x.name;
    document.getElementById('pr-url').value = x.url;
    document.getElementById('pr-model').value = x.model;
  });
  document.getElementById('pr-save').addEventListener('click', async function () {
    const body = {
      name: document.getElementById('pr-name').value.trim(),
      kind: document.getElementById('pr-kind').value,
      model: document.getElementById('pr-model').value.trim(),
      base_url: document.getElementById('pr-url').value.trim(),
      api_key: document.getElementById('pr-key').value.trim(),
      temperature: parseFloat(document.getElementById('pr-temp').value) || 0.3,
      enabled: document.getElementById('pr-enabled').checked
    };
    if (!body.name || !body.model || !body.base_url) { toast('请填写名称、模型 ID 与 Base URL', 'err'); return; }
    this.disabled = true;
    try {
      await api(isEdit ? '/providers/' + p.id : '/providers', { method: isEdit ? 'PUT' : 'POST', body: body });
      closeModal(); toast(isEdit ? '模型端点已更新' : '模型端点已添加', 'ok'); settingsProviders();
    } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

async function settingsTools() {
  const results = await Promise.all([api('/tools'), api('/settings')]);
  const tools = results[0].tools || [], docker = results[0].docker || {}, settings = results[1].settings || {};
  const box = document.getElementById('settings-content');
  if (!box) return;
  box.innerHTML = '<div class="two-col"><div class="card"><div class="card-head"><div class="card-title">' + icon('terminal') + ' 外部工具链</div><span class="tiny muted">自动检测 PATH</span></div><div class="card-body tight"><div class="table-wrap"><table class="table"><thead><tr><th>工具</th><th>状态</th><th>路径</th></tr></thead><tbody>' +
    tools.map(function (t) { return '<tr><td class="cell-title">' + esc(t.name) + '</td><td>' + (t.available ? '<span class="badge status-done">可用</span>' : '<span class="badge badge-ghost">未安装</span>') + '</td><td class="mono small muted truncate" style="max-width:260px">' + esc(t.path || '—') + '</td></tr>'; }).join('') +
    '<tr><td class="cell-title">Docker</td><td>' + (docker.available ? '<span class="badge status-done">可用</span>' : '<span class="badge status-failed">不可用</span>') + '</td><td class="mono small muted">' + esc(docker.version || docker.error || '—') + '</td></tr>' +
    '</tbody></table></div></div></div>' +
    '<div class="card"><div class="card-head"><div class="card-title">' + icon('settings') + ' 工具路径与扫描默认值</div></div><div class="card-body"><div class="form-grid">' +
      '<div class="field"><label>Nuclei 路径</label><input class="input mono" id="s-nuclei" value="' + esc(settings.nuclei_path || '') + '" placeholder="/usr/local/bin/nuclei"></div>' +
      '<div class="field"><label>Nmap 路径</label><input class="input mono" id="s-nmap" value="' + esc(settings.nmap_path || '') + '" placeholder="/usr/bin/nmap"></div>' +
      '<div class="field"><label>httpx 路径</label><input class="input mono" id="s-httpx" value="' + esc(settings.httpx_path || '') + '" placeholder="/usr/local/bin/httpx"></div>' +
      '<div class="field"><label>ffuf 路径</label><input class="input mono" id="s-ffuf" value="' + esc(settings.ffuf_path || '') + '" placeholder="/usr/local/bin/ffuf"></div>' +
      '<div class="field"><label>默认强度</label><select class="select" id="s-intensity"><option value="quiet" ' + (settings.default_intensity === 'quiet' ? 'selected' : '') + '>安静</option><option value="normal" ' + (!settings.default_intensity || settings.default_intensity === 'normal' ? 'selected' : '') + '>标准</option><option value="aggressive" ' + (settings.default_intensity === 'aggressive' ? 'selected' : '') + '>激进</option></select></div>' +
      '<div class="field"><label>默认端口策略</label><input class="input mono" id="s-ports" value="' + esc(settings.default_ports || 'top') + '" placeholder="top / 80,443,8000-8100"></div>' +
      '<div class="field"><label>Planner 绑定</label><input class="input mono" id="s-role-planner" value="' + esc(settings['ai.role.planner'] || '') + '" placeholder="模型名称或端点 ID，留空=全部"></div>' +
      '<div class="field"><label>Executor 绑定</label><input class="input mono" id="s-role-executor" value="' + esc(settings['ai.role.executor'] || '') + '" placeholder="便宜模型，留空=全部"></div>' +
      '<div class="field"><label>Summarizer 绑定</label><input class="input mono" id="s-role-summarizer" value="' + esc(settings['ai.role.summarizer'] || '') + '" placeholder="摘要模型，留空=全部"></div>' +
    '</div><div class="mt-16"><button class="btn btn-primary" id="s-save">保存设置</button></div></div></div></div>' +
    '<div class="info-note mt-16">Nuclei 为可选增强：安装后平台会自动调用官方模板；未安装时仍可使用内置 28 个检查项。当前端口 / HTTP / 路径扫描由内置引擎完成，Nmap / httpx / ffuf 字段为后续适配预留；工具路径留空时自动从 PATH 查找。</div>';
  document.getElementById('s-save').addEventListener('click', async function () {
    const body = {
      nuclei_path: document.getElementById('s-nuclei').value.trim(),
      nmap_path: document.getElementById('s-nmap').value.trim(),
      httpx_path: document.getElementById('s-httpx').value.trim(),
      ffuf_path: document.getElementById('s-ffuf').value.trim(),
      default_intensity: document.getElementById('s-intensity').value,
      default_ports: document.getElementById('s-ports').value.trim(),
      'ai.role.planner': document.getElementById('s-role-planner').value.trim(),
      'ai.role.executor': document.getElementById('s-role-executor').value.trim(),
      'ai.role.summarizer': document.getElementById('s-role-summarizer').value.trim()
    };
    this.disabled = true;
    try { await api('/settings', { method: 'PUT', body: body }); toast('设置已保存', 'ok'); } catch (e) { toast(e.message, 'err'); }
    this.disabled = false;
  });
}

async function settingsPlatform() {
  const info = await api('/settings');
  const box = document.getElementById('settings-content');
  if (!box) return;
  box.innerHTML = '<div class="two-col"><div class="card"><div class="card-head"><div class="card-title">' + icon('cpu') + ' 平台信息</div></div><div class="card-body"><dl class="kv"><dt>产品</dt><dd>黯穹 ANQIONG</dd><dt>版本</dt><dd>' + esc(info.version) + '</dd><dt>数据目录</dt><dd>' + esc(info.data_dir) + '</dd><dt>当前账号</dt><dd>' + esc(state.user.username) + '（' + (state.user.role === 'admin' ? '管理员' : '操作员') + '）</dd></dl></div></div>' +
    '<div class="card"><div class="card-head"><div class="card-title">' + icon('key') + ' 修改密码</div></div><div class="card-body"><div class="form-grid"><div class="field full"><label>当前密码</label><input class="input" type="password" id="cp-old" autocomplete="current-password"></div><div class="field"><label>新密码</label><input class="input" type="password" id="cp-new" autocomplete="new-password" placeholder="至少 8 位"></div><div class="field"><label>确认新密码</label><input class="input" type="password" id="cp-new2" autocomplete="new-password"></div></div><div class="mt-16"><button class="btn btn-primary" id="cp-save">更新密码</button><span class="tiny muted" style="margin-left:10px">更新后其他设备的会话会失效</span></div></div></div></div>' +
    '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('shield') + ' 安全边界</div></div><div class="card-body"><div class="info-note">所有任务必须绑定已确认授权的项目，目标在启动前做范围校验；扫描记录、登录与配置变更均写入审计日志。平台不提供任意命令执行、持久化或数据外泄能力。</div>' +
    '<div class="alert mt-16">仅在自有环境或已获得书面授权的目标上使用。使用者对全部操作承担法律责任。</div></div></div>' +
    '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('terminal') + ' 部署与运维</div></div><div class="card-body"><div class="grid-2">' +
      '<div class="info-item"><div class="k">Linux 启动</div><div class="v mono small">./anqiong -addr 0.0.0.0:8787</div></div>' +
      '<div class="info-item"><div class="k">Docker 部署</div><div class="v mono small">docker compose up -d</div></div>' +
      '<div class="info-item"><div class="k">数据持久化</div><div class="v mono small">./data（SQLite + 报告 + 靶场）</div></div>' +
      '<div class="info-item"><div class="k">反向代理</div><div class="v mono small">SSE 需关闭 buffering</div></div>' +
    '</div></div></div>';
  document.getElementById('cp-save').addEventListener('click', async function () {
    const oldp = document.getElementById('cp-old').value;
    const np = document.getElementById('cp-new').value;
    const np2 = document.getElementById('cp-new2').value;
    if (np.length < 8) { toast('新密码至少 8 位', 'err'); return; }
    if (np !== np2) { toast('两次输入的新密码不一致', 'err'); return; }
    this.disabled = true;
    try {
      await api('/account/password', { method: 'POST', body: { current_password: oldp, new_password: np } });
      toast('密码已更新，其他会话已失效', 'ok');
      document.getElementById('cp-old').value = '';
      document.getElementById('cp-new').value = '';
      document.getElementById('cp-new2').value = '';
    } catch (e) { toast(e.message, 'err'); }
    this.disabled = false;
  });
}

async function pageAudit() {
  setCrumb('审计日志', 'AUDIT');
  const logs = await api('/audit');
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">AUDIT TRAIL</div><h1>审计日志</h1><div class="sub">登录、项目、任务、配置与靶场操作的完整记录。</div></div></div>' +
    '<div class="card"><div class="card-body tight">' + (logs.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>时间</th><th>动作</th><th>目标</th><th>详情</th><th>来源 IP</th></tr></thead><tbody>' +
      logs.map(function (l) { return '<tr><td class="muted nowrap">' + fmtTime(l.ts) + '</td><td><span class="chip">' + esc(l.action) + '</span></td><td class="mono small">' + esc(l.target || '—') + '</td><td class="small">' + esc(l.detail || '') + '</td><td class="mono small muted">' + esc(l.ip || '—') + '</td></tr>'; }).join('') +
      '</tbody></table></div>' : emptyBlock('暂无审计记录', '', 'clock')) + '</div></div></div>';
}

/* ---------------- task supervisor ---------------- */

async function pageSupervisor() {
  setCrumb('任务守护', 'SUPERVISOR / AUTO-RESUME');
  const view = document.getElementById('view');
  let data = null, err = '';
  try {
    const r = await fetch('/supervisor/api/status', { cache: 'no-store' });
    if (!r.ok) throw new Error('HTTP ' + r.status);
    data = await r.json();
  } catch (e) { err = e.message; }
  if (!data) {
    view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">SUPERVISOR</div><h1>任务守护</h1><div class="sub">自动拉起中断/卡死任务。</div></div></div>' +
      '<div class="card"><div class="card-body">' + emptyBlock('守护服务未启动', '运行 scripts/start-supervisor.cmd 后刷新本页', 'shield') +
      '<div class="info-note mt-12">错误：' + esc(err) + '。守护服务监听 <span class="mono">127.0.0.1:8792</span>，通过平台 API 巡检任务。</div></div></div></div>';
    return;
  }
  const tasks = data.tasks || [];
  const blocked = tasks.filter(function (t) { return t.blocked; }).length;
  const running = tasks.filter(function (t) { return t.status === 'running'; }).length;
  const rows = tasks.slice(0, 80).map(function (t) {
    const id = t.id || '';
    const status = t.status || 'unknown';
    const badge = status === 'running' ? statusBadge('running') : status === 'failed' ? statusBadge('failed') : status === 'done' ? statusBadge('done') : '<span class="badge badge-ghost">' + esc(status) + '</span>';
    return '<tr><td><div class="cell-title">' + esc(t.name || id) + '</div><div class="cell-sub mono">' + esc(id) + '</div></td>' +
      '<td>' + badge + (t.blocked ? ' <span class="badge status-failed">已阻塞</span>' : '') + '</td>' +
      '<td class="small">' + esc(stageLabel(t.stage || '')) + ' · ' + (t.progress || 0) + '%</td>' +
      '<td class="mono">' + (t.attempts || 0) + ' / ' + data.max_restarts + '</td>' +
      '<td class="small muted">' + esc(t.last_action || '—') + '</td></tr>';
  }).join('');
  const events = (data.events || []).slice(0, 20).map(function (e) {
    return '<div class="log-line"><span class="muted nowrap">' + esc(fmtTime(e.ts)) + '</span> <span class="badge badge-ghost">' + esc(e.kind) + '</span> ' + esc(e.text) + '</div>';
  }).join('');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">SUPERVISOR / AUTO-RESUME</div><h1>任务守护</h1><div class="sub">监控平台任务：服务重启导致的中断、执行异常、长时间无日志的卡死任务会自动 stop + restart；手动停止不拉起。</div></div><div class="actions"><button class="btn" id="sup-poll">' + icon('refresh') + ' 立即巡检</button><button class="btn btn-primary" id="sup-refresh">刷新状态</button></div></div>' +
    '<div class="stat-grid">' +
      statCard('shield', '守护状态', data.ok ? '在线' : '异常', data.last_error || '平台 API 正常', data.ok ? 'green' : 'red') +
      statCard('activity', '监控任务', tasks.length, running + ' 个运行中', '', '') +
      statCard('refresh', '自动重启', data.restarts || 0, '累计自动拉起次数', 'violet') +
      statCard('alert', '阻塞任务', blocked, '达到最大重试次数', blocked ? 'red' : '') +
    '</div>' +
    '<div class="card mb-16"><div class="card-head"><div class="card-title">' + icon('activity') + ' 被守护任务</div><span class="tiny muted">最近巡检 ' + esc(data.last_poll ? fmtTime(data.last_poll) : '—') + '</span></div><div class="card-body tight">' +
      (rows ? '<div class="table-wrap"><table class="table"><thead><tr><th>任务</th><th>状态</th><th>阶段</th><th>重试</th><th>最近动作</th></tr></thead><tbody>' + rows + '</tbody></table></div>' : emptyBlock('暂无任务', '平台创建任务后会自动巡检', 'activity')) +
    '</div></div>' +
    '<div class="two-col"><div class="card"><div class="card-head"><div class="card-title">' + icon('terminal') + ' 守护事件</div></div><div class="card-body"><div class="log-console" style="max-height:360px">' + (events || '<div class="muted small">暂无事件</div>') + '</div></div></div>' +
    '<div class="card"><div class="card-head"><div class="card-title">' + icon('settings') + ' 运行参数</div></div><div class="card-body"><dl class="kv"><dt>平台</dt><dd class="mono">' + esc(data.base_url) + '</dd><dt>巡检间隔</dt><dd>' + Math.round((data.poll_ms || 0) / 1000) + ' 秒</dd><dt>卡死阈值</dt><dd>' + Math.round((data.stall_ms || 0) / 60000) + ' 分钟无日志</dd><dt>最大重试</dt><dd>' + (data.max_restarts || 0) + ' 次</dd><dt>配置</dt><dd class="mono">data/supervisor.json</dd></dl>' +
      '<div class="info-note mt-12">守护服务是平台侧车：<span class="mono">scripts/start-supervisor.cmd</span>。它调用平台 API 巡检/重启，不修改数据库；中断任务由平台 <span class="mono">Recover()</span> 标记为失败后自动接管。</div></div></div></div></div>';
  document.getElementById('sup-refresh').addEventListener('click', pageSupervisor);
  document.getElementById('sup-poll').addEventListener('click', async function () {
    this.disabled = true;
    try { await fetch('/supervisor/api/poll', { method: 'POST' }); toast('巡检完成', 'ok'); pageSupervisor(); }
    catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

/* ---------------- remote GUI console ---------------- */

async function pageRemote() {
  setCrumb('远程控制台', 'REMOTE / GUI CHANNEL');
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">REMOTE OPERATIONS</div><h1>远程控制台</h1><div class="sub">任意 HTTP(S) 比赛入口适配器：Guacamole / VNC / RDP Web / 普通网页；入口可保存切换，Windows/Linux 共用兼容键盘，截图、点击、键盘输入留在平台侧记录。</div></div><div class="actions"><a class="btn" href="/remote/" target="_blank" rel="noopener">' + icon('globe') + ' 新窗口打开</a><button class="btn" id="remote-help">' + icon('alert') + ' 启动说明</button></div></div>' +
    '<div class="card"><div class="card-body" style="padding:0"><iframe src="/remote/" title="远程控制台" style="display:block;width:100%;height:calc(100vh - 190px);border:0;background:#05080f"></iframe></div></div>' +
    '<div class="info-note mt-16">通道能力：保存/切换任意 HTTP(S) 比赛入口 → 自动识别 Guacamole/普通网页 → 截图映射点击 → 普通或兼容键盘 → 证据截图。入口只保存在本机浏览器，不写入项目库；平台不向远程跳板复制文件。</div>' +
    '<div class="info-note warn-note mt-8">兼容提示：部分 Guacamole VNC 会话会忽略浏览器键盘事件。此时使用控制台右侧「兼容键盘 / 兼容键 / 兼容组合键」，平台通过 Guacamole X11 keysym 原始通道发送，已支持 Windows/Linux 锁屏登录；普通模式仍可用于 RDP/SSH 页面。</div></div>';
  document.getElementById('remote-help').addEventListener('click', function () {
    openModal('<div class="modal-head"><div class="modal-title">远程控制台启动</div><button class="modal-close" data-close>' + icon('x') + '</button></div>' +
      '<div class="modal-body"><div class="step-list">' +
      '<div class="step-item"><b>1</b><span>启动控制台服务：双击 <span class="mono">scripts/start-remote-console.cmd</span></span></div>' +
      '<div class="step-item"><b>2</b><span>粘贴任意 HTTP(S) 比赛入口 URL，点「连接」；常用入口可点「保存入口」留本机</span></div>' +
      '<div class="step-item"><b>3</b><span>点击截图操作远程桌面；普通键盘无效时改用右侧「兼容键盘」，输入法切到英文</span></div>' +
      '<div class="step-item"><b>4</b><span>把关键截图、请求/响应和命令输出保存到项目证据</span></div>' +
      '</div><div class="info-note mt-12">这是 GUI 单向通道。要获得稳定的命令/HTTP 执行面，后续接入 Remote Agent；两者共用同一套范围与审批策略。</div></div>' +
      '<div class="modal-foot"><button class="btn" data-close>关闭</button></div>');
  });
}

/* ---------------- lab studio ---------------- */

async function pageLabStudio() {
  setCrumb('赛题工坊', 'LAB STUDIO / GENERATE');
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">LAB STUDIO / GENERATE & VALIDATE</div><h1>赛题工坊</h1><div class="sub">用 AI/规则生成可运行的渗透赛靶场，启动后用平台扫描引擎验收，形成生成→打→改进的闭环。</div></div><div class="actions"><a class="btn" href="/labstudio/" target="_blank" rel="noopener">' + icon('globe') + ' 新窗口打开</a></div></div>' +
    '<div class="card"><div class="card-body" style="padding:0"><iframe src="/labstudio/" title="赛题工坊" style="display:block;width:100%;height:calc(100vh - 190px);border:0;background:#05080f"></iframe></div></div>' +
    '<div class="info-note mt-16">流程：输入自然语言描述（或选预设）→ 生成带漏洞的多端口靶场 → 启动 → 平台自动扫描 → 对比预期漏洞与实际检出 → 输出覆盖率报告。</div></div>';
}

/* ---------------- playbooks / case library ---------------- */

const PLAYBOOKS = [
  {
    key: 'RECON',
    name: '外部侦察与入口',
    goal: '建立攻击面，找到第一个可验证的入口，而不是一上来就全量打漏洞。',
    steps: [
      '确认授权范围、禁测项与速率限制，先把 out-of-scope 写进边界',
      '域名 / 子域 / IP / 端口 / HTTP 指纹，先做面，不做深度破坏',
      '路径、备份、源码、JS 端点、接口文档与默认页面',
      '弱口令、默认凭证、公开信息与手机号/邮箱等社工线索',
      '把每个入口记录成资产，并标注“可验证 / 待验证 / 不可达”'
    ],
    outputs: ['资产图', '入口候选', '初始凭证'],
    tools: ['nmap', 'httpx', 'ffuf / dirsearch', '浏览器 DevTools']
  },
  {
    key: 'WEB',
    name: 'Web 漏洞验证',
    goal: '用最小代价证实漏洞，保留可复现证据，避免破坏性与大面积扫描。',
    steps: [
      '认证与授权：弱口令、默认账号、注册/找回、越权与 IDOR',
      '注入：SQLi / NoSQLi / 命令注入，先布尔/报错，再数据提取',
      '文件：上传、包含、任意读取、下载接口与备份包',
      '客户端：反射/存储 XSS、CSRF、开放重定向，先验证再谈利用链',
      '服务端请求：SSRF、反序列化、模板注入，注意出网与回连限制'
    ],
    outputs: ['可复现请求', '响应证据', '影响说明'],
    tools: ['Burp Suite', 'sqlmap', 'curl', '自定义 HTTP 工具']
  },
  {
    key: 'FOOTHOLD',
    name: '立足与命令执行',
    goal: '从 Web 漏洞过渡到稳定主机权限，先稳定再提权。',
    steps: [
      '上传/写入最小 webshell，确认执行用户与可写目录',
      '绕过 disable_functions、open_basedir 与 WAF 限制',
      '反弹 shell 或计划任务/服务维持执行通道',
      '收集主机信息：系统、用户、网络、进程、配置、历史记录',
      '记录回连地址、端口、协议与失效条件'
    ],
    outputs: ['稳定 shell', '主机画像', '回连通道'],
    tools: ['蚁剑 / 哥斯拉', 'nc', 'phpstudy / 系统工具']
  },
  {
    key: 'LINUX-PRIV',
    name: 'Linux 提权',
    goal: '从 Web 用户提升到 root，优先可复现、低破坏的路径。',
    steps: [
      '内核与发行版版本，筛选公开 CVE 与可用 EXP',
      'SUID / sudo / capabilities / cron / 可写服务与脚本',
      '配置文件、数据库口令、SSH 密钥、历史命令与密码复用',
      '按“无需重启、无需破坏”优先排序验证',
      '拿到 root 后立即取证，再做横向准备'
    ],
    outputs: ['root 权限', '凭据/密钥', '提权证据'],
    tools: ['LinPEAS', 'find', 'sudo -l', 'CVE 复现环境']
  },
  {
    key: 'WINDOWS-AD',
    name: 'Windows 与域',
    goal: '处理 Windows 主机、凭据与域环境，形成可解释的横向链。',
    steps: [
      '本地信息：用户、服务、计划任务、注册表、浏览器与凭据管理器',
      '令牌/权限/服务路径与计划任务提权',
      'mimikatz / SAM / LSA / DPAPI 取凭据，注意免杀与落地',
      '域内枚举：用户、组、ACL、SPN、委派与信任关系',
      '凭据复用与横向，优先合法远程管理通道（RDP/WinRM/SMB）'
    ],
    outputs: ['主机权限', '域内凭据', '横向路径'],
    tools: ['mimikatz', 'BloodHound', 'Rubeus', 'PowerView']
  },
  {
    key: 'PIVOT',
    name: '内网信息收集与横向',
    goal: '从单点扩展成网络视角，找到下一层可达资产与凭据复用点。',
    steps: [
      '内网网段、路由、DNS、代理与出网策略',
      '配置、数据库、历史记录、浏览器与运维文档中的地址和口令',
      '端口与服务扫描，限定在授权网段与速率内',
      'SSH / RDP / WinRM / SMB / 数据库的凭据复用',
      '把主机、凭据、可达关系写入攻击面图谱'
    ],
    outputs: ['内网拓扑', '凭据图谱', '下一跳候选'],
    tools: ['fscan', 'nmap', 'Proxifier', '凭据复用清单']
  },
  {
    key: 'TUNNEL',
    name: '隧道、代理与单向通道',
    goal: '解决“平台/攻击机到不了目标，但浏览器或跳板能到”的通用问题。',
    steps: [
      '先判定通道：直连、VPN、SOCKS、反向隧道、浏览器-only、完全隔离',
      '能出网时优先反向隧道（Stowaway / frp / chisel / ssh -R）',
      '只能正向时用 SOCKS5 + Proxifier / proxychains，限定目标网段',
      '只有浏览器时，把浏览器当传输层：手工请求、截图取证、导出结果',
      '记录通道的稳定性、带宽、失效条件与回退方案'
    ],
    outputs: ['可用代理', '通道说明', '回退方案'],
    tools: ['Stowaway', 'frp', 'chisel', 'proxychains']
  },
  {
    key: 'EVIDENCE',
    name: '目标、证据与报告',
    goal: '把“打进去”变成可交付的结果：目标达成、证据闭环、风险可读。',
    steps: [
      '明确本阶段目标：flag、业务数据、权限证明或风险验证',
      '保存请求/响应、命令输出、截图、时间线与宿主信息',
      '把单点漏洞串成攻击链，标注每一步的前置条件',
      '区分“已验证影响”与“理论风险”，避免夸大',
      '输出报告与复盘，沉淀为下一次的打法而不是硬编码答案'
    ],
    outputs: ['证据包', '攻击链', '复盘报告'],
    tools: ['平台证据抽屉', 'Markdown / Word', '截图与时间线']
  }
];

let CASES = [];

let playbookTab = 'playbooks';
let caseQuery = '';

async function pageManual() {
  setCrumb('作战手册', 'PLAYBOOK / CASE LIBRARY');
  try {
    const r = await fetch('/cases.json', { cache: 'no-store' });
    if (r.ok) {
      const list = await r.json();
      if (Array.isArray(list) && list.length) CASES = list;
    }
  } catch (_) {}
  renderPlaybookPage();
}

function playbookHTML() {
  return '<div class="playbook-grid">' + PLAYBOOKS.map(function (p) {
    return '<section class="playbook-card"><div class="playbook-head"><div><span class="eyebrow">' + esc(p.key) + '</span><h3>' + esc(p.name) + '</h3></div><span class="badge badge-ghost">' + p.steps.length + ' 步</span></div>' +
      '<div class="playbook-goal">' + esc(p.goal) + '</div>' +
      '<ol class="playbook-steps">' + p.steps.map(function (s) { return '<li>' + esc(s) + '</li>'; }).join('') + '</ol>' +
      '<div class="manual-meta"><span class="manual-label">产出</span>' + p.outputs.map(function (o) { return '<span class="chip">' + esc(o) + '</span>'; }).join('') + '</div>' +
      '<div class="manual-meta"><span class="manual-label">工具</span>' + p.tools.map(function (t) { return '<span class="chip">' + esc(t) + '</span>'; }).join('') + '</div>' +
      '</section>';
  }).join('') + '</div>';
}

function caseRowsHTML(filter) {
  const q = (filter || '').trim().toLowerCase();
  const list = CASES.filter(function (c) {
    if (!q) return true;
    return (c.name + ' ' + c.tags.join(' ')).toLowerCase().indexOf(q) >= 0;
  });
  if (!list.length) return '<div class="empty">' + icon('search') + '<div class="empty-title">没有匹配的案例</div><div class="empty-sub">换一个关键词，或清空搜索。</div></div>';
  return '<div class="table-wrap"><table class="table"><thead><tr><th>赛事 / 案例</th><th>flag 数</th><th>高频手法</th><th>题解路径</th></tr></thead><tbody>' +
    list.map(function (c) {
      return '<tr><td><div class="cell-title">' + esc(c.name) + '</div></td><td><span class="badge badge-cyan">' + c.flags + '</span></td>' +
        '<td><div class="chips">' + c.tags.map(function (t) { return '<span class="chip">' + esc(t) + '</span>'; }).join('') + '</div></td>' +
        '<td><div class="mono tiny muted" style="max-width:420px;overflow-wrap:anywhere">' + esc(c.path) + '</div></td></tr>';
    }).join('') + '</tbody></table></div>';
}

function casesHTML() {
  const totalFlags = CASES.reduce(function (n, c) { return n + (c.flags || 0); }, 0);
  return '<div class="toolbar"><div class="search">' + icon('search') + '<input class="input" id="case-q" placeholder="搜索赛事、手法（SQLi / 域 / 代理 / 提权）" value="' + esc(caseQuery) + '"></div><span class="spacer"></span><span class="muted small">' + CASES.length + ' 个案例 · ' + totalFlags + ' 个 flag · 仅作打法索引</span></div>' +
    '<div class="info-note mb-16">公开复盘与自建案例只作为学习语料，不是一键复现脚本。案例库只提炼“用了什么打法、卡在哪、如何验证”，避免把单题答案写进产品。</div>' +
    '<div class="card"><div class="card-body tight" id="case-table">' + caseRowsHTML(caseQuery) + '</div></div>';
}

function renderPlaybookPage() {
  const view = document.getElementById('view');
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">PLAYBOOK / CASE LIBRARY</div><h1>作战手册</h1><div class="sub">通用黑盒渗透方法论 + 历史案例索引。平台不绑定单一赛事；默认不自动下发扫描，是否自动由授权与通道决定。</div></div><div class="actions"><button class="btn" id="pb-projects">' + icon('folder') + ' 项目空间</button><button class="btn btn-primary" id="pb-chat">' + icon('spark') + ' AI 研判</button></div></div>' +
    '<div class="manual-hero"><div><div class="manual-kicker">ENGAGEMENT MODEL</div><h2>从资产到证据链，而不是从答案到 flag</h2><p>先侦察建面，再最小验证、拿立足点、做内网横向，最后把请求/响应/命令输出串成证据链。手册提供通用阶段与检查项；具体目标、凭据与路径由现场决定。</p><div class="manual-source">方法论：通用阶段与检查项；案例库默认空，可按 docs/CASES.md 导入自己的复盘元数据。</div></div><div class="manual-policy"><b>CONTROL PLANE</b><span>Direct / Proxy / Browser-only 通道</span><span>Observe → Assisted → Auto</span><span>默认不自动下发扫描</span><span>范围 / 速率 / 禁测项硬约束</span></div></div>' +
    '<div class="tabs" id="pb-tabs"><button class="tab ' + (playbookTab === 'playbooks' ? 'active' : '') + '" data-pbtab="playbooks">战术手册</button><button class="tab ' + (playbookTab === 'cases' ? 'active' : '') + '" data-pbtab="cases">案例库</button></div>' +
    '<div id="pb-content">' + (playbookTab === 'playbooks' ? playbookHTML() : casesHTML()) + '</div></div>';
  document.getElementById('pb-projects').addEventListener('click', function () { go('#/projects'); });
  document.getElementById('pb-chat').addEventListener('click', function () { go('#/chat'); });
  view.querySelectorAll('[data-pbtab]').forEach(function (b) {
    b.addEventListener('click', function () {
      playbookTab = b.getAttribute('data-pbtab');
      renderPlaybookPage();
    });
  });
  const q = document.getElementById('case-q');
  if (q) q.addEventListener('input', function () {
    caseQuery = q.value;
    const box = document.getElementById('case-table');
    if (box) box.innerHTML = caseRowsHTML(caseQuery);
  });
}

/* ---------------- security awareness drill ---------------- */

function awarenessStatusBadge(status) {
  return '<span class="badge ' + (status === 'ready' ? 'badge-cyan' : 'badge-ghost') + '">' + (status === 'ready' ? '可投递' : '草稿') + '</span>';
}

function awarenessRows(campaigns) {
  if (!campaigns || !campaigns.length) return emptyBlock('暂无意识演练', '创建一次安全的意识演练，生成可追踪的学习链接', 'send');
  return '<div class="table-wrap"><table class="table"><thead><tr><th>演练</th><th>项目</th><th>收件人</th><th>点击</th><th>上报</th><th>状态</th><th>创建时间</th></tr></thead><tbody>' +
    campaigns.map(function (c) {
      const clickRate = c.targets ? Math.round(c.clicked * 100 / c.targets) : 0;
      const reportRate = c.targets ? Math.round(c.reported * 100 / c.targets) : 0;
      return '<tr class="row-click" data-awareness-id="' + esc(c.id) + '"><td><div class="cell-title">' + esc(c.name) + '</div><div class="cell-sub">' + esc(c.subject || '—') + '</div></td>' +
        '<td class="muted">' + esc(c.project_name || '—') + '</td>' +
        '<td class="mono">' + c.targets + '</td><td><span class="badge badge-cyan">' + c.clicked + '</span> <span class="tiny muted">' + clickRate + '%</span></td>' +
        '<td><span class="badge badge-green">' + c.reported + '</span> <span class="tiny muted">' + reportRate + '%</span></td>' +
        '<td>' + awarenessStatusBadge(c.status) + '</td><td class="muted">' + relTime(c.created_at) + '</td></tr>';
    }).join('') + '</tbody></table></div>';
}

function copyPlainText(text) {
  if (navigator.clipboard && navigator.clipboard.writeText) return navigator.clipboard.writeText(text);
  const el = document.createElement('textarea');
  el.value = text; document.body.appendChild(el); el.select();
  try { document.execCommand('copy'); } catch (_) {}
  document.body.removeChild(el);
  return Promise.resolve();
}

async function pageAwareness() {
  setCrumb('意识演练', 'AWARENESS / SAFE DRILL');
  const results = await Promise.all([api('/awareness/campaigns'), api('/projects')]);
  const campaigns = results[0] || [];
  const projects = results[1] || [];
  const total = campaigns.reduce(function (n, c) { return n + (c.targets || 0); }, 0);
  const clicked = campaigns.reduce(function (n, c) { return n + (c.clicked || 0); }, 0);
  const reported = campaigns.reduce(function (n, c) { return n + (c.reported || 0); }, 0);
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">AWARENESS / SAFE DRILL</div><h1>意识演练</h1><div class="sub">用可追踪的学习链接检验安全意识：只记录点击与主动上报，不采集账号、密码、Cookie 或终端信息。适合授权范围内的员工安全意识提升。</div></div><div class="actions"><button class="btn btn-primary" id="aw-new">' + icon('plus') + ' 新建演练</button></div></div>' +
    '<div class="stat-grid mb-16">' + statCard('send', '演练活动', campaigns.length, '模板 / 收件人 / 上报', 'cyan') + statCard('user', '覆盖收件人', total, '仅授权名单', 'violet') + statCard('eye', '链接点击', clicked, total ? Math.round(clicked * 100 / total) + '% 点击率' : '—', 'amber') + statCard('shield', '主动上报', reported, total ? Math.round(reported * 100 / total) + '% 上报率' : '—', 'green') + '</div>' +
    '<div class="info-note mb-16"><b>安全边界：</b>落地页不包含登录表单，不接收密码，不加载第三方资源；每个收件人只有随机链接。演练创建后请通过已授权的内部渠道投递，导出 CSV 可交给邮件管理员。</div>' +
    '<div class="card"><div class="card-head"><div class="card-title">' + icon('send') + ' 演练活动</div><span class="tiny muted">点击行查看链接与报告</span></div><div class="card-body tight" id="aw-list">' + awarenessRows(campaigns) + '</div></div></div>';
  document.getElementById('aw-new').addEventListener('click', function () { openAwarenessCreate(projects); });
  document.querySelectorAll('[data-awareness-id]').forEach(function (el) {
    el.addEventListener('click', function () { openAwarenessDetail(el.getAttribute('data-awareness-id')); });
  });
}

function openAwarenessCreate(projects) {
  const authorized = (projects || []).filter(function (p) { return p.authorized; });
  if (!authorized.length) {
    openModal('<div class="modal-head"><div class="modal-title">无法创建演练</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body"><div class="alert red">请先创建一个已确认书面授权的项目。意识演练也必须绑定授权项目。</div></div><div class="modal-foot"><button class="btn" data-close>知道了</button></div>');
    return;
  }
  openModal('<div class="modal-head"><div class="modal-title">新建安全意识演练</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body">' +
    '<div class="form-grid"><div class="field"><label>演练名称</label><input class="input" id="aw-name" placeholder="如：2026 Q4 安全意识演练"></div>' +
    '<div class="field"><label>授权项目</label><select class="select" id="aw-project">' + authorized.map(function (p) { return '<option value="' + esc(p.id) + '">' + esc(p.name) + '</option>'; }).join('') + '</select></div>' +
    '<div class="field"><label>邮件主题</label><input class="input" id="aw-subject" value="【安全演练】请确认这条内部通知"></div>' +
    '<div class="field"><label>发送人显示名</label><input class="input" id="aw-sender" placeholder="如：信息安全部（仅用于导出邮件）"></div>' +
    '<div class="field"><label>模板</label><select class="select" id="aw-template"><option value="notice">通知确认</option><option value="training">学习提醒</option><option value="invoice">单据确认</option></select></div>' +
    '<div class="field"><label>投递基址</label><input class="input" id="aw-base" value="' + esc(location.origin) + '" placeholder="http://your-public-host:8787"><div class="hint">收件人可访问的平台地址；生成链接为「基址/a/随机令牌」。</div></div>' +
    '<div class="field full"><label>收件人（每行：邮箱,姓名,部门）</label><textarea class="textarea" id="aw-targets" placeholder="alice@example.com,Alice,研发部&#10;bob@example.com,Bob,财务部" style="min-height:130px"></textarea><div class="hint">最多 500 人；只允许授权名单，不要粘贴公开收集的邮箱。</div></div></div>' +
    '<div class="info-note mt-12">本功能不会自动发送邮件，也不会记录密码。创建后导出 CSV/复制链接，由授权渠道投递。</div></div>' +
    '<div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="aw-save">' + icon('plus') + ' 创建演练</button></div>', 'wide');
  document.getElementById('aw-save').addEventListener('click', async function () {
    const lines = document.getElementById('aw-targets').value.split(/\r?\n/);
    const targets = [];
    lines.forEach(function (line, idx) {
      line = line.trim();
      if (!line) return;
      const parts = line.split(/[,\t]/).map(function (x) { return x.trim(); });
      if (idx === 0 && /^e-?mail$/i.test(parts[0])) return;
      if (!parts[0]) return;
      targets.push({ email: parts[0], name: parts[1] || '', department: parts[2] || '' });
    });
    this.disabled = true;
    try {
      await api('/awareness/campaigns', { method: 'POST', body: {
        project_id: document.getElementById('aw-project').value,
        name: document.getElementById('aw-name').value.trim(),
        subject: document.getElementById('aw-subject').value.trim(),
        sender_name: document.getElementById('aw-sender').value.trim(),
        template: document.getElementById('aw-template').value,
        base_url: document.getElementById('aw-base').value.trim(),
        targets: targets
      } });
      closeModal(); toast('演练已创建', 'ok'); await route();
    } catch (e) { toast(e.message, 'err'); this.disabled = false; }
  });
}

async function openAwarenessDetail(id) {
  let data;
  try { data = await api('/awareness/campaigns/' + id); } catch (e) { toast(e.message, 'err'); return; }
  const c = data.campaign, targets = data.targets || [];
  const clickRate = c.targets ? Math.round(c.clicked * 100 / c.targets) : 0;
  const reportRate = c.targets ? Math.round(c.reported * 100 / c.targets) : 0;
  const rows = targets.map(function (t) {
    return '<tr><td><div class="cell-title">' + esc(t.email) + '</div><div class="cell-sub">' + esc(t.name || '—') + ' · ' + esc(t.department || '未分组') + '</div></td>' +
      '<td class="mono tiny" style="max-width:360px;overflow-wrap:anywhere">' + esc(t.link) + '</td>' +
      '<td>' + (t.clicked_at ? '<span class="badge badge-cyan">已点击</span>' : '<span class="muted">—</span>') + '</td>' +
      '<td>' + (t.reported_at ? '<span class="badge badge-green">已上报</span>' : '<span class="muted">—</span>') + '</td>' +
      '<td><button class="btn btn-sm" data-copy-link="' + esc(t.link) + '">' + icon('copy') + '</button></td></tr>';
  }).join('');
  openModal('<div class="modal-head"><div class="modal-title">' + esc(c.name) + '</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body">' +
    '<div class="toolbar"><span class="badge badge-ghost">' + esc(c.project_name || c.project_id) + '</span>' + awarenessStatusBadge(c.status) + '<span class="muted small">' + esc(c.subject) + '</span><span class="spacer"></span>' +
    '<a class="btn btn-sm" href="/api/awareness/campaigns/' + esc(c.id) + '/export">' + icon('download') + ' 导出 CSV</a><button class="btn btn-sm" id="aw-copy-all">' + icon('copy') + ' 复制全部链接</button><button class="btn btn-sm" id="aw-report">' + icon('file') + ' 查看报告</button><button class="btn btn-sm btn-danger" id="aw-delete">' + icon('trash') + '</button></div>' +
    '<div class="stat-grid mb-16">' + statCard('user', '收件人', c.targets, '授权名单', 'violet') + statCard('eye', '点击', c.clicked, clickRate + '% 点击率', 'amber') + statCard('shield', '上报', c.reported, reportRate + '% 上报率', 'green') + '</div>' +
    '<div class="info-note mb-16">点击链接才会计入点击。落地页只显示演练说明和主动上报按钮，不采集任何凭据。</div>' +
    '<div class="table-wrap"><table class="table"><thead><tr><th>收件人</th><th>专属链接</th><th>点击</th><th>上报</th><th></th></tr></thead><tbody>' + rows + '</tbody></table></div></div>' +
    '<div class="modal-foot"><button class="btn" data-close>关闭</button></div>', 'xwide');
  document.querySelectorAll('[data-copy-link]').forEach(function (btn) { btn.addEventListener('click', function () { copyPlainText(btn.getAttribute('data-copy-link')); toast('链接已复制', 'ok'); }); });
  document.getElementById('aw-copy-all').addEventListener('click', function () { copyPlainText(targets.map(function (t) { return t.link; }).join('\n')); toast('全部链接已复制', 'ok'); });
  document.getElementById('aw-report').addEventListener('click', async function () {
    try { const r = await api('/awareness/campaigns/' + c.id + '/report'); openModal('<div class="modal-head"><div class="modal-title">演练报告</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body"><pre class="evidence" style="white-space:pre-wrap;max-height:60vh;overflow:auto">' + esc(r.content) + '</pre></div><div class="modal-foot"><button class="btn" data-close>关闭</button></div>', 'wide'); } catch (e) { toast(e.message, 'err'); }
  });
  document.getElementById('aw-delete').addEventListener('click', function () {
    confirmAction('删除演练', '会删除演练、收件人与事件记录，且不可恢复。', '删除', async function () {
      await api('/awareness/campaigns/' + c.id, { method: 'DELETE' });
      closeModal(); toast('演练已删除', 'ok'); await route();
    });
  });
}

window.addEventListener('DOMContentLoaded', boot);
