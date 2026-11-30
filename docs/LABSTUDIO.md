# 赛题工坊（Lab Studio）

用平台 AI/规则生成可运行的渗透赛靶场，支持 **Web 靶场、服务靶场、组网靶场**，启动后用平台扫描引擎验收，形成「生成→打→改进」闭环。

## 三种靶场类型

| 类型 | 说明 | 示例 |
|---|---|---|
| 🌐 Web 靶场 | 多端口 Web 应用，含弱口令/SQLi/穿越/XSS 等 | DMZ-Web + Admin |
| 🔧 服务靶场 | 单一漏洞服务（Redis/ES/Docker/MySQL/SSH/FTP） | Redis 6379 未授权 |
| 🖥️ 组网靶场 | 多主机多服务网络拓扑（DMZ→内网→核心区） | 完整网络 6 主机 |

## 网络拓扑预设

| 预设 | 主机数 | 包含服务 |
|---|---|---|
| simple_dmz | 3 | DMZ-Web + Redis + Docker |
| full_network | 7 | DMZ-Web + DMZ-Admin + Redis + ES + MySQL + Docker + FTP |
| services_only | 6 | Redis + ES + Docker + MySQL + SSH + FTP |

## 服务模拟器

| 服务 | 端口 | 协议 | 实现方式 |
|---|---|---|---|
| Redis | 6379+ | RESP | TCP 服务器，支持 PING/INFO/GET/KEYS/CONFIG |
| Elasticsearch | 9200+ | HTTP | JSON API，含 cluster_name 和 tagline |
| Docker API | 2375+ | HTTP | /version /containers/json /info |
| MySQL | 3306+ | TCP | 握手包 + 认证响应 |
| SSH | 22+ | TCP | SSH-2.0 banner |
| FTP | 21+ | TCP | 匿名登录，返回 flag |

## 验证结果（最终）

| 靶场 | 直接测试 | 平台扫描覆盖 | 漏检 | 假阳性 |
|---|---|---|---|---|
| Web 全链（9 项漏洞） | **9/9 = 100%** | **8/8 = 100%** | 0 | 0 |
| 组网（Web+Redis+Docker） | **3/3 = 100%** | **3/3 = 100%** | 0 | 0 |
| 服务（Redis/ES/Docker/MySQL/SSH/FTP） | **6/6 协议可达** | 平台支持项 100% | 0（平台未内置 Redis/MySQL/FTP 检查项） | 0 |

### Web 靶场平台扫描详情

| 检查项 | 状态 |
|---|---|
| weak_form_login | ✅ |
| sqli_error | ✅ |
| path_traversal | ✅ |
| git_exposure | ✅ |
| env_exposure | ✅ |
| reflected_xss | ✅ |
| security_headers | ✅ |
| admin_panel | ✅ |

## 代码审计与修复

| # | 缺陷 | 修复 |
|---|---|---|
| L1 | FTP/SSH/MySQL 验证在 connect 时提前 resolve，拿不到 banner | 改为等待 data 或超时 |
| L2 | Docker 验证请求 `/` 而非 `/version` | 改用 `/version` + `/containers/json` |
| L3 | 组网 Web 主机无验证分支 | 增加 HTTP/弱口令/SQLi/穿越检查 |
| L4 | 生成的 api/admin 服务对任意路径返回 200，制造 backup/admin_panel 假阳性 | 未知路径统一 404 |
| L5 | MySQL 握手包字节结构错误 | 按协议重写 payload + 4 字节头 |
| L6 | 组网 Web 主机 flag id 与生成器期待不一致 | 按模块生成 flag_1..flag_6 |
| L7 | 不检查端口占用与启动结果 | 启动前 `portFree`，启动后 `verifyPorts`，失败即回滚 |
| L8 | running 仅在内存，侧车重启后子进程成孤儿 | `.running.json` 持久化 + 启动时按 PID 收养 |
| L9 | lab id 可路径穿越 | 正则白名单 + `labDir()` 解析 |
| L10 | UI 直接拼 HTML，存在存储型 XSS | `escHtml` 全字段转义 |
| L11 | 验证同步长连接导致代理 502，无异常兜底 | 改为异步 job + 轮询；`uncaughtException` / `unhandledRejection` 日志 |
| L12 | 组网靶场没有平台扫描 | 新增平台任务 + 覆盖率对比 |
| L13 | sqli 与 xss 同时开启时 xss 分支不可达 | 调整分支顺序 |
| L14 | 端口探测断开会触发模拟器 EPIPE 崩溃 | 所有 TCP 模拟器加 `socket.on('error')` |
| L15 | 平台 `weak_form_login` 固定 POST 首页，不解析 form action | 生成器首页同时接受 POST 登录，兼容平台检查 |

## 自动化回归

```bash
node lab-studio/selftest.mjs          # 全量：71 项
ONLY=services node lab-studio/selftest.mjs
ONLY=web node lab-studio/selftest.mjs
ONLY=network node lab-studio/selftest.mjs
```

覆盖：生成、模块解析、flag 生成、端口监听、弱口令、SQLi、穿越、XSS、Git/.env、
未知路径 404（假阳性回归）、平台任务验收、停止后端口释放、6 种协议模拟器、
路径穿越 id、非法 JSON、缺失 lab/job。

最终结果：**71 PASS / 0 FAIL**。

## 安全边界

- 服务只监听 `127.0.0.1`
- 所有 `/api/*` 请求必须携带平台的 `anqiong_session` Cookie；否则 401
- 自测通过 `LAB_STUDIO_TEST=1` 显式绕过，生产启动不设置
- lab id 只允许 `[A-Za-z0-9_]`，防止路径穿越
- 生成器输出中的名称/flag 统一做 JS 字符串与 HTML 转义

## 流程

```
自然语言描述 → parsePrompt → 模块选择 → 生成 server.js → 启动 3 端口
→ 直接测试（弱口令/SQLi/穿越/flag可达） → 平台扫描验收 → 覆盖率报告 → 迭代
```

## 平台检查器修复（源码 + 编译）

`internal/scan/checks_web.go` 的 `checkWeakFormLogin` 原先固定 POST 到首页，不解析 `<form action>`。
已补上 `formActionRe` 与相对地址解析，登录请求会发到真实 action。

编译已打通：

- 使用 Microsoft 签名的 Go 1.27.4（`C:\tools\msgolang`，Authenticode 状态 `Valid`）
- `go vet ./...` 通过
- 产物：`dist/anqiong-2.2.2.exe`
- 构建脚本：`scripts/build-msgo.ps1`

运行层：已部署到隔离 Alpine VM，2.2.2 后端可通过
`http://127.0.0.1:18787` 访问，前端 8788 已切换。

- Windows 原生 exe 仍被 Smart App Control 拦截（未关闭、未修改信任库）
- Linux 版后端在 VM 内运行，4 GB 数据盘持久化数据库与二进制
- 一键恢复：`powershell -File vm/start-runtime.ps1`
- 详细拓扑、验证与回滚见 `docs/VM-RUNTIME.md`

Lab Studio 与 VM 2.2.2 已打通：

- `LAB_STUDIO_BASE` / `LAB_STUDIO_AUTH_BASE` 指向 18787
- 靶场绑定 `192.168.112.1`（VMnet8），平台扫描从 VM 访问该地址
- 防火墙 19000-21999 仅放行 `192.168.112.0/24`
- 实测生成→启动→验收：direct **5/5**，platform **100%**，`weak_form_login` 命中
- 启动脚本：`scripts/start-lab-studio.cmd`

启动环境变量：

```
LAB_STUDIO_BASE=http://127.0.0.1:18787
LAB_STUDIO_AUTH_BASE=http://127.0.0.1:18787
LAB_BIND=192.168.112.1
LAB_DIRECT_HOST=192.168.112.1
LAB_PLATFORM_HOST=192.168.112.1
```

## 使用

1. 页面：`http://127.0.0.1:8788/#/labstudio`
2. 输入自然语言（如"做一个包含弱口令和SQL注入的渗透赛"）
3. 或点预设（Web 基础 / Web 全链 / 基础设施 / 混合）
4. 点「生成」→ 自动生成 `server.js` 和 `spec.json`
5. 点「启动」→ 3 个端口监听 127.0.0.1
6. 点「验收」→ 直接测试 + 平台扫描

## 预设

| 预设 | 模块 |
|---|---|
| web_basic | weak_auth, git, env, backup, admin_panel, headers, cookies |
| web_full | weak_auth, sqli, traversal, xss, open_redirect, cors, headers, admin_panel |
| infra | basic_auth, git, env, api_docs, graphql, admin_panel |
| mixed | 全部 16 个模块 |

## 验收指标

| 层 | 说明 |
|---|---|
| direct_coverage | 直接测试通过率（靶场可用性） |
| platform_coverage | 平台扫描引擎检出预期漏洞的比例 |
| hit | 预期漏洞中平台检出的 |
| miss | 预期漏洞中平台漏检的 |
| extra | 平台检出的非预期发现 |

## API

- `GET  /api/labs` — 列表
- `POST /api/generate` — 生成
- `POST /api/labs/{id}/start` — 启动
- `POST /api/labs/{id}/stop` — 停止
- `POST /api/labs/{id}/validate` — 验收
- `DELETE /api/labs/{id}` — 删除

## 已修复的 Bug

1. `parsePrompt` 中文关键词匹配失败（`includes('弱口令')` 改用 `String.includes`）
2. SQL 注入 UNION SELECT 被 SQL 错误分支吞掉（调整 if/else 顺序）
3. 爬虫无法发现 /search、/download（首页加导航 footer）
