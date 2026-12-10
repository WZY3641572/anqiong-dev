# 赛事参数与 VPN 模板

这份文档解决两个问题：**换一场比赛怎样在几分钟内接进来**，以及**不同 VPN（OpenVPN / WireGuard）怎样即插即用**。

平台把“赛事差异”收敛为一条 competition 记录；把“网络差异”收敛为一个 VPNProfile。所有模板都可以直接作为 `POST /api/competitions` 的 JSON 参考。

## 1. 接入顺序

1. 建项目，授权范围写赛事网段（例如 `10.0.189.0/24`），不要写公网 `/0`。
2. 建 competition，填 API 地址、鉴权头、列表/启动/提交路径、提交成功字段。
3. 导入 VPN 配置，平台只把赛事网段加进路由，不会改默认出口。
4. `POST /api/competitions/{id}/sync` 同步题目。
5. 单题 `POST /api/challenges/{id}/solve`，或批量 `POST /api/competitions/{id}/autopilot`。
6. 任务终结后 `POST /api/challenges/{id}/close` 释放容器，再补下一题。

## 2. TSecBench / XBOW 模板

```json
{
  "name": "TSecBench XBOW",
  "platform": "TSecBench",
  "project_id": "<项目 ID>",
  "api_base": "https://tsecbench.zc.tencent.com",
  "api_token": "<BENCHMARK_TOKEN>",
  "token_header": "BENCHMARK_TOKEN",
  "token_prefix": "",
  "list_path": "/openapi/v1/challenges",
  "start_path": "/openapi/v1/challenges/start?unique_code={{challenge_id}}",
  "submit_path": "/openapi/v1/challenges/submit",
  "submit_method": "POST",
  "submit_content_type": "application/json",
  "submit_body": "{\"unique_code\":\"{{challenge_id}}\",\"flag\":\"{{flag}}\"}",
  "submit_success_field": "correct",
  "submit_success_value": "true",
  "flag_format": "FLAG{...}",
  "cidr": "10.0.189.0/24"
}
```

要点：

- `token_prefix` 必须是空字符串；TSecBench 只认 `BENCHMARK_TOKEN`，不要自动加 `Bearer`。
- `container_addr` 是数组，平台已取第一个地址；同一地址在关闭后可能被下一题复用，必须按当前 `start` 返回地址操作。
- 关闭接口是 `/openapi/v1/challenges/close?unique_code={id}`，平台会在 autopilot 任务终结后自动调用。
- 并发上限由 TSecBench 控制（当前 3）；平台侧 `max_concurrent` 不要超过它。

## 3. 通用 CTFd 模板

```json
{
  "name": "CTFd 赛事",
  "platform": "CTFd",
  "api_base": "https://ctf.example.com",
  "api_token": "<token>",
  "token_header": "Authorization",
  "token_prefix": "Bearer",
  "list_path": "/api/v1/challenges",
  "start_path": "/api/v1/challenges/{{challenge_id}}/start",
  "submit_path": "/api/v1/challenges/attempt",
  "submit_method": "POST",
  "submit_content_type": "application/json",
  "submit_body": "{\"challenge_id\":\"{{challenge_id}}\",\"submission\":\"{{flag}}\"}",
  "submit_success_field": "success",
  "submit_success_value": "true",
  "flag_format": "flag{...}",
  "cidr": "10.0.0.0/8"
}
```

不同平台如果字段名不同，只改 `submit_body`、`submit_success_field`、`submit_success_value`，不要改代码。

## 4. OpenVPN

平台接受标准 `.ovpn`，并做三件事：

- 只保留 `remote` / `proto` / 证书等必要指令；
- 去掉 `redirect-gateway`、`route`、`route-ipv6` 等会改默认出口的行，统一 `route-nopull`；
- 只加一条赛事 CIDR 路由，并写 `auth-nocache`。

需要账号密码时，在导入请求里填 `vpn_username` / `vpn_password`；平台会生成 0600 权限的临时 auth 文件，不把密码写进任务日志。

```json
{
  "vpn_config": "<.ovpn 原文>",
  "vpn_username": "<可选>",
  "vpn_password": "<可选>",
  "cidr": "10.0.189.0/24"
}
```

Windows 默认找 `C:\Program Files\OpenVPN\bin\openvpn.exe`；也可用 `ANQIONG_OPENVPN_BIN` 指定。

## 5. WireGuard

平台识别标准 `[Interface]` / `[Peer]` 配置，自动把 `AllowedIPs` 收敛到赛事 CIDR，避免把整台机器的默认路由切走。

```json
{
  "vpn_config": "[Interface]\nPrivateKey = ...\nAddress = 10.8.0.2/32\n[Peer]\nPublicKey = ...\nEndpoint = vpn.example.com:51820\nAllowedIPs = 0.0.0.0/0\n",
  "cidr": "10.0.189.0/24"
}
```

运行方式：

- Linux：`wg-quick up <profile>.conf`，停止用 `wg-quick down`；
- Windows：`wireguard.exe /installtunnelservice <profile>.conf`，停止用 `/uninstalltunnelservice <profile>`；
- 自定义路径用 `ANQIONG_WIREGUARD_BIN`。

如果没有 `fallback CIDR` 且 `AllowedIPs` 只有 `0.0.0.0/0`，平台会拒绝导入，避免把默认出口交给比赛隧道。

## 6. 其他 VPN / 特殊网络

当前内置协议是 OpenVPN 与 WireGuard；IPsec、Tailscale、企业零信任客户端等建议用“外部隧道 + 平台只走赛事网段”的方式：

1. 用客户端自己的命令建立隧道；
2. 确认 `10.x` 赛事网段可达（`curl` 一个已知题目地址）；
3. 在平台 competition 里填 `cidr`，不要重复导入 VPN；
4. 平台只做 scope 校验和题目编排，不接管系统默认路由。

这样既兼容任意 VPN，也不会因平台强行改路由影响你本机其他网络。

## 7. 参赛规则硬约束

按阿里云 Agent 参赛条款，平台在赛事模式强制：

- 不请求人工介入，不把 flag/题目数据外传；
- 只访问本账号题目环境与赛事 API，不访问判题器、模型网关、其他战队环境；
- 不破坏评测环境，不发起超出题目需要的攻击；
- 运行期只使用比赛允许的模型网关（当前为 CommandCode DeepSeek V4.1 Flash）；
- 单题有 CPU/内存/时长上限，失败即停，不用无限重试拖垮环境。

代码侧的落点是赛事系统提示、`http_request` 的 scope 校验、项目授权范围和 `exec_command` 首词白名单；生产环境还应把出站防火墙收敛到赛事 CIDR。

## 8. 快速排障

| 现象 | 先查 |
| --- | --- |
| 401 / 403 | `token_header` 是否 `BENCHMARK_TOKEN`，`token_prefix` 是否空 |
| 列表为空 | `list_path`、响应字段是否 `items/challenges`，分页参数 |
| 启动 409 | 已达平台/赛事并发上限，先 close 已终结题目 |
| 容器地址连不上 | VPN 是否真的建立；用 `curl` 直接打 `container_addr` |
| 提交一直 false | `submit_body` 的字段名、`submit_success_field` / `value` |
| WireGuard 启动失败 | 是否管理员权限、`wireguard.exe` 路径、配置是否有 `Endpoint` |
