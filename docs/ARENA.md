# Arena 运行时（阿里 Agent 攻防挑战赛）

> 版本：v4.7.0（2026-12-18）　状态：P0 骨架完成，协议字段待官方接入文档（预计 2027-01-11 前公布）对齐

## 1. 组成

| 文件 | 作用 |
|---|---|
| `internal/arena/arena.go` | 领域类型（Challenge/HintOffer/TeamState/SubmitResult）与 `Scheduler` / `Solver` 接口 |
| `internal/arena/client.go` | 官方赛事调度网关 HTTP 客户端：状态拉取、单 flag 提交、提示购买、reset；路径与鉴权头全部可配置；兼容顶层字段与 `{"data":{...}}` 包装；提交响应兼容 `accepted` / `correct` |
| `internal/arena/ledger.go` | 多 flag 账本（已知 flag 总数、已接受集合、判定、部分得分、提示扣分、reset 状态）+ 提示购买策略 `ShouldBuyHint` + `ShouldReset` |
| `internal/arena/runtime.go` | 单题串行状态机：拉状态 → 收题 → 求解（同时后台轮询提示报价/剩余时间，切题即停）→ 结算 → 进化回调 |
| `internal/arena/mock.go` | `MockScheduler` 内存调度器与 `RunMock` 全链路演示（多 flag + 提示购买注入 + 切题） |
| `internal/selfcheck` | 工具链/数据目录/赛事环境变量自检，`anqiong --selfcheck` 与镜像 HEALTHCHECK 使用 |
| `Dockerfile.arena` + `scripts/arena-entrypoint.sh` | 离线镜像（linux/amd64，Debian 12 + 离线工具链）与进程守护重启循环 |

## 2. 调度网关默认约定（全部可覆盖）

`ClientConfig` / 环境变量（待官方文档公布后对齐）：

- `GET  {base}/api/agent/state` → `{status, round, server_time, remaining_seconds, challenge:{id,title,description,targets,attachments,flag_count,time_limit_seconds,score}, hints:[{id,title,price,available}], score}`
- `POST {base}/api/agent/challenges/{challenge}/submit` body `{"challenge_id","flag"}` → `{accepted|correct, duplicate, awarded, score|cumulative_score, message}`
- `POST {base}/api/agent/challenges/{challenge}/hints/{hint}` body `{"challenge_id","hint_id"}` → `{content|text}|{"data":{...}}`
- `POST {base}/api/agent/challenges/{challenge}/reset` body `{"challenge_id"}` → `{ok|success, penalty, message}`
- 鉴权头默认 `Authorization: Bearer <token>`（可改为 `BENCHMARK_TOKEN` 等）。

所有调用时间/轮次均以 `State` 返回为准；不自行按 8 小时推算。

## 3. 决策策略（可单测）

- **多 flag**：`FlagLedger` 记录 `FlagCount`，每拿到一个就提交；重复提交短路；`Accepted ≥ FlagCount` 才算完成。平台未给 `flag_count` 时按 1 处理。
- **提示宝箱**：`ShouldBuyHint(offer, ctx)`：
  - 已拿满全部 flag / 提示未开放 → 不买；免费提示直接领。
  - 时机：`ElapsedRatio ≥ 0.45` 或 `ModelRequests ≥ 18` 或 `StaleRounds ≥ 3`，否则先自行攻坚。
  - 价格：单价 ≤ 题分 15%，累计提示花费 ≤ 题分 25%（题分未知时跳比例上限）。
  - 已得部分 flag 且只因时间过半（非明确卡住）时，单价 > 题分 8% 不买。
  - 同一档只尝试购买一次；买到后通过 `OnHint` 热注入当前 AI 会话，立即消费。
- **reset**：`ShouldReset(ctx)`：必须平台可用且未用过；必须有环境损坏证据（`HealthBroken` 或连续不可达 ≥5）；已得部分 flag 且仅表现为不可达时不 reset（避免无谓扣分）。策略失败绝不 reset。
- **切题**：提示轮询发现 `Challenge.ID` 变化或状态非 active 即停止，不继续已截止的题。

## 4. CLI

```
anqiong arena --mock            # 本地状态机全链路演示（多 flag + 提示 + 切题）
anqiong arena --version
anqiong --selfcheck [--data DIR] # 输出环境自检 JSON；缺必需工具或数据目录不可写时退出码 1
```

真实调度模式待官方接入文档后接线（`runArena` 目前给出明确失败提示）。

## 5. 剩余事项（P0 → P1）

1. **EngineSolver**：把 `arena.Session` 接到 `engine/ai` 任务（创建 project/competition/challenge/task，`ai.Runner.SetFlagSubmitter` 代理到 `Session.SubmitFlag`，`OnHint` 注入为任务 user 消息，progress 上报 `ModelRequests/StaleRounds`）；待官方协议字段确认后一并联调。
2. **官方字段对齐**：2027-01-11 调试窗口开放后，把真实接口路径/字段/鉴权/错误码映射进 `ClientConfig` 与 `client.go`，并跑官方样题。
3. **镜像实测**：本机若无 Docker 需在构建机执行 `docker build -f Dockerfile.arena -t anqiong-arena:4.7.0 .`，核对 `docker save | gzip` <4GB、`--selfcheck` 通过、无外网可用。
4. **题型工具链扩展**：源码审计（文件检索/读取工具 + playbook）、二进制逆向（r2/gdb/z3 已装，补 ROP 套件）、仿真社工、智能体攻防、内网横向（多节点/隧道/凭据复用）。