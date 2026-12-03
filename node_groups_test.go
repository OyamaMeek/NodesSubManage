package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAdminNodeGroups(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	writeFixture(t, dir, "nodes.txt", "snell://file-secret@192.0.2.10:443?version=4#File%20Node\n")
	config := fmt.Sprintf("sources:\n  shared: {file: nodes.txt}\nprofiles:\n  home:\n    token: '%s'\n    rules: routing.ini\n    sources: [{name: shared}]\n  work:\n    token: '%s'\n    rules: routing.ini\n    sources: [{name: shared}]\n", testToken, testToken)
	path := writeFixture(t, dir, "profiles.yaml", config)
	start := func(path string) *httptest.Server {
		t.Helper()
		server := httptest.NewServer(loadAdminTestApp(t, path).handler())
		t.Cleanup(server.Close)
		return server
	}
	server := start(path)
	enableAdminTestSubscriptions(t, server)
	get := func(endpoint string) string {
		t.Helper()
		res, body := requestAdminTest(t, server, "GET", endpoint, "", nil, true)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s returned %d", endpoint, res.StatusCode)
		}
		return body
	}
	post := func(endpoint string, form url.Values, status int) *http.Response {
		t.Helper()
		res, _ := requestAdminTest(t, server, "POST", endpoint, form.Encode(), nil, true)
		if res.StatusCode != status {
			t.Fatalf("POST %s returned %d, want %d", endpoint, res.StatusCode, status)
		}
		return res
	}
	const home = "/?profile=home"
	const groups = "/nodes/groups"
	const assignment = "/nodes/group"
	const manual = "trojan://manual-secret@192.0.2.11:443#Manual%20Node"
	if page := get(home); !strings.Contains(page, `href="/nodes/groups?profile=home"`) {
		t.Fatal("node list is missing the group management link")
	}
	post("/nodes", url.Values{"profile": {"home"}, "links": {manual}}, http.StatusSeeOther)
	downloads := map[string]string{
		"/download/home/clash": get("/download/home/clash"),
		"/download/home/surge": get("/download/home/surge"),
	}
	form := url.Values{"profile": {"home"}, "operation": {"create"}, "name": {" & 常用 "}}
	if res, _ := requestAdminTest(t, server, "GET", groups+"?profile=home", "", nil, false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated group list returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "POST", groups, form.Encode(), map[string]string{"Origin": "https://foreign.example"}, true); res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin group creation returned %d", res.StatusCode)
	}
	post(groups, form, http.StatusSeeOther)
	post(groups, form, http.StatusConflict)
	form.Set("name", "\n\t")
	post(groups, form, http.StatusBadRequest)
	form.Set("name", "default")
	post(groups, form, http.StatusBadRequest)
	page := get(groups + "?profile=home")
	_, group, found := strings.Cut(page, `name="group" value="`)
	group, _, _ = strings.Cut(group, `"`)
	if !found || group == "" || !strings.Contains(page, `value="&amp; 常用"`) {
		t.Fatal("group management page is missing the escaped name or group ID")
	}
	groupOption := `<option value="` + group + `">&amp; 常用</option>`
	for _, profile := range []string{"home", "work"} {
		page = get("/nodes/new?profile=" + profile)
		_, selector, found := strings.Cut(page, `<select id="import-group" name="group">`)
		selector, _, _ = strings.Cut(selector, `</select>`)
		if !found || strings.Contains(selector, groupOption) != (profile == "home") {
			t.Fatalf("import form for %s did not show its own group options", profile)
		}
	}
	groupList := home + "&group=" + url.QueryEscape(group)
	if page = get(groupList); !strings.Contains(page, "没有符合筛选条件的节点") || !strings.Contains(page, `action="/download/home/index.html"`) || !strings.Contains(page, `formaction="/download/home/surge.conf"`) {
		t.Fatal("empty group filter is missing its empty state or subscription download")
	}
	if res, _ := requestAdminTest(t, server, "GET", "/download/home/index.html?group="+group, "", nil, true); res.StatusCode != http.StatusConflict {
		t.Fatalf("empty group download returned %d", res.StatusCode)
	}
	tokenFor := func(page, name string) string {
		t.Helper()
		_, row, hasRow := strings.Cut(page, ">"+name+"</button></th>")
		row, _, _ = strings.Cut(row, "</tr>")
		_, token, hasToken := strings.Cut(row, `data-delete-token="`)
		token, _, _ = strings.Cut(token, `"`)
		if !hasRow || !hasToken || token == "" {
			t.Fatalf("no node token for %s", name)
		}
		return token
	}
	page = get(home)
	fileToken, manualToken := tokenFor(page, "File Node"), tokenFor(page, "Manual Node")
	change := url.Values{"node_token": {"invalid"}, "group": {group}}
	post(assignment, change, http.StatusBadRequest)
	change.Set("node_token", fileToken)
	if res, _ := requestAdminTest(t, server, "POST", assignment, change.Encode(), nil, false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated node assignment returned %d", res.StatusCode)
	}
	post(assignment, change, http.StatusSeeOther)
	change.Set("node_token", manualToken)
	change.Set("filter", "default")
	if res := post(assignment, change, http.StatusSeeOther); !strings.Contains(res.Header.Get("Location"), "group=default") {
		t.Fatal("assignment did not preserve the active filter")
	}
	change.Set("group", "default")
	post(assignment, change, http.StatusSeeOther)
	assertRows := func(endpoint, present, absent string) {
		t.Helper()
		page := get(endpoint)
		if !strings.Contains(page, ">"+present+"</button></th>") || strings.Contains(page, ">"+absent+"</button></th>") {
			t.Fatalf("%s did not show only %s", endpoint, present)
		}
	}
	assertRows(groupList, "File Node", "Manual Node")
	assertRows(home+"&group=default", "Manual Node", "File Node")
	workPage := get("/?profile=work&group=default")
	if !strings.Contains(workPage, "File Node") || strings.Contains(workPage, "常用") {
		t.Fatal("group assignment leaked into another profile")
	}
	post(assignment, url.Values{"node_token": {tokenFor(workPage, "File Node")}, "group": {group}}, http.StatusConflict)
	for endpoint, want := range downloads {
		if got := get(endpoint); got != want {
			t.Fatalf("grouping changed subscription download %s", endpoint)
		}
		if got := get(endpoint + "?group=default&group=" + group); got != want {
			t.Fatalf("selecting all groups changed subscription download %s", endpoint)
		}
		for _, selection := range []struct{ group, included, excluded string }{
			{group, "File Node", "Manual Node"}, {"default", "Manual Node", "File Node"},
		} {
			if got := get(endpoint + "?group=" + selection.group); !strings.Contains(got, selection.included) || strings.Contains(got, selection.excluded) {
				t.Fatalf("%s did not filter group %s", endpoint, selection.group)
			}
		}
		for _, invalid := range []string{"?filter_groups=1", "?group=invalid"} {
			res, _ := requestAdminTest(t, server, "GET", endpoint+invalid, "", nil, true)
			if res.StatusCode != http.StatusBadRequest {
				t.Fatalf("invalid download selection %s returned %d", invalid, res.StatusCode)
			}
		}
	}
	for _, target := range []string{"clash", "surge"} {
		res, body := requestAdminTest(t, server, "GET", "/sub/home/"+target+"?token="+testToken+"&group=default", "", nil, false)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "File Node") || !strings.Contains(body, "Manual Node") {
			t.Fatalf("group filtering affected the %s subscription", target)
		}
	}
	form.Set("group", group)
	form.Set("operation", "rename")
	form.Set("name", "日常 & 家用")
	post(groups, form, http.StatusSeeOther)
	server.Close()
	server = start(path)
	assertRows(groupList, "File Node", "Manual Node")
	if !strings.Contains(get(groupList), "日常 &amp; 家用") {
		t.Fatal("updated group name was not saved")
	}
	backup := get("/export")
	server = start(writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, server, backup, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restoring grouped nodes returned %d", res.StatusCode)
	}
	assertRows(groupList, "File Node", "Manual Node")
	manualToken = tokenFor(get(home), "Manual Node")
	manualAssignment := url.Values{"node_token": {manualToken}, "group": {group}}
	post(assignment, manualAssignment, http.StatusSeeOther)
	post("/nodes/delete", url.Values{"node_token": {manualToken}, "confirm": {"1"}}, http.StatusSeeOther)
	post(assignment, manualAssignment, http.StatusConflict)
	post("/nodes", url.Values{"profile": {"home"}, "links": {manual}}, http.StatusSeeOther)
	assertRows(home+"&group=default", "Manual Node", "File Node")
	form.Set("operation", "delete")
	post(groups, form, http.StatusSeeOther)
	if page = get(home + "&group=default"); !strings.Contains(page, "File Node") || !strings.Contains(page, "Manual Node") || strings.Contains(page, "日常") {
		t.Fatal("deleting the group did not return its nodes to default")
	}
	post(assignment, url.Values{"node_token": {tokenFor(page, "File Node")}, "group": {group}}, http.StatusConflict)
}

func TestAdminImportsIntoDefaultExistingAndNewGroups(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeFixture(t, dir, "routing.ini", "[custom]\ncustom_proxy_group=Proxy`select`[]Starter`.*\nruleset=Starter,[]DOMAIN,example.test\nruleset=Proxy,[]FINAL\n")
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  demo:\n    token: '%s'\n    rules: routing.ini\n    sources:\n      - node: 'trojan://fixture@192.0.2.10:443#Starter'\n", testToken))
	server := httptest.NewServer(loadAdminTestApp(t, path).handler())
	defer server.Close()
	post := func(endpoint string, form url.Values, status int) string {
		t.Helper()
		res, body := requestAdminTest(t, server, "POST", endpoint, form.Encode(), nil, true)
		if res.StatusCode != status {
			t.Fatalf("POST %s returned %d, want %d", endpoint, res.StatusCode, status)
		}
		return body
	}
	res, page := requestAdminTest(t, server, "GET", "/nodes/new", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `<option value="default" selected>default</option>`) {
		t.Fatal("initial import form did not select default")
	}
	form := url.Values{"links": {"trojan://fixture@192.0.2.11:443#Regular"}}
	page = post("/nodes/preview", form, http.StatusOK)
	if !strings.Contains(page, `<option value="default" selected>default</option>`) || !strings.Contains(page, `name="new_group"`) {
		t.Fatal("import preview did not offer default and new groups")
	}
	post("/nodes", form, http.StatusSeeOther)
	form.Set("links", "trojan://fixture@192.0.2.12:443#CustomOne")
	form.Set("new_group", "专用")
	post("/nodes/preview", form, http.StatusOK)
	_, page = requestAdminTest(t, server, "GET", "/nodes/groups", "", nil, true)
	if strings.Contains(page, "专用") {
		t.Fatal("preview created the group before saving")
	}
	post("/nodes", form, http.StatusSeeOther)
	post("/nodes", form, http.StatusSeeOther)
	_, page = requestAdminTest(t, server, "GET", "/nodes/groups", "", nil, true)
	_, group, found := strings.Cut(page, `name="group" value="`)
	group, _, _ = strings.Cut(group, `"`)
	if !found || group == "" {
		t.Fatal("import did not create the group")
	}
	form.Set("links", "trojan://fixture@192.0.2.13:443#CustomTwo")
	post("/nodes", form, http.StatusConflict)
	form.Del("new_group")
	form.Set("group", group)
	selected := `<option value="` + group + `" selected>专用</option>`
	if page := post("/nodes/preview", form, http.StatusOK); !strings.Contains(page, selected) {
		t.Fatal("preview did not retain the selected group")
	}
	form.Set("edit", "1")
	if page := post("/nodes/preview", form, http.StatusOK); !strings.Contains(page, selected) || !strings.Contains(page, `id="node-links"`) {
		t.Fatal("returning to the import form did not retain the selected group")
	}
	form.Del("edit")
	link := form.Get("links")
	form.Set("links", link+"\ninvalid")
	if page := post("/nodes/preview", form, http.StatusBadRequest); !strings.Contains(page, selected) || !strings.Contains(page, "第 2 行") {
		t.Fatal("parse error did not retain the selected group")
	}
	form.Set("links", link)
	post("/nodes", form, http.StatusSeeOther)
	for _, target := range []string{"clash", "surge"} {
		res, body := requestAdminTest(t, server, "GET", "/download/demo/"+target+"?group="+group, "", nil, true)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "CustomOne") || !strings.Contains(body, "CustomTwo") ||
			strings.Contains(body, "Starter") || strings.Contains(body, "Regular") || !strings.Contains(body, "DOMAIN,example.test,REJECT") {
			t.Fatalf("selected %s download returned %d with incorrect nodes or rules", target, res.StatusCode)
		}
		res, body = requestAdminTest(t, server, "GET", "/download/demo/"+target+"?group=default", "", nil, true)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Starter") || !strings.Contains(body, "Regular") || strings.Contains(body, "CustomOne") || strings.Contains(body, "CustomTwo") {
			t.Fatalf("default %s download returned %d with incorrect nodes", target, res.StatusCode)
		}
	}
}
