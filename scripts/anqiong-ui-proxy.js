'use strict';

const http = require('http');
const fs = require('fs');
const path = require('path');
const { URL } = require('url');

const PORT = parseInt(process.argv[2] || '8787', 10);
const UPSTREAM = parseInt(process.argv[3] || '8786', 10);
const REMOTE_PORT = parseInt(process.env.REMOTE_CONSOLE_PORT || '8791', 10);
const SUPERVISOR_PORT = parseInt(process.env.SUPERVISOR_PORT || '8792', 10);
const LAB_STUDIO_PORT = parseInt(process.env.LAB_STUDIO_PORT || '8793', 10);
const DIST = path.resolve(__dirname, '..', 'internal', 'web', 'dist');
const CSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'";
const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.ico': 'image/x-icon',
  '.json': 'application/json; charset=utf-8'
};

function fail(res, code, message) {
  res.writeHead(code, { 'content-type': 'text/plain; charset=utf-8', 'cache-control': 'no-store' });
  res.end(message);
}

function requireSession(req, res, next) {
  const headers = Object.assign({}, req.headers);
  headers.host = '127.0.0.1:' + PORT;
  const check = http.request({
    host: '127.0.0.1', port: UPSTREAM, method: 'GET', path: '/api/me', headers
  }, (up) => {
    up.resume();
    if (up.statusCode === 200) return next();
    fail(res, 401, 'authentication required');
  });
  check.on('error', (err) => {
    if (!res.headersSent) fail(res, 502, 'auth upstream unavailable: ' + err.message);
    else res.destroy();
  });
  check.end();
}

function serveStatic(req, res, pathname) {
  let name = pathname === '/' ? 'index.html' : decodeURIComponent(pathname.slice(1));
  if (!name || name.includes('..') || name.startsWith('/') || name.includes('\0')) return fail(res, 400, 'bad path');
  let file = path.join(DIST, name);
  let data;
  try {
    if (!fs.statSync(file).isFile()) throw new Error('not a file');
    data = fs.readFileSync(file);
  } catch (_) {
    file = path.join(DIST, 'index.html');
    name = 'index.html';
    try { data = fs.readFileSync(file); } catch (e) { return fail(res, 404, 'frontend missing'); }
  }
  const ext = path.extname(file).toLowerCase();
  const headers = {
    'content-type': MIME[ext] || 'application/octet-stream',
    'content-length': Buffer.byteLength(data),
    'cache-control': 'no-store',
    'x-content-type-options': 'nosniff',
    'referrer-policy': 'strict-origin-when-cross-origin',
    'content-security-policy': CSP
  };
  if (ext === '.html') headers['clear-site-data'] = '"cache"';
  res.writeHead(200, headers);
  res.end(req.method === 'HEAD' ? undefined : data);
}

const server = http.createServer((req, res) => {
  let u;
  try { u = new URL(req.url, 'http://127.0.0.1:' + PORT); } catch (_) { return fail(res, 400, 'bad url'); }

  if (u.pathname === '/remote' || u.pathname.startsWith('/remote/')) {
    return requireSession(req, res, () => {
      const targetPath = (u.pathname.replace(/^\/remote/, '') || '/') + (u.search || '');
      const headers = Object.assign({}, req.headers);
      headers.host = '127.0.0.1:' + PORT;
      const upstream = http.request({
        host: '127.0.0.1', port: REMOTE_PORT, method: req.method, path: targetPath, headers: headers
      }, (up) => {
        res.writeHead(up.statusCode || 502, up.headers);
        up.pipe(res);
      });
      upstream.on('error', (err) => {
        if (!res.headersSent) fail(res, 502, 'remote console unavailable: ' + err.message);
        else res.destroy();
      });
      req.pipe(upstream);
    });
  }

  if (u.pathname === '/supervisor' || u.pathname.startsWith('/supervisor/')) {
    return requireSession(req, res, () => {
      const targetPath = (u.pathname.replace(/^\/supervisor/, '') || '/') + (u.search || '');
      const headers = Object.assign({}, req.headers);
      headers.host = '127.0.0.1:' + PORT;
      const upstream = http.request({
        host: '127.0.0.1', port: SUPERVISOR_PORT, method: req.method, path: targetPath, headers: headers
      }, (up) => {
        res.writeHead(up.statusCode || 502, up.headers);
        up.pipe(res);
      });
      upstream.on('error', (err) => {
        if (!res.headersSent) fail(res, 502, 'supervisor unavailable: ' + err.message);
        else res.destroy();
      });
      req.pipe(upstream);
    });
  }

  if (u.pathname === '/labstudio' || u.pathname.startsWith('/labstudio/')) {
    return requireSession(req, res, () => {
      const targetPath = (u.pathname.replace(/^\/labstudio/, '') || '/') + (u.search || '');
      const headers = Object.assign({}, req.headers);
      headers.host = '127.0.0.1:' + PORT;
      const upstream = http.request({
        host: '127.0.0.1', port: LAB_STUDIO_PORT, method: req.method, path: targetPath, headers: headers
      }, (up) => {
        res.writeHead(up.statusCode || 502, up.headers);
        up.pipe(res);
      });
      upstream.on('error', (err) => {
        if (!res.headersSent) fail(res, 502, 'lab studio unavailable: ' + err.message);
        else res.destroy();
      });
      req.pipe(upstream);
    });
  }

  if (!u.pathname.startsWith('/api/')) {
    if (req.method !== 'GET' && req.method !== 'HEAD') return fail(res, 405, 'method not allowed');
    return serveStatic(req, res, u.pathname);
  }

  const headers = Object.assign({}, req.headers);
  headers.host = '127.0.0.1:' + PORT;
  const upstream = http.request({
    host: '127.0.0.1',
    port: UPSTREAM,
    method: req.method,
    path: req.url,
    headers: headers
  }, (up) => {
    if (u.pathname === '/api/health' || u.pathname === '/api/bootstrap') {
      const chunks = [];
      up.on('data', (c) => chunks.push(c));
      up.on('end', () => {
        let body = Buffer.concat(chunks).toString('utf8');
        if ((up.headers['content-type'] || '').includes('json')) body = body.replace(/"version"\s*:\s*"[^"]*"/, '"version":"' + (process.env.ANQIONG_UI_VERSION || '2.4.0') + '"');
        const out = Buffer.from(body, 'utf8');
        const h = Object.assign({}, up.headers);
        delete h['content-length'];
        h['content-length'] = Buffer.byteLength(out);
        res.writeHead(up.statusCode || 502, h);
        res.end(out);
      });
      return;
    }
    res.writeHead(up.statusCode || 502, up.headers);
    up.pipe(res);
  });
  upstream.on('error', (err) => {
    if (!res.headersSent) fail(res, 502, 'upstream unavailable: ' + err.message);
    else res.destroy();
  });
  req.pipe(upstream);
});

server.listen(PORT, '127.0.0.1', () => {
  console.log('[anqiong-ui-proxy] http://127.0.0.1:' + PORT + ' -> 127.0.0.1:' + UPSTREAM + ' dist=' + DIST);
});
