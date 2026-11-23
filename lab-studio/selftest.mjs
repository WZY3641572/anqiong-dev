'use strict';
// Lab Studio 自测：生成 → 启动 → 漏洞逐项验证 → 停止 → 组网 → 负向用例
import net from 'node:net';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const PORT = 8794;
const BASE = 'http://127.0.0.1:' + PORT;
const DATA = fs.mkdtempSync(path.join(os.tmpdir(), 'anqiong-labtest-'));
const sleep = (ms) => new Promise(r => setTimeout(r, ms));
let pass = 0, fail = 0;
const failures = [];

function check(name, cond, detail) {
  if (cond) { pass++; console.log('  PASS', name); }
  else { fail++; failures.push(name + (detail ? ' :: ' + detail : '')); console.log('  FAIL', name, detail || ''); }
}
function portOpen(port) {
  return new Promise(resolve => {
    const s = net.createConnection({ host: '127.0.0.1', port });
    let done = false;
    const fin = v => { if (done) return; done = true; try { s.destroy(); } catch (_) {} resolve(v); };
    s.once('connect', () => fin(true)); s.once('error', () => fin(false));
    setTimeout(() => fin(false), 1200);
  });
}
async function req(url, opts) {
  const r = await fetch(url, opts);
  const text = await r.text();
  return { status: r.status, text, headers: r.headers };
}
async function api(p, opts) {
  const r = await fetch(BASE + p, opts);
  const text = await r.text();
  let data; try { data = JSON.parse(text); } catch (_) { data = text; }
  return { status: r.status, data, text };
}

const server = spawn(process.execPath, [path.join(__dirname, 'server.mjs')], {
  env: {
    ...process.env,
    LAB_STUDIO_PORT: String(PORT), LAB_STUDIO_DATA: DATA, LAB_STUDIO_TEST: '1',
    LAB_STUDIO_BASE: 'http://127.0.0.1:8787',
    LAB_STUDIO_AUTH_BASE: 'http://127.0.0.1:8787',
    LAB_BIND: '127.0.0.1', LAB_DIRECT_HOST: '127.0.0.1', LAB_PLATFORM_HOST: '127.0.0.1'
  },
  stdio: ['ignore', 'pipe', 'pipe']
});
server.stdout.on('data', d => process.stdout.write('  [srv] ' + d));
server.stderr.on('data', d => process.stdout.write('  [srv:err] ' + d));

async function waitServer() {
  for (let i = 0; i < 50; i++) {
    try { const r = await fetch(BASE + '/api/labs'); if (r.ok) return; } catch (_) {}
    await sleep(200);
  }
  throw new Error('lab-studio test server did not start');
}

async function waitJob(jid, timeoutMs = 240000) {
  const start = Date.now();
  while (Date.now() - start < timeoutMs) {
    const r = await api('/api/jobs/' + jid);
    if (r.data.status === 'done') return r.data.result;
    if (r.data.status === 'failed') throw new Error('job failed: ' + r.data.error);
    await sleep(1500);
  }
  throw new Error('job timeout');
}

async function testWeb() {
  console.log('\n[1] Web lab: generate → start → vuln matrix');
  const gen = await api('/api/generate', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ prompt: 'Web渗透赛：弱口令、SQL注入、路径穿越、.env泄露、Git泄露、XSS', port: 19400, labType: 'web' }) });
  check('generate 201', gen.status === 201, gen.status + ' ' + gen.text.slice(0, 120));
  const spec = gen.data;
  check('modules parsed', ['weak_auth','sqli','traversal','env','git','xss'].every(m => spec.modules.includes(m)), spec.modules.join(','));
  check('flags >= 4', (spec.flags || []).length >= 4, String((spec.flags || []).length));

  const st = await api('/api/labs/' + spec.id + '/start', { method: 'POST' });
  check('start 200', st.status === 200, JSON.stringify(st.data));
  check('port 19400 open', await portOpen(19400));
  check('port 19401 open', await portOpen(19401));
  check('port 19402 open', await portOpen(19402));

  const base = 'http://127.0.0.1:19400';
  const home = await req(base + '/');
  check('homepage 200', home.status === 200);
  check('home has login form', /type="password"/i.test(home.text));
  check('home has nav /search', home.text.includes('/search?q=test'));
  check('home has nav /download', home.text.includes('/download?file=readme.txt'));

  const login = await req(base + '/login', { method: 'POST', headers: { 'content-type': 'application/x-www-form-urlencoded' }, body: 'username=admin&password=admin&submit=Login', redirect: 'manual' });
  check('weak auth 200 + dashboard', login.status === 200 && /dashboard/i.test(login.text) && /logout/i.test(login.text), String(login.status));
  const dash = await req(base + '/dashboard');
  check('dashboard 200 + Logout', dash.status === 200 && /logout/i.test(dash.text));

  const sqliErr = await req(base + "/search?q=1'");
  check('sqli error 500', sqliErr.status === 500);
  check('sqli error signature', /SQL syntax/i.test(sqliErr.text));
  const f2 = (spec.flags.find(f => f.id === 'flag_2') || {}).value;
  const sqliFlag = await req(base + "/search?q=1'+UNION+SELECT+flag--");
  check('sqli union returns flag', !!f2 && sqliFlag.text.includes(f2), f2 || 'no flag_2');

  const trav = await req(base + '/download?file=../../../../etc/passwd');
  check('traversal passwd', trav.text.includes('root:x:0:0'));
  const f3 = (spec.flags.find(f => f.id === 'flag_3') || {}).value;
  const travFlag = await req(base + '/download?file=flag.txt');
  check('traversal flag', !!f3 && travFlag.text.includes(f3), f3 || 'no flag_3');

  const env = await req(base + '/.env');
  check('.env 200', env.status === 200);
  check('.env DB_PASSWORD', env.text.includes('DB_PASSWORD'));
  const git = await req(base + '/.git/config');
  check('.git config markers', git.text.includes('[core]') && git.text.includes('repositoryformatversion'));

  const xssPayload = '"><anqiongtest>';
  const xss = await req(base + '/search?q=' + encodeURIComponent(xssPayload));
  check('xss reflected', xss.text.includes(xssPayload), String(xss.status));

  const unknown = await req(base + '/definitely-not-found-xyz');
  check('unknown path 404', unknown.status === 404, String(unknown.status));
  const backup = await req(base + '/backup.zip');
  check('no fake backup false positive', backup.status === 404, String(backup.status));

  console.log('  validation job...');
  const v = await api('/api/labs/' + spec.id + '/validate', { method: 'POST' });
  check('validate accepted 202', v.status === 202 && !!v.data.job_id, JSON.stringify(v.data));
  const result = await waitJob(v.data.job_id);
  check('direct 100%', result.coverage.direct_pass === result.coverage.direct_total, JSON.stringify(result.coverage));
  check('platform coverage present', typeof result.coverage.platform_coverage === 'number', JSON.stringify(result.coverage));
  fs.writeFileSync(path.join(DATA, '..', 'anqiong-labtest-web-result.json'), JSON.stringify(result, null, 2));

  const stop = await api('/api/labs/' + spec.id + '/stop', { method: 'POST' });
  check('stop 200', stop.status === 200, JSON.stringify(stop.data));
  await sleep(600);
  check('port 19400 closed', !(await portOpen(19400)));
  await api('/api/labs/' + spec.id, { method: 'DELETE' });
}

async function testNetwork() {
  console.log('\n[2] Network lab: generate → start → service matrix');
  const gen = await api('/api/generate', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ preset: 'simple_dmz', port: 20900, labType: 'network' }) });
  check('network generate 201', gen.status === 201, gen.text.slice(0, 120));
  const spec = gen.data;
  check('network has 3 hosts', (spec.hosts || []).length === 3, String((spec.hosts || []).length));
  check('network type', spec.labType === 'network');
  const st = await api('/api/labs/' + spec.id + '/start', { method: 'POST' });
  check('network start 200', st.status === 200, JSON.stringify(st.data));
  for (const h of spec.hosts) check('host port open ' + h.port, await portOpen(h.port));

  const web = await req('http://127.0.0.1:20900/');
  check('network web 200', web.status === 200);
  const docker = await req('http://127.0.0.1:20920/version');
  check('docker /version ApiVersion', docker.text.includes('ApiVersion'));
  const redis = await new Promise(resolve => {
    const s = net.createConnection({ host: '127.0.0.1', port: 20910 });
    let data = ''; s.once('connect', () => s.write('*1\r\n$4\r\nINFO\r\n'));
    s.on('data', d => { data += d.toString(); resolve(data); s.destroy(); });
    setTimeout(() => resolve(data), 3000);
  });
  check('redis INFO', redis.includes('redis_version'), redis.slice(0, 80));
  check('redis flag', (spec.flags || []).some(f => redis.includes(f.value)));

  console.log('  network validation job (direct + platform)...');
  const v = await api('/api/labs/' + spec.id + '/validate', { method: 'POST' });
  check('network validate accepted 202', v.status === 202 && !!v.data.job_id, JSON.stringify(v.data));
  const result = await waitJob(v.data.job_id, 300000);
  check('network direct 100%', result.coverage.direct_pass === result.coverage.direct_total, JSON.stringify(result.coverage.host_results));
  check('network platform result', !!result.platform, JSON.stringify(result.platform));
  fs.writeFileSync(path.join(DATA, '..', 'anqiong-labtest-net-result.json'), JSON.stringify(result, null, 2));
  await api('/api/labs/' + spec.id + '/stop', { method: 'POST' });
  await sleep(600);
  for (const h of spec.hosts) check('host port closed ' + h.port, !(await portOpen(h.port)));
  await api('/api/labs/' + spec.id, { method: 'DELETE' });
}

async function testServices() {
  console.log('\n[3] Services lab: all 6 protocol simulators');
  const gen = await api('/api/generate', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ preset: 'services_only', port: 21000, labType: 'network' }) });
  check('services generate 201', gen.status === 201, gen.text.slice(0, 120));
  const spec = gen.data;
  check('services has 6 hosts', (spec.hosts || []).length === 6, String((spec.hosts || []).length));
  const st = await api('/api/labs/' + spec.id + '/start', { method: 'POST' });
  check('services start 200', st.status === 200, JSON.stringify(st.data));
  for (const h of spec.hosts) check('service port open ' + h.role + ':' + h.port, await portOpen(h.port));
  const byRole = {};
  for (const h of spec.hosts) byRole[h.role] = h;
  const es = await req('http://127.0.0.1:' + byRole.elasticsearch.port + '/');
  check('ES cluster_name', es.text.includes('cluster_name'));
  const docker = await req('http://127.0.0.1:' + byRole.docker_api.port + '/version');
  check('Docker ApiVersion', docker.text.includes('ApiVersion'));
  const redis = await new Promise(resolve => {
    const s = net.createConnection({ host: '127.0.0.1', port: byRole.redis.port });
    let data = ''; s.once('connect', () => s.write('*1\r\n$4\r\nINFO\r\n'));
    s.on('data', d => { data += d.toString(); resolve(data); s.destroy(); });
    setTimeout(() => resolve(data), 3000);
  });
  check('Redis INFO', redis.includes('redis_version'));
  const mysql = await new Promise(resolve => {
    const s = net.createConnection({ host: '127.0.0.1', port: byRole.mysql.port });
    let buf = Buffer.alloc(0);
    s.on('data', d => { buf = Buffer.concat([buf, d]); if (buf.length > 20) { resolve(buf); s.destroy(); } });
    setTimeout(() => resolve(buf), 3000);
  });
  check('MySQL handshake version', mysql.length > 20 && mysql.toString('latin1').includes('8.0.35'), mysql.length + 'b');
  const ssh = await new Promise(resolve => {
    const s = net.createConnection({ host: '127.0.0.1', port: byRole.ssh.port });
    let data = ''; s.on('data', d => { data += d.toString(); resolve(data); s.destroy(); });
    setTimeout(() => resolve(data), 3000);
  });
  check('SSH banner', /SSH-2\.0/.test(ssh), ssh.slice(0, 40));
  const ftp = await new Promise(resolve => {
    const s = net.createConnection({ host: '127.0.0.1', port: byRole.ftp.port });
    let data = ''; s.on('data', d => { data += d.toString(); resolve(data); s.destroy(); });
    setTimeout(() => resolve(data), 3000);
  });
  check('FTP 220 banner', /^220/.test(ftp), ftp.slice(0, 40));
  await api('/api/labs/' + spec.id + '/stop', { method: 'POST' });
  await sleep(600);
  for (const h of spec.hosts) check('service port closed ' + h.port, !(await portOpen(h.port)));
  await api('/api/labs/' + spec.id, { method: 'DELETE' });
}

async function testNegative() {
  console.log('\n[3] Negative / security cases');
  const bad = await api('/api/labs/..%2F..%2Fdata/start', { method: 'POST' });
  check('path traversal id rejected', bad.status === 400 || bad.status === 500, String(bad.status));
  const missing = await api('/api/labs/does_not_exist/start', { method: 'POST' });
  check('missing lab 500/404', missing.status === 500 || missing.status === 404, String(missing.status));
  const badJob = await api('/api/jobs/not-a-job');
  check('missing job 404', badJob.status === 404);
  const badGen = await api('/api/generate', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{bad json' });
  check('malformed generate handled', badGen.status === 201 || badGen.status === 500, String(badGen.status));
}

try {
  await waitServer();
  const only = process.env.ONLY || '';
  if (!only || only === 'web') await testWeb();
  if (!only || only === 'network') await testNetwork();
  if (!only || only === 'services') await testServices();
  if (!only || only === 'negative') await testNegative();
} catch (e) {
  fail++;
  failures.push('runner: ' + e.message);
  console.error('RUNNER ERROR', e);
} finally {
  console.log('\n==== RESULT ====');
  console.log('PASS', pass, 'FAIL', fail);
  if (failures.length) console.log('FAILURES:\n - ' + failures.join('\n - '));
  try { server.kill(); } catch (_) {}
  await sleep(500);
  try { fs.rmSync(DATA, { recursive: true, force: true }); } catch (_) {}
  process.exit(fail ? 1 : 0);
}
