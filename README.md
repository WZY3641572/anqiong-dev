# 黯穹 ANQIONG

> **全链渗透作战平台** · Go 单体后端 + 内嵌 Web 控制台 · 单文件部署 · 通用作战手册 / 战例库

> 北极星与五层作战架构：[docs/VISION.md](docs/VISION.md)

黯穹面向**已授权的安全测试**：把资产侦察、漏洞检测、AI 研判、证据留存与报告归档收敛到一个可部署、可审计、可扩展的作战平台。它不是扫描器拼盘，而是以「项目授权 → 范围校验 → 多阶段任务 → 实时事件 → 人工复核 → 报告」为主线的完整工作流。

> **仅限**自有环境、隔离靶场、已签署授权书或比赛/攻防演练明确授权的目标。使用者对全部操作承担法律责任。

![作战总览](docs/screenshots/dashboard.png)
![任务实时日志](docs/screenshots/task.png)
![AI 智能研判](docs/screenshots/ai.png)
![攻击面图谱](docs/screenshots/graph.png)
![漏洞证据抽屉](docs/screenshots/finding.png)
![作战手册与战例库](docs/screenshots/manual.png)
![远程控制台](docs/screenshots/remote.png)
![任务守护](docs/screenshots/supervisor.png)

<p><img src="docs/screenshots/palette.png" width="620" alt="Ctrl K 命令面板"> <img src="docs/screenshots/mobile.png" width="240" alt="移动端控制台"></p>

## 为什么是黯穹

- **零外部依赖部署**：单二进制、内嵌前端、SQLite（纯 Go 驱动），`scp` 上 Linux 就能跑；也可 Docker / systemd 托管。
- **授权边界是硬约束**：任务启动前校验目标必须落在项目授权范围内；重定向、DNS 解析、AI 工具调用同样受范围校验；云元数据地址永久封禁。
- **真实可用的检测链**：TCP 端口扫描 / 服务指纹 / HTTP 指纹与 TLS / 敏感路径 / Web 爬虫与 JS 密钥提取 / 子域枚举 / 28 个内置检查 / 可选 Nuclei。
- **AI 不是聊天框**：OpenAI 兼容的函数调用智能体，多端点顺序失败切换（429/5xx/网络错误自动换模型）；执行前先由 Planner 只读规划验证假设并落库为意图，再由 Worker 通过受控工具执行；动作工具必须带 `intent_id`，未启动或依赖失效会被工具级能力闸门拒绝。
- **赛事模式与自主运行（3.4.0）**：在 AI 助手里上传准考证、参赛指南和 VPN 配置，平台自动解析 `BENCHMARK_TOKEN`/API 基址/start-submit-close 契约、建立赛事项目、按「只路由赛事网段」重写并连接 OpenVPN/WireGuard、同步题目、单题或按分值批量 AI 解题，并按指南里的判题接口提交 flag。3.3 修复赛事 API 请求过量，3.4 在此基础上把单题 token 花在漏洞类而不是全量扫描与重复请求上：内置 autopilot 不再轮询全量列表，列表 60 秒缓存 + 单飞，题目地址 stopped 即清空，且 start 无 `container_addr` 时不再复用旧地址；新增模型请求预算、同类题 Planner 缓存与 HTTP 读缓存。见 `docs/AGENT-V3.3.md`、`docs/AGENT-V3.4.md`、`docs/COMPETITION-INTEGRATION.md`、`docs/AUTOPILOT.md`、`docs/COMPETITION-TEMPLATES.md` 与 `docs/COMPLIANCE.md`。
- **研究状态**：事实（observed/verified/refuted/stale）、能力（身份/会话/访问/凭据）与 Planner 意图（planned/running/done/blocked）分层记录；能力到期自动失效，依赖失效能力的假设被标记 `blocked`；AI 不能自证 `verified`。
- **实时作战视图**：SSE 推送阶段进度、扫描日志、漏洞与报告事件；任务详情可边跑边看。
- **双图视角**：资产图谱（项目 → 主机 → 端口 → Web → 路径 → 漏洞）与实时攻击链研判。
- **靶场编排**：内置 Docker 竞赛网络（DMZ / 运维区 / 核心区）与 DC-1..DC-9 VMware 靶场导入脚本。
- **工程化底座**：bcrypt、会话、登录限速、CSP、AES-GCM 加密模型密钥、审计日志、完整单元测试。

## 核心能力

| 模块 | 能力 |
| --- | --- |
| 项目与授权 | 项目级授权依据、目标清单、授权确认；所有任务强制范围校验 |
| 资产侦察 | TCP connect 端口扫描（Top 180 / 全端口 / 自定义）、Banner、服务识别、HTTP 探测、标题、TLS 证书、技术指纹 |
| 路径发现 | 90+ 敏感路径（.git、.env、备份包、Actuator、Swagger、Druid、phpinfo 等） |
| 爬虫与前端分析 | 同源爬虫、JS 端点提取、硬编码密钥/Token 识别（AK、sk、Google、GitHub、JWT） |
| 子域枚举 | 内置 80+ 常见子域字典，自动校验授权范围并纳入扫描 |
| 漏洞检测 | 28 个内置检查：源码/配置/备份泄露、目录浏览、Actuator、Swagger、Druid、pprof、Docker API、Elasticsearch、CORS、安全响应头、Cookie 属性、GraphQL、Basic/表单弱口令、Shiro/ThinkPHP 指纹、管理入口、TLS、敏感构建文件、反射 XSS、报错 SQLi、路径穿越、开放重定向、WAF 识别 |
| 漏洞复核 | 独立复核状态（未复核 / 已独立验证 / 本轮未复现 / 待补证）、复核说明与复核人/时间留痕；高危确认闸门、复核请求/响应/负对照副本、待复核队列；报告输出复核计数与逐条结论 |
| 外部模板 | Nuclei JSONL 适配器（安装后可选启用） |
| AI 智能体 | OpenAI 兼容接口；Planner / Executor / Summarizer 角色路由；多模型顺序失败切换；Planner 只读前置规划并落库 `intents` + Worker 工具执行；动作工具 `http_request/port_scan/path_scan/run_checks/record_finding` 带 `intent_id`，工具级能力闸门强制启动意图；3.1 增加 `exec_command`、文件读写、`scope_check`、HTTP 全方法/原始重放/multipart/cookie jar；持久 `task_attempts` 防止重启后重复失败路径；4.10.0 升级三层角色节点：`docs/AGENT-ROLES.md`，提示词固化为 `internal/ai/prompts/*.md`，支持 CTF/渗透/黑盒节点按角色长期记忆（`TOOLS.md` 1200 字、`EXPERIENCE.md` 1600 字）；4.11.0 强化跨任务/重启交接（合并同题多轮简报、部分 flag 进度与动作线索）、多 flag 后渗透取旗打法、自动沉淀角色经验，并修复 AI 研判异常被误记为完成的问题 |
| 赛事域（3.4.0） | 外部赛事接入：AI 对话读取准考证/参赛指南/VPN 配置，自动建赛事项目、适配 OpenVPN/WireGuard（只路由赛事网段）、按通用 REST/CTFd/TSecBench 适配器同步题目/启动容器/关闭容器、单题或最多 3 路并发 AI 解题、提交 flag；3.3 增加指南确定性解析、API 用量/缓存、模型请求预算、Planner 缓存与 HTTP 读缓存；见 `docs/AGENT-V3.3.md`、`docs/AGENT-V3.4.md`、`docs/COMPETITION-INTEGRATION.md`、`docs/AUTOPILOT.md`、`docs/COMPETITION-TEMPLATES.md`、`docs/COMPLIANCE.md` |
| 研究状态 | `facts` 事实版本（observed/verified/refuted/stale）、`capabilities` 能力（active/blocked/expired）与 `intents` 意图（planned/blocked/running/done/failed/abandoned）；失效能力自动阻断 Planner 假设，动作工具拒绝未启动意图；项目「研究状态」页展示事实/能力/意图；见 `docs/USER-GUIDE.md` |
| 实时协同 | SSE 日志、进度、漏洞、报告事件；任务停止 / 复测 / 重新研判 |
| 利用链闭环 | 中高危确认自动开链，0→6 深度记录 payload/证据/结论；blocked 需 ≥3 变体，open 链阻断交付，连续无打穿提示止损；见 `docs/CHAIN.md` |
| 作战手册 | 通用黑盒方法论：侦察 → 验证 → 立足 → 提权 → 横向 → 证据；附 10 场赛事战例索引，不绑定单一题目 |
| 通道模型 | Direct / Proxy / Browser-only 三种通道；单向通道下不自动下发扫描，改为人工执行 + 平台取证 |
| 远程控制台 | 任意 HTTP(S) 比赛入口：Guacamole / VNC / RDP Web / 普通网页；入口可保存切换，普通键盘与 X11 keysym 兼容键盘，支持 Windows/Linux 锁屏登录，见 `docs/REMOTE.md` |
| 任务守护 | 自动巡检 `恢复中断` / `无日志卡死` 任务，自动 stop + restart，限制重试次数并阻塞异常循环；见 `docs/SUPERVISOR.md` |
| 赛题工坊 | 自然语言/预设生成 Web、服务、组网三类可运行靶场，支持一键组网、直接验证、平台扫描验收与覆盖率对比；见 `docs/LABSTUDIO.md` |
| VM 运行 | Windows 原生 exe 受 Smart App Control 限制；2.4.0 运行于隔离 Alpine VM（数据盘持久化、串口控制台、一键恢复），宿主 8788 → 18787；见 `docs/VM-RUNTIME.md` |
| 报告 | Markdown 报告自动归档与下载，含授权范围、资产表、漏洞详情、证据、攻击链研判与研究状态/能力附录；AI 研判完成后自动同步到报告 |
| 靶场 | Docker Compose 靶场（DVWA / Juice Shop / SSH 跳板 / MySQL / SMB）与 DC 虚拟机导入 |
| 运维 | 单二进制、Dockerfile、Compose、systemd、健康检查、数据目录持久化、审计日志 |

## 架构

```mermaid
flowchart LR
  UI["内嵌 SPA<br/>Dashboard / 项目 / 任务 / 资产 / 漏洞 / 报告 / 靶场"] --> API["Go net/http API<br/>Session / RBAC / SSE"]
  API --> ENG["任务引擎<br/>阶段编排 / 并发槽位 / 取消"]
  ENG --> SCAN["侦察与检测<br/>端口 / HTTP / 路径 / 插件"]
  ENG --> AI["AI Agent<br/>工具调用 / 范围约束"]
  ENG --> REP["报告生成"]
  SCAN --> DB[("SQLite<br/>项目 / 任务 / 资产 / 漏洞 / 日志")]
  AI --> DB
  REP --> DB
  LAB["靶场管理器<br/>Docker Compose / VM 导入"] --> ENG
  API --> LAB
```

**任务阶段**：`scope → subdomain → ports → http → crawl → paths → checks → nuclei → ai → report`。任何阶段失败或停止都会安全落库，服务重启后遗留任务标记为中断。

## 快速开始

### 方式一：Linux 二进制（推荐）

```bash
# 构建（开发机需 Go 1.27+）
make linux
# 或：CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/anqiong-linux-amd64 ./cmd/anqiong

# 上传后
chmod +x anqiong-linux-amd64
./anqiong-linux-amd64 -addr 0.0.0.0:8787 -data ./data
```

首次启动会打印初始化令牌：

```text
首次启动，请使用以下初始化令牌创建管理员账号：
<setup-token>
```

也可以从 `data/setup-token` 读取。打开 `http://服务器IP:8787`，输入令牌、创建管理员。

### 方式二：Docker

```bash
docker compose up -d --build
docker compose logs anqiong | tail -n 40     # 查看初始化令牌
docker compose exec anqiong cat /app/data/setup-token
```

默认只发布到 `127.0.0.1:8787`，请通过 Nginx/Caddy 反向代理暴露；如确需监听公网，修改 `docker-compose.yml` 的端口映射并务必配置 HTTPS。

### 方式三：源码开发

```bash
go mod tidy
go test ./...
go run ./cmd/anqiong -addr 127.0.0.1:8787 -data ./data
```

Windows 开发：

```powershell
go build -o bin\anqiong.exe .\cmd\anqiong
.\bin\anqiong.exe -addr 127.0.0.1:8787 -data data
```

## 使用流程

1. **新建项目**：填写客户/单位、授权目标（IP / CIDR / 域名 / URL）、授权依据，勾选书面授权确认。
2. **新建任务**：选择侦察 / 全量 / AI 自主模式；设置端口策略、路径探测、Nuclei、AI 研判与检测项。
3. **实时作战**：任务详情页查看阶段进度与实时日志；停止、复测、重新研判。
4. **漏洞复核**：漏洞中心按级别/状态过滤，打开证据抽屉，标记「已确认 / 已修复 / 已忽略」。
5. **报告归档**：任务完成后自动生成 Markdown 报告，可预览、下载；项目与全局报告中心统一管理。
6. **攻击面图谱**：项目详情 → 攻击面图谱，查看资产与漏洞的关联，点击漏洞节点直接打开证据。

### 模式说明

| 模式 | 行为 |
| --- | --- |
| 侦察 `recon` | 端口、HTTP 指纹、路径发现；不跑主动弱口令检查 |
| 全量 `full` | 侦察 + 全部内置检查（含弱口令，低次数尝试） |
| AI 自主 `ai` | 全量 + 智能体研判，输出攻击链与下一步建议 |

### AI 模型配置

「模型与设置 → 模型端点」添加 OpenAI 兼容端点：

| 服务 | Base URL 示例 | 模型示例 |
| --- | --- | --- |
| 智谱 GLM | `https://open.bigmodel.cn/api/paas/v4` | `glm-5.3-flash` |
| DeepSeek | `https://api.deepseek.com/v1` | `deepseek-chat` |
| 通义千问 | `https://dashscope.aliyuncs.com/compatible-mode/v1` | `qwen-plus` |
| OpenAI | `https://api.openai.com/v1` | `gpt-4o-mini` |
| Ollama | `http://127.0.0.1:11434/v1` | `qwen2.5:14b` |

API Key 使用 AES-GCM 加密存储，接口永不回显。智能体只拥有受控工具，所有 URL 与主机操作都经过项目范围校验。

> 推理模型（如 `glm-5.3-flash`）会先用隐藏 `reasoning_content` 消耗输出预算。平台已针对此类模型做自动预算重试（Planner 从 4096 起，耗尽时翻倍重试），无需手动调参。

#### 本地 Ollama（无需外部 Key）

没有云端 Key 时，可以在平台同机运行 Ollama：

```powershell
# Windows：将官方 ollama-windows-amd64.zip 解压到 C:\tools\ollama
powershell -ExecutionPolicy Bypass -File .\scripts\start-ollama.ps1
```

```bash
# Linux
curl -fsSL https://ollama.com/install.sh | sh
ollama pull qwen2.5:3b
```

平台添加端点：`http://127.0.0.1:11434/v1`，模型 `qwen2.5:3b`，API Key 留空。3B 模型在纯 CPU 上即可运行，适合离线靶场研判；有 GPU 或更强机器可切换 `qwen2.5:7b` 等模型。Windows 脚本会注册计划任务 `Anqiong-Ollama`，登录后自动启动。

### API Token（CI/CD 集成）

管理员可在「设置」创建 scoped Bearer Token，供外部系统 / CI 流水线调用平台 API，无需 Cookie 会话：

```bash
# 创建（仅管理员；明文只返回一次）
curl -X POST http://127.0.0.1:8787/api/tokens \
  -H "Cookie: anqiong_session=<管理员会话>" \
  -H "Content-Type: application/json" \
  -d '{"name":"CI流水线","scope":"write","expires_at":"2027-01-01T00:00:00Z"}'
# 返回 {"token":"anq_xxxx...", "prefix":"anq_xxxx", ...}

# 用 Bearer 调用任意 API
curl -H "Authorization: Bearer anq_xxxx..." http://127.0.0.1:8787/api/projects
```

三种 scope：`read`（只读，写操作 403）、`write`（业务读写，推荐 CI 用）、`admin`（管理接口）。令牌哈希落库、明文不可恢复，支持过期与撤销，`last_used_at` 记录最近调用时间。

## 靶场

### 1. 内置 Mock 靶标（最快自测，无需 Docker）

```bash
go run ./cmd/mockrange -addr 127.0.0.1:18080
```

创建项目，目标填 `http://127.0.0.1:18080`，任务端口填 `18080`，即可命中 Git 泄露、.env、备份、Actuator、Swagger、GraphQL、CORS、Basic 弱口令、表单弱口令、敏感构建文件、前端 JS 密钥、反射 XSS、报错 SQLi、路径穿越等 **28 个资产、27 条漏洞**。这是验证整套链路的推荐方式。

### 2. Docker 竞赛网络

「靶场编排」页面提供两个场景：

- **Web 基础靶场**：DVWA `127.0.0.1:18080` + Juice Shop `127.0.0.1:13000`
- **DC 竞赛链靶场**：三层网络 `anqiong-dmz / anqiong-office / anqiong-core`
  - DMZ Web（DVWA）`127.0.0.1:18081`
  - SSH 跳板 `admin/admin123`，`127.0.0.1:12222`
  - MySQL `root/root`，`127.0.0.1:13306`，库内暗藏 flag
  - SMB 文件服务器 `admin/admin123`，`127.0.0.1:1445`

点击「启动」后，使用「导入项目」一键创建已授权靶场项目；也可手动执行：

```bash
docker compose -f data/lab/dc-chain/compose.yaml up -d
```

> 平台以自身的网络视角扫描目标。若平台运行在容器内，`127.0.0.1` 指向平台容器自身，请改用宿主机 IP 或在宿主机运行平台二进制。

### 3. DC-1..DC-9 VMware 靶场

仓库提供 `scripts/import-dc-range.ps1`：

```powershell
# 查看可用的 vmx / ova
.\scripts\import-dc-range.ps1 -Action list
# 解压 zip（若尚未解压）
.\scripts\import-dc-range.ps1 -Action prepare
# 启动全部已有 vmx（无 GUI）
.\scripts\import-dc-range.ps1 -Action start
# 查看运行状态
.\scripts\import-dc-range.ps1 -Action status
# 从 VMware DHCP 租约中发现 IP（用于导入项目）
.\scripts\import-dc-range.ps1 -Action discover
```

建议将虚拟机网卡设置为 **仅主机（Host-only，VMnet1）**，平台运行在宿主机上即可按发现的 IP 建立授权项目。OVA 需要先通过 VMware Workstation 导入，脚本会提示。

## 安全设计

- **授权闸门**：项目必须勾选书面授权并填写依据；未授权项目无法创建任务。
- **范围校验**：启动前、重定向时、AI 工具调用时均校验目标；拦截 `169.254.0.0/16`、组播、未指定地址等。
- **最小能力**：AI 不暴露 shell / 任意命令执行；HTTP 工具仅允许 GET/HEAD/OPTIONS/POST，POST 限制 8KB。
- **密钥保护**：模型 API Key 使用 AES-GCM 加密落库，密钥文件 `data/secret.key` 权限 0600。
- **会话与登录**：bcrypt、HttpOnly + SameSite Cookie、登录限速、初始化令牌、同源校验、CSP。
- **证据脱敏**：配置类证据中的密钥/密码默认脱敏，`.env` 仅保留键名；弱口令验证会保留必要凭据作为复现证据，报告应按保密要求管理。
- **审计**：登录、项目、任务、配置、靶场操作全量审计。
- **反向代理支持**：`ANQIONG_TRUSTED_PROXIES` 启用可信代理后从 `X-Forwarded-For` 还原真实客户端 IP。

## 目录结构

```text
cmd/anqiong            平台入口
cmd/mockrange          内置 Mock 漏洞靶标（自测）
internal/api           HTTP API、SSE、认证、路由
internal/engine        任务引擎、阶段编排、报告生成
internal/scan          范围校验、端口、HTTP、路径、检查插件、Nuclei
internal/ai            OpenAI 兼容客户端、Agent 工具循环
internal/lab           Docker 靶场编排与场景定义
internal/store         SQLite 存储层
internal/web/dist      内嵌前端（原生 JS/CSS，无构建依赖）
deploy/                systemd 单元
docs/                  部署、靶场与截图
scripts/               靶场导入、UI 验证、AI 闭环测试、演示数据
```

## 测试与验证

```bash
go test ./...                 # 范围校验 / 端口解析 / 存储 / 报告
go vet ./...
```

本机已完成的端到端验证：

- Mock 靶标全量扫描：28 资产、27 漏洞（项目累计 30），AI 在任务流水线内完成并生成含结论报告；
- AI 工具闭环：本地 Qwen2.5 3B（Ollama）实跑研判，结论自动同步进报告；
- 安全边界：未登录 401、跨站登录 403、云元数据地址与越界目标 400；
- 账号安全：修改密码成功、错误旧密码拒绝、其他会话失效、旧密码登录失败；
- 无头 Chrome UI 巡检：登录、总览、项目、任务、实时日志、漏洞抽屉、报告、靶场、设置、审计与移动端布局全部渲染无异常。

辅助脚本：

```bash
node scripts/ui-check.mjs            # 需要 Chrome，输出截图到 scratchshots/
node scripts/seed-demo.mjs           # 生成中文演示项目并执行扫描
node scripts/seed-final.mjs          # 全链 + AI 流水线正式演示任务
node scripts/test-ai.mjs <task-id>   # Mock 模型端点验证 Agent 工具调用
node scripts/configure-ollama.mjs   # 配置本地 Ollama 并实跑 AI 研判
node scripts/test-security.mjs       # 授权边界与跨站防护回归
node scripts/test-password.mjs       # 密码修改与会话失效回归
```

## 部署

详见 [docs/DEPLOY.md](docs/DEPLOY.md)。核心要点：

- 默认仅监听 `127.0.0.1:8787`，生产环境用 Nginx/Caddy 做 TLS 终止；
- SSE 长连接必须关闭代理缓冲（`proxy_buffering off`）；
- 数据全在 `data/`（SQLite、报告、靶场编排、密钥），备份该目录即可；
- systemd 单元已提供：`deploy/anqiong.service`。

## 路线图

- 多用户与项目级 RBAC、团队协作与审批流
- 资产分组、变更对比与持续监控
- 更多内置 PoC 与 Nuclei 模板订阅
- 分布式 Worker / 代理池 / 隧道出口
- PDF / DOCX 报告与自定义模板
- 通知渠道（钉钉 / 飞书 / 企业微信 / Webhook）

## 免责声明

本平台仅用于**已获得书面授权的安全测试**、自有靶场与教学研究。禁止用于任何未经授权的扫描、入侵、数据窃取或破坏行为。使用者应遵守所在国家/地区法律法规及目标平台的测试规则，全部后果由使用者自行承担。

