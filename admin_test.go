package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const adminTestToken = "example-admin-test-token-0123456789"

func TestAdminRestoresJSONConfiguration(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	t.Setenv("NODESUB_RESTORE_TOKEN", testToken)
	t.Setenv("NODESUB_UNUSED_TEST_TOKEN", "unused-test-token-0123456789")
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	writeFixture(t, dir, "nodes.txt", "snell://fixture-secret@192.0.2.10:443?version=4#File%20Node\n")
	config := "sources:\n  main:\n    file: nodes.txt\nprofiles:\n  %s:\n    token_env: NODESUB_RESTORE_TOKEN\n    rules: routing.ini\n    sources: [{name: main}]\n"
	newServer := func(path string) *httptest.Server {
		t.Helper()
		a := loadAdminTestApp(t, path)
		server := httptest.NewServer(a.handler())
		t.Cleanup(server.Close)
		return server
	}
	original := newServer(writeFixture(t, dir, "original.yaml", fmt.Sprintf(config, "restored")))
	destinationPath := writeFixture(t, dir, "destination.yaml", fmt.Sprintf(config, "current"))
	destination := newServer(destinationPath)
	enableAdminTestSubscriptions(t, original)
	enableAdminTestSubscriptions(t, destination)
	const manualLink = "trojan://fixture-secret@192.0.2.11:443#Manual%20Node"
	if res, _ := requestAdminTest(t, original, "POST", "/nodes", url.Values{"links": {manualLink}}.Encode(), nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("adding a node before export returned %d", res.StatusCode)
	}
	_, page := requestAdminTest(t, original, "GET", "/", "", nil, true)
	_, token, _ := strings.Cut(page, `data-delete-token="`)
	token, _, _ = strings.Cut(token, `"`)
	if res, _ := requestAdminTest(t, original, "POST", "/nodes/delete", url.Values{"node_token": {token}, "confirm": {"1"}}.Encode(), nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("excluding a configured node before export returned %d", res.StatusCode)
	}
	res, backup := requestAdminTest(t, original, "GET", "/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.json")
	if res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Cache-Control") != "private, no-store" || strings.Contains(backup, adminTestToken) || strings.Contains(backup, testToken) {
		t.Fatal("backup response had incorrect headers or exposed environment credentials")
	}
	if res, page := requestAdminTest(t, destination, "GET", "/settings", "", nil, true); res.StatusCode != 200 || !strings.Contains(page, `action="/restore"`) || !strings.Contains(page, `enctype="multipart/form-data"`) {
		t.Fatalf("settings did not contain the upload form, status %d", res.StatusCode)
	}
	for _, tc := range []struct {
		name, input, confirm, origin string
		auth                         bool
		status                       int
	}{
		{"unauthenticated", backup, "1", "", false, 401},
		{"cross-origin", backup, "1", "https://foreign.example", true, 403},
		{"unconfirmed", backup, "", "", true, 400},
		{"malformed", "{", "1", "", true, 400},
		{"wrong version", `{"version":2,"profiles":{}}`, "1", "", true, 400},
		{"trailing data", backup + "{}", "1", "", true, 400},
		{"unconfigured local file", strings.Replace(backup, "nodes.txt", "other.txt", 1), "1", "", true, 400},
		{"unconfigured token environment", strings.Replace(backup, "NODESUB_RESTORE_TOKEN", "NODESUB_UNUSED_TEST_TOKEN", 1), "1", "", true, 400},
		{"unknown profile settings", strings.Replace(backup, `"imported_nodes": {`, `"imported_nodes": {"unknown":["`+manualLink+`"],`, 1), "1", "", true, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if res := uploadAdminBackup(t, destination, tc.input, tc.confirm, tc.origin, tc.auth); res.StatusCode != tc.status {
				t.Fatalf("restore returned %d, want %d", res.StatusCode, tc.status)
			}
			if res, body := requestAdminTest(t, destination, "GET", "/sub/current?token="+testToken, "", nil, false); res.StatusCode != 200 || !strings.Contains(body, "File Node") {
				t.Fatalf("rejected backup changed the previous subscription, status %d", res.StatusCode)
			}
		})
	}
	for range 2 {
		if res := uploadAdminBackup(t, destination, backup, "1", destination.URL, true); res.StatusCode != 303 || res.Header.Get("Location") != "/settings?restored=1" {
			t.Fatalf("restore returned %d, redirect %q", res.StatusCode, res.Header.Get("Location"))
		}
	}
	if res, page := requestAdminTest(t, destination, "GET", "/settings?restored=1", "", nil, true); res.StatusCode != 200 || !strings.Contains(page, "配置已恢复") {
		t.Fatalf("restore confirmation was missing, status %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, destination, "GET", "/sub/current?token="+testToken, "", nil, false); res.StatusCode != 404 {
		t.Fatalf("replaced subscription still returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, destination, "POST", "/settings", "ini_url=", nil, true); res.StatusCode != 303 {
		t.Fatalf("saving settings after restore returned %d", res.StatusCode)
	}
	for _, server := range []*httptest.Server{destination, newServer(destinationPath)} {
		for _, target := range []string{"clash", "surge"} {
			res, body := requestAdminTest(t, server, "GET", "/sub/restored/"+target+"?token="+testToken, "", nil, false)
			if res.StatusCode != 200 || !strings.Contains(body, "Manual Node") || strings.Contains(body, "File Node") {
				t.Fatalf("restored %s subscription returned %d with incorrect nodes", target, res.StatusCode)
			}
		}
	}
	var output bytes.Buffer
	if err := run(t.Context(), []string{"list", "-config", destinationPath}, &output); err != nil || output.String() != "restored\n" {
		t.Fatalf("CLI did not use restored profiles: %q, err %v", output.String(), err)
	}
	output.Reset()
	if err := run(t.Context(), []string{"convert", "-config", destinationPath, "-target", "surge"}, &output); err != nil || !strings.Contains(output.String(), "Manual Node") || strings.Contains(output.String(), "File Node") {
		t.Fatalf("CLI conversion did not use the restored nodes: %v", err)
	}
}

func uploadAdminBackup(t *testing.T, server *httptest.Server, backup, confirm, origin string, authenticated bool) *http.Response {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("backup", "nodesub-data.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, backup); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("confirm", confirm); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest("POST", server.URL+"/restore", &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	if authenticated {
		request.SetBasicAuth("admin", adminTestToken)
	}
	client := *server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	return response
}

func TestAutomaticSubscriptionMatchesClient(t *testing.T) {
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
		name, client, path, contentType, prefix string
	}{
		{"surge", "Surge/12900 (x86_64)", "", "text/plain", "#!MANAGED-CONFIG https://" + strings.TrimPrefix(server.URL, "http://") + "/sub/home/surge?token=" + testToken + "\n"},
		{"clash", "clash-verge/v2", "", "application/yaml", "mixed-port:"},
		{"unknown", "Mozilla/5.0", "", "application/yaml", "mixed-port:"},
		{"explicit", "Surge/12900", "/clash", "application/yaml", "mixed-port:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, body := requestAdminTest(t, server, "GET", "/sub/home"+tc.path+"?token="+testToken, "", map[string]string{"User-Agent": tc.client, "X-Forwarded-Proto": "https"}, false)
			if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), tc.contentType) || !strings.HasPrefix(body, tc.prefix) {
				t.Fatalf("status %d, type %s, body %q", res.StatusCode, res.Header.Get("Content-Type"), body)
			}
			if tc.path == "" && res.Header.Get("Vary") != "User-Agent" {
				t.Fatal("automatic response must vary by User-Agent")
			}
		})
	}
	res, _ := requestAdminTest(t, server, "GET", "/sub/home", "", nil, false)
	if res.StatusCode != 404 {
		t.Fatalf("unauthorized subscription returned %d", res.StatusCode)
	}
}

func TestAdminSettingsPinINIAndExportRestorableData(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	t.Setenv("NODESUB_SECOND_TEST_TOKEN", testToken)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/fixed.ini" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "[custom]\nruleset=DIRECT,[]DOMAIN,fixed.example\nruleset=Proxy,[]FINAL\n")
	}))
	defer upstream.Close()
	dir := t.TempDir()
	writeFixture(t, dir, "local.ini", "[custom]\nruleset=DIRECT,[]DOMAIN,local.example\n")
	config := fmt.Sprintf("sources:\n  main:\n    node: '%s'\nprofiles:\n  home:\n    rules: local.ini\n    token: '%s'\n    sources: [{name: main}]\n  work:\n    token_env: NODESUB_SECOND_TEST_TOKEN\n    sources: [{name: main}]\n", realityLink, testToken)
	path := writeFixture(t, dir, "profiles.yaml", config)
	newServer := func(path string) *httptest.Server {
		t.Helper()
		app := loadAdminTestApp(t, path)
		server := httptest.NewServer(app.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer(path)
	res, page := requestAdminTest(t, server, "GET", "/settings", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `value="" placeholder="https://document.happanetwork.com/HappaConfig/HappaConfig.ini"`) {
		t.Fatalf("settings page did not show the HappaConfig default, status %d", res.StatusCode)
	}
	enableAdminTestSubscriptions(t, server)
	for _, route := range []string{"/settings", "/export", "/download/home/clash", "/download/home/surge"} {
		res, _ := requestAdminTest(t, server, "GET", route, "", map[string]string{"Authorization": "Bearer " + testToken}, false)
		if res.StatusCode != 401 {
			t.Fatalf("subscription token accessed %s with status %d", route, res.StatusCode)
		}
	}
	form := url.Values{"ini_url": {upstream.URL + "/fixed.ini"}}.Encode()
	res, _ = requestAdminTest(t, server, "POST", "/settings", form, map[string]string{"Origin": "https://foreign.example"}, true)
	if res.StatusCode != 403 {
		t.Fatalf("cross-origin update returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/settings", form, nil, false)
	if res.StatusCode != 401 {
		t.Fatalf("unauthorized settings update returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/settings", form, nil, true)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/settings?saved=1" {
		t.Fatalf("saving settings returned %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = requestAdminTest(t, server, "POST", "/settings", "ini_url=file%3A%2F%2F%2Fetc%2Fhosts", nil, true)
	if res.StatusCode != 400 {
		t.Fatalf("non-HTTP setting returned %d", res.StatusCode)
	}
	server = newServer(path)
	res, page = requestAdminTest(t, server, "GET", "/settings", "", nil, true)
	if res.StatusCode != 200 || !strings.Contains(page, upstream.URL+"/fixed.ini") || !strings.Contains(page, server.URL+"/sub/home?token="+testToken) {
		t.Fatalf("missing saved URL or subscription in settings page, status %d", res.StatusCode)
	}
	for _, tc := range []struct{ path, file, want string }{
		{"/download/home/clash", "index.html", "DOMAIN,fixed.example,DIRECT"},
		{"/download/home/index.yaml", "index.html", "DOMAIN,fixed.example,DIRECT"},
		{"/download/work/surge", time.Now().UTC().Add(8*time.Hour).Format("060102") + ".conf", "DOMAIN,fixed.example,DIRECT\nFINAL,Proxy"},
	} {
		res, body := requestAdminTest(t, server, "GET", tc.path, "", nil, true)
		checkAttachment(t, res, tc.file)
		if !strings.Contains(body, tc.want) || strings.Contains(body, "local.example") || strings.Contains(body, "#!MANAGED-CONFIG") {
			t.Fatalf("invalid full configuration download for %s", tc.file)
		}
	}
	res, backup := requestAdminTest(t, server, "GET", "/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.json")
	if !strings.Contains(backup, `"token_env": "NODESUB_SECOND_TEST_TOKEN"`) || !strings.Contains(backup, `"name": "main"`) || strings.Contains(backup, adminTestToken) {
		t.Fatal("data export lost source links or disclosed administrator credentials")
	}
	restored := newServer(writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, restored, backup, "1", "", true); res.StatusCode != 303 {
		t.Fatalf("restoring the saved INI URL returned %d", res.StatusCode)
	}
	res, body := requestAdminTest(t, restored, "GET", "/sub/work/surge?token="+testToken, "", nil, false)
	if res.StatusCode != 200 || !strings.Contains(body, "DOMAIN,fixed.example,DIRECT") {
		t.Fatal("exported data could not restore the saved routing")
	}
	res, _ = requestAdminTest(t, server, "POST", "/settings", "ini_url=", nil, true)
	if res.StatusCode != 303 {
		t.Fatalf("clearing settings returned %d", res.StatusCode)
	}
	_, body = requestAdminTest(t, newServer(path), "GET", "/sub/home/clash?token="+testToken, "", nil, false)
	if !strings.Contains(body, "DOMAIN,local.example,DIRECT") || strings.Contains(body, "fixed.example") {
		t.Fatal("clearing the URL did not restore profile routing")
	}
}

func TestAdminDownloadUsesINIRuleBaseAndTemplate(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	var upstream *httptest.Server
	upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/custom.ini":
			fmt.Fprintf(w, "[custom]\nsurge_rule_base=%s/base.conf\nenable_rule_generator=false\noverwrite_original_rules=false\ncustom_proxy_group=Proxy`select`[]JP`[]DIRECT\ncustom_proxy_group=JP`select`^JP-\ncustom_proxy_group=Final`select`[]Proxy`[]DIRECT\n[template]\ndns_server=dns-server = 1.1.1.1\nrule_cn=RULE-SET,%s/China.list,DIRECT\nrule_final=FINAL,Final,dns-failed\n", upstream.URL, upstream.URL)
		case "/base.conf":
			fmt.Fprint(w, "[General]\n{{ local.dns_server }}\n\n[Proxy]\n\n[Proxy Group]\n\n[Rule]\n{{ local.rule_cn }}\n{{ local.rule_final }}\n\n[Host]\nexample.test = 192.0.2.1\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	dir := t.TempDir()
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  demo:\n    token: '%s'\n    sources:\n      - node: 'ss://YWVzLTEyOC1nY206dGVzdA@192.0.2.12:443#JP-Edge'\n", testToken))
	a := loadAdminTestApp(t, path)
	server := httptest.NewServer(a.handler())
	defer server.Close()

	form := url.Values{"ini_url": {upstream.URL + "/custom.ini"}}.Encode()
	res, _ := requestAdminTest(t, server, "POST", "/settings", form, nil, true)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("saving settings returned %d", res.StatusCode)
	}
	res, page := requestAdminTest(t, server, "GET", "/", "", nil, true)
	if res.StatusCode != 200 || !strings.Contains(page, `href="/download/demo/index.html"`) || !strings.Contains(page, `href="/download/demo/surge.conf"`) {
		t.Fatal("export menu did not link to configuration filenames")
	}
	res, surgeBody := requestAdminTest(t, server, "GET", "/download/demo/surge.conf", "", nil, true)
	checkAttachment(t, res, time.Now().UTC().Add(8*time.Hour).Format("060102")+".conf")
	for _, want := range []string{"dns-server = 1.1.1.1", "JP = select, 🇯🇵 JP-Edge", "RULE-SET," + upstream.URL + "/China.list,DIRECT", "FINAL,Final,dns-failed", "[Host]\nexample.test = 192.0.2.1"} {
		if !strings.Contains(surgeBody, want) {
			t.Errorf("downloaded surge config missing %q:\n%s", want, surgeBody)
		}
	}
	res, clashBody := requestAdminTest(t, server, "GET", "/download/demo/index.html", "", nil, true)
	checkAttachment(t, res, "index.html")
	if res.Header.Get("Content-Type") != "application/yaml; charset=utf-8" {
		t.Fatalf("Clash download returned media type %q", res.Header.Get("Content-Type"))
	}
	for _, want := range []string{"rule-providers:", upstream.URL + "/China.list", "RULE-SET,China,DIRECT", "MATCH,Final"} {
		if !strings.Contains(clashBody, want) {
			t.Errorf("downloaded clash config missing %q:\n%s", want, clashBody)
		}
	}
}

func TestAdminHomeListsNodesWithOneProfile(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/subscription" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintln(w, "trojan://sample@192.0.2.12:443#Remote%20Node")
	}))
	defer upstream.Close()
	dir := t.TempDir()
	writeFixture(t, dir, "nodes.txt", "snell://sample@192.0.2.10:443?version=4#File%20Node\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  demo:\n    sources:\n      - file: nodes.txt\n      - node: 'trojan://sample@192.0.2.11:443#Inline%%20Node'\n      - url: %s/unavailable\n      - url: %s/subscription\n", upstream.URL, upstream.URL))
	a := loadAdminTestApp(t, path)
	server := httptest.NewServer(a.handler())
	defer server.Close()
	res, page := requestAdminTest(t, server, "GET", "/", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "已添加节点") || !strings.Contains(page, "File Node") || !strings.Contains(page, "Inline Node") || !strings.Contains(page, "Remote Node") || !strings.Contains(page, "1 个来源无法读取") {
		t.Fatalf("single-profile home returned %d without the available nodes and source warning", res.StatusCode)
	}
	if strings.Contains(page, ">demo<") || strings.Contains(page, `name="ini_url"`) || strings.Contains(page, `name="links"`) {
		t.Fatal("home exposed the internal profile name, INI form, or node import form")
	}
	res, page = requestAdminTest(t, server, "GET", "/nodes/new", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `name="links"`) || strings.Contains(page, "订阅方案") || strings.Contains(page, ">demo<") {
		t.Fatalf("single-profile import returned %d with an unexpected profile choice", res.StatusCode)
	}
	form := url.Values{"links": {"trojan://sample@192.0.2.13:443#New%20Node"}}.Encode()
	res, page = requestAdminTest(t, server, "POST", "/nodes/preview", form, nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "New Node") || strings.Contains(page, ">demo<") || strings.Contains(page, `data-node-details-url=`) {
		t.Fatalf("preview without a profile field returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/nodes", form, nil, true)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/?nodes_saved=1#nodes" {
		t.Fatalf("single-profile save returned %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, page = requestAdminTest(t, server, "GET", res.Header.Get("Location"), "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "New Node") || !strings.Contains(page, "节点已保存") {
		t.Fatalf("home returned %d after save without the new node", res.StatusCode)
	}
	res, details := requestAdminTest(t, server, "GET", nodeDetailsURLFromPage(t, page, "/nodes/details/demo/4/"), "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(details, `server: 192.0.2.13`) {
		t.Fatalf("saved node details returned %d without its server", res.StatusCode)
	}
}

func TestAdminHomeShowsNodeDetails(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeFixture(t, dir, "nodes.yaml", `proxies:
  - name: '<script>Yaml Node</script>'
    type: trojan
    server: 2001:db8::10
    port: 443
    password: yaml-detail-password
    network: ws
    ws-opts:
      path: /nested
`)
	writeFixture(t, dir, "nodes.conf", "[Proxy]\nSurge Node = snell, 192.0.2.11, 443, psk=surge-detail-password, version=4, test-url=https://example.com/ping\n")
	path := writeFixture(t, dir, "profiles.yaml", "profiles:\n  demo:\n    sources:\n      - file: nodes.yaml\n      - file: nodes.conf\n")
	a := loadAdminTestApp(t, path)
	server := httptest.NewServer(a.handler())
	defer server.Close()

	res, page := requestAdminTest(t, server, "GET", "/", "", nil, false)
	if res.StatusCode != http.StatusSeeOther || strings.Contains(page, "detail-password") {
		t.Fatalf("unauthenticated home returned %d or exposed node configuration", res.StatusCode)
	}
	res, page = requestAdminTest(t, server, "GET", "/", "", nil, true)
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("administrator home returned %d with Cache-Control %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	for _, want := range []string{
		`id="node-details-dialog"`, `aria-controls="node-details-dialog"`, `&lt;script&gt;Yaml Node&lt;/script&gt;`, `[2001:db8::10]:443`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("home missing %q", want)
		}
	}
	if strings.Contains(page, "<script>Yaml Node</script>") || strings.Contains(page, "detail-password") {
		t.Fatal("home emitted a node name as HTML or included credentials in the list")
	}
	for _, tc := range []struct {
		path string
		want []string
	}{
		{"/nodes/details/demo/0/", []string{`"format":"YAML"`, `password: yaml-detail-password`, `path: /nested`}},
		{"/nodes/details/demo/1/", []string{`"format":"Surge"`, `Surge Node = snell, 192.0.2.11, 443, psk=surge-detail-password, version=4, test-url=https://example.com/ping`}},
	} {
		path := nodeDetailsURLFromPage(t, page, tc.path)
		res, details := requestAdminTest(t, server, "GET", path, "", nil, false)
		if res.StatusCode != http.StatusUnauthorized || strings.Contains(details, "detail-password") {
			t.Fatalf("unauthenticated details returned %d or exposed credentials", res.StatusCode)
		}
		res, details = requestAdminTest(t, server, "GET", path, "", nil, true)
		if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "private, no-store" || res.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("details returned %d with headers %v", res.StatusCode, res.Header)
		}
		for _, want := range tc.want {
			if !strings.Contains(details, want) {
				t.Errorf("details missing %q", want)
			}
		}
	}
}

func nodeDetailsURLFromPage(t *testing.T, page, prefix string) string {
	t.Helper()
	_, suffix, found := strings.Cut(page, `data-node-details-url="`+prefix)
	key, _, _ := strings.Cut(suffix, `"`)
	if !found || key == "" {
		t.Fatalf("home did not render a node details URL starting with %q", prefix)
	}
	return prefix + key
}

func TestAdminDeletesNodesOnlyFromSelectedProfile(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeFixture(t, dir, "nodes.txt", "snell://fixture-secret@192.0.2.10:443?version=4#File%20Node\n")
	writeFixture(t, dir, "routing.ini", "[custom]\ncustom_proxy_group=Proxy`select`[]File Node`.*\nruleset=File Node,[]DOMAIN,example.test\nruleset=Proxy,[]FINAL\n")
	config := fmt.Sprintf("sources:\n  main:\n    file: nodes.txt\nprofiles:\n  home:\n    token: '%s'\n    rules: routing.ini\n    sources: [{name: main}]\n  work:\n    token: '%s'\n    sources: [{name: main}]\n", testToken, testToken)
	path := writeFixture(t, dir, "profiles.yaml", config)
	newServer := func(path string) *httptest.Server {
		t.Helper()
		a := loadAdminTestApp(t, path)
		server := httptest.NewServer(a.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer(path)
	enableAdminTestSubscriptions(t, server)
	const manualLink = "trojan://manual-secret@192.0.2.11:443#Manual%20Node"
	add := url.Values{"profile": {"home"}, "links": {manualLink}}
	if res, _ := requestAdminTest(t, server, "POST", "/nodes", add.Encode(), nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("adding the manual node returned %d", res.StatusCode)
	}
	deletionForm := func(name string) url.Values {
		t.Helper()
		res, page := requestAdminTest(t, server, "GET", "/?profile=home", "", nil, true)
		if res.StatusCode != http.StatusOK || !strings.Contains(page, `<dialog id="node-delete-dialog"`) || !strings.Contains(page, `action="/nodes/delete"`) || strings.Contains(page, "fixture-secret") || strings.Contains(page, "manual-secret") {
			t.Fatalf("nodes page returned %d without credential-free delete controls", res.StatusCode)
		}
		_, row, found := strings.Cut(page, `>`+name+`</button></th>`)
		row, _, _ = strings.Cut(row, "</tr>")
		_, token, hasToken := strings.Cut(row, `data-delete-token="`)
		token, _, _ = strings.Cut(token, `"`)
		if !found || !hasToken || token == "" {
			t.Fatalf("no deletion token for %s", name)
		}
		return url.Values{"node_token": {token}}
	}
	file := deletionForm("File Node")
	_, page := requestAdminTest(t, server, "GET", "/?profile=home", "", nil, true)
	fileDetails := nodeDetailsURLFromPage(t, page, "/nodes/details/home/0/")
	const deletePath = "/nodes/delete"
	if res, _ := requestAdminTest(t, server, "POST", deletePath, file.Encode(), nil, false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated deletion returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "POST", deletePath, file.Encode(), map[string]string{"Origin": "https://foreign.example"}, true); res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin deletion returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "POST", deletePath, "node_token=invalid&confirm=1", nil, true); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid deletion returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "POST", deletePath, file.Encode(), nil, true); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("unconfirmed deletion returned %d", res.StatusCode)
	}
	if _, page := requestAdminTest(t, server, "GET", "/?profile=home", "", nil, true); !strings.Contains(page, "File Node") {
		t.Fatal("unconfirmed deletion changed the list")
	}
	confirmDelete := func(form url.Values) {
		t.Helper()
		form.Set("confirm", "1")
		res, _ := requestAdminTest(t, server, "POST", deletePath, form.Encode(), nil, true)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/?node_deleted=1&profile=home#nodes" {
			t.Fatalf("confirmed deletion returned %d location %q", res.StatusCode, res.Header.Get("Location"))
		}
	}
	confirmDelete(file)
	confirmDelete(file)
	if res, _ := requestAdminTest(t, server, "GET", fileDetails, "", nil, true); res.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted node details returned %d", res.StatusCode)
	}
	res, page := requestAdminTest(t, server, "GET", "/?profile=home&node_deleted=1", "", nil, true)
	if res.StatusCode != http.StatusOK || strings.Contains(page, "File Node") || !strings.Contains(page, "Manual Node") || !strings.Contains(page, "节点已删除") {
		t.Fatal("list did not reflect the deletion")
	}
	assertSubscriptions := func(server *httptest.Server) {
		t.Helper()
		for _, target := range []string{"clash", "surge"} {
			res, body := requestAdminTest(t, server, "GET", "/sub/home/"+target+"?token="+testToken, "", nil, false)
			if res.StatusCode != http.StatusOK || strings.Contains(body, "File Node") || !strings.Contains(body, "Manual Node") || !strings.Contains(body, "DOMAIN,example.test,REJECT") {
				t.Fatalf("home %s export returned %d with incorrect nodes or rules", target, res.StatusCode)
			}
			res, body = requestAdminTest(t, server, "GET", "/sub/work/"+target+"?token="+testToken, "", nil, false)
			if res.StatusCode != http.StatusOK || !strings.Contains(body, "File Node") {
				t.Fatalf("work %s export returned %d without its shared node", target, res.StatusCode)
			}
		}
	}
	assertSubscriptions(server)
	for _, target := range []string{"clash", "surge"} {
		res, body := requestAdminTest(t, server, "GET", "/download/home/"+target, "", nil, true)
		if res.StatusCode != http.StatusOK || strings.Contains(body, "File Node") || !strings.Contains(body, "Manual Node") {
			t.Fatalf("%s download returned %d with incorrect nodes", target, res.StatusCode)
		}
	}
	assertSubscriptions(newServer(path))
	res, backup := requestAdminTest(t, server, "GET", "/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.json")
	restored := newServer(writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, restored, backup, "1", "", true); res.StatusCode != 303 {
		t.Fatalf("restoring exclusions returned %d", res.StatusCode)
	}
	assertSubscriptions(restored)
	confirmDelete(deletionForm("Manual Node"))
	res, page = requestAdminTest(t, server, "GET", "/?profile=home", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "还没有节点") {
		t.Fatalf("empty profile page returned %d without the empty state", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "GET", "/sub/home/clash?token="+testToken, "", nil, false)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("empty profile export returned %d", res.StatusCode)
	}
	res, backup = requestAdminTest(t, server, "GET", "/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.json")
	if strings.Contains(backup, manualLink) {
		t.Fatal("deleted manual node remained in the backup")
	}
	if res, _ = requestAdminTest(t, server, "POST", "/nodes", add.Encode(), nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("re-adding the deleted manual node returned %d", res.StatusCode)
	}
	assertSubscriptions(server)
}

func TestAdminImportsNodesIntoSelectedProfile(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	config := fmt.Sprintf("sources:\n  main:\n    node: '%s'\nprofiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources: [{name: main}]\n  work:\n    rules: routing.ini\n    token: '%s'\n    sources: [{name: main}]\n", realityLink, testToken, testToken)
	path := writeFixture(t, dir, "profiles.yaml", config)
	writeFixture(t, dir, "profiles.yaml.settings.json", `{"ini_url":""}`)
	newServer := func(path string) *httptest.Server {
		t.Helper()
		app := loadAdminTestApp(t, path)
		server := httptest.NewServer(app.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer(path)
	enableAdminTestSubscriptions(t, server)
	login, _ := requestAdminTest(t, server, "POST", "/login", url.Values{"username": {"admin"}, "password": {adminTestToken}}.Encode(), nil, false)
	if login.StatusCode != http.StatusSeeOther || len(login.Cookies()) != 1 {
		t.Fatalf("login returned %d with %d cookies", login.StatusCode, len(login.Cookies()))
	}
	cookie := map[string]string{"Cookie": login.Cookies()[0].Name + "=" + login.Cookies()[0].Value}
	const first = "trojan://sample@192.0.2.34:443#Imported%20One"
	const second = "snell://sample@192.0.2.35:443?version=4#Imported%20Two"
	form := url.Values{"profile": {"home"}, "links": {first + "\r\n\r\n" + second + "\r\n"}}.Encode()
	res, page := requestAdminTest(t, server, "GET", "/nodes/new?profile=home", "", cookie, false)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `action="/nodes/preview"`) {
		t.Fatalf("admin page returned %d without a node import form", res.StatusCode)
	}
	for _, route := range []string{"/nodes/preview", "/nodes"} {
		if res, _ := requestAdminTest(t, server, "POST", route, form, nil, false); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated request to %s returned %d", route, res.StatusCode)
		}
		crossOrigin := map[string]string{"Cookie": cookie["Cookie"], "Origin": "https://foreign.example"}
		if res, _ := requestAdminTest(t, server, "POST", route, form, crossOrigin, false); res.StatusCode != http.StatusForbidden {
			t.Fatalf("cross-origin request to %s returned %d", route, res.StatusCode)
		}
	}
	res, preview := requestAdminTest(t, server, "POST", "/nodes/preview", form, cookie, false)
	if res.StatusCode != http.StatusOK || !strings.Contains(preview, `action="/nodes"`) || !strings.Contains(preview, `formaction="/nodes/preview"`) || !strings.Contains(preview, "Imported One") || !strings.Contains(preview, "Imported Two") || !strings.Contains(preview, "192.0.2.35:443") || !strings.Contains(preview, ">snell<") {
		t.Fatalf("node preview returned %d without expected confirmation details", res.StatusCode)
	}
	invalid := url.Values{"profile": {"home"}, "links": {first + "\ninvalid"}}.Encode()
	res, invalidPage := requestAdminTest(t, server, "POST", "/nodes", invalid, cookie, false)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(invalidPage, "第 2 行") {
		t.Fatalf("invalid batch returned %d without its line number", res.StatusCode)
	}
	missing := url.Values{"profile": {"missing"}, "links": {first}}.Encode()
	if res, _ := requestAdminTest(t, server, "POST", "/nodes", missing, cookie, false); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown profile returned %d", res.StatusCode)
	}
	res, body := requestAdminTest(t, server, "GET", "/sub/home/clash?token="+testToken, "", nil, false)
	if res.StatusCode != http.StatusOK || strings.Contains(body, "Imported One") {
		t.Fatal("preview or invalid batch changed the subscription")
	}
	for range 2 {
		res, _ := requestAdminTest(t, server, "POST", "/nodes", form, cookie, false)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/?nodes_saved=1&profile=home#nodes" {
			t.Fatalf("save returned %d, redirect %q", res.StatusCode, res.Header.Get("Location"))
		}
	}
	for _, profile := range []string{"home", "work"} {
		res, page := requestAdminTest(t, server, "GET", "/?profile="+profile, "", cookie, false)
		if res.StatusCode != http.StatusOK || strings.Contains(page, "Imported One") != (profile == "home") || !strings.Contains(page, "/download/"+profile+"/index.html") {
			t.Fatalf("home for %s returned %d with the wrong nodes or export links", profile, res.StatusCode)
		}
	}
	if res, _ := requestAdminTest(t, server, "POST", "/settings", "ini_url=", cookie, false); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("settings update returned %d", res.StatusCode)
	}
	assertImported := func(server *httptest.Server) {
		t.Helper()
		res, clash := requestAdminTest(t, server, "GET", "/sub/home/clash?token="+testToken, "", nil, false)
		if res.StatusCode != http.StatusOK || strings.Count(clash, "name: Imported One\n") != 1 || strings.Contains(clash, "name: Imported One (2)") || !strings.Contains(clash, "name: Imported Two\n") {
			t.Fatalf("Mihomo subscription returned %d without exactly one copy of the imported nodes", res.StatusCode)
		}
		res, surge := requestAdminTest(t, server, "GET", "/sub/home/surge?token="+testToken, "", nil, false)
		if res.StatusCode != http.StatusOK || !strings.Contains(surge, "Imported One = trojan, 192.0.2.34, 443") || !strings.Contains(surge, "Imported Two = snell, 192.0.2.35, 443") {
			t.Fatalf("Surge subscription returned %d without the imported nodes", res.StatusCode)
		}
		res, other := requestAdminTest(t, server, "GET", "/sub/work/clash?token="+testToken, "", nil, false)
		if res.StatusCode != http.StatusOK || strings.Contains(other, "Imported One") || strings.Contains(other, "Imported Two") {
			t.Fatalf("unselected subscription returned %d or includes imported nodes", res.StatusCode)
		}
	}
	assertImported(server)
	assertImported(newServer(path))
	res, backup := requestAdminTest(t, server, "GET", "/export", "", cookie, false)
	checkAttachment(t, res, "nodesub-data.json")
	restored := newServer(writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, restored, backup, "1", "", true); res.StatusCode != 303 {
		t.Fatalf("restoring imported nodes returned %d", res.StatusCode)
	}
	assertImported(restored)
}

func TestAdminImportsShadowrocketVMess(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	config := fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink)
	app := loadAdminTestApp(t, writeFixture(t, dir, "profiles.yaml", config))
	server := httptest.NewServer(app.handler())
	defer server.Close()
	enableAdminTestSubscriptions(t, server)

	const uuid = "12345678-1234-4234-8234-123456789abc"
	shadowrocket := "vmess://" + base64.RawURLEncoding.EncodeToString([]byte("auto:"+uuid+"@192.0.2.42:80"))
	jsonLink := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"ps":"JSON VMess","add":"192.0.2.43","port":"443","id":"23456789-1234-4234-8234-123456789abc"}`))
	links := shadowrocket + "?path=%2Findex&remarks=Shadowrocket%20VMess&obfsParam=ws.example.com&obfs=websocket&alterId=0\n" + jsonLink
	form := url.Values{"links": {links}}.Encode()
	res, page := requestAdminTest(t, server, "POST", "/nodes/preview", form, nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Shadowrocket VMess") || !strings.Contains(page, "192.0.2.42:80") || !strings.Contains(page, "JSON VMess") {
		t.Fatalf("VMess preview returned %d without both nodes", res.StatusCode)
	}
	if res, _ = requestAdminTest(t, server, "POST", "/nodes", form, nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("VMess save returned %d", res.StatusCode)
	}
	for _, tc := range []struct {
		format string
		fields []string
	}{
		{"clash", []string{"name: Shadowrocket VMess", "server: 192.0.2.42", "port: 80", "uuid: " + uuid, "alterId: 0", "cipher: auto", "network: ws", "path: /index", "Host: ws.example.com", "name: JSON VMess"}},
		{"surge", []string{"Shadowrocket VMess = vmess, 192.0.2.42, 80", "username=" + uuid, "vmess-aead=true", "encrypt-method=aes-128-gcm", "ws-path=/index", "ws-headers=Host:ws.example.com", "JSON VMess = vmess"}},
	} {
		res, body := requestAdminTest(t, server, "GET", "/sub/home/"+tc.format+"?token="+testToken, "", nil, false)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s subscription returned %d", tc.format, res.StatusCode)
		}
		for _, field := range tc.fields {
			if !strings.Contains(body, field) {
				t.Errorf("%s subscription missing %q", tc.format, field)
			}
		}
	}
	for _, query := range []string{"obfs=unsupported", "alterId=-1", "path=%zz"} {
		invalid := url.Values{"links": {shadowrocket + "?" + query}}.Encode()
		if res, _ := requestAdminTest(t, server, "POST", "/nodes/preview", invalid, nil, true); res.StatusCode != http.StatusBadRequest {
			t.Errorf("VMess preview with %q returned %d, want 400", query, res.StatusCode)
		}
	}
}

func TestAdminRootAndLoginSessionLogout(t *testing.T) {
	dir := t.TempDir()
	config := fmt.Sprintf("profiles:\n  home:\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink)
	path := writeFixture(t, dir, "profiles.yaml", config)

	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	a := loadAdminTestApp(t, path)
	server := httptest.NewServer(a.handler())
	defer server.Close()

	res, body := requestAdminTest(t, server, "GET", "/", "", nil, false)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" || res.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("unauthenticated root returned %d location %q cache %q", res.StatusCode, res.Header.Get("Location"), res.Header.Get("Cache-Control"))
	}
	const query = "?logged_out=1&label=a%2Fb"
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		res, _ = requestAdminTest(t, server, method, "/login/"+query, "", nil, false)
		if res.StatusCode != http.StatusPermanentRedirect || res.Header.Get("Location") != "/login"+query || res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s login redirect returned %d to %q, cache %q", method, res.StatusCode, res.Header.Get("Location"), res.Header.Get("Cache-Control"))
		}
	}
	for _, path := range []string{"/admin", "/admin/export", "/admin/assets/admin.js", "/Happadmin", "/Happadmin/", "/Happadmin/settings", "/missing"} {
		res, body = requestAdminTest(t, server, "GET", path, "", nil, false)
		if res.StatusCode != 404 || res.Header.Get("WWW-Authenticate") != "" || res.Header.Get("Location") != "" {
			t.Fatalf("retired route %s returned status %d, auth %q, loc %q", path, res.StatusCode, res.Header.Get("WWW-Authenticate"), res.Header.Get("Location"))
		}
	}

	res, loginPage := requestAdminTest(t, server, "GET", "/login", "", nil, false)
	if res.StatusCode != 200 || !strings.Contains(loginPage, `action="/login"`) || !strings.Contains(loginPage, "/assets/login.css") || !strings.Contains(loginPage, "/assets/login.js") {
		t.Fatalf("login page missing expected markup, status %d", res.StatusCode)
	}
	if res.Header.Get("Cache-Control") != "private, no-store" || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("login page missing security headers: cache=%q csp=%q", res.Header.Get("Cache-Control"), res.Header.Get("Content-Security-Policy"))
	}
	faviconLinks := []string{`href="/assets/favicon.svg"`, `href="/favicon.ico"`}
	for _, link := range faviconLinks {
		if !strings.Contains(loginPage, link) {
			t.Errorf("login page missing %s", link)
		}
	}
	checkFavicons := func(headers map[string]string) {
		t.Helper()
		for _, asset := range []struct {
			path, contentType, prefix string
		}{
			{"/assets/favicon.svg", "image/svg+xml", "<svg"},
			{"/favicon.ico", "image/x-icon", "\x00\x00\x01\x00"},
		} {
			res, body := requestAdminTest(t, server, http.MethodGet, asset.path, "", headers, false)
			if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != asset.contentType || !strings.HasPrefix(body, asset.prefix) {
				t.Errorf("favicon %s returned status %d and content type %q, expected body prefix %q", asset.path, res.StatusCode, res.Header.Get("Content-Type"), asset.prefix)
			}
			if res.Header.Get("Cache-Control") != "private, no-store" ||
				res.Header.Get("X-Content-Type-Options") != "nosniff" ||
				res.Header.Get("Content-Security-Policy") != "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'" {
				t.Errorf("favicon %s returned unexpected cache or security headers", asset.path)
			}
		}
	}
	checkFavicons(nil)
	for _, asset := range []string{"/assets/login.css", "/assets/login.js"} {
		if assetRes, assetBody := requestAdminTest(t, server, "GET", asset, "", nil, false); assetRes.StatusCode != 200 || strings.TrimSpace(assetBody) == "" {
			t.Fatalf("asset %s failed: status %d", asset, assetRes.StatusCode)
		}
	}
	for _, asset := range []string{"/assets/admin.css", "/assets/admin.js"} {
		if assetRes, _ := requestAdminTest(t, server, "GET", asset, "", nil, false); assetRes.StatusCode != http.StatusNotFound {
			t.Fatalf("unexpected exposure of asset %s: status %d", asset, assetRes.StatusCode)
		}
	}

	badCreds := url.Values{"username": {"admin"}, "password": {"wrong-password-token-0123456789"}}.Encode()
	if res, _ = requestAdminTest(t, server, "POST", "/login", badCreds, map[string]string{"Origin": "https://foreign.example"}, false); res.StatusCode != 403 {
		t.Fatalf("cross-origin login returned %d, want 403", res.StatusCode)
	}
	res, errPage := requestAdminTest(t, server, "POST", "/login", badCreds, nil, false)
	if res.StatusCode != 401 || strings.Contains(errPage, "wrong-password-token-0123456789") || len(res.Cookies()) != 0 {
		t.Fatalf("failed login response invalid: status %d, cookies %d", res.StatusCode, len(res.Cookies()))
	}

	goodCreds := url.Values{"username": {"admin"}, "password": {adminTestToken}}.Encode()
	res, _ = requestAdminTest(t, server, "POST", "/login", goodCreds, map[string]string{"X-Forwarded-Proto": "https"}, false)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/" {
		t.Fatalf("valid login returned status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	var sessionCookie *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == adminSessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" {
		t.Fatalf("invalid session cookie: %#v", sessionCookie)
	}
	cookieHeader := map[string]string{"Cookie": sessionCookie.Name + "=" + sessionCookie.Value}

	res, _ = requestAdminTest(t, server, "GET", "/login", "", cookieHeader, false)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/" {
		t.Fatalf("authenticated /login returned status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	for _, retired := range []string{"/admin", "/Happadmin", "/Happadmin/settings"} {
		if res, _ = requestAdminTest(t, server, "GET", retired, "", cookieHeader, false); res.StatusCode != 404 {
			t.Fatalf("retired route %s remained accessible with a valid session: status %d", retired, res.StatusCode)
		}
	}
	if res, _ = requestAdminTest(t, server, "POST", "/admin/settings", "ini_url=", cookieHeader, false); res.StatusCode != 404 {
		t.Fatalf("retired settings route remained accessible with a valid session: status %d", res.StatusCode)
	}
	res, adminPage := requestAdminTest(t, server, "GET", "/", "", cookieHeader, false)
	if res.StatusCode != 200 || res.Header.Get("Location") != "" || strings.Contains(adminPage, `class="auth-form"`) {
		t.Fatalf("authenticated / returned status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	for _, link := range faviconLinks {
		if !strings.Contains(adminPage, link) {
			t.Errorf("management page missing %s", link)
		}
	}
	checkFavicons(cookieHeader)
	for _, link := range []string{
		`action="/logout"`, `href="/settings"`, `href="/nodes/new"`,
		`href="/download/home/index.html"`, `href="/download/home/surge.conf"`,
		`href="/assets/admin.css"`, `src="/assets/admin.js"`,
	} {
		if !strings.Contains(adminPage, link) {
			t.Errorf("management page missing %s", link)
		}
	}
	for _, asset := range []string{"/assets/admin.css", "/assets/admin.js"} {
		if res, body = requestAdminTest(t, server, "GET", asset, "", cookieHeader, false); res.StatusCode != 200 || strings.TrimSpace(body) == "" {
			t.Fatalf("authenticated asset %s returned %d", asset, res.StatusCode)
		}
	}
	if res, _ = requestAdminTest(t, server, "GET", "/export", "", cookieHeader, false); res.StatusCode != 200 {
		t.Fatalf("authenticated /export returned %d", res.StatusCode)
	}
	if res, _ = requestAdminTest(t, server, "POST", "/settings", "ini_url=", cookieHeader, false); res.StatusCode != 303 {
		t.Fatalf("authenticated /settings returned %d", res.StatusCode)
	}

	tampered := sessionCookie.Value[:len(sessionCookie.Value)-1] + "0"
	if tampered == sessionCookie.Value {
		tampered = sessionCookie.Value[:len(sessionCookie.Value)-1] + "1"
	}
	if res, _ = requestAdminTest(t, server, "GET", "/export", "", map[string]string{"Cookie": sessionCookie.Name + "=" + tampered}, false); res.StatusCode != 401 {
		t.Fatalf("tampered session cookie returned %d, want 401", res.StatusCode)
	}
	expiredToken, err := a.admin.Load().issueSession(time.Now().Add(-adminSessionTTL - time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if res, _ = requestAdminTest(t, server, "GET", "/export", "", map[string]string{"Cookie": adminSessionCookieName + "=" + expiredToken}, false); res.StatusCode != 401 {
		t.Fatalf("expired session cookie returned %d, want 401", res.StatusCode)
	}

	t.Setenv("NODESUB_ADMIN_TOKEN", "")
	restartedApp := loadAdminTestApp(t, path)
	restartedServer := httptest.NewServer(restartedApp.handler())
	defer restartedServer.Close()
	if res, _ = requestAdminTest(t, restartedServer, "GET", "/export", "", cookieHeader, false); res.StatusCode != 200 {
		t.Fatalf("session became invalid after restarting: status %d", res.StatusCode)
	}

	crossOriginLogout := map[string]string{"Cookie": sessionCookie.Name + "=" + sessionCookie.Value, "Origin": "https://foreign.example"}
	if res, _ = requestAdminTest(t, server, "POST", "/logout", "", crossOriginLogout, false); res.StatusCode != 403 {
		t.Fatalf("cross-origin logout returned %d, want 403", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/logout", "", cookieHeader, false)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/login?logged_out=1" {
		t.Fatalf("logout returned status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	var cleared *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == adminSessionCookieName {
			cleared = c
			break
		}
	}
	if cleared == nil || cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Fatalf("logout did not clear session cookie: %#v", cleared)
	}
	res, loggedOutPage := requestAdminTest(t, server, "GET", "/login?logged_out=1", "", nil, false)
	if res.StatusCode != 200 || !strings.Contains(loggedOutPage, "已退出登录") {
		t.Fatalf("logged out login page missing notice, status %d", res.StatusCode)
	}
}

func loadAdminTestApp(t *testing.T, path string) *app {
	t.Helper()
	a, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.initializeAdministrator(io.Discard); err != nil {
		t.Fatal(err)
	}
	return a
}

func requestAdminTest(t *testing.T, server *httptest.Server, method, path, form string, headers map[string]string, authenticated bool) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(method, server.URL+path, strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	if method == "POST" {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if authenticated {
		request.SetBasicAuth("admin", adminTestToken)
	}
	client := *server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(data)
}

func checkAttachment(t *testing.T, response *http.Response, filename string) {
	t.Helper()
	media, params, err := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
	if response.StatusCode != 200 || err != nil || media != "attachment" || params["filename"] != filename {
		t.Fatalf("download %s: status %d, Content-Disposition %q", filename, response.StatusCode, response.Header.Get("Content-Disposition"))
	}
}
