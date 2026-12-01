# 完成标准

- `go test -race -count=1 ./...`、`go vet ./...` 和 Linux amd64 构建成功。
- 端到端验证多来源合并、REALITY、Snell、分流顺序和访问控制。
- 使用 Mihomo 1.19.34 和 Surge Mac 6.12 的配置检查命令验证示例和 ACL4SSR 导出。
- 在 HK-AK 验证二进制架构、服务状态及 HTTP 导出。
- 在 HK-AK 使用两个回环监听验证导出的 Mihomo 配置能通过 REALITY 和 Snell 实际转发 HTTP 请求。
- 调用管理表单，验证保存、清空、重新启动和 YAML 导出重新读取。
- 验证相同链接按 Clash、Surge 及未知 UA 分别响应，旧显式地址继续工作，两种文件可以直接下载。
- 验证管理页、数据导出、配置下载与 INI 修改的权限，以及浏览器跨源修改被拒绝。
- 公网入口需通过可信 TLS 校验。同端口 HTTP 返回 HTTPS 跳转。公网验证管理页鉴权、配置下载和基于 User-Agent 的订阅。
