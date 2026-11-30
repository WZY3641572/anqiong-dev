const BASE = 'http://127.0.0.1:8787';

async function req(path, options = {}, cookie = '') {
  const opts = Object.assign({}, options);
  opts.headers = Object.assign({}, options.headers || {});
  if (cookie) opts.headers.Cookie = cookie;
  if (opts.body && typeof opts.body !== 'string') {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch(BASE + '/api' + path, opts);
  let data = null;
  try { data = await res.json(); } catch (_) { data = null; }
  return { status: res.status, data, cookie: (res.headers.get('set-cookie') || '').split(';')[0] };
}

function check(name, ok, detail) {
  console.log((ok ? 'PASS' : 'FAIL') + ' ' + name + (detail ? ' :: ' + detail : ''));
  if (!ok) process.exitCode = 1;
}

async function main() {
  let r = await req('/projects');
  check('未登录访问被拒绝', r.status === 401, 'status=' + r.status);

  r = await req('/login', { method: 'POST', headers: { Origin: 'https://evil.invalid' }, body: { username: 'admin', password: 'Anqiong@2026' } });
  check('跨站登录被拒绝', r.status === 403, 'status=' + r.status);

  r = await req('/login', { method: 'POST', body: { username: 'admin', password: 'Anqiong@2026' } });
  check('正常登录', r.status === 200, 'status=' + r.status);
  const cookie = r.cookie;

  const projects = (await req('/projects', {}, cookie)).data || [];
  for (const p of projects) {
    if (p.name === '安全边界测试') await req('/projects/' + p.id, { method: 'DELETE' }, cookie);
  }

  r = await req('/projects', { method: 'POST', body: {
    name: '安全边界测试', authorization_basis: 'SEC-TEST-2026', authorized: true, targets: ['127.0.0.1']
  }}, cookie);
  check('创建授权项目', r.status === 201, 'status=' + r.status);
  const project = r.data;

  r = await req('/projects/' + project.id + '/tasks', { method: 'POST', body: {
    name: '越界测试', mode: 'recon', options: { targets: ['http://169.254.169.254'], ports: 'custom', custom_ports: '80' }
  }}, cookie);
  check('云元数据地址被拒绝', r.status === 400, 'status=' + r.status + ' err=' + (r.data && r.data.error));

  r = await req('/projects/' + project.id + '/tasks', { method: 'POST', body: {
    name: '越界测试', mode: 'recon', options: { targets: ['http://10.99.99.99'], ports: 'custom', custom_ports: '80' }
  }}, cookie);
  check('范围外目标被拒绝', r.status === 400, 'status=' + r.status + ' err=' + (r.data && r.data.error));

  r = await req('/projects/' + project.id, { method: 'DELETE' }, cookie);
  check('清理测试项目', r.status === 200, 'status=' + r.status);
}

main().catch(e => { console.error('FAIL', e); process.exit(1); });
