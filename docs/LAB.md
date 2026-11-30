# 靶场使用指南

黯穹提供三种靶场形态：内置 Mock 靶标、Docker 竞赛网络、VMware DC 虚拟机。全部仅用于自有/授权环境。

## 1. 内置 Mock 靶标

无需 Docker，适合开发自测与演示。

```bash
go run ./cmd/mockrange -addr 127.0.0.1:18080
```

平台中创建项目：

- 目标：`http://127.0.0.1:18080`
- 授权依据：`自建隔离靶场`
- 勾选书面授权

创建任务：

- 模式：全量
- 端口：自定义 `18080`
- Web 识别 / 路径探测：开启
- 预期：28 个资产、27 条漏洞（Git、.env、备份、Actuator、Swagger、Druid、pprof、GraphQL、CORS、Basic/表单弱口令、敏感构建文件、JS 密钥、反射 XSS、报错 SQLi、路径穿越等）

Mock 靶标内置入口：

| 路径 | 说明 |
| --- | --- |
| `/` | 登录表单，`admin/admin` |
| `/admin/` | HTTP Basic，`admin/admin` |
| `/.git/config` | 源码仓库泄露 |
| `/.env` | 配置泄露（含假密钥） |
| `/backup.zip`、`/db.sql` | 备份/数据库导出 |
| `/actuator/env` | Spring Actuator |
| `/swagger-ui.html`、`/v2/api-docs` | API 文档 |
| `/graphql` | introspection |
| `/phpinfo.php`、`/server-status`、`/druid/index.html`、`/debug/pprof/` | 信息泄露 |
| `/flag.txt` | 演示 flag |

## 2. Docker 竞赛网络

平台「靶场编排」页面内置两个 Compose 场景。启动后生成的文件位于 `data/lab/<scenario>/compose.yaml`。

### Web 基础靶场

| 服务 | 镜像 | 地址 |
| --- | --- | --- |
| DVWA | `vulnerables/web-dvwa` | `http://127.0.0.1:18080` |
| Juice Shop | `bkimminich/juice-shop` | `http://127.0.0.1:13000` |

### DC 竞赛链靶场

模拟 `DMZ → 运维区 → 核心区` 三层网络：

| 服务 | 网络 | 地址 / 凭据 |
| --- | --- | --- |
| DMZ Web（DVWA） | `anqiong-dmz` | `http://127.0.0.1:18081` |
| SSH 跳板 | dmz + office | `127.0.0.1:12222`，`admin/admin123` |
| MySQL | office | `127.0.0.1:13306`，`root/root`，库 `intranet` |
| SMB 文件服务器 | office + core | `127.0.0.1:1445`，`admin/admin123` |
| 内部 flag | - | MySQL `secrets` 表、SMB `share/flag.txt` |

手动启动 / 停止：

```bash
docker compose -f data/lab/dc-chain/compose.yaml up -d
docker compose -f data/lab/dc-chain/compose.yaml down -v
```

平台点击「导入项目」会自动创建已授权靶场项目；也可手动填写目标。

> **Windows 本机启用 Docker**：以管理员运行 `powershell -ExecutionPolicy Bypass -File scripts/install-docker-wsl.ps1`，脚本会启用 WSL2 / VirtualMachinePlatform 并静默安装 Docker Desktop；**必须重启**后 Docker 才能启动。启用 WSL2 后 VMware 会切换到 Windows Hypervisor Platform，建议先关闭正在运行的 VMware 虚拟机。

> **容器视角提醒**：如果平台在 Docker 容器中运行，`127.0.0.1` 是平台容器自身。请把目标改为宿主机 IP（Linux 可用 `172.17.0.1`，或使用 `host.docker.internal`），或在宿主机直接运行平台。

## 3. DC-1..DC-9 VMware 靶场

仓库根目录的 `scripts/import-dc-range.ps1` 用于管理本机 VMware 靶场。

```powershell
# 1. 查看可用 vmx 与 ova
.\scripts\import-dc-range.ps1 -Action list

# 2. 解压 zip（DC-2 / DC-4 已含 vmx，其他可能是 OVA）
.\scripts\import-dc-range.ps1 -Action prepare

# 3. 启动 / 停止 / 状态
.\scripts\import-dc-range.ps1 -Action start
.\scripts\import-dc-range.ps1 -Action status
.\scripts\import-dc-range.ps1 -Action stop

# 4. 从 VMware DHCP 租约发现 IP
.\scripts\import-dc-range.ps1 -Action discover
```

建议：

1. 在 VMware Workstation 中把所有 DC 虚拟机网卡设为 **仅主机模式（VMnet1）**。
2. 启动后等待 1-2 分钟，执行 `discover` 获取 IP。
3. 平台创建项目，目标填写发现的 IP（可整段 `/24`）。
4. 任务端口选择常用端口，路径探测开启；如需完整内网覆盖可扫全端口。

OVA 导入：VMware Workstation → `文件 → 打开` 选择 `.ova`，或安装 `ovftool` 后执行：

```powershell
ovftool --acceptEULA .\DC-3.ova .\DC-3\DC-3.vmx
```

脚本会自动检测 `ovftool` 并给出提示。

## 4. 验证平台链路的推荐顺序

1. Mock 靶标 → 验证扫描、检测、报告、AI 研判全链路。
2. Web 基础靶场 → 验证 DVWA / Juice Shop 指纹与路径探测。
3. DC 竞赛链 → 验证 SSH/MySQL/SMB 端口、弱口令与资产图谱。
4. DC 虚拟机 → 验证真实内网与多网段目标。

## 5. 清理

```bash
# 停止并删除所有 Docker 靶场容器与网络
docker compose -f data/lab/web-basic/compose.yaml down -v
docker compose -f data/lab/dc-chain/compose.yaml down -v
```

VMware 虚拟机请使用 `-Action stop` 或 VMware 控制台关闭，避免直接删除磁盘文件。
