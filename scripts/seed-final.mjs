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
    name: '全链检测 · 攻防演练',
    mode: 'ai',
    options: {
      targets: project.targets,
      ports: 'custom', custom_ports: '18080',
      http_probe: true, path_scan: true, checks: [],
      nuclei: false, ai: true, intensity: 'normal', timeout: 3, max_hosts: 8,
      crawl: true, subdomain: false, active_checks: true
    }
  }});
  console.log('TASK', task.id);
  const started = Date.now();
  let last = '';
  while (Date.now() - started < 900000) {
    const t = await api('/tasks/' + task.id);
    const line = t.status + ' ' + t.stage + ' ' + t.progress + '%';
    if (line !== last) { console.log('STATUS', line); last = line; }
    if (t.status === 'done' || t.status === 'failed' || t.status === 'stopped') break;
    await new Promise(r => setTimeout(r, 4000));
  }
  const final = await api('/tasks/' + task.id);
  const findings = await api('/tasks/' + task.id + '/findings');
  const assets = await api('/tasks/' + task.id + '/assets');
  console.log('RESULT', JSON.stringify({ status: final.status, findings: findings.length, assets: assets.length, ai: (final.ai_summary || '').length }));
  console.log('AI_SUMMARY', (final.ai_summary || '').slice(0, 600));
  const report = await api('/tasks/' + task.id + '/report').catch(() => null);
  console.log('REPORT', report ? { len: (report.content || '').length, hasAI: (report.content || '').includes('智能分析结论') } : null);
  fs.writeFileSync('./data/demo.json', JSON.stringify({ project: project.id, task: task.id }, null, 2));
}

main().catch(e => { console.error('FAIL', e); process.exit(1); });
