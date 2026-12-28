# 角色节点架构（v4.10.0）

黯穹的 AI 执行层从「单个大 system prompt + Planner 自然语言建议」升级为三层、文件化的角色节点架构。目标是把职责边界、派发约束和长期记忆固化下来，稳定复用于 CTF 解题、授权渗透测试和 ARTEX 风格的黑盒侦察。

## 三层结构

```text
第一层：平台总控（确定性 Go 代码）
  任务/赛事上下文、授权范围、目标账本、预算、能力闸门、并发与收尾
        │
        ▼
第二层：赛题派发智能体 dispatcher（只读，不调用工具）
  internal/ai/prompts/dispatcher.md
  研判 profile，选择第三层主角色与辅助节点，输出 dispatch 约束 + hypotheses
        │
        ▼
第三层：解题手节点（按 dispatcher 选择加载）
  internal/ai/prompts/ctf_solver.md          CTF 解题手
  internal/ai/prompts/pentest_solver.md      授权渗透测试手
  internal/ai/prompts/blackbox_recon.md      黑盒侦察手（ARTEX 风格）
  internal/ai/prompts/evidence_verifier.md   证据校准手（默认辅助质量门）
        │
        ▼
每个主角色节点维护自己的两个长期记忆文件：
  <DataDir>/agent-memory/<scope>/<role>/TOOLS.md       上限 1200 字
  <DataDir>/agent-memory/<scope>/<role>/EXPERIENCE.md  上限 1600 字
```

`scope`：赛事任务为 `competition_<赛事ID>`，普通任务为 `project_<项目ID>`；同一节点在同一赛事/项目内跨任务、跨 worker、跨重启复用。

## 节点职责

| 节点 | 文件 | 职责 |
| --- | --- | --- |
| 通用规则 | `internal/ai/prompts/shared.md` | 授权边界、证据回执、注入防护、预算、flag 处理、角色记忆协议 |
| 赛题派发智能体 | `internal/ai/prompts/dispatcher.md` | 只读研判 `ctf/pentest/blackbox` 画像，选主角色与辅助节点，输出 `dispatch` 约束和最多 5 条可验证假设；兼容旧版 Planner JSON |
| CTF 解题手 | `internal/ai/prompts/ctf_solver.md` | 侦察→假设→最小验证→利用→flag/影响证明闭环，不写死 flag 格式，覆盖 Web/Pwn/Reverse/Crypto/Misc |
| 渗透测试手 | `internal/ai/prompts/pentest_solver.md` | 资产/攻击面→漏洞假设→最小化只读验证→证据→报告，保留原有渗透能力 |
| 黑盒侦察手 | `internal/ai/prompts/blackbox_recon.md` | 端口/服务/HTTP/API 指纹、暴露面测绘与非破坏性检查，保留 ARTEX 类似黑盒能力 |
| 证据校准手 | `internal/ai/prompts/evidence_verifier.md` | 核对回执、区分观察/推断/未验证、负面对照、多 flag 与证明闭环，防止提前收尾 |
| 赛事契约 | `internal/ai/prompts/competition_contract.md` | 赛事模式、指南执行契约、`/upload`→`/verify` 影响证明、纯解题模式规则 |

## 第三层约束链路

1. 第二层 `dispatcher` 返回 JSON：
   `{"profile":"ctf|pentest|blackbox","primary_role":"ctf_solver|pentest_solver|blackbox_recon","support_roles":["evidence_verifier"],"dispatch":"...","tool_policy":"...","memory_focus":"...","hypotheses":[...],"gaps":[...]}`
2. 平台确定性解析并保留这些字段（旧缓存缺失时按任务上下文补全默认角色）。
3. 第三层 system prompt 由 `shared.md` + 角色文件 + `【第二层·赛题派发智能体约束】` + 授权边界装配。第三层不依赖自然语言口头约定。
4. 所有角色文件通过 `go:embed` 编进单体二进制，修改提示词只需改 Markdown 文件并跑测试，不会改变业务逻辑。

## 角色长期记忆

- 通过内置工具 `update_agent_memory(kind=tools|experience, mode=append|replace, content=...)` 写入，不接受任意路径。
- `TOOLS.md` 上限 1200 字，`EXPERIENCE.md` 上限 1600 字（按 rune 计）。
- 超出上限时按行从最新条目向前保留，丢弃较早条目；写入前脱敏疑似 flag、answer、token、password、cookie、API key。
- 记忆内容每轮注入作战态势块；worker 交接/重置时重新注入，避免长上下文丢失。
- 初始为空时不额外占用上下文；写入后自动出现在后续请求中。

## 兼容性

- 原有 `Planner → Worker` 流程、计划缓存、能力闸门、目标账本、brief 账本、单/多 flag、`/upload`→`/verify`、纯解题模式保持不变。
- 旧版 Planner 只返回 `hypotheses/gaps` 时，`parseAgentDispatch` 根据赛事/题面/`recon` 模式自动补全角色，历史计划缓存仍可命中。
- 原有 `systemPrompt` / `competitionSystemPrompt` 入口保留，供单测与兼容调用。