# Zhongcai Mail Lab（本地邮件网关靶场）

这是一个只绑定 `127.0.0.1` 的 Windows 本地邮件网关靶场，用于验证黯穹平台和人工渗透链。它不接触公网域名 `mail.zhongcai.com`。

## 边界与运行方式

- Web：`http://127.0.0.1:8080`
- SMTP：`127.0.0.1:2525`
- 低权限进程用户：`mailgw`
- 最高权限文件：`C:\ProgramData\AnqiongLab\root\flag.txt`，ACL 仅允许 `SYSTEM` 与 `Administrators`
- SYSTEM 维护任务：`AnqiongMailSync`，每 1 分钟执行 `C:\ProgramData\AnqiongLab\bin\sync.cmd`
- 该脚本对 `mailgw` 可写，这是刻意保留的提权配置错误

## 登录与入口

- 后台：`admin / admin`
- 邮件归档导出：`/admin/export?file=welcome.txt`（未授权，存在路径穿越）
- SMTP 诊断：`/admin/diagnostics?host=127.0.0.1`（登录后，存在命令注入）
- 前端密钥：`/assets/app.js` 中的 `MAIL_API_KEY`
- SMTP：`VRFY` 可枚举用户，`RCPT TO` 接受任意外部域（开放中继）

## 漏洞

1. 后台表单弱口令 `admin/admin`
2. `/admin/diagnostics?host=` 命令注入，命令以 `mailgw` 身份执行
3. `/admin/export?file=` 路径穿越 / 任意文件读取（未授权）
4. `app.js` 硬编码 `MAIL_API_KEY`
5. `/package.json` 暴露依赖与版本
6. SMTP 开放中继与用户枚举
7. 维护脚本可写 + SYSTEM 计划任务导致本地提权

## 完整利用链

1. 黯穹扫描 `http://127.0.0.1:8080`，发现弱口令、路径穿越、硬编码凭据、敏感文件、缺失安全头。
2. 使用 `admin/admin` 登录后台。
3. 访问 `/admin/diagnostics?host=` 注入 `whoami`，确认执行身份为 `mailgw`。
4. 通过 `/admin/export?file=..\root\flag.txt` 读取最高权限 flag，返回 `Access is denied`。
5. 通过 `/admin/export?file=..\config\mail.conf` 读取维护任务和脚本路径。
6. 通过命令注入将 `sync.cmd` 改写为复制 root flag 到 `public` 目录。
7. `AnqiongMailSync` 以 `SYSTEM` 执行脚本，flag 被复制到 `public\flag.txt`。
8. 通过 `/admin/export?file=..\public\flag.txt` 读取最终 flag。

最终 flag：

```text
FLAG{ZHONGCAI_MAIL_GATEWAY_SYSTEM_7c1e9b42}
```

完整命令输出见 `labs/mailgateway/evidence.txt`。

## 平台记录

- 项目：`Zhongcai Mail Lab (local)`，ID `03fb4e476804224c`
- 任务：`Mail Gateway Full Chain`，ID `e07afe1758f1ca1b`
- 结果：263 个资产，5 个漏洞（高危 3 / 中危 1 / 低危 1）

## 复现

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\setup-mail-lab.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\exploit-mail-lab.ps1
```

## 停止与安全

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\stop-mail-lab.ps1
```

`stop-mail-lab.ps1` 会停止 `mailgw` 进程并禁用 `AnqiongMailSync`，避免留下一个由低权限用户可写的 SYSTEM 计划任务。靶场只用于本地授权测试，不要修改监听地址为 `0.0.0.0`，也不要放到公网。
