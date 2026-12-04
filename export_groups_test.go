package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestConvertOmitsEmptyPolicyGroups(t *testing.T) {
	const groups = "custom_proxy_group=Proxy`select`[]TW`[]JP`[]DIRECT\n" +
		"custom_proxy_group=TW`select`[]HK`[]SG\n" +
		"custom_proxy_group=HK`select`^HK-\n" +
		"custom_proxy_group=JP`select`^JP-\n" +
		"custom_proxy_group=SG`select`^SG-\n"
	const jpNode = "  - {name: JP-Edge, type: ss, server: 192.0.2.1, port: 443, cipher: aes-128-gcm, password: fixture, dialer-proxy: HK}\n"
	const hkNode = "  - {name: HK-Edge, type: ss, server: 192.0.2.2, port: 443, cipher: aes-128-gcm, password: fixture}\n"
	const hkLegacyNode = "  - {name: HK-Legacy, type: vmess, server: 192.0.2.3, port: 443, uuid: 2cae91b3-f85c-433b-88ee-a002b9ed6d61, alterId: 1, cipher: auto}\n"
	for _, tc := range []struct {
		name, target, config string
	}{
		{"generated Surge", "surge", "ruleset=HK,[]DOMAIN,region.example\nruleset=Proxy,[]FINAL\n"},
		{"generated Clash", "clash", "ruleset=HK,[]DOMAIN,region.example\nruleset=Proxy,[]FINAL\n"},
		{"Surge base", "surge", "surge_rule_base=base.conf\nenable_rule_generator=false\n"},
		{"Surge base converted to Clash", "clash", "surge_rule_base=base.conf\nenable_rule_generator=false\n"},
		{"Clash base", "clash", "clash_rule_base=base.yaml\nenable_rule_generator=false\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFixture(t, dir, "base.conf", "[Rule]\nDOMAIN,region.example,HK\nFINAL,Proxy\n")
			writeFixture(t, dir, "base.yaml", "rules:\n  - DOMAIN,region.example,HK\n  - MATCH,Proxy\n")
			writeFixture(t, dir, "routing.ini", "[custom]\n"+groups+tc.config)
			path := writeFixture(t, dir, "profiles.yaml", "profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - file: nodes.yaml\n")
			nodes := "proxies:\n" + jpNode
			if tc.target == "surge" {
				nodes += hkLegacyNode
			}
			writeFixture(t, dir, "nodes.yaml", nodes)
			out := convertGroupsFixture(t, path, tc.target)
			if tc.target == "surge" {
				for _, absent := range []string{"\nHK =", "\nSG =", "\nTW =", "underlying-proxy="} {
					if strings.Contains(out, absent) {
						t.Errorf("unexpected %q in:\n%s", absent, out)
					}
				}
				for _, want := range []string{"\nProxy = select, JP, DIRECT\n", "\nJP = select, 🇯🇵 JP-Edge\n", "\nDOMAIN,region.example,DIRECT\nFINAL,Proxy\n"} {
					if !strings.Contains(out, want) {
						t.Errorf("missing %q in:\n%s", want, out)
					}
				}
			} else {
				var config clashConfig
				if err := yaml.Unmarshal([]byte(out), &config); err != nil {
					t.Fatal(err)
				}
				if len(config.ProxyGroups) != 2 || config.ProxyGroups[0]["name"] != "Proxy" || config.ProxyGroups[1]["name"] != "JP" ||
					!slices.Equal(stringList(config.ProxyGroups[0]["proxies"]), []string{"JP", "DIRECT"}) ||
					!slices.Equal(stringList(config.ProxyGroups[1]["proxies"]), []string{"🇯🇵 JP-Edge"}) {
					t.Errorf("unexpected Clash groups: %v", config.ProxyGroups)
				}
				if config.Proxies[0]["dialer-proxy"] != nil || !slices.Equal(config.Rules, []string{"DOMAIN,region.example,DIRECT", "MATCH,Proxy"}) {
					t.Errorf("unexpected Clash policy references:\n%s", out)
				}
			}

			writeFixture(t, dir, "nodes.yaml", "proxies:\n"+jpNode+hkNode)
			out = convertGroupsFixture(t, path, tc.target)
			want := []string{"\nProxy = select, TW, JP, DIRECT\n", "\nTW = select, HK\n", "\nHK = select, 🇭🇰 HK-Edge\n", "underlying-proxy=HK", "DOMAIN,region.example,HK"}
			if tc.target == "clash" {
				want = []string{"name: TW", "name: HK", " HK-Edge", "dialer-proxy: HK", "DOMAIN,region.example,HK"}
			}
			for _, entry := range want {
				if !strings.Contains(out, entry) {
					t.Errorf("restored region missing %q in:\n%s", entry, out)
				}
			}
		})
	}
}

func TestConvertWithNoMatchingPolicyGroups(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "routing.ini", "[custom]\ncustom_proxy_group=HK`select`^HK-\n")
	path := writeFixture(t, dir, "profiles.yaml", "profiles:\n  home:\n    rules: routing.ini\n    sources:\n      - node: 'ss://YWVzLTEyOC1nY206dGVzdA@192.0.2.1:443#JP-Edge'\n")
	for _, tc := range []struct{ target, want string }{{"surge", "FINAL,DIRECT"}, {"clash", "MATCH,DIRECT"}} {
		t.Run(tc.target, func(t *testing.T) {
			out := convertGroupsFixture(t, path, tc.target)
			if !strings.Contains(out, tc.want) || strings.Contains(out, "HK") {
				t.Fatalf("expected the implicit rule to remain DIRECT with no HK group:\n%s", out)
			}
		})
	}
}

func convertGroupsFixture(t *testing.T, path, target string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(t.Context(), []string{"convert", "-config", path, "-target", target}, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
