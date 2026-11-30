import fs from 'node:fs';
import { spawn } from 'node:child_process';

const CHROME = process.env.CHROME || 'C:/Users/Administrator/AppData/Local/Google/Chrome/Bin/chrome.exe';
const BASE = 'http://127.0.0.1:8787';
const PORT = 9335;
const OUT = './scratchshots';
fs.mkdirSync(OUT, { recursive: true });
const demo = JSON.parse(fs.readFileSync('./data/demo.json', 'utf8'));
const sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn(CHROME, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--window-size=1500,1300', `--user-data-dir=${OUT}/forms-profile`, `--remote-debugging-port=${PORT}`, '--remote-allow-origins=*', '--no-first-run', 'about:blank'], { stdio: 'ignore' });
let ws, seq = 0;
const pending = new Map();
const exceptions = [];
async function waitChrome() { for (let i = 0; i < 80; i++) { try { if ((await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok) return; } catch (_) {} await sleep(250); } throw new Error('chrome not ready'); }
function send(method, params = {}) { return new Promise((resolve, reject) => { const id = ++seq; pending.set(id, { resolve, reject }); ws.send(JSON.stringify({ id, method, params })); }); }
async function evaluate(expression) { const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.text || 'eval'); return r.result && r.result.value; }
async function waitFor(sel, timeout = 8000) { const end = Date.now() + timeout; while (Date.now() < end) { if (await evaluate(`!!document.querySelector(${JSON.stringify(sel)})`).catch(() => false)) return true; await sleep(200); } return false; }
async function click(sel) { return evaluate(`(function(){var el=document.querySelector(${JSON.stringify(sel)});if(!el)return false;el.click();return true;})()`); }
async function setValue(sel, value) { return evaluate(`(function(){var el=document.querySelector(${JSON.stringify(sel)});if(!el)return false;el.value=${JSON.stringify(value)};el.dispatchEvent(new Event('input',{bubbles:true}));el.dispatchEvent(new Event('change',{bubbles:true}));return true;})()`); }
async function setChecked(sel, checked) { return evaluate(`(function(){var el=document.querySelector(${JSON.stringify(sel)});if(!el)return false;el.checked=${checked};return true;})()`); }
async function hash() { return evaluate('location.hash'); }
async function pageApi(method, path, body) {
  const bodyExpr = body ? 'JSON.stringify(' + JSON.stringify(body) + ')' : 'undefined';
  return evaluate(`(async()=>{const r=await fetch('/api${path}',{method:${JSON.stringify(method)},headers:{'Content-Type':'application/json'},body:${bodyExpr}});const t=await r.text();let d=t;try{d=JSON.parse(t)}catch(_){}return {status:r.status,data:d}})()`);
}
let fails = 0;
function check(name, ok, detail) { console.log((ok ? 'PASS' : 'FAIL') + '  ' + name + (detail ? ' :: ' + detail : '')); if (!ok) fails++; }

async function main() {
  await waitChrome();
  const list = await fetch(`http://127.0.0.1:${PORT}/json/list`).then(r => r.json());
  ws = new WebSocket(list.find(t => t.type === 'page').webSocketDebuggerUrl);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });
  ws.onmessage = ev => {
    const m = JSON.parse(ev.data);
    if (m.id && pending.has(m.id)) { const p = pending.get(m.id); pending.delete(m.id); if (m.error) p.reject(new Error(m.error.message)); else p.resolve(m.result); return; }
    if (m.method === 'Runtime.exceptionThrown') exceptions.push(m.params.exceptionDetails.text);
    if (m.method === 'Runtime.consoleAPICalled' && m.params.type === 'error') exceptions.push((m.params.args || []).map(a => a.value || a.description || '').join(' '));
  };
  await send('Page.enable'); await send('Runtime.enable'); await send('Network.enable'); await send('Network.setCacheDisabled', { cacheDisabled: true });
  await send('Page.navigate', { url: BASE + '/' }); await sleep(900);
  const status = await pageApi('POST', '/login', { username: 'admin', password: 'Anqiong@2026' });
  check('登录', status.status === 200, 'status=' + status.status);
  await send('Page.navigate', { url: BASE + '/?forms=' + Date.now() + '#/dashboard' }); await waitFor('#view .stat-value', 15000);

  const stat = await click('.stat-card[data-goto="#/projects"]'); await sleep(800);
  check('总览统计卡可点击', stat && (await hash()) === '#/projects', 'hash=' + (await hash()));

  await click(`.nav-item[data-page="lab"]`); await sleep(900);
  const labClicked = await click('[data-lab-start="web-basic"]'); await sleep(500);
  const dockerHelp = await waitFor('.modal', 3000);
  const helpText = await evaluate(`document.querySelector('.modal')?document.querySelector('.modal').innerText:''`);
  check('Docker 未就绪时有说明', labClicked && dockerHelp && helpText.includes('重启'), helpText.slice(0, 40));
  await click('[data-close]'); await sleep(300);

  await click(`.nav-item[data-page="projects"]`); await sleep(800);
  await click('#proj-new'); await sleep(400);
  check('打开新建项目弹窗', await waitFor('#p-name', 3000));
  await setValue('#p-name', 'UI 表单测试项目');
  await setValue('#p-client', '自动化回归');
  await setValue('#p-targets', 'http://127.0.0.1:18080');
  await setValue('#p-basis', 'UI-FORM-TEST');
  await setChecked('#p-auth', true);
  await click('#p-save'); await sleep(1200);
  const projectHash = await hash();
  check('UI 创建项目', projectHash.indexOf('#/project/') === 0, projectHash);
  const projectID = projectHash.split('/').pop();

  await click('#proj-task'); await sleep(500);
  check('打开新建任务弹窗', await waitFor('#t-name', 3000));
  await setValue('#t-name', 'UI 表单测试任务');
  await setValue('#t-mode', 'recon');
  await setValue('#t-ports', 'custom');
  await setValue('#t-custom', '18080');
  await setChecked('#t-http', true);
  await setChecked('#t-paths', false);
  await setChecked('#t-crawl', false);
  await setChecked('#t-subdomain', false);
  await setChecked('#t-active', false);
  await setChecked('#t-nuclei', false);
  await setChecked('#t-ai', false);
  await click('#t-save');
  let taskHash = '';
  for (let i = 0; i < 20; i++) { taskHash = await hash(); if (taskHash.indexOf('#/task/') === 0) break; await sleep(300); }
  check('UI 创建任务并跳转', taskHash.indexOf('#/task/') === 0, taskHash);
  const taskID = taskHash.split('/').pop();
  let done = false;
  for (let i = 0; i < 60; i++) {
    const t = await pageApi('GET', '/tasks/' + taskID);
    if (t.status === 200 && (t.data.status === 'done' || t.data.status === 'failed' || t.data.status === 'stopped')) { done = t.data.status === 'done'; break; }
    await sleep(1000);
  }
  check('UI 任务执行完成', done, 'task=' + taskID);

  await pageApi('DELETE', '/tasks/' + taskID);
  await pageApi('DELETE', '/projects/' + projectID);
  check('清理 UI 测试项目', (await pageApi('GET', '/projects/' + projectID)).status === 404);

  await evaluate(`location.hash='#/task/' + ${JSON.stringify(demo.task)}`); await sleep(1000);
  await click('[data-ttab="report"]'); await sleep(1000);
  const hasRegen = await waitFor('#report-regen', 4000);
  await click('#report-regen'); await sleep(1200);
  const regenToast = await evaluate(`[...document.querySelectorAll('.toast')].map(t=>t.innerText).join('|')`);
  check('报告重新生成按钮', hasRegen && regenToast.includes('报告已重新生成'), regenToast.slice(0, 80));
  await click('[data-ttab="logs"]'); await sleep(500);
  await click('.task-stat'); await sleep(900);
  const statTab = await evaluate(`document.querySelector('[data-ttab="assets"]').classList.contains('active')`);
  check('任务统计卡可点击', statTab);

  await evaluate(`location.hash='#/settings/providers'`); await sleep(1000);
  await click('#provider-add'); await sleep(400);
  check('打开添加模型弹窗', await waitFor('#pr-name', 3000));
  await setValue('#pr-name', 'UI Test Model');
  await setValue('#pr-model', 'qwen2.5:3b');
  await setValue('#pr-url', 'http://127.0.0.1:11434/v1');
  await setValue('#pr-key', '');
  await click('#pr-save'); await sleep(1200);
  const providers = await pageApi('GET', '/providers');
  const testProvider = (providers.data || []).find(p => p.name === 'UI Test Model');
  check('UI 添加模型端点', !!testProvider);
  if (testProvider) {
    const rowReady = await waitFor('[data-ptest="' + testProvider.id + '"]', 5000);
    check('模型测试按钮已渲染', rowReady);
    await evaluate(`(function(){var b=document.querySelector('[data-ptest="${testProvider.id}"]');if(b)b.click();})()`);
    let toastText = '';
    for (let i = 0; i < 40; i++) {
      toastText = await evaluate(`[...document.querySelectorAll('.toast')].map(t=>t.innerText).join('|')`);
      if (toastText.includes('连接成功') || toastText.includes('连接失败')) break;
      await sleep(500);
    }
    check('模型测试按钮', toastText.includes('连接成功'), toastText.slice(-120));
    await pageApi('DELETE', '/providers/' + testProvider.id);
  }

  check('无前端异常', exceptions.length === 0, exceptions.slice(0, 3).join(' | '));
  console.log('FAILURES', fails);
  ws.close(); chrome.kill(); process.exitCode = fails ? 1 : 0;
}
main().catch(e => { console.error('FAIL', e); try { chrome.kill(); } catch (_) {} process.exit(1); });
