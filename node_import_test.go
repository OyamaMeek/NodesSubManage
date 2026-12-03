package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAdminNamesNodesInImportPreview(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	path := writeFixture(t, dir, "profiles.yaml", fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink))
	server := httptest.NewServer(loadAdminTestApp(t, path).handler())
	defer server.Close()
	const uuid = "12345678-1234-4234-8234-123456789abc"
	vmess := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"ps":"Original VMess","add":"192.0.2.42","port":80,"id":"`+uuid+`"}`))
	shadowrocket := "vmess://" + base64.RawStdEncoding.EncodeToString([]byte("auto:"+uuid+"@192.0.2.43:80")) + "?remarks=Original+Rocket&obfs=none#Fallback"
	links := "trojan://fixture@192.0.2.41:443?sni=proxy.example#Original%20Trojan\n" + vmess + "\n" + shadowrocket + "\nsnell://fixture@192.0.2.44:443?version=4#Keep%20Snell"
	form := url.Values{"links": {links}}
	post := func(route string, status int) string {
		t.Helper()
		res, body := requestAdminTest(t, server, "POST", route, form.Encode(), nil, true)
		if res.StatusCode != status {
			t.Fatalf("POST %s returned %d, want %d", route, res.StatusCode, status)
		}
		return body
	}
	page := post("/nodes/preview", http.StatusOK)
	for _, name := range []string{"Original Trojan", "Original VMess", "Original Rocket", "Keep Snell"} {
		if !strings.Contains(page, `name="node_name" value="`+name+`"`) {
			t.Errorf("preview lacks a name input for %s", name)
		}
	}

	form["node_name"] = []string{"Only one name"}
	post("/nodes", http.StatusBadRequest)
	form["node_name"] = []string{"  香港 #1  ", "自定义 VMess", "自定义 Rocket", "invalid\nname"}
	page = post("/nodes", http.StatusBadRequest)
	if !strings.Contains(page, `name="node_name" value="香港 #1"`) {
		t.Error("valid edit was lost after a name validation error")
	}
	form["node_name"][3] = " "
	form.Set("group", "unknown")
	page = post("/nodes", http.StatusConflict)
	if !strings.Contains(page, `name="node_name" value="自定义 Rocket"`) {
		t.Error("name edit was lost after a group validation error")
	}
	res, list := requestAdminTest(t, server, "GET", "/", "", nil, true)
	if res.StatusCode != http.StatusOK || strings.Contains(list, "192.0.2.41") {
		t.Fatal("an invalid batch added nodes")
	}

	form.Del("group")
	form.Set("edit", "1")
	if page := post("/nodes/preview", http.StatusOK); !strings.Contains(page, "#%E9%A6%99%E6%B8%AF%20%231") {
		t.Error("returning to the links did not preserve the edited name")
	}
	form.Del("edit")
	post("/nodes", http.StatusSeeOther)
	post("/nodes", http.StatusSeeOther)
	restarted := httptest.NewServer(loadAdminTestApp(t, path).handler())
	defer restarted.Close()
	res, list = requestAdminTest(t, restarted, "GET", "/", "", nil, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(list, ">香港 #1</button>") {
		t.Fatal("the node list did not display the saved name after reload")
	}
	for _, target := range []string{"clash", "surge"} {
		res, body := requestAdminTest(t, restarted, "GET", "/download/home/"+target, "", nil, true)
		if res.StatusCode != http.StatusOK || strings.Contains(body, "Original ") || strings.Contains(body, "香港 #1 (2)") {
			t.Fatalf("%s download returned %d or retained a renamed or duplicate node", target, res.StatusCode)
		}
		for _, value := range []string{"香港#1", "自定义 VMess", "自定义 Rocket", "Keep Snell", "192.0.2.41", "192.0.2.42", "192.0.2.43", "proxy.example", uuid} {
			if !strings.Contains(body, value) {
				t.Errorf("%s download is missing %q", target, value)
			}
		}
	}
}
