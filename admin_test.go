package main

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const adminTestToken = "example-admin-test-token-0123456789"

func TestAutomaticSubscriptionMatchesClient(t *testing.T) {
	path := writeFixture(t, t.TempDir(), "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink))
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
	for _, route := range []string{"/admin", "/admin/export", "/admin/download/home/clash", "/admin/download/home/surge"} {
		res, _ := requestAdminTest(t, server, "GET", route, "", map[string]string{"Authorization": "Bearer " + testToken}, false)
		if res.StatusCode != 401 {
			t.Fatalf("subscription token accessed %s with status %d", route, res.StatusCode)
		}
	}
	form := url.Values{"ini_url": {upstream.URL + "/fixed.ini"}}.Encode()
	res, _ := requestAdminTest(t, server, "POST", "/admin/settings", form, map[string]string{"Origin": "https://foreign.example"}, true)
	if res.StatusCode != 403 {
		t.Fatalf("cross-origin update returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/admin/settings", form, nil, false)
	if res.StatusCode != 401 {
		t.Fatalf("unauthorized settings update returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/admin/settings", form, nil, true)
	if res.StatusCode != 303 {
		t.Fatalf("saving settings returned %d", res.StatusCode)
	}
	res, _ = requestAdminTest(t, server, "POST", "/admin/settings", "ini_url=file%3A%2F%2F%2Fetc%2Fhosts", nil, true)
	if res.StatusCode != 400 {
		t.Fatalf("non-HTTP setting returned %d", res.StatusCode)
	}
	server = newServer(path)
	res, page := requestAdminTest(t, server, "GET", "/admin", "", nil, true)
	if res.StatusCode != 200 || !strings.Contains(page, upstream.URL+"/fixed.ini") || !strings.Contains(page, server.URL+"/sub/home?token="+testToken) {
		t.Fatalf("missing saved URL or subscription in settings page, status %d", res.StatusCode)
	}
	for _, tc := range []struct{ path, file, want string }{
		{"/admin/download/home/clash", "home-clash.yaml", "DOMAIN,fixed.example,DIRECT"},
		{"/admin/download/work/surge", "work-surge.conf", "DOMAIN,fixed.example,DIRECT\nFINAL,Proxy"},
	} {
		res, body := requestAdminTest(t, server, "GET", tc.path, "", nil, true)
		checkAttachment(t, res, tc.file)
		if !strings.Contains(body, tc.want) || strings.Contains(body, "local.example") || strings.Contains(body, "#!MANAGED-CONFIG") {
			t.Fatalf("invalid full configuration download for %s", tc.file)
		}
	}
	res, backup := requestAdminTest(t, server, "GET", "/admin/export", "", nil, true)
	checkAttachment(t, res, "nodesub-data.yaml")
	if !strings.Contains(backup, "token_env: NODESUB_SECOND_TEST_TOKEN") || !strings.Contains(backup, "- name: main") || strings.Contains(backup, adminTestToken) {
		t.Fatal("data export lost source links or disclosed administrator credentials")
	}
	restored := newServer(writeFixture(t, dir, "restored.yaml", backup))
	res, body := requestAdminTest(t, restored, "GET", "/sub/work/surge?token="+testToken, "", nil, false)
	if res.StatusCode != 200 || !strings.Contains(body, "DOMAIN,fixed.example,DIRECT") {
		t.Fatal("exported data could not restore the saved routing")
	}
	res, _ = requestAdminTest(t, server, "POST", "/admin/settings", "ini_url=", nil, true)
	if res.StatusCode != 303 {
		t.Fatalf("clearing settings returned %d", res.StatusCode)
	}
	_, body = requestAdminTest(t, newServer(path), "GET", "/sub/home/clash?token="+testToken, "", nil, false)
	if !strings.Contains(body, "DOMAIN,local.example,DIRECT") || strings.Contains(body, "fixed.example") {
		t.Fatal("clearing the URL did not restore profile routing")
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
