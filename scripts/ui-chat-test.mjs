import fs from 'node:fs';
import { spawn } from 'node:child_process';

const CHROME = 'C:/Users/Administrator/AppData/Local/Google/Chrome/Bin/chrome.exe';
const BASE = 'http://127.0.0.1:8787';
const PORT = 9340;
const OUT = './scratch-chat';
const PROJECT = '03fb4e476804224c';
fs.mkdirSync(OUT, { recursive: true });
const sleep = ms => new Promise(r => setTimeout(r, ms));
const chrome = spawn(CHROME, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--window-size=1500,1100', `--user-data-dir=${OUT}/profile`, `--remote-debugging-port=${PORT}`, '--remote-allow-origins=*', '--no-first-run', 'about:blank'], { stdio: 'ignore' });
let ws, seq = 0;
const pending = new Map();
const errors = [];
function send(method, params = {}) { return new Promise((resolve, reject) => { const id = ++seq; pending.set(id, { resolve, reject }); ws.send(JSON.stringify({ id, method, params })); }); }
async function ev(expression) { const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.text || 'eval'); return r.result && r.result.value; }
async function waitFor(expression, timeout = 15000) { const end = Date.now() + timeout; while (Date.now() < end) { if (await ev(expression).catch(() => false)) return true; await sleep(300); } return false; }
async function shot(name) { const r = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false }); fs.writeFileSync(`${OUT}/${name}.png`, Buffer.from(r.data, 'base64')); console.log('SHOT', name); }
async function main() {
  for (let i = 0; i < 80; i++) { try { if ((await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok) break; } catch (_) {} await sleep(250); }
  const list = await fetch(`http://127.0.0.1:${PORT}/json/list`).then(r => r.json());
  ws = new WebSocket(list.find(t => t.type === 'page').webSocketDebuggerUrl);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });
  ws.onmessage = e => { const m = JSON.parse(e.data); if (m.id && pending.has(m.id)) { const p = pending.get(m.id); pending.delete(m.id); m.error ? p.reject(new Error(m.error.message)) : p.resolve(m.result); } else if (m.method === 'Runtime.exceptionThrown') { errors.push(m.params.exceptionDetails.text); } };
  await send('Page.enable'); await send('Runtime.enable'); await send('Network.enable'); await send('Network.setCacheDisabled', { cacheDisabled: true });
  await send('Page.navigate', { url: BASE + '/' }); await sleep(1000);
  await ev(`(async()=>{await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username:'admin',password:'Anqiong@2026'})})})()`);
  await send('Page.navigate', { url: BASE + '/?r=' + Date.now() + '#/chat' });
  console.log('CHAT_PAGE', await waitFor(`!!document.querySelector('.chat-page')`, 15000));
  await shot('chat-empty');
  await ev(`document.getElementById('chat-new').click()`);
  console.log('NEW_CONV', await waitFor(`!!document.getElementById('chat-input')`, 8000));
  await sleep(800);
  await ev(`(function(){var s=document.getElementById('chat-project');if(s){s.value=${JSON.stringify(PROJECT)};s.dispatchEvent(new Event('change',{bubbles:true}));}return !!s;})()`);
  await sleep(600);
  await ev(`(function(){var i=document.getElementById('chat-input');i.value='用一句中文说明什么是端口扫描。';i.dispatchEvent(new Event('input',{bubbles:true}));document.getElementById('chat-send').click();return true;})()`);
  const got = await waitFor(`(function(){var a=document.querySelectorAll('.chat-msg.assistant .chat-bubble');return a.length>0 && a[a.length-1].innerText.trim().length>8 && !a[a.length-1].classList.contains('streaming');})()`, 60000);
  console.log('AI_REPLY', got);
  const reply = await ev(`(function(){var a=document.querySelectorAll('.chat-msg.assistant .chat-bubble');return a.length?a[a.length-1].innerText.trim():'';})()`);
  console.log('REPLY:', reply);
  await sleep(500); await shot('chat-ai');
  await ev(`(function(){var i=document.getElementById('chat-input');i.value='/help';i.dispatchEvent(new Event('input',{bubbles:true}));document.getElementById('chat-send').click();return true;})()`);
  const help = await waitFor(`(function(){var a=document.querySelectorAll('.chat-msg.assistant .chat-bubble');return a.length>=2 && a[a.length-1].innerText.includes('/projects');})()`, 15000);
  console.log('HELP_CMD', help);
  await sleep(500); await shot('chat-help');
  await ev(`location.hash='#/settings/providers'`);
  await waitFor(`!!document.getElementById('provider-add')`, 10000);
  await ev(`document.getElementById('provider-add').click()`);
  await waitFor(`!!document.getElementById('pr-kind')`, 5000);
  const presetCount = await ev(`document.querySelectorAll('#pr-preset option').length`);
  console.log('PRESETS', presetCount);
  await sleep(400); await shot('provider-modal');
  await ev(`document.querySelector('[data-close]').click()`);
  console.log('ERRORS', errors);
  ws.close(); chrome.kill();
}
main().catch(e => { console.error('FAIL', e); try { chrome.kill(); } catch (_) {} process.exit(1); });
