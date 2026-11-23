# Contributing

## 开发环境

- Go 1.27+
- Node.js 20+（仅可选扩展：Lab Studio / Supervisor / Remote Console）
- Docker（可选，用于靶场与容器构建）

```bash
go vet ./...
go test ./...
go run ./cmd/anqiong -addr 127.0.0.1:8787 -data ./data
```

## 提交前检查

1. 不提交 `data/`、`bin/`、`dist/`、`node_modules/`、数据库、日志、密钥。
2. 不提交真实赛事 WP、flag、客户名称、真实 IP、凭据或本地绝对路径。
3. 修改扫描逻辑时，必须保留项目授权与目标范围校验。
4. 不引入自动绕过授权、无限重试或越界扫描的行为。
5. UI 改动请确认桌面与移动端布局。

## Pull Request

- 一个 PR 只解决一个问题
- 说明背景、改动、验证方式与风险
- 涉及安全边界的行为，请附负向用例

## 安全问题

不要公开提交可利用细节。请按 [SECURITY.md](SECURITY.md) 的私密渠道报告。
