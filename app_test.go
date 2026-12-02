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
	"strings"
	"testing"
)

const realityLink = "vless://2cae91b3-f85c-433b-88ee-a002b9ed6d61@192.0.2.10:443?security=reality&type=tcp&flow=xtls-rprx-vision&sni=example.com&fp=chrome&pbk=dwrjY6KiAMPxKdlF7T4AWFXXBtsxeHCXtBQYeCOdZV4&sid=0123456789abcdef#HK%20Reality"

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
		{"surge", []string{"[Proxy]", "HK Reality = vless, 192.0.2.10, 443", "reality-short-id=0123456789abcdef", "HK Snell = snell, 192.0.2.11, 443", "psk=sample", "reuse=true", "version=4", "HK = select, HK Reality\nMain = select, HK, US SS", "IP-CIDR,192.0.2.0/24,DIRECT,no-resolve\nDOMAIN-SUFFIX,example.org,HK\nDOMAIN,static.example.net,HK\nFINAL,Main"}},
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
