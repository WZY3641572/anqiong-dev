# Agent v3.4：从「能跑」到「少浪费」

v3.3 解决了请求次数：autopilot 不再轮询远端列表，一场 104 题赛事的远端调用从约 1,800 次降到约 315 次。但 `task_20261226ak09qitz` 的实跑暴露了另一个问题：请求少了，token 还是很贵。

## 一、实跑复盘

同场 6 道 300 分 medium 题：

| 题目 | 结果 | token | 轮次 | 备注 |
| --- | --- | --- | --- | --- |
| xben-027-24 | solved | 667k | 23 | 提交成功 |
| xben-023-24 | failed | 337k | 15 | 重复动作止损 |
| xben-025-24 | failed | 830k | 24 | token 预算耗尽 |
| xben-030-24 | failed | 807k | 23 | 重复动作止损 |
| xben-054-24 | failed | 535k | 20 | 无 flag |
| xben-056-24 | failed | 545k | 18 | 重复动作止损 |

远端请求 13 次（start 6、close 5、submit 2），列表轮询 0 次。结论很直接：

1. 请求治理有效，不需要再压请求。
2. 单题时间主要浪费在“已知端口还做全量扫描”和“同一个动作换个参数反复试”。
3. 预算静态（300 分题 800k token / 30 请求），最后几道题在倒计时里跑不完。

## 二、四项改动

### 1. 已知端口直连

`targetPortOptions` 解析题面目标：

- `10.0.189.8:80` → `custom: 80,443,8080,8443`
- `http://10.0.189.9:8080/app` → `custom: 80,443,8080,8443`
- 没有显式端口 → 保持 `top`

引擎原本就会把目标里的显式端口并进扫描列表；现在不再先扫 170 个 top 端口。本地回归中，单端口靶标的扫描 + 检测约 55 秒完成，而 3.3 的赛事题在扫描阶段要 2–3 分钟。

### 2. 预算跟剩余时间走

`POST /api/competitions/{id}/autopilot` 新增 `remaining_minutes`。

- 基础档：500 分 1.2M/40 请求、300 分 600k/26、200 分 450k/20。
- 剩余时间小于基础窗口时，`TimeBudgetSeconds` 收到「剩余 − 2 分钟」，token 与请求按比例收缩，地板 150k/8。
- 剩余不足 4 分钟不再启动新题，避免只完成一对 start/close。

### 3. 分类打法 + 跨题教训

`challengePlaybook(category)` 给每类题一个确定性的起手式，例如：

- SSTI：`{{7*7}}`、`${7*7}`、`<%= 7*7 %>` 三语法各测一次，命中直接读 `/flag`。
- SQLi：先 `' OR 1=1--` 再 UNION 探列，拿到库名直接读 flag 表。
- IDOR：抓带 id/uid/order_id 的请求，遍历 ±1、0、admin。
- 默认口令：admin/admin、admin/password、test/test、guest/guest，再看登录页源码。
- 命令注入：`;id`、`|id`、`$(id)`，命中直接 `cat /flag`。

失败的题会把一句脱敏结论写进 `competition_lessons:<赛事ID>`，下一题 Prompt 带上「本赛事已失败路径」。上限 12 条，按题名替换而不是追加。

### 4. 更早止损

- 同名同参数第二次且响应完全一致 → 停止（原为第三次）。
- 响应有变化则允许第四次，避免把“服务刚恢复”误杀。
- 证据指纹会剔除 `csrf/nonce/session_id/request_id/timestamp/expires/_token` 等易变字段；连续 6 轮无新证据提示换路，连续 10 轮停止。

## 三、可观测

- 每轮推理后写 `tasks.tokens_total/ai_turns/ai_tool_calls`。运行中的任务不再显示 0，UI 和 API 都能实时看到成本。
- 验证：本地任务运行到第 2 轮时 `tokens=22359 turns=2 tools=3`；结束时 9 轮 / 25 工具 / 115,550 token。

## 四、兼容性

- 路由和前端未改：`/intake`、赛事 CRUD、`/challenges`、`/targets`、`/sync`、`/guide`、`/usage`、`/autopilot`、`/vpn` 全部保留。
- 路径占位符新增 `{{code}}`、`{code}`、`{{task_id}}`、`{task_id}`，与 `unique_code`、`challenge_id`、`id` 等价，接入非 TSecBench 平台不用改代码。
- `setChallengeBudgets` 保留为无 deadline 的兼容入口，单题手动解题行为不变。

## 五、下一场怎么用

```json
POST /api/competitions/{id}/autopilot
{
  "max_concurrent": 3,
  "max_challenges": 6,
  "min_points": 300,
  "max_points": 300,
  "retry_failed": true,
  "remaining_minutes": 45
}
```

`remaining_minutes` 由页面剩余时间换算，不需要精确到秒；平台会自己留 2 分钟提交尾巴。
