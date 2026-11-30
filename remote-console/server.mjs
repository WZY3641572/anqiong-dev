'use strict';

import http from 'node:http';
import dns from 'node:dns/promises';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { URL } from 'node:url';

const HOST = '127.0.0.1';
const PORT = parseInt(process.env.REMOTE_PORT || '8791', 10);
const CHROME_CANDIDATES = [
  process.env.CHROME,
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  'C:/Program Files (x86)/Google/Chrome/Application/chrome.exe',
  process.env.LOCALAPPDATA && path.join(process.env.LOCALAPPDATA, 'Google/Chrome/Application/chrome.exe'),
  process.env.LOCALAPPDATA && path.join(process.env.LOCALAPPDATA, 'Google/Chrome/Bin/chrome.exe'),
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
].filter(Boolean);
const FIXED_DEBUG_PORT = parseInt(process.env.REMOTE_DEBUG_PORT || '0', 10);
const VIEW_W = 1400;
const VIEW_H = 900;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

let chrome = null;
let ws = null;
let seq = 0;
const pending = new Map();
let currentURL = '';
let profileDir = '';
let chromeError = '';

function resolveChrome() {
  return CHROME_CANDIDATES.find((p) => { try { return fs.existsSync(p); } catch (_) { return false; } }) || '';
}

function freePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.once('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const port = srv.address().port;
      srv.close(() => resolve(port));
    });
  });
}

function killTree(pid) {
  if (!pid) return;
  try {
    if (process.platform === 'win32') {
      spawn('taskkill.exe', ['/PID', String(pid), '/T', '/F'], { stdio: 'ignore', windowsHide: true });
    } else {
      try { process.kill(-pid, 'SIGKILL'); } catch (_) { try { process.kill(pid, 'SIGKILL'); } catch (_) {} }
    }
  } catch (_) {}
}

function send(method, params = {}) {
  return new Promise((resolve, reject) => {
    if (!ws || ws.readyState !== 1) return reject(new Error('remote session not connected'));
    const id = ++seq;
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });
}

async function killChrome() {
  const pid = chrome && chrome.pid;
  try { if (ws) ws.close(); } catch (_) {}
  ws = null;
  chrome = null;
  currentURL = '';
  pending.clear();
  if (pid) {
    killTree(pid);
    await sleep(700);
  }
  if (profileDir) {
    try { fs.rmSync(profileDir, { recursive: true, force: true }); } catch (_) {}
    profileDir = '';
  }
}

function normalizeURL(raw) {
  let value = String(raw || '').trim();
  if (!value) throw new Error('远程地址不能为空');
  if (!/^https?:\/\//i.test(value)) value = 'http://' + value;
  let u;
  try { u = new URL(value); } catch (_) { throw new Error('远程地址格式无效'); }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') throw new Error('只支持 http/https 远程页面');
  return value;
}

function unsafeTargetIP(ip) {
  if (!net.isIP(ip)) return false;
  const value = ip.toLowerCase();
  return value === '::1' || value === '0.0.0.0' ||
    value.startsWith('127.') || value.startsWith('169.254.') ||
    value.startsWith('fe80:') || value.startsWith('::ffff:127.') || value.startsWith('::ffff:169.254.');
}

async function assertSafeTarget(raw) {
  const u = new URL(raw);
  const host = u.hostname.toLowerCase().replace(/^\[|\]$/g, '');
  if (host === 'localhost' || host.endsWith('.localhost') || ['metadata.google.internal', 'metadata.azure.com', 'instance-data', 'metadata'].includes(host)) {
    throw new Error('远程地址不允许指向本机或云元数据地址');
  }
  let ips = [];
  if (net.isIP(host)) ips = [host];
  else {
    try { ips = (await dns.lookup(host, { all: true, verbatim: true })).map((x) => x.address); }
    catch (_) { throw new Error('远程地址无法解析'); }
  }
  if (!ips.length) throw new Error('远程地址无法解析');
  for (const ip of ips) {
    if (unsafeTargetIP(ip)) throw new Error('远程地址不允许指向本机、链路本地或云元数据地址');
  }
}

async function pageInfo() {
  const r = await send('Runtime.evaluate', {
    expression: '({href:location.href,title:document.title,ready:document.readyState,text:(document.body&&document.body.innerText||"").slice(0,300)})',
    returnByValue: true,
  });
  return (r.result && r.result.value) || {};
}

async function openChrome(rawURL) {
  const targetURL = normalizeURL(rawURL);
  await assertSafeTarget(targetURL);
  await killChrome();
  const chromePath = resolveChrome();
  if (!chromePath) throw new Error('未找到 Chrome/Edge，请设置环境变量 CHROME');
  const debugPort = FIXED_DEBUG_PORT || await freePort();
  chromeError = '';
  profileDir = fs.mkdtempSync(path.join(os.tmpdir(), 'anqiong-remote-'));
  chrome = spawn(chromePath, [
    '--headless=new', '--disable-gpu', '--hide-scrollbars', '--no-first-run',
    '--ignore-certificate-errors', '--remote-allow-origins=*',
    '--disable-dev-shm-usage',
    `--window-size=${VIEW_W},${VIEW_H}`, `--user-data-dir=${profileDir}`,
    `--remote-debugging-address=127.0.0.1`, `--remote-debugging-port=${debugPort}`, 'about:blank'
  ], { stdio: 'ignore', windowsHide: true, detached: process.platform !== 'win32' });
  chrome.on('error', (e) => { chromeError = e.message; });
  chrome.on('exit', () => { ws = null; });

  let ready = false;
  for (let i = 0; i < 80; i++) {
    if (chromeError) throw new Error('Chrome 启动失败: ' + chromeError);
    try {
      const r = await fetch(`http://127.0.0.1:${debugPort}/json/version`);
      if (r.ok) { ready = true; break; }
    } catch (_) {}
    await sleep(250);
  }
  if (!ready) { await killChrome(); throw new Error('Chrome 调试端口未启动'); }

  const list = await fetch(`http://127.0.0.1:${debugPort}/json/list`).then((r) => r.json());
  const page = list.find((t) => t.type === 'page') || list[0];
  if (!page || !page.webSocketDebuggerUrl) { await killChrome(); throw new Error('没有可用的 Chrome 页面'); }
  ws = new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    ws.onopen = resolve;
    ws.onerror = () => reject(new Error('CDP websocket 连接失败'));
  });
  ws.onmessage = (event) => {
    const msg = JSON.parse(event.data);
    if (!msg.id || !pending.has(msg.id)) return;
    const p = pending.get(msg.id);
    pending.delete(msg.id);
    if (msg.error) p.reject(new Error(msg.error.message));
    else p.resolve(msg.result);
  };
  await send('Page.enable');
  await send('Runtime.enable');
  await send('Page.navigate', { url: targetURL });
  let info = {};
  for (let i = 0; i < 40; i++) {
    await sleep(300);
    try {
      info = await pageInfo();
      if (info.ready === 'complete' && info.href) break;
    } catch (_) {}
  }
  currentURL = targetURL;
  return { ok: true, url: currentURL, title: info.title || '', href: info.href || '', ready: info.ready || '', debug_port: debugPort };
}

async function screenshot() {
  const r = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false });
  return Buffer.from(r.data, 'base64');
}

async function clickAt(x, y) {
  await send('Input.dispatchMouseEvent', { type: 'mouseMoved', x, y });
  await send('Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button: 'left', clickCount: 1 });
  await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button: 'left', clickCount: 1 });
  await sleep(180);
}

const KEYMAP = {
  ' ': [' ', 'Space', 32, false], '-': ['-', 'Minus', 189, false], '=': ['=', 'Equal', 187, false],
  '[': ['[', 'BracketLeft', 219, false], ']': [']', 'BracketRight', 221, false],
  ';': [';', 'Semicolon', 186, false], "'": ["'", 'Quote', 222, false],
  ',': [',', 'Comma', 188, false], '.': ['.', 'Period', 190, false],
  '/': ['/', 'Slash', 191, false], '\\': ['\\', 'Backslash', 220, false],
  '_': ['-', 'Minus', 189, true], '+': ['=', 'Equal', 187, true],
  '{': ['[', 'BracketLeft', 219, true], '}': [']', 'BracketRight', 221, true],
  ':': [';', 'Semicolon', 186, true], '"': ["'", 'Quote', 222, true],
  '<': [',', 'Comma', 188, true], '>': ['.', 'Period', 190, true],
  '?': ['/', 'Slash', 191, true], '|': ['\\', 'Backslash', 220, true],
  '!': ['1', 'Digit1', 49, true], '@': ['2', 'Digit2', 50, true], '#': ['3', 'Digit3', 51, true],
  '$': ['4', 'Digit4', 52, true], '%': ['5', 'Digit5', 53, true], '^': ['6', 'Digit6', 54, true],
  '&': ['7', 'Digit7', 55, true], '*': ['8', 'Digit8', 56, true],
  '(': ['9', 'Digit9', 57, true], ')': ['0', 'Digit0', 48, true]
};

function charInfo(ch) {
  if (/[a-z]/.test(ch)) return { key: ch, code: 'Key' + ch.toUpperCase(), vk: ch.toUpperCase().charCodeAt(0), text: ch, modifiers: 0 };
  if (/[A-Z]/.test(ch)) return { key: ch, code: 'Key' + ch, vk: ch.charCodeAt(0), text: ch, modifiers: 8 };
  if (/[0-9]/.test(ch)) return { key: ch, code: 'Digit' + ch, vk: ch.charCodeAt(0), text: ch, modifiers: 0 };
  const m = KEYMAP[ch];
  if (!m) return null;
  return { key: m[0], code: m[1], vk: m[2], text: ch, modifiers: m[3] ? 8 : 0 };
}

async function typeText(text, delay) {
  const d = Math.max(20, Math.min(1000, parseInt(delay, 10) || 110));
  for (const ch of String(text)) {
    const info = charInfo(ch);
    if (!info) continue;
    await send('Input.dispatchKeyEvent', { type: 'keyDown', key: info.key, code: info.code, text: info.text, windowsVirtualKeyCode: info.vk, nativeVirtualKeyCode: info.vk, modifiers: info.modifiers });
    await send('Input.dispatchKeyEvent', { type: 'keyUp', key: info.key, code: info.code, windowsVirtualKeyCode: info.vk, nativeVirtualKeyCode: info.vk, modifiers: info.modifiers });
    await sleep(d);
  }
}

const NAMED = {
  Enter: ['Enter', 13], Tab: ['Tab', 9], Escape: ['Escape', 27], Backspace: ['Backspace', 8], Delete: ['Delete', 46],
  ArrowUp: ['ArrowUp', 38], ArrowDown: ['ArrowDown', 40], ArrowLeft: ['ArrowLeft', 37], ArrowRight: ['ArrowRight', 39],
  Home: ['Home', 36], End: ['End', 35], PageUp: ['PageUp', 33], PageDown: ['PageDown', 34],
  F5: ['F5', 116], F12: ['F12', 123], Space: [' ', 32]
};

const GUAC_BASE = '(function(){var v=document.querySelector("guac-viewport");if(!v)return null;var s=angular.element(v).isolateScope();if(!s||!s.$parent)return null;return s.$parent.client})()';
const X11 = {
  Enter: 0xFF0D, Tab: 0xFF09, Escape: 0xFF1B, Backspace: 0xFF08, Delete: 0xFFFF,
  ArrowUp: 0xFF52, ArrowDown: 0xFF54, ArrowLeft: 0xFF51, ArrowRight: 0xFF53,
  Home: 0xFF50, End: 0xFF57, PageUp: 0xFF55, PageDown: 0xFF56, Insert: 0xFF63,
  Space: 0x20, Shift: 0xFFE1, Control: 0xFFE3, Alt: 0xFFE9, Meta: 0xFFEB,
  F1: 0xFFBE, F2: 0xFFBF, F3: 0xFFC0, F4: 0xFFC1, F5: 0xFFC2, F6: 0xFFC3,
  F7: 0xFFC4, F8: 0xFFC5, F9: 0xFFC6, F10: 0xFFC7, F11: 0xFFC8, F12: 0xFFC9,
};
const SHIFT_CHARS = {
  '!': '1', '@': '2', '#': '3', '$': '4', '%': '5', '^': '6', '&': '7', '*': '8', '(': '9', ')': '0',
  '_': '-', '+': '=', '{': '[', '}': ']', '|': '\\', ':': ';', '"': "'", '<': ',', '>': '.', '?': '/', '~': '`',
};
const MOD_KEYS = { Control: 0xFFE3, Shift: 0xFFE1, Alt: 0xFFE9, Meta: 0xFFEB };

function charKeysym(ch) {
  if (ch === '\n' || ch === '\r') return { keysym: X11.Enter, shift: false };
  if (ch === '\t') return { keysym: X11.Tab, shift: false };
  if (ch === ' ') return { keysym: 0x20, shift: false };
  if (/[a-z0-9]/.test(ch)) return { keysym: ch.codePointAt(0), shift: false };
  if (/[A-Z]/.test(ch)) return { keysym: ch.toLowerCase().codePointAt(0), shift: true };
  if (SHIFT_CHARS[ch]) return { keysym: SHIFT_CHARS[ch].codePointAt(0), shift: true };
  const cp = ch.codePointAt(0);
  return { keysym: cp <= 0x7E ? cp : 0x01000000 + cp, shift: false };
}

function rawSequenceExpr(text) {
  const sends = [];
  let count = 0;
  for (const ch of String(text || '')) {
    const item = charKeysym(ch);
    if (!item || !item.keysym) continue;
    count++;
    if (item.shift) sends.push('k(65505,1);');
    sends.push('k(' + item.keysym + ',1);k(' + item.keysym + ',0);');
    if (item.shift) sends.push('k(65505,0);');
  }
  return '(function(){var m=' + GUAC_BASE + ';if(!m)throw new Error("guacamole client not found");var t=m.tunnel;function k(c,d){t.sendMessage("key",c,d)}' + sends.join('') + 'return {sent:' + count + ',mode:"raw-x11"}})()';
}

function rawNamedExpr(name, modifiers, combo) {
  const mods = (modifiers || []).map((m) => MOD_KEYS[m]).filter(Boolean);
  let item = X11[name] ? { keysym: X11[name], shift: false } : charKeysym(String(name || ''));
  if (combo && /^[A-Z]$/.test(name)) item = { keysym: name.toLowerCase().codePointAt(0), shift: false };
  if (!item || !item.keysym) throw new Error('unknown key: ' + name);
  const out = [];
  for (const mod of mods) out.push('k(' + mod + ',1);');
  if (item.shift) out.push('k(65505,1);');
  out.push('k(' + item.keysym + ',1);k(' + item.keysym + ',0);');
  if (item.shift) out.push('k(65505,0);');
  for (const mod of mods.reverse()) out.push('k(' + mod + ',0);');
  return '(function(){var m=' + GUAC_BASE + ';if(!m)throw new Error("guacamole client not found");var t=m.tunnel;function k(c,d){t.sendMessage("key",c,d)}' + out.join('') + 'return {sent:1,mode:"raw-x11"}})()';
}

async function pressKey(name, modifiers, codeOverride, vkOverride) {
  const n = NAMED[name] || [name, vkOverride || 0];
  const code = codeOverride || (name === 'Space' ? 'Space' : name);
  await send('Input.dispatchKeyEvent', { type: 'keyDown', key: n[0], code, windowsVirtualKeyCode: n[1], nativeVirtualKeyCode: n[1], modifiers: modifiers || 0 });
  await send('Input.dispatchKeyEvent', { type: 'keyUp', key: n[0], code, windowsVirtualKeyCode: n[1], nativeVirtualKeyCode: n[1], modifiers: modifiers || 0 });
  await sleep(160);
}

async function combo(keys) {
  const mods = { Control: [17, 'ControlLeft', 2], Shift: [16, 'ShiftLeft', 8], Alt: [18, 'AltLeft', 1], Meta: [91, 'MetaLeft', 4] };
  const down = [];
  let modMask = 0;
  for (const k of keys.slice(0, -1)) {
    const m = mods[k];
    if (!m) continue;
    modMask |= m[2];
    down.push(m);
  }
  for (const m of down) await send('Input.dispatchKeyEvent', { type: 'keyDown', key: m[1].replace('Left', ''), code: m[1], windowsVirtualKeyCode: m[0], nativeVirtualKeyCode: m[0], modifiers: modMask });
  const last = keys[keys.length - 1] || '';
  if (last.length === 1 && /[a-z]/i.test(last)) {
    await pressKey(last.toLowerCase(), modMask, 'Key' + last.toUpperCase(), last.toUpperCase().charCodeAt(0));
  } else {
    await pressKey(last, modMask);
  }
  for (const m of down.reverse()) await send('Input.dispatchKeyEvent', { type: 'keyUp', key: m[1].replace('Left', ''), code: m[1], windowsVirtualKeyCode: m[0], nativeVirtualKeyCode: m[0], modifiers: modMask });
  await sleep(200);
}

function json(res, code, obj) {
  const body = Buffer.from(JSON.stringify(obj));
  res.writeHead(code, { 'content-type': 'application/json; charset=utf-8', 'content-length': body.length, 'cache-control': 'no-store' });
  res.end(body);
}

async function body(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let size = 0;
    req.on('data', (c) => {
      size += c.length;
      if (size > 1 << 20) { reject(new Error('body too large')); req.destroy(); return; }
      chunks.push(c);
    });
    req.on('end', () => {
      const raw = Buffer.concat(chunks).toString('utf8');
      if (!raw) return resolve({});
      try { resolve(JSON.parse(raw)); } catch (e) { reject(e); }
    });
    req.on('error', reject);
  });
}

const HTML = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>黯穹 · 远程控制台</title>
<style>
*{box-sizing:border-box}html,body{margin:0;height:100%;background:#05080f;color:#dce9fb;font:13px/1.5 "Microsoft YaHei",system-ui,sans-serif}
.top{display:flex;gap:8px;align-items:center;padding:10px 12px;border-bottom:1px solid #1b2a3f;background:#08111d;flex-wrap:wrap}
.top input{flex:1;min-width:260px;background:#040a13;border:1px solid #24384f;color:#dce9fb;border-radius:7px;padding:7px 9px;font:12px/1.4 Consolas,monospace}
button{background:#102033;border:1px solid #2b4563;color:#cfe6ff;border-radius:7px;padding:6px 10px;cursor:pointer;font-size:12px}
button:hover{border-color:#22d3ee;color:#fff}button.primary{background:#0e7490;border-color:#22d3ee;color:#fff}
.wrap{display:grid;grid-template-columns:minmax(0,1fr) 250px;gap:10px;padding:10px;height:calc(100% - 55px)}
.stage{background:#02060c;border:1px solid #1b2a3f;border-radius:10px;overflow:auto;position:relative}
.stage img{display:block;width:100%;height:auto;cursor:crosshair}
.side{display:flex;flex-direction:column;gap:8px;min-width:0}
.box{background:#08111d;border:1px solid #1b2a3f;border-radius:10px;padding:10px;display:flex;flex-direction:column;gap:7px}
.box h3{margin:0 0 2px;font-size:12px;color:#22d3ee;letter-spacing:1px}
.row{display:flex;gap:6px;flex-wrap:wrap}
.side input,.side textarea{width:100%;background:#040a13;border:1px solid #24384f;color:#dce9fb;border-radius:7px;padding:7px 8px;font:12px Consolas,monospace}
textarea{resize:vertical;min-height:60px}
.hint{font-size:11px;color:#6f86a3}.status{font-size:11px;color:#8da4bf;font-family:Consolas,monospace;word-break:break-all}
button.small{padding:4px 7px;font-size:11px}
.entries{display:flex;flex-direction:column;gap:6px}
.entry{display:flex;gap:6px;align-items:center;border:1px solid #1b2a3f;background:#040a13;border-radius:7px;padding:6px}
.entry-main{flex:1;min-width:0}
.entry-name{font-size:12px;color:#dce9fb;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.entry-url{font-size:10px;color:#6f86a3;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.entry button{padding:3px 6px;font-size:10px}
</style></head><body>
<div class="top">
  <b style="color:#22d3ee;letter-spacing:1px">ANQIONG REMOTE</b>
  <input id="url" placeholder="任意比赛入口：Guacamole / VNC / RDP Web / 普通网页 URL" value="">
  <button class="primary" onclick="openSession()">连接</button>
  <button onclick="saveEntry()">保存入口</button>
  <button onclick="newSession()">新会话</button>
  <button onclick="diagnose()">诊断</button>
  <button onclick="closeSession()">断开</button>
  <span class="status" id="status">未连接</span>
</div>
<div class="status" id="sessionInfo" style="padding:0 12px 6px"></div>
<div class="wrap">
  <div class="stage" id="stage"><img id="screen" alt="remote screen" src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="></div>
  <div class="side">
    <div class="box"><h3>键盘</h3>
      <textarea id="text" placeholder="输入要发送到远程的文本（ASCII）"></textarea>
      <div class="row"><button class="primary" onclick="sendText()">逐键发送</button><button onclick="insertText()">整段插入</button><input id="delay" value="110" style="width:64px" title="每字符延迟 ms"></div>
      <div class="row"><button class="small" onclick="key('Enter')">Enter</button><button class="small" onclick="key('Tab')">Tab</button><button class="small" onclick="key('Escape')">Esc</button><button class="small" onclick="key('F12')">F12</button></div>
      <div class="row"><button class="primary" onclick="guacText()">兼容键盘</button><button onclick="guacProbe()">通道探测</button></div>
      <div class="hint" id="guacStatus"></div>
      <div class="row"><button class="small" onclick="guacKey('Enter')">兼容 Enter</button><button class="small" onclick="guacKey('Tab')">兼容 Tab</button><button class="small" onclick="guacKey('Escape')">兼容 Esc</button><button class="small" onclick="guacCombo(['Control','A'])">兼容 Ctrl+A</button></div>
      <div class="row"><button class="small" onclick="combo(['Control','Space'])">Ctrl+Space</button><button class="small" onclick="combo(['Control','Shift','J'])">Ctrl+Shift+J</button><button class="small" onclick="combo(['Control','A'])">Ctrl+A</button></div>
      <div class="hint">点击截图可左键点击远程桌面；截图约 1.2s 刷新。输入法切到英文后再发送。VNC 目标键盘禁用时用“兼容键盘/兼容键”，走 Guacamole X11 keysym 原始通道。</div>
    </div>
    <div class="box"><h3>比赛入口</h3>
      <div class="entries" id="entries"></div>
      <div class="hint" id="entriesHint">入口只保存在本机浏览器，不写入项目或数据库；密码不保存。连接任何 HTTP(S) 比赛页面后自动识别 Guacamole/普通网页。</div>
    </div>
    <div class="box"><h3>坐标</h3><div class="status" id="coord">—</div><div class="hint">截图按原始 1400x900 映射回远程坐标。</div></div>
    <div class="box"><h3>说明</h3><div class="hint">这是“浏览器/VNC 单向通道”适配器：平台通过本地 Chrome 驱动任意比赛入口，不再依赖跳板机回连。长 payload 建议分段核对。</div></div>
  </div>
</div>
<script>
const BASE = location.pathname.startsWith('/remote') ? '/remote' : '';
const img = document.getElementById('screen');
const statusEl = document.getElementById('status');
const infoEl = document.getElementById('sessionInfo');
const coordEl = document.getElementById('coord');
let open = false, timer = null;
const placeholder = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==';
const ENTRY_KEY = 'anqiong.remote.entries.v1';
const MAX_ENTRIES = 30;

function loadEntries() {
  try {
    const list = JSON.parse(localStorage.getItem(ENTRY_KEY) || '[]');
    return Array.isArray(list) ? list.filter((e) => e && typeof e.url === 'string') : [];
  } catch (_) { return []; }
}
function saveEntries(list) {
  try { localStorage.setItem(ENTRY_KEY, JSON.stringify(list.slice(0, MAX_ENTRIES))); }
  catch (e) { statusEl.textContent = '入口保存失败: ' + e.message; }
}
function safeLabel(url) {
  try { const u = new URL(url); return u.host + (u.pathname === '/' ? '' : u.pathname); }
  catch (_) { return String(url).slice(0, 80); }
}
function saveEntry() {
  const url = document.getElementById('url').value.trim();
  if (!url) { statusEl.textContent = '先填入比赛入口 URL'; return; }
  let name = prompt('入口名称', safeLabel(url));
  if (name === null) return;
  name = (name || safeLabel(url)).trim().slice(0, 80);
  const list = loadEntries().filter((e) => e.url !== url);
  list.unshift({ name, url, savedAt: Date.now() });
  saveEntries(list);
  renderEntries();
  statusEl.textContent = '入口已保存到本机浏览器';
}
function openEntry(index) {
  const entry = loadEntries()[index];
  if (!entry) return;
  document.getElementById('url').value = entry.url;
  openSession();
}
function deleteEntry(index) {
  const list = loadEntries();
  list.splice(index, 1);
  saveEntries(list);
  renderEntries();
}
function renderEntries() {
  const box = document.getElementById('entries');
  if (!box) return;
  box.textContent = '';
  const list = loadEntries();
  if (!list.length) {
    const empty = document.createElement('div');
    empty.className = 'hint';
    empty.textContent = '还没有保存的入口';
    box.appendChild(empty);
    return;
  }
  list.forEach((entry, index) => {
    const row = document.createElement('div');
    row.className = 'entry';
    const main = document.createElement('div');
    main.className = 'entry-main';
    const name = document.createElement('div');
    name.className = 'entry-name';
    name.textContent = entry.name || '入口';
    const url = document.createElement('div');
    url.className = 'entry-url';
    url.textContent = safeLabel(entry.url);
    main.appendChild(name);
    main.appendChild(url);
    const open = document.createElement('button');
    open.textContent = '打开';
    open.onclick = () => openEntry(index);
    const del = document.createElement('button');
    del.textContent = '删除';
    del.onclick = () => deleteEntry(index);
    row.appendChild(main);
    row.appendChild(open);
    row.appendChild(del);
    box.appendChild(row);
  });
}
async function detectMode() {
  const el = document.getElementById('guacStatus');
  try {
    const r = await api('/api/guac', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({op:'info'})});
    const v = (r && r.result && r.result.value) || {};
    if (v.guac) {
      if (el) el.textContent = '已识别 Guacamole ' + (v.protocol || '?') + ' · 兼容键盘可用';
    } else if (el) {
      el.textContent = '普通网页入口 · 使用浏览器键盘模式';
    }
  } catch (e) { if (el) el.textContent = '入口探测失败: ' + e.message; }
}

async function api(path, opts) {
  const r = await fetch(BASE + path, opts);
  if (!r.ok) throw new Error(await r.text());
  const ct = r.headers.get('content-type') || '';
  return ct.includes('json') ? r.json() : r;
}
async function openSession() {
  const url = document.getElementById('url').value.trim();
  if (!url) return;
  statusEl.textContent = '连接中...';
  infoEl.textContent = '正在启动独立 Chrome 会话：' + url;
  try {
    const r = await api('/api/open', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({url})});
    open = true; statusEl.textContent = '已连接' + (r.title ? ' · ' + r.title : '');
    infoEl.textContent = '会话: ' + (r.href || r.url || url) + ' · ' + (r.ready || '');
    setTimeout(detectMode, 1200);
    refresh();
  } catch (e) { open = false; statusEl.textContent = '失败: ' + e.message; infoEl.textContent = '连接失败，点“诊断”查看当前会话与目标状态。'; }
}
async function newSession() {
  try { await api('/api/close', {method:'POST'}); } catch (_) {}
  open = false; document.getElementById('url').value = ''; statusEl.textContent = '新会话';
  infoEl.textContent = ''; img.src = placeholder;
}
async function diagnose() {
  try {
    const d = await api('/api/diag');
    statusEl.textContent = d.open ? '已连接' : '未连接';
    infoEl.textContent = 'page=' + JSON.stringify(d.page || {}) + ' · target=' + JSON.stringify(d.target || {});
  } catch (e) { infoEl.textContent = '诊断失败: ' + e.message; }
}
async function closeSession() { try { await api('/api/close', {method:'POST'}); } catch (_) {} open=false; statusEl.textContent='已断开'; infoEl.textContent=''; img.src=placeholder; }
function refresh() {
  if (!open) return;
  const im = new Image();
  im.onload = () => { img.src = im.src; setTimeout(refresh, 1200); };
  im.onerror = () => setTimeout(refresh, 2000);
  im.src = BASE + '/api/shot?t=' + Date.now();
}
img.addEventListener('click', async (e) => {
  const r = img.getBoundingClientRect();
  const x = Math.round((e.clientX - r.left) * (img.naturalWidth || 1400) / r.width);
  const y = Math.round((e.clientY - r.top) * (img.naturalHeight || 900) / r.height);
  coordEl.textContent = x + ', ' + y;
  try { await api('/api/click', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({x,y})}); } catch (err) { statusEl.textContent = err.message; }
});
async function sendText() {
  const text = document.getElementById('text').value;
  if (!text) return;
  try { await api('/api/type', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({text, delay: document.getElementById('delay').value})}); statusEl.textContent='已发送 '+text.length+' 字符'; } catch (e) { statusEl.textContent = '发送失败: '+e.message; }
}
async function insertText() {
  const text = document.getElementById('text').value;
  if (!text) return;
  try { await api('/api/insert', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({text})}); statusEl.textContent='已插入 '+text.length+' 字符'; } catch (e) { statusEl.textContent = '插入失败: '+e.message; }
}
async function guacText() {
  const el = document.getElementById('guacStatus');
  const text = document.getElementById('text').value;
  if (!text) return;
  try {
    const r = await api('/api/guac', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({op:'text', text})});
    const sent = r && r.result && r.result.value && r.result.value.sent;
    if (el) el.textContent = '兼容键盘已发送 ' + (sent || 0) + ' 键（X11 keysym）';
  } catch (e) { if (el) el.textContent = '兼容键盘失败: ' + e.message; }
}
async function guacKey(name) {
  const el = document.getElementById('guacStatus');
  try {
    const r = await api('/api/guac', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({op:'key', key:name})});
    const sent = r && r.result && r.result.value && r.result.value.sent;
    if (el) el.textContent = '兼容键 ' + name + ' 已发送' + (sent ? '' : '（原始隧道）');
  } catch (e) { if (el) el.textContent = '兼容键失败: ' + e.message; }
}
async function guacCombo(keys) {
  const el = document.getElementById('guacStatus');
  try {
    const r = await api('/api/guac', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({op:'combo', keys})});
    const sent = r && r.result && r.result.value && r.result.value.sent;
    if (el) el.textContent = '兼容组合键 ' + keys.join('+') + ' 已发送' + (sent ? '' : '（原始隧道）');
  } catch (e) { if (el) el.textContent = '兼容组合键失败: ' + e.message; }
}
async function guacProbe() {
  const el = document.getElementById('guacStatus');
  try {
    const r = await api('/api/guac', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({op:'info'})});
    const v = (r && r.result && r.result.value) || {};
    if (el) el.textContent = v.guac
      ? '协议 ' + (v.protocol || '?') + ' · 状态 ' + JSON.stringify(v.state || {}).slice(0, 120)
      : '普通网页入口 · 无 Guacamole 通道';
  } catch (e) { if (el) el.textContent = '探测失败: ' + e.message; }
}
async function key(name) { try { await api('/api/key', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({key:name})}); } catch (e) { statusEl.textContent = e.message; } }
async function combo(keys) { try { await api('/api/combo', {method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({keys})}); } catch (e) { statusEl.textContent = e.message; } }
renderEntries();
(async () => { try { const s = await (await fetch(BASE + '/api/status')).json(); if (s.open) { document.getElementById('url').value = s.url || ''; open=true; statusEl.textContent='已连接（恢复）' + (s.title ? ' · ' + s.title : ''); infoEl.textContent='恢复会话: ' + (s.href || s.url || '') + ' · ' + (s.ready || ''); setTimeout(detectMode, 1200); refresh(); } } catch (_) {} })();
</script></body></html>`;

const server = http.createServer(async (req, res) => {
  const u = new URL(req.url, 'http://127.0.0.1:' + PORT);
  try {
    if (req.method === 'GET' && (u.pathname === '/' || u.pathname === '/index.html')) {
      const b = Buffer.from(HTML);
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'content-length': b.length, 'cache-control': 'no-store' });
      return res.end(b);
    }
    if (req.method === 'GET' && u.pathname === '/api/status') {
      let info = {};
      if (ws) { try { info = await pageInfo(); } catch (_) {} }
      return json(res, 200, { open: !!ws, url: currentURL, title: info.title || '', href: info.href || '', ready: info.ready || '', text: info.text || '' });
    }
    if (req.method === 'GET' && u.pathname === '/api/diag') {
      let info = {};
      let target = { url: currentURL, status: 0, error: '' };
      if (ws) { try { info = await pageInfo(); } catch (e) { target.error = e.message; } }
      if (currentURL) {
        try {
          const ac = new AbortController();
          const timer = setTimeout(() => ac.abort(), 5000);
          const r = await fetch(currentURL, { method: 'GET', redirect: 'manual', signal: ac.signal, headers: { 'user-agent': 'Anqiong-Remote-Diag' } });
          clearTimeout(timer);
          target.status = r.status;
        } catch (e) { target.error = e.message; }
      }
      return json(res, 200, { open: !!ws, url: currentURL, page: info, target });
    }
    if (req.method === 'POST' && u.pathname === '/api/open') {
      const b = await body(req);
      if (!b.url) return json(res, 400, { error: 'url required' });
      try {
        const out = await openChrome(b.url);
        return json(res, 200, out);
      } catch (e) {
        return json(res, 400, { error: e.message });
      }
    }
    if (req.method === 'POST' && u.pathname === '/api/close') { await killChrome(); return json(res, 200, { ok: true }); }
    if (req.method === 'GET' && u.pathname === '/api/shot') {
      const png = await screenshot();
      res.writeHead(200, { 'content-type': 'image/png', 'content-length': png.length, 'cache-control': 'no-store' });
      return res.end(png);
    }
    if (req.method === 'POST' && u.pathname === '/api/click') {
      const b = await body(req);
      await clickAt(Number(b.x) || 0, Number(b.y) || 0);
      return json(res, 200, { ok: true });
    }
    if (req.method === 'POST' && u.pathname === '/api/type') {
      const b = await body(req);
      await typeText(b.text || '', b.delay);
      return json(res, 200, { ok: true, sent: String(b.text || '').length });
    }
    if (req.method === 'POST' && u.pathname === '/api/guac') {
      const b = await body(req);
      const op = String(b.op || '');
      let expr = '';
      if (op === 'click') {
        const x = Number(b.x) || 0, y = Number(b.y) || 0;
        expr = `(function(){var m=${GUAC_BASE};var c=m.client;c.sendMouseState({x:${x},y:${y},left:true,middle:false,right:false,up:false,down:false});c.sendMouseState({x:${x},y:${y},left:false,middle:false,right:false,up:false,down:false});return true})()`;
      } else if (op === 'move') {
        const x = Number(b.x) || 0, y = Number(b.y) || 0;
        expr = `(function(){var m=${GUAC_BASE};m.client.sendMouseState({x:${x},y:${y},left:false,middle:false,right:false,up:false,down:false});return true})()`;
      } else if (op === 'keycode') {
        const code = Number(b.code) || 0;
        expr = `(function(){var t=${GUAC_BASE}.tunnel;t.sendMessage("key",${code},1);t.sendMessage("key",${code},0);return true})()`;
      } else if (op === 'text') {
        expr = rawSequenceExpr(String(b.text || ''));
      } else if (op === 'key') {
        expr = rawNamedExpr(String(b.key || ''), Array.isArray(b.modifiers) ? b.modifiers.map(String) : []);
      } else if (op === 'combo') {
        const keys = Array.isArray(b.keys) ? b.keys.map(String) : [];
        const last = keys[keys.length - 1] || '';
        expr = rawNamedExpr(last, keys.slice(0, -1), true);
      } else if (op === 'info') {
        expr = `(function(){var m=${GUAC_BASE};if(!m)return {guac:false,page:location.href,title:document.title};return {guac:true,protocol:m.protocol||"",state:m.clientState||null,page:location.href,title:document.title}})()`;
      } else if (op === 'probe') {
        expr = `(function(){var m=${GUAC_BASE};var t=m.tunnel;var sent=[];var orig=t.sendMessage.bind(t);t.sendMessage=function(){sent.push([].slice.call(arguments).join("|"));return orig.apply(null,arguments)};var c=m.client;c.sendKeyEvent(true,0xFFE3);c.sendKeyEvent(true,0x76);c.sendKeyEvent(false,0x76);c.sendKeyEvent(false,0xFFE3);return {protocol:m.protocol,state:m.clientState,captured:sent,mouse:typeof c.sendMouseState,key:typeof c.sendKeyEvent}})()`;
      } else {
        return json(res, 400, { error: 'unknown op: ' + op });
      }
      const out = await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true });
      return json(res, 200, { result: out.result, exception: out.exceptionDetails || null });
    }
    if (req.method === 'POST' && u.pathname === '/api/insert') {
      const b = await body(req);
      const text = String(b.text || '');
      if (!text) return json(res, 400, { error: 'text required' });
      await send('Input.insertText', { text });
      await sleep(250);
      return json(res, 200, { ok: true, sent: text.length });
    }
    if (req.method === 'POST' && u.pathname === '/api/key') {
      const b = await body(req);
      await pressKey(b.key, b.modifiers || 0);
      return json(res, 200, { ok: true });
    }
    if (req.method === 'POST' && u.pathname === '/api/combo') {
      const b = await body(req);
      await combo(b.keys || []);
      return json(res, 200, { ok: true });
    }
    return json(res, 404, { error: 'not found' });
  } catch (e) {
    return json(res, 500, { error: e.message });
  }
});

server.listen(PORT, HOST, () => {
  console.log('[anqiong-remote] http://' + HOST + ':' + PORT);
});
