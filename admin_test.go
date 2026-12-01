package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const adminTestToken = "example-admin-test-token-0123456789"

func TestAutomaticSubscriptionMatchesClient(t *testing.T) {
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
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
		app, err := loadApp(path)
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(app.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer(path)
	res, page := requestAdminTest(t, server, "GET", "/Happadmin/settings", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `value="" placeholder="https://document.happanetwork.com/HappaConfig/HappaConfig.ini"`) {
		t.Fatalf("settings page did not show the HappaConfig default, status %d", res.StatusCode)
	}
	for _, route := range []string{"/Happadmin/settings", "/Happadmin/export", "/Happadmin/download/home/clash", "/Happadmin/download/home/surge"} {
		res, _ := requestAdminTest(t, server, "GET", route, "", map[string]string{"Authorization": "Bearer " + testToken}, false)
		if res.StatusCode != 401 {
			t.Fatalf("subscription token accessed %s with status %d", route, res.StatusCode)
		}
	}
	form := url.Values{"ini_url": {upstream.URL + "/fixed.ini"}}.Encode()
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin/settings", form, map[string]string{"Origin": "https://foreign.example"}, true)
	if res.StatusCode != 403 {
		t.Fatalf("cross-origin update returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin/settings", form, nil, false)
	if res.StatusCode != 401 {
		t.Fatalf("unauthorized settings update returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin/settings", form, nil, true)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/Happadmin/settings?saved=1" {
		t.Fatalf("saving settings returned %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin/settings", "ini_url=file%3A%2F%2F%2Fetc%2Fhosts", nil, true)
	if res.StatusCode != 400 {
		t.Fatalf("non-HTTP setting returned %d", res.StatusCode)
	}
	server = newServer(path)
	res, page = requestAdminTest(t, server, "GET", "/Happadmin/settings", "", nil, true)
	if res.StatusCode != 200 || !strings.Contains(page, upstream.URL+"/fixed.ini") || !strings.Contains(page, server.URL+"/sub/home?token="+testToken) {
		t.Fatalf("missing saved URL or subscription in settings page, status %d", res.StatusCode)
	}
	for _, tc := range []struct{ path, file, want string }{
		{"/Happadmin/download/home/clash", "home-clash.yaml", "DOMAIN,fixed.example,DIRECT"},
		{"/Happadmin/download/work/surge", "work-surge.conf", "DOMAIN,fixed.example,DIRECT\nFINAL,Proxy"},
	} {
		res, body := requestAdminTest(t, server, "GET", tc.path, "", nil, true)
		checkAttachment(t, res, tc.file)
		if !strings.Contains(body, tc.want) || strings.Contains(body, "local.example") || strings.Contains(body, "#!MANAGED-CONFIG") {
			t.Fatalf("invalid full configuration download for %s", tc.file)
		}
	}
	res, backup := requestAdminTest(t, server, "GET", "/Happadmin/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.yaml")
	if !strings.Contains(backup, "token_env: NODESUB_SECOND_TEST_TOKEN") || !strings.Contains(backup, "- name: main") || strings.Contains(backup, adminTestToken) {
		t.Fatal("data export lost source links or disclosed administrator credentials")
	}
	restored := newServer(writeFixture(t, dir, "restored.yaml", backup))
	res, body := requestAdminTest(t, restored, "GET", "/sub/work/surge?token="+testToken, "", nil, false)
	if res.StatusCode != 200 || !strings.Contains(body, "DOMAIN,fixed.example,DIRECT") {
		t.Fatal("exported data could not restore the saved routing")
	}
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin/settings", "ini_url=", nil, true)
	if res.StatusCode != 303 {
		t.Fatalf("clearing settings returned %d", res.StatusCode)
	}
	_, body = requestAdminTest(t, newServer(path), "GET", "/sub/home/clash?token="+testToken, "", nil, false)
	if !strings.Contains(body, "DOMAIN,local.example,DIRECT") || strings.Contains(body, "fixed.example") {
		t.Fatal("clearing the URL did not restore profile routing")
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
	a, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.handler())
	defer server.Close()
	res, page := requestAdminTest(t, server, "GET", "/Happadmin", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "已添加节点") || !strings.Contains(page, "File Node") || !strings.Contains(page, "Inline Node") || !strings.Contains(page, "Remote Node") || !strings.Contains(page, "1 个来源无法读取") {
		t.Fatalf("single-profile home returned %d without the available nodes and source warning", res.StatusCode)
	}
	if strings.Contains(page, ">demo<") || strings.Contains(page, `name="ini_url"`) || strings.Contains(page, `name="links"`) {
		t.Fatal("home exposed the internal profile name, INI form, or node import form")
	}
	res, page = requestAdminTest(t, server, "GET", "/Happadmin/nodes/new", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `name="links"`) || strings.Contains(page, "订阅方案") || strings.Contains(page, ">demo<") {
		t.Fatalf("single-profile import returned %d with an unexpected profile choice", res.StatusCode)
	}
	form := url.Values{"links": {"trojan://sample@192.0.2.13:443#New%20Node"}}.Encode()
	res, page = requestAdminTest(t, server, "POST", "/Happadmin/nodes/preview", form, nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "New Node") || strings.Contains(page, ">demo<") {
		t.Fatalf("preview without a profile field returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin/nodes", form, nil, true)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/Happadmin?nodes_saved=1#nodes" {
		t.Fatalf("single-profile save returned %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, page = requestAdminTest(t, server, "GET", res.Header.Get("Location"), "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "New Node") || !strings.Contains(page, "节点已保存") {
		t.Fatalf("home returned %d after save without the new node", res.StatusCode)
	}
}

func TestAdminDeletesNodesOnlyFromSelectedProfile(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeFixture(t, dir, "nodes.txt", "snell://fixture-secret@192.0.2.10:443?version=4#File%20Node\n")
	writeFixture(t, dir, "routing.ini", "[custom]\ncustom_proxy_group=Proxy`select`[]File Node`.*\nruleset=File Node,[]DOMAIN,example.test\nruleset=Proxy,[]FINAL\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("sources:\n  main:\n    file: nodes.txt\nprofiles:\n  home:\n    token: '%s'\n    rules: routing.ini\n    sources: [{name: main}]\n  work:\n    token: '%s'\n    sources: [{name: main}]\n", testToken, testToken))
	newServer := func(path string) *httptest.Server {
		t.Helper()
		a, err := loadApp(path)
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(a.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer(path)
	const manualLink = "trojan://manual-secret@192.0.2.11:443#Manual%20Node"
	add := url.Values{"profile": {"home"}, "links": {manualLink}}
	if res, _ := requestAdminTest(t, server, "POST", "/Happadmin/nodes", add.Encode(), nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("adding the manual node returned %d", res.StatusCode)
	}
	deletionForm := func(name string) url.Values {
		t.Helper()
		res, page := requestAdminTest(t, server, "GET", "/Happadmin?profile=home", "", nil, true)
		if res.StatusCode != http.StatusOK || !strings.Contains(page, `<dialog id="node-delete-dialog"`) || !strings.Contains(page, `action="/Happadmin/nodes/delete"`) || strings.Contains(page, "fixture-secret") || strings.Contains(page, "manual-secret") {
			t.Fatalf("nodes page returned %d without credential-free delete controls", res.StatusCode)
		}
		_, row, found := strings.Cut(page, `<th scope="row">`+name+`</th>`)
		row, _, _ = strings.Cut(row, "</tr>")
		_, token, hasToken := strings.Cut(row, `data-delete-token="`)
		token, _, _ = strings.Cut(token, `"`)
		if !found || !hasToken || token == "" {
			t.Fatalf("no deletion token for %s", name)
		}
		return url.Values{"node_token": {token}}
	}
	file := deletionForm("File Node")
	const deletePath = "/Happadmin/nodes/delete"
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
	if _, page := requestAdminTest(t, server, "GET", "/Happadmin?profile=home", "", nil, true); !strings.Contains(page, "File Node") {
		t.Fatal("unconfirmed deletion changed the list")
	}
	confirmDelete := func(form url.Values) {
		t.Helper()
		form.Set("confirm", "1")
		res, _ := requestAdminTest(t, server, "POST", deletePath, form.Encode(), nil, true)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/Happadmin?node_deleted=1&profile=home#nodes" {
			t.Fatalf("confirmed deletion returned %d location %q", res.StatusCode, res.Header.Get("Location"))
		}
	}
	confirmDelete(file)
	confirmDelete(file)
	res, page := requestAdminTest(t, server, "GET", "/Happadmin?profile=home&node_deleted=1", "", nil, true)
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
		res, body := requestAdminTest(t, server, "GET", "/Happadmin/download/home/"+target, "", nil, true)
		if res.StatusCode != http.StatusOK || strings.Contains(body, "File Node") || !strings.Contains(body, "Manual Node") {
			t.Fatalf("%s download returned %d with incorrect nodes", target, res.StatusCode)
		}
	}
	assertSubscriptions(newServer(path))
	res, backup := requestAdminTest(t, server, "GET", "/Happadmin/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.yaml")
	assertSubscriptions(newServer(writeFixture(t, dir, "restored.yaml", backup)))
	confirmDelete(deletionForm("Manual Node"))
	res, page = requestAdminTest(t, server, "GET", "/Happadmin?profile=home", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "还没有节点") {
		t.Fatalf("empty profile page returned %d without the empty state", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "GET", "/sub/home/clash?token="+testToken, "", nil, false)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("empty profile export returned %d", res.StatusCode)
	}
	res, backup = requestAdminTest(t, server, "GET", "/Happadmin/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.yaml")
	if strings.Contains(backup, manualLink) {
		t.Fatal("deleted manual node remained in the backup")
	}
	if res, _ = requestAdminTest(t, server, "POST", "/Happadmin/nodes", add.Encode(), nil, true); res.StatusCode != http.StatusSeeOther {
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
		app, err := loadApp(path)
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(app.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer(path)
	login, _ := requestAdminTest(t, server, "POST", "/Happadmin", url.Values{"username": {"admin"}, "password": {adminTestToken}}.Encode(), nil, false)
	if login.StatusCode != http.StatusSeeOther || len(login.Cookies()) != 1 {
		t.Fatalf("login returned %d with %d cookies", login.StatusCode, len(login.Cookies()))
	}
	cookie := map[string]string{"Cookie": login.Cookies()[0].Name + "=" + login.Cookies()[0].Value}
	const first = "trojan://sample@192.0.2.34:443#Imported%20One"
	const second = "snell://sample@192.0.2.35:443?version=4#Imported%20Two"
	form := url.Values{"profile": {"home"}, "links": {first + "\r\n\r\n" + second + "\r\n"}}.Encode()
	res, page := requestAdminTest(t, server, "GET", "/Happadmin/nodes/new?profile=home", "", cookie, false)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `action="/Happadmin/nodes/preview"`) {
		t.Fatalf("admin page returned %d without a node import form", res.StatusCode)
	}
	for _, route := range []string{"/Happadmin/nodes/preview", "/Happadmin/nodes"} {
		if res, _ := requestAdminTest(t, server, "POST", route, form, nil, false); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated request to %s returned %d", route, res.StatusCode)
		}
		crossOrigin := map[string]string{"Cookie": cookie["Cookie"], "Origin": "https://foreign.example"}
		if res, _ := requestAdminTest(t, server, "POST", route, form, crossOrigin, false); res.StatusCode != http.StatusForbidden {
			t.Fatalf("cross-origin request to %s returned %d", route, res.StatusCode)
		}
	}
	res, preview := requestAdminTest(t, server, "POST", "/Happadmin/nodes/preview", form, cookie, false)
	if res.StatusCode != http.StatusOK || !strings.Contains(preview, `action="/Happadmin/nodes"`) || !strings.Contains(preview, `formaction="/Happadmin/nodes/preview"`) || !strings.Contains(preview, "Imported One") || !strings.Contains(preview, "Imported Two") || !strings.Contains(preview, "192.0.2.35:443") || !strings.Contains(preview, ">snell<") {
		t.Fatalf("node preview returned %d without expected confirmation details", res.StatusCode)
	}
	invalid := url.Values{"profile": {"home"}, "links": {first + "\ninvalid"}}.Encode()
	res, invalidPage := requestAdminTest(t, server, "POST", "/Happadmin/nodes", invalid, cookie, false)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(invalidPage, "第 2 行") {
		t.Fatalf("invalid batch returned %d without its line number", res.StatusCode)
	}
	missing := url.Values{"profile": {"missing"}, "links": {first}}.Encode()
	if res, _ := requestAdminTest(t, server, "POST", "/Happadmin/nodes", missing, cookie, false); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown profile returned %d", res.StatusCode)
	}
	res, body := requestAdminTest(t, server, "GET", "/sub/home/clash?token="+testToken, "", nil, false)
	if res.StatusCode != http.StatusOK || strings.Contains(body, "Imported One") {
		t.Fatal("preview or invalid batch changed the subscription")
	}
	for range 2 {
		res, _ := requestAdminTest(t, server, "POST", "/Happadmin/nodes", form, cookie, false)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/Happadmin?nodes_saved=1&profile=home#nodes" {
			t.Fatalf("save returned %d, redirect %q", res.StatusCode, res.Header.Get("Location"))
		}
	}
	for _, profile := range []string{"home", "work"} {
		res, page := requestAdminTest(t, server, "GET", "/Happadmin?profile="+profile, "", cookie, false)
		if res.StatusCode != http.StatusOK || strings.Contains(page, "Imported One") != (profile == "home") || !strings.Contains(page, "/Happadmin/download/"+profile+"/clash") {
			t.Fatalf("home for %s returned %d with the wrong nodes or export links", profile, res.StatusCode)
		}
	}
	if res, _ := requestAdminTest(t, server, "POST", "/Happadmin/settings", "ini_url=", cookie, false); res.StatusCode != http.StatusSeeOther {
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
	res, backup := requestAdminTest(t, server, "GET", "/Happadmin/export", "", cookie, false)
	checkAttachment(t, res, "nodesub-data.yaml")
	assertImported(newServer(writeFixture(t, dir, "restored.yaml", backup)))
}

func TestAdminImportsShadowrocketVMess(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	config := fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink)
	app, err := loadApp(writeFixture(t, dir, "profiles.yaml", config))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(app.handler())
	defer server.Close()

	const uuid = "12345678-1234-4234-8234-123456789abc"
	shadowrocket := "vmess://" + base64.RawURLEncoding.EncodeToString([]byte("auto:"+uuid+"@192.0.2.42:80"))
	jsonLink := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"ps":"JSON VMess","add":"192.0.2.43","port":"443","id":"23456789-1234-4234-8234-123456789abc"}`))
	links := shadowrocket + "?path=%2Findex&remarks=Shadowrocket%20VMess&obfsParam=ws.example.com&obfs=websocket&alterId=0\n" + jsonLink
	form := url.Values{"links": {links}}.Encode()
	res, page := requestAdminTest(t, server, "POST", "/Happadmin/nodes/preview", form, nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Shadowrocket VMess") || !strings.Contains(page, "192.0.2.42:80") || !strings.Contains(page, "JSON VMess") {
		t.Fatalf("VMess preview returned %d without both nodes", res.StatusCode)
	}
	if res, _ = requestAdminTest(t, server, "POST", "/Happadmin/nodes", form, nil, true); res.StatusCode != http.StatusSeeOther {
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
		if res, _ := requestAdminTest(t, server, "POST", "/Happadmin/nodes/preview", invalid, nil, true); res.StatusCode != http.StatusBadRequest {
			t.Errorf("VMess preview with %q returned %d, want 400", query, res.StatusCode)
		}
	}
}

func TestHappadminLoginSessionAndLogout(t *testing.T) {
	dir := t.TempDir()
	config := fmt.Sprintf("profiles:\n  home:\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink)
	path := writeFixture(t, dir, "profiles.yaml", config)

	t.Setenv("NODESUB_ADMIN_TOKEN", "")
	disabledApp, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	disabledServer := httptest.NewServer(disabledApp.handler())
	defer disabledServer.Close()
	for _, path := range []string{"/Happadmin", "/Happadmin/"} {
		if res, _ := requestAdminTest(t, disabledServer, "GET", path, "", nil, false); res.StatusCode != http.StatusNotFound {
			t.Fatalf("disabled admin login at %s returned %d, want 404", path, res.StatusCode)
		}
	}

	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	a, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.handler())
	defer server.Close()

	res, body := requestAdminTest(t, server, "GET", "/", "", nil, false)
	if res.StatusCode != 404 || strings.Contains(body, "Happadmin") {
		t.Fatalf("unauthenticated root returned %d with body %q", res.StatusCode, body)
	}
	const query = "?logged_out=1&label=a%2Fb"
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		res, _ = requestAdminTest(t, server, method, "/Happadmin/"+query, "", nil, false)
		if res.StatusCode != http.StatusPermanentRedirect || res.Header.Get("Location") != "/Happadmin"+query || res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s admin redirect returned %d to %q, cache %q", method, res.StatusCode, res.Header.Get("Location"), res.Header.Get("Cache-Control"))
		}
	}
	for _, path := range []string{"/admin", "/admin/export", "/admin/assets/admin.js", "/Happadmin/missing"} {
		res, body = requestAdminTest(t, server, "GET", path, "", nil, false)
		if res.StatusCode != 404 || res.Header.Get("WWW-Authenticate") != "" || res.Header.Get("Location") != "" || strings.Contains(body, "Happadmin") {
			t.Fatalf("retired route %s returned status %d, auth %q, loc %q", path, res.StatusCode, res.Header.Get("WWW-Authenticate"), res.Header.Get("Location"))
		}
	}

	res, loginPage := requestAdminTest(t, server, "GET", "/Happadmin", "", nil, false)
	if res.StatusCode != 200 || !strings.Contains(loginPage, `action="/Happadmin"`) || !strings.Contains(loginPage, "/Happadmin/assets/login.css") || !strings.Contains(loginPage, "/Happadmin/assets/login.js") {
		t.Fatalf("login page missing expected markup, status %d", res.StatusCode)
	}
	if res.Header.Get("Cache-Control") != "private, no-store" || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("login page missing security headers: cache=%q csp=%q", res.Header.Get("Cache-Control"), res.Header.Get("Content-Security-Policy"))
	}
	for _, asset := range []string{"/Happadmin/assets/login.css", "/Happadmin/assets/login.js"} {
		if assetRes, assetBody := requestAdminTest(t, server, "GET", asset, "", nil, false); assetRes.StatusCode != 200 || strings.TrimSpace(assetBody) == "" {
			t.Fatalf("asset %s failed: status %d", asset, assetRes.StatusCode)
		}
	}
	if assetRes, _ := requestAdminTest(t, server, "GET", "/Happadmin/assets/admin.js", "", nil, false); assetRes.StatusCode != 404 {
		t.Fatalf("unexpected asset exposure: status %d", assetRes.StatusCode)
	}

	badCreds := url.Values{"username": {"admin"}, "password": {"wrong-password-token-0123456789"}}.Encode()
	if res, _ = requestAdminTest(t, server, "POST", "/Happadmin", badCreds, map[string]string{"Origin": "https://foreign.example"}, false); res.StatusCode != 403 {
		t.Fatalf("cross-origin login returned %d, want 403", res.StatusCode)
	}
	res, errPage := requestAdminTest(t, server, "POST", "/Happadmin", badCreds, nil, false)
	if res.StatusCode != 401 || strings.Contains(errPage, "wrong-password-token-0123456789") || len(res.Cookies()) != 0 {
		t.Fatalf("failed login response invalid: status %d, cookies %d", res.StatusCode, len(res.Cookies()))
	}

	goodCreds := url.Values{"username": {"admin"}, "password": {adminTestToken}}.Encode()
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin", goodCreds, map[string]string{"X-Forwarded-Proto": "https"}, false)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/Happadmin" {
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

	res, _ = requestAdminTest(t, server, "GET", "/", "", cookieHeader, false)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/Happadmin" {
		t.Fatalf("authenticated root returned status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ = requestAdminTest(t, server, "GET", "/admin", "", cookieHeader, false); res.StatusCode != 404 {
		t.Fatalf("retired route remained accessible with a valid session: status %d", res.StatusCode)
	}
	if res, _ = requestAdminTest(t, server, "POST", "/admin/settings", "ini_url=", cookieHeader, false); res.StatusCode != 404 {
		t.Fatalf("retired settings route remained accessible with a valid session: status %d", res.StatusCode)
	}
	res, adminPage := requestAdminTest(t, server, "GET", "/Happadmin", "", cookieHeader, false)
	if res.StatusCode != 200 || res.Header.Get("Location") != "" || strings.Contains(adminPage, `class="auth-form"`) {
		t.Fatalf("authenticated /Happadmin returned status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	for _, link := range []string{
		`action="/Happadmin/logout"`, `href="/Happadmin/settings"`, `href="/Happadmin/nodes/new"`,
		`href="/Happadmin/download/home/clash"`, `href="/Happadmin/download/home/surge"`,
		`href="/Happadmin/assets/admin.css"`, `src="/Happadmin/assets/admin.js"`,
	} {
		if !strings.Contains(adminPage, link) {
			t.Errorf("management page missing %s", link)
		}
	}
	for _, asset := range []string{"/Happadmin/assets/admin.css", "/Happadmin/assets/admin.js"} {
		if res, body = requestAdminTest(t, server, "GET", asset, "", cookieHeader, false); res.StatusCode != 200 || strings.TrimSpace(body) == "" {
			t.Fatalf("authenticated asset %s returned %d", asset, res.StatusCode)
		}
	}
	if res, _ = requestAdminTest(t, server, "GET", "/Happadmin/export", "", cookieHeader, false); res.StatusCode != 200 {
		t.Fatalf("authenticated /Happadmin/export returned %d", res.StatusCode)
	}
	if res, _ = requestAdminTest(t, server, "POST", "/Happadmin/settings", "ini_url=", cookieHeader, false); res.StatusCode != 303 {
		t.Fatalf("authenticated /Happadmin/settings returned %d", res.StatusCode)
	}

	tampered := sessionCookie.Value[:len(sessionCookie.Value)-1] + "0"
	if tampered == sessionCookie.Value {
		tampered = sessionCookie.Value[:len(sessionCookie.Value)-1] + "1"
	}
	if res, _ = requestAdminTest(t, server, "GET", "/Happadmin/export", "", map[string]string{"Cookie": sessionCookie.Name + "=" + tampered}, false); res.StatusCode != 401 {
		t.Fatalf("tampered session cookie returned %d, want 401", res.StatusCode)
	}
	expiredToken, err := a.issueAdminSession(time.Now().Add(-adminSessionTTL - time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if res, _ = requestAdminTest(t, server, "GET", "/Happadmin/export", "", map[string]string{"Cookie": adminSessionCookieName + "=" + expiredToken}, false); res.StatusCode != 401 {
		t.Fatalf("expired session cookie returned %d, want 401", res.StatusCode)
	}

	t.Setenv("NODESUB_ADMIN_TOKEN", "rotated-admin-test-token-9876543210")
	rotatedApp, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	rotatedServer := httptest.NewServer(rotatedApp.handler())
	defer rotatedServer.Close()
	if res, _ = requestAdminTest(t, rotatedServer, "GET", "/Happadmin/export", "", cookieHeader, false); res.StatusCode != 401 {
		t.Fatalf("session survived admin token rotation: status %d", res.StatusCode)
	}

	crossOriginLogout := map[string]string{"Cookie": sessionCookie.Name + "=" + sessionCookie.Value, "Origin": "https://foreign.example"}
	if res, _ = requestAdminTest(t, server, "POST", "/Happadmin/logout", "", crossOriginLogout, false); res.StatusCode != 403 {
		t.Fatalf("cross-origin logout returned %d, want 403", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/Happadmin/logout", "", cookieHeader, false)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/Happadmin?logged_out=1" {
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
	res, loggedOutPage := requestAdminTest(t, server, "GET", "/Happadmin?logged_out=1", "", nil, false)
	if res.StatusCode != 200 || !strings.Contains(loggedOutPage, "已退出登录") {
		t.Fatalf("logged out login page missing notice, status %d", res.StatusCode)
	}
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
