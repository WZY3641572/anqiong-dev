# 黯穹 v3.3：指南驱动的自主赛事 Agent

v3.3 解决两个问题：  
1. 参赛后远端 API / 模型请求量异常增长；  
2. 平台能接入比赛，但还不能把“准考证里的规则”变成每道题都可执行的约束。

本版不把题目解法写死，也不把赛事 API 路径写死。平台负责**准入、资源、缓存、提交**，Agent 负责**在授权目标内自主验证**。

## 1. 请求量从哪里来

61861 的 4 小时 21 分运行里，页面显示 217 条事件：

- 77 次 start
- 77 次 close
- 60 次 success
- 2 次 fail
- 1 次任务开始

但 217 不是 API 请求总量。外置 `anq-bench-orchestrator-v4.py` 的循环每 5–10 秒执行：

```text
GET https://tsecbench.zc.tencent.com/openapi/v1/challenges   # 远端全量列表
GET http://127.0.0.1:8787/api/competitions/{id}/challenges    # 平台全量列表
```

按 4 小时 21 分、10 秒一次估算，仅远端列表约 1,566 次，本地平台列表也约 1,566 次；再加 start/close/submit，总请求量约 1,800 次。真正必要的 start/close 只有 154 次。**主要浪费不是解题本身，而是“为了看状态”反复拉全量列表。**

模型侧也有成本：91 个赛事任务、1,414 个 Worker 轮次、约 1,500 个模型请求（含 Planner）、39.9M token；其中 23 个任务是被停止的长尾。

## 2. v3.3 的请求治理

### 2.1 内置 autopilot 不轮询远端列表

`POST /api/competitions/{id}/autopilot` 启动时只同步一次题目，之后：

```text
取本地队列 → start（该题一次）→ 本地任务状态轮询 → close（该题一次）
                                              ↘ submit（拿到 flag 时一次）
```

一个 104 题赛事的远端请求上限约为 `104 start + 104 close + 104 submit + 1 list + 1 health ≈ 314`，相比 v3.2 的外置轮询约 1,800 次，减少约 82%。

外置 v4 脚本只保留为排障参考，不再是产品运行入口。

### 2.2 列表缓存 + 单飞

- `SyncChallenges` 默认 60 秒 TTL，环境变量 `ANQIONG_COMPETITION_CACHE_SECONDS` 可在 5–600 秒间调整。
- 并发刷新会被 `syncMu` 合并，只发一次网络请求。
- `ForceSyncChallenges` 用于“同步题目”按钮；UI 传 `?force=1`。
- 同步失败时，30 分钟内的旧列表可以作为 stale fallback，避免赛事 API 短抖动把 UI 打空；用量面板会记录 `stale_fallbacks`。
- UI 的“API 用量”显示远端 list/start/close/submit、缓存命中和模型请求估算。

### 2.3 地址生命周期

TSecBench 指南明确：`container_addr` 只在该题 start/stop 之间有效，停止后 IP 会复用。v3.3 做三件事：

1. `StartChallenge` 的 start 响应没有 `container_addr` 时，**不回退 `ch.Target`**；清空旧地址并标记失败。
2. 同步列表时按 `container_status` 判断：
   - `available/ready/running` → running
   - `pending/starting` → starting
   - `stopped/closed/stop_pending` → imported，并清空旧 target
3. `close` 成功后清空地址；下一次 start 必须使用新响应。

### 2.4 模型请求预算

赛事任务新增 `max_model_requests`，按分值分档：

| 分值 | 时间预算 | token 预算 | 模型请求上限（含 Planner） |
|---|---|---|---|
| 200 | 1200s | 600k | 22 |
| 300 | 1500s | 800k | 30 |
| 500 | 2400s | 1.5M | 45 |

达到预算后任务停止，autopilot 关闭容器并补下一题。这样可以避免低分失败题占着 3 个并发槽位，而高分题还在排队。

### 2.5 同类题 Planner 缓存

Planner 只做规划、不调用工具。v3.3 按 `平台 + 分类 + 难度 + 分值档` 缓存策略骨架：

- 缓存前把目标 URL / IPv4 / 题目名泛化为 `{{TARGET}}` / `{{TARGET_HOST}}` / `{{CHALLENGE}}`；
- 同一分类的下一题直接复用策略，跳过第一次 Planner 请求；
- 缓存计划仍会在当前任务重新登记意图；执行中发现与实时证据冲突时以证据为准。

### 2.6 HTTP 读缓存

`http_request` 对 GET/HEAD/OPTIONS 增加 20 秒进程内缓存：

- 相同 method + URL + headers 的重复读直接返回 `[CACHE HIT 20s]`，不再访问目标；
- POST/PUT/PATCH/DELETE 自动清空缓存，避免登录后仍读登录前页面；
- `http_raw` 不缓存，保留手工构造报文的原样发送。

## 3. 指南驱动

### 3.1 确定性解析

`internal/competition/guide.go` 解析：

- `BENCHMARK_BASE_URL` / `API Base` / `BASE_URL`（优先于 VPN 健康检查地址）
- `BENCHMARK_TOKEN` / `TOKEN` / UUID
- `BENCHMARK_TOKEN` 请求头（无 Bearer）或 `Authorization`（Bearer）
- list / start / submit / close 路径，支持 `{id}`、`{unique_code}`、`{challenge_id}`
- submit body、`correct=true` 成功字段
- flag 格式
- 最多同时启动几道题
- VPN 健康检查 URL
- “禁止/必须/只能/不要/最多/超时/幂等/地址复用”规则摘录

模型抽取仍可用于非标准指南，但 TSecBench 准考证会由确定性解析覆盖，避免把 `http://10.0.100.58` 误当 API Base。

### 3.2 Prompt 执行契约

每道题的 system prompt 都包含：

```text
【参赛指南执行契约】
- API 基址：...（凭证由平台注入）
- 同时最多 3 个活动容器
- 启动返回地址只在本次 start/close 之间有效
- VPN 健康检查：...
- flag 格式：...
- 规则摘录：...
- API 调用纪律：不要重复拉取题目列表，不要为了刷新状态反复请求赛事 API
```

Agent 不再只看到一段截断的指南原文，而是看到可执行的硬约束。

### 3.3 导入与热更新

- 导入准考证：创建赛事后自动同步一次题目；失败只返回 warning。
- `POST /api/competitions/{id}/guide`：
  - `apply=false`：只解析预览，不写库；
  - `apply=true`：更新 API 基址、请求头、路径、提交体、成功字段、flag 格式和 token；旧 token 不会被空值覆盖。
- UI 的“解析指南”按钮可在换新 token / 新一场比赛时直接热更新，不需要重建赛事。

## 4. 多 VPN、多赛事

沿用 v3.2：

- OpenVPN：`--config` 启动，CIDR 收敛；
- WireGuard：Windows `wireguard.exe /installtunnelservice`，Linux `wg-quick`；
- 赛事模板：TSecBench、CTFd、通用 REST；
- 网络预检：`exec_command` 前检查 URL/IPv4；运行期仍建议加容器出站防火墙，因为工具层不能覆盖 DNS 重绑定、代理和编码地址。

自动解题开始前，`CheckGuideHealth` 会按指南里的健康检查 URL 做一次请求；`status=ok` 才继续。没有健康检查的指南则跳过。

## 5. 运行流程

1. 在赛事中心导入准考证/指南 + VPN 配置；
2. 平台解析并创建赛事、项目、scope，自动同步题目；
3. 连接 VPN（OpenVPN / WireGuard）；
4. 点“自动解题”，设置并发（不超过指南上限）；
5. 平台按分值从高到低取题，start → AI 解题 → submit → close，再补下一题；
6. 在“API 用量”确认远端调用和缓存命中；不要同时启动外置 v4 编排器。

## 6. 已知边界

- 40 秒级的 TSecBench 列表刷新仍会消耗一次请求；v3.3 的默认是 60 秒，若赛事明确限制请求频率，可调到 120–300 秒。
- 模型请求预算按“请求数”而不是 token 精确计费；`completeWithFallback` 的重试可能让实际请求略高于计数。
- Planner 缓存只按分类/难度复用，不替代实时证据；复杂题仍可能需要完整 Planner。
- 关闭容器依赖赛事提供 close 契约；没有 close 的赛事只释放本地地址。
- `exec_command` 的 scope 预检不是网络级隔离；需要硬隔离时请使用容器出站策略。
