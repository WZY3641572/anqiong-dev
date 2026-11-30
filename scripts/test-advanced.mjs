import fs from 'node:fs';

const BASE = 'http://127.0.0.1:8787';
let cookie = '';
async function api(path, options = {}) {
  const opts = Object.assign({}, options);
  opts.headers = Object.assign({}, options.headers || {});
  if (cookie) opts.headers.Cookie = cookie;
  if (opts.body && typeof opts.body !== 'string') {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch(BASE + '/api' + path, opts);
  const sc = res.headers.get('set-cookie');
  if (sc) cookie = sc.split(';')[0];
  const text = await res.text();
  let data = text;
  try { data = JSON.parse(text); } catch (_) {}
  if (!res.ok) throw new Error((data && data.error) || ('HTTP ' + res.status));
  return data;
}

async function main() {
  await api('/login', { method: 'POST', body: { username: 'admin', password: 'Anqiong@2026' } });
  const demo = JSON.parse(fs.readFileSync('./data/demo.json', 'utf8'));
  const project = await api('/projects/' + demo.project);
  const task = await api('/projects/' + project.id + '/tasks', { method: 'POST', body: {
    name: '增强引擎验证 · 爬虫/主动检测',
    mode: 'full',
    options: {
      targets: project.targets,
      ports: 'custom', custom_ports: '18080',
      http_probe: true, path_scan: true, checks: [],
      nuclei: false, ai: false, intensity: 'normal', timeout: 3, max_hosts: 8,
      crawl: true, subdomain: false, active_checks: true
    }
  }});
  console.log('TASK', task.id);
  const started = Date.now();
  while (Date.now() - started < 300000) {
    const t = await api('/tasks/' + task.id);
    console.log('STATUS', t.status, t.stage, t.progress + '%');
    if (t.status === 'done' || t.status === 'failed' || t.status === 'stopped') break;
    await new Promise(r => setTimeout(r, 3000));
  }
  const findings = await api('/tasks/' + task.id + '/findings');
  const assets = await api('/tasks/' + task.id + '/assets');
  const byCheck = {};
  for (const f of findings) byCheck[f.check_id] = (byCheck[f.check_id] || 0) + 1;
  const byKind = {};
  for (const a of assets) byKind[a.kind] = (byKind[a.kind] || 0) + 1;
  console.log('FINDINGS', findings.length, JSON.stringify(byCheck));
  console.log('ASSETS', assets.length, JSON.stringify(byKind));
  for (const f of findings.filter(x => ['js_secret','reflected_xss','sqli_error','path_traversal','sensitive_files'].includes(x.check_id))) {
    console.log('NEW', f.check_id, '|', f.severity, '|', f.title, '|', f.url);
  }
  const logs = await api('/tasks/' + task.id + '/logs?limit=400');
  console.log('CRAWL_LOGS', JSON.stringify((logs || []).filter(l => l.message.includes('爬取') || l.message.includes('爬虫阶段')).map(l => l.message)));
  fs.writeFileSync('./data/advanced-task.json', JSON.stringify({ project: project.id, task: task.id }, null, 2));
}

main().catch(e => { console.error('FAIL', e); process.exit(1); });
