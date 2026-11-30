# NodesSubManage

用 Go 合并多个代理订阅和单节点，按 Subconverter INI 生成 Mihomo（Clash Meta）和 Surge 配置。一个配置文件可以定义多个订阅方案，每个方案可以复用来源、选择自己的分流文件并配置独立订阅令牌。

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

## 订阅服务

```sh
export NODESUB_DEMO_TOKEN="$(openssl rand -hex 32)"
./nodesub serve -config examples/profiles.yaml -listen 127.0.0.1:18989
```

健康检查为 `GET /healthz`。客户端订阅地址为 `/sub/demo/clash?token=<令牌>` 和 `/sub/demo/surge?token=<令牌>`。也可以通过 `Authorization: Bearer <令牌>` 访问。服务启动时读取方案配置，请求时读取节点和分流来源。修改 `profiles.yaml` 后重启服务。对外提供订阅时，通过 HTTPS 反向代理转发。

Linux 可使用 `deploy/nodesub.service`。单元从 `/usr/local/bin/nodesub` 启动，读取 `/etc/nodesub/profiles.yaml` 和 `/etc/nodesub/nodesub.env`，默认监听 `127.0.0.1:18989`。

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

也可读取 Subconverter 主配置的 `[proxy_groups]` 和 `[rulesets]` 节。每次导出都会重新读取规则来源。可读取 `ruleset` 尾部的刷新间隔字段，刷新时机由导出请求决定。INI 负责生成策略组和规则，源订阅仅导入节点。Subconverter 的脚本选择器和客户端配置底板不在支持范围内。

## 客户端兼容性

两种格式均支持 Shadowsocks、VMess、VLESS（含 REALITY）、Trojan、Snell、Hysteria 2、TUIC、AnyTLS、HTTP(S) 和 SOCKS5 的常用配置。Surge 上的 VLESS 需要 iOS 6.0 或 Mac 6.12 及以上。Clash 格式使用 Mihomo 扩展，适用于支持相应协议的内核。Snell 版本取决于目标客户端。导出时跳过目标无法表达的节点和规则，CLI 报告数量，HTTP 响应分别提供 `X-Nodesub-Skipped` 和 `X-Nodesub-Skipped-Rules`。

- [Mihomo VLESS](https://wiki.metacubex.one/en/config/proxies/vless/)
- [Mihomo Snell](https://wiki.metacubex.one/en/config/proxies/snell/)
- [Surge VLESS](https://manual.nssurge.com/policies/vless.html)
- [Surge Snell](https://manual.nssurge.com/policies/snell.html)
