# 无头自主运行（autopilot）

`autopilot` 是 3.2.0 的赛事运行入口：不启动 Web 服务、不需要登录，直接读任务文件，建赛事/项目、导入目标、连接 VPN、同步题目、创建 AI 任务并等到终态。它与 UI 入口共用同一个数据目录和同一套引擎，不是第二个平台。

## 1. 最小命令

```bash
anqiong autopilot --task-file /data/task.json --data /data
```

- `--task-file`：JSON 任务文件（见下）。
- `--data`：数据目录，默认 `data`；生产上应指向持久卷。
- 进程退出码：任务文件/初始化失败为非 0；正常轮询结束为 0。逐行输出 JSON event，脚本按 `event:result` 取分数/token。

## 2. task-file 字段

```json
{
  "name": "TSecBench 自动运行",
  "authorization_basis": "比赛授权：TSecBench 2026，参赛队 xxx",
  "targets": ["http://10.0.100.58", "10.0.100.0/24"],
  "vpn_config_path": "/data/competition.ovpn",
  "vpn_user": "team",
  "vpn_pass": "secret",
  "max_challenges": 10,
  "time_budget_seconds": 28800,
  "token_budget": 2000000,
  "poll_seconds": 10,
  "provider": {
    "name": "planner",
    "kind": "openai",
    "base_url": "https://api.example/v1",
    "model": "glm-5.3",
    "api_key": "sk-...",
    "enabled": true
  },
  "competition": {
    "name": "TSecBench 2026",
    "platform": "TSecBench",
    "api_base": "https://tsecbench.example/api",
    "api_token": "...",
    "list_path": "/challenges",
    "start_path": "/challenges/{{challenge_id}}/start",
    "submit_path": "/challenges/{{challenge_id}}/submit",
    "submit_method": "POST",
    "submit_body": "{\"flag\":\"{{flag}}\"}"
  }
}
```

也可以只给 `competition_id`，复用已存在的赛事；`targets` 会通过 `ImportTargets` 追加到赛事项目授权范围。`challenge_ids` 支持外部 ID 或平台内部 ID，未给时按分值降序选择未解题目。

### Provider

`provider` 不存在时创建；`kind` 目前是 OpenAI 兼容。`api_key` 只在创建时写入加密存储，不会回显。Planner/Executor/Summarizer 角色绑定仍从设置接口 `ai.role.*` 读取；task-file 不覆盖角色绑定。

### 预算

- `time_budget_seconds` 默认 28800（8 小时），下限 60 秒。
- `token_budget` 默认 2,000,000。
- 引擎在任务级超时、AI 在每轮 token 累计后检查预算；超预算会写入 `budgetStop` 并收敛，不会无限跑。

## 3. 环境变量

执行原语只在赛事任务、且显式开启时可用：

```bash
export ANQIONG_EXEC_ENABLED=true
export ANQIONG_EXEC_ALLOW=sh,bash,curl,wget,python3,nmap,nc,cat,ls,find,grep,sed,awk,base64,jq,ffuf,sqlmap,nuclei
```

- 白名单是命令首词级；允许 `sh/bash` 等于允许 shell 内任意子命令，生产必须在隔离容器/网络策略里跑。
- `ANQIONG_EXEC_ALLOW` 未设置时有内置默认白名单；`read_file`/`write_file` 只允许任务工作区 `<data>/workspace/<taskID>` 内的相对路径。
- 执行超时 5–120 秒（默认 30 秒），输出截断 64KB；每次执行会写 `exec` 审计日志。

## 4. 输出事件

```text
{"event":"competition_created","competition_id":"...","project_id":"..."}
{"event":"vpn","status":"connected","competition":"..."}
{"event":"challenge_started","challenge":"...","task_id":"...","points":200}
{"event":"queue_created","count":3}
{"event":"result","score":600,"solved":2,"tasks":3,"tokens":123456}
```

`score`/`solved` 来自赛事记录；`tokens` 是本轮创建任务的实际累计。中途失败会输出 `event:error`，但已成功的题目不回滚。

## 5. 断点与重启

- `tasks.resume_cursor` 记录最近阶段；`engine.Recover` 对 `Options.Resume=true` 的赛事任务执行 requeue。
- 当前是**任务级**续跑：重启后会重新进入扫描阶段，再进入 AI；不会跳过已完成的扫描。真正的阶段级跳过需要后续把 cursor 与阶段输入一起持久化。
- `task_attempts` 保存工具名/参数/结果，重启后的 Planner/Worker 会看到历史尝试；相同动作连续 3 次会止损。

## 6. 并发与关闭容器（3.2.0）

- `POST /api/competitions/{id}/autopilot` 接受 `max_concurrent`，默认 1，赛事建议 3；平台不会超过 TSecBench 的 active 上限。
- 每个任务到终态后调用 `POST /api/challenges/{id}/close`，真正释放赛事容器；这一步防止旧 `IP:port` 被下一题复用。
- 任务超时（默认 20 分钟）、失败或停止都会先 close，再补下一题；不会让失败任务无限占用一个 active 槽。
- `GET /api/competitions/{id}/autopilot` 返回 `active`、`done`、`total`、`max_concurrent`；`POST /api/competitions/{id}/autopilot/stop` 停止当前并发队列。
- 同一赛事只应保留一个编排器（UI autopilot 或外部 orchestrator），不要双开；双开会重复启动同一题并互相抢 active 槽。

## 7. 已验证的本地 E2E

仓库内 `scripts/mock-headless-e2e.py` 和 `scripts/headless-e2e.json` 提供一个无外部依赖的 mock：

```bash
python scripts/mock-headless-e2e.py 18080
anqiong autopilot --task-file scripts/headless-e2e.json --data /tmp/anq-e2e
```

2026-12-09 在 Windows 上实际跑出的结果：任务 `done`，5 轮推理 / 4 次工具调用 / 720 token，`PUT /probe` 200，`exec_command` 输出 `HEADLESS_OK`，`ai_summary` 写 `uvicorn` 且没有幻觉成 Apache。这个 mock 只证明编排和工具链闭环，不代表真实赛事题目可解。

> 不要用真实比赛环境跑这个 mock task-file；它只用于本地验证。
