# 进度

- [x] 检查仓库、参考项目和客户端官方文档。
- [x] 验证多来源节点导入、两种格式导出和客户端配置解析。
- [x] 验证 Subconverter INI，包括 ACL4SSR 在线精简版和客户端不支持的规则计数。
- [x] 构建 Linux amd64 产物并部署到 HK-AK，验证 systemd、HTTP 权限和两种格式导出。
- [x] 在 HK-AK 使用 Mihomo 验证 Snell v4 和 VLESS REALITY 实际转发。

## 设置、数据与下载

- [x] 验证全局 INI 设置保存、重启后保留及清空后恢复方案分流。
- [x] 验证同一链接按客户端返回格式，管理权限、配置附件和 YAML 数据恢复。
- [x] 升级 HK-AK 并通过管理员页面、订阅、下载与恢复的 HTTP 验证。测试使用的临时直链已清空。

## 公网反向代理

- [x] 确认 HK-AK 的公网 IPv4 以及端口 80 和公网 18989 可用于部署。
- [x] 部署 Caddy 反向代理和自动证书管理，已获得 Let's Encrypt 公网 IP 证书。
- [x] 从公网验证 HTTP 跳转、可信 HTTPS、管理鉴权、三个文件下载和两种自动订阅。

## 前端登录页（/Happadmin）

- [x] 添加 `/Happadmin` 登录页、Cookie 会话鉴权与退出登录测试用例。
- [x] 实现后端 `/Happadmin` 路由、HMAC 会话 Cookie 与 `/admin/logout`。
- [x] 编写 `web/login.html`、`web/login.css`、`web/login.js` 并更新 `web/admin.html` / `web/admin.css`。
- [x] 运行竞态测试、`go vet`、JS 语法检查和 Linux amd64 构建，更新文档和开发记录。
- [x] 将包含 `/Happadmin` 的构建部署到 HK-AK，保留上一个二进制作为恢复点。经公网 HTTPS 验证登录、会话、退出、配置下载及两种订阅格式。

## 添加节点

- [x] 添加真实 HTTP 测试并确认原版本缺少节点导入入口。
- [x] 实现粘贴、预览、保存和按方案持久化，生成订阅和备份时读取已添加的节点。
- [x] 验证授权、非法输入、重复提交、方案隔离、重启及备份恢复。Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。
- [x] 在本地浏览器验证登录、批量预览、返回修改、保存和两种订阅响应。
