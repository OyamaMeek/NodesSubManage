package main

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/ini.v1"
)

type optionName struct{ clash, surge string }

var sharedOptions = []optionName{
	{"skip-cert-verify", "skip-cert-verify"}, {"tfo", "tfo"}, {"interface-name", "interface"},
	{"fingerprint", "server-cert-fingerprint-sha256"}, {"name-cert-verify", "server-cert-verify-name"},
	{"dialer-proxy", "underlying-proxy"},
}

var protocolOptions = map[string][]optionName{
	"ss":        {{"cipher", "encrypt-method"}, {"password", "password"}, {"udp", "udp-relay"}},
	"snell":     {{"psk", "psk"}, {"version", "version"}, {"reuse", "reuse"}, {"mode", "mode"}},
	"vmess":     {{"uuid", "username"}, {"cipher", "encrypt-method"}},
	"vless":     {{"uuid", "username"}, {"flow", "flow"}, {"encryption", "encryption"}},
	"trojan":    {{"password", "password"}},
	"anytls":    {{"password", "password"}},
	"hysteria2": {{"password", "password"}},
	"tuic":      {{"token", "token"}, {"uuid", "uuid"}, {"password", "password"}},
	"http":      {{"username", "username"}, {"password", "password"}},
	"socks5":    {{"username", "username"}, {"password", "password"}, {"udp", "udp-relay"}},
}

func containsSakura(text string) bool {
	return strings.Contains(strings.ToLower(text), "sakura")
}

func validSurgeTestURL(raw string) bool {
	if raw == "" || raw != strings.TrimSpace(raw) || len(raw) > 2048 || !utf8.ValidString(raw) ||
		strings.ContainsAny(raw, `#,;"\`) || strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}) {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && httpURL(u) && u.Fragment == ""
}

func nativeSurgeTestURL(n node) string {
	var address string
	if len(n.surgeFields) >= 3 {
		for _, field := range n.surgeFields[3:] {
			key, value, ok := strings.Cut(field, "=")
			if ok && strings.EqualFold(strings.TrimSpace(key), "test-url") {
				address = unquoteSurge(strings.TrimSpace(value))
			}
		}
	}
	return address
}

const sakuraSurgeTestAddress = "https://www.gstatic.com/generate_204"

func usesSakuraTestURL(n node) bool {
	if containsSakura(n.name()) {
		return true
	}
	if n.folderOverride != nil {
		return containsSakura(*n.folderOverride)
	}
	return containsSakura(autoNodeFolder(n.name()))
}

func defaultSurgeTestURL(n node) (string, string) {
	if usesSakuraTestURL(n) {
		return sakuraSurgeTestAddress, "sakura"
	}
	if address := nativeSurgeTestURL(n); address != "" {
		return address, "native"
	}
	return "", ""
}

func surgeTestURL(n node) string {
	if n.surgeTestURLOverride != "" {
		return n.surgeTestURLOverride
	}
	if usesSakuraTestURL(n) {
		return sakuraSurgeTestAddress
	}
	return ""
}

func surgeProxy(n node) (string, error) {
	testURL := surgeTestURL(n)
	if len(n.surgeFields) != 0 {
		fields := n.surgeFields
		server := stringValue(n.values["server"])
		normalizeIPv6 := strings.Contains(server, ":") && fields[1] != server
		if normalizeIPv6 || testURL != "" {
			fields = slices.Clone(fields)
		}
		if normalizeIPv6 {
			fields[1] = server
		}
		if testURL != "" {
			quoted, err := quoteSurge(testURL)
			if err != nil {
				return "", err
			}
			options := slices.DeleteFunc(fields[3:], func(field string) bool {
				key, _, ok := strings.Cut(field, "=")
				return ok && strings.EqualFold(strings.TrimSpace(key), "test-url")
			})
			fields = append(fields[:3+len(options)], "test-url="+quoted)
		}
		return strings.Join(fields, ", "), nil
	}
	kind := n.kind()
	fields, supported := protocolOptions[kind]
	if !supported {
		return "", unsupportedNode
	}
	pending := maps.Clone(n.values)
	options := map[string]string{}
	if testURL != "" {
		options["test-url"] = testURL
	}
	take := func(key string) any {
		value := pending[key]
		delete(pending, key)
		return value
	}
	copyOptions := func(fields []optionName) {
		for _, field := range fields {
			if value := stringValue(take(field.clash)); value != "" {
				options[field.surge] = value
			}
		}
	}
	server, port := stringValue(take("server")), stringValue(take("port"))
	delete(pending, "name")
	delete(pending, "type")
	copyOptions(sharedOptions)
	copyOptions(fields)
	delete(pending, "udp")
	if sni := firstNonempty(stringValue(take("sni")), stringValue(take("servername"))); sni != "" {
		options["sni"] = sni
	}
	if alpn := stringList(take("alpn")); len(alpn) > 0 {
		options["alpn"] = strings.Join(alpn, ",")
	}
	if fp := stringValue(take("client-fingerprint")); fp != "" {
		converted, ok := surgeFingerprint(fp)
		if !ok {
			return "", unsupportedNode
		}
		// Surge Mac 6.12 的 REALITY 默认使用 Chrome，显式指纹从 6.13 起可用。
		_, reality := pending["reality-opts"]
		if kind != "vless" || !reality || converted != "chromium-155" {
			options["client-fingerprint"] = converted
		}
	}
	tls := stringValue(take("tls")) == "true"
	if reality, _ := take("reality-opts").(map[string]any); len(reality) > 0 {
		if kind != "vless" || !onlyKeys(reality, "public-key", "short-id") || stringValue(reality["public-key"]) == "" {
			return "", unsupportedNode
		}
		options["reality-public-key"] = stringValue(reality["public-key"])
		if short := stringValue(reality["short-id"]); short != "" {
			options["reality-short-id"] = short
		}
	}
	if tls && (kind == "vmess" || kind == "vless") && options["reality-public-key"] == "" {
		options["tls"] = "true"
	}
	if err := surgeTransport(pending, options, kind); err != nil {
		return "", err
	}
	surgeKind := kind
	switch kind {
	case "http", "socks5":
		if tls && kind == "http" {
			surgeKind = "https"
		}
		if tls && kind == "socks5" {
			surgeKind = "socks5-tls"
		}
	case "snell":
		options["version"] = firstNonempty(options["version"], "1")
		if obfs, _ := take("obfs-opts").(map[string]any); len(obfs) > 0 {
			if !surgeObfs(options, obfs) {
				return "", unsupportedNode
			}
		}
	case "ss":
		plugin := stringValue(take("plugin"))
		obfs, _ := take("plugin-opts").(map[string]any)
		if plugin != "" && (plugin != "obfs" || !surgeObfs(options, obfs)) {
			return "", unsupportedNode
		}
	case "vmess":
		if alterID := stringValue(take("alterId")); alterID != "" && alterID != "0" {
			return "", unsupportedNode
		}
		if options["encrypt-method"] == "auto" {
			options["encrypt-method"] = "aes-128-gcm"
		}
		options["vmess-aead"] = "true"
	case "vless":
		if packet := stringValue(take("packet-encoding")); packet != "" && packet != "xudp" {
			return "", unsupportedNode
		}
	case "hysteria2":
		if obfs := stringValue(take("obfs")); obfs != "" {
			if obfs != "salamander" && obfs != "gecko" {
				return "", unsupportedNode
			}
			options[obfs+"-password"] = stringValue(take("obfs-password"))
		}
		if down := stringValue(take("down")); down != "" {
			down = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(down), "mbps"))
			if _, err := strconv.Atoi(down); err != nil {
				return "", unsupportedNode
			}
			options["download-bandwidth"] = down
		}
		delete(pending, "up")
		if ports := stringValue(take("ports")); ports != "" {
			options["port-hopping"] = strings.ReplaceAll(ports, ",", ";")
		}
		if interval := stringValue(take("hop-interval")); interval != "" {
			options["port-hopping-interval"] = interval
		}
	case "tuic":
		if options["uuid"] != "" {
			surgeKind = "tuic-v5"
		}
		if mode := stringValue(take("udp-relay-mode")); mode != "" && mode != "native" {
			return "", unsupportedNode
		}
		delete(pending, "congestion-controller")
	}
	if len(pending) != 0 {
		return "", unsupportedNode
	}
	parts := []string{surgeKind, server, port}
	for _, key := range slices.Sorted(maps.Keys(options)) {
		value, err := quoteSurge(options[key])
		if err != nil {
			return "", err
		}
		parts = append(parts, key+"="+value)
	}
	return strings.Join(parts, ", "), nil
}

func rewriteSurgeProxyChain(proxy string, policyNames map[string]string) (string, error) {
	if !strings.Contains(strings.ToLower(proxy), "underlying-proxy") {
		return proxy, nil
	}
	fields, err := splitFields(proxy, false)
	if err != nil {
		return "", err
	}
	for i, field := range fields[3:] {
		key, value, ok := strings.Cut(field, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "underlying-proxy") {
			continue
		}
		dialer := unquoteSurge(strings.TrimSpace(value))
		name := policyNames[dialer]
		switch name {
		case "DIRECT":
			return strings.Join(slices.Delete(fields, i+3, i+4), ", "), nil
		case "", dialer:
			return proxy, nil
		}
		value, err := quoteSurge(name)
		if err != nil {
			return "", err
		}
		fields[i+3] = "underlying-proxy=" + value
		return strings.Join(fields, ", "), nil
	}
	return proxy, nil
}

func surgeTransport(pending map[string]any, options map[string]string, kind string) error {
	network := stringValue(pending["network"])
	delete(pending, "network")
	switch network {
	case "", "tcp", "raw":
	case "ws":
		if kind != "vmess" && kind != "vless" && kind != "trojan" {
			return unsupportedNode
		}
		ws, _ := pending["ws-opts"].(map[string]any)
		delete(pending, "ws-opts")
		if !onlyKeys(ws, "path", "headers", "v2ray-http-upgrade") {
			return unsupportedNode
		}
		options["ws"] = "true"
		options["ws-path"] = firstNonempty(stringValue(ws["path"]), "/")
		if ws["v2ray-http-upgrade"] == true {
			if kind == "trojan" {
				return unsupportedNode
			}
			options["ws-http-upgrade"] = "true"
		}
		headers, _ := ws["headers"].(map[string]any)
		if len(headers) != 0 {
			var values []string
			for _, key := range slices.Sorted(maps.Keys(headers)) {
				value := stringValue(headers[key])
				if strings.ContainsAny(key, ":|\r\n") || strings.Contains(value, "|") || value == "" {
					return unsupportedNode
				}
				values = append(values, key+":"+value)
			}
			options["ws-headers"] = strings.Join(values, "|")
		}
	case "grpc", "xhttp":
		transport, _ := pending[network+"-opts"].(map[string]any)
		delete(pending, network+"-opts")
		if kind != "vless" {
			return unsupportedNode
		}
		options[network] = "true"
		if network == "grpc" {
			if !onlyKeys(transport, "grpc-service-name", "grpc-authority", "grpc-mode") {
				return unsupportedNode
			}
			for key, value := range transport {
				if text := stringValue(value); text != "" {
					options[key] = text
				}
			}
		} else {
			if !onlyKeys(transport, "path", "host", "mode") {
				return unsupportedNode
			}
			for key, value := range transport {
				if text := stringValue(value); text != "" {
					options["xhttp-"+key] = text
				}
			}
		}
	default:
		return unsupportedNode
	}
	return nil
}

func surgeObfs(options map[string]string, obfs map[string]any) bool {
	mode, host := stringValue(obfs["mode"]), stringValue(obfs["host"])
	if !onlyKeys(obfs, "mode", "host") || (mode != "http" && mode != "tls") {
		return false
	}
	options["obfs"] = mode
	if host != "" {
		options["obfs-host"] = host
	}
	return true
}

func isSurgeInput(content string) bool {
	var first string
	for line := range strings.SplitSeq(strings.TrimPrefix(content, "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.EqualFold(stripComment(line), "[Proxy]") {
			return true
		}
		if first == "" && line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, ";") && !strings.HasPrefix(line, "//") {
			first = line
		}
	}
	name, proxy, found := strings.Cut(first, "=")
	return found && !strings.Contains(name, "://") && !strings.Contains(name, ": ") && validPolicyName(strings.TrimSpace(name)) &&
		(strings.Contains(proxy, ",") || builtinPolicy(strings.TrimSpace(proxy)))
}

func parseSurgeNodes(content string) ([]node, int, error) {
	if !utf8.ValidString(content) {
		return nil, 0, errors.New("invalid Surge profile encoding")
	}
	config, err := ini.LoadSources(ini.LoadOptions{
		InsensitiveSections: true, KeyValueDelimiters: "=", IgnoreInlineComment: true,
		SkipUnrecognizableLines: true, IgnoreContinuation: true, PreserveSurroundedQuote: true,
	}, []byte(content))
	if err != nil {
		return nil, 0, errors.New("invalid Surge profile")
	}
	section := "proxy"
	if len(config.Sections()) == 1 {
		section = ini.DefaultSection
	}
	var nodes []node
	var skipped int
	for i, key := range config.Section(section).Keys() {
		fields, err := splitFields(stripComment(key.Value()), false)
		if err != nil || len(fields) == 0 {
			return nil, skipped, fmt.Errorf("invalid Surge proxy %d", i+1)
		}
		kind := strings.ToLower(fields[0])
		switch kind {
		case "https":
			kind = "http"
		case "socks5-tls":
			kind = "socks5"
		case "tuic-v5":
			kind = "tuic"
		}
		if _, ok := protocolOptions[kind]; !ok {
			skipped++
			continue
		}
		if len(fields) < 3 {
			return nil, skipped, fmt.Errorf("Surge proxy %d needs a server and port", i+1)
		}
		values := map[string]any{"name": key.Name(), "type": kind, "server": strings.Trim(unquoteSurge(fields[1]), "[]"), "port": fields[2]}
		n := node{values: values, surgeFields: fields}
		n.clashError = importSurgeOptions(values, fields[0], fields[3:])
		if err := validateEndpoint(values); err != nil {
			return nil, skipped, fmt.Errorf("Surge proxy %d: %w", i+1, err)
		}
		nodes = append(nodes, n)
	}
	return nodes, skipped, nil
}

func importSurgeOptions(v map[string]any, kind string, fields []string) error {
	options := map[string]string{}
	var positional []string
	for _, field := range fields {
		key, value, hasValue := strings.Cut(field, "=")
		if hasValue && !strings.HasPrefix(field, `"`) {
			options[strings.ToLower(strings.TrimSpace(key))] = unquoteSurge(strings.TrimSpace(value))
		} else {
			positional = append(positional, unquoteSurge(field))
		}
	}
	take := func(key string) string {
		value := options[key]
		delete(options, key)
		return value
	}
	delete(options, "test-url")
	clashKind := stringValue(v["type"])
	for _, fields := range [][]optionName{sharedOptions, protocolOptions[clashKind]} {
		for _, field := range fields {
			val := take(field.surge)
			if val != "" {
				switch field.clash {
				case "version":
					v[field.clash], _ = strconv.Atoi(val)
				case "udp", "reuse", "skip-cert-verify", "tfo":
					v[field.clash] = strings.EqualFold(val, "true")
				default:
					v[field.clash] = val
				}
			}
		}
	}
	tls := take("tls") == "true" || kind == "https" || kind == "socks5-tls"
	if tls {
		v["tls"] = true
	}
	serverName := "sni"
	if clashKind == "vmess" || clashKind == "vless" {
		serverName = "servername"
	}
	setText(v, serverName, take("sni"))
	if val := take("alpn"); val != "" {
		v["alpn"] = strings.Split(val, ",")
	}
	switch fp := take("client-fingerprint"); fp {
	case "chromium-155":
		v["client-fingerprint"] = "chrome"
	case "apple-26", "auto":
		v["client-fingerprint"] = "safari"
	case "", "none":
	default:
		v["client-fingerprint"] = fp
	}
	if key := take("reality-public-key"); key != "" {
		v["tls"] = true
		v["reality-opts"] = map[string]any{"public-key": key, "short-id": take("reality-short-id")}
		if v["client-fingerprint"] == nil {
			v["client-fingerprint"] = "chrome"
		}
	}
	if take("ws") == "true" {
		v["network"] = "ws"
		ws := map[string]any{"path": firstNonempty(take("ws-path"), "/")}
		if take("ws-http-upgrade") == "true" {
			ws["v2ray-http-upgrade"] = true
		}
		if val := take("ws-headers"); val != "" {
			headers := map[string]any{}
			for _, header := range strings.Split(val, "|") {
				name, value, ok := strings.Cut(header, ":")
				if !ok || name == "" {
					return unsupportedNode
				}
				headers[name] = value
			}
			ws["headers"] = headers
		}
		v["ws-opts"] = ws
	}
	if take("grpc") == "true" {
		v["network"] = "grpc"
		grpc := map[string]any{}
		for _, key := range []string{"grpc-service-name", "grpc-authority", "grpc-mode"} {
			setText(grpc, key, take(key))
		}
		v["grpc-opts"] = grpc
	}
	if take("xhttp") == "true" {
		v["network"] = "xhttp"
		xhttp := map[string]any{}
		for _, key := range []string{"path", "host", "mode"} {
			setText(xhttp, key, take("xhttp-"+key))
		}
		v["xhttp-opts"] = xhttp
	}
	if mode := take("obfs"); mode != "" {
		obfs := map[string]any{"mode": mode}
		setText(obfs, "host", take("obfs-host"))
		if clashKind == "ss" {
			v["plugin"], v["plugin-opts"] = "obfs", obfs
		} else {
			v["obfs-opts"] = obfs
		}
	}
	switch clashKind {
	case "snell":
		if v["version"] == nil {
			v["version"] = 1
		}
		v["udp"] = v["version"].(int) >= 3
	case "vmess":
		v["cipher"] = firstNonempty(stringValue(v["cipher"]), "aes-128-gcm")
		v["alterId"], v["udp"] = 0, true
		if take("vmess-aead") != "true" {
			return unsupportedNode
		}
	case "vless", "trojan", "anytls":
		v["udp"] = true
	case "hysteria2":
		setText(v, "down", take("download-bandwidth"))
		setText(v, "ports", strings.ReplaceAll(take("port-hopping"), ";", ","))
		if interval, err := strconv.Atoi(take("port-hopping-interval")); err == nil {
			v["hop-interval"] = interval
		}
		for _, mode := range []string{"salamander", "gecko"} {
			if password := take(mode + "-password"); password != "" {
				v["obfs"], v["obfs-password"] = mode, password
			}
		}
	case "http", "socks5":
		if len(positional) >= 1 {
			setText(v, "username", positional[0])
		}
		if len(positional) >= 2 {
			setText(v, "password", positional[1])
		}
		if len(positional) <= 2 {
			positional = nil
		}
	}
	if len(options) != 0 || len(positional) != 0 {
		return unsupportedNode
	}
	return nil
}

func surgeFingerprint(fp string) (string, bool) {
	fp = strings.ToLower(fp)
	switch {
	case strings.Contains(fp, "chrome"), strings.Contains(fp, "chromium"), fp == "edge", fp == "android", fp == "qq", fp == "360":
		return "chromium-155", true
	case strings.Contains(fp, "safari"), fp == "ios", fp == "apple-26":
		return "apple-26", true
	case strings.Contains(fp, "firefox"), strings.HasPrefix(fp, "random"), fp == "golang", fp == "auto":
		return "auto", true
	case fp == "none":
		return "none", true
	default:
		return "", false
	}
}

func onlyKeys(values map[string]any, keys ...string) bool {
	for key := range values {
		if !slices.Contains(keys, key) {
			return false
		}
	}
	return true
}

func stringList(value any) []string {
	switch list := value.(type) {
	case []string:
		return list
	case []any:
		res := make([]string, 0, len(list))
		for _, item := range list {
			if str, ok := item.(string); ok {
				res = append(res, str)
			}
		}
		return res
	default:
		return nil
	}
}

func quoteSurge(value string) (string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", unsupportedNode
	}
	if value != strings.TrimSpace(value) || strings.ContainsAny(value, `,;#"\`) || strings.Contains(value, " //") ||
		strings.HasPrefix(value, "'") || strings.Contains(value, "='") {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`, nil
	}
	return value, nil
}

func unquoteSurge(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(value[1 : len(value)-1])
	}
	return value
}
