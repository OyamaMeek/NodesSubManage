package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

type node struct {
	values               map[string]any
	source               string
	sourceID             int
	stateKey             string
	groupID              string
	folderOverride       *string
	surgeTestURLOverride string
	surgeFields          []string
	clashError           error
}

var unsupportedNode = errors.New("unsupported node")

func (n node) name() string { return stringValue(n.values["name"]) }
func (n node) kind() string { return stringValue(n.values["type"]) }

func nodeStateKey(s source, n node, imported bool) (string, error) {
	if imported {
		return importedNodeKey(s.Node), nil
	}
	return sourceNodeKey(s, n)
}

func sourceNodeKey(s source, n node) (string, error) {
	s.Node = ""
	data, err := yaml.Marshal(struct {
		Source source
		Values map[string]any
		Surge  []string
	}{Source: s, Values: n.values, Surge: n.surgeFields})
	if err != nil {
		return "", err
	}
	return "source-" + nodeDigest(data), nil
}

func importedNodeKey(link string) string {
	return "import-" + nodeDigest([]byte(link))
}

func nodeDigest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func parseNodes(data []byte) ([]node, int, error) {
	content := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if content == "" {
		return nil, 0, errors.New("empty subscription")
	}
	if decoded, err := decodeBase64(content); err == nil && strings.Contains(string(decoded), "://") {
		content = strings.TrimSpace(strings.TrimPrefix(string(decoded), "\ufeff"))
	}
	lines := strings.Split(content, "\n")
	var hasSurge bool
	for _, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), "[Proxy]") {
			hasSurge = true
			break
		}
	}
	if hasSurge {
		return parseSurgeNodes(content)
	}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, ";") {
			if first, _, ok := strings.Cut(line, "://"); !ok || !schemePrefix(first) {
				return parseClashNodes(content)
			}
			break
		}
	}
	var nodes []node
	var skipped int
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		n, err := parseLink(line)
		if errors.Is(err, unsupportedNode) {
			skipped++
			continue
		}
		if err != nil {
			return nil, skipped, fmt.Errorf("node line %d: %w", i+1, err)
		}
		nodes = append(nodes, n)
	}
	return nodes, skipped, nil
}

func schemePrefix(value string) bool {
	return value != "" && !strings.ContainsAny(value, " \t:=\"'{}[]")
}

func parseClashNodes(content string) ([]node, int, error) {
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(content), &document); err != nil || len(document.Content) == 0 {
		return nil, 0, errors.New("invalid Clash YAML or unrecognized subscription")
	}
	var entries []map[string]any
	root := document.Content[0]
	if root.Kind == yaml.SequenceNode {
		if err := root.Decode(&entries); err != nil {
			return nil, 0, errors.New("invalid Clash proxy list")
		}
	} else {
		var config struct {
			Proxies []map[string]any `yaml:"proxies"`
		}
		if err := root.Decode(&config); err != nil || config.Proxies == nil {
			return nil, 0, errors.New("Clash subscription needs a proxies list")
		}
		entries = config.Proxies
	}
	var nodes []node
	var skipped int
	for i, entry := range entries {
		n := node{values: entry}
		if n.kind() == "" {
			return nil, skipped, fmt.Errorf("Clash proxy %d has no type", i+1)
		}
		if !supportedClashNodeType(n.kind()) {
			skipped++
			continue
		}
		if err := validateEndpoint(entry); err != nil {
			return nil, skipped, fmt.Errorf("Clash proxy %d: %w", i+1, err)
		}
		nodes = append(nodes, n)
	}
	return nodes, skipped, nil
}

func supportedClashNodeType(kind string) bool {
	switch kind {
	case "ss", "ssr", "vmess", "vless", "trojan", "snell", "hysteria", "hysteria2", "tuic", "anytls", "http", "socks5", "wireguard", "ssh", "mieru", "masque", "trusttunnel", "shadowquic", "sudoku", "openvpn":
		return true
	default:
		return false
	}
}

func parseLink(link string) (node, error) {
	scheme, raw, ok := strings.Cut(link, "://")
	if !ok || !schemePrefix(scheme) {
		return node{}, errors.New("expected a proxy share link")
	}
	scheme = strings.ToLower(scheme)
	switch scheme {
	case "vmess":
		return parseVMess(raw)
	case "ss":
		head, hash, hasFragment := strings.Cut(raw, "#")
		authority, query, hasQuery := strings.Cut(head, "?")
		authority = strings.TrimSuffix(authority, "/")
		if userinfo, endpoint, ok := cutLast(authority, "@"); ok {
			if !strings.Contains(userinfo, ":") {
				userinfo, err := url.PathUnescape(userinfo)
				if err != nil {
					return node{}, errors.New("invalid Shadowsocks credentials")
				}
				decoded, err := decodeBase64(userinfo)
				if err != nil || !strings.Contains(string(decoded), ":") {
					return node{}, errors.New("invalid Shadowsocks credentials")
				}
				authority = base64.RawURLEncoding.EncodeToString(decoded) + "@" + endpoint
			}
		} else {
			decoded, err := decodeBase64(authority)
			if err != nil {
				return node{}, errors.New("invalid Shadowsocks credentials")
			}
			userinfo, endpoint, ok := cutLast(string(decoded), "@")
			if !ok {
				return node{}, errors.New("invalid Shadowsocks endpoint")
			}
			authority = base64.RawURLEncoding.EncodeToString([]byte(userinfo)) + "@" + endpoint
		}
		raw = authority
		if hasQuery {
			raw += "?" + query
		}
		if hasFragment {
			raw += "#" + hash
		}
	case "vless", "trojan", "snell", "hysteria2", "hy2", "tuic", "anytls", "http", "https", "socks", "socks5", "socks5-tls":
	default:
		return node{}, unsupportedNode
	}
	u, err := url.Parse(scheme + "://" + raw)
	if err != nil || u.Hostname() == "" || (u.Path != "" && u.Path != "/") {
		return node{}, errors.New("invalid proxy link or endpoint")
	}
	query := u.RawQuery
	if scheme == "trojan" && strings.Contains(query, ";") {
		query = escapeTrojanPluginQuery(query)
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return node{}, errors.New("invalid proxy link options")
	}
	port := u.Port()
	if port == "" {
		switch scheme {
		case "https", "hy2", "hysteria2", "anytls":
			port = "443"
		case "http":
			port = "80"
		}
	}
	v := map[string]any{"name": u.Fragment, "type": scheme, "server": u.Hostname(), "port": port}
	username, password := "", ""
	hasPassword := false
	if u.User != nil {
		username = u.User.Username()
		password, hasPassword = u.User.Password()
	}
	switch scheme {
	case "ss":
		if !hasPassword {
			decoded, err := decodeBase64(username)
			if err == nil {
				username, password, _ = strings.Cut(string(decoded), ":")
			}
		}
		if username == "" || password == "" {
			return node{}, errors.New("Shadowsocks requires a cipher and password")
		}
		v["cipher"], v["password"], v["udp"] = username, password, true
		if plugin := q.Get("plugin"); plugin != "" {
			if err := setSSPlugin(v, plugin); err != nil {
				return node{}, err
			}
		}
	case "vless":
		v["uuid"], v["udp"] = username, true
		setText(v, "flow", q.Get("flow"))
		if val := q.Get("encryption"); val != "none" {
			setText(v, "encryption", val)
		}
		setText(v, "packet-encoding", firstNonempty(q.Get("packetEncoding"), q.Get("packet-encoding")))
	case "snell":
		v["psk"] = firstNonempty(q.Get("psk"), password, username)
		version, err := strconv.Atoi(firstNonempty(q.Get("version"), "4"))
		if err != nil || version < 1 || version > 6 {
			return node{}, errors.New("Snell version must be between 1 and 6")
		}
		v["version"], v["udp"] = version, version >= 3
		setText(v, "userkey", q.Get("userkey"))
		setText(v, "mode", q.Get("mode"))
		if reuse := q.Get("reuse"); reuse != "" {
			value, err := strconv.ParseBool(reuse)
			if err != nil {
				return node{}, errors.New("invalid Snell reuse option")
			}
			v["reuse"] = value
		}
		if mode := q.Get("obfs"); mode != "" && mode != "none" {
			v["obfs-opts"] = map[string]any{"mode": mode, "host": q.Get("obfs-host")}
		}
	case "hy2", "hysteria2", "trojan", "anytls":
		if hasPassword {
			username += ":" + password
		}
		v["password"] = username
		if scheme == "hy2" || scheme == "hysteria2" {
			v["type"] = "hysteria2"
			setText(v, "obfs", q.Get("obfs"))
			setText(v, "obfs-password", q.Get("obfs-password"))
			setText(v, "ports", q.Get("mport"))
			setText(v, "up", q.Get("up"))
			setText(v, "down", q.Get("down"))
		} else {
			v["udp"] = true
		}
		if plugin := q.Get("plugin"); scheme == "trojan" && isTrojanWebSocketPlugin(plugin) {
			if err := applyTrojanWebSocketPlugin(q, plugin); err != nil {
				return node{}, err
			}
		}
	case "tuic":
		if hasPassword {
			v["uuid"], v["password"] = username, password
		} else {
			v["token"] = username
		}
		setText(v, "congestion-controller", q.Get("congestion_control"))
		setText(v, "udp-relay-mode", q.Get("udp_relay_mode"))
	case "http", "https", "socks", "socks5", "socks5-tls":
		if scheme == "https" || scheme == "socks5-tls" {
			v["tls"] = true
		}
		if strings.HasPrefix(scheme, "socks") {
			v["type"], v["udp"] = "socks5", true
		} else {
			v["type"] = "http"
		}
		setText(v, "username", username)
		setText(v, "password", password)
	}
	if scheme != "ss" && scheme != "snell" {
		if err := setTLS(v, q); err != nil {
			return node{}, err
		}
		if scheme == "vless" || scheme == "trojan" {
			if err := setTransport(v, q); err != nil {
				return node{}, err
			}
		}
	}
	return node{values: v}, validateEndpoint(v)
}

func renameNodeLink(link, name string) (string, error) {
	head, _, _ := strings.Cut(link, "#")
	scheme, raw, _ := strings.Cut(head, "://")
	if !strings.EqualFold(scheme, "vmess") {
		fragment := url.URL{Fragment: name}
		return head + "#" + fragment.EscapedFragment(), nil
	}
	encoded, query, hasQuery := strings.Cut(raw, "?")
	if hasQuery {
		options, err := url.ParseQuery(query)
		if err != nil {
			return "", err
		}
		options.Set("remarks", name)
		return scheme + "://" + encoded + "?" + options.Encode(), nil
	}
	data, err := decodeBase64(encoded)
	if err != nil {
		return "", err
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(data, &body); err != nil {
		return "", err
	}
	body["ps"], _ = json.Marshal(name)
	data, err = json.Marshal(body)
	if err != nil {
		return "", err
	}
	return scheme + "://" + base64.StdEncoding.EncodeToString(data), nil
}

func parseVMess(raw string) (node, error) {
	head, fragment, _ := strings.Cut(raw, "#")
	encoded, query, hasQuery := strings.Cut(head, "?")
	data, err := decodeBase64(encoded)
	if err != nil {
		return node{}, errors.New("invalid VMess Base64 link")
	}
	name, _ := url.PathUnescape(fragment)
	if hasQuery {
		return parseShadowrocketVMess(string(data), query, name)
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil || body == nil {
		return node{}, errors.New("invalid VMess JSON link")
	}
	field := func(key string) string { return stringValue(body[key]) }
	v := map[string]any{
		"name": firstNonempty(field("ps"), name), "server": field("add"), "port": field("port"),
		"uuid": field("id"), "cipher": firstNonempty(field("scy"), "auto"),
	}
	q := url.Values{
		"type": {field("net")}, "path": {field("path")}, "host": {field("host")}, "headerType": {field("type")},
		"security": {field("tls")}, "sni": {field("sni")}, "alpn": {field("alpn")}, "fp": {field("fp")},
	}
	return finalizeVMess(v, q, field("aid"))
}

func parseShadowrocketVMess(authority, query, name string) (node, error) {
	credentials, endpoint, hasEndpoint := cutLast(authority, "@")
	cipher, uuid, hasUUID := strings.Cut(credentials, ":")
	if !hasEndpoint || !hasUUID || cipher == "" || uuid == "" || strings.ContainsAny(uuid, "@:\t\r\n ") {
		return node{}, errors.New("invalid Shadowrocket VMess authority")
	}
	server, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return node{}, errors.New("invalid VMess server or port")
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return node{}, errors.New("invalid VMess link options")
	}
	var network, path, host string
	switch q.Get("obfs") {
	case "websocket", "ws":
		network, path, host = "ws", q.Get("path"), q.Get("obfsParam")
	case "":
		network, path, host = q.Get("network"), firstNonempty(q.Get("wspath"), q.Get("path")), q.Get("wsHost")
	case "none":
	default:
		return node{}, fmt.Errorf("%w: Shadowrocket VMess obfs mode", unsupportedNode)
	}
	var security string
	switch q.Get("tls") {
	case "1":
		security = "tls"
	case "", "0":
	default:
		return node{}, errors.New("invalid Shadowrocket VMess TLS option")
	}
	v := map[string]any{
		"name": firstNonempty(q.Get("remarks"), name), "server": server, "port": port, "uuid": uuid, "cipher": cipher,
	}
	options := url.Values{
		"type": {network}, "path": {path}, "host": {host}, "security": {security}, "sni": {firstNonempty(q.Get("sni"), q.Get("peer"))},
	}
	return finalizeVMess(v, options, firstNonempty(q.Get("alterId"), q.Get("aid")))
}

func finalizeVMess(v map[string]any, q url.Values, aid string) (node, error) {
	alterID, err := strconv.Atoi(firstNonempty(aid, "0"))
	if err != nil || alterID < 0 {
		return node{}, errors.New("invalid VMess alterId")
	}
	v["type"], v["alterId"], v["udp"] = "vmess", alterID, true
	if err := setTLS(v, q); err != nil {
		return node{}, err
	}
	if err := setTransport(v, q); err != nil {
		return node{}, err
	}
	return node{values: v}, validateEndpoint(v)
}

func setTLS(v map[string]any, q url.Values) error {
	serverName := firstNonempty(q.Get("sni"), q.Get("peer"))
	serverKey := "sni"
	switch v["type"] {
	case "vless", "vmess":
		serverKey = "servername"
	}
	setText(v, serverKey, serverName)
	setText(v, "client-fingerprint", q.Get("fp"))
	setText(v, "fingerprint", firstNonempty(q.Get("pinSHA256"), q.Get("pcs")))
	setText(v, "name-cert-verify", q.Get("vcn"))
	if alpn := q.Get("alpn"); alpn != "" {
		v["alpn"] = strings.Split(alpn, ",")
	}
	if insecure := firstNonempty(q.Get("allowInsecure"), q.Get("insecure")); insecure != "" {
		value, err := strconv.ParseBool(insecure)
		if err != nil {
			return errors.New("invalid certificate verification option")
		}
		v["skip-cert-verify"] = value
	}
	switch q.Get("security") {
	case "tls":
		if v["type"] == "vmess" || v["type"] == "vless" {
			v["tls"] = true
		}
	case "reality":
		if q.Get("pbk") == "" {
			return errors.New("REALITY requires a public key")
		}
		v["tls"] = true
		v["reality-opts"] = map[string]any{"public-key": q.Get("pbk"), "short-id": q.Get("sid")}
		if v["client-fingerprint"] == nil {
			v["client-fingerprint"] = "chrome"
		}
	case "", "none":
	default:
		return fmt.Errorf("%w: TLS security mode", unsupportedNode)
	}
	return nil
}

func setTransport(v map[string]any, q url.Values) error {
	network, path, host := q.Get("type"), q.Get("path"), q.Get("host")
	switch network {
	case "", "tcp", "raw":
		if header := q.Get("headerType"); header != "" && header != "none" {
			return fmt.Errorf("%w: TCP header type", unsupportedNode)
		}
		return nil
	case "ws", "websocket", "httpupgrade":
		v["network"] = "ws"
		opts := map[string]any{"path": firstNonempty(path, "/")}
		if host != "" {
			opts["headers"] = map[string]any{"Host": host}
		}
		if network == "httpupgrade" {
			opts["v2ray-http-upgrade"] = true
		}
		v["ws-opts"] = opts
	case "grpc":
		v["network"] = "grpc"
		opts := map[string]any{"grpc-service-name": firstNonempty(q.Get("serviceName"), path)}
		setText(opts, "grpc-authority", q.Get("authority"))
		setText(opts, "grpc-mode", q.Get("mode"))
		v["grpc-opts"] = opts
	case "xhttp", "splithttp":
		if q.Get("extra") != "" {
			return fmt.Errorf("%w: XHTTP extra options", unsupportedNode)
		}
		v["network"] = "xhttp"
		v["xhttp-opts"] = map[string]any{"path": firstNonempty(path, "/"), "host": host, "mode": firstNonempty(q.Get("mode"), "auto")}
	case "http", "h2":
		v["network"] = network
		if network == "h2" {
			v["h2-opts"] = map[string]any{"host": strings.Split(host, ","), "path": firstNonempty(path, "/")}
		} else {
			v["http-opts"] = map[string]any{"path": []string{firstNonempty(path, "/")}, "headers": map[string]any{"Host": strings.Split(host, ",")}}
		}
	default:
		return fmt.Errorf("%w: transport", unsupportedNode)
	}
	return nil
}

func escapeTrojanPluginQuery(query string) string {
	params := strings.Split(query, "&")
	for i, param := range params {
		key, value, _ := strings.Cut(param, "=")
		decodedKey, err := url.QueryUnescape(key)
		if err != nil || decodedKey != "plugin" {
			continue
		}
		if plugin, err := url.QueryUnescape(value); err == nil && isTrojanWebSocketPlugin(plugin) {
			params[i] = key + "=" + strings.ReplaceAll(value, ";", "%3B")
		}
	}
	return strings.Join(params, "&")
}

func isTrojanWebSocketPlugin(plugin string) bool {
	name, options, _ := strings.Cut(plugin, ";")
	return name == "obfs-local" && strings.Contains(";"+options+";", ";obfs=websocket;")
}

func applyTrojanWebSocketPlugin(q url.Values, plugin string) error {
	_, options, _ := strings.Cut(plugin, ";")
	opts := make(map[string]string)
	for option := range strings.SplitSeq(options, ";") {
		key, value, ok := strings.Cut(option, "=")
		switch key {
		case "obfs", "obfs-host", "obfs-uri":
		default:
			return fmt.Errorf("%w: Trojan plugin option", unsupportedNode)
		}
		if _, exists := opts[key]; !ok || exists {
			return errors.New("invalid Trojan plugin options")
		}
		opts[key] = value
	}
	if network := q.Get("type"); network != "" && network != "ws" && network != "websocket" {
		return errors.New("conflicting Trojan transport options")
	}
	q.Set("type", "ws")
	q.Set("host", firstNonempty(q.Get("host"), opts["obfs-host"]))
	q.Set("path", firstNonempty(q.Get("path"), opts["obfs-uri"]))
	return nil
}

func setSSPlugin(v map[string]any, raw string) error {
	parts := strings.Split(raw, ";")
	opts := map[string]any{}
	for _, part := range parts[1:] {
		key, value, hasValue := strings.Cut(part, "=")
		if key != "" {
			if hasValue {
				opts[key] = value
			} else {
				opts[key] = true
			}
		}
	}
	switch parts[0] {
	case "simple-obfs", "obfs-local", "obfs":
		v["plugin"] = "obfs"
		v["plugin-opts"] = map[string]any{"mode": opts["obfs"], "host": opts["obfs-host"]}
	case "v2ray-plugin":
		v["plugin"], v["plugin-opts"] = parts[0], opts
	default:
		return fmt.Errorf("%w: Shadowsocks plugin", unsupportedNode)
	}
	return nil
}

func validateEndpoint(v map[string]any) error {
	host := stringValue(v["server"])
	port, err := strconv.Atoi(stringValue(v["port"]))
	if host == "" || strings.ContainsAny(host, " \t\r\n,#;[]/=") || (strings.Contains(host, ":") && net.ParseIP(host) == nil) || err != nil || port < 1 || port > 65535 {
		return errors.New("invalid proxy server or port")
	}
	v["port"] = port
	if strings.TrimSpace(stringValue(v["name"])) == "" {
		v["name"] = net.JoinHostPort(host, strconv.Itoa(port))
	}
	var required []string
	switch v["type"] {
	case "ss", "ssr":
		required = []string{"cipher", "password"}
	case "vless", "vmess":
		required = []string{"uuid"}
	case "trojan", "anytls", "hysteria2":
		required = []string{"password"}
	case "snell":
		required = []string{"psk"}
		if value := stringValue(v["version"]); value != "" {
			version, err := strconv.Atoi(value)
			if err != nil || version < 1 || version > 6 {
				return errors.New("Snell version must be between 1 and 6")
			}
			v["version"] = version
		}
	case "tuic":
		if stringValue(v["token"]) == "" {
			required = []string{"uuid", "password"}
		}
	}
	for _, key := range required {
		if stringValue(v[key]) == "" {
			return fmt.Errorf("proxy is missing %s", key)
		}
	}
	return nil
}

func decodeBase64(value string) ([]byte, error) {
	value = strings.TrimRight(strings.Join(strings.Fields(value), ""), "=")
	if data, err := base64.RawStdEncoding.DecodeString(value); err == nil {
		return data, nil
	}
	return base64.RawURLEncoding.DecodeString(value)
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func cutLast(value, sep string) (string, string, bool) {
	index := strings.LastIndex(value, sep)
	if index < 0 {
		return value, "", false
	}
	return value[:index], value[index+len(sep):], true
}

func setText(values map[string]any, key, value string) {
	if value != "" {
		values[key] = value
	}
}

func stringValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case int, int64, uint64, float64, bool:
		return fmt.Sprint(v)
	default:
		return ""
	}
}
