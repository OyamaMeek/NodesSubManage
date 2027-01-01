# NodesSubManage

用 Go 合并多个代理订阅和单节点，按 Subconverter INI 生成 Mihomo（Clash Meta）和 Surge 配置。一个配置文件可以定义多个订阅方案，每个方案可以复用来源、选择自己的分流文件并配置独立订阅令牌。

## 一键安装

在使用 systemd 的 Linux amd64 或 arm64 服务器上运行。脚本需要 root 权限，以及 `curl`、`openssl`、`flock` 和 `sha256sum`。

```sh
curl -fsSL https://raw.githubusercontent.com/OyamaMeek/NodesSubManage/main/install.sh -o install.sh && sudo bash install.sh
```

脚本下载并校验 GitHub 最新正式版的二进制，创建默认订阅方案，安装并启用 `nodesub.service`，同时提供 `sudo nsm -manage`。重复运行会保留已安装的二进制、配置、订阅令牌和管理员凭据。

管理面板监听服务器的 `127.0.0.1:18989`。从本机访问时，先按[远程访问说明](#从本机访问远程设置页)建立 SSH 端口转发，再打开 `http://127.0.0.1:18989/`。首次登录用户名是 `admin`，初始密码在服务器上查询。

```sh
sudo journalctl -u nodesub.service -g 'Initial administrator token:'
```

登录后，在「新增节点」中添加节点。需要客户端自动更新时，在「设置 → 订阅链接」启用内置订阅并复制地址。需要公网 HTTPS 时，按[反向代理说明](#公网-https-反向代理)配置。

## 使用

```sh
go build -o nodesub .
./nodesub list -config examples/profiles.yaml
./nodesub convert -config examples/profiles.yaml -profile demo -target clash > demo.yaml
./nodesub convert -config examples/profiles.yaml -profile demo -target surge > demo.conf
```

示例使用文档专用地址和示例凭据。复制 `examples` 后将来源改为自己的本地文件、订阅 URL 或节点链接。

```yaml
sources:
  provider:
    url: https://subscription.example.net/my-subscription
  manual:
    file: nodes.txt
profiles:
  home:
    sources:
      - name: provider
      - name: manual
    rules: routing.ini
    token_env: NODESUB_HOME_TOKEN
```

来源条目也可以直接写在 `profiles.<name>.sources` 下，每条指定 `url`、`file`、`node` 之一。可附加 `name` 供 `!!GROUP=` 匹配。相对路径以配置文件所在目录为基准。订阅来源支持分享链接、Base64 节点列表、Clash YAML 的 `proxies` 和 Surge 的 `[Proxy]`。

## 下载与版本

从 [GitHub Releases](https://github.com/OyamaMeek/NodesSubManage/releases) 下载适用于 Linux amd64 或 arm64 的 `nodesub` 二进制和同一版本的 `SHA256SUMS`。下载后可用 `sha256sum --ignore-missing -c SHA256SUMS` 校验，再用 `chmod +x` 添加执行权限。

面向 `main` 的 PR 运行测试、静态检查和构建。推送到 `main` 的非文档变更通过同样的检查后自动发布。版本从 `0.0.1` 逐次递增，到 `0.0.999` 停止。变更主版本号、次版本号或发布范围须经项目所有者同意。

### 面板一键更新

在通过一键安装脚本配置的 Linux systemd 实例中，登录后打开「设置 → 程序更新」，点击「一键更新」。面板会显示当前版本和更新结果。更新服务下载并校验 GitHub 最新正式版，替换程序并短暂重启 `nodesub.service`。新版本健康检查失败时会恢复上一版。查看更新详情可运行 `sudo journalctl -u nodesub-update.service -n 50`。

使用旧版安装脚本的标准 systemd 实例，先重新运行新版安装脚本启用更新服务，再执行一次 `sudo systemctl start nodesub-update.service`，将旧版升级到支持面板更新的版本。可用 `nodesub version` 查看正式版版本号。手动运行或使用自定义路径、端口的实例按上文的发布包流程更新。

## 订阅服务

```sh
export NODESUB_DEMO_TOKEN="$(openssl rand -hex 32)"
./nodesub serve -config examples/profiles.yaml -listen 127.0.0.1:18989
```

健康检查为 `GET /healthz`。内置订阅默认关闭，升级后缺少开关记录的实例也需要在「设置 → 订阅链接」点击「启用内置订阅」。关闭时，已发出的订阅地址返回 `404`，管理员仍可在首页下载配置。

启用后，客户端可以使用同一个 `/sub/demo?token=<订阅令牌>` 地址。服务按照 User-Agent 为 Surge 返回 `.conf`，为 Clash、Mihomo 及未识别的客户端返回 YAML。也可以显式使用 `/sub/demo/clash` 或 `/sub/demo/surge`。订阅地址均支持查询参数 `token` 和 `Authorization: Bearer <订阅令牌>`。通过 URL 令牌订阅的 Surge 配置会附上固定为 Surge 格式的更新地址。

全新实例首次启动时会输出一行 `Initial administrator token: …`。打开 `/`，进入 `/login` 后，用用户名 `admin` 和这枚令牌登录。重启时沿用已保存的凭据。已有部署升级时会一次性导入原 `NODESUB_ADMIN_TOKEN`，请用原令牌重新登录。

在「设置 → 管理员账号」输入当前密码，即可单独修改用户名、密码，或同时修改两项。保存后，已登录的会话失效，使用更新后的凭据重新登录。管理接口也支持使用当前凭据进行 HTTP Basic Auth。网页登录会创建有效期为 24 小时的签名 `HttpOnly` Cookie。

在管理首页点击「新增节点」，选择导入方式和分组。只有一个订阅方案时自动使用该方案。分组默认选中 `default`，预览时可调整或新建分组，确认保存后生效。

- **分享链接 / [Proxy]**  每行粘贴一条分享链接，或直接粘贴 Surge 配置。可以粘贴完整的 `[Proxy]` 段，也可以只粘贴代理行。预览时可改名，返回修改时保留改名后的节点和前置代理引用。

  ```ini
  [Proxy]
  香港 = trojan, hk.example.com, 443, password=example
  日本 = snell, jp.example.com, 443, psk=example, version=4
  ```

- **导入订阅**  填写 HTTP(S) 订阅地址，可选填名称。支持 Surge `[Proxy]`、Clash YAML 和分享链接列表。Surge 节点和分享链接列表也支持 Base64 编码。保存后会保留网址，每次加载节点列表、下载配置、请求内置订阅或执行 CLI 转换时重新获取上游内容。新增节点自动加入所选分组。上游无法读取时，首页会提示该来源异常，生成配置会失败。可在首页「已导入订阅」中确认移除该来源及其节点。
- **Surge 配置文件**  上传不超过 16 MiB 的 UTF-8 配置文件。只导入 `[Proxy]` 中支持的节点，保留原生参数，可在预览时改名。文件中的托管链接、策略组、规则和脚本不会导入。保存后可单独编辑或删除节点，文件不会自动更新。

在首页按分组筛选，或选择节点右侧的「操作 → 分组」，调整节点归属。使用「管理分组」创建、改名或删除分组，删除分组后成员回到 `default`。节点列表默认按添加顺序排列，拖动每行左侧的拖动手柄（`⋮⋮`）即可直接调整文件夹、独立节点或文件夹内成员的顺序（拖近页面顶部或底部时自动滚动），松手后自动保存并同步生效于节点列表、Clash 与 Surge 下载、内置订阅以及 CLI 导出，且随 JSON 备份保存。点击节点右侧的「操作 → 复制链接」可按节点当前有效配置导出并复制分享链接（支持标准 V2RayN `vmess://`、VLESS、Trojan、Shadowsocks、Snell、Hysteria2、TUIC、AnyTLS、HTTP 与 SOCKS5，剪贴板受限时提供手动复制弹窗）。点击「操作 → Surge 测速地址」可为单个节点设置专属 HTTP/HTTPS `test-url` 或留空恢复默认（优先级高于 Sakura 自动规则与原生节点配置，仅影响 Surge 导出并随 JSON 备份保存）。在「导出」菜单勾选要包含的分组，再下载 Clash 的 `index.html`（YAML 格式）或按台北日期命名的 Surge 配置，例如 `261203.conf`。菜单默认包含全部分组，订阅链接继续提供完整配置。导出和订阅中的节点按名称识别国家或地区，并在节点名前加国旗，例如 `🇯🇵 JP-GreenCloud-1`。

选择节点右侧的「操作 → 删除」，在列表弹窗确认后从当前订阅方案移除该节点。文件和外部订阅仍可供其他方案使用，JSON 备份会保留当前方案的排除记录。分流规则直接引用已删除节点时，该规则使用 `REJECT`。当前方案没有节点时，添加节点后即可重新导出。

顶部「设置」可保存全局 Subconverter INI 直链、复制自动识别订阅链接和导出备份。全局直链留空时，优先使用各方案的 `rules`，未指定 `rules` 的方案使用默认的 [HappaConfig.ini](https://document.happanetwork.com/HappaConfig/HappaConfig.ini)。保存的设置立即生效，重启后保留。

在「设置 → 备份与恢复」下载 `nodesub-data.json`。恢复时选择这个 JSON 文件，勾选覆盖确认，再点击「恢复配置」。订阅方案、来源声明、导入的上游网址、手动节点、节点分组、节点排序、排除记录、全局分流和内置订阅开关会立即恢复，并在重启后保留。备份中包含完整上游网址，可能带有访问令牌和节点密码。管理员凭据保存在独立的 `<状态文件>.admin.json` 中，请妥善保存这两个文件。

迁移到另一台服务器时，请在目标服务的启动配置中声明备份引用的本地文件路径和订阅令牌环境变量名，并在部署环境中提供对应文件和变量值。相对路径以启动配置文件所在目录为基准。

Linux 可使用 `deploy/nodesub.service`。单元读取 `/etc/nodesub/profiles.yaml` 和可选的 `/etc/nodesub/nodesub.env`，将网页设置和恢复后的配置写入 `/var/lib/nodesub/settings.json`，默认监听 `127.0.0.1:18989`。全新实例可用 `sudo journalctl -u nodesub.service -g 'Initial administrator token:'` 查看初始令牌。手动运行时可通过 `-settings` 指定状态文件，默认使用 `<配置文件>.settings.json`。状态文件中保存的恢复配置优先于 `profiles.yaml`，手动管理方案时可为启动命令指定另一个状态文件。反向代理提供 HTTPS 时需转发原始 `Host` 并设置 `X-Forwarded-Proto: https`。

### 终端管理服务与管理员密码

一键安装会配置 `nsm` 命令。手动安装时，将支持管理菜单的 `nodesub` 安装到 `/usr/local/bin/nodesub`，启动服务一次，再设置 `nsm` 命令名。

```sh
sudo ln -s /usr/local/bin/nodesub /usr/local/bin/nsm
```

在服务器的 root 终端输入 `nsm -manage`。菜单显示 `nodesub.service` 的当前状态，选择 `1` 强制重置管理员密码、`2` 启动服务、`3` 停止服务、`0` 退出菜单。

重置密码时，选择 `1` 输入并确认新密码。若 `nodesub.service` 正在运行，菜单会自动先停止服务，完成后自动重新启动；即便校验失败或取消重置，也会恢复启动已停止的服务。若服务原本已停止，重置后保持停止状态，需选 `2` 启动。输入不回显，无需登录面板或提供旧密码。重置成功后用原用户名和新密码登录，旧会话会失效。

自定义实例的启停由该实例的运行方式管理。停服后运行 `nsm -manage -settings /path/to/settings.json` 重置密码，路径与实例启动时使用的状态文件一致。手动启动且未传入 `-settings` 的实例使用 `<配置文件>.settings.json`。

### 从本机访问远程设置页

在本机启动 SSH 端口转发，将 `user@server` 替换为远程主机的 SSH 登录地址。

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18989:127.0.0.1:18989 user@server
```

保持 SSH 会话连接，在本机浏览器打开 `http://127.0.0.1:18989/`，使用服务器当前的管理员凭据登录。

### 公网 HTTPS 反向代理

`deploy/Caddyfile` 和 `deploy/nodesub-public.service` 提供独立的 Caddy 反向代理。将 Caddy 二进制安装为 `/usr/local/bin/nodesub-caddy`，将配置安装到 `/etc/nodesub-public/Caddyfile`，并在同目录的 `public.env` 设置 `NODESUB_PUBLIC_IP`。将 systemd 单元安装到 `/etc/systemd/system/` 后，运行 `systemctl daemon-reload` 和 `systemctl enable --now nodesub-public.service`。

公网 IPv4 的 TCP `18989` 提供 HTTPS，同端口的 HTTP 请求自动跳转到 HTTPS。Caddy 将请求转发给 `127.0.0.1:18989`，应用继续验证管理员和订阅令牌。Caddy 通过公网 TCP `80` 完成 ACME HTTP-01 验证和自动续订，证书状态保存在 `/var/lib/nodesub-public`。

## Subconverter INI

```ini
[custom]
enable_rule_generator=true
overwrite_original_rules=true
custom_proxy_group=HK`url-test`(香港|HK)`https://www.gstatic.com/generate_204`300,5,50
custom_proxy_group=Proxy`select`[]HK`[]DIRECT`.*
ruleset=DIRECT,[]DOMAIN-SUFFIX,example.org
ruleset=Proxy,clash-domain:https://rules.example.net/domains.yaml,86400
ruleset=Proxy,[]FINAL
```

`ruleset` 可使用行内规则、本地文件或 HTTP(S) 地址。规则列表支持 Surge、Quantumult X、`clash-domain`、`clash-ipcidr` 和 `clash-classic`。`!!import:` 可引用策略组和规则列表片段。支持 `select`、`url-test`、`fallback` 和 `load-balance`，节点匹配支持正则、策略引用、`!!GROUP=` 和 `!!GROUPID=`。规则列表依照 INI 顺序展开，`FINAL` 根据格式输出为 `MATCH` 或 `FINAL`。本地相对引用以所在 INI 或导入片段的目录为基准。

也可读取 Subconverter 主配置的 `[proxy_groups]` 和 `[rulesets]` 节。每次导出都会重新读取规则来源。可读取 `ruleset` 尾部的刷新间隔字段，刷新时机由导出请求决定。INI 负责生成策略组、底板模板和规则，源订阅仅导入节点。支持 `[custom]` 中的 `surge_rule_base`、`clash_rule_base` 以及 `[template]` 变量替换（`{{ local.<key> }}` 与 `default(...)`）；Subconverter 的脚本选择器不在支持范围内。

默认 HappaConfig 通过 `surge_rule_base` 与 `[template]` 定义完整分流：导出 Surge 时保留底板的 `[General]`、`[Rule]`、`[Host]`、`[MITM]` 与 `[Script]` 等段落并写入当前节点和策略组；导出 Clash（Mihomo）时将底板 `[Rule]` 中的 `RULE-SET`/`DOMAIN-SET` 转为 `rule-providers`，并转换可表达的内联及逻辑规则，跳过 Surge 专用规则。

## 客户端兼容性

两种格式均支持 Shadowsocks、VMess、VLESS（含 REALITY）、Trojan、Snell、Hysteria 2、TUIC、AnyTLS、HTTP(S) 和 SOCKS5 的常用配置。Surge 上的 VLESS 需要 iOS 6.0 或 Mac 6.12 及以上。Clash 格式使用 Mihomo 扩展，适用于支持相应协议的内核。Snell 版本取决于目标客户端。导出时跳过目标无法表达的节点和规则，CLI 报告数量，HTTP 响应分别提供 `X-Nodesub-Skipped` 和 `X-Nodesub-Skipped-Rules`。

- [Mihomo VLESS](https://wiki.metacubex.one/en/config/proxies/vless/)
- [Mihomo Snell](https://wiki.metacubex.one/en/config/proxies/snell/)
- [Surge VLESS](https://manual.nssurge.com/policies/vless.html)
- [Surge Snell](https://manual.nssurge.com/policies/snell.html)
