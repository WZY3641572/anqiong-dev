# 黯穹使用手册（2.2.2）

## 1. 产品介绍

**黯穹 ANQIONG** 是一个面向**已授权安全测试**的全链作战平台。它把资产侦察、指纹识别、漏洞验证、证据留存、AI 研判、报告归档和任务自愈收敛到同一个工作台。

它不是“扫描器拼盘”，也不是某场比赛的答案库。产品关注的是：面对一个**从未见过的黑盒目标**，如何稳定地建立攻击面、做最小验证、保留证据，并在任务中断后继续推进。

### 适合谁

- 企业安全团队：授权范围内的资产盘点、漏洞验证与报告
- 红队/攻防演练：多阶段侦察、证据链和复测
- 渗透赛/靶场训练：用自建靶场检验平台能力
- 平台开发者：学习可解释的扫描、指纹、证据与 AI 工具链

### 不适合什么

- 未授权扫描、入侵或数据窃取
- 把公开 WP/答案写死进产品
- 无边界、无限重试的自动化攻击
- 用“页面能打开”冒充“目标已被验证”

## 2. 核心概念

| 概念 | 含义 |
| --- | --- |
| 项目 `Project` | 一次授权测试的边界：客户、目标、授权依据、确认状态 |
| 任务 `Task` | 在项目范围内执行的一次侦察/检测/AI 流程 |
| 资产 `Asset` | 主机、端口、URL、路径、端点、指纹等可观测对象 |
| 漏洞 `Finding` | 经检查器产生的可复核问题，带证据、请求/响应与修复建议 |
| 通道 `Channel` | Direct / Proxy / Browser-only；平台是否可直接到达目标 |
| 自主级别 | Observe / Assisted / Auto；黑盒场景默认 Assisted |
| 证据链 | 请求、响应、命令输出、截图、时间线与结论 |

## 3. 安装与启动

### Windows

```powershell
cd windows
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

或手动运行：

```powershell
.\anqiong.exe -addr 127.0.0.1:8787 -data .\data
```

### Linux

```bash
cd linux
sudo bash install.sh
sudo cat /var/lib/anqiong/setup-token
```

### Docker

```bash
cd docker
bash install.sh
docker compose exec anqiong cat /data/setup-token
```

默认只监听 `127.0.0.1:8787`。需要远程访问时，用 Nginx/Caddy 反向代理并配置 HTTPS，不要直接把明文端口暴露到公网。

### 首次初始化

1. 打开 `http://127.0.0.1:8787`
2. 从启动日志或 `data/setup-token` 读取初始化令牌
3. 创建管理员账号（密码至少 8 位）
4. 初始化完成后，令牌不再有效

## 4. 快速开始（5 分钟）

1. **新建项目**：填写授权目标（IP/CIDR/域名/URL）和授权依据，勾选书面授权。
2. **新建任务**：选择侦察/全量/AI，端口策略先选常用端口。
3. **看资产**：任务详情 → 资产，查看主机、端口、URL、标题、指纹。
4. **看漏洞**：漏洞中心打开证据抽屉，确认请求/响应与复现条件。
5. **生成报告**：任务完成自动归档 Markdown 报告，下载或复核。
6. **复测**：修复后使用「复测」重新执行，关闭已修复问题。

## 5. 项目与授权

- 目标必须落在项目的授权目标内。
- 未勾选书面授权的项目不能创建任务。
- 任务启动、HTTP 重定向、AI 工具调用都会做范围校验。
- 云元数据地址、组播、未指定地址等会被拒绝。
- 发现的新子域/资产仍需通过范围校验才会进入扫描。

## 6. 任务模式与选项

| 模式 | 行为 |
| --- | --- |
| `recon` | 端口、HTTP 指纹、路径发现；不主动验证弱口令/XSS/SQLi |
| `full` | 侦察 + 全部内置检查（低次数弱口令尝试） |
| `ai` | 全量 + AI 智能体研判与攻击链建议 |

常用选项：

- 端口：常用端口 / 全端口 / 自定义 / Web 常用
- Web 识别：HTTP、标题、TLS、指纹
- 路径探测：敏感路径、备份、配置泄露
- 爬虫 / JS 分析：端点与前端密钥
- 子域枚举：字典枚举
- **被动子域源**：crt.sh / HackerTarget / OTX，默认关闭
- 主动验证：弱口令、XSS、SQLi、路径穿越
- Nuclei：需要本机安装 nuclei
- AI 研判：需要配置模型端点

> 被动子域会把目标域名发送给第三方数据源，因此必须显式开启。发现的主机仍做授权范围校验。

## 7. 资产扫描与指纹

黯穹的资产链包括：

1. TCP 端口扫描与 Banner
2. HTTP/HTTPS 探测、标题、TLS
3. 数据驱动指纹（`internal/scan/fingerprints.json`）
4. favicon MMH3
5. 路径、爬虫、JS 端点
6. 可选被动子域

指纹结果会写入：

- `Asset.Tech`：例如 `Nginx 1.25.3`、`PHP 8.2.1`
- `Asset.Meta.tech_details`：名称、版本、厂商、产品、CPE、置信度
- `Asset.Meta.favicon_hash`：favicon MMH3

新增指纹只需要编辑 JSON，不需要改 Go 代码。字段说明见 `docs/SCAN.md`。

## 8. 证据、漏洞与报告

- 检查器命中后生成 `Finding`，包含 URL、证据、请求/响应、修复建议、下一步建议。
- 漏洞状态：待复核 / 已确认 / 已修复 / 已忽略。
- 报告为 Markdown，包含授权范围、执行摘要、资产清单、漏洞总览、漏洞详情、攻击链研判。
- 自动结论必须人工复核；没有证据的“成功”不算成功。

## 9. 赛题工坊（Lab Studio）

用于生成可运行的 Web / 服务 / 组网靶场，并用平台自己的扫描引擎验收。

流程：

1. 自然语言或预设选择模块
2. 生成 `spec.json`、服务代码
3. 启动靶场
4. 直接测试 + 平台扫描
5. 对比 `expected / hit / miss / extra / platform_coverage`
6. 根据漏检和假阳性迭代规则/生成器

默认靶场只绑定 `127.0.0.1`；跨机验收时配置 `LAB_BIND`、`LAB_DIRECT_HOST`、`LAB_PLATFORM_HOST`。详见 `docs/LABSTUDIO.md`。

## 10. 远程控制台

远程控制台用于 Guacamole / VNC / RDP Web 等单向通道：

- 输入完整会话 URL（含 token 和 `#/client/...` 片段）
- 平台启动本地无头 Chrome/Edge
- 截图、点击、键盘动作、证据截图都留在平台侧

### 新会话与诊断

- 页面顶部有「连接」「新会话」「诊断」「断开」。
- **新会话**会清空输入并彻底结束旧 Chrome 进程树；旧地址不会继续占用调试端口。
- **诊断**显示当前页面 `href/title/ready` 与目标 HTTP 状态。
- 每次连接使用独立调试端口，不会复用旧会话。

### 常见问题

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| 打开后还是旧页面 | 旧 Chrome 会话未结束 | 点「新会话」，再填写新 URL |
| 页面空白/登录页 | 目标需要登录、token 过期或会话不可达 | 用「诊断」看 target 状态；重新复制完整映射 URL |
| 找不到 Chrome | 本机未安装 Chrome/Edge | 安装浏览器，或设置 `CHROME` 环境变量 |
| 键盘无效 | Guacamole VNC 禁用键盘 | 鼠标可用；改用 RDP 或让管理员解除禁用 |
| 截图尺寸不符 | 远程桌面缩放 | 使用原始 1400×900 或点击映射坐标 |

详细说明见 `docs/REMOTE.md`。

## 11. 任务守护

Supervisor 自动巡检：

- `failed`
- “服务重启/任务中断”
- `running` 超过 `stall_ms`
- `queued` 超时

自动 `stop + restart`，创建「复测」任务；最多重试 3 次，之后标记 `blocked`，避免无限循环。

配置：`data/supervisor.json`。

## 12. AI 模型

支持任意 OpenAI 兼容端点：

- DeepSeek / 通义千问 / OpenAI / Ollama
- API Key 使用 AES-GCM 加密存储，接口不回显
- AI 只拥有受控工具，不提供任意 shell
- 所有 URL/主机操作仍经过范围校验

## 13. 安全与合规

- 仅用于已获得书面授权的目标、自有靶场和教学研究
- 默认只监听回环地址
- 公网部署必须使用 TLS 反向代理
- 不要把 `data/`、`secret.key`、`setup-token`、数据库或真实报告提交到版本库
- 不要提交真实赛事数据、flag、客户信息、凭据或本地绝对路径

## 14. 故障排查

### 任务没有结果

1. 看任务日志和阶段进度
2. 检查目标是否在授权范围内
3. 检查通道：Direct/Proxy/Browser-only
4. 检查端口/超时/强度是否过低
5. 用单个 URL、单端口做最小任务验证

### 扫描器漏检

1. 用直接请求确认目标是否真实存在漏洞
2. 检查路径、方法、参数、Cookie、认证态
3. 检查检查器是否支持该场景
4. 用 Lab Studio 构造同类靶场回归

### 服务启动失败

- 检查端口占用
- 检查 `data/` 权限
- 检查 `setup-token` 是否被读取
- 查看启动日志与 health 接口

## 15. API 摘要

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| POST | `/api/setup` | 首次初始化 |
| POST | `/api/login` | 登录 |
| GET | `/api/me` | 当前用户 |
| GET/POST | `/api/projects` | 项目 |
| GET/POST | `/api/projects/{id}/tasks` | 任务 |
| GET | `/api/tasks/{id}/assets` | 任务资产 |
| GET | `/api/tasks/{id}/findings` | 任务漏洞 |
| GET | `/api/tasks/{id}/report` | 报告 |
| GET | `/api/health` | 健康检查 |

完整路由以实际服务为准。

## 16. 目录结构

```text
cmd/anqiong             平台入口
internal/api            HTTP API、认证、SSE
internal/engine         任务引擎、报告
internal/scan           端口、HTTP、指纹、检查器
internal/ai             AI 客户端与工具
internal/store          SQLite
internal/web/dist       内嵌前端
lab-studio/             赛题工坊（可选）
supervisor/             任务守护（可选）
remote-console/         远程控制台（可选）
docs/                   部署/手册/扫描说明
```

## 17. 版本

- 当前文档：2.2.2
- 资产指纹、favicon、被动子域、远程会话修复：2.2.2
