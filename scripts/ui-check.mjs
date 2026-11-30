import fs from 'node:fs';
import { spawn } from 'node:child_process';

const CHROME = process.env.CHROME || 'C:/Users/Administrator/AppData/Local/Google/Chrome/Bin/chrome.exe';
const BASE = 'http://127.0.0.1:8787';
const PORT = 9333;
const OUT = process.env.OUT || './scratchshots';
const demo = fs.existsSync('./data/demo.json') ? JSON.parse(fs.readFileSync('./data/demo.json', 'utf8')) : {};
const PROJECT = demo.project || '85a0958f707c116c';
const TASK = demo.task || '8e8dbe7384474a48';

fs.mkdirSync(OUT, { recursive: true });
const sleep = ms => new Promise(r => setTimeout(r, ms));

const chrome = spawn(CHROME, [
  '--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
  '--hide-scrollbars', '--window-size=1500,1300', `--user-data-dir=${OUT}/profile`,
  `--remote-debugging-port=${PORT}`, '--remote-allow-origins=*', 'about:blank'
], { stdio: 'ignore' });

let ws;
let seq = 0;
const pending = new Map();
const events = new Map();

async function waitChrome() {
  for (let i = 0; i < 80; i++) {
    try {
      const r = await fetch(`http://127.0.0.1:${PORT}/json/version`);
      if (r.ok) return;
    } catch (_) {}
    await sleep(250);
  }
  throw new Error('chrome not ready');
}

function on(method, fn) {
  if (!events.has(method)) events.set(method, []);
  events.get(method).push(fn);
}

function send(method, params = {}) {
  return new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });
}

function evaluate(expression) {
  return send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true }).then(r => {
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.text || 'evaluate error');
    return r.result && r.result.value;
  });
}

async function waitFor(selector, timeout = 12000) {
  const end = Date.now() + timeout;
  while (Date.now() < end) {
    const ok = await evaluate(`!!document.querySelector(${JSON.stringify(selector)})`).catch(() => false);
    if (ok) return true;
    await sleep(250);
  }
  return false;
}

async function shot(name) {
  const r = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false });
  fs.writeFileSync(`${OUT}/${name}.png`, Buffer.from(r.data, 'base64'));
  console.log('SHOT', name);
}

async function main() {
  await waitChrome();
  const list = await fetch(`http://127.0.0.1:${PORT}/json/list`).then(r => r.json());
  const page = list.find(t => t.type === 'page');
  ws = new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });
  ws.onmessage = ev => {
    const msg = JSON.parse(ev.data);
    if (msg.id && pending.has(msg.id)) {
      const p = pending.get(msg.id); pending.delete(msg.id);
      if (msg.error) p.reject(new Error(msg.error.message));
      else p.resolve(msg.result);
      return;
    }
    if (msg.method) {
      if (msg.method === 'Runtime.exceptionThrown') {
        console.log('PAGE_EXCEPTION', msg.params.exceptionDetails.text, msg.params.exceptionDetails.exception && msg.params.exceptionDetails.exception.description);
      }
      if (msg.method === 'Runtime.consoleAPICalled') {
        const args = (msg.params.args || []).map(a => a.value || a.description || '').join(' ');
        if (msg.params.type === 'error') console.log('CONSOLE_ERROR', args);
      }
      (events.get(msg.method) || []).forEach(fn => fn(msg.params));
    }
  };
  await send('Page.enable');
  await send('Runtime.enable');
  await send('Network.enable');
  await send('Network.setCacheDisabled', { cacheDisabled: true });
  await send('Page.navigate', { url: BASE + '/' });
  await sleep(1200);

  const login = await evaluate(`(async()=>{const r=await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username:'admin',password:'Anqiong@2026'})});return r.status;})()`);
  console.log('LOGIN_STATUS', login);
  await send('Page.navigate', { url: BASE + '/?r=' + Date.now() + '#/dashboard' });
  await waitFor('#view .stat-value', 15000);
  await sleep(900);

  const routes = [
    ['dashboard', '#/dashboard', '.stat-value'],
    ['projects', '#/projects', '.project-card'],
    ['project', `#/project/${PROJECT}`, '#project-tab-content .stat-card'],
    ['tasks', '#/tasks', '#tasks-table table'],
    ['task', `#/task/${TASK}`, '#log-console'],
    ['findings', '#/findings', '#f-table table'],
    ['assets', '#/assets', '#a-table table'],
    ['reports', '#/reports', '.card'],
    ['lab', '#/lab', '.lab-card'],
    ['settings', '#/settings/providers', '#settings-content'],
    ['settings-platform', '#/settings/platform', '#cp-save'],
    ['audit', '#/audit', '.card']
  ];
  for (const [name, hash, sel] of routes) {
    await evaluate(`location.hash = ${JSON.stringify(hash)}`);
    const ok = await waitFor(sel, 10000);
    await sleep(900);
    await evaluate(`(function(){var v=document.getElementById('view'); if(v) v.scrollTop=0;})()`);
    const bodyLen = await evaluate('document.body.innerText.length');
    console.log('PAGE', name, 'ok=', ok, 'textlen=', bodyLen);
    await shot(name);
  }

  await evaluate(`location.hash = ${JSON.stringify('#/project/' + PROJECT)}`);
  await waitFor('[data-ptab="graph"]', 10000);
  await evaluate(`document.querySelector('[data-ptab="graph"]').click()`);
  await waitFor('#graph-svg-wrap svg', 10000);
  await sleep(700);
  await shot('project-graph');

  await evaluate(`location.hash = ${JSON.stringify('#/task/' + TASK)}`);
  await waitFor('[data-ttab="ai"]', 10000);
  await evaluate(`document.querySelector('[data-ttab="ai"]').click()`);
  await waitFor('#task-tab-content .md', 10000);
  await sleep(600);
  await shot('task-ai');
  await evaluate(`document.querySelector('[data-ttab="report"]').click()`);
  await waitFor('#task-tab-content .md', 10000);
  await sleep(700);
  const hasAI = await evaluate(`document.getElementById('task-tab-content').innerText.includes('智能分析结论')`);
  console.log('REPORT_HAS_AI', hasAI);
  await shot('task-report');

  await evaluate(`location.hash = '#/findings'`);
  await waitFor('[data-finding-id]', 10000);
  await evaluate(`document.querySelector('[data-finding-id]').click()`);
  await waitFor('.drawer', 8000);
  await sleep(500);
  await shot('finding-drawer');
  await evaluate(`document.getElementById('drawer-close').click()`);

  await evaluate(`location.hash = '#/tasks'`);
  await waitFor('#tasks-new', 10000);
  await evaluate(`document.getElementById('cmd-trigger').click()`);
  await waitFor('.cmd', 5000);
  await sleep(400);
  await shot('command-palette');
  await evaluate(`closeCommandPalette()`);
  await evaluate(`document.getElementById('tasks-new').click()`);
  await waitFor('.modal', 8000);
  await sleep(500);
  await shot('task-modal');
  await evaluate(`document.querySelector('[data-close]').click()`);

  await send('Emulation.setDeviceMetricsOverride', { width: 430, height: 900, deviceScaleFactor: 2, mobile: true });
  await evaluate(`location.hash = '#/dashboard'`);
  await sleep(1400);
  await shot('mobile-dashboard');
  await evaluate(`document.getElementById('menu-btn').click()`);
  await sleep(400);
  await shot('mobile-menu');
  const errors = await evaluate(`(function(){return window.__errors||[]})()`).catch(() => []);
  console.log('DONE', errors);
  ws.close();
  chrome.kill();
}

main().catch(e => { console.error('FAIL', e); try { chrome.kill(); } catch (_) {} process.exit(1); });
