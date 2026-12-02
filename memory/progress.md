# 进度

## 管理员首次启动与凭据设置

- [x] 两项新回归测试分别确认旧程序未输出初始令牌，以及设置页缺少凭据表单。
- [x] 实现随机令牌生成、旧令牌迁移、设置页表单、凭据持久化和会话失效。三项相关回归测试已通过。
- [x] 本地二进制通过首次令牌、凭据修改、配置恢复、重启和两种订阅格式的 HTTP 验证。Go 竞态测试、`go vet`、JavaScript 语法检查和 Linux amd64 构建通过。

## GitHub CI 与自动发布

- [x] 验证自动分配版本、重跑和上限。
- [x] 本地 Go 竞态测试、`go vet`、JavaScript 语法、示例命令和 Linux 两种架构构建及校验通过。
- [x] GitHub Actions 的验证和发布任务均通过。`v0.0.1` 指向 `112684a`，公布的校验文件与两件二进制附件的 SHA-256 一致。

## 订阅管理工具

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
- [x] 实现管理员登录、HMAC 会话 Cookie 与退出登录。
- [x] 编写 `web/login.html`、`web/login.css`、`web/login.js` 并更新 `web/admin.html` / `web/admin.css`。
- [x] 运行竞态测试、`go vet`、JS 语法检查和 Linux amd64 构建，更新文档和开发记录。
- [x] 将包含 `/Happadmin` 的构建部署到 HK-AK，保留上一个二进制作为恢复点。经公网 HTTPS 验证登录、会话、退出、配置下载及两种订阅格式。

## 添加节点

- [x] 添加真实 HTTP 测试并确认原版本缺少节点导入入口。
- [x] 实现粘贴、预览、保存和按方案持久化，生成订阅和备份时读取已添加的节点。
- [x] 验证授权、非法输入、重复提交、方案隔离、重启及备份恢复。Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。
- [x] 在本地浏览器验证登录、批量预览、返回修改、保存和两种订阅响应。

## 统一管理路径

- [x] 修改 HTTP 用例并确认原实现登录后会跳离 `/Happadmin`，管理接口尚未迁移。
- [x] 统一后端路由、跳转和管理页链接。HTTP 竞态测试、`go vet`、前端脚本语法检查及 Linux amd64 构建通过。
- [x] 在本地浏览器验证登录与退出共用 `/Happadmin`，节点预览与保存、静态资源、两种配置下载和备份使用新路径，旧路径返回 404。

## 发布统一管理路径和节点导入

- [x] 确认目标是 HK-AK 的 Linux amd64 主机，应用与 Caddy 正常运行。Go 竞态测试、`go vet`、前端脚本语法检查和跨平台构建通过。
- [x] 部署 `c435162`，校验安装二进制的 SHA-256 并保留旧版本。应用正常运行，公网 HTTPS 验证登录、节点预览、两种配置下载、备份、退出及自动订阅通过。旧路径从公网返回 404。

## 节点管理首页

- [x] HTTP 测试覆盖首页、单方案、多方案隔离、部分来源失败、设置路由及保存后显示新增节点。
- [x] 实现节点列表、独立新增与设置页。Go 竞态测试、`go vet`、前端脚本语法检查、Linux amd64 构建及本地浏览器验证通过。
- [x] 将 `0f32fb4` 发布到 HK-AK，校验安装文件并保留上一个二进制。公网验证已有节点、新增预览、设置、配置下载、备份和两种订阅。

## 删除节点

- [x] 用 HTTP 测试覆盖确认、删除、方案隔离、导出及恢复。
- [x] 实现删除。Go 竞态测试、`go vet`、前端脚本语法检查、Linux amd64 构建及本地浏览器取消和确认流程通过。
- [x] 将 `920ce78` 部署到 HK-AK，校验安装文件并保留上一版。公网确认删除入口、确认页及订阅可用，线上现有节点仍在列表中。

## 删除确认弹窗

- [x] 浏览器验证打开和取消弹窗时不导航，Escape 可关闭，确认后显示更新后的列表。HTTP 测试验证未经确认的请求被拒绝。
- [x] Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。
- [x] 将 `4443229` 发布到 HK-AK 并保留旧二进制，公网验证弹窗所需页面和脚本、未确认请求拒绝及两种订阅可用。

## Shadowrocket VMess 导入

- [x] HTTP 回归测试确认旧代码在预览 Shadowrocket VMess 时返回 400。
- [x] 修复共享解析器。HTTP 测试验证两种 VMess 格式一同预览和保存、两种订阅保留连接参数，并拒绝无效参数。
- [x] Go 竞态测试、`go vet`、Linux amd64 构建及 Mihomo 和 Surge CLI 配置检查通过。

## 管理入口尾斜杠

- [x] 公网与 HTTP 回归测试均复现 `/Happadmin/` 返回 404，公网 `/Happadmin` 返回 200。
- [x] 登记精确重定向，通过 Go 竞态测试、`go vet` 和 Linux amd64 构建。
- [x] 已部署至 HK-AK，校验旧版备份与新二进制哈希。公网验证尾斜杠和查询参数、HTTPS 登录及 Shadowrocket VMess 预览。

## HappaConfig 默认 INI

- [x] 设置页回归测试确认默认地址缺失，命令行基线导出仅包含内置 `Proxy` 策略组。
- [x] 配置 HappaConfig 默认地址，HTTP 测试验证设置页显示及显式直链、方案 `rules` 的优先级。
- [x] 使用真实 HappaConfig 生成两种格式，Mihomo 和 Surge CLI 配置检查、Go 竞态测试、`go vet`、前端脚本语法检查及 Linux amd64 构建通过。
- [x] 核对 HK-AK 架构、应用和 Caddy 状态、上一版二进制校验和，以及现有方案的 `rules`。
- [x] 从 `b53f5f2` 的源码构建、上传并校验 Linux amd64 二进制，备份上一版后部署。
- [x] 验证回环健康、公网 HTTPS 设置页和现有订阅的两种格式。HK-AK 使用无 `rules` 的测试方案成功读取 HappaConfig 并转换两种格式。

## 前端界面重写

- [x] 盘点 `web/`、`admin.go`、`admin_test.go` 模板契约与 CSP 约束，确定 Anodized Relay Console 设计方案。
- [x] 重写登录页 `web/login.html`、`web/login.css`、`web/login.js`。
- [x] 重写管理控制台 `web/admin.html`、`web/admin.css`、`web/admin.js`。
- [x] 运行 Go 竞态测试、`go vet`、JS 语法检查、Linux amd64 构建及本地浏览器桌面（1280×840）与移动端（390×844）视觉验证，修正移动端顶部双行导航、移动端双行节点台账及设置页复制按钮定宽后复测通过。

## 根目录主界面与 /login 登录跳转

- [x] 更新 HTTP 回归测试覆盖 `/` 未登录跳转 `/login`、已登录渲染主界面、`/login` 登录与退出跳转、去前缀子路由以及旧 `/Happadmin` 路径返回 404，并确认修改前测试失败。
- [x] 更新 `admin.go`、`web/admin.html` 与 `web/login.html` 实现根路径主界面与 `/login` 路由迁移。
- [x] 更新 `README.md` 与 `docs/CHANGELOG.md`，运行 `go test -race -count=1 ./...`、`go vet ./...`、`node --check web/admin.js web/login.js`、Linux amd64 构建及本地服务真实 HTTP 流程验证。

## 查看节点详情

- [x] 添加 HTTP 回归测试并确认缺少详情入口时测试失败。
- [x] 接入只读详情弹窗。配置在管理员点击后获取，列表保留无凭据的 HTML，已删除节点返回 404。
- [x] 验证 Go 竞态测试、`go vet`、JavaScript 语法检查、Linux amd64 构建及本地浏览器交互。

## JSON 配置备份与恢复

- [x] HTTP 回归测试确认旧实现返回 YAML 附件，无法下载 JSON。
- [x] 设置页可下载 JSON，上传并确认覆盖。校验通过后原子保存，页面反馈恢复结果。
- [x] HTTP 回归测试验证无效备份、未确认和未授权请求保留原订阅，成功恢复立即生效；CLI 列表和转换读取恢复配置。
- [x] Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。本地运行二进制，通过管理员会话下载并恢复，重启后验证 Clash 和 Surge 订阅。

## 在 HK-AK 发布 JSON 备份与恢复

- [x] 从已推送的 `6c92b7f` 源码构建 Linux amd64 二进制，Go 竞态测试和上传校验通过。
- [x] 在 HK-AK 的独立实例验证 JSON 导出、拒绝未确认的上传、实际恢复以及重启后的两种订阅。
- [x] 替换线上二进制，验证应用、Caddy、回环与公网 HTTPS、管理员登录、备份下载和两种订阅。现有配置与状态文件校验值一致，上一版位于 `/root/nodesub-deploy-6c92b7f.4DM1IV/nodesub-previous`。
