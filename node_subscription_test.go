package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type importSession struct {
	server *httptest.Server
	cookie map[string]string
}

func TestImportBackupValidation(t *testing.T) {
	config := profileConfig{Profiles: map[string]profile{
		"home": {Sources: []source{{Node: realityLink}}, Token: testToken},
		"work": {Sources: []source{{Node: realityLink}}, Token: testToken},
	}}
	a := &app{base: appState{config: config}}
	feed := nodeSubscription{URL: "https://example.org/feed?token=upstream"}
	for _, tc := range []struct {
		name     string
		profile  string
		subs     []nodeSubscription
		imported string
		valid    bool
	}{
		{"valid", "home", []nodeSubscription{feed}, "[Proxy]\nNode = trojan, 192.0.2.5, 443, password=test", true},
		{"unknown profile", "missing", []nodeSubscription{feed}, "", false},
		{"duplicate", "home", []nodeSubscription{feed, feed}, "", false},
		{"invalid source", "home", []nodeSubscription{{URL: "file:///nodes.conf"}}, "", false},
		{"own subscription", "home", []nodeSubscription{{URL: "https://example.org/sub/home/surge?token=" + testToken}}, "", false},
		{"profile cycle", "home", []nodeSubscription{{URL: "https://example.org/sub/work?token=" + testToken}}, "", false},
		{"multiple entries", "home", nil, "[Proxy]\nNode = trojan, 192.0.2.5, 443, password=test\nExtra = direct", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := dataBackup{Version: backupVersion, profileConfig: config}
			b.Settings.NodeSubscriptions = map[string][]nodeSubscription{
				tc.profile: tc.subs,
				"work":     {{URL: "https://example.org/sub/home?token=" + testToken}},
			}
			if tc.imported != "" {
				b.Settings.ImportedNodes = map[string][]string{tc.profile: {tc.imported}}
			}
			data, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.decodeBackup(bytes.NewReader(data)); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, decode error: %v", tc.valid, err)
			}
		})
	}
}

func TestImportFormRejectsMixedSources(t *testing.T) {
	for _, body := range []string{
		"links=abc&subscription_name=A",
		"links=abc&mode=subscription&subscription_url=https%3A%2F%2Fexample.org",
		"mode=surge&import_data=abc&subscription_name=A",
		"mode=subscription&import_data=abc&node_name=A",
		"mode=subscription&import_data=abc&mode=surge",
	} {
		r := httptest.NewRequest("POST", "/nodes", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if parseImportForm(httptest.NewRecorder(), r) == nil {
			t.Errorf("accepted mixed import: %s", body)
		}
	}
}

func startImportSession(t *testing.T, config string) importSession {
	t.Helper()
	server := httptest.NewServer(loadAdminTestApp(t, config).handler())
	t.Cleanup(server.Close)
	return importSession{server, assertCredentialLogin(t, server, "admin", adminTestToken, http.StatusSeeOther)}
}

func (s importSession) request(t *testing.T, path string, form url.Values, status int) string {
	t.Helper()
	method := "GET"
	if form != nil {
		method = "POST"
	}
	res, body := requestAdminTest(t, s.server, method, path, form.Encode(), s.cookie, false)
	if res.StatusCode != status {
		t.Fatalf("%s %s returned %d, want %d", method, path, res.StatusCode, status)
	}
	return body
}

func importField(t *testing.T, page, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(page, `name="`+name+`" value="`)
	value, _, closed := strings.Cut(rest, `"`)
	if !found || !closed || value == "" {
		t.Fatalf("missing import field %q", name)
	}
	return html.UnescapeString(value)
}

func TestAdminImportSources(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    token: '%s'\n    rules: routing.ini\n    sources: [{node: '%s'}]\n", testToken, realityLink))
	s := startImportSession(t, path)
	page := s.request(t, "/nodes/new", nil, 200)
	for _, label := range []string{"分享链接", "导入订阅", "Surge 配置文件"} {
		if !strings.Contains(page, label) {
			t.Errorf("missing import mode %q", label)
		}
	}
	for mode, field := range map[string]string{"subscription": "subscription_url", "surge": "surge_file"} {
		page := s.request(t, "/nodes/new?mode="+mode, nil, 200)
		if !strings.Contains(page, `name="`+field+`"`) || !strings.Contains(page, `name="group"`) || strings.Contains(page, `name="profile"`) {
			t.Errorf("invalid single-profile form for %s", mode)
		}
	}
	for _, path := range []string{"/nodes/preview", "/nodes", "/nodes/subscriptions/remove"} {
		if res, _ := requestAdminTest(t, s.server, "POST", path, "mode=subscription", nil, false); res.StatusCode != 401 {
			t.Errorf("anonymous %s returned %d", path, res.StatusCode)
		}
		headers := map[string]string{"Cookie": s.cookie["Cookie"], "Origin": "https://foreign.example"}
		if res, _ := requestAdminTest(t, s.server, "POST", path, "mode=subscription", headers, false); res.StatusCode != 403 {
			t.Errorf("cross-origin %s returned %d", path, res.StatusCode)
		}
	}
}

func TestAdminSubscriptionFollowsUpstream(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	config := fmt.Sprintf("profiles:\n  home: &main\n    rules: routing.ini\n    token: '%s'\n    sources: [{node: '%s'}]\n  work: *main\n", testToken, realityLink)
	path := writeFixture(t, dir, "profiles.yaml", config)
	writeFixture(t, dir, "profiles.yaml.settings.json", enabledSubscriptionTestState)
	s := startImportSession(t, path)
	files := t.TempDir()
	writeFixture(t, files, "feed.conf", "[Proxy]\nFirst = trojan, 192.0.2.31, 443, password=initial\nOld = snell, 192.0.2.32, 443, psk=previous, version=4\n")
	upstream := httptest.NewServer(http.FileServer(http.Dir(files)))
	defer upstream.Close()
	address := upstream.URL + "/feed.conf?token=upstream-secret"
	s.request(t, "/nodes/preview", url.Values{"profile": {"home"}, "mode": {"subscription"}, "subscription_url": {s.server.URL + "/sub/home?token=" + testToken}}, 400)
	preview := url.Values{"profile": {"home"}, "mode": {"subscription"}, "subscription_url": {address}, "subscription_name": {"常用来源"}}
	page := s.request(t, "/nodes/preview", preview, 200)
	if !strings.Contains(page, "First") || !strings.Contains(page, "Old") || strings.Contains(page, "upstream-secret") || strings.Contains(page, `name="node_name"`) {
		t.Fatal("subscription preview has wrong nodes, editable upstream names, or an exposed URL")
	}
	if body := s.request(t, "/export", nil, 200); strings.Contains(body, address) || strings.Contains(body, "First") {
		t.Fatal("preview persisted the subscription")
	}
	save := url.Values{"profile": {"home"}, "mode": {"subscription"}, "import_data": {importField(t, page, "import_data")}, "new_group": {"订阅组"}}
	save.Set("profile", "work")
	s.request(t, "/nodes", save, 400)
	save.Set("profile", "home")
	s.request(t, "/nodes", save, 303)
	s.request(t, "/nodes", save, 409)
	if body := s.request(t, "/?profile=work", nil, 200); strings.Contains(body, "First") || strings.Contains(body, "常用来源") {
		t.Fatal("subscription leaked to another profile")
	}
	backup := s.request(t, "/export", nil, 200)
	if strings.Count(backup, address) != 1 || strings.Contains(backup, "password=initial") || strings.Contains(backup, "previous") {
		t.Fatal("backup should contain one URL and no upstream node snapshot")
	}
	group := importField(t, s.request(t, "/nodes/groups?profile=home", nil, 200), "group")
	writeFixture(t, files, "feed.conf", "[Proxy]\nFirst = trojan, 192.0.2.33, 443, password=changed\nNew = snell, 192.0.2.34, 443, psk=fresh, version=4\n")
	restarted := startImportSession(t, path)
	restored := startImportSession(t, writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, restored.server, backup, "1", "", true); res.StatusCode != 303 {
		t.Fatalf("restoring subscription failed with %d", res.StatusCode)
	}
	for _, session := range []importSession{s, restarted, restored} {
		page = session.request(t, "/?profile=home&group="+group, nil, 200)
		if !strings.Contains(page, "常用来源") || !strings.Contains(page, "192.0.2.33:443") || !strings.Contains(page, "192.0.2.34:443") || strings.Contains(page, "192.0.2.32") || strings.Contains(page, "upstream-secret") {
			t.Fatal("subscription list did not reflect the updated source and its group")
		}
		for _, target := range []string{"clash", "surge"} {
			body := session.request(t, "/download/home/"+target+"?group="+group, nil, 200)
			if !strings.Contains(body, "changed") || !strings.Contains(body, "fresh") || strings.Contains(body, "previous") || strings.Contains(body, "HK Reality") {
				t.Errorf("filtered %s download did not reflect upstream changes", target)
			}
			res, body := requestAdminTest(t, session.server, "GET", "/sub/home/"+target+"?token="+testToken, "", nil, false)
			if res.StatusCode != 200 || !strings.Contains(body, "changed") || !strings.Contains(body, "fresh") || strings.Contains(body, "previous") || strings.Contains(body, "upstream-secret") {
				t.Errorf("built-in %s subscription did not reflect upstream changes", target)
			}
		}
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"convert", "-config", path, "-profile", "home", "-target", "surge"}, &out); err != nil || !strings.Contains(out.String(), "192.0.2.34") {
		t.Fatalf("CLI omitted new upstream node: %v", err)
	}
	token := nodeFolderTestToken(t, page, "First")
	restored.request(t, "/nodes/group", url.Values{"node_token": {token}, "group": {"default"}}, 303)
	filtered := restored.request(t, "/download/home/surge?group="+group, nil, 200)
	if strings.Contains(filtered, "First") || !strings.Contains(filtered, "New") {
		t.Error("explicit default group did not override subscription group")
	}
	restored.request(t, "/nodes/delete", url.Values{"node_token": {token}, "confirm": {"1"}}, 303)
	if body := restored.request(t, "/download/home/surge", nil, 200); strings.Contains(body, "First") || !strings.Contains(body, "New") {
		t.Fatal("deleting one node affected the whole subscription")
	}
	upstream.Close()
	page = restored.request(t, "/?profile=home", nil, 200)
	if !strings.Contains(page, "无法读取") || strings.Contains(page, "upstream-secret") {
		t.Fatal("failed upstream was not identified safely")
	}
	remove := url.Values{"profile": {"home"}, "subscription_id": {importField(t, page, "subscription_id")}}
	restored.request(t, "/nodes/subscriptions/remove", remove, 400)
	remove.Set("confirm", "1")
	restored.request(t, "/nodes/subscriptions/remove", remove, 303)
	restored.request(t, "/download/home/surge", nil, 200)
	if backup := restored.request(t, "/export", nil, 200); strings.Contains(backup, "upstream-secret") || strings.Contains(backup, "First") {
		t.Fatal("removed subscription retained its URL or exclusions")
	}
}

func TestAdminSubscriptionInput(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	s := startImportSession(t, writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    sources: [{node: '%s'}]\n", realityLink)))
	files := t.TempDir()
	writeFixture(t, files, "empty.conf", "[Proxy]\nBypass = direct\n[Rule]\nFINAL,DIRECT\n")
	writeFixture(t, files, "data.yaml", "proxies: [{name: YAML-Feed, type: trojan, server: 192.0.2.65, port: 443, password: example}]")
	writeFixture(t, files, "encoded", base64.StdEncoding.EncodeToString([]byte("snell://example@192.0.2.66:443?version=4#Encoded-Feed")))
	upstream := httptest.NewServer(http.FileServer(http.Dir(files)))
	defer upstream.Close()
	for _, address := range []string{"", "file:///etc/hosts", "nodes.txt", "ftp://example.org", "https://", upstream.URL + "/empty.conf", upstream.URL + "/data.yaml#fragment"} {
		s.request(t, "/nodes/preview", url.Values{"mode": {"subscription"}, "subscription_url": {address}}, 400)
	}
	failure := s.request(t, "/nodes/preview", url.Values{"mode": {"subscription"}, "subscription_url": {upstream.URL + "/missing?token=upstream-secret"}}, 502)
	if strings.Contains(failure, "upstream-secret") {
		t.Error("upstream error page exposed credentials")
	}
	for file, name := range map[string]string{"data.yaml": "YAML-Feed", "encoded": "Encoded-Feed"} {
		form := url.Values{"mode": {"subscription"}, "subscription_url": {upstream.URL + "/" + file}}
		s.request(t, "/nodes", form, 400)
		page := s.request(t, "/nodes/preview", form, 200)
		if !strings.Contains(page, name) {
			t.Errorf("preview failed for %s", name)
		}
		s.request(t, "/nodes", url.Values{"mode": {"subscription"}, "import_data": {importField(t, page, "import_data") + "x"}}, 400)
	}
	if backup := s.request(t, "/export", nil, 200); strings.Contains(backup, upstream.URL) {
		t.Fatal("invalid or unconfirmed import changed settings")
	}
}
