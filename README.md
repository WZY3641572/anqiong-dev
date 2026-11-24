# 黯穹 ANQIONG

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white)](docker-compose.yml)
[![License](https://img.shields.io/badge/License-see%20LICENSE-lightgrey)](LICENSE)
[![Security](https://img.shields.io/badge/Security-authorized%20testing-red)](SECURITY.md)

> 全链渗透作战平台 · Go 单体后端 + 内嵌 Web 控制台 · 通用黑盒方法论 · 证据链优先

**Status:** 2.3.0 · 开发版源码仓库。二进制发布包见配套 release 仓库。

## 产品介绍

黯穹是一个面向**已授权安全测试**的全链作战平台：把资产侦察、指纹识别、漏洞验证、证据留存、AI 研判、报告归档和任务自愈放进同一个工作台。

它解决的问题不是“再写一个扫描器”，而是：

- 资产看不清：端口、服务、Web、指纹、路径、端点分散
- 工具链割裂：扫描、验证、截图、报告各一套
- 证据留不住：请求/响应、命令输出、时间线无法回放
- 任务易中断：服务重启、卡死、排队超时后无人接管
- AI 只会聊天：无法在授权范围内调用扫描能力并沉淀结论

**适用**：企业授权测评、红队演练、渗透赛/靶场训练、自建靶场验收。  
**不适用**：未授权扫描、自动攻击互联网、固定题目答案库。

### 2.3.0 新增

- **攻击面覆盖度**：项目图谱增加“有发现 / 未发现 / 覆盖率”，可按任务过滤，灰显未产生发现的资产。
- **证据完整性**：漏洞写入时生成 SHA-256 证据哈希，详情页可一键校验，报告同步引用。
- **安全意识演练**：授权项目内的收件人、模板、专属链接、点击/上报统计、CSV 与部门报告。落地页不采集密码，不自动发信。

> 完整安装、界面导航、任务、资产扫描、赛题工坊、远程控制台、故障排查见 **[docs/USER-GUIDE.md](docs/USER-GUIDE.md)**。  
> 意识演练边界与流程见 **[docs/AWARENESS.md](docs/AWARENESS.md)**。

## 典型工作流

```text
新建项目/授权范围
  → 资产发现（端口/HTTP/指纹/favicon/子域）
  → 路径与爬虫
  → 漏洞验证（最小请求 + 证据）
  → 人工复核 / AI 研判
  → Markdown 报告
  → 修复后复测
```

## 界面导航

| 页面 | 用途 |
| --- | --- |
| 作战中枢 | 任务、资产、漏洞、通道、经验库总览 |
| 项目空间 | 项目授权、目标、任务 |
| 资产 / 漏洞 / 报告 | 资产清单、证据复核、报告归档 |
| 作战手册 / 案例库 | 通用方法论与自有案例元数据 |
| 考场工坊 | 生成 Web/服务/组网靶场并用平台验收 |
| 远程控制台 | Guacamole/VNC/RDP Web 单向通道 |
| 任务守护 | 中断/卡死任务自动拉起 |
| 模型与设置 | AI 端点、检查项、审计 |

黯穹面向**已授权的安全测试**：资产侦察、漏洞检测、AI 研判、证据留存与报告归档收敛到一个可部署、可审计、可扩展的工作流。

> **仅限**自有环境、隔离靶场、已签署授权书或比赛/攻防演练明确授权的目标。使用者对全部操作承担法律责任。

## 为什么是黯穹

- **零外部依赖部署**：单二进制、内嵌前端、SQLite（纯 Go 驱动）；也提供 Docker / systemd。
- **授权边界是硬约束**：任务启动前校验目标必须落在项目授权范围内；重定向、DNS 解析、AI 工具调用同样受范围校验；云元数据地址永久封禁。
- **真实可用的检测链**：TCP 端口扫描 / 服务指纹 / HTTP 指纹与 TLS / 敏感路径 / Web 爬虫与 JS 密钥提取 / 子域枚举 / 内置检查 / 可选 Nuclei。
- **AI 不是聊天框**：OpenAI 兼容的函数调用智能体，通过受控工具读取资产、补充探测、记录漏洞并输出攻击链结论，不提供任意命令执行。
- **实时作战视图**：SSE 推送阶段进度、扫描日志、漏洞与报告事件。
- **工程化底座**：bcrypt、会话、登录限速、CSP、AES-GCM 加密模型密钥、审计日志、单元测试。

## 核心能力

| 模块 | 能力 |
| --- | --- |
| 项目与授权 | 项目级授权依据、目标清单、授权确认；所有任务强制范围校验 |
| 资产侦察 | TCP connect 端口扫描、Banner、服务识别、HTTP 探测、标题、TLS、技术指纹；数据驱动指纹规则含版本/CPE/置信度、favicon MMH3、可选被动子域多源（crt.sh / HackerTarget / OTX），见 `docs/SCAN.md` |
| 路径发现 | 90+ 敏感路径（.git、.env、备份包、Actuator、Swagger、Druid、phpinfo 等） |
| 爬虫与前端分析 | 同源爬虫、JS 端点提取、硬编码密钥/Token 识别 |
| 子域枚举 | 常见子域字典，自动校验授权范围 |
| 漏洞检测 | 源码/配置/备份泄露、目录浏览、Actuator、Swagger、Druid、pprof、Docker API、Elasticsearch、CORS、安全响应头、Cookie 属性、GraphQL、Basic/表单弱口令、管理入口、TLS、反射 XSS、报错 SQLi、路径穿越、开放重定向、WAF 识别 |
| 外部模板 | Nuclei JSONL 适配器（安装后可选启用） |
| AI 智能体 | OpenAI 兼容接口；受控工具：资产/漏洞查询、HTTP 请求、端口/路径扫描、内置检查、记录漏洞、提交结论 |
| 实时协同 | SSE 日志、进度、漏洞、报告事件；任务停止 / 复测 / 重新研判 |
| 作战手册 | 通用黑盒方法论：侦察 → 验证 → 立足 → 提权 → 横向 → 证据 |
| 通道模型 | Direct / Proxy / Browser-only；单向通道下不自动下发扫描 |
| 远程控制台 | 无头浏览器驱动 Guacamole / VNC / RDP Web（可选） |
| 任务守护 | 中断/卡死/排队超时自动 stop + restart，限制重试次数（可选） |
| 赛题工坊 | 自然语言/预设生成 Web、服务、组网靶场，直接验证 + 平台扫描验收（可选） |
| 案例库 | 数据驱动 `cases.json`，**默认空**；按 `docs/CASES.md` 导入自己的复盘元数据 |
| 报告 | Markdown 报告自动归档与下载，含授权范围、资产表、漏洞详情、证据、攻击链 |

## 架构

```mermaid
flowchart LR
  UI["内嵌 SPA"] --> API["Go net/http API<br/>Session / RBAC / SSE"]
  API --> ENG["任务引擎"]
  ENG --> SCAN["侦察与检测"]
  ENG --> AI["AI Agent / 范围约束"]
  ENG --> REP["报告"]
  SCAN --> DB[("SQLite")]
  AI --> DB
  REP --> DB
  LAB["靶场管理器"] --> ENG
  API --> LAB
```

任务阶段：`scope → subdomain → ports → http → crawl → paths → checks → nuclei → ai → report`。

## 快速开始

### Linux 二进制

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/anqiong-linux-amd64 ./cmd/anqiong
chmod +x dist/anqiong-linux-amd64
./dist/anqiong-linux-amd64 -addr 0.0.0.0:8787 -data ./data
```

首次启动读取 `data/setup-token`，在浏览器创建管理员账号。

### Docker

```bash
docker compose up -d --build
docker compose exec anqiong cat /app/data/setup-token
```

默认只发布到 `127.0.0.1:8787`；公网部署请使用 Nginx/Caddy + HTTPS。

### 源码开发

```bash
go test ./...
go run ./cmd/anqiong -addr 127.0.0.1:8787 -data ./data
```

完整使用手册：[docs/USER-GUIDE.md](docs/USER-GUIDE.md)。  
资产指纹/被动子域说明：[docs/SCAN.md](docs/SCAN.md)。  
远程控制台说明：[docs/REMOTE.md](docs/REMOTE.md)。

Windows：

```powershell
go build -o bin\anqiong.exe .\cmd\anqiong
.\bin\anqiong.exe -addr 127.0.0.1:8787 -data data
```

可选扩展（需要 Node.js 20+）：

```powershell
# 首次使用，先复制并修改配置
Copy-Item data\supervisor.example.json data\supervisor.json
node lab-studio\server.mjs
node supervisor\server.mjs
node remote-console\server.mjs
```

## 使用流程

1. **新建项目**：填写授权目标、授权依据，勾选书面授权确认。
2. **新建任务**：侦察 / 全量 / AI 自主；设置端口策略、路径探测、Nuclei、AI 研判与检测项。
3. **实时作战**：查看阶段进度与日志；停止、复测、重新研判。
4. **漏洞复核**：打开证据抽屉，标记「已确认 / 已修复 / 已忽略」。
5. **报告归档**：任务完成后生成 Markdown 报告。
6. **攻击面图谱**：项目详情查看资产与漏洞关联。

## 模式

| 模式 | 行为 |
| --- | --- |
| 侦察 `recon` | 端口、HTTP 指纹、路径发现；不跑主动弱口令检查 |
| 全量 `full` | 侦察 + 全部内置检查（含弱口令，低次数尝试） |
| AI 自主 `ai` | 全量 + 智能体研判，输出攻击链与下一步建议 |

## AI 模型

支持任意 OpenAI 兼容端点，例如 DeepSeek、通义千问、OpenAI、Ollama。API Key 使用 AES-GCM 加密存储，接口永不回显。

本地 Ollama：`http://127.0.0.1:11434/v1`，模型 `qwen2.5:3b`，API Key 留空。

## 靶场

- **内置 Docker 靶场**：Web 基础（DVWA + Juice Shop）与三层竞赛链（DVWA / SSH / MySQL / SMB）。
- **外部 VMware 靶场**：将 OVA/VMDK 放入 `DC_RANGE_ROOT`（默认 `%USERPROFILE%\anqiong-dc-range`），运行 `scripts/import-dc-range.ps1`。
- **赛题工坊**：生成 Web / 服务 / 组网靶场，直接验证 + 平台扫描验收。

靶场数据目录为 `data/lab/`，请勿提交到版本库。

## 安全设计

- **授权闸门**：未授权项目无法创建任务。
- **范围校验**：启动、重定向、AI 工具调用均校验目标；拦截云元数据、组播、未指定地址。
- **最小能力**：AI 不暴露 shell / 任意命令执行。
- **密钥保护**：模型 Key AES-GCM 加密；`data/secret.key` 权限 0600。
- **会话安全**：bcrypt、HttpOnly + SameSite Cookie、登录限速、初始化令牌、同源校验、CSP。
- **审计**：登录、项目、任务、配置、靶场操作全量审计。

## 构建与测试

```bash
go vet ./...
go test ./...
```

跨平台构建：

```powershell
powershell -File scripts\build-release.ps1
```

Lab Studio 回归（需要本机已有运行中的平台）：

```bash
node lab-studio/selftest.mjs
```

## 目录

```text
cmd/anqiong            平台入口
internal/api           HTTP API、SSE、认证、路由
internal/engine        任务引擎、阶段编排、报告生成
internal/scan          范围校验、端口、HTTP、路径、检查插件
internal/ai            OpenAI 兼容客户端、Agent 工具循环
internal/lab           Docker 靶场编排与场景定义
internal/store         SQLite 存储层
internal/web/dist      内嵌前端
deploy/                systemd 单元
docs/                  部署、靶场、方法论
lab-studio/            赛题工坊（可选 Node 扩展）
supervisor/            任务守护（可选 Node 扩展）
remote-console/        远程控制台（可选 Node 扩展）
scripts/               构建与运维脚本
```

## 数据与隐私

本仓库**不包含**任何真实赛事数据、WP、flag、账号、客户信息、运行数据库或截图。首次启动会生成全新的 `data/` 与初始化令牌。

## 贡献

见 [CONTRIBUTING.md](CONTRIBUTING.md)。提交前请确保：

- 不包含真实赛事数据、flag、客户信息、凭据或本地绝对路径
- 新增案例只提交元数据，不提交受版权限制的 WP 原文
- `go vet ./...`、`go test ./...` 通过
- 涉及扫描行为的改动必须保留授权与范围校验

## 免责声明

本平台仅用于**已获得书面授权的安全测试**、自有靶场与教学研究。禁止用于任何未经授权的扫描、入侵、数据窃取或破坏行为。
