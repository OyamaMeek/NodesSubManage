# 开发记录

## [2026-12-01 00:18] 新建 Go 订阅管理工具

- **需求/问题描述**：
  > 参考 miaomiaoX 和 Subconverter，实现 Go 订阅管理工具，支持主流协议、REALITY、Snell、Clash、Surge 和 Subconverter INI，再部署到 HK-AK 验证。

- **实际实现的功能与改动**：
  - 通过 YAML 配置多来源和多订阅方案，提供 CLI 导出和带令牌的 HTTP 订阅。
  - 导入常用分享链接、Base64 列表、Clash YAML 和 Surge `[Proxy]`，按 Subconverter INI 生成策略组与分流规则。
  - `go test -race -count=1 ./...`、`go vet ./...`、Linux amd64 构建通过。Mihomo 1.19.34 和 Surge Mac 6.12 验证通过示例及 ACL4SSR 在线精简版导出。
  - 在 HK-AK 启用 `nodesub.service`，监听 `127.0.0.1:18989`。两种订阅带有效令牌返回 `200`，无令牌或令牌错误返回 `404`。使用 Mihomo 分别通过 Snell v4 和 VLESS REALITY 转发回环 HTTP 请求。

- **涉及文件**：
  - `main.go`、`app.go`、`nodes.go`、`routing.go`、`surge.go`、`export.go`、`app_test.go`、`go.mod`、`go.sum`
  - `.gitignore`、`README.md`、`examples/`、`deploy/nodesub.service`、`memory/`、`docs/CHANGELOG.md`

- **Git 提交**：`2e96f5bf967b521290faf696658638a252ce2726 feat: add Go subscription manager`

---
