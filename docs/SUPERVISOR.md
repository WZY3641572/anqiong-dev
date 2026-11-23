# 任务守护（自动拉起）

平台任务可能因为进程重启、goroutine 异常、长时间卡死而中断。`supervisor/server.mjs` 是平台侧车，通过平台 API 自动巡检并拉起任务。

## 触发条件

| 条件 | 动作 |
| --- | --- |
| `failed` 且错误包含 `服务重启` / `任务中断` / `任务执行异常` / `panic` | 自动 `restart` |
| `running` 但 `stall_ms` 内没有新日志 | `stop` 后 `restart` |
| `queued` 超过 `stall_ms` 仍未启动 | `restart`（生成新的执行任务） |
| `stopped` / `canceled` / `done` | 不处理 |
| 达到 `max_restarts` | 标记 `blocked`，停止拉起 |

平台启动时 `engine.Recover()` 会把上次残留的 `running` 任务标记为失败（“服务重启，任务中断”）；守护服务看到后立即创建复测任务并启动。

## 配置

`data/supervisor.json`：

```json
{
  "base_url": "http://127.0.0.1:8787",
  "username": "admin",
  "password": "***",
  "poll_ms": 5000,
  "stall_ms": 600000,
  "max_restarts": 3,
  "restart_interrupted": true
}
```

`data/` 已在 `.gitignore` 中。该文件含平台账号，建议限制 ACL，或改用仅本机可读的部署账号。

## 启动

```bat
scripts\start-supervisor.cmd
```

平台页面：`http://127.0.0.1:8788/#/supervisor`

## 自测

用 mock 平台验证：模拟一条 `failed / 服务重启，任务中断` 的任务，守护服务在 1 个巡检周期内调用 restart，生成 `Mock Interrupted · 复测` 任务，状态为 `restarts=1`。生产环境可用 `POST /supervisor/api/poll` 手动触发一次巡检。

## 状态接口

- `GET  /api/status`：守护状态、被守护任务、重启次数、事件
- `POST /api/poll`：立即巡检一次

## 边界

- 只做“重启到新任务”，不做阶段级断点续跑；已完成的资产/漏洞不会重复写入（平台按唯一键去重）。
- 重启会创建 `· 复测` 任务，并继承原任务的选项；血缘记录在 `supervisor-state.json`。
- 守护服务本身不修改数据库，不绕过范围/授权校验。
- 若平台进程未启动，守护服务只能报告错误；平台进程自动拉起属于下一层进程守护。
