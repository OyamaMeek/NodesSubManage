package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const enabledSubscriptionTestState = `{"subscription_enabled":true}`

func TestBuiltInSubscriptionRequiresOptIn(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	config := fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink)
	path := writeFixture(t, dir, "profiles.yaml", config)
	start := func() *httptest.Server {
		server := httptest.NewServer(loadAdminTestApp(t, path).handler())
		t.Cleanup(server.Close)
		return server
	}
	checkSubscriptions := func(server *httptest.Server, status int) {
		t.Helper()
		for _, target := range []string{"", "/clash", "/surge"} {
			res, body := requestAdminTest(t, server, "GET", "/sub/home"+target+"?token="+testToken, "", nil, false)
			if res.StatusCode != status || strings.Contains(body, "HK Reality") != (status == http.StatusOK) {
				t.Fatalf("subscription format %q returned %d, want %d and matching node visibility", target, res.StatusCode, status)
			}
		}
	}
	server := start()
	checkSubscriptions(server, http.StatusNotFound)
	writeFixture(t, dir, "profiles.yaml.settings.json", `{"ini_url":""}`)
	checkSubscriptions(server, http.StatusNotFound)
	res, page := requestAdminTest(t, server, "GET", "/settings", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "启用内置订阅") || strings.Contains(page, testToken) {
		t.Fatalf("settings should show an enable button without subscription credentials, status %d", res.StatusCode)
	}
	for _, format := range []string{"clash", "surge"} {
		res, _ := requestAdminTest(t, server, "GET", "/download/home/"+format, "", nil, true)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("admin %s download returned %d with subscription disabled", format, res.StatusCode)
		}
	}
	const endpoint = "/settings/subscription"
	if res, _ := requestAdminTest(t, server, "POST", endpoint, "enabled=1", nil, false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated enable returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "POST", endpoint, "enabled=1", map[string]string{"Origin": "https://foreign.example"}, true); res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin enable returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "POST", endpoint, "enabled=1&enabled=0", nil, true); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("ambiguous enable returned %d", res.StatusCode)
	}
	checkSubscriptions(server, http.StatusNotFound)
	enableAdminTestSubscriptions(t, server)
	checkSubscriptions(server, http.StatusOK)
	server = start()
	checkSubscriptions(server, http.StatusOK)
	res, page = requestAdminTest(t, server, "GET", "/settings", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "关闭内置订阅") || !strings.Contains(page, server.URL+"/sub/home?token="+testToken) {
		t.Fatalf("settings should show a disable button and the subscription link, status %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "POST", endpoint, "enabled=0", nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("disabling subscription returned %d", res.StatusCode)
	}
	checkSubscriptions(server, http.StatusNotFound)
	checkSubscriptions(start(), http.StatusNotFound)
}

func enableAdminTestSubscriptions(t *testing.T, server *httptest.Server) {
	t.Helper()
	if res, _ := requestAdminTest(t, server, "POST", "/settings/subscription", "enabled=1", nil, true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("enabling subscription returned %d", res.StatusCode)
	}
}
