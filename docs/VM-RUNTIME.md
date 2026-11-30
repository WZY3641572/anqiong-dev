# VM 运行环境（Anqiong 2.4.0）

## 为什么用 VM

本机启用了 Smart App Control（策略 `VerifiedAndReputableDesktop`）。未签名 exe 会被
Application Control 拦截，包括：

- 直接运行 `dist/anqiong-2.4.0.exe`
- `go run` 产生的临时 exe
- 旧版 `bin/anqiong.exe` 的新进程

已用 **Microsoft 签名的 Go 1.27.4** 成功编译源码并生成：

| 文件 | 用途 | SHA256 |
|---|---|---|
| `dist/anqiong-2.4.0.exe` | Windows 构建（被 SAC 拦截，备用） | `8246d54913208fa1c3008234941792975d600b1e2c6e5f85ccf43a1799d397a9` |
| `dist/anqiong-2.4.0-linux-amd64` | Linux 构建（VM 内运行） | `d34e30dcb7f400e585c15c203decc4b7b15e1470d3b0058c73b3eed6bd1eae42` |

Windows exe 是**已编译完成**的，不是源码状态；只是执行需要可信签名或关闭 SAC。
本机未关闭 Smart App Control。

## 运行拓扑

```
浏览器
  └─ http://127.0.0.1:8788        Node 前端代理（静态 + API/SSE）
       └─ http://127.0.0.1:18787  Node 回环代理（只监听 127.0.0.1）
            └─ 192.168.112.128:8787  Alpine VM 内的 anqiong 2.4.0
```

旧版 2.1.0 仍在 `127.0.0.1:8787` 运行，作为回滚点，不被前端使用。

## VM 组成

- 虚拟化：VMware Workstation 17
- 系统：Alpine Linux 3.24 live（`alpine-virt` ISO）
- 内存：1 GB；2 vCPU
- 数据盘：4 GB VMDK，ext4，挂载到 `/data`
- 控制台：VM 串口 pipe `\\.\pipe\anqiong-serial`（无 VNC、无 Guacamole）
- 网络：VMnet8 NAT；VM IP `192.168.112.128`
- 数据盘内容：
  - `/data/anqiong`：Linux 后端
  - `/data/anqiong-data/anqiong.db`：数据库副本
  - `/data/anqiong-data/secret.key`：AI 密钥加密密钥
  - `/data/start.sh`：VM 内启动脚本

## 一键启动

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File E:\1.渗透平台\vm\start-runtime.ps1
```

脚本执行：

1. 启动串口控制台 host（`vm/serial-host.mjs`，HTTP 5906）
2. 如 VM 未运行则启动 VM
3. 串口登录 root、启用 `eth0`、DHCP
4. `modprobe ext4`、`mkdir -p /data`、挂载数据盘
5. 执行 `/data/start.sh`（必要时安装 `gcompat`，再启动后端）
6. 启动 `127.0.0.1:18787 -> guest:8787` 的 **Node 回环代理**
   （不使用 VMware NAT 的 0.0.0.0 端口转发）
7. 如 8788 代理版本不是 2.4.0，则重启代理并指向 18787
8. 输出 `backend=2.4.0 ui=2.4.0`

实测重启 VM 后执行该脚本，输出：

```
guest=192.168.112.128
backend=2.4.0 status=ok
ui=2.4.0 status=ok
```

## 持久化说明

- 数据库、二进制、启动脚本在 4 GB 数据盘上，VM 重启不丢
- Alpine 从 live ISO 启动，`gcompat` 在每次启动时由 `/data/start.sh` 安装
- 若要彻底免安装，可再把 Alpine 安装到独立系统盘；当前方案已保证业务数据持久化
- 宿主重启后需执行一次 `start-runtime.ps1`

## Go 修复验证（2026-11-23）

靶点：首页表单 `action="/signin"`，登录成功返回 `Dashboard/Logout`。

| 后端 | 任务 | 结果 |
|---|---|---|
| 旧 2.1.0（8787） | 扫描 `http://192.168.112.1:19999` | findings: `security_headers`，**weak_form_login 漏检** |
| 新 2.4.0（8788 → VM） | 同一靶点 | findings: `weak_form_login, security_headers`，**检出** |

证明 `internal/scan/checks_web.go` 的 `<form action>` 解析修复已实际生效。

## Lab Studio 闭环（2026-11-23）

Lab Studio 也已切到 VM 2.4.0：

- 扫描后端：`http://127.0.0.1:18787`
- 认证后端：`http://127.0.0.1:18787`
- 生成靶场绑定：`192.168.112.1`（VMnet8 宿主地址）
- 直连验证/平台扫描目标：`192.168.112.1`
- 防火墙：`19000-21999` 仅允许 `192.168.112.0/24`

实测：生成 Web 靶场（弱口令 + SQLi + .env + headers + admin_panel）→ 启动 →
VM 内 2.4.0 平台扫描：

```
direct_pass: 5 / 5 = 100%
platform_coverage: 100%
hit: weak_form_login, sqli_error, env_exposure, security_headers, admin_panel
miss: []
```

`weak_form_login` 由新后端检出。测试后靶场已停止并删除，19750-19752 已释放。

### Lab Studio 环境变量

```powershell
$env:LAB_STUDIO_BASE='http://127.0.0.1:18787'
$env:LAB_STUDIO_AUTH_BASE='http://127.0.0.1:18787'
$env:LAB_BIND='192.168.112.1'
$env:LAB_DIRECT_HOST='192.168.112.1'
$env:LAB_PLATFORM_HOST='192.168.112.1'
node lab-studio\server.mjs
```

## 回滚

```powershell
# 前端回旧后端
Stop-Process -Id (Get-NetTCPConnection -LocalPort 8788 -State Listen).OwningProcess -Force
node scripts\anqiong-ui-proxy.js 8788 8787
```

Lab Studio 与任务守护的 `data/supervisor.json` 当前指向 `http://127.0.0.1:18787`；
回滚时改回 `http://127.0.0.1:8787` 并重启 8792/8793。

## 安全边界

- VM 使用 NAT；后端通过 **Node 回环代理** 暴露为 `127.0.0.1:18787`
- VMware NAT 的 `0.0.0.0:18787` 端口转发已删除（`listPortForwardings` 为 0）
- 串口控制台 HTTP 只监听 `127.0.0.1:5906`
- 生成靶场绑定 `192.168.112.1`（VMnet8 宿主侧），不是 LAN 可达地址
- 测试用临时服务（8800/19999）已停止，对应防火墙规则已移除
- 未关闭 Smart App Control，未修改系统信任库
- `/data` 内的 `secret.key` 与数据库副本按本机敏感数据处理，不要外传
