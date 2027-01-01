package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSurgeProxySources(t *testing.T) {
	const row = "HK-A = trojan, 192.0.2.51, 443, password=example"
	for label, input := range map[string]string{
		"section":       "\ufeff[Proxy]\r\n" + row,
		"profile":       "#!MANAGED-CONFIG https://example.org\n[General]\nloglevel = notify\n[proxy]\n" + row + "\n[Proxy Group]\nMain = select, HK-A\n[Rule]\nFINAL,Main",
		"rows":          "; HK proxies\n" + row,
		"base64Section": base64.StdEncoding.EncodeToString([]byte("[Proxy]\n" + row)),
		"base64Row":     base64.RawURLEncoding.EncodeToString([]byte(row)),
	} {
		t.Run(label, func(t *testing.T) {
			nodes, skipped, err := parseNodes([]byte(input))
			if err != nil || len(nodes) != 1 || skipped != 0 {
				t.Fatalf("parsed %d nodes, skipped %d: %v", len(nodes), skipped, err)
			}
			edit, err := nodeConfiguration(nodes[0])
			if err != nil || edit.Format != "Surge" || edit.Config != row {
				t.Fatalf("expected a native Surge node: %v", err)
			}
		})
	}
}

func TestProxyDetectionPreservesOtherFormats(t *testing.T) {
	for _, input := range []string{
		"trojan://password@192.0.2.54:443?sni=example.org&alpn=h2,http%2F1.1#Other",
		"proxies: [{name: Other, type: trojan, server: 192.0.2.54, port: 443, password: 'key=value,1'}]",
		"[{name: Other, type: trojan, server: 192.0.2.54, port: 443, password: 'key=value,1'}]",
	} {
		nodes, _, err := parseNodes([]byte(input))
		if err != nil || len(nodes) != 1 || nodes[0].name() != "Other" || len(nodes[0].surgeFields) != 0 {
			t.Fatalf("link or YAML misidentified: %v", err)
		}
	}
}

func TestAdminPastesSurgeProxy(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	config := fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources: [{node: '%s'}]\n", testToken, realityLink)
	s := startImportSession(t, writeFixture(t, dir, "profiles.yaml", config))
	if !strings.Contains(s.request(t, "/nodes/new", nil, 200), "[Proxy]") {
		t.Error("text import does not advertise [Proxy]")
	}
	const rows = "Relay = trojan, 192.0.2.52, 443, password=\"test,secret\", test-url=https://example.org/ping\nEdge = snell, 2001:db8::53, 443, psk=test-psk, version=4, underlying-proxy=Relay"
	const profile = "#!MANAGED-CONFIG https://example.org/?token=private-token\n[General]\nloglevel = notify\n[Proxy]\n" + rows + "\nLocal = direct\n[Proxy Group]\nTest = select, Relay\n[Rule]\nFINAL,Test"
	for _, invalid := range []string{"[Proxy]\nLocal = direct", "[Proxy Group]\nTest = select, DIRECT", "[Proxy]\n" + rows + "\nBroken = snell, bad, 0, psk=test"} {
		s.request(t, "/nodes/preview", url.Values{"links": {invalid}}, 400)
	}
	for _, input := range []string{"\ufeff[Proxy]\r\n" + strings.ReplaceAll(rows, "\n", "\r\n"), rows, profile} {
		page := s.request(t, "/nodes/preview", url.Values{"links": {input}}, 200)
		if strings.Count(page, `name="node_name"`) != 2 || !strings.Contains(page, "Relay") || !strings.Contains(page, "[2001:db8::53]:443") || !strings.Contains(page, "返回修改") {
			t.Fatal("missing proxy preview, names, addresses or edit button")
		}
		for _, secret := range []string{"test,secret", "test-psk", "private-token", "FINAL,Test"} {
			if strings.Contains(page, secret) {
				t.Error("preview included credentials or an unrelated section")
			}
		}
		if strings.Contains(s.request(t, "/export", nil, 200), "192.0.2.52") {
			t.Fatal("preview persisted pasted proxies")
		}
	}
	if page := s.uploadSurge(t, 200, rows); !strings.Contains(page, "Relay") || !strings.Contains(page, "Edge") {
		t.Fatal("proxy rows in a file were not recognized")
	}
	page := s.request(t, "/nodes/preview", url.Values{"links": {profile}}, 200)
	form := url.Values{"mode": {importField(t, page, "mode")}, "import_data": {importField(t, page, "import_data")}, "node_name": {"New Relay", ""}, "new_group": {"手动代理"}}
	form.Set("edit", "1")
	editor := s.request(t, "/nodes/preview", form, 200)
	if !strings.Contains(editor, "New Relay = trojan") || !strings.Contains(editor, "underlying-proxy=New Relay") ||
		strings.Contains(editor, "private-token") || strings.Contains(editor, "FINAL,Test") || strings.Count(editor, "[Proxy]\n") != 1 {
		t.Fatal("returning to the editor did not preserve one renamed [Proxy] section")
	}
	form.Del("edit")
	s.request(t, "/nodes", form, 303)
	s.request(t, "/nodes", form, 303)
	if list := s.request(t, "/", nil, 200); !strings.Contains(nodeFolderTestRow(t, list, "New Relay"), "手动代理") {
		t.Fatal("pasted proxies lost their selected group")
	}
	out := s.request(t, "/download/home/surge", nil, 200)
	if strings.Count(out, "192.0.2.52") != 1 || !strings.Contains(out, "underlying-proxy=New Relay") || !strings.Contains(out, "test-url=https://example.org/ping") {
		t.Fatal("native options, chain or deduplication changed after saving")
	}
	backup := s.request(t, "/export", nil, 200)
	if strings.Contains(backup, "private-token") || strings.Contains(backup, "FINAL,Test") || strings.Count(backup, "[Proxy]\\n") != 2 {
		t.Fatal("backup should contain only the two imported proxies")
	}
}

func TestSurgeImportRenamesProxyChain(t *testing.T) {
	entries := []string{
		"[Proxy]\nRelay = trojan, 192.0.2.80, 443, password=test",
		"[Proxy]\nExit = trojan, 192.0.2.81, 443, password=test, underlying-proxy=Relay",
	}
	nodes := []adminNode{{Name: "Relay"}, {Name: "Exit"}}
	if err := applyNodeImportNames(entries, nodes, []string{"New Relay", ""}); err != nil {
		t.Fatal(err)
	}
	for i, entry := range entries {
		parsed, _, err := parseNodes([]byte(entry))
		if err != nil || len(parsed) != 1 || parsed[0].name() != nodes[i].Name {
			t.Fatalf("invalid imported proxy %d: %v", i, err)
		}
		if i == 1 && parsed[0].values["dialer-proxy"] != "New Relay" {
			t.Fatal("renaming a proxy left a broken underlying-proxy reference")
		}
	}
}

func (s importSession) uploadSurge(t *testing.T, status int, configs ...string) string {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("mode", "surge"); err != nil {
		t.Fatal(err)
	}
	for _, config := range configs {
		part, err := writer.CreateFormFile("surge_file", "节点.conf")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, config); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "POST", s.server.URL+"/nodes/preview", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", s.cookie["Cookie"])
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res, err := s.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("Surge upload returned %d, want %d: %v", res.StatusCode, status, err)
	}
	return string(data)
}

func TestAdminImportsSurgeFile(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	config := fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources: [{node: '%s'}]\n", testToken, realityLink)
	path := writeFixture(t, dir, "profiles.yaml", config)
	s := startImportSession(t, path)
	const content = `#!MANAGED-CONFIG https://example.org/profile?token=never-store
[General]
loglevel = notify
[Proxy]
Native One = trojan, 192.0.2.44, 443, password="a,b #quoted", sni=example.org, test-url=https://example.org/check
Native Two = snell, 2001:db8::45, 443, psk=secret-psk, version=4
Pass = direct
[Proxy Group]
Remote group = select, Native One, Native Two
[Rule]
FINAL,REJECT
[Script]
private-script = type=http-request,pattern=.*,script-path=https://example.org/secret.js
`
	page := s.uploadSurge(t, 200, "\ufeff"+strings.ReplaceAll(content, "\n", "\r\n"))
	for _, want := range []string{`name="node_name" value="Native One"`, `name="node_name" value="Native Two"`, "[2001:db8::45]:443", "跳过 1"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing preview detail %q", want)
		}
	}
	for _, secret := range []string{"never-store", "secret-psk", "private-script", "Remote group", "#quoted"} {
		if strings.Contains(page, secret) {
			t.Errorf("preview leaked a secret or included an unrelated section: %s", secret)
		}
	}
	if list := s.request(t, "/", nil, 200); strings.Contains(list, "Native One") {
		t.Fatal("preview changed the node list")
	}
	save := url.Values{"mode": {"surge"}, "import_data": {importField(t, page, "import_data")}, "node_name": {"改名", "bad\nname"}, "new_group": {"文件节点"}}
	s.request(t, "/nodes", save, 400)
	save["node_name"] = []string{"改名", ""}
	s.request(t, "/nodes", save, 303)
	s.request(t, "/nodes", save, 303)
	backup := s.request(t, "/export", nil, 200)
	if !strings.Contains(backup, "secret-psk") || strings.Contains(backup, "never-store") || strings.Contains(backup, "private-script") || strings.Contains(backup, "Remote group") {
		t.Fatal("backup did not preserve only the selected proxy entries")
	}
	restored := startImportSession(t, writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, restored.server, backup, "1", "", true); res.StatusCode != 303 {
		t.Fatalf("restoring native Surge nodes failed with %d", res.StatusCode)
	}
	for _, session := range []importSession{startImportSession(t, path), restored} {
		list := session.request(t, "/", nil, 200)
		if !strings.Contains(nodeFolderTestRow(t, list, "改名"), "文件节点") || strings.Contains(list, "secret-psk") {
			t.Fatal("incorrect group or credentials in the node list")
		}
		details := nodeDetailsURLFromPage(t, list, "/nodes/details/home/1/")
		var native nodeEdit
		if err := json.Unmarshal([]byte(session.request(t, details, nil, 200)), &native); err != nil || native.Format != "Surge" || !strings.Contains(native.Config, `password="a,b #quoted"`) {
			t.Fatal("native Surge details lost the original fields")
		}
		surge := session.request(t, "/download/home/surge", nil, 200)
		if strings.Count(surge, "192.0.2.44") != 1 || !strings.Contains(surge, `改名 = trojan, 192.0.2.44, 443, password="a,b #quoted", sni=example.org, test-url=https://example.org/check`) ||
			!strings.Contains(surge, "Native Two = snell, 2001:db8::45, 443, psk=secret-psk, version=4") || strings.Contains(surge, "Remote group") || strings.Contains(surge, "never-store") {
			t.Error("Surge download lost native options, duplicated nodes, or included an unrelated section")
		}
		clash := session.request(t, "/download/home/clash", nil, 200)
		if !strings.Contains(clash, "2001:db8::45") || !strings.Contains(clash, "a,b #quoted") || strings.Contains(clash, "test-url") {
			t.Error("Clash download omitted a compatible proxy or included a Surge-only test URL")
		}
		session.request(t, "/nodes/delete", url.Values{"node_token": {nodeFolderTestToken(t, list, "改名")}, "confirm": {"1"}}, 303)
		surge = session.request(t, "/download/home/surge", nil, 200)
		if strings.Contains(surge, "192.0.2.44") || !strings.Contains(surge, "2001:db8::45") {
			t.Fatal("file nodes were not independently removable")
		}
	}
}

func TestAdminRejectsInvalidSurgeFile(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    sources: [{node: '%s'}]\n", realityLink))
	s := startImportSession(t, path)
	const valid = "[Proxy]\nValid = trojan, 192.0.2.49, 443, password=example\n"
	for _, content := range []string{"", "[General]\nloglevel = notify", "[Proxy]\nOnly = direct", "trojan://fixture@192.0.2.11:443#Share", valid + "Broken = snell, host, 0, psk=example\n"} {
		s.uploadSurge(t, 400, content)
	}
	s.uploadSurge(t, 400)
	s.uploadSurge(t, 400, valid, valid)
	s.request(t, "/nodes", url.Values{"mode": {"surge"}, "import_data": {"invalid"}}, 400)
	if backup := s.request(t, "/export", nil, 200); strings.Contains(backup, "192.0.2.49") {
		t.Fatal("failed file import wrote a partial batch")
	}
}
