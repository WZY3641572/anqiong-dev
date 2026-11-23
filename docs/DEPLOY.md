# 生产部署指南

## 1. 系统要求

- Linux x86_64 / arm64（Windows 亦可运行，用于开发与本机靶场）
- 1 CPU / 512MB 内存起步；建议 2 CPU / 2GB
- 出站 TCP 可达测试目标；入站仅需 Web 端口（建议由反向代理终止 TLS）
- Go 1.27+（仅源码构建需要）

## 2. 二进制部署

```bash
sudo useradd --system --home /opt/anqiong --shell /usr/sbin/nologin anqiong
sudo mkdir -p /opt/anqiong/data
sudo chown -R anqiong:anqiong /opt/anqiong

# 从构建机上传
sudo cp anqiong-linux-amd64 /opt/anqiong/anqiong
sudo chmod 755 /opt/anqiong/anqiong

# 前台试运行
sudo -u anqiong /opt/anqiong/anqiong -addr 127.0.0.1:8787 -data /opt/anqiong/data
```

首次启动日志打印初始化令牌，也可读取：

```bash
sudo cat /opt/anqiong/data/setup-token
```

### systemd

```bash
sudo cp deploy/anqiong.service /etc/systemd/system/anqiong.service
sudo systemctl daemon-reload
sudo systemctl enable --now anqiong
sudo systemctl status anqiong
sudo journalctl -u anqiong -f
```

单元默认监听 `0.0.0.0:8787`。若只打算走反向代理，把 `ExecStart` 中的地址改为 `127.0.0.1:8787`。

## 3. Docker 部署

```bash
docker compose up -d --build
docker compose ps
docker compose logs -f anqiong
```

数据存储在命名卷 `anqiong-data`。查看初始化令牌：

```bash
docker compose exec anqiong cat /app/data/setup-token
```

备份：

```bash
docker run --rm -v anqiong-data:/data -v "$PWD/backup:/backup" alpine \
  tar czf /backup/anqiong-data-$(date +%F).tgz -C /data .
```

> 容器内使用靶场编排需要挂载 Docker socket，这会带来宿主权限风险。建议在宿主机直接运行平台二进制来管理靶场，或使用独立的 Docker 主机。

## 4. Nginx 反向代理（HTTPS + SSE）

```nginx
server {
    listen 443 ssl http2;
    server_name sec.example.com;

    ssl_certificate     /etc/letsencrypt/live/sec.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/sec.example.com/privkey.pem;

    client_max_body_size 8m;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Real-IP $remote_addr;

        # SSE 必须关闭缓冲，否则实时日志不刷新
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
        proxy_set_header Connection "";
    }
}

server {
    listen 80;
    server_name sec.example.com;
    return 301 https://$host$request_uri;
}
```

### 真实客户端 IP 与登录限速

平台默认读取 TCP 对端地址。反向代理下所有请求都来自代理，登录限速会变成全局共享。配置可信代理后即可从 `X-Forwarded-For` 还原真实 IP：

```ini
# nginx 与平台在同一台机器
Environment=ANQIONG_TRUSTED_PROXIES=127.0.0.1/32

# 平台在 Docker、nginx 在宿主机
# 先用 docker network inspect 找到网桥网关，例如 172.18.0.1/32
Environment=ANQIONG_TRUSTED_PROXIES=172.18.0.1/32
```

只填写你自己运行的反向代理地址；被信任的对端可以伪造 `X-Forwarded-For`。

## 5. 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `ANQIONG_BIND` | `127.0.0.1:8787` | 监听地址 |
| `ANQIONG_DATA_DIR` | `./data` | 数据目录（SQLite、报告、靶场、密钥） |
| `ANQIONG_SETUP_TOKEN` | 自动生成 | 首次初始化令牌；不设置则写入 `data/setup-token` |
| `ANQIONG_MAX_CONCURRENT_TASKS` | `3` | 并发任务槽位 |
| `ANQIONG_TRUSTED_PROXIES` | 空 | 可信反向代理 CIDR/IP，逗号分隔 |

命令行参数：`-addr`、`-data`、`-version`。

## 6. 数据与备份

```text
data/
├── anqiong.db        SQLite 主库（WAL 模式）
├── secret.key        AES-GCM 密钥（0600）
├── setup-token       初始化令牌
├── reports/          报告落盘目录
├── lab/              靶场 Compose 文件与种子数据
└── *.db-wal / *.db-shm
```

备份建议：

```bash
sqlite3 data/anqiong.db ".backup '/backup/anqiong-$(date +%F).db'"
tar czf /backup/anqiong-data-$(date +%F).tgz data/
```

停止服务后直接打包 `data/` 也可以。`secret.key` 必须与数据库一起备份，否则模型密钥无法解密。

## 7. 升级

```bash
sudo systemctl stop anqiong
sudo cp anqiong-new /opt/anqiong/anqiong
sudo systemctl start anqiong
```

数据库 schema 使用 `CREATE TABLE IF NOT EXISTS` / 幂等索引，重启即完成兼容迁移。升级前仍建议备份。

## 8. 健康检查与排障

```bash
curl -s http://127.0.0.1:8787/api/health
```

| 现象 | 排查 |
| --- | --- |
| 页面能开但实时日志不刷新 | 反向代理未关闭 buffering；检查 `X-Accel-Buffering: no` 与 `proxy_buffering off` |
| 登录后立即失效 | 反向代理未传 `X-Forwarded-Proto: https`，Secure Cookie 未生效；或系统时间偏差 |
| 后台显示 IP 都是 127.0.0.1 | 配置 `ANQIONG_TRUSTED_PROXIES` |
| 扫描很慢 | 降低端口范围/路径探测，或把强度调为 quiet；检查目标网络 RTT |
| 任务启动即失败 | 检查项目是否确认授权、目标是否在范围内、Docker/nuclei 等可选组件是否可用 |
| 报告为空 | 任务是否完成到 report 阶段；查看任务日志 |

## 9. 安全加固清单

- 不要直接暴露 8787 到公网；使用 HTTPS 反向代理。
- 平台账号使用强密码；初始化后确认 `setup-token` 文件权限。
- `data/` 目录仅服务账号可读；定期备份。
- 通过防火墙限制平台出站范围，避免误扫非授权网段。
- 定期检查审计日志与模型端点配置。
- 生产环境不建议把 Docker socket 挂进平台容器。

## 10. 本地 Ollama（可选，无需外部 API Key）

适合隔离靶场或无法访问云端模型的环境。Ollama 与平台同机运行即可，默认只监听 `127.0.0.1:11434`。

Windows：

```powershell
# 将 ollama-windows-amd64.zip 解压到 %LOCALAPPDATA%\ollama
powershell -ExecutionPolicy Bypass -File .\scripts\start-ollama.ps1
```

Linux：

```bash
curl -fsSL https://ollama.com/install.sh | sh
ollama pull qwen2.5:3b
```

平台「设置 → 模型端点」添加：

- 名称：`Ollama · qwen2.5:3b`
- Base URL：`http://127.0.0.1:11434/v1`
- 模型：`qwen2.5:3b`
- API Key：留空

Qwen2.5 3B 在纯 CPU 上可运行；若服务器有 GPU，可切换 `qwen2.5:7b` 或更高质量模型。小模型建议保持单任务串行研判，避免多个分析同时抢 CPU。
