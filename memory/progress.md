# 进度

## HK-AK 清理与 v0.0.20 升级

- [x] 确认根分区使用率 100%，现有 v0.0.18 和公共入口正常运行。
- [x] 清理 APT 缓存和 36 个已核实的旧部署副本与测试产物。保留全部 26 份历史回滚程序。根分区可用空间从约 6 MiB 增至 753 MiB，使用率降至 85%，健康检查正常。
- [x] 核验 v0.0.20 Linux amd64 发行包。隔离实例通过粘贴、文件、订阅更新和恢复测试，使用原配置的新旧版本 Surge 和 Clash 导出摘要一致。已校验旧程序及配置备份。
- [x] 正式服务运行 v0.0.20，进程摘要与发行包一致，14 个配置、状态及服务文件内容不变。回环与公网 HTTPS 健康检查、登录页和匿名鉴权通过。已清理暂存目录，根分区剩余约 738 MiB。

## 粘贴 Surge [Proxy] 节点

- [x] 确认现有上传和订阅路径可处理完整 `[Proxy]` 段，文本框只识别分享链接。
- [x] HK-AK 复现粘贴有效 `[Proxy]` 预览返回 400，无标题行及 Base64 订阅被误判为 Clash。新增文本识别及加密预览，离线格式测试和静态检查通过。
- [x] HK-AK 通过 7 项定向测试和独立服务粘贴、修改、去重、动态订阅、重启、备份恢复及导出验证。Surge 离线检查与 Mihomo 校验通过。25 项离线竞态测试、静态检查和三种平台构建通过。
- [x] 从独立 main 副本提交并推送 `9500864`，工作区原有修改已保留。HK-AK 测试目录已清理，正式服务版本和进程未变，健康检查正常。
- [x] GitHub Actions `53111893986` 全部通过，确认 `v0.0.20` 指向 `9500864`。已校验 Linux amd64、arm64 发布包及 `SHA256SUMS`。

## 管理页导入订阅和 Surge 配置文件

- [x] 确认用户要求保留订阅网址并跟随上游更新。核对现有来源解析、分组、预览、备份和 HK-AK 运行环境。
- [x] HK-AK 定向回归在实现前复现缺少入口、有效订阅与有效文件预览均返回 400，移除接口返回 404。
- [x] HK-AK 通过 10 项定向测试，覆盖分享链接兼容性、订阅更新与移除、备份恢复、原生节点、前置代理改名、循环引用与表单校验。
- [x] 通过 23 项离线竞态测试、静态检查、脚本语法检查和 Linux amd64、Linux arm64、macOS arm64 构建。核对独立提交副本与工作区的程序输入文件完全相同。
- [x] HK-AK 回环实例完成登录、导入订阅与文件、上游变更、分组筛选、重启、移除和备份恢复。两种格式的下载、内置订阅正文和 CLI 输出一致。Surge 离线检查与 HK-AK 的 Mihomo 校验通过。
- [x] 已清理 HK-AK 的隔离测试目录，原服务的版本、进程和程序校验值不变，健康检查通过。发布后复查时系统盘可用空间为 0，未改动正式服务或清理其他文件。
- [x] 本地与远端 main 历史分叉，基于 origin/main 的独立副本提交并推送 `a2789ab`，保留原工作区及其未提交修改。
- [x] GitHub Actions `53108309384` 通过全量竞态测试和发布验证。`v0.0.19` 指向 `a2789ab`，两种架构的 Linux 二进制文件均与 `SHA256SUMS` 一致。

## Surge 代理的 IPv6 地址

- [x] 用示例 SS 2022 节点复现 Surge 的 hostname 错误，确认分享链接、Clash、原生 Surge 三项回归测试在修复前失败。
- [x] 将独立主机字段写为裸 IPv6 地址，保留分享链接中的方括号及源节点字段。示例 Clash 导出逐字节一致。
- [x] 实际 CLI 导出通过 Surge 离线校验，Go 全量测试、全量竞态测试、静态检查及 macOS、Linux amd64 和 Linux arm64 构建通过。

## 节点拖拽排序、复制链接、单节点 Surge 测速地址与标签页图标

- [x] 实现节点排序（`node_sort.go`、`node_sort_test.go`）与主列表左侧直接拖动排序（支持文件夹整块拖动、独立节点与文件夹成员拖动、边缘自动滚动及 `POST /nodes/sort` 异步 JSON 保存），同步作用于列表与 Clash/Surge/订阅/CLI 导出。
- [x] 实现「操作 → 复制链接」（`node_link.go`、`node_link_test.go`）、「操作 → Surge 测速地址」（`node_surge_test_url.go`、`surge_test_url_test.go`）、全部 Sakura 节点/文件夹测速匹配以及管理页与登录页标签页图标（`web/favicon.svg`、`web/favicon.ico`）。
- [x] 发布检出通过 `node --check web/admin.js web/login.js`、`go vet ./...`、定向竞态测试与全量 `go test -count=1 ./...`，并已在 HK-AK 完成隔离验证与正式切换（`v0.0.17+ak.20261209.drag`，SHA-256 `5cbb381276a27a8c9475f339297f324d2a04fb73faea2854351dbb6bfedd2573`）。

## 在 HK-AK 部署 JP-Sakura 测速配置

- [x] 核对 HK-AK 当前运行 `v0.0.16`，GitHub Actions `47490376218` 通过并发布与 `94704d4` 对应的 `v0.0.17`。
- [x] 正式包 SHA-256 为 `d1444fbe3ced6abb4c9bab9d4cfd5a7686289b8ae73c1ae2b8a21cd94304ca3d`。HK-AK 隔离实例通过 Clash 和 Surge 下载测试，移动到 `JP-Sakura` 文件夹后仅目标节点得到专用地址，恢复归属后输出恢复。
- [x] HK-AK 已运行 `v0.0.17`。安装文件与进程校验值匹配正式包，回环和公网健康、匿名下载鉴权和生产配置校验通过。上一版保存在 `/root/nodesub-sakura-release.ubvwutiD/nodesub-previous`。
- 正式 Surge 导出当前有 0 个匹配节点，隔离副本已验证手动文件夹归属生效。

## JP-Sakura 节点测速地址

- [x] Surge CLI 接受 `https://www.gstatic.com/generate_204`，并报告带反斜线的写法无效。
- [x] HTTP 回归测试先复现缺少专用地址，再验证下载、订阅、手动归属、原有测速地址和 Clash 输出。
- [x] 发布检出通过 `go vet ./...`、macOS 和 Linux amd64 构建。通过 Surge CLI 校验程序生成的配置。
- [x] 发布检出通过 `go test -count=1 ./...`。
- [x] 当前工作区和发布检出均通过 `go test -race -count=1 ./...`。功能提交 `94704d4` 已推送到 `origin/main`。

## 重置密码自动启停服务

- [x] 新增伪终端回归测试，确认修改前默认服务运行中选 `1` 会因管理员文件锁而返回菜单并失败。
- [x] 在 `manage.go` 实现默认 `nodesub.service` 运行中重置管理员密码时的自动停服、释放锁后恢复启动，以及 `unix.Poll` 可中断终端输入和退出时清空提示符，同步更新 `README.md`。
- [x] 全量 Go 竞态测试（`go test -race -count=1 .`）、`go vet ./...`、JavaScript 语法检查、Git 发布标签测试及 Linux `amd64`/`arm64` 构建全部通过。

## Linux 一键安装

- [x] 新增安装回归测试，确认加入安装脚本前因入口缺失而失败，加入后语法和帮助检查通过。
- [x] 实现下载校验、初始配置、启动和开机启动检查。核对 v0.0.4 的 amd64、arm64 实际发行附件，补充 README。
- [x] GitHub Actions 在 Linux amd64 的真实 systemd 环境验证首次安装、开机启动、管理员鉴权、节点导入、订阅导出和重跑后文件保留。

## 管理员密码最短长度

- [x] 调整 HTTP 与伪终端回归测试。修改前，HTTP 拒绝 8 字符新密码，网页与终端均未显示 8 字符限制。
- [x] 将共用校验、网页限制和提示调整为 8 个字符。
- [x] HTTP 与伪终端回归测试、Go 竞态测试、`go vet`、JavaScript 语法检查、Git 标签测试及 Linux 双架构构建通过。

### 部署到 AK

- [x] 核对 AK 为 Debian amd64，已安装 v0.0.4。部署前应用服务已正常停止，Caddy 正常运行，公网健康检查返回 502。
- [x] GitHub CI 验证通过，发行上传失败。从同一提交 `b3eefd7` 的源码构建 Linux amd64 二进制。
- [x] AK 上的上传文件、安装文件和运行进程 SHA-256 与本地构建一致。独立实例验证网页及终端都拒绝 7 字符、接受 8 字符并可重新登录。
- [x] 应用启动，回环及公网 HTTPS 健康检查、现有管理员登录、设置页及 Clash、Surge 订阅通过。配置、状态和凭据文件校验值一致，v0.0.4 备份位于 `/root/nodesub-deploy-password.aAfc1q/nodesub-previous`。

## 终端启停服务

- [x] 运行伪终端回归测试，确认旧菜单缺少状态和启停入口。
- [x] 实现默认 systemd 服务的状态及启停，验证密码重置后可继续使用菜单，自定义实例不触发默认服务操作。
- [x] Go 竞态测试、`go vet`、JavaScript 语法、Git 标签回归测试和 Linux 双架构构建通过。
- [x] 在独立 systemd 用户实例验证未安装状态、启动、停止、再次启动和 HTTP 健康检查。
- [x] GitHub CI 通过并发布 `v0.0.4`，已校验 Linux amd64 发行附件。

## 终端管理员密码重置

- [x] 新增伪终端回归测试。旧版本运行时提示 `unknown command "-manage"`，测试按预期未找到菜单。
- [x] 实现菜单、凭据重置和服务互斥保护，README 说明安装与重置命令。
- [x] 真实伪终端验证默认菜单、隐藏输入、非法选项、密码过短和不匹配、取消、运行中拦截及成功重置。服务启动后验证新密码、旧密码和旧会话，以及现有订阅访问。
- [x] Go 竞态测试、`go vet`、JavaScript 语法、Git 标签回归测试和 Linux amd64、arm64 构建通过。单独构建 `nsm` 并在交互式终端验证默认菜单。
- [x] 核对 AK 的 Debian amd64、应用和 Caddy 状态，以及 v0.0.3 发行附件 SHA-256。现有管理员凭据由环境提供。
- [x] 在 AK 安装 v0.0.3 和 `nsm`。已安装二进制的 SHA-256 与发行附件一致，上一版保存在 `/root/nodesub-deploy-v0.0.3.wTPalt/nodesub-previous`。
- [x] AK 回环、公网 HTTPS、原管理员登录和两种订阅验证通过，已有配置、设置、服务单元和环境文件校验值一致。真实终端验证线上菜单及运行中保护，独立实例验证重置时隐藏输入、保留文件权限和所有权、新密码登录、旧密码与旧会话失效。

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

## 管理页节点分组

- [x] 新增 HTTP 回归测试并确认旧实现缺少分组入口。
- [x] 实现分组管理、导入时创建或选择分组、节点归属、筛选、选择分组下载和备份恢复。
- [x] HTTP 回归、Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64、arm64 构建通过。使用本地浏览器验证导入、筛选、移动弹窗和两种配置的附件响应。

## 在 HK-AK 部署节点分组

- [x] 确认 AK 为 Linux amd64，正式服务及公网 HTTPS 正常。线上二进制与已验证的 INI 底板构建哈希一致。
- [x] 从 `d85a006` 加上已上线的 INI 底板源码构建 Linux amd64。该源码快照的全量 Go 测试和 `go vet` 通过。二进制 SHA-256 为 `97e9a1a615c7f7c661aa76224114853d6e3729e01ab3ff72c48b4968d7f8c122`。
- [x] 核对上传校验值，并在 AK 独立实例验证默认组、新建分组、列表筛选、两种按组下载、完整订阅、重启和备份导出。
- [x] 正式服务已更新。回环和公网 HTTPS 健康检查、分组入口鉴权、Clash 和 Surge 订阅及 INI 底板检查通过。配置、状态和管理员凭据的校验值一致。上一版二进制位于 `/root/nodesub-deploy-groups.ceIUhw/nodesub-previous`。

## 内置订阅默认关闭

- [x] 回归测试确认未设置开关时，旧实现对带有效令牌的请求返回 200。
- [x] HTTP 测试验证默认关闭、启用和关闭、重启持久化、设置鉴权和备份恢复。运行本地二进制验证网页登录和关闭时的配置下载。

## Trojan WebSocket 分享链接导入

- [x] 通过管理 HTTP 测试复现分号插件参数导致的 HTTP 400。
- [x] 修复共用解析器。管理 HTTP 测试通过批量预览、保存、重新加载及两种导出，Mihomo 通过生成配置检查。

## 配置下载、节点国旗与 Surge VLESS

- [x] 确认 AK 原运行版本为 `v0.0.10`，生产 Surge 导出与截图中的 `JP-Sakura` 使用相同的 REALITY 参数。
- [x] 定向回归测试先复现失败，再通过。全量 Go 测试、竞态测试、`go vet` 与 Linux amd64 构建通过。
- [x] Chromium 实际保存 `index.yaml` 和 `261203.conf`。AK 使用正式设置副本的隔离实例完成已认证下载，两种配置分别通过 Mihomo 与 Surge Mac 6.12 CLI 校验。
- [x] 从当前远端 `main` 的独立检出推送 `6e56f4d`。GitHub Actions `47116662214` 通过，发布 `v0.0.12`。
- [x] AK 的 Mihomo 使用正式发布包导出的 `🇯🇵 JP-Sakura` 发起真实请求，返回 HTTP 204。Surge 验证覆盖配置解析。
- [x] AK 安装和运行文件的 SHA-256 为 `4c5f4f059a86f224b8d61ea108498358e52523dd751b539c4ab2bfaa2810bce3`。回环和公网 HTTPS 健康、管理鉴权、订阅开关及生产配置校验通过。回退程序为 `/root/nodesub-deploy-export.3h0k7b/nodesub-previous`。

## Clash 附件名使用 index.html

- [x] 用户确认 `index.html` 是期望的 Clash 配置文件名。
- [x] 全量 Go 测试、`go vet` 和 Linux amd64 构建通过。Chromium 实际保存 `index.html`，Mihomo 从该文件校验 YAML。旧 Clash 下载路径的附件名已由管理 HTTP 测试覆盖。
- [x] 提交 `94fedf4` 已推送到 `main`。GitHub Actions `47119249958` 通过，`v0.0.13` 发布包校验通过。
- [ ] 使用正式设置副本验证并部署到 AK。
- AK 公网健康正常。SSH 在握手前关闭，面板更新页面等待管理员登录。最后一次通过 SSH 核对的运行版本为 `v0.0.12`。
