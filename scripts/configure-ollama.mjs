import fs from 'node:fs';

const BASE = 'http://127.0.0.1:8787';
const OLLAMA = 'http://127.0.0.1:11434/v1';

let cookie = '';
async function api(path, options = {}) {
  const opts = Object.assign({}, options);
  opts.headers = Object.assign({}, options.headers || {});
  if (cookie) opts.headers.Cookie = cookie;
  if (opts.body && typeof opts.body !== 'string') {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch(BASE + '/api' + path, opts);
  const sc = res.headers.get('set-cookie');
  if (sc) cookie = sc.split(';')[0];
  const text = await res.text();
  let data = text;
  try { data = JSON.parse(text); } catch (_) {}
  if (!res.ok) throw new Error((data && data.error) || ('HTTP ' + res.status));
  return data;
}

async function main() {
  await api('/login', { method: 'POST', body: { username: 'admin', password: 'Anqiong@2026' } });
  const existing = await api('/providers');
  for (const p of existing) {
    if (/Ollama|Mock Agent/.test(p.name)) await api('/providers/' + p.id, { method: 'DELETE' });
  }
  const model = process.env.OLLAMA_MODEL || 'qwen2.5:3b';
  const provider = await api('/providers', { method: 'POST', body: {
    name: 'Ollama · ' + model,
    base_url: OLLAMA,
    model,
    api_key: '',
    temperature: 0.2,
    enabled: true
  }});
  console.log('PROVIDER', provider.id, provider.name, provider.model);
  const test = await api('/providers/' + provider.id + '/test', { method: 'POST' });
  console.log('TEST', JSON.stringify(test));

  const demoPath = './data/demo.json';
  if (!fs.existsSync(demoPath)) { console.log('NO_DEMO'); return; }
  const demo = JSON.parse(fs.readFileSync(demoPath, 'utf8'));
  console.log('TASK', demo.task);
  await api('/tasks/' + demo.task + '/analyze', { method: 'POST' });
  const started = Date.now();
  let summary = '';
  while (Date.now() - started < 900000) {
    const t = await api('/tasks/' + demo.task);
    summary = t.ai_summary || '';
    if (summary) break;
    await new Promise(r => setTimeout(r, 4000));
  }
  console.log('AI_SUMMARY_START');
  console.log(summary || '(empty)');
  console.log('AI_SUMMARY_END');
  const logs = await api('/tasks/' + demo.task + '/logs?limit=400');
  const aiLogs = logs.filter(l => l.source === 'ai').map(l => l.message);
  console.log('AI_LOGS', JSON.stringify(aiLogs.slice(-12)));
}

main().catch(e => { console.error('FAIL', e); process.exit(1); });
