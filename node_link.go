package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func formatNodeLink(n node) (string, error) {
	if !surgeLinkOptionsSupported(n) {
		return "", unsupportedNode
	}
	pending := maps.Clone(n.values)
	fields := nodeLinkFields(pending)
	name, scheme, server := fields.text("name"), fields.text("type"), fields.text("server")
	port, err := strconv.Atoi(fields.number("port"))
	if err != nil || port < 1 || port > 65535 || server == "" {
		return "", unsupportedNode
	}
	link := url.URL{Scheme: scheme, Host: net.JoinHostPort(server, strconv.Itoa(port)), Fragment: name}
	q := url.Values{}
	for _, key := range []string{"udp", "tfo", "interface-name", "ip-version"} {
		delete(pending, key)
	}
	switch scheme {
	case "vmess", "vless", "trojan":
		if !nodeLinkTransport(fields, q) {
			return "", unsupportedNode
		}
	case "ss", "snell", "hysteria2", "tuic", "anytls", "http", "socks5":
	default:
		return "", unsupportedNode
	}
	tls, hasTLS := fields.flag("tls")
	if len(n.surgeFields) > 0 {
		switch strings.ToLower(n.surgeFields[0]) {
		case "https", "socks5-tls":
			tls, hasTLS = true, true
		}
	}
	if !nodeLinkTLS(fields, q, scheme, tls, hasTLS) {
		return "", unsupportedNode
	}
	switch scheme {
	case "vmess":
		uuid := fields.text("uuid")
		aid, err := strconv.Atoi(firstNonempty(fields.number("alterId"), "0"))
		cipher := firstNonempty(fields.text("cipher"), "auto")
		if uuid == "" || err != nil || aid < 0 || len(pending) != 0 {
			return "", unsupportedNode
		}
		return formatVMessLink(name, server, strconv.Itoa(port), uuid, strconv.Itoa(aid), cipher, q)
	case "vless":
		link.User = url.User(fields.text("uuid"))
		q.Set("encryption", firstNonempty(fields.text("encryption"), "none"))
		fields.copyQuery(q, "flow", "flow")
		fields.copyQuery(q, "packet-encoding", "packetEncoding")
	case "trojan", "anytls":
		link.User = url.User(fields.text("password"))
		if q.Get("type") == "tcp" {
			q.Del("type")
		}
	case "ss":
		cipher, password := fields.text("cipher"), fields.text("password")
		if cipher == "" || password == "" || strings.Contains(cipher, ":") || !nodeLinkSSPlugin(fields, q) {
			return "", unsupportedNode
		}
		link.User = url.User(base64.RawURLEncoding.EncodeToString([]byte(cipher + ":" + password)))
	case "snell":
		link.User = url.User(fields.text("psk"))
		q.Set("version", firstNonempty(fields.number("version"), "1"))
		if reuse, present := fields.flag("reuse"); present {
			q.Set("reuse", strconv.FormatBool(reuse))
		}
		fields.copyQuery(q, "mode", "mode")
		fields.copyQuery(q, "userkey", "userkey")
		obfs := fields.object("obfs-opts")
		mode, host := obfs.text("mode"), obfs.text("host")
		if len(obfs) != 0 || (host != "" && (mode == "" || mode == "none")) {
			return "", unsupportedNode
		}
		setNodeLinkQuery(q, "obfs", mode)
		setNodeLinkQuery(q, "obfs-host", host)
	case "hysteria2":
		link.User = url.User(fields.text("password"))
		fields.copyQuery(q, "obfs", "obfs")
		fields.copyQuery(q, "obfs-password", "obfs-password")
		fields.copyQuery(q, "ports", "mport")
		setNodeLinkQuery(q, "up", fields.number("up"))
		setNodeLinkQuery(q, "down", fields.number("down"))
		delete(pending, "hop-interval")
	case "tuic":
		if token := fields.text("token"); token != "" {
			link.User = url.User(token)
		} else {
			link.User = url.UserPassword(fields.text("uuid"), fields.text("password"))
		}
		fields.copyQuery(q, "congestion-controller", "congestion_control")
		fields.copyQuery(q, "udp-relay-mode", "udp_relay_mode")
	case "http", "socks5":
		if tls {
			link.Scheme = map[string]string{"http": "https", "socks5": "socks5-tls"}[scheme]
		}
		username, password := fields.text("username"), fields.text("password")
		if password != "" {
			link.User = url.UserPassword(username, password)
		} else if username != "" {
			link.User = url.User(username)
		}
	}
	if len(pending) != 0 {
		return "", unsupportedNode
	}
	link.RawQuery = q.Encode()
	formatted := link.String()
	if _, err := parseLink(formatted); err != nil {
		return "", unsupportedNode
	}
	return formatted, nil
}

func formatVMessLink(name, server, port, uuid, aid, cipher string, q url.Values) (string, error) {
	tls := q.Get("security")
	body := map[string]string{
		"v": "2", "ps": name, "add": server, "port": port, "id": uuid, "aid": aid, "scy": cipher,
		"net": q.Get("type"), "type": "none", "host": q.Get("host"), "path": firstNonempty(q.Get("path"), q.Get("serviceName")), "tls": tls,
	}
	for _, key := range []string{"sni", "alpn", "fp"} {
		if value := q.Get(key); value != "" {
			body[key] = value
		}
	}
	if q.Has("authority") || q.Has("mode") {
		return "", unsupportedNode
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	link := "vmess://" + base64.StdEncoding.EncodeToString(data)
	if _, err := parseLink(link); err != nil {
		return "", unsupportedNode
	}
	return link, nil
}

func nodeLinkTLS(fields nodeLinkFields, q url.Values, scheme string, tls, hasTLS bool) bool {
	insecure, _ := fields.flag("skip-cert-verify")
	if scheme == "ss" || scheme == "snell" {
		return !tls && !insecure
	}
	serverName, sni := fields.text("servername"), fields.text("sni")
	if serverName != "" && sni != "" && serverName != sni {
		return false
	}
	setNodeLinkQuery(q, "sni", firstNonempty(serverName, sni))
	fields.copyQuery(q, "client-fingerprint", "fp")
	setNodeLinkQuery(q, "alpn", fields.list("alpn", false))
	if tls && (scheme == "vless" || scheme == "vmess") {
		q.Set("security", "tls")
	}
	if scheme == "vmess" {
		return !insecure
	}
	fields.copyQuery(q, "fingerprint", "pinSHA256")
	fields.copyQuery(q, "name-cert-verify", "vcn")
	if insecure {
		q.Set("allowInsecure", "1")
	}
	if _, present := fields["reality-opts"]; present {
		reality := fields.object("reality-opts")
		publicKey, shortID := reality.text("public-key"), reality.text("short-id")
		if publicKey == "" || len(reality) != 0 || (hasTLS && !tls) {
			return false
		}
		q.Set("security", "reality")
		q.Set("pbk", publicKey)
		setNodeLinkQuery(q, "sid", shortID)
	} else if hasTLS && !tls {
		switch scheme {
		case "trojan", "anytls", "hysteria2", "tuic":
			return false
		}
	}
	return true
}

func nodeLinkTransport(fields nodeLinkFields, q url.Values) bool {
	network := firstNonempty(fields.text("network"), "tcp")
	var opts nodeLinkFields
	switch network {
	case "raw":
		network = "tcp"
	case "tcp":
	case "ws", "httpupgrade":
		opts = fields.object("ws-opts")
		if upgrade, present := opts.flag("v2ray-http-upgrade"); upgrade {
			network = "httpupgrade"
		} else if present && network == "httpupgrade" {
			return false
		}
		headers := opts.object("headers")
		for key := range headers {
			if !strings.EqualFold(key, "Host") || q.Has("host") {
				return false
			}
			q.Set("host", headers.text(key))
		}
		if len(headers) != 0 {
			return false
		}
	case "grpc":
		opts = fields.object("grpc-opts")
		opts.copyQuery(q, "grpc-service-name", "serviceName")
		opts.copyQuery(q, "grpc-authority", "authority")
		opts.copyQuery(q, "grpc-mode", "mode")
	case "xhttp":
		opts = fields.object("xhttp-opts")
		opts.copyQuery(q, "host", "host")
		if mode := opts.text("mode"); mode != "auto" {
			setNodeLinkQuery(q, "mode", mode)
		}
	case "h2":
		opts = fields.object("h2-opts")
		setNodeLinkQuery(q, "host", opts.list("host", true))
	case "http":
		opts = fields.object("http-opts")
		if _, single := opts["path"].(string); !single {
			paths, ok := nodeLinkStringList(opts["path"])
			if !ok || len(paths) > 1 {
				return false
			}
			if len(paths) == 1 {
				setNodeLinkQuery(q, "path", paths[0])
			}
			delete(opts, "path")
		}
		headers := opts.object("headers")
		for key := range headers {
			if !strings.EqualFold(key, "Host") || q.Has("host") {
				return false
			}
			q.Set("host", headers.list(key, true))
		}
		if len(headers) != 0 {
			return false
		}
	default:
		return false
	}
	if network != "grpc" {
		opts.copyQuery(q, "path", "path")
	}
	q.Set("type", network)
	return len(opts) == 0
}

func nodeLinkSSPlugin(fields nodeLinkFields, q url.Values) bool {
	plugin, opts := fields.text("plugin"), fields.object("plugin-opts")
	switch plugin {
	case "":
	case "obfs":
		mode, host := opts.text("mode"), opts.text("host")
		if mode == "" || strings.Contains(mode, ";") || strings.Contains(host, ";") {
			return false
		}
		option := "obfs-local;obfs=" + mode
		if host != "" {
			option += ";obfs-host=" + host
		}
		q.Set("plugin", option)
	case "v2ray-plugin":
		parts := []string{plugin}
		for _, key := range slices.Sorted(maps.Keys(opts)) {
			if key == "" || strings.ContainsAny(key, `;=\`) || !utf8.ValidString(key) {
				return false
			}
			switch val := opts[key].(type) {
			case string:
				if strings.ContainsAny(val, `;\`) || !utf8.ValidString(val) {
					return false
				}
				parts = append(parts, key+"="+val)
			case bool:
				switch {
				case val:
					parts = append(parts, key)
				case key == "mux":
					parts = append(parts, key+"=0")
				case key != "tls" && key != "server" && key != "disableAccessLog":
					return false
				}
			case int, int64, uint64:
				parts = append(parts, key+"="+stringValue(val))
			default:
				return false
			}
			delete(opts, key)
		}
		q.Set("plugin", strings.Join(parts, ";"))
	default:
		return false
	}
	return len(opts) == 0
}

func surgeLinkOptionsSupported(n node) bool {
	if len(n.surgeFields) == 0 {
		return true
	}
	if len(n.surgeFields) < 3 {
		return false
	}
	var fields, positional []string
	seen := map[string]string{}
	for _, field := range n.surgeFields[3:] {
		key, value, hasValue := strings.Cut(field, "=")
		if !hasValue || strings.HasPrefix(field, `"`) {
			positional = append(positional, unquoteSurge(field))
			fields = append(fields, field)
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), unquoteSurge(strings.TrimSpace(value))
		switch key {
		case "test-url", "ecn", "hybrid", "block-quic", "no-error-alert", "hidden", "tfo", "interface":
			continue
		case "tls", "ws", "ws-http-upgrade", "grpc", "xhttp":
			if value != "true" && value != "false" {
				return false
			}
		case "skip-cert-verify", "reuse":
			if value != "" && !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
				return false
			}
		}
		if old, exists := seen[key]; exists && old != value {
			return false
		}
		seen[key] = value
		fields = append(fields, field)
	}
	if n.kind() == "http" || n.kind() == "socks5" {
		for i, key := range []string{"username", "password"} {
			if i < len(positional) && positional[i] != "" && seen[key] != "" && positional[i] != seen[key] {
				return false
			}
		}
	}
	if seen["salamander-password"] != "" && seen["gecko-password"] != "" {
		return false
	}
	if n.clashError == nil {
		return true
	}
	return importSurgeOptions(map[string]any{"type": n.kind()}, n.surgeFields[0], fields) == nil
}

type nodeLinkFields map[string]any

func (fields nodeLinkFields) text(key string) string {
	value := fields[key]
	if value == nil {
		delete(fields, key)
		return ""
	}
	if text, ok := value.(string); ok && utf8.ValidString(text) {
		delete(fields, key)
		return text
	}
	return ""
}

func (fields nodeLinkFields) number(key string) string {
	switch value := fields[key].(type) {
	case int, int64, uint64, float64:
		delete(fields, key)
		return stringValue(value)
	default:
		return fields.text(key)
	}
}

func (fields nodeLinkFields) flag(key string) (value, present bool) {
	switch fields[key] {
	case nil, "":
		delete(fields, key)
	case true, "true":
		delete(fields, key)
		return true, true
	case false, "false":
		delete(fields, key)
		return false, true
	}
	return false, false
}

func (fields nodeLinkFields) object(key string) nodeLinkFields {
	switch object := fields[key].(type) {
	case nil:
		delete(fields, key)
	case map[string]any:
		delete(fields, key)
		return maps.Clone(object)
	}
	return nil
}

func (fields nodeLinkFields) list(key string, allowString bool) string {
	value := fields[key]
	if _, ok := value.(string); allowString && ok {
		return fields.text(key)
	}
	items, ok := nodeLinkStringList(value)
	if !ok || slices.ContainsFunc(items, func(s string) bool { return strings.Contains(s, ",") }) {
		return ""
	}
	delete(fields, key)
	return strings.Join(items, ",")
}

func nodeLinkStringList(value any) ([]string, bool) {
	items := stringList(value)
	switch raw := value.(type) {
	case []any:
		if len(raw) != len(items) {
			return nil, false
		}
	case nil, []string:
	default:
		return nil, false
	}
	return items, !slices.ContainsFunc(items, func(s string) bool { return !utf8.ValidString(s) })
}

func (fields nodeLinkFields) copyQuery(q url.Values, key, parameter string) {
	setNodeLinkQuery(q, parameter, fields.text(key))
}

func setNodeLinkQuery(q url.Values, key, value string) {
	if value != "" {
		q.Set(key, value)
	}
}

func (a *app) showNodeLink(w http.ResponseWriter, r *http.Request) {
	state, n, ok := a.loadAdminNode(w, r)
	if !ok {
		return
	}
	n, err := state.NodeEdits[r.PathValue("profile")][r.PathValue("key")].apply(n)
	if err != nil {
		http.Error(w, "无法读取编辑后的节点。", http.StatusInternalServerError)
		return
	}
	link, err := formatNodeLink(n)
	if errors.Is(err, unsupportedNode) {
		http.Error(w, "该节点包含分享链接不支持的协议或参数，无法复制链接。", http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		slog.Error("encode administrator node link", "error", err)
		http.Error(w, "无法生成节点分享链接。", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(struct {
		Link string `json:"link"`
	}{link})
}
