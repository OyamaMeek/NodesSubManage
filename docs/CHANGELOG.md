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

## [2026-12-01 07:58] 增加订阅设置、数据导出与客户端识别

- **需求/问题描述**：
  > 在设置里固定 Subconverter INI 直链，支持导出数据、直接下载 Clash 和 Surge 文件，并通过同一订阅链接自动识别客户端。

- **实际实现的功能与改动**：
  - 新增管理员设置页和独立认证。全局 INI 直链保存后立即覆盖各订阅的分流来源，清空后恢复方案配置。
  - 管理员可以下载两种配置文件并导出可重新加载的 YAML。自动订阅根据 User-Agent 返回相应内容，Surge 使用固定格式的管理更新链接。
  - 竞态测试、`go vet`、JavaScript 语法检查、Linux amd64 构建和两种客户端配置校验均通过。
  - 已升级 HK-AK，验证了管理员权限、跨源更新拦截、重启后的 INI 状态、两种自动订阅、三个附件下载和导出数据恢复。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`app.go`、`main.go`、`settings.go`、`web/`
  - `.gitignore`、`README.md`、`deploy/nodesub.service`、`memory/`、`docs/CHANGELOG.md`

- **Git 提交**：`348b857cd34e662967f8f3a5957ed99d98a6a236 feat: add subscription settings and downloads`

---

## [2026-12-01 08:02] 恢复本机对 HK-AK 管理页的访问

- **需求/问题描述**：
  > HK-AK 的公网地址访问失败，Codex 内置浏览器打开本机管理地址时被拒绝连接。

- **实际实现的功能与改动**：
  - 确认远程服务正常，并为本机 `127.0.0.1:18989` 建立 SSH 端口转发。
  - 通过转发验证健康检查、登录挑战和认证后的设置页。README 增加本机端口转发命令。

- **涉及文件**：
  - `README.md`、`memory/gotchas.md`、`docs/CHANGELOG.md`

- **Git 提交**：`6ed2ede8715c782595f7e64cd99ccaaae4c2d3bb docs: document SSH access to the admin page`

---

## [2026-12-01 08:09] 部署公网 HTTPS 反向代理

- **需求/问题描述**：
  > 通过转发从公网直接访问 HK-AK 的订阅管理服务。

- **实际实现的功能与改动**：
  - 新增 `nodesub-public.service` 和 Caddy 配置。公网 TCP `18989` 转发到应用的回环监听，同端口 HTTP 跳转到 HTTPS。
  - 配置 Let's Encrypt 公网 IP 证书和自动续订，服务已设为开机启动。
  - Caddy 和 systemd 配置校验通过。从公网验证了 HTTPS 信任链、管理鉴权、配置下载、数据导出和两种自动订阅格式。

- **涉及文件**：
  - `deploy/Caddyfile`、`deploy/nodesub-public.service`、`README.md`、`memory/`、`docs/CHANGELOG.md`

- **Git 提交**：`6be4f28656a48c56544d12e0a839f943fa78c603 feat: add public HTTPS reverse proxy deployment`

---

## [2026-12-01 10:00] 新增 /Happadmin 前端登录页与会话鉴权

- **需求/问题描述**：
  > 登录页面用 `/Happadmin` 登录，编写对应的前端登录页面。

- **实际实现的功能与改动**：
  - 新增 `GET /Happadmin`、`POST /Happadmin`、`GET /Happadmin/assets/{name}` 和 `POST /admin/logout` 路由，使用基于 `NODESUB_ADMIN_TOKEN` 派生的 HMAC-SHA256 签名 `HttpOnly` Cookie（24 小时有效，HTTPS 下启用 `Secure`，`SameSite=Lax`）管理浏览器登录状态，同时保持对显式 HTTP Basic Auth 的兼容。
  - 未登录访问 `/` 返回 `404`，未登录访问 `/admin` 及子路由返回 `401` 且不发送 `WWW-Authenticate` 头或跳转到 `/Happadmin`，避免暴露登录入口；已登录访问 `/` 或 `/Happadmin` 重定向到 `/admin`。
  - 编写与设置页视觉统一的深蓝夜景登录页面（`web/login.html`、`web/login.css`、`web/login.js`），支持令牌显示/隐藏切换、客户端空值提示、防重复提交与键盘自动聚焦，并在设置页顶栏增加退出登录按钮。
  - `go test -race -count=1 ./...`、`go vet ./...`、`node --check web/admin.js web/login.js` 和 Linux amd64 交叉编译均通过（未执行视觉截图检查及远程服务器部署）。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`web/login.html`、`web/login.css`、`web/login.js`、`web/admin.html`、`web/admin.css`
  - `README.md`、`memory/plan.md`、`memory/verify.md`、`memory/progress.md`、`docs/CHANGELOG.md`

- **Git 提交**：`0a8fabfd42a02f02d795ec7eef4fc1124a92cf85 feat(admin): add /Happadmin login page and session auth`

---

## [2026-12-01 10:27] 部署 /Happadmin 前端到 HK-AK

- **需求/问题描述**：
  > 将反重力编写的前端发布到现有 HK-AK 服务。

- **实际实现的功能与改动**：
  - 将嵌入前端资源的 Linux amd64 二进制部署到 `nodesub.service`，保留升级前的二进制用于恢复。应用和 Caddy 服务均处于运行状态。
  - `go test -race -count=1 ./...`、`go vet ./...`、两份前端脚本的 `node --check` 和 Linux amd64 构建通过。
  - 公网 HTTPS 验证通过，包括登录页及静态资源、错误凭据及跨源提交拒绝、正确登录后签发会话、配置下载、退出和 Mihomo、Surge 订阅。登录页的 CSS、JavaScript 与仓库文件校验和一致，同端口 HTTP 返回 `308` 跳转。

- **涉及文件**：
  - `memory/progress.md`、`docs/CHANGELOG.md`

- **Git 提交**：`27b2fb2eca243717e6da936e5b93e91ac6859fd3 docs: record Happadmin deployment to HK-AK`

---

## [2026-12-01 10:40] 管理页添加节点

- **需求/问题描述**：
  > 参考妙妙屋 X，在管理页提供添加节点功能。

- **实际实现的功能与改动**：
  - 支持逐行粘贴分享链接，预览节点名称、协议和地址，确认后保存到所选订阅方案。无效链接按行提示，重复提交同一批链接不会新增副本。
  - 节点保存在既有服务状态文件中，订阅和下载即时读取，YAML 备份包含新增节点。分流设置和节点更新共用串行写入。
  - Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。HTTP 测试覆盖授权、非法输入、重复提交、方案隔离、重启与备份恢复。用本地浏览器验证了预览、返回修改、保存及 Mihomo、Surge 输出。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`app.go`、`settings.go`、`web/admin.html`、`web/admin.css`
  - `README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`c92d83b156f08be796e0973c6d7b35280edc30d4 feat(admin): import nodes into subscription profiles`

---

## [2026-12-01 10:52] 统一管理页路径为 /Happadmin

- **需求/问题描述**：
  > 将管理页路径改为 `/Happadmin`。

- **实际实现的功能与改动**：
  - `/Happadmin` 根据管理员会话显示登录页或管理页。分流设置、节点导入、配置下载、备份、退出与静态资源均使用该路径前缀。旧 `/admin` 路径返回 404。
  - Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。用本地浏览器验证了登录、节点预览与保存、两种配置下载、备份和退出。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`web/admin.html`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`10633dcc7cf01dfb8054ea5a3e928144c5ee926b fix(admin): serve management at /Happadmin`

---

## [2026-12-01 10:57] 在 HK-AK 发布统一管理路径和节点导入

- **需求/问题描述**：
  > 将包含统一管理路径和节点导入的版本部署到 HK-AK。

- **实际实现的功能与改动**：
  - 部署 `c4351629f2d0fff90c0c54374f0c23db3891c734` 的 Linux amd64 二进制。核对安装后的 SHA-256，旧二进制保存在 `/root/nodesub-deploy-c435162.p2zuz3/nodesub-previous`。应用和 Caddy 正常运行。
  - Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。线上 HTTPS 验证登录、节点预览、配置下载、备份、退出和两个客户端格式，旧 `/admin` 返回 404。
  - 从本机复查公网 TLS、健康检查和同端口 HTTP 跳转，证书校验通过，HTTP 返回 308。

- **涉及文件**：
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`93f8f08626557bc20931d289e5b45ac26798fe46 docs: record Happadmin deployment to HK-AK`

---

## [2026-12-01 13:45] 改为节点列表首页

- **需求/问题描述**：
  > 按草图调整管理首页，显示已添加节点，提供新增和格式导出，将 INI 移到设置。单方案时避免展示内部标识 `demo`。

- **实际实现的功能与改动**：
  - 首页展示当前订阅的节点名称、协议和地址。新增入口位于左侧，Clash 和 Surge 格式集中在右侧导出菜单。单方案自动使用，多个方案才显示切换。
  - 新增节点单独打开表单，保存后回到对应方案的节点列表。设置页包含全局 INI、订阅链接和 YAML 备份。
  - Go 竞态测试、`go vet`、前端脚本语法检查及 Linux amd64 构建通过。浏览器验证了两种格式导出、新增节点后返回列表和独立设置保存。
  - HK-AK 已发布并通过公网 HTTPS 验证。保留初始示例节点及已有配置，上一版二进制保存在 `/root/nodesub-deploy-0f32fb4.COpeVi/nodesub-previous`。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`app.go`、`web/admin.html`、`web/admin.css`、`README.md`、`memory/`、`docs/CHANGELOG.md`

- **Git 提交**：`0f32fb4d941df296b32954a56bcdc02d4bfd6c87 feat(admin): make nodes the management home`

---

## [2026-12-01 13:58] 已添加节点支持删除

- **需求/问题描述**：
  > 在已添加节点列表增加删除功能。

- **实际实现的功能与改动**：
  - 列表提供逐项删除和确认。网页新增节点直接移除，配置文件和外部订阅中的节点按方案持久排除，列表、下载、订阅和备份应用对应状态。
  - 排除的节点从策略组中移除。分流规则直接引用已删除节点时使用 `REJECT`。删除最后一个节点后可继续新增，下载和订阅响应明确提示方案为空。
  - HTTP 测试覆盖鉴权、取消前状态、重复提交、方案隔离、下载、重启和备份恢复。Go 竞态测试、`go vet`、前端脚本语法检查、Linux amd64 构建和本地浏览器删除流程通过。
  - HK-AK 已发布，线上验证删除入口、确认页和两种订阅。上一版二进制保存在 `/root/nodesub-deploy-920ce78.SIUdhj/nodesub-previous`。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`app.go`、`export.go`、`nodes.go`、`settings.go`、`web/admin.html`、`web/admin.css`、`README.md`、`memory/`、`docs/CHANGELOG.md`

- **Git 提交**：`920ce78422bc3852fb2a2c42f17d302ca0cc7fa8 feat(admin): delete nodes from subscription profiles`

---

## [2026-12-01 14:16] 在列表内弹窗确认删除

- **需求/问题描述**：
  > 点击删除时在当前列表打开小弹窗。

- **实际实现的功能与改动**：
  - 在节点列表中显示确认弹窗，标明节点名称并默认聚焦取消。取消或按 Escape 留在列表，确认才提交删除。
  - Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。本地浏览器验证了打开、取消、Escape 和确认。
  - HK-AK 已发布。公网验证弹窗 HTML、脚本和未经确认的删除请求拒绝，上一版二进制保存在 `/root/nodesub-deploy-4443229.IQxNzg/nodesub-previous`。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`web/admin.html`、`web/admin.css`、`web/admin.js`、`README.md`、`memory/`、`docs/CHANGELOG.md`

- **Git 提交**：`444322999060554d98507aeb163712726c03a789 fix(admin): confirm node deletion in a dialog`

---

## [2026-12-01 14:27] 修复 Shadowrocket VMess 节点导入

- **需求/问题描述**：
  > 新增节点预览拒绝了带 WebSocket 查询参数的 VMess 分享链接。

- **实际实现的功能与改动**：
  - 新增对 Shadowrocket VMess 链接的解析，保留节点名称、服务器、凭据和 WebSocket 路径及 Host。可与 Base64 JSON 格式一起批量导入。
  - HTTP 回归测试先复现 400，修复后验证预览、保存、错误参数拒绝及两种订阅导出。Go 竞态测试、`go vet`、Linux amd64 构建和 Mihomo、Surge CLI 配置检查通过。

- **涉及文件**：
  - `nodes.go`、`admin_test.go`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`f48cf5d9af0c8db1cd1a67549d4e5108f9411c0a fix(vmess): import Shadowrocket share links`

---

## [2026-12-01 14:35] 修复公网管理入口尾斜杠

- **需求/问题描述**：
  > 公网 `/Happadmin/` 页面返回 404。

- **实际实现的功能与改动**：
  - `/Happadmin/` 的 GET 与 HEAD 返回 308，跳转至 `/Happadmin` 并保留查询参数。管理功能关闭时两种地址均返回 404，未注册的管理子路径仍返回 404。
  - HTTP 回归测试、Go 竞态测试、`go vet` 与 Linux amd64 构建通过。HK-AK 已发布，公网验证 308、可信 HTTPS 登录页及 Shadowrocket VMess 预览。上一版已备份至 `/root/nodesub-deploy-admin-slash.3ZnTrP/nodesub-previous`。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`f29624780ad22bf0375f2e36178a255ad6024824 fix(admin): redirect the trailing-slash entry`

---

## [2026-12-01 14:44] 使用 HappaConfig 作为默认 INI

- **需求/问题描述**：
  > 默认读取 `https://document.happanetwork.com/HappaConfig/HappaConfig.ini`。

- **实际实现的功能与改动**：
  - 订阅、下载和命令行在全局直链与方案 `rules` 都为空时读取 HappaConfig。设置页显示默认地址。
  - 使用真实远程 INI 生成两种格式，验证策略组和兜底规则，Mihomo 与 Surge 配置检查均通过。HTTP 回归测试、Go 竞态测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。

- **涉及文件**：
  - `app.go`、`admin.go`、`web/admin.html`、`app_test.go`、`admin_test.go`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`f8ca16a265871f3c106cafe0aa541fd2417ff3f5 feat: default to the HappaConfig INI`

---

## [2026-12-01 14:53] 在 HK-AK 部署 HappaConfig 默认 INI

- **需求/问题描述**：
  > 将新增 HappaConfig 默认 INI 的版本部署到 HK-AK。

- **实际实现的功能与改动**：
  - 从 `b53f5f2` 构建 Linux amd64 二进制，原子替换并核对安装文件的 SHA-256 `92b8742851cc3ebdde846008980f6da333b0ac91a453b1d9bd72f55717930999`。上一版保存在 `/root/nodesub-deploy-f8ca16a.U99Xbo/nodesub-previous`。现有方案继续使用其明确配置的 `rules`。
  - Go 竞态测试通过。应用和 Caddy 均处于运行状态，回环和公网健康检查、HTTPS 管理登录与设置页、已有订阅的 Mihomo 和 Surge 响应均通过。HK-AK 上无 `rules` 的测试方案从真实默认 INI 成功生成两种格式。

- **涉及文件**：
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`edcb961dbb6d7bc24d68dd7c5d616eba332efd55 docs: record HappaConfig deployment to HK-AK`

---

## [2026-12-01 23:58] 将根目录作为主界面并自动跳转 /login

- **需求/问题描述**：
  > 直接把根目录当成主界面吧 第一次打开时自动跳转/login

- **实际实现的功能与改动**：
  - 将管理控制台主界面直接挂载到根路径 `/`，未登录首次访问 `/` 返回 `303 See Other` 并跳转到 `/login`，已登录访问 `/` 直接渲染节点管理首页。
  - 将登录页独立至 `/login`（含 `GET /login`、`POST /login` 与 `GET /login/` 保留查询参数的 `308` 规范化重定向）；已登录访问 `/login` 自动跳回 `/`，退出登录（`POST /logout`）后跳转至 `/login?logged_out=1`。
  - 管理子路由与静态资源统一去除 `/Happadmin` 前缀（`/assets/{name}`、`/settings`、`/nodes/new`、`/nodes/preview`、`/nodes`、`/nodes/delete`、`/logout`、`/export`、`/download/{profile}/{target}`），同步更新 `web/admin.html`、`web/login.html` 与 `README.md`；旧 `/Happadmin` 及 `/admin` 路径均返回 `404`。
  - 一并提交 Anodized Relay Console 前端登录页与管理控制台界面重写（`web/admin.html`、`web/admin.css`、`web/admin.js`、`web/login.html`、`web/login.css`）。
  - 验证：`go test -race -count=1 -v .`（15 个测试全部通过）、`go vet ./...`、`node --check web/admin.js web/login.js`、`GOOS=linux GOARCH=amd64 go build` 通过，并启动本地 `nodesub serve` 实测未登录跳转、登录、主界面、已登录访问 `/login`、设置页、退出登录及旧路径 404 均符合预期。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`web/admin.html`、`web/admin.css`、`web/admin.js`、`web/login.html`、`web/login.css`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`92453e1c92e5c029357df86be4d9b65e92e14915 feat(web): serve console at root with /login redirect and refreshed UI`

---

## [2026-12-02 13:20] 点击节点查看详情

- **需求/问题描述**：
  > 点击节点显示详细信息。

- **实际实现的功能与改动**：
  - 点击节点行或使用键盘激活节点名称，在管理列表打开只读弹窗。Surge 来源显示代理配置行，其余来源显示 YAML。管理员点击后才请求对应节点的配置，详情响应禁止缓存，列表 HTML 不包含节点凭据。
  - 验证详情鉴权、传输参数、手动添加节点和已删除节点的 404 响应。使用本地浏览器验证鼠标与键盘打开、关闭后恢复焦点和独立的删除确认。
  - Go 竞态测试、`go vet`、JavaScript 语法检查和 Linux amd64 构建通过。

- **涉及文件**：
  - `admin.go`、`admin_test.go`、`web/admin.html`、`web/admin.js`、`web/admin.css`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`107774b81aeb758e58f9cd30d55383974787cf7a feat(admin): show node details on click`

---

## [2026-12-02 15:47] JSON 配置备份与恢复

- **需求/问题描述**：
  > 配置备份使用 JSON，并提供恢复功能。

- **实际实现的功能与改动**：
  - 管理员在设置页可下载 JSON，或上传备份并确认覆盖。备份包含方案、来源、手动节点、排除记录和全局分流设置。
  - 恢复复用管理员鉴权、跨源保护和配置校验，原子保存状态。恢复后立即更新订阅，重启后保留，CLI 读取相同配置。
  - Go 竞态测试、`go vet`、前端脚本语法检查与 Linux amd64 构建通过。本地运行二进制验证管理员会话、JSON 下载和上传，以及重启后的 Clash、Surge 订阅。

- **涉及文件**：
  - `backup.go`、`admin.go`、`admin_test.go`、`app.go`、`main.go`、`settings.go`、`web/admin.html`、`web/admin.css`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`dd5f692310e5f30dcd1196ea1c11f0edbdf3cb96 feat(admin): add JSON configuration backup and restore`

---

## [2026-12-02 15:52] 在 HK-AK 发布 JSON 备份与恢复

- **需求/问题描述**：
  > 将支持 JSON 备份与恢复的版本部署到 AK。

- **实际实现的功能与改动**：
  - 从 `6c92b7fa3e03a4150d388a3413eac3ebabf57a03` 构建 Linux amd64 二进制，原子替换并校验安装文件 SHA-256 `db196ba12bd44833adbf58326c5ff7197064735ef0b88ab90604037ee7b6c8b5`。上一版备份位于 `/root/nodesub-deploy-6c92b7f.4DM1IV/nodesub-previous`。
  - Go 竞态测试通过。AK 独立实例验证下载、恢复确认、实际恢复和重启后的 Clash、Surge 订阅。
  - 应用与 Caddy 正常运行，回环和可信公网 HTTPS 检查通过。公网验证管理员登录、设置页、JSON 附件、拒绝未确认的恢复及两种订阅。线上配置与状态文件的校验值与部署前一致。

- **涉及文件**：
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`ad0b162405508348ddb6d5ff6e03f1564a823e92 docs: record JSON backup deployment to HK-AK`

---

## [2026-12-02 15:59] GitHub CI 与自动发布

- **需求/问题描述**：
  > 配置 CI 和 GitHub Releases 自动发布。版本范围固定为 0.0.1 至 0.0.999，升版前需取得同意。

- **实际实现的功能与改动**：
  - 面向 `main` 的 PR 验证 Go 和 JavaScript。推送到 `main` 的非文档变更通过检查后，自动发布 Linux amd64、arm64 和 SHA-256 校验文件。
  - 从 `v0.0.1` 开始递增补丁版本，`v0.0.999` 发布后停止分配。重跑保留原提交的版本号。
  - 本地 Git 标签回归测试、Go 竞态测试、`go vet`、JavaScript 语法、示例命令及 Linux 双架构构建和校验通过。
  - [GitHub Actions 首轮运行](https://github.com/OyamaMeek/NodesSubManage/actions/runs/46837534025) 的验证和发布任务均通过。[v0.0.1](https://github.com/OyamaMeek/NodesSubManage/releases/tag/v0.0.1) 指向配置提交，校验文件与 GitHub 记录的两个二进制附件摘要一致。

- **涉及文件**：
  - `.github/workflows/ci.yml`、`.github/scripts/release-tag.sh`、`.github/scripts/release-tag-test.sh`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`112684abfcaa7170a8ab65af4550fe75e5431ae3 ci: automate tested GitHub releases`

---

## [2026-12-02 18:21] 首次启动管理员令牌与凭据设置

- **需求/问题描述**：
  > 首次启动时输出管理员令牌，之后可以在设置页修改账号和密码。

- **实际实现的功能与改动**：
  - 全新实例首次启动输出随机令牌。已有部署一次性导入 `NODESUB_ADMIN_TOKEN`，后续启动从独立的管理员状态文件读取凭据。
  - 管理员可在设置页使用当前密码修改用户名和密码。保存加盐密码哈希并使旧会话失效。JSON 配置恢复沿用当前管理员凭据。
  - Go 竞态测试、`go vet`、JavaScript 语法、Git 标签回归测试和 Linux amd64 构建通过。本地二进制验证首次输出、登录、改密、旧会话失效、JSON 恢复和重启，以及 Clash 和 Surge 订阅。

- **涉及文件**：
  - `admin_credentials.go`、`admin_credentials_test.go`、`admin.go`、`admin_test.go`、`app.go`、`main.go`、`settings.go`、`web/admin.html`、`web/login.html`、`web/login.js`、`deploy/nodesub.service`、`.gitignore`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`0de14158c33a907015b50800428bc985aed1d60d feat(admin): bootstrap and manage administrator credentials`

---

## [2026-12-02 18:49] 终端管理员密码重置

- **需求/问题描述**：
  > 输入 `nsm -manage` 打开终端管理菜单，直接重置面板密码，无需验证原密码。

- **实际实现的功能与改动**：
  - 增加编号菜单。状态路径默认匹配 systemd，也可通过 `-settings` 选择实例。停服后输入并确认新密码，终端不回显。
  - 复用密码校验和哈希，原子更新凭据并保留文件所有权。加锁防止服务运行期间写入，轮换会话密钥使旧会话失效。
  - 伪终端测试验证默认入口、取消、非法输入、运行中保护和实际重置。HTTP 测试验证新密码登录、旧密码及旧会话被拒绝、现有订阅可访问。Go 竞态测试、`go vet`、JavaScript 语法、Git 标签回归测试和 Linux 双架构构建通过。

- **涉及文件**：
  - `main.go`、`manage.go`、`manage_test.go`、`admin_credentials.go`、`settings.go`、`go.mod`、`go.sum`
  - `README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`e0b9b02c029cadc310db47b1094e1212bef49b28 feat(admin): add terminal password reset menu`

---

## [2026-12-02 19:00] 在 AK 部署 v0.0.3 管理菜单

- **需求/问题描述**：
  > 将支持 `nsm -manage` 和强制重置管理员密码的版本部署到 AK。

- **实际实现的功能与改动**：
  - 校验并安装 v0.0.3 Linux amd64 二进制，创建 `/usr/local/bin/nsm`，重启应用。上一版保存在 `/root/nodesub-deploy-v0.0.3.wTPalt/nodesub-previous`。
  - 回环和公网 HTTPS 健康、既有管理员登录、Clash 与 Surge 订阅验证通过。配置、设置、服务单元和环境文件的校验值与部署前一致。
  - 真实终端验证线上菜单和运行中保护。独立实例验证重置、隐藏输入、文件权限和所有权、新密码登录及旧会话失效。

- **涉及文件**：
  - AK 上的 `/usr/local/bin/nodesub`、`/usr/local/bin/nsm`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：部署版本 `e0b9b02c029cadc310db47b1094e1212bef49b28 feat(admin): add terminal password reset menu`

---

## [2026-12-02 19:08] 终端管理菜单显示状态并启停服务

- **需求/问题描述**：
  > 在终端管理菜单增加启动和停止服务，并显示当前运行状态。

- **实际实现的功能与改动**：
  - 默认菜单读取 systemd 的 `nodesub.service` 状态，支持启停并在每次返回菜单时刷新。重置密码成功后可以在同一菜单启动服务。
  - 伪终端覆盖缺少 systemd、重置后返回和自定义实例。Go 竞态测试、`go vet`、JavaScript 语法、Git 标签回归测试和 Linux 双架构构建通过。
  - 独立 systemd 实例验证未安装状态、启动、停止、再次启动和 HTTP 健康检查。
  - GitHub CI 检查和发布通过，已校验 `v0.0.4` Linux amd64 发行附件。[CI 结果](https://github.com/OyamaMeek/NodesSubManage/actions/runs/46868348764)、[发行附件](https://github.com/OyamaMeek/NodesSubManage/releases/tag/v0.0.4)

- **涉及文件**：
  - `manage.go`、`manage_test.go`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`97dd82a1c0c2d793420be86d8652be626c128b81 feat(cli): manage service lifecycle from terminal menu`

---

## [2026-12-02 20:18] 管理员密码最短长度调整为 8 个字符

- **需求/问题描述**：
  > 新密码至少 8 个字符。

- **实际实现的功能与改动**：
  - 网页设置和终端密码重置使用 8 字符的最短长度，网页表单和错误提示同步更新。
  - HTTP 和伪终端测试验证拒绝 7 个字符、接受 8 个字符并可重新登录。Go 竞态测试、`go vet`、JavaScript 语法检查、Git 标签测试和 Linux amd64、arm64 构建通过。

- **涉及文件**：
  - `admin_credentials.go`、`admin_credentials_test.go`、`manage_test.go`、`web/admin.html`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`94da3a82fc3c25f6f5e638954df587c567980b23 fix(admin): accept passwords with at least eight characters`

---

## [2026-12-02 20:19] 增加 Linux 一键安装脚本

- **需求/问题描述**：
  > 提供服务器上的一键安装脚本。

- **实际实现的功能与改动**：
  - 下载并校验适合当前架构的正式发布版，初始化默认订阅配置，安装终端管理命令和 systemd 服务。服务通过回环健康检查后启用开机启动。
  - 重复执行时保留现有二进制、配置、订阅令牌和管理员状态。README 记录安装、首登和远程访问步骤。
  - Bash 语法和参数检查、Go 竞态测试、`go vet`、JavaScript 语法检查、Git 标签回归测试、Linux 双架构构建和 v0.0.4 双架构发行附件 SHA-256 校验通过。
  - GitHub Actions 在 Linux amd64 的 systemd 环境验证首次安装、开机启动、管理员鉴权、节点导入、订阅导出和重跑后文件保留。[安装回归测试](https://github.com/OyamaMeek/NodesSubManage/actions/runs/46880163753/job/143456760655)

- **涉及文件**：
  - `install.sh`、`README.md`、`.github/scripts/install-test.sh`、`.github/workflows/ci.yml`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`5c649ebfe8a642a4e1c340fe429dc33b5746ae0a feat(deploy): add one-command Linux installer`

---

## [2026-12-02 20:24] 在 AK 部署 8 字符密码规则

- **需求/问题描述**：
  > 将管理员密码最短长度调整部署到 AK。

- **实际实现的功能与改动**：
  - GitHub CI 验证通过，发行上传失败。从提交 `b3eefd793dfc13dcf1e1165ee3e55aa06ffa7077` 构建并安装 Linux amd64 二进制，核对构建、上传、安装文件和运行进程的 SHA-256。[GitHub Actions 结果](https://github.com/OyamaMeek/NodesSubManage/actions/runs/46879944060)
  - AK 独立实例验证网页和终端均拒绝 7 个字符、接受 8 个字符并可重新登录。部署后服务恢复运行，回环和公网 HTTPS 健康检查、原管理员登录、设置页及 Clash、Surge 订阅通过。
  - 配置、状态和凭据文件校验值一致。v0.0.4 二进制备份位于 `/root/nodesub-deploy-password.aAfc1q/nodesub-previous`。

- **涉及文件**：
  - AK 上的 `/usr/local/bin/nodesub`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`6081cb12267652597d8e212472b82ad2beb19319 docs(deploy): record AK password policy rollout`

---

## [2026-12-02 22:22] 强制重置管理员密码时自动停服并恢复运行

- **需求/问题描述**：
  > 强制重置管理员密码时自动先停止服务，修改完再继续。

- **实际实现的功能与改动**：
  - 在 `nsm -manage` 默认服务菜单选择强制重置管理员密码时，先查询 `nodesub.service` 状态；处于 `active`、`activating` 或 `reloading` 时自动停止服务再重置密码，释放凭据文件独占锁后自动重新启动服务。
  - 密码校验失败、锁冲突、用户按 `Ctrl+C`/`Ctrl+D` 取消或进程收到 `SIGTERM` 中断时，同样在释放锁后自动恢复启动已停止的服务；同时通过 `unix.Poll` 与唤醒管道支持中断等待输入，并避免密码输入中断后重绘多余菜单提示符。
  - 服务原本已停止、故障、停止中、未安装、systemd 不可用以及自定义 `-settings` 实例不触发默认服务启停，保留原有提示与运行中互斥保护；同步更新 `README.md`。
  - 伪终端回归测试覆盖修改前运行中拦截，以及修改后运行中重置成功、失败与取消自动恢复、原本已停止不自动启动、停服失败中止、重启失败提示及自定义实例隔离。`go test -race -count=1 .`、`go vet ./...`、`node --check web/admin.js web/login.js`、发布标签测试及 Linux `amd64`/`arm64` 构建均通过。

- **涉及文件**：
  - `manage.go`、`manage_test.go`、`go.mod`、`README.md`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`3e07bea17ec57c313b4a94394ccb8ef5f31503b7 feat(cli): stop and restart service during password reset`

---

## [2026-12-02 23:44] 管理页节点分组与按组下载

- **需求/问题描述**：
  > 增加节点分组和筛选。新增节点默认归入 `default`，可以新建分组，下载配置时可以选择要包含的分组。

- **实际实现的功能与改动**：
  - 各订阅方案提供独立分组。新增节点可在预览页选组或创建分组。管理页支持筛选、移动节点、改名及删除分组，删除分组后成员回到 `default`。
  - Clash 和 Surge 下载默认选择所有分组，也可按勾选的分组生成配置。JSON 备份与恢复保存节点分组和归属。
  - Go 竞态测试、`go vet`、JavaScript 语法检查及 Linux amd64、arm64 构建通过。通过本地浏览器验证默认选组、新建分组、列表筛选、移动弹窗及两种配置的附件响应。单独验证仅包含本次改动的暂存源码。

- **涉及文件**：
  - `admin.go`、`app.go`、`backup.go`、`main.go`、`node_groups.go`、`node_groups_test.go`、`nodes.go`、`settings.go`
  - `web/admin.html`、`web/admin.css`、`web/admin.js`、`README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`13293e6ac69aa903b545d0435dfef5096b72c9d0 feat(admin): group nodes and filter configuration downloads`

---

## [2026-12-03 00:32] 内置订阅默认关闭

- **需求/问题描述**：
  > 将内置订阅设为默认关闭，由管理员在设置中启用。

- **实际实现的功能与改动**：
  - 设置页可启用和关闭内置订阅。关闭时隐藏订阅链接，自动识别和指定格式的订阅请求均返回 404。管理员可继续下载配置。
  - 开关随状态文件和 JSON 备份保存。已有状态和备份缺少开关时按关闭处理。
  - 全量 Go 竞态测试、Go 静态检查、JavaScript 语法检查、发布标签测试及 Linux amd64、arm64 构建通过。仅包含本次改动的源码通过全量 Go 测试，并使用本地二进制验证了网页登录、配置下载、启用、重启和关闭。安装脚本在 macOS 上验证语法。

- **涉及文件**：
  - `admin.go`、`app.go`、`settings.go`、`web/admin.html`
  - `subscription_test.go`、`admin_credentials_test.go`、`admin_test.go`、`app_test.go`、`manage_test.go`、`node_groups_test.go`、`.github/scripts/install-test.sh`
  - `README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`b885ca014cf30714eaf3114b8102b02ed947cdd6 feat(admin): require opt-in for built-in subscriptions`

---

## [2026-12-03 01:32] 在 HK-AK 部署节点分组

- **需求/问题描述**：
  > 将节点分组和按组选取 Clash、Surge 配置下载部署到 AK。

- **实际实现的功能与改动**：
  - 以 `d85a006` 为基准，纳入 AK 已上线的 INI 底板源码构建 Linux amd64。源码快照通过全量 Go 测试与 `go vet`。INI 源码补丁 SHA-256 为 `e2c94d691476c339fe3a8b39ae40d786e7a40bb2b92a9b09d572af0e2f6b2a46`。
  - 在 AK 的独立回环实例验证默认组、导入时创建分组、列表筛选、Clash 和 Surge 按组下载、完整订阅、重启持久化及 JSON 备份。
  - 原子更新 `/usr/local/bin/nodesub` 并重启 `nodesub.service`。已安装和运行中的二进制 SHA-256 均为 `97e9a1a615c7f7c661aa76224114853d6e3729e01ab3ff72c48b4968d7f8c122`。旧版备份位于 `/root/nodesub-deploy-groups.ceIUhw/nodesub-previous`。
  - 正式环境回环和公网 HTTPS 健康检查通过，分组入口匿名访问返回 `401`，原有两种订阅返回 `200` 并保留 INI 底板结构。部署前后配置、节点状态和管理员凭据的校验值一致。

- **涉及文件**：
  - HK-AK 上的 `/usr/local/bin/nodesub`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`173205efb70aaacf7f522117494164c45d779a57 docs(deploy): record AK node grouping rollout`

---

## [2026-12-03 16:33] 新增节点预览改名

- 在新增节点预览中逐行修改名称，留空保留原名。保存后的节点列表和订阅配置使用新名称。
- 支持在解析前选择节点分组。Clash 和 Surge 配置下载分别命名为 `index.yaml` 和 `index.conf`。

---

## [2026-12-03 19:49] 节点详情编辑与编号文件夹

- **需求/问题描述**：
  > 在节点详情修改配置，将名称只差末尾编号的节点放进可展开的文件夹。

- **实际实现的功能与改动**：
  - 详情支持保存 YAML 或 Surge 节点配置。列表、订阅和备份使用保存后的配置。
  - 同分组且名称前缀相同的编号节点可以展开、收起，并逐个查看和操作。
  - Go 测试、`go vet`、JavaScript 语法检查及隔离实例的浏览器操作验证通过。

- **涉及文件**：
  - `admin.go`、`app.go`、`backup.go`、`node_edit.go`、`node_edit_test.go`、`nodes.go`、`settings.go`、`web/admin.*`

- **Git 提交**：`a236fde207a627e7080a00915469a43b008edb8a feat: edit node details and fold numbered nodes`

---

## [2026-12-03 19:59] 部署节点详情编辑与编号文件夹

- **需求/问题描述**：
  > 部署节点详情编辑和编号文件夹。

- **实际实现的功能与改动**：
  - Linux amd64 候选版本通过 39 项 Go 测试，并使用隔离实例验证节点详情、输入校验和 Clash、Surge 导出。
  - 正式服务完成切换。健康检查、管理鉴权、订阅状态和已有配置、状态完整性检查通过。

- **涉及文件**：
  - `docs/CHANGELOG.md`

- **Git 提交**：`ba8ef71bacbb02b95e344adf4833307999b254ca docs(deploy): record node details rollout`

---

## [2026-12-03 20:18] 面板一键更新与 INI 底板

- **需求/问题描述**：
  > 管理员从设置页更新到 GitHub 最新正式版，并保留生产环境使用的 INI 底板导出。

- **实际实现的功能与改动**：
  - 设置页显示版本和更新结果。更新服务校验发布包，替换程序并验证服务健康，失败时恢复旧版。
  - Clash 和 Surge 导出支持 Subconverter INI 底板及 `[template]` 变量。
  - Go 竞态测试、脚本语法检查及 Linux 双架构构建通过。GitHub Actions 验证了真实发布包升级、启动失败后回滚和原有数据完整性。
  - `v0.0.10` 在正式 Linux 实例完成升级验证。检查了运行版本、管理鉴权、配置完整性和 Clash、Surge 的 INI 底板导出。

- **涉及文件**：
  - 管理页、安装脚本、发布工作流、`routing.go` 和 `export.go`。

- **Git 提交**：`9efb0aac4b317de4a8663180d9f871268dd3fdd6 feat: add panel updates and INI rule bases`

---

## [2026-12-03 21:12] 修复 Trojan WebSocket 分享链接导入

- **需求/问题描述**：
  > 新增节点预览无法解析含 `obfs-local` WebSocket 参数的 Trojan 分享链接。

- **实际实现的功能与改动**：
  - 接受插件值里的原始分号和百分号编码，转换为 WebSocket 传输并保留 TLS SNI、Host 和带查询参数的请求路径。
  - 管理 HTTP 回归测试覆盖批量预览、保存、重新加载以及 Clash 和 Surge 导出。Mihomo 配置校验通过。
  - 全量 Go 测试及竞态测试、`go vet ./...`、本机及 Linux amd64 构建通过。

- **涉及文件**：
  - `nodes.go`、`node_import_test.go`、`memory/`、`docs/CHANGELOG.md`

- **Git 提交**：`ec82583faa8353f7f87e9b98e2be711f1e9d371e fix: import Trojan WebSocket share links`

---


## [2026-12-03 21:31] 修复配置下载并为导出节点添加国旗

- **需求/问题描述**：
  > Clash 下载出现 HTML 文件名，Surge 要按日期命名，节点名字需要国旗，并复查 Surge VLESS。

- **实际实现的功能与改动**：
  - 管理页从带扩展名的路径下载 Clash 的 `index.yaml` 和按台北日期命名的 Surge 配置。
  - 两种导出为可识别的名称添加国旗，保留源节点、已有国旗及策略匹配，并改写显式策略引用。
  - Chrome 型指纹的 VLESS REALITY 采用 Surge 的默认握手，使用 Mac 6.12 支持的配置参数。
  - Go 全量测试、竞态测试、`go vet`、Chromium 实际下载和 Linux amd64 构建通过。AK 上以正式设置副本导出的两种配置分别通过 Mihomo 和 Surge Mac CLI 校验。
  - AK 的 Mihomo 实例使用导出的 `🇯🇵 JP-Sakura` 发起真实请求，返回 HTTP 204。Surge 验证覆盖配置解析。
  - 21:40 在 AK 部署 GitHub 正式版 `v0.0.12`。安装文件与运行进程匹配正式包 SHA-256，公网 HTTPS 与回环健康检查通过，生产配置及凭据校验值一致。已认证下载在使用正式设置副本的 AK 隔离实例验证。
  - AK 回退程序位于 `/root/nodesub-deploy-export.3h0k7b/nodesub-previous`。

- **涉及文件**：
  - `admin.go`、`surge.go`、`export.go`、`node_flags.go`、`web/admin.html`、相应测试和 `README.md`。

- **Git 提交**：`6e56f4d2764064bfa159a4e4d387ac819f5fa7bb fix: correct client exports and decorate node names`

---


## [2026-12-03 21:46] Clash 配置使用 index.html 文件名

- **需求/问题描述**：
  > Clash 配置下载的目标文件名是 `index.html`。

- **实际实现的功能与改动**：
  - 管理页链接和附件名使用 `index.html`。Clash 配置正文和响应媒体类型使用 YAML，旧下载链接可继续使用。
  - 回归测试复现旧链接名称并通过修复后检查。全量 Go 测试、`go vet`、Linux amd64 构建通过。Chromium 实际保存 `index.html` 和 `261203.conf`，Mihomo 直接通过 `index.html` 的配置检查。
  - GitHub Actions 的竞态测试、Linux 安装及更新检查通过，`v0.0.13` 发布包通过 SHA-256 校验。
  - AK 公网服务健康。SSH 在握手前关闭，面板更新等待管理员登录，部署待完成。

- **涉及文件**：
  - `admin.go`、`web/admin.html`、`admin_test.go`、`node_groups_test.go`、`README.md`。

- **Git 提交**：`94fedf4cd1d84e07f63ef8f49870979252c55a6d fix: name Clash download index.html`

---

## [2026-12-04 09:47] 隐藏无节点的策略组

- **需求/问题描述**：
  > 自动隐藏没有节点的地区策略组。

- **实际实现的功能与改动**：
  - Surge 和 Clash 导出省略没有可用成员的策略组，并从其他策略组的选项中移除相关引用。
  - 直接引用空组的规则继续走 `DIRECT`，节点链式代理省略指向空组的前置代理。地区重新有可用节点后自动恢复。
  - 全量 Go 测试及竞态测试、`go vet`、本机与 Linux amd64 构建通过。CLI 回归测试覆盖 INI 生成规则、两种底板、客户端兼容性及地区恢复。只含 JP 地区与无匹配地区的配置均通过 Surge CLI 和 Mihomo 校验。

- **涉及文件**：
  - `export.go`、`surge.go`、`export_groups_test.go`、`docs/CHANGELOG.md`。

- **Git 提交**：`f272df308953cb2a77202160cb61099e35dd2adc fix: hide empty proxy groups in subscriptions`，已推送到 `main`。

---

## [2026-12-04 12:48] 节点文件夹和操作菜单

- **需求/问题描述**：
  > 推送已部署的节点文件夹和操作菜单改动。

- **实际实现的功能与改动**：
  - 管理页按名称前两段自动归类节点，并允许在「操作」菜单中手动修改所属文件夹。文件夹归属随设置保存，并支持 JSON 备份和恢复。
  - 全量 Go 测试、`go vet`、前端脚本语法检查和 Linux amd64 构建通过。构建结果与部署候选一致。

- **涉及文件**：
  - `admin.go`、`backup.go`、`node_edit_test.go`、`node_folders.go`、`node_folders_test.go`、`settings.go`
  - `web/admin.css`、`web/admin.html`、`web/admin.js`、`docs/CHANGELOG.md`

- **Git 提交**：`de1e2a8fdcc44dd07c272eab375f07c03d1a0f59 feat(admin): add editable node folders and row actions`

---

## [2026-12-04 13:43] 将分组移入节点操作菜单

- **需求/问题描述**
  > 在节点行的「操作」菜单中提供「分组」入口。

- **实际实现的功能与改动**
  - 从「操作 → 分组」打开分组弹窗。退出弹窗后焦点回到该行的「操作」按钮。
  - 发布检出通过 Go 全量测试、`go vet`、本机构建、JavaScript 语法检查和 Chromium 交互验证。
  - GitHub Actions `47276019785` 通过并发布 `v0.0.16`。HK-AK 使用正式设置副本验证分组保存、文件夹和 Clash、Surge 下载后完成升级。切换后的服务健康、访问控制和配置完整性检查通过。

- **涉及文件**
  - `web/admin.html`、`web/admin.js`、`web/admin.css`、`node_folders_test.go`、`README.md`、`docs/CHANGELOG.md`

- **Git 提交** `e46366329b9506e010a2fe238edc539107f5c11a fix(admin): move grouping into node actions`。

---

## [2026-12-05 14:39] 为 JP-Sakura 节点配置专用测速地址

- **需求/问题描述**
  > Surge 导出为名称含 `JP-Sakura` 或属于 `JP-Sakura` 文件夹的节点配置 Google 的测速地址。

- **实际实现的功能与改动**
  - Surge 下载和订阅为匹配节点写入 `test-url=https://www.gstatic.com/generate_204`，并替换这些节点原有的 `test-url`。
  - HTTP 回归测试覆盖名称匹配、手动归属、已有测速地址及 Clash 输出。生成的配置通过 Surge CLI 校验，Go 全量测试和竞态测试、`go vet ./...` 及 macOS、Linux amd64 构建通过。

- **涉及文件**
  - `app.go`、`nodes.go`、`surge.go`、`surge_test_url_test.go`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交** `94704d4cb7afef96fc62a24cf4ee2ece9697f1fa fix(surge): set JP-Sakura node test URL`，已推送至 `origin/main`。

---

## [2026-12-05 15:24] 在 HK-AK 部署 JP-Sakura 测速配置

- **需求/问题描述**
  > 将 JP-Sakura 节点专用测速配置部署到 HK-AK。

- **实际实现的功能与改动**
  - GitHub Actions `47490376218` 通过并发布 `v0.0.17`。在 HK-AK 正式设置副本通过 Clash、Surge 下载验证，测试节点移入 `JP-Sakura` 后获得专用地址，移出后恢复。
  - HK-AK 从 `v0.0.16` 切换至 `v0.0.17`。安装与运行程序 SHA-256 均为 `d1444fbe3ced6abb4c9bab9d4cfd5a7686289b8ae73c1ae2b8a21cd94304ca3d`。
  - 回环和公网健康检查通过，匿名 Surge 下载返回 `401`，配置、状态及凭据校验值一致。正式导出当前有 0 个匹配节点。上一版保存在 `/root/nodesub-sakura-release.ubvwutiD/nodesub-previous`。

- **涉及文件**
  - HK-AK 的 `/usr/local/bin/nodesub`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交** `75e752b622f6d6880c579931787e6e37ac4a5de6 docs(deploy): record JP-Sakura rollout`。

---

## [2026-12-09 20:19] 节点列表直接拖拽排序、复制链接、Surge 测速地址与标签页图标

- **需求/问题描述**
  > 支持设置导出的排序并直接在节点列表左侧拖动排序（拖近边缘时自动滚动，去掉独立排序按钮），同时纳入此前已上线验证的复制节点分享链接、单节点 Surge 测速地址、全部 Sakura 测速规则及浏览器标签页图标。

- **实际实现的功能与改动**
  - 新增 `node_sort.go`、`node_sort_test.go` 与 `POST /nodes/sort`：按订阅方案持久化排序设置（`settings.NodeSort`），默认按添加顺序排列；主节点列表左侧新增 `⋮⋮` 拖动手柄，支持文件夹整块拖动、独立节点拖动与文件夹成员拖动，基于 Pointer Events 与 `requestAnimationFrame` 实现接近视口顶部/底部自动平滑滚动，松手后通过 `fetch` 异步保存并同步生效于节点列表、Clash/Surge 下载、内置订阅和 CLI 导出。
  - 新增 `node_link.go`、`node_link_test.go` 与 `GET /nodes/link/{profile}/{source}/{key}`，支持按需复制各主流协议分享链接且列表 HTML 不暴露凭据；新增 `node_surge_test_url.go`、`POST /nodes/surge-test-url` 及全部 Sakura 节点/文件夹测速地址匹配。
  - 新增管理页与登录页浏览器标签页图标（`web/favicon.svg`、`web/favicon.ico`）。
  - 全部设置纳入校验、并发深拷贝、删除清理和 JSON 备份导出/恢复（兼容旧备份）。发布检出通过 `node --check web/admin.js web/login.js`、`go vet ./...`、定向竞态测试与全量 `go test -count=1 ./...`，并已在 HK-AK 完成隔离验证与正式切换（`v0.0.17+ak.20261209.drag`，SHA-256 `5cbb381276a27a8c9475f339297f324d2a04fb73faea2854351dbb6bfedd2573`）。

- **涉及文件**
  - `node_sort.go`、`node_sort_test.go`、`node_link.go`、`node_link_test.go`、`node_surge_test_url.go`、`surge_test_url_test.go`
  - `admin.go`、`admin_test.go`、`app.go`、`backup.go`、`node_flags.go`、`node_folders_test.go`、`nodes.go`、`settings.go`、`surge.go`
  - `web/admin.html`、`web/admin.js`、`web/admin.css`、`web/login.html`、`web/favicon.svg`、`web/favicon.ico`
  - `README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

---

## [2026-12-27 16:20] 修复 Surge 导出 IPv6 节点时的 hostname 错误

- **需求/问题描述**
  > Surge 拒绝导入主机字段包含方括号的 IPv6 节点。

- **实际实现的功能与改动**
  - 从分享链接和 Clash 转换节点或重新导出原生 Surge 节点时，主机字段直接写入 IPv6 地址，端口单独保留。源节点与分享链接格式保持不变。
  - 用示例 SS 2022 节点复现错误，修复后 CLI 导出通过 `surge-cli --check`，Clash 导出逐字节一致。Go 全量测试、`go test -race -count=1 ./...`、`go vet ./...`、macOS 和 Linux amd64、arm64 构建通过。

- **涉及文件**
  - `surge.go`、`app_test.go`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`8d7d048c27e1dd182160896ffb92bcedb44165fe fix(surge): export IPv6 proxy hosts without brackets`

---

## [2026-12-27 16:33] 调整 CI 全量竞态测试时限

- **需求/问题描述**
  > Surge 修复的 CI 运行 `52080698650` 在 600 秒触发 Go 测试超时。本机全量竞态测试耗时 599.538 秒。

- **实际实现的功能与改动**
  - 将 CI 的 Go 测试时限设置为 20 分钟，保留全部测试、竞态检查和单次执行设置。
  - 工作流 YAML 校验和本机定向竞态测试通过。GitHub Actions 运行 `52082083922` 的安装测试、全量竞态测试、静态检查、构建和发布均通过，已核对 `v0.0.18` 指向本次提交。

- **涉及文件**
  - `.github/workflows/ci.yml`、`docs/CHANGELOG.md`

- **Git 提交**：`391f9655e0e120f2bfa9b76358478a84277f02be chore(ci): allow 20 minutes for Go race tests`

---

## [2027-01-01 15:38] 从订阅网址和 Surge 配置文件导入节点

- **需求/问题描述**
  > 在新增节点时支持导入订阅和 Surge 配置文件，保存订阅网址并跟随上游更新，在 HK-AK 验证。

- **实际实现的功能与改动**
  - 增加订阅地址和文件上传入口。确认订阅后按方案保留网址，读取列表、详情及生成配置时获取上游节点，新成员继承所选分组。支持确认移除失效订阅。
  - 从 Surge 文件提取 `[Proxy]` 节点，保留原生参数。预览改名同步更新前置代理引用，节点可独立编辑或删除。两种来源均支持 JSON 备份恢复。
  - 校验重复来源、内置订阅循环引用、混合表单及预览数据。列表和预览隐藏订阅令牌与节点密码。
  - 23 项离线竞态测试、`go vet`、前端脚本语法检查及 Linux amd64、Linux arm64、macOS arm64 构建通过。
  - HK-AK 上 10 项定向测试和独立实例导入流程通过。修改上游、重启后，下载文件、内置订阅正文与 CLI 输出一致。Surge 离线校验器接受原文件和重新导出的配置，HK-AK 的 Mihomo v1.19.34 确认 Clash 配置有效。
  - GitHub Actions `53108309384` 通过安装更新测试、全量 Go 竞态测试、静态检查、构建和发布。`v0.0.19` 指向本次功能提交，已核对 Linux amd64 与 arm64 发布文件的 SHA-256。

- **涉及文件**
  - `admin.go`、`app.go`、`backup.go`、`settings.go`、`nodes.go`、`surge.go`
  - `node_edit.go`、`node_groups.go`、`node_import.go`、`node_subscription.go`
  - `node_subscription_test.go`、`node_surge_import_test.go`、`web/admin.html`、`web/admin.css`
  - `README.md`、`memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`a2789ab432666c96e9d7fbafb994197ea0a18dea feat(admin): import live subscriptions and Surge profiles`

---

## [2027-01-01 16:14] 直接粘贴 Surge [Proxy] 配置

- **需求/问题描述**
  > 在节点导入中支持 `[Proxy]` 格式。

- **实际实现的功能与改动**
  - 「新增节点 → 分享链接 / [Proxy]」接受完整 Surge 配置、单独的 `[Proxy]` 段和无段标题的代理行。文件和订阅也支持代理行，订阅可使用 Base64 编码。
  - 复用原生节点解析与加密预览，返回修改时显示改名后的单个代理段，保留前置代理引用。分享链接继续显示去重数量，配置文本显示非空行数。
  - HK-AK 的 7 项定向测试、25 项离线竞态测试、`go vet`、前端脚本语法检查和 Linux amd64、Linux arm64、macOS arm64 构建通过。
  - HK-AK 独立实例验证了粘贴、预览、改名、返回修改、重复保存、订阅更新、重启及备份恢复。下载、内置订阅正文和 CLI 导出一致。Surge 离线检查和 Mihomo 校验均通过。
  - GitHub Actions `53111893986` 的安装更新、全量 Go 竞态测试、静态检查、构建和发布均通过。已核对 `v0.0.20` 标签、Linux amd64 与 arm64 二进制文件及 `SHA256SUMS`。

- **涉及文件**
  - `admin.go`、`node_import.go`、`nodes.go`、`surge.go`、`node_surge_import_test.go`
  - `web/admin.html`、`web/admin.js`、`README.md`
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`95008640070726b9481c9eaf3c90be7067b77499 feat(admin): accept pasted Surge proxy sections and standalone rows`

---

## [2027-01-01 16:46] HK-AK 磁盘清理与 v0.0.20 升级

- **需求/问题描述**
  > 清理 HK-AK 的磁盘空间，然后升级到 v0.0.20。

- **实际实现的功能与改动**
  - 清理 APT 缓存和 36 个已核实的重复部署副本及测试产物，保留全部 26 份历史回滚程序。根分区使用率从 100% 降至 85%，可用空间从约 6 MiB 增至 753 MiB，升级后约为 738 MiB。
  - 核对 Linux amd64 发行包和校验清单，备份并校验原程序、配置和状态。将正式服务从 `v0.0.18` 原子切换到 `v0.0.20`，反向代理持续运行。
  - 隔离实例通过 Surge `[Proxy]` 粘贴、文件导入、订阅更新、分组筛选、重启与备份恢复测试。新旧程序按原配置生成的 Surge 和 Clash 导出摘要分别一致。
  - 运行进程与发布包摘要一致，14 个配置、状态及服务文件内容未变。回环与公网 HTTPS 健康检查通过，登录页返回 200，匿名访问新增节点返回 401。复查时服务未异常重启，未发现本次启动的错误级别日志。

- **涉及文件**
  - `memory/plan.md`、`memory/progress.md`、`memory/verify.md`、`docs/CHANGELOG.md`

- **Git 提交**：`7b0c339bce1552d71c2a1f534f3a22a340830d45 docs(ops): record HK-AK cleanup and v0.0.20 upgrade`

---
