/* ---------------- exploitation chains ---------------- */

const CHAIN_VERDICT_LABEL = { exploited: '打穿', blocked: '被拦', unclear: '存疑' };
const CHAIN_STATUS_LABEL = { open: '进行中', closed: '已收口', dropped: '已放弃' };

function chainStatusBadge(status) {
  if (status === 'closed') return '<span class="badge status-done">已收口</span>';
  if (status === 'dropped') return '<span class="badge badge-ghost">已放弃</span>';
  return '<span class="badge status-running">进行中</span>';
}

function chainDepthBar(depth, attempted) {
  const max = 6;
  let out = '<div class="chain-steps">';
  for (let i = 0; i <= max; i++) {
    let cls = 'chain-step';
    if (i <= depth) cls += ' reached';
    if (i === attempted) cls += ' current';
    out += '<span class="' + cls + '" title="' + esc(CHAIN_DEPTH_LABELS[i] || String(i)) + '">' + i + '</span>';
  }
  return out + '</div>';
}

const CHAIN_DEPTH_LABELS = ['漏洞确认', '读取敏感数据', '认证绕过', '写入业务数据', '上传成功', '命令执行', '横向移动'];

async function pageChains() {
  setCrumb('利用链', 'EXPLOITATION CHAINS');
  const view = document.getElementById('view');
  const projects = await api('/projects');
  const projectId = state.chainProjectId || (projects[0] && projects[0].id) || '';
  state.chainProjectId = projectId;
  const chains = projectId ? await api('/chains?project_id=' + encodeURIComponent(projectId)) : [];
  const gate = projectId ? await api('/projects/' + encodeURIComponent(projectId) + '/gate') : { deliverable: true, open: 0 };
  const rows = chains.map(function (c) {
    return '<tr class="chain-row" data-chain="' + esc(c.id) + '"><td><div class="cell-title">' + esc(c.title) + '</div><div class="cell-sub mono">' + esc(c.id) + '</div></td>' +
      '<td>' + chainDepthBar(c.depth, c.depth) + '<div class="tiny muted">' + esc(c.depth_label) + '</div></td>' +
      '<td>' + chainStatusBadge(c.status) + (c.stop_loss ? ' <span class="badge status-failed" title="连续无打穿，建议止损">止损</span>' : '') + '</td>' +
      '<td class="mono small">' + (c.attempt_count || 0) + '</td>' +
      '<td class="small">' + (c.exploited_count || 0) + ' / ' + (c.blocked_count || 0) + '</td>' +
      '<td class="muted nowrap small">' + relTime(c.updated_at) + '</td></tr>';
  }).join('');
  const gateBanner = gate.deliverable
    ? '<div class="info-note mt-12"><b>交付闸门：通过。</b>所有利用链已收口或放弃，可以交付。</div>'
    : '<div class="info-note warn-note mt-12"><b>交付闸门：未通过。</b>' + esc((gate.reasons || []).join('；') || '存在未收口利用链') + '。漏洞确认不等于交付完成，请继续验证或明确放弃原因。</div>';
  view.innerHTML = '<div class="page"><div class="page-head"><div><div class="eyebrow">EXPLOITATION / NO EARLY HAND-IN</div><h1>利用链</h1><div class="sub">漏洞确认只是链的起点：一条链从 0 走到 6，记录每次尝试的 payload、证据与结论；链未收口就不能交付。</div></div><div class="actions"><button class="btn" id="chain-refresh">' + icon('refresh') + ' 刷新</button></div></div>' +
    '<div class="toolbar"><select class="select" id="chain-project" style="width:280px">' + projects.map(function (p) { return '<option value="' + esc(p.id) + '"' + (p.id === projectId ? ' selected' : '') + '>' + esc(p.name) + '</option>'; }).join('') + '</select><span class="spacer"></span><span class="muted small">共 ' + chains.length + ' 条链 · 未收口 ' + (gate.open || 0) + '</span></div>' +
    gateBanner +
    '<div class="card mt-16"><div class="card-body tight">' + (chains.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>链</th><th>深度</th><th>状态</th><th>尝试</th><th>打穿/被拦</th><th>更新</th></tr></thead><tbody>' + rows + '</tbody></table></div>' : emptyBlock('该项目还没有利用链', '在漏洞中心打开一条已确认漏洞，点击「建立利用链」开始。', 'route')) + '</div></div></div>';
  const sel = document.getElementById('chain-project');
  if (sel) sel.addEventListener('change', function () { state.chainProjectId = sel.value; route(); });
  document.getElementById('chain-refresh').addEventListener('click', route);
  view.querySelectorAll('[data-chain]').forEach(function (tr) {
    tr.addEventListener('click', function () { go('#/chain/' + tr.getAttribute('data-chain')); });
  });
}

async function pageChain(id) {
  if (!id) { go('#/chains'); return; }
  setCrumb('利用链详情', 'CHAIN / ' + id.toUpperCase());
  const view = document.getElementById('view');
  const data = await api('/chains/' + encodeURIComponent(id));
  const c = data.chain;
  const steps = data.steps || CHAIN_DEPTH_LABELS;
  const minVariants = data.min_blocked_variants || 3;
  const attempts = data.attempts || [];
  const attemptRows = attempts.map(function (a) {
    return '<tr><td class="nowrap small muted">' + fmtTime(a.created_at) + '</td><td class="mono">' + a.depth + '</td>' +
      '<td><span class="badge ' + (a.verdict === 'exploited' ? 'status-done' : a.verdict === 'blocked' ? 'status-failed' : 'badge-ghost') + '">' + esc(CHAIN_VERDICT_LABEL[a.verdict] || a.verdict) + '</span></td>' +
      '<td class="mono small">' + esc((a.payload || '—').slice(0, 120)) + '</td>' +
      '<td class="small">' + esc((a.evidence || a.note || '—').slice(0, 200)) + '</td></tr>';
  }).join('');
  const depthOptions = steps.map(function (s, i) { return '<option value="' + i + '">' + esc(s) + '</option>'; }).join('');
  view.innerHTML = '<div class="page"><div class="detail-head"><div><a href="#/chains" class="small muted">' + icon('arrow', '') + ' 返回利用链</a><div class="detail-title">' + esc(c.title) + '</div>' +
    '<div class="detail-meta">' + chainStatusBadge(c.status) + '<span>' + esc(c.depth_label) + '</span><span class="detail-id">' + esc(c.id) + '</span></div></div>' +
    '<div class="detail-actions">' + (c.status === 'open'
      ? '<button class="btn" id="chain-close">' + icon('check') + ' 收口</button><button class="btn btn-danger" id="chain-drop">' + icon('x') + ' 放弃</button>'
      : '<button class="btn" id="chain-reopen">' + icon('refresh') + ' 重新打开</button>') + '</div></div>' +
    '<div class="stat-grid">' + statCard('route', '当前深度', c.depth + ' / 6', c.depth_label, '') + statCard('activity', '尝试次数', c.attempt_count || 0, '每次尝试都落证据', '') + statCard('check', '打穿', c.exploited_count || 0, 'exploited', 'green') + statCard('alert', '被拦', c.blocked_count || 0, '同一深度需 ≥' + minVariants + ' 个变体', 'red') + '</div>' +
    '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('target') + ' 新增尝试</div><span class="tiny muted">证据必须写清请求/响应或命令输出</span></div><div class="card-body">' +
    '<div class="form-grid"><label>深度<select class="select" id="at-depth">' + depthOptions + '</select></label><label>结论<select class="select" id="at-verdict"><option value="exploited">打穿</option><option value="blocked">被拦</option><option value="unclear">存疑</option></select></label></div>' +
    '<label class="field-label">Payload / 请求</label><textarea class="input" id="at-payload" rows="2" placeholder="例如 payload=../../etc/passwd 或 POST /upload 文件名"></textarea>' +
    '<label class="field-label">证据</label><textarea class="input" id="at-evidence" rows="4" placeholder="响应片段、命令输出、截图说明或证据文件绝对路径"></textarea>' +
    '<label class="field-label">备注</label><input class="input" id="at-note" placeholder="可选：判断依据、下一步">' +
    '<div class="mt-12"><button class="btn btn-primary" id="at-submit">' + icon('plus') + ' 记录尝试</button></div></div></div>' +
    '<div class="card mt-16"><div class="card-head"><div class="card-title">' + icon('terminal') + ' 尝试账本</div><span class="tiny muted">' + attempts.length + ' 条</span></div><div class="card-body tight">' +
    (attempts.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>时间</th><th>深度</th><th>结论</th><th>Payload</th><th>证据 / 备注</th></tr></thead><tbody>' + attemptRows + '</tbody></table></div>' : emptyBlock('还没有尝试记录', '记录第一次尝试后，账本会保留完整证据链。', 'terminal')) + '</div></div></div>';
  const submit = document.getElementById('at-submit');
  if (submit) submit.addEventListener('click', async function () {
    submit.disabled = true;
    try {
      await api('/chains/' + encodeURIComponent(c.id) + '/attempts', {
        method: 'POST', body: JSON.stringify({
          depth: parseInt(document.getElementById('at-depth').value, 10),
          verdict: document.getElementById('at-verdict').value,
          payload: document.getElementById('at-payload').value,
          evidence: document.getElementById('at-evidence').value,
          note: document.getElementById('at-note').value
        })
      });
      toast('尝试已记录', 'ok');
      route();
    } catch (e) { toast(e.message, 'err'); submit.disabled = false; }
  });
  const closeBtn = document.getElementById('chain-close');
  if (closeBtn) closeBtn.addEventListener('click', function () {
    openModal('<div class="modal-head"><div class="modal-title">收口利用链</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body">' +
      '<div class="info-note">收口表示链已走到可复核终点。如果没有打穿记录，只能选择「放弃」并说明原因。</div>' +
      '<label class="field-label">收口说明</label><textarea class="input" id="close-reason" rows="3" placeholder="例如：已在 depth 5 取得命令执行，证据见账本第 4 条"></textarea>' +
      '</div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="close-confirm">确认收口</button></div>');
    document.getElementById('close-confirm').addEventListener('click', async function () {
      try {
        await api('/chains/' + encodeURIComponent(c.id) + '/close', { method: 'POST', body: JSON.stringify({ status: 'closed', reason: document.getElementById('close-reason').value }) });
        toast('利用链已收口', 'ok'); closeModal(); route();
      } catch (e) { toast(e.message, 'err'); }
    });
  });
  const dropBtn = document.getElementById('chain-drop');
  if (dropBtn) dropBtn.addEventListener('click', function () {
    openModal('<div class="modal-head"><div class="modal-title">放弃利用链</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body">' +
      '<div class="info-note warn-note">同一深度被拦截时，至少需要 ' + minVariants + ' 个不同变体的被拦记录才能放弃。这不是免死金牌。</div>' +
      '<label class="field-label">放弃原因</label><textarea class="input" id="drop-reason" rows="3" placeholder="例如：WAF 拦截 3 个变体，目标已修复"></textarea>' +
      '</div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-danger" id="drop-confirm">确认放弃</button></div>');
    document.getElementById('drop-confirm').addEventListener('click', async function () {
      try {
        await api('/chains/' + encodeURIComponent(c.id) + '/close', { method: 'POST', body: JSON.stringify({ status: 'dropped', reason: document.getElementById('drop-reason').value }) });
        toast('利用链已放弃', 'ok'); closeModal(); route();
      } catch (e) { toast(e.message, 'err'); }
    });
  });
  const reopen = document.getElementById('chain-reopen');
  if (reopen) reopen.addEventListener('click', async function () {
    try { await api('/chains/' + encodeURIComponent(c.id) + '/reopen', { method: 'POST' }); toast('已重新打开', 'ok'); route(); } catch (e) { toast(e.message, 'err'); }
  });
}

async function openChainModal(finding) {
  openModal('<div class="modal-head"><div class="modal-title">建立利用链</div><button class="modal-close" data-close>' + icon('x') + '</button></div><div class="modal-body">' +
    '<div class="info-note">漏洞确认只是起点。建立利用链后，需要继续记录每次尝试与证据，链未收口前项目不可交付。</div>' +
    '<div class="kv"><dt>漏洞</dt><dd>' + esc(finding.title) + '</dd><dt>地址</dt><dd class="mono small">' + esc(finding.url || '—') + '</dd></div>' +
    '<label class="field-label">链标题</label><input class="input" id="chain-title" value="' + esc(finding.title) + '">' +
    '<label class="field-label">初始深度</label><select class="select" id="chain-depth">' + CHAIN_DEPTH_LABELS.map(function (l, i) { return '<option value="' + i + '">' + i + ' · ' + esc(l) + '</option>'; }).join('') + '</select>' +
    '</div><div class="modal-foot"><button class="btn" data-close>取消</button><button class="btn btn-primary" id="chain-create">建立利用链</button></div>');
  document.getElementById('chain-create').addEventListener('click', async function () {
    try {
      const r = await api('/chains', { method: 'POST', body: JSON.stringify({ finding_id: finding.id, title: document.getElementById('chain-title').value, depth: parseInt(document.getElementById('chain-depth').value, 10) }) });
      toast('利用链已建立', 'ok'); closeModal(); go('#/chain/' + r.id);
    } catch (e) { toast(e.message, 'err'); }
  });
}
