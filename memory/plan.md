# Go 订阅管理工具

1. 定义订阅来源和节点表示，导入分享链接、Base64 列表、Clash YAML 和 Surge `[Proxy]`。
2. 实现 Subconverter `[custom]` INI 的分流、规则列表和策略组，保留规则顺序。
3. 从同一配置输出 Mihomo YAML 和 Surge Profile，校验字段和策略引用。
4. 通过 YAML 管理多个订阅方案，提供 CLI 导出和受令牌保护的 HTTP 订阅。
5. 构建 Linux amd64 二进制，在 HK-AK 验证服务、两种格式和权限行为。
