import http from 'node:http';

const PORT = 19091;
const BASE = 'http://127.0.0.1:8787';
const TASK = process.argv[2] || '';

const server = http.createServer((req, res) => {
  if (req.method !== 'POST' || !req.url.includes('/chat/completions')) {
    res.writeHead(404).end('not found');
    return;
  }
  let body = '';
  req.on('data', c => body += c);
  req.on('end', () => {
    let payload = {};
    try { payload = JSON.parse(body); } catch (_) {}
    const hasTool = (payload.messages || []).some(m => m.role === 'tool');
    const auth = req.headers.authorization;
    const response = hasTool ? {
      id: 'mock-2',
      object: 'chat.completion',
      model: payload.model,
      choices: [{
        index: 0,
        message: {
          role: 'assistant',
          content: '',
          tool_calls: [{
            id: 'call_finish',
            type: 'function',
            function: {
              name: 'finish',
              arguments: JSON.stringify({ summary: '模拟智能体结论：目标存在 Git 源码泄露与 HTTP Basic 弱口令，建议优先还原源码提取凭据，再登录管理后台评估上传与命令执行能力。修复顺序：弱口令 → 源码泄露 → CORS 配置。' })
            }
          }]
        },
        finish_reason: 'tool_calls'
      }],
      usage: { prompt_tokens: 100, completion_tokens: 50, total_tokens: 150 }
    } : {
      id: 'mock-1',
      object: 'chat.completion',
      model: payload.model,
      choices: [{
        index: 0,
        message: {
          role: 'assistant',
          content: '',
          tool_calls: [{
            id: 'call_assets',
            type: 'function',
            function: { name: 'get_assets', arguments: JSON.stringify({ limit: 5 }) }
          }]
        },
        finish_reason: 'tool_calls'
      }],
      usage: { prompt_tokens: 80, completion_tokens: 20, total_tokens: 100 }
    };
    console.log('LLM_CALL', hasTool ? 'finish' : 'get_assets', 'auth=', auth ? 'present' : 'none');
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(response));
  });
});

async function api(path, options = {}, cookie = '') {
  const opts = Object.assign({}, options);
  opts.headers = Object.assign({ 'Content-Type': 'application/json' }, options.headers || {});
  if (cookie) opts.headers.Cookie = cookie;
  if (opts.body && typeof opts.body !== 'string') opts.body = JSON.stringify(opts.body);
  const res = await fetch(BASE + '/api' + path, opts);
  const setCookie = res.headers.get('set-cookie');
  if (setCookie) cookie = setCookie.split(';')[0];
  const text = await res.text();
  let data = text;
  try { data = JSON.parse(text); } catch (_) {}
  if (!res.ok) throw new Error((data && data.error) || ('HTTP ' + res.status));
  return { data, cookie };
}

async function main() {
  await new Promise(r => server.listen(PORT, '127.0.0.1', r));
  let cookie = '';
  let r = await api('/login', { method: 'POST', body: { username: 'admin', password: 'Anqiong@2026' } });
  cookie = r.cookie;
  const providers = (await api('/providers', {}, cookie)).data;
  for (const p of providers) {
    if (p.name === 'Mock Agent') await api('/providers/' + p.id, { method: 'DELETE' }, cookie);
  }
  r = await api('/providers', { method: 'POST', body: {
    name: 'Mock Agent', base_url: 'http://127.0.0.1:' + PORT + '/v1', model: 'mock-agent',
    api_key: 'mock-secret-key', temperature: 0.2, enabled: true
  }}, cookie);
  console.log('PROVIDER', r.data.id, 'has_key=', r.data.has_key);
  const providerId = r.data.id;
  r = await api('/tasks/' + TASK + '/analyze', { method: 'POST' }, cookie);
  console.log('ANALYZE', r.data.status || r.data.error);
  let summary = '';
  for (let i = 0; i < 40; i++) {
    const t = (await api('/tasks/' + TASK, {}, cookie)).data;
    summary = t.ai_summary || '';
    if (summary) break;
    await new Promise(res => setTimeout(res, 500));
  }
  console.log('AI_SUMMARY', summary);
  const logs = (await api('/tasks/' + TASK + '/logs?limit=200', {}, cookie)).data;
  const aiLogs = logs.filter(l => l.source === 'ai').map(l => l.message);
  console.log('AI_LOGS', JSON.stringify(aiLogs.slice(-6)));
  await api('/providers/' + providerId, { method: 'DELETE' }, cookie);
  server.close();
  if (!summary) { console.error('AI 分析未返回结果'); process.exit(1); }
}

main().catch(e => { console.error('FAIL', e); server.close(); process.exit(1); });
