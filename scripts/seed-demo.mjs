import fs from 'node:fs';

const BASE = process.env.BASE || 'http://127.0.0.1:8787';
const USER = process.env.ANQIONG_USER || 'admin';
const PASS = process.env.ANQIONG_PASS || 'Anqiong@2026';

let cookie = '';
async function api(path, options = {}) {
  const opts = Object.assign({}, options);
  opts.headers = Object.assign({ 'Content-Type': 'application/json' }, options.headers || {});
  if (cookie) opts.headers.Cookie = cookie;
  if (opts.body && typeof opts.body !== 'string') opts.body = JSON.stringify(opts.body);
  const res = await fetch(BASE + '/api' + path, opts);
  const setCookie = res.headers.get('set-cookie');
  if (setCookie) cookie = setCookie.split(';')[0];
  const text = await res.text();
  let data = text;
  try { data = JSON.parse(text); } catch (_) {}
  if (!res.ok) throw new Error((data && data.error) || ('HTTP ' + res.status));
  return data;
}

async function main() {
  await api('/login', { method: 'POST', body: { username: USER, password: PASS } });
  const projects = await api('/projects');
  for (const p of projects) {
    if (p.name.indexOf('Mock') >= 0 || p.name.indexOf('演示靶场') >= 0) {
      await api('/projects/' + p.id, { method: 'DELETE' }).catch(() => {});
      console.log('deleted', p.name);
    }
  }
  const project = await api('/projects', { method: 'POST', body: {
    name: '黯穹内网演示靶场',
    client: '安全实验室',
    description: '用于验证黯穹全链能力的自建靶标：信息泄露、弱口令、未授权访问与 API 暴露。',
    authorization_basis: '自建隔离靶场 / 实验室授权 ANQIONG-DEMO-2026',
    authorized: true,
    targets: ['http://127.0.0.1:18080']
  }});
  console.log('PROJECT', project.id, project.name);
  const task = await api('/projects/' + project.id + '/tasks', { method: 'POST', body: {
    name: '全链检测 · Mock 靶标',
    mode: 'full',
    options: {
      targets: ['http://127.0.0.1:18080'],
      ports: 'custom', custom_ports: '18080',
      http_probe: true, path_scan: true, checks: [],
      nuclei: false, ai: false, intensity: 'normal', timeout: 3, max_hosts: 4
    }
  }});
  console.log('TASK', task.id, task.name);
  const started = Date.now();
  while (Date.now() - started < 180000) {
    const t = await api('/tasks/' + task.id);
    console.log('STATUS', t.status, t.stage, t.progress + '%');
    if (t.status === 'done' || t.status === 'failed' || t.status === 'stopped') break;
    await new Promise(r => setTimeout(r, 3000));
  }
  const findings = await api('/tasks/' + task.id + '/findings');
  const assets = await api('/tasks/' + task.id + '/assets');
  console.log('RESULT', JSON.stringify({ project: project.id, task: task.id, findings: findings.length, assets: assets.length }));
  fs.writeFileSync('./data/demo.json', JSON.stringify({ project: project.id, task: task.id }, null, 2));
}

main().catch(e => { console.error('FAIL', e); process.exit(1); });
