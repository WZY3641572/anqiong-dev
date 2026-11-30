import fs from 'node:fs';
import { spawn } from 'node:child_process';

const CHROME = process.env.CHROME || 'C:/Users/Administrator/AppData/Local/Google/Chrome/Bin/chrome.exe';
const BASE = 'http://127.0.0.1:8787';
const PORT = 9336;
const OUT = './scratchshots';
fs.mkdirSync(OUT, { recursive: true });
const sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn(CHROME, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--window-size=1500,1000', `--user-data-dir=${OUT}/hit-profile`, `--remote-debugging-port=${PORT}`, '--remote-allow-origins=*', '--no-first-run', 'about:blank'], { stdio: 'ignore' });
let ws, seq = 0;
const pending = new Map();
async function waitChrome() { for (let i = 0; i < 80; i++) { try { if ((await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok) return; } catch (_) {} await sleep(250); } throw new Error('chrome not ready'); }
function send(method, params = {}) { return new Promise((resolve, reject) => { const id = ++seq; pending.set(id, { resolve, reject }); ws.send(JSON.stringify({ id, method, params })); }); }
async function evaluate(expression) { const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.text || 'eval'); return r.result && r.result.value; }
async function waitFor(sel, timeout = 8000) { const end = Date.now() + timeout; while (Date.now() < end) { if (await evaluate(`!!document.querySelector(${JSON.stringify(sel)})`).catch(() => false)) return true; await sleep(200); } return false; }
async function hash() { return evaluate('location.hash'); }
async function realClick(selector) {
  const rect = await evaluate(`(function(){var el=document.querySelector(${JSON.stringify(selector)});if(!el)return null;var r=el.getBoundingClientRect();var x=r.left+r.width/2,y=r.top+r.height/2;var hit=document.elementFromPoint(x,y);return {x:x,y:y,tag:hit?hit.tagName:'',cls:hit?(hit.className||''):'',text:hit?(hit.innerText||'').slice(0,30):''};})()`);
  if (!rect) return null;
  await send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: rect.x, y: rect.y });
  await send('Input.dispatchMouseEvent', { type: 'mousePressed', x: rect.x, y: rect.y, button: 'left', clickCount: 1 });
  await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: rect.x, y: rect.y, button: 'left', clickCount: 1 });
  return rect;
}

async function main() {
  await waitChrome();
  const list = await fetch(`http://127.0.0.1:${PORT}/json/list`).then(r => r.json());
  ws = new WebSocket(list.find(t => t.type === 'page').webSocketDebuggerUrl);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });
  ws.onmessage = ev => { const m = JSON.parse(ev.data); if (m.id && pending.has(m.id)) { const p = pending.get(m.id); pending.delete(m.id); if (m.error) p.reject(new Error(m.error.message)); else p.resolve(m.result); } };
  await send('Page.enable'); await send('Runtime.enable'); await send('Network.enable'); await send('Network.setCacheDisabled', { cacheDisabled: true });
  await send('Page.navigate', { url: BASE + '/' }); await sleep(1000);
  await evaluate(`(async()=>{await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username:'admin',password:'Anqiong@2026'})})})()`);
  await send('Page.navigate', { url: BASE + '/?hit=' + Date.now() + '#/dashboard' }); await waitFor('#view .stat-value', 15000);

  const pages = ['projects', 'tasks', 'assets', 'findings', 'reports', 'lab', 'settings', 'audit', 'dashboard'];
  console.log('=== DESKTOP 1500px ===');
  for (const p of pages) {
    const info = await realClick(`.nav-item[data-page="${p}"]`);
    await sleep(700);
    console.log(p, 'hit=', info && info.tag + '.' + info.cls, 'hash=', await hash());
  }

  await send('Emulation.setDeviceMetricsOverride', { width: 430, height: 900, deviceScaleFactor: 2, mobile: true });
  await sleep(500);
  await evaluate(`location.hash='#/dashboard'`); await sleep(1000);
  console.log('=== MOBILE 430px ===');
  console.log('sidebarOpenBefore=', await evaluate(`document.getElementById('sidebar').classList.contains('open')`));
  const menu = await realClick('#menu-btn');
  await sleep(500);
  console.log('menu hit=', menu && menu.tag + '.' + menu.cls, 'sidebarOpen=', await evaluate(`document.getElementById('sidebar').classList.contains('open')`));
  for (const p of pages) {
    if (await evaluate(`!document.getElementById('sidebar').classList.contains('open')`)) {
      await realClick('#menu-btn'); await sleep(300);
    }
    const info = await realClick(`.nav-item[data-page="${p}"]`);
    await sleep(700);
    const vlen = await evaluate(`(document.getElementById('view')||{innerText:''}).innerText.length`);
    console.log(p, 'hit=', info && info.tag + '.' + info.cls, 'hash=', await hash(), 'viewLen=', vlen, 'open=', await evaluate(`document.getElementById('sidebar').classList.contains('open')`));
  }
  ws.close(); chrome.kill();
}
main().catch(e => { console.error('FAIL', e); try { chrome.kill(); } catch (_) {} process.exit(1); });
