import fs from 'node:fs';
import { spawn } from 'node:child_process';

const CHROME = 'C:/Users/Administrator/AppData/Local/Google/Chrome/Bin/chrome.exe';
const BASE = 'http://127.0.0.1:8787';
const PORT = 9338;
const PROJECT = '03fb4e476804224c';
const TASK = 'e07afe1758f1ca1b';
const sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn(CHROME, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--window-size=1500,1100', `--user-data-dir=./scratch-mail/profile`, `--remote-debugging-port=${PORT}`, '--remote-allow-origins=*', '--no-first-run', 'about:blank'], { stdio: 'ignore' });
let ws, seq = 0;
const pending = new Map();
function send(method, params = {}) { return new Promise((resolve, reject) => { const id = ++seq; pending.set(id, { resolve, reject }); ws.send(JSON.stringify({ id, method, params })); }); }
async function evalJs(expression) { const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.text || 'eval'); return r.result && r.result.value; }
async function waitFor(sel, timeout = 12000) { const end = Date.now() + timeout; while (Date.now() < end) { if (await evalJs(`!!document.querySelector(${JSON.stringify(sel)})`).catch(() => false)) return true; await sleep(250); } return false; }
async function shot(name) { const r = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false }); fs.writeFileSync(`./docs/screenshots/${name}.png`, Buffer.from(r.data, 'base64')); console.log('SHOT', name); }
async function main() {
  for (let i = 0; i < 80; i++) { try { if ((await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok) break; } catch (_) {} await sleep(250); }
  const list = await fetch(`http://127.0.0.1:${PORT}/json/list`).then(r => r.json());
  ws = new WebSocket(list.find(t => t.type === 'page').webSocketDebuggerUrl);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });
  ws.onmessage = ev => { const m = JSON.parse(ev.data); if (m.id && pending.has(m.id)) { const p = pending.get(m.id); pending.delete(m.id); m.error ? p.reject(new Error(m.error.message)) : p.resolve(m.result); } };
  await send('Page.enable'); await send('Runtime.enable'); await send('Network.enable'); await send('Network.setCacheDisabled', { cacheDisabled: true });
  await send('Page.navigate', { url: BASE + '/' }); await sleep(1000);
  await evalJs(`(async()=>{await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username:'admin',password:'Anqiong@2026'})})})()`);
  await send('Page.navigate', { url: BASE + '/?r=' + Date.now() + '#/project/' + PROJECT });
  await waitFor('#project-tab-content .stat-card', 15000);
  await sleep(1000);
  await shot('mail-lab-project');
  const tab = await evalJs(`(()=>{const b=document.querySelector('[data-ptab="findings"]');if(!b)return false;b.click();return true})()`);
  console.log('FINDINGS_TAB', tab);
  await waitFor('[data-finding-id]', 10000);
  await sleep(800);
  await shot('mail-lab-findings');
  await evalJs(`location.hash='#/task/${TASK}'`);
  await waitFor('#log-console', 12000);
  await sleep(1200);
  await shot('mail-lab-task');
  ws.close(); chrome.kill();
}
main().catch(e => { console.error('FAIL', e); try { chrome.kill(); } catch (_) {} process.exit(1); });
