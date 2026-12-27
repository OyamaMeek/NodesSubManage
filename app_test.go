package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const realityLink = "vless://2cae91b3-f85c-433b-88ee-a002b9ed6d61@192.0.2.10:443?security=reality&type=tcp&flow=xtls-rprx-vision&sni=example.com&fp=chrome&pbk=dwrjY6KiAMPxKdlF7T4AWFXXBtsxeHCXtBQYeCOdZV4&sid=0123456789abcdef#HK%20Reality"

func TestSurgeVLESSRealityUsesNativeChromeDefault(t *testing.T) {
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	link := strings.Replace(realityLink, "&flow=xtls-rprx-vision", "&encryption=none", 1)
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - node: '%s'\n", link))
	var out bytes.Buffer
	if err := run(t.Context(), []string{"convert", "-config", path, "-target", "surge"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"vless, 192.0.2.10, 443", "reality-public-key=", "reality-short-id=0123456789abcdef", "sni=example.com", "username=2cae91b3-f85c-433b-88ee-a002b9ed6d61"} {
		if !strings.Contains(out.String(), required) {
			t.Errorf("Surge VLESS missing %q", required)
		}
	}
	for _, unsupported := range []string{"client-fingerprint=", "tls=true", "flow=", "encryption=none"} {
		if strings.Contains(out.String(), unsupported) {
			t.Errorf("Surge VLESS includes %q", unsupported)
		}
	}
}

func TestExportNodeFlagsKeepPolicyReferences(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "nodes.yaml", `proxies:
  - {name: JP-Edge, type: ss, server: 192.0.2.1, port: 443, cipher: aes-128-gcm, password: fixture}
  - {name: 🇯🇵 JP-Edge, type: ss, server: 192.0.2.2, port: 443, cipher: aes-128-gcm, password: fixture}
  - {name: UK-Relay, type: ss, server: 192.0.2.3, port: 443, cipher: aes-128-gcm, password: fixture, dialer-proxy: JP-Edge}
  - {name: US-West, type: ss, server: 192.0.2.4, port: 443, cipher: aes-128-gcm, password: fixture}
  - {name: MY01, type: ss, server: 192.0.2.5, port: 443, cipher: aes-128-gcm, password: fixture}
  - {name: ShangHai-aTrust, type: ss, server: 192.0.2.6, port: 443, cipher: aes-128-gcm, password: fixture}
  - {name: Mystery, type: ss, server: 192.0.2.7, port: 443, cipher: aes-128-gcm, password: fixture}
`)
	writeFixture(t, dir, "routing.ini", "[custom]\ncustom_proxy_group=Japan`select`^JP-\ncustom_proxy_group=Proxy`select`[]UK-Relay`[]Japan\nruleset=JP-Edge,[]DOMAIN,fixture.example\nruleset=Proxy,[]FINAL\nenable_rule_generator=true\n")
	path := writeFixture(t, dir, "profiles.yaml", "profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - file: nodes.yaml\n")
	for _, target := range []string{"surge", "clash"} {
		t.Run(target, func(t *testing.T) {
			var out bytes.Buffer
			if err := run(t.Context(), []string{"convert", "-config", path, "-target", target}, &out); err != nil {
				t.Fatal(err)
			}
			names := []string{"🇯🇵 JP-Edge (2)", "🇯🇵 JP-Edge", "🇬🇧 UK-Relay", "🇺🇸 US-West", "🇲🇾 MY01", "🇨🇳 ShangHai-aTrust", "Mystery"}
			const rule = "DOMAIN,fixture.example,🇯🇵 JP-Edge (2)"
			if target == "clash" {
				var config clashConfig
				if err := yaml.Unmarshal(out.Bytes(), &config); err != nil {
					t.Fatal(err)
				}
				var proxyNames []string
				for _, proxy := range config.Proxies {
					proxyNames = append(proxyNames, stringValue(proxy["name"]))
				}
				if !slices.Equal(proxyNames, names) || config.Proxies[2]["dialer-proxy"] != names[0] || !slices.Contains(config.Rules, rule) {
					t.Fatalf("Clash proxies or rule reference were incorrect:\n%s", &out)
				}
				if !slices.Equal(stringList(config.ProxyGroups[0]["proxies"]), []string{names[0]}) || !slices.Equal(stringList(config.ProxyGroups[1]["proxies"]), []string{names[2], "Japan"}) {
					t.Fatalf("Clash policy group references were incorrect:\n%s", &out)
				}
				return
			}
			for i, name := range names {
				if !strings.Contains(out.String(), fmt.Sprintf("\n%s = ss, 192.0.2.%d,", name, i+1)) {
					t.Errorf("Surge export missing proxy %s", name)
				}
			}
			for _, entry := range []string{"Japan = select, 🇯🇵 JP-Edge (2)\n", "Proxy = select, 🇬🇧 UK-Relay, Japan\n", "underlying-proxy=🇯🇵 JP-Edge (2)\n", rule + "\n"} {
				if !strings.Contains(out.String(), entry) {
					t.Errorf("Surge export missing policy reference %q:\n%s", entry, &out)
				}
			}
		})
	}
}

func TestConvertConfiguredSources(t *testing.T) {
	dir := t.TempDir()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			fmt.Fprint(w, base64.RawStdEncoding.EncodeToString([]byte(realityLink+"\nss://YWVzLTEyOC1nY206dGVzdA@192.0.2.12:443#US%20SS")))
		case "/domains.yaml":
			fmt.Fprint(w, "payload:\n  - '+.example.org'\n  - static.example.net\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	writeFixture(t, dir, "nodes.conf", "[Proxy]\nHK Snell = snell, 192.0.2.11, 443, psk=sample, version=4, reuse=true\n")
	writeFixture(t, dir, "inline.list", "IP-CIDR,192.0.2.0/24,no-resolve\n")
	writeFixture(t, dir, "groups.txt", "HK`select`!!GROUP=provider!!^HK\nMain`select`[]HK`^(?!HK).*\n")
	writeFixture(t, dir, "routing.ini", fmt.Sprintf("[custom]\ncustom_proxy_group=!!import:groups.txt\nruleset=DIRECT,inline.list\nruleset=HK,clash-domain:%s/domains.yaml,86400\nruleset=Main,[]FINAL\nenable_rule_generator=true\noverwrite_original_rules=true\n", upstream.URL))
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    token: '%s'\n    rules: routing.ini\n    sources:\n      - name: provider\n        url: %s/sub\n      - name: local\n        file: nodes.conf\n", testToken, upstream.URL))
	for _, tc := range []struct {
		target string
		want   []string
	}{
		{"clash", []string{"type: vless", "short-id: 0123456789abcdef", "type: snell", "version: 4", "type: ss", "IP-CIDR,192.0.2.0/24,DIRECT,no-resolve", "DOMAIN-SUFFIX,example.org,HK", "DOMAIN,static.example.net,HK", "MATCH,Main"}},
		{"surge", []string{"[Proxy]", "🇭🇰 HK Reality = vless, 192.0.2.10, 443", "reality-short-id=0123456789abcdef", "🇭🇰 HK Snell = snell, 192.0.2.11, 443", "psk=sample", "reuse=true", "version=4", "HK = select, 🇭🇰 HK Reality\nMain = select, HK, 🇺🇸 US SS", "IP-CIDR,192.0.2.0/24,DIRECT,no-resolve\nDOMAIN-SUFFIX,example.org,HK\nDOMAIN,static.example.net,HK\nFINAL,Main"}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			var out bytes.Buffer
			if err := run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", tc.target}, &out); err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output missing %q:\n%s", want, &out)
				}
			}
		})
	}
}

const testToken = "test-only-profile-token-0123456789"

func TestSubscriptionRequiresProfileToken(t *testing.T) {
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	writeFixture(t, dir, "profiles.yaml.settings.json", enabledSubscriptionTestState)
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink))
	app, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(app.handler())
	defer server.Close()
	for _, tc := range []struct {
		path string
		code int
		want string
	}{
		{"/healthz", 200, "ok"},
		{"/sub/home/clash", 404, ""},
		{"/sub/missing/clash?token=" + testToken, 404, ""},
		{"/sub/home/surge?token=" + testToken, 200, "reality-public-key="},
		{"/sub/home/clash?token=" + testToken, 200, "reality-opts:"},
	} {
		response, err := server.Client().Get(server.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		var body bytes.Buffer
		_, err = body.ReadFrom(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != tc.code || !strings.Contains(body.String(), tc.want) {
			t.Errorf("%s: status %d, body %q, read error %v", strings.Split(tc.path, "?")[0], response.StatusCode, body.String(), err)
		}
		if tc.want == "" && strings.Contains(body.String(), "192.0.2.10") {
			t.Error("unauthorized request returned node data")
		}
	}
}

func TestUnsupportedSurgeTransportKeepsMihomoNode(t *testing.T) {
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	path := writeFixture(t, dir, "profiles.yaml", "profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - node: 'trojan://test@192.0.2.20:443?type=grpc&serviceName=svc#gRPC'\n      - node: 'snell://secret@192.0.2.21:443?version=4#Snell'\n")
	var out bytes.Buffer
	err := run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", "surge"}, &out)
	if err != nil || !strings.Contains(out.String(), "Snell = snell") || strings.Contains(out.String(), "gRPC =") {
		t.Fatalf("Surge conversion: %v\n%s", err, &out)
	}
	out.Reset()
	err = run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", "clash"}, &out)
	if err != nil || !strings.Contains(out.String(), "grpc-service-name: svc") {
		t.Fatalf("Clash conversion: %v\n%s", err, &out)
	}
}

func TestRuleAfterCatchAllIsRejected(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "rules.ini", "[custom]\nruleset=DIRECT,[]FINAL\nruleset=REJECT,[]DOMAIN,example.org\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: rules.ini\n    sources:\n      - node: '%s'\n", realityLink))
	var out bytes.Buffer
	err := run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", "clash"}, &out)
	if err == nil || !strings.Contains(err.Error(), "catch-all") || out.Len() != 0 {
		t.Fatalf("expected a catch-all order error without partial output, got %v and %q", err, &out)
	}
}

func TestSubconverterPreferenceSections(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "pref.ini", "[proxy_groups]\ncustom_proxy_group=Selected`select`!!GROUPID=1\n[rulesets]\nenabled=true\nruleset=DIRECT,[]DOMAIN,example.org\nruleset=Selected,[]FINAL\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: pref.ini\n    sources:\n      - node: '%s'\n      - node: 'snell://secret@192.0.2.21:443?version=4#Snell'\n", realityLink))
	var out bytes.Buffer
	err := run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", "surge"}, &out)
	if err != nil || !strings.Contains(out.String(), "Selected = select, Snell\n") || !strings.Contains(out.String(), "DOMAIN,example.org,DIRECT\nFINAL,Selected") {
		t.Fatalf("preference sections were not applied: %v\n%s", err, &out)
	}
}

func TestMixedClientRulesRetainOrderAndReportSkippedEntries(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "profiles.yaml.settings.json", enabledSubscriptionTestState)
	writeFixture(t, dir, "rules.ini", "[custom]\nruleset=REJECT,[]URL-REGEX,^https://example.org/ad\nruleset=DIRECT,[]DOMAIN,example.org\nruleset=Proxy,[]FINAL\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    token: '%s'\n    rules: rules.ini\n    sources:\n      - node: '%s'\n", testToken, realityLink))
	app, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(app.handler())
	defer server.Close()
	for _, target := range []string{"clash", "surge"} {
		req, err := http.NewRequest(http.MethodGet, server.URL+"/sub/home/"+target, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+testToken)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		_, err = out.ReadFrom(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: status %d, body %q, read error %v", target, res.StatusCode, &out, err)
		}
		if target == "clash" && (res.Header.Get("X-Nodesub-Skipped-Rules") != "1" || strings.Contains(out.String(), "URL-REGEX") || !strings.Contains(out.String(), "DOMAIN,example.org,DIRECT\n    - MATCH,Proxy")) {
			t.Errorf("unexpected Clash export:\n%s", &out)
		}
		if target == "surge" && (res.Header.Get("X-Nodesub-Skipped-Rules") != "0" || !strings.Contains(out.String(), "URL-REGEX,^https://example.org/ad,REJECT\nDOMAIN,example.org,DIRECT\nFINAL,Proxy")) {
			t.Errorf("unexpected Surge export:\n%s", &out)
		}
	}
}

func TestMihomoImportPreservesConnectionOptions(t *testing.T) {
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	writeFixture(t, dir, "nodes.yaml", `proxies:
  - name: Snell
    type: snell
    server: 192.0.2.15
    port: 443
    psk: sample
    version: 6
    mode: unshaped
  - name: Trojan
    type: trojan
    server: 192.0.2.16
    port: 443
    password: sample
    network: ws
    ws-opts:
      path: /connected
      headers: {Host: example.com}
`)
	path := writeFixture(t, dir, "profiles.yaml", "profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - file: nodes.yaml\n")
	var out bytes.Buffer
	for _, target := range []string{"clash", "surge"} {
		out.Reset()
		err := run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", target}, &out)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"mode: unshaped", "path: /connected"}
		if target == "surge" {
			want = []string{"mode=unshaped", "ws-path=/connected", "ws-headers=Host:example.com"}
		}
		for _, value := range want {
			if !strings.Contains(out.String(), value) {
				t.Errorf("%s missing %q:\n%s", target, value, &out)
			}
		}
	}
}

func TestShadowsocksAcceptsStandardBase64UserInfo(t *testing.T) {
	link := "ss://YWVzLTEyOC1nY206Pz8/@192.0.2.5:443#SIP002"
	n, err := parseLink(link)
	if err != nil {
		t.Fatal(err)
	}
	if n.values["cipher"] != "aes-128-gcm" || n.values["password"] != "???" {
		t.Fatal("expected the original cipher and password")
	}
}

func TestSurgeIPv6ProxyHost(t *testing.T) {
	const key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	const options = "encrypt-method=2022-blake3-aes-256-gcm, password=" + key + ", udp-relay=true"
	for _, tc := range []struct{ name, input, want string }{
		{"link", "ss://2022-blake3-aes-256-gcm:" + key + "@[2001:db8::1]:28467#Example", "ss, 2001:db8::1, 28467, " + options},
		{"clash", "proxies:\n  - {name: Example, type: http, server: '2001:db8::1', port: 28467}", "http, 2001:db8::1, 28467"},
		{"native", "[Proxy]\nExample = ss, [2001:db8::1], 28467, " + options, "ss, 2001:db8::1, 28467, " + options},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes, skipped, err := parseNodes([]byte(tc.input))
			if err != nil || skipped != 0 || len(nodes) != 1 {
				t.Fatalf("parseNodes: %d nodes, %d skipped, %v", len(nodes), skipped, err)
			}
			n := nodes[0]
			original := slices.Clone(n.surgeFields)
			got, err := surgeProxy(n)
			if err != nil || got != tc.want {
				t.Errorf("surgeProxy = %q, %v, want %q", got, err, tc.want)
			}
			if !slices.Equal(original, n.surgeFields) || n.values["server"] != "2001:db8::1" {
				t.Error("Surge export changed the source node")
			}
			link, err := formatNodeLink(n)
			if err != nil || !strings.Contains(link, "[2001:db8::1]:28467") {
				t.Errorf("invalid IPv6 share link: %q, %v", link, err)
			}
		})
	}
}

func TestSurgeNativeCredentialsRoundTrip(t *testing.T) {
	input := `[Proxy]
Native = trojan, 192.0.2.8, 443, password="example, with \"quotes\"", sni=example.com, alpn="h2,http/1.1"
`
	nodes, skipped, err := parseNodes([]byte(input))
	if err != nil || skipped != 0 || len(nodes) != 1 || nodes[0].clashError != nil {
		t.Fatalf("failed to parse native Surge proxy: %v", err)
	}
	n := nodes[0]
	if n.values["password"] != `example, with "quotes"` || strings.Join(stringList(n.values["alpn"]), "/") != "h2/http/1.1" {
		t.Fatal("quoted values changed during import")
	}
}

func TestSurgeRuleBaseAndTemplateRenderBothFormats(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "profiles.yaml.settings.json", enabledSubscriptionTestState)
	var upstream *httptest.Server
	upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/happa.ini":
			fmt.Fprintf(w, "[custom]\r\nsurge_rule_base=%s/happa.conf\r\nenable_rule_generator=false\r\noverwrite_original_rules=false\r\ncustom_proxy_group=Proxy`select`[]All Proxies`[]JP`[]DIRECT\r\ncustom_proxy_group=All Proxies`select`.*\r\ncustom_proxy_group=China`select`[]DIRECT`[]All Proxies\r\ncustom_proxy_group=Global`select`[]Proxy`[]All Proxies\r\ncustom_proxy_group=Final`select`[]Proxy`[]DIRECT\r\ncustom_proxy_group=JP`select`^JP-\r\n\r\n[template]\r\ndns_server=dns-server = 1.1.1.1, 1.0.0.1\r\nchaoxing_host=mooc.example.edu = server:https://dns.alidns.com/dns-query\r\nudp_443_rule=AND,((PROTOCOL,UDP), (DEST-PORT,443)),REJECT-NO-DROP\r\nstun_rule=PROTOCOL,STUN,REJECT\r\ndot_rule=PROTOCOL,DOT,All Proxies\r\nua_rule=USER-AGENT,WeChat*,DIRECT\r\nreject_rule=RULE-SET,%s/lists/reject-no-drop.conf,REJECT-NO-DROP,extended-matching\r\nlan_china_rule=RULE-SET,%s/lists/Lan.list,China\r\nlan_direct_rule=RULE-SET,%s/lists/Lan.list,DIRECT\r\nglobal_domain_rule=DOMAIN-SET,%s/lists/Global_Domain.list,Global\r\nwechat_cn_rule=AND,((OR,((PROCESS-NAME,WeChat),(DOMAIN-SUFFIX,qpic.cn))),(GEOIP,CN)),DIRECT\r\ngeoip_cn_rule=GEOIP,CN,DIRECT\r\nfinal_rule=FINAL,Final,dns-failed\r\n",
				upstream.URL, upstream.URL, upstream.URL, upstream.URL, upstream.URL)
		case "/happa.conf":
			fmt.Fprint(w, "# Happa base\r\n[General]\r\nwifi-assist = false\r\n{{ local.dns_server }}\r\n\r\n[Proxy]\r\n# generated\r\n\r\n[Proxy Group]\r\n# generated\r\n\r\n[Rule]\r\n{{ local.udp_443_rule }}\r\n{{ local.stun_rule }}\r\n{{ local.dot_rule }}\r\n{{ local.ua_rule }}\r\n{{ local.reject_rule }}\r\n{{ local.lan_china_rule }}\r\n{{ local.global_domain_rule }}\r\n{{ local.wechat_cn_rule }}\r\n{{ local.lan_direct_rule }}\r\n{{ local.geoip_cn_rule }}\r\n{{ local.final_rule }}\r\n\r\n[Host]\r\n{{ local.chaoxing_host }}\r\nmtalk.google.com = 108.177.125.188\r\n\r\n[MITM]\r\nskip-server-cert-verify = true\r\n\r\n[Script]\r\nDaily = type=cron,cronexp=4 8 * * ?,script-path=https://example.org/one.js\r\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    token: '%s'\n    rules: %s/happa.ini\n    sources:\n      - node: 'ss://YWVzLTEyOC1nY206dGVzdA@192.0.2.12:443#JP-Tokyo-1'\n", testToken, upstream.URL))
	app, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(app.handler())
	defer server.Close()

	res, err := server.Client().Get(server.URL + "/sub/home/surge?token=" + testToken)
	if err != nil {
		t.Fatal(err)
	}
	var surgeOut bytes.Buffer
	_, _ = surgeOut.ReadFrom(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("surge status %d: %s", res.StatusCode, &surgeOut)
	}
	surgeText := surgeOut.String()
	for _, want := range []string{
		"wifi-assist = false",
		"dns-server = 1.1.1.1, 1.0.0.1",
		"JP-Tokyo-1 = ss, 192.0.2.12, 443",
		"JP = select, 🇯🇵 JP-Tokyo-1",
		"AND,((PROTOCOL,UDP), (DEST-PORT,443)),REJECT-NO-DROP",
		"RULE-SET," + upstream.URL + "/lists/reject-no-drop.conf,REJECT-NO-DROP,extended-matching",
		"DOMAIN-SET," + upstream.URL + "/lists/Global_Domain.list,Global",
		"FINAL,Final,dns-failed",
		"[Host]\nmooc.example.edu = server:https://dns.alidns.com/dns-query",
		"[MITM]\nskip-server-cert-verify = true",
		"[Script]\nDaily = type=cron",
	} {
		if !strings.Contains(surgeText, want) {
			t.Errorf("surge output missing %q:\n%s", want, surgeText)
		}
	}
	if strings.Contains(surgeText, "{{") || strings.Contains(surgeText, "\r") {
		t.Errorf("surge output contains unrendered template or CR:\n%s", surgeText)
	}

	res, err = server.Client().Get(server.URL + "/sub/home/clash?token=" + testToken)
	if err != nil {
		t.Fatal(err)
	}
	var clashOut bytes.Buffer
	_, _ = clashOut.ReadFrom(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("clash status %d: %s", res.StatusCode, &clashOut)
	}
	if res.Header.Get("X-Nodesub-Skipped-Rules") != "3" {
		t.Errorf("expected 3 skipped Surge-only rules (STUN, DOT, USER-AGENT), got %q", res.Header.Get("X-Nodesub-Skipped-Rules"))
	}
	clashText := clashOut.String()
	for _, want := range []string{
		"rule-providers:",
		"behavior: classical",
		"behavior: domain",
		"format: text",
		upstream.URL + "/lists/reject-no-drop.conf",
		upstream.URL + "/lists/Global_Domain.list",
		"AND,((NETWORK,UDP),(DST-PORT,443)),REJECT",
		"RULE-SET,reject-no-drop,REJECT",
		"RULE-SET,Lan,China",
		"RULE-SET,Lan,DIRECT",
		"RULE-SET,Global_Domain,Global",
		"AND,((OR,((PROCESS-NAME,WeChat),(DOMAIN-SUFFIX,qpic.cn))),(GEOIP,CN)),DIRECT",
		"GEOIP,CN,DIRECT",
		"MATCH,Final",
	} {
		if !strings.Contains(clashText, want) {
			t.Errorf("clash output missing %q:\n%s", want, clashText)
		}
	}
	if strings.Contains(clashText, "REJECT-NO-DROP") || strings.Contains(clashText, "USER-AGENT") || strings.Contains(clashText, "PROTOCOL,STUN") || strings.Contains(clashText, "extended-matching") {
		t.Errorf("clash output contains Surge-only syntax:\n%s", clashText)
	}
	if strings.Count(clashText, upstream.URL+"/lists/Lan.list") != 1 {
		t.Errorf("expected duplicate Lan.list rule-provider to be deduplicated:\n%s", clashText)
	}
}

func TestClashRuleBaseAndTemplatePreservesBaseSettings(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "clash-base.yaml", "mixed-port: 7897\nallow-lan: true\nmode: rule\nlog-level: {{ local.log_level }}\ndns:\n  enable: true\nrules:\n  - DOMAIN,base.example,DIRECT\n")
	writeFixture(t, dir, "routing.ini", "[custom]\nclash_rule_base=clash-base.yaml\nenable_rule_generator=true\noverwrite_original_rules=false\ncustom_proxy_group=Proxy`select`.*\nruleset=Proxy,[]DOMAIN,extra.example\nruleset=Proxy,[]FINAL\n[template]\nlog_level=warning\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - node: '%s'\n", realityLink))
	var out bytes.Buffer
	if err := run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", "clash"}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"mixed-port: 7897", "allow-lan: true", "log-level: warning", "dns:", "DOMAIN,base.example,DIRECT", "DOMAIN,extra.example,Proxy", "MATCH,Proxy"} {
		if !strings.Contains(text, want) {
			t.Errorf("clash output missing %q:\n%s", want, text)
		}
	}
}

func TestUndefinedTemplateVariableFails(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "base.conf", "[General]\n{{ local.missing_var }}\n")
	writeFixture(t, dir, "routing.ini", "[custom]\nsurge_rule_base=base.conf\nenable_rule_generator=false\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - node: '%s'\n", realityLink))
	var out bytes.Buffer
	err := run(context.Background(), []string{"convert", "-config", path, "-profile", "home", "-target", "surge"}, &out)
	if err == nil || !strings.Contains(err.Error(), "missing_var") {
		t.Fatalf("expected undefined template variable error, got %v", err)
	}
}

func writeMinimalRouting(t *testing.T, dir string) {
	t.Helper()
	writeFixture(t, dir, "routing.ini", "[custom]\n")
}

func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
