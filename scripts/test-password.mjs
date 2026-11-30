const BASE = 'http://127.0.0.1:8787';
const OLD = 'Anqiong@2026';
const TEMP = 'TempPass@2026';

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
  try { data = await res.json(); } catch (_) {}
  return { status: res.status, data, cookie: (res.headers.get('set-cookie') || '').split(';')[0] };
}
function check(name, ok, detail) {
  console.log((ok ? 'PASS' : 'FAIL') + ' ' + name + (detail ? ' :: ' + detail : ''));
  if (!ok) process.exitCode = 1;
}
async function login(password) {
  return req('/login', { method: 'POST', body: { username: 'admin', password } });
}

async function main() {
  const a = await login(OLD);
  check('登录会话 A', a.status === 200);
  const b = await login(OLD);
  check('登录会话 B', b.status === 200);

  let r = await req('/account/password', { method: 'POST', body: { current_password: 'wrong-password', new_password: TEMP } }, a.cookie);
  check('错误当前密码被拒绝', r.status === 400, 'status=' + r.status);

  r = await req('/account/password', { method: 'POST', body: { current_password: OLD, new_password: TEMP } }, a.cookie);
  check('修改密码成功', r.status === 200, 'status=' + r.status);

  r = await req('/me', {}, b.cookie);
  check('其他会话已失效', r.status === 401, 'status=' + r.status);

  r = await req('/me', {}, a.cookie);
  check('当前会话保持有效', r.status === 200, 'status=' + r.status);

  const oldLogin = await login(OLD);
  check('旧密码登录失败', oldLogin.status === 401, 'status=' + oldLogin.status);

  const newLogin = await login(TEMP);
  check('新密码登录成功', newLogin.status === 200, 'status=' + newLogin.status);

  r = await req('/account/password', { method: 'POST', body: { current_password: TEMP, new_password: OLD } }, newLogin.cookie);
  check('恢复演示密码', r.status === 200, 'status=' + r.status);
}

main().catch(e => { console.error('FAIL', e); process.exit(1); });
