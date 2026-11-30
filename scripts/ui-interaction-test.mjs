import fs from 'node:fs';
import { spawn } from 'node:child_process';

const CHROME = process.env.CHROME || 'C:/Users/Administrator/AppData/Local/Google/Chrome/Bin/chrome.exe';
const BASE = 'http://127.0.0.1:8787';
const PORT = 9334;
const OUT = './scratchshots';
const demo = JSON.parse(fs.readFileSync('./data/demo.json', 'utf8'));
const PROJECT = demo.project;
const TASK = demo.task;
fs.mkdirSync(OUT, { recursive: true });
const sleep = ms => new Promise(r => setTimeout(r, ms));

const chrome = spawn(CHROME, [
  '--headless=new', '--disable-gpu', '--hide-scrollbars', '--window-size=1500,1300',
  `--user-data-dir=${OUT}/interaction-profile`, `--remote-debugging-port=${PORT}`,
  '--remote-allow-origins=*', '--no-first-run', 'about:blank'
], { stdio: 'ignore' });

let ws, seq = 0;
const pending = new Map();
const exceptions = [];
async function waitChrome() {
  for (let i = 0; i < 80; i++) {
    try { const r = await fetch(`http://127.0.0.1:${PORT}/json/version`); if (r.ok) return; } catch (_) {}
    await sleep(250);
  }
  throw new Error('chrome not ready');
}
function send(method, params = {}) {
  return new Promise((resolve, reject) => {
    const id = ++seq; pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });
}
async function evaluate(expression) {
  const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.text || 'eval error');
  return r.result && r.result.value;
}
async function waitFor(sel, timeout = 8000) {
  const end = Date.now() + timeout;
  while (Date.now() < end) {
    if (await evaluate(`!!document.querySelector(${JSON.stringify(sel)})`).catch(() => false)) return true;
    await sleep(200);
  }
  return false;
}
async function click(sel) {
  return evaluate(`(function(){var el=document.querySelector(${JSON.stringify(sel)}); if(!el) return false; el.click(); return true;})()`);
}
async function hash() { return evaluate('location.hash'); }
async function bodyLen(sel) { return evaluate(`(function(){var el=document.querySelector(${JSON.stringify(sel)});return el?el.innerText.length:0;})()`); }
let failures = 0;
function check(name, ok, detail) {
  console.log((ok ? 'PASS' : 'FAIL') + '  ' + name + (detail ? ' :: ' + detail : ''));
  if (!ok) failures++;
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
      if (msg.error) p.reject(new Error(msg.error.message)); else p.resolve(msg.result);
      return;
    }
    if (msg.method === 'Runtime.exceptionThrown') {
      exceptions.push(msg.params.exceptionDetails.text + ' ' + (msg.params.exceptionDetails.exception && msg.params.exceptionDetails.exception.description || ''));
    }
    if (msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error') {
      exceptions.push('console: ' + (msg.params.args || []).map(a => a.value || a.description || '').join(' '));
    }
  };
  await send('Page.enable'); await send('Runtime.enable'); await send('Network.enable');
  await send('Network.setCacheDisabled', { cacheDisabled: true });
  await send('Page.navigate', { url: BASE + '/' });
  await sleep(1000);
  const login = await evaluate(`(async()=>{const r=await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username:'admin',password:'Anqiong@2026'})});return r.status;})()`);
  check('登录接口', login === 200, 'status=' + login);
  await send('Page.navigate', { url: BASE + '/?it=' + Date.now() + '#/dashboard' });
  await waitFor('#view .stat-value', 15000);

  const navPages = ['dashboard', 'projects', 'tasks', 'assets', 'findings', 'reports', 'lab', 'settings', 'audit'];
  for (const p of navPages) {
    const clicked = await click(`.nav-item[data-page="${p}"]`);
    await sleep(1000);
    const h = await hash();
    const len = await bodyLen('#view');
    check('导航 → ' + p, clicked && h.indexOf('#/' + p) === 0 && len > 80, `hash=${h} len=${len}`);
  }

  await click(`.nav-item[data-page="dashboard"]`); await sleep(900);
  await click('#hero-scan'); await sleep(500);
  check('总览 → 新建任务弹窗', await waitFor('.modal', 4000));
  await click('[data-close]'); await sleep(300);
  const taskRow = await evaluate(`(function(){var el=document.querySelector('tr[data-task-id]'); return el?el.getAttribute('data-task-id'):'';})()`);
  await click('tr[data-task-id]'); await sleep(900);
  const taskHash = await hash();
  check('总览 → 任务行跳转', taskHash.indexOf('#/task/') === 0, `hash=${taskHash} row=${taskRow}`);
  await click(`.nav-item[data-page="dashboard"]`); await sleep(900);
  await click('tr[data-finding-id]'); await sleep(500);
  check('总览 → 漏洞抽屉', await waitFor('.drawer', 4000));
  await click('#drawer-close'); await sleep(300);

  await click(`.nav-item[data-page="projects"]`); await sleep(900);
  await click('.project-card'); await sleep(1000);
  check('项目卡片跳转', (await hash()).indexOf('#/project/') === 0, await hash());
  for (const tab of ['overview', 'tasks', 'assets', 'findings', 'graph', 'reports']) {
    await click(`[data-ptab="${tab}"]`); await sleep(1000);
    const len = await bodyLen('#project-tab-content');
    const hasError = await evaluate(`!!document.querySelector('#project-tab-content .empty') && document.querySelector('#project-tab-content') && document.querySelector('#project-tab-content').innerText.indexOf('加载失败')>=0`);
    check('项目标签 → ' + tab, len > 40 && !hasError, `len=${len}`);
  }
  await click(`.nav-item[data-page="projects"]`); await sleep(800);
  const hasScan = await click('[data-scan]'); await sleep(500);
  check('项目 → 扫描弹窗', hasScan && await waitFor('.modal', 4000));
  await click('[data-close]'); await sleep(300);
  const hasEdit = await click('[data-edit]'); await sleep(500);
  check('项目 → 编辑弹窗', hasEdit && await waitFor('.modal', 4000));
  await click('[data-close]'); await sleep(300);

  await click(`.nav-item[data-page="tasks"]`); await sleep(900);
  await click('tr[data-task-id]'); await sleep(1000);
  check('任务列表 → 任务详情', (await hash()).indexOf('#/task/') === 0, await hash());
  for (const tab of ['logs', 'findings', 'assets', 'ai', 'report']) {
    await click(`[data-ttab="${tab}"]`); await sleep(1200);
    const len = await bodyLen('#task-tab-content');
    check('任务标签 → ' + tab, len > 30, `len=${len}`);
  }

  await click(`.nav-item[data-page="findings"]`); await sleep(900);
  await click('tr[data-finding-id]'); await sleep(500);
  check('漏洞中心 → 抽屉', await waitFor('.drawer', 4000));
  await click('#drawer-close'); await sleep(300);

  await click(`.nav-item[data-page="assets"]`); await sleep(900);
  await click('tr[data-asset-id]'); await sleep(500);
  check('资产 → 详情弹窗', await waitFor('.modal', 4000));
  await click('[data-close]'); await sleep(300);

  await click(`.nav-item[data-page="reports"]`); await sleep(900);
  const hasReport = await click('[data-report]'); await sleep(500);
  check('报告 → 查看弹窗', hasReport && await waitFor('.modal', 4000));
  await click('[data-close]'); await sleep(300);

  await click(`.nav-item[data-page="settings"]`); await sleep(900);
  await click('#provider-add'); await sleep(500);
  check('设置 → 添加模型弹窗', await waitFor('.modal', 4000));
  await click('[data-close]'); await sleep(300);
  await click(`.nav-item[data-page="settings"]`); await sleep(800);
  await evaluate(`location.hash='#/settings/tools'`); await sleep(1000);
  check('设置 → 工具链', await evaluate(`!!document.getElementById('s-save')`));
  await evaluate(`location.hash='#/settings/platform'`); await sleep(1000);
  check('设置 → 平台/改密', await evaluate(`!!document.getElementById('cp-save')`));

  await click(`.nav-item[data-page="lab"]`); await sleep(900);
  const hasImport = await click('[data-lab-import]'); await sleep(500);
  check('靶场 → 导入弹窗', hasImport && await waitFor('.modal', 4000));
  await click('[data-close]'); await sleep(300);

  await click(`.nav-item[data-page="dashboard"]`); await sleep(900);
  await evaluate(`document.dispatchEvent(new KeyboardEvent('keydown',{key:'k',ctrlKey:true,bubbles:true}))`); await sleep(500);
  check('Ctrl+K 命令面板', await waitFor('.cmd', 4000));
  await evaluate(`document.getElementById('cmd-input').value='项目'; document.getElementById('cmd-input').dispatchEvent(new Event('input',{bubbles:true}))`); await sleep(300);
  const cmdItems = await evaluate(`document.querySelectorAll('.cmd-item').length`);
  check('命令面板搜索', cmdItems > 0, 'items=' + cmdItems);
  await evaluate(`closeCommandPalette()`); await sleep(300);

  check('无前端异常', exceptions.length === 0, exceptions.slice(0, 3).join(' | '));
  console.log('FAILURES', failures);
  ws.close(); chrome.kill();
  process.exitCode = failures ? 1 : 0;
}

main().catch(e => { console.error('FAIL', e); try { chrome.kill(); } catch (_) {} process.exit(1); });
