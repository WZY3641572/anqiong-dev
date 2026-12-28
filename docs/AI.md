# AI 接入与对话

> v4.10.0 起执行层升级为三层角色节点架构：赛题派发智能体（`dispatcher.md`）→ 第三层解题手节点（`ctf_solver.md` / `pentest_solver.md` / `blackbox_recon.md`）+ 证据校准手（`evidence_verifier.md`），角色提示词与记忆文件见 `docs/AGENT-ROLES.md`。

黯穹 2.2.0 的 AI 层支持三类协议：

- `openai`：OpenAI 兼容接口（OpenAI、DeepSeek、Moonshot、DashScope、智谱、SiliconFlow、OpenRouter、Groq、Ollama、LM Studio）
- `anthropic`：Anthropic Messages API
- `gemini`：Google Gemini `generateContent`

## Provider

设置 → 模型端点 → 添加模型，可直接选择 13 个预设，也可以手动填写：

- 名称
- 协议
- Base URL
- 模型 ID
- API Key（本地 Ollama 可留空）
- 温度

密钥使用 AES-GCM 加密，不回显。测试按钮会按照所选协议发送一条最小请求。

## 对话

导航栏「AI 助手」：

- 对话持久化到 SQLite
- 支持 SSE 流式输出
- 可绑定项目和模型端点
- 对话上下文会注入项目资产/漏洞摘要
- 自然语言对话不会自动执行扫描

## 指令

- `/help`
- `/projects`
- `/project <项目ID>`
- `/provider <模型ID>`
- `/findings [severity]`
- `/assets [kind]`
- `/tasks`
- `/scan <项目ID>`：对已授权项目下发全量扫描
- `/report <任务ID>`
- `/clear`

## 本地模型建议

本机为 i7-10700 + 32GB RAM，无可用 CUDA（GT 730 2GB，Compute Capability 3.5，低于 Ollama CUDA 5.0 门槛，Ollama 会回退 CPU）。

实测 `qwen2.5:3b`：约 12 tok/s，100% CPU，适合聊天，复杂工具调用偏弱。

建议：

- 日常聊天/指令：Qwen3-4B Q4（约 2.5GB）
- 平台研判：Qwen3-8B / Qwen2.5-7B Q4（约 5GB，预计 4-6 tok/s）
- 不建议为 GT 730 折腾 GPU 推理；2GB 显存即使换运行时也只能全量跑 1.5B 级别
