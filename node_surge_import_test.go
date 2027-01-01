package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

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
