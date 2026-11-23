# 资产扫描与指纹

黯穹的资产发现链在原有 TCP/HTTP 探测上，吸收了 cscan 一类资产平台的几个实用设计：

## 1. 数据驱动指纹引擎

`internal/scan/fingerprints.json` 是独立规则库，新增指纹不需要改 Go 代码。

规则字段：

```json
{
  "name": "Nginx",
  "category": "web-server",
  "vendor": "nginx",
  "product": "nginx",
  "cpe": "cpe:2.3:a:nginx:nginx:{version}",
  "confidence": 92,
  "all": false,
  "match": [
    {
      "type": "header",
      "key": "Server",
      "pattern": "(?i)nginx(?:/([0-9.]+))?",
      "version_group": 1,
      "weight": 40
    }
  ]
}
```

- `match[].type`：`header`、`cookie`、`body`、`title`、`favicon`、`status`
- `version_group`：从正则捕获组提取版本
- `weight`：命中加权；最终输出置信度
- `all`：默认任意 matcher 命中；设为 `true` 时全部命中
- `cpe`：可含 `{version}` 占位符

结果会写入资产：

- `Asset.Tech`：显示名，例如 `Nginx 1.25.3`
- `Asset.Meta`：完整 `tech_details`（版本、分类、厂商、CPE、置信度）和 `favicon_hash`

## 2. Favicon MMH3

HTTP 探测会请求 `/favicon.ico`，校验 Content-Type/文件头后计算 **MurmurHash3 x86_32**，写入 `favicon_hash`。可在规则中使用：

```json
{ "type": "favicon", "pattern": "^-123456789$", "weight": 50 }
```

## 3. 被动子域（显式开启）

任务选项 `passive_subdomain=true` 时，额外查询：

- crt.sh 证书透明日志
- HackerTarget hostsearch
- AlienVault OTX passive DNS

默认 **关闭**，因为会把目标域名发送给第三方。发现的主机仍要经过项目授权范围校验。

## 4. 与 cscan 的取舍

借鉴了其“指纹数据化、结果可解释、资产来源可扩展”的思路；没有直接引入 Naabu/Masscan/Nmap/Subfinder 等外部二进制，保持单二进制部署与授权范围校验。

后续可扩展：

- 更多指纹规则与 favicon 规则
- 在线资产源导入（FOFA/Hunter/Quake）
- 任务间资产变更对比
- 分布式 Worker
