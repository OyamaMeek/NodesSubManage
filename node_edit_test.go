package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAdminEditsNodeDetails(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	writeFixture(t, dir, "nodes.conf", "[Proxy]\nLegacy = snell, 192.0.2.10, 443, psk=legacy, version=4\n")
	config := "profiles:\n  demo:\n    token: '" + testToken + "'\n    rules: routing.ini\n    sources: [{file: nodes.conf}]\n"
	path := writeFixture(t, dir, "profiles.yaml", config)
	start := func(config string) *httptest.Server {
		server := httptest.NewServer(loadAdminTestApp(t, config).handler())
		t.Cleanup(server.Close)
		return server
	}
	server := start(path)
	enableAdminTestSubscriptions(t, server)
	link := "trojan://test-password@192.0.2.11:443#Edge-1"
	request := func(server *httptest.Server, method, endpoint string, form url.Values, want int) string {
		t.Helper()
		res, body := requestAdminTest(t, server, method, endpoint, form.Encode(), nil, true)
		if res.StatusCode != want {
			t.Fatalf("%s %s returned %d, want %d", method, endpoint, res.StatusCode, want)
		}
		return body
	}
	request(server, "POST", "/nodes", url.Values{"links": {link}, "new_group": {"测试"}}, http.StatusSeeOther)
	page := request(server, "GET", "/", nil, http.StatusOK)
	yamlURL := nodeDetailsURLFromPage(t, page, "/nodes/details/demo/1/")
	surgeURL := nodeDetailsURLFromPage(t, page, "/nodes/details/demo/0/")
	for _, edit := range []struct{ path, old, new string }{
		{yamlURL, "Edge-1", "Edge-3"},
		{surgeURL, "Legacy", "Legacy Updated"},
	} {
		var detail struct{ Config, Revision string }
		body := request(server, "GET", edit.path, nil, http.StatusOK)
		if err := json.Unmarshal([]byte(body), &detail); err != nil {
			t.Fatal(err)
		}
		updated := strings.Replace(detail.Config, edit.old, edit.new, 1)
		updated = strings.Replace(updated, "443", "8443", 1)
		form := url.Values{"config": {updated}, "revision": {detail.Revision}}
		res, _ := requestAdminTest(t, server, "POST", edit.path, form.Encode(), nil, false)
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated edit returned %d", res.StatusCode)
		}
		res, _ = requestAdminTest(t, server, "POST", edit.path, form.Encode(), map[string]string{"Origin": "https://foreign.example"}, true)
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("cross-origin edit returned %d", res.StatusCode)
		}
		request(server, "POST", edit.path, url.Values{"config": {""}, "revision": {detail.Revision}}, http.StatusBadRequest)
		request(server, "POST", edit.path, form, http.StatusNoContent)
		request(server, "POST", edit.path, form, http.StatusConflict)
	}
	backup := request(server, "GET", "/export", nil, http.StatusOK)
	restored := start(writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, restored, backup, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restore returned %d", res.StatusCode)
	}
	for _, instance := range []*httptest.Server{start(path), restored} {
		page = request(instance, "GET", "/", nil, http.StatusOK)
		if !strings.Contains(page, "Edge-3") || !strings.Contains(page, "测试") ||
			nodeDetailsURLFromPage(t, page, "/nodes/details/demo/1/") != yamlURL {
			t.Fatal("management page lost the edited node, its group or its identity")
		}
		for _, target := range []string{"clash", "surge"} {
			download := request(instance, "GET", "/download/demo/"+target, nil, http.StatusOK)
			if !strings.Contains(download, "Edge-3") || !strings.Contains(download, "Legacy Updated") ||
				strings.Count(download, "8443") != 2 {
				t.Fatalf("%s is missing updated node details", target)
			}
			res, subscription := requestAdminTest(t, instance, "GET", "/sub/demo/"+target+"?token="+testToken, "", nil, false)
			if res.StatusCode != http.StatusOK || !strings.Contains(subscription, "Edge-3") || !strings.Contains(subscription, "Legacy Updated") {
				t.Fatalf("%s subscription returned %d or omitted edited nodes", target, res.StatusCode)
			}
		}
	}
}

func TestAdminFoldsNumberedNodes(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeFixture(t, dir, "nodes.txt", strings.Join([]string{
		"trojan://test@192.0.2.10:443#JP-GreenCloud-1",
		"trojan://test@192.0.2.11:443#JP-GreenCloud-2",
		"trojan://test@192.0.2.12:443#Solo-1",
		"trojan://test@192.0.2.13:443#JP-GreenCloud-Cloudflare",
		"trojan://test@192.0.2.14:443#Standalone",
	}, "\n"))
	path := writeFixture(t, dir, "profiles.yaml", "profiles:\n  demo:\n    sources: [{file: nodes.txt}]\n")
	server := httptest.NewServer(loadAdminTestApp(t, path).handler())
	t.Cleanup(server.Close)
	res, page := requestAdminTest(t, server, "GET", "/", "", nil, true)
	if res.StatusCode != http.StatusOK || strings.Count(page, `class="node-folder-trigger"`) != 1 ||
		strings.Count(page, `class="node-details-row node-folder-member"`) != 3 ||
		strings.Count(page, `data-node-details-url=`) != 5 || !strings.Contains(page, "5 个") ||
		!strings.Contains(page, "<span>JP-GreenCloud</span>") {
		t.Fatalf("node list returned %d or failed to fold the three siblings and preserve all five detail links", res.StatusCode)
	}
}
