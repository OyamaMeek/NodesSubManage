package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestFormatNodeLinkRoundTrip(t *testing.T) {
	ss := base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:p@ss:密码"))
	for _, tc := range []struct{ name, input, prefix string }{
		{"vmess standard", "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"东京 #1 &","add":"2001:db8::1","port":"8443","id":"fixture-uuid","aid":"3","scy":"aes-128-gcm","net":"ws","type":"none","host":"ws.example","path":"/path?x=1&y=2","tls":"tls","sni":"tls.example","alpn":"h2,http/1.1","fp":"chrome"}`)), "vmess://"},
		{"vmess shadowrocket", "vmess://" + base64.StdEncoding.EncodeToString([]byte("auto:fixture-uuid@[2001:db8::2]:443")) + "?obfs=websocket&path=%2Fpath&obfsParam=ws.example&tls=1&peer=tls.example&remarks=Shadowrocket", "vmess://"},
		{"vless reality", "vless://fixture-uuid@edge.example:443?security=reality&pbk=pub%2Bkey&sid=abcd&flow=xtls-rprx-vision&packetEncoding=xudp&sni=tls.example&fp=chrome#Reality", "vless://"},
		{"vless ws", "vless://fixture-uuid@[2001:db8::3]:8443?security=tls&encryption=custom&type=ws&host=ws.example&path=%2Fweb%3Fx%3D1&pinSHA256=pin%3D&vcn=cert.example&alpn=h2,http%2F1.1&allowInsecure=1#%E8%8A%82%E7%82%B9%20%23%25%26", "vless://"},
		{"vless httpupgrade", "vless://fixture-uuid@edge.example:80?type=httpupgrade&host=upgrade.example&path=%2Fup#Upgrade", "vless://"},
		{"vless grpc", "vless://fixture-uuid@edge.example:443?type=grpc&serviceName=service&authority=grpc.example&mode=multi#GRPC", "vless://"},
		{"vless xhttp", "vless://fixture-uuid@edge.example:443?type=xhttp&host=xhttp.example&path=%2Fpath&mode=stream-one#XHTTP", "vless://"},
		{"vless h2", "vless://fixture-uuid@edge.example:443?type=h2&host=one.example,two.example&path=%2Fh2#H2", "vless://"},
		{"vless http", "vless://fixture-uuid@edge.example:443?type=http&host=one.example,two.example&path=%2Fhttp%2Ca#HTTP", "vless://"},
		{"trojan ws", "trojan://p%40ss%3Aword@edge.example:443?type=ws&host=ws.example&path=%2Fweb&sni=tls.example&fp=chrome&allowInsecure=1#Trojan", "trojan://"},
		{"trojan plain link", "trojan://fixture@edge.example:443#Trojan", "trojan://fixture@edge.example:443#Trojan"},
		{"ss obfs", "ss://" + ss + "@edge.example:443?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dobfs.example#Obfs", "ss://"},
		{"ss v2ray", "ss://" + ss + "@edge.example:443?plugin=v2ray-plugin%3Btls%3Bpath%3D%2Fweb%3Bmux%3Bmode%3Dwebsocket%3Bhost%3Dws.example#V2Ray", "ss://"},
		{"snell", "snell://p%40ss%3Akey@edge.example:443?version=5&reuse=true&mode=http&userkey=a%2Bb&obfs=tls&obfs-host=obfs.example#Snell", "snell://"},
		{"hysteria2", "hysteria2://p%25ss%3Aword@edge.example:443?obfs=salamander&obfs-password=obfs%40secret&mport=443,5000-5010&up=50&down=100&sni=tls.example&alpn=h3&allowInsecure=1#HY2", "hysteria2://"},
		{"tuic v4", "tuic://tok%3Aen%40sample@edge.example:443?congestion_control=bbr&udp_relay_mode=native&sni=tls.example&alpn=h3#TUIC4", "tuic://"},
		{"tuic v5", "tuic://fixture-uuid:p%40ss%3Aword@edge.example:443?congestion_control=cubic&udp_relay_mode=quic&sni=tls.example&pinSHA256=pin%3D#TUIC5", "tuic://"},
		{"anytls", "anytls://p%26ss%3Aword@edge.example:443?sni=tls.example&vcn=cert.example&fp=safari&alpn=h2#AnyTLS", "anytls://"},
		{"http", "http://user%40sample:p%3Aword@edge.example:80#Name", "http://"},
		{"https", "https://edge.example:443?sni=tls.example&allowInsecure=1#Name", "https://"},
		{"socks5", "socks5://edge.example:1080#Name", "socks5://"},
		{"socks5 tls", "socks5-tls://user%3Aname:p%3Fword@[2001:db8::4]:443?sni=tls.example&pinSHA256=pin%3D#Name", "socks5-tls://"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, err := parseLink(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			link, err := formatNodeLink(n)
			if err != nil {
				t.Fatal(err)
			}
			reparsed, err := parseLink(link)
			if err != nil || !reflect.DeepEqual(reparsed.values, n.values) || !strings.HasPrefix(link, tc.prefix) {
				t.Fatalf("round-trip changed parsed fields or scheme: %v", err)
			}
			switch tc.name {
			case "vmess standard", "vmess shadowrocket":
				data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "vmess://"))
				if err != nil {
					t.Fatal(err)
				}
				var decoded map[string]string
				if err := json.Unmarshal(data, &decoded); err != nil {
					t.Fatal(err)
				}
				if decoded["v"] != "2" || decoded["type"] != "none" || decoded["port"] != fmt.Sprint(n.values["port"]) ||
					decoded["add"] != n.values["server"] || decoded["aid"] != fmt.Sprint(n.values["alterId"]) {
					t.Fatal("unexpected V2RayN JSON envelope")
				}
			case "ss v2ray":
				u, _ := url.Parse(link)
				if u.Query().Get("plugin") != "v2ray-plugin;host=ws.example;mode=websocket;mux;path=/web;tls" {
					t.Fatal("v2ray-plugin options are not sorted")
				}
			case "vless ws":
				if !strings.Contains(link, "@[2001:db8::3]:8443?") ||
					!strings.HasSuffix(link, "#"+(&url.URL{Fragment: n.name()}).EscapedFragment()) {
					t.Fatal("unexpected IPv6 authority or fragment escaping")
				}
			}
		})
	}
	for _, transport := range []struct{ network, query, path, host string }{
		{"tcp", "", "", ""},
		{"httpupgrade", "type=httpupgrade&host=upgrade.example&path=%2Fup", "/up", "upgrade.example"},
		{"grpc", "type=grpc&serviceName=service", "service", ""},
		{"xhttp", "type=xhttp&host=xhttp.example&path=%2Fx&mode=auto", "/x", "xhttp.example"},
		{"h2", "type=h2&host=one.example,two.example&path=%2Fh2", "/h2", "one.example,two.example"},
		{"http", "type=http&host=one.example,two.example&path=%2Fhttp", "/http", "one.example,two.example"},
	} {
		t.Run("vmess "+transport.network, func(t *testing.T) {
			n, err := parseLink("vless://fixture-uuid@edge.example:443?" + transport.query + "#Name")
			if err != nil {
				t.Fatal(err)
			}
			n.values["type"], n.values["skip-cert-verify"] = "vmess", false
			n.values["tfo"], n.values["interface-name"], n.values["ip-version"] = true, "eth0", "ipv6"
			link, err := formatNodeLink(n)
			if err != nil {
				t.Fatal(err)
			}
			data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "vmess://"))
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]string
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded["net"] != transport.network || decoded["path"] != transport.path || decoded["host"] != transport.host ||
				decoded["aid"] != "0" || decoded["scy"] != "auto" || decoded["tls"] != "" {
				t.Fatal("incorrect VMess transport or default parameters")
			}
			reparsed, err := parseLink(link)
			for _, key := range []string{"name", "server", "port", "uuid", "network", "ws-opts", "grpc-opts", "xhttp-opts", "h2-opts", "http-opts"} {
				if err != nil || !reflect.DeepEqual(reparsed.values[key], n.values[key]) {
					t.Fatalf("VMess round-trip changed %s: %v", key, err)
				}
			}
		})
	}
}

func TestFormatNodeLinkV2RayPluginFlags(t *testing.T) {
	nodes, _, err := parseClashNodes(`proxies:
  - name: Disabled flags
    type: ss
    server: edge.example
    port: 443
    cipher: aes-128-gcm
    password: fixture
    plugin: v2ray-plugin
    plugin-opts: {tls: false, mux: false, host: ws.example}`)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("invalid Shadowsocks fixture: %v", err)
	}
	link, err := formatNodeLink(nodes[0])
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseLink(link)
	want := map[string]any{"host": "ws.example", "mux": "0"}
	if err != nil || !reflect.DeepEqual(parsed.values["plugin-opts"], want) {
		t.Fatalf("disabled plugin flags were lost or enabled: %v", err)
	}
}

func TestFormatNodeLinkRejectsUnrepresentableOptions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values map[string]any
	}{
		{"wireguard", map[string]any{"type": "wireguard"}},
		{"ssh", map[string]any{"type": "ssh"}},
		{"ssr", map[string]any{"type": "ssr"}},
		{"route", map[string]any{"dialer-proxy": "hop"}},
		{"unknown handshake", map[string]any{"custom-handshake": true}},
		{"invalid flag", map[string]any{"skip-cert-verify": map[string]any{"ignored": true}}},
		{"vmess insecure", map[string]any{"skip-cert-verify": true}},
		{"vmess pin", map[string]any{"fingerprint": "sha256"}},
		{"vmess verification name", map[string]any{"name-cert-verify": "cert.example"}},
		{"vmess reality", map[string]any{"reality-opts": map[string]any{"public-key": "key"}}},
		{"vmess grpc authority", map[string]any{"network": "grpc", "grpc-opts": map[string]any{"grpc-authority": "grpc.example"}}},
		{"vmess grpc mode", map[string]any{"network": "grpc", "grpc-opts": map[string]any{"grpc-mode": "multi"}}},
		{"grpc unknown path", map[string]any{"type": "vless", "network": "grpc", "grpc-opts": map[string]any{"grpc-service-name": "service", "path": "/other"}}},
		{"vmess xhttp mode", map[string]any{"network": "xhttp", "xhttp-opts": map[string]any{"mode": "stream-one"}}},
		{"vmess ws authorization", map[string]any{"network": "ws", "ws-opts": map[string]any{"headers": map[string]any{"Authorization": "fixture"}}}},
		{"vmess http paths", map[string]any{"network": "http", "http-opts": map[string]any{"path": []string{"/a", "/b"}}}},
		{"conflicting sni", map[string]any{"type": "vless", "servername": "one.example", "sni": "two.example"}},
		{"reality unknown field", map[string]any{"type": "vless", "reality-opts": map[string]any{"public-key": "key", "extra": true}}},
		{"mixed tuic credentials", map[string]any{"type": "tuic", "token": "token", "password": "fixture"}},
		{"unknown ss plugin", map[string]any{"type": "ss", "cipher": "aes-128-gcm", "password": "fixture", "plugin": "unknown"}},
		{"obfs delimiter", map[string]any{"type": "ss", "cipher": "aes-128-gcm", "password": "fixture", "plugin": "obfs", "plugin-opts": map[string]any{"mode": "http", "host": "edge.example;obfs=tls"}}},
		{"v2ray plugin escape", map[string]any{"type": "ss", "cipher": "aes-128-gcm", "password": "fixture", "plugin": "v2ray-plugin", "plugin-opts": map[string]any{"host": `edge.ex\ample`}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]any{"name": "Name", "type": "vmess", "server": "edge.example", "port": 443}
			if tc.values["type"] != "ss" {
				values["uuid"] = "fixture-uuid"
			}
			for key, value := range tc.values {
				values[key] = value
			}
			if link, err := formatNodeLink(node{values: values}); link != "" || !errors.Is(err, unsupportedNode) {
				t.Fatalf("unexpected result for an unrepresentable option: %v", err)
			}
		})
	}
}

func TestFormatNodeLinkNativeSurge(t *testing.T) {
	for _, tc := range []struct {
		name, config, kind string
		supported          bool
	}{
		{"client options", "snell, 192.0.2.1, 443, psk=fixture, version=4, Test-URL=https://test.example/ping, ecn=true, hybrid=false, block-quic=true, no-error-alert=true, hidden=true, skip-cert-verify=false, tfo=true, interface=en0", "snell", true},
		{"tls options", "trojan, 192.0.2.1, 443, password=fixture, sni=tls.example, skip-cert-verify=true, test-url=https://test.example/ping", "trojan", true},
		{"positional auth", "https, 192.0.2.1, 443, user, \"p=ass\", test-url=https://test.example/ping", "http", true},
		{"unknown option", "snell, 192.0.2.1, 443, psk=fixture, test-url=https://test.example/ping, custom-handshake=true", "", false},
		{"routed", "snell, 192.0.2.1, 443, psk=fixture, underlying-proxy=hop", "", false},
		{"extra positional", "https, 192.0.2.1, 443, user, password, extra, test-url=https://test.example/ping", "", false},
		{"extra vmess handshake", "vmess, 192.0.2.1, 443, username=fixture, vmess-aead=false, test-url=https://test.example/ping", "", false},
		{"conflicting password", "https, 192.0.2.1, 443, user, pass, password=different, test-url=https://test.example/ping", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes, skipped, err := parseSurgeNodes("[Proxy]\nName = " + tc.config)
			if err != nil || skipped != 0 || len(nodes) != 1 {
				t.Fatalf("invalid Surge fixture: %v", err)
			}
			link, err := formatNodeLink(nodes[0])
			if !tc.supported {
				if !errors.Is(err, unsupportedNode) {
					t.Fatalf("unexpected result for unsupported Surge config: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			n, err := parseLink(link)
			original := nodes[0].values
			if err != nil || n.kind() != tc.kind || strings.Contains(link, "test-url") {
				t.Fatalf("unexpected native round-trip: %v", err)
			}
			for _, key := range []string{"port", "psk", "version", "username", "password", "sni", "tls"} {
				if !reflect.DeepEqual(n.values[key], original[key]) {
					t.Errorf("native round-trip changed %s", key)
				}
			}
			if tc.kind == "trojan" && n.values["skip-cert-verify"] != true {
				t.Error("client options masked the original certificate policy")
			}
		})
	}
}

func TestAdminNodeLink(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "unused")
	writeFixture(t, dir, "nodes.txt", "trojan://fixture-link-secret@192.0.2.1:443?type=ws&host=edge.test&path=%2Fws#Primary")
	writeFixture(t, dir, "other.yaml", "proxies: [{name: Other, type: ssh, server: 192.0.2.2, port: 22, username: sample, password: other-link-secret}]")
	config = strings.Replace(config, "{file: nodes.txt}]", "{file: nodes.txt}, {file: other.yaml}]", 1)
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	if strings.Contains(page, "fixture-link-secret") || strings.Contains(page, "other-link-secret") {
		t.Fatal("home rendered node credentials")
	}
	details := nodeDetailsURLFromPage(t, page, "/nodes/details/demo/0/")
	endpoint := strings.Replace(details, "/details/", "/link/", 1)
	res, body := requestAdminTest(t, server, "GET", endpoint, "", nil, false)
	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("Cache-Control") != "private, no-store" ||
		strings.Contains(body, "fixture-link-secret") {
		t.Fatalf("anonymous request returned %d, allowed caching or disclosed credentials", res.StatusCode)
	}
	check := func(name string, port int) {
		t.Helper()
		res, body := requestNodeFolderTest(t, server, "GET", endpoint, nil, http.StatusOK)
		if res.Header.Get("Cache-Control") != "private, no-store" || res.Header.Get("Content-Type") != "application/json" ||
			strings.Contains(body, `\u0026`) || !strings.Contains(body, "&") {
			t.Fatal("unexpected cache headers, media type or JSON escaping")
		}
		var result struct{ Link string }
		if err := json.Unmarshal([]byte(body), &result); err != nil {
			t.Fatal(err)
		}
		n, err := parseLink(result.Link)
		if err != nil || n.name() != name || n.values["port"] != port || n.values["password"] != "fixture-link-secret" {
			t.Fatalf("share link did not round-trip %q on port %d", name, port)
		}
	}
	check("Primary", 443)
	_, detail := requestNodeFolderTest(t, server, "GET", details, nil, http.StatusOK)
	var edit struct{ Config, Revision string }
	if err := json.Unmarshal([]byte(detail), &edit); err != nil {
		t.Fatal(err)
	}
	update := strings.NewReplacer("Primary", "Updated", "443", "8443").Replace(edit.Config)
	requestNodeFolderTest(t, server, "POST", details, url.Values{"config": {update}, "revision": {edit.Revision}}, http.StatusNoContent)
	check("Updated", 8443)
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	token := nodeFolderTestToken(t, page, "Updated")
	requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{"node_token": {token}, "confirm": {"1"}}, http.StatusSeeOther)
	requestNodeFolderTest(t, server, "GET", endpoint, nil, http.StatusNotFound)
	requestNodeFolderTest(t, server, "GET", "/nodes/link/demo/0/unknown", nil, http.StatusNotFound)
	other := nodeDetailsURLFromPage(t, page, "/nodes/details/demo/1/")
	_, body = requestNodeFolderTest(t, server, "GET", strings.Replace(other, "/details/", "/link/", 1), nil, http.StatusUnprocessableEntity)
	if strings.TrimSpace(body) != "该节点包含分享链接不支持的协议或参数，无法复制链接。" {
		t.Fatal("unexpected unsupported link error")
	}
}
