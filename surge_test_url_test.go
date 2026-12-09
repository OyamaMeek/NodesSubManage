package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

const adminSurgeTestURLPath = "/nodes/surge-test-url"

func TestAdminNodeSurgeTestURL(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "JP-Sakura", "Spare", "Ordinary")
	const address = "https://example.test/ping?region=jp&check=1"
	const nativeBefore = "https://native.example/first"
	const nativeLast = "https://native.example/last"
	const nativeOverride = "https://example.test/ping?value='"
	writeFixture(t, dir, "nodes.conf", "[Proxy]\nNative = snell, 192.0.2.9, 443, psk=fixture, version=4, TEST-URL="+nativeBefore+", test-url=\""+nativeLast+"\"\n")
	config = strings.Replace(config, "{file: nodes.txt}]", "{file: nodes.txt}, {file: nodes.conf}]", 1)
	path := writeFixture(t, dir, "profiles.yaml", config)
	server := startNodeFolderTestServer(t, path)
	enableAdminTestSubscriptions(t, server)
	_, legacy := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(legacy, `"node_surge_test_urls"`) {
		t.Fatal("backup should omit empty URL overrides")
	}
	_, clashBefore := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)
	subscribe := func(t *testing.T, server *httptest.Server, target string) string {
		t.Helper()
		res, body := requestAdminTest(t, server, "GET", "/sub/demo/"+target, "", map[string]string{"Authorization": "Bearer " + testToken}, false)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("subscription %s returned %d", target, res.StatusCode)
		}
		return body
	}
	clashSubBefore := subscribe(t, server, "clash")
	cli := func(t *testing.T, path, target string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(t.Context(), []string{"convert", "-config", path, "-profile", "demo", "-target", target}, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	clashCLIBefore := cli(t, path, "clash")
	checkExports := func(t *testing.T, server *httptest.Server, path, sakura, spare string, native []string) {
		t.Helper()
		want := map[string][]string{"192.0.2.1": {sakura}, "192.0.2.3": nil, "192.0.2.9": native}
		if spare != "" {
			want["192.0.2.2"] = []string{spare}
		} else {
			want["192.0.2.2"] = nil
		}
		_, download := requestNodeFolderTest(t, server, "GET", "/download/demo/surge.conf", nil, http.StatusOK)
		for _, body := range []string{download, subscribe(t, server, "surge"), cli(t, path, "surge")} {
			nodes, skipped, err := parseSurgeNodes(body)
			if err != nil || skipped != 0 || len(nodes) != len(want) {
				t.Fatalf("invalid Surge export: got %d nodes, skipped %d: %v", len(nodes), skipped, err)
			}
			for _, n := range nodes {
				host := stringValue(n.values["server"])
				addresses, ok := want[host]
				var got []string
				for _, field := range n.surgeFields[3:] {
					key, value, found := strings.Cut(field, "=")
					if found && strings.EqualFold(strings.TrimSpace(key), "test-url") {
						got = append(got, unquoteSurge(strings.TrimSpace(value)))
					}
				}
				if !ok || !slices.Equal(got, addresses) {
					t.Errorf("node %s test URLs = %q, want %q", host, got, addresses)
				}
			}
		}
		_, clash := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)
		if clash != clashBefore || subscribe(t, server, "clash") != clashSubBefore || cli(t, path, "clash") != clashCLIBefore {
			t.Fatal("node URL overrides changed Clash output")
		}
	}

	checkExports(t, server, path, sakuraSurgeTestAddress, "", []string{nativeBefore, nativeLast})
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	tokens := []string{
		nodeFolderTestToken(t, page, "JP-Sakura"), nodeFolderTestToken(t, page, "Spare"), nodeFolderTestToken(t, page, "Native"),
	}
	for i, value := range []string{" " + address + " ", address, nativeOverride} {
		res, _ := requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath,
			url.Values{"node_token": {tokens[i]}, "test_url": {value}, "filter": {"default"}}, http.StatusSeeOther)
		if res.Header.Get("Location") != "/?profile=demo&test_url_updated=1&group=default#nodes" {
			t.Fatal("did not preserve the group filter")
		}
	}
	checkExports(t, server, path, address, address, []string{nativeOverride})
	_, backup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	var exported dataBackup
	if err := json.Unmarshal([]byte(backup), &exported); err != nil || len(exported.Settings.NodeSurgeTestURLs["demo"]) != 3 {
		t.Fatalf("backup missed URL overrides: %v", err)
	}
	var savedKey string
	for key := range exported.Settings.NodeSurgeTestURLs["demo"] {
		savedKey = key
		break
	}
	server.Close()
	server = startNodeFolderTestServer(t, path)
	checkExports(t, server, path, address, address, []string{nativeOverride})
	restoredPath := writeFixture(t, dir, "restored.yaml", config)
	restored := startNodeFolderTestServer(t, restoredPath)
	if res := uploadAdminBackup(t, restored, backup, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restoring URL overrides returned %d", res.StatusCode)
	}
	checkExports(t, restored, restoredPath, address, address, []string{nativeOverride})
	for _, invalid := range []struct{ name, old, new string }{
		{"unknown profile", `"node_surge_test_urls": {`, `"node_surge_test_urls": {"missing": {},`},
		{"invalid profile", `"node_surge_test_urls": {`, `"node_surge_test_urls": {"bad profile": {},`},
		{"invalid key", `"` + savedKey + `":`, `"bad-key":`},
		{"invalid URL", "https://example.test/ping?region=jp", "ftp://example.test/ping?region=jp"},
		{"untrimmed URL", "https://example.test/ping?region=jp", " https://example.test/ping?region=jp"},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			data := strings.Replace(backup, invalid.old, invalid.new, 1)
			if res := uploadAdminBackup(t, restored, data, "1", "", true); res.StatusCode != http.StatusBadRequest {
				t.Fatalf("invalid backup returned %d", res.StatusCode)
			}
		})
	}
	if res := uploadAdminBackup(t, restored, legacy, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restoring a legacy backup returned %d", res.StatusCode)
	}
	checkExports(t, restored, restoredPath, sakuraSurgeTestAddress, "", []string{nativeBefore, nativeLast})
	for _, token := range tokens {
		res, _ := requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath,
			url.Values{"node_token": {token}, "test_url": {""}, "filter": {"missing"}}, http.StatusSeeOther)
		if res.Header.Get("Location") != "/?profile=demo&test_url_updated=1#nodes" {
			t.Fatal("redirect included an unknown filter")
		}
	}
	checkExports(t, server, path, sakuraSurgeTestAddress, "", []string{nativeBefore, nativeLast})
	_, cleaned := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(cleaned, `"node_surge_test_urls"`) {
		t.Fatal("clearing all overrides left an empty profile map")
	}
}

func TestAdminNodeSurgeTestURLRejectsInvalidRequests(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "Primary", "Spare")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	token := nodeFolderTestToken(t, page, "Primary")
	form := url.Values{"node_token": {token}, "test_url": {"https://example.test/ping"}}
	for _, tc := range []struct {
		name    string
		headers map[string]string
		auth    bool
		status  int
	}{
		{"unauthenticated", nil, false, http.StatusUnauthorized},
		{"cross-origin", map[string]string{"Origin": "https://foreign.example"}, true, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, _ := requestAdminTest(t, server, "POST", adminSurgeTestURLPath, form.Encode(), tc.headers, tc.auth)
			if res.StatusCode != tc.status || res.Header.Get("Cache-Control") != "private, no-store" {
				t.Fatalf("returned %d, want %d with no-store", res.StatusCode, tc.status)
			}
		})
	}
	for _, tc := range []struct{ name, value string }{
		{"relative", "//example.test/ping"},
		{"scheme", "ftp://example.test/ping"},
		{"no host", "https:///ping"},
		{"fragment", "https://example.test/ping#"},
		{"comma", "https://example.test/one,two"},
		{"semicolon", "https://example.test/one;two"},
		{"double quote", "https://example.test/one\"two"},
		{"backslash", "https://example.test/one\\two"},
		{"space", "https://example.test/one two"},
		{"unicode space", "https://example.test/one\u00a0two"},
		{"newline", "https://example.test/one\ntwo"},
		{"control", "https://example.test/one\x7ftwo"},
		{"unicode control", "https://example.test/one\u0085two"},
		{"invalid UTF-8", "https://example.test/one\xfftwo"},
		{"bad escape", "https://example.test/one%zz"},
		{"overlong", "https://example.test/" + strings.Repeat("x", 2048)},
		{"oversized body", strings.Repeat("x", 64<<10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath,
				url.Values{"node_token": {token}, "test_url": {tc.value}}, http.StatusBadRequest)
		})
	}
	for name, encoded := range map[string]string{
		"missing token":      "test_url=https%3A%2F%2Fexample.test",
		"invalid token":      "node_token=invalid",
		"tampered signature": "node_token=" + url.QueryEscape(token+"A"),
		"duplicate token":    form.Encode() + "&node_token=" + url.QueryEscape(token),
		"duplicate address":  form.Encode() + "&test_url=",
		"duplicate filter":   form.Encode() + "&filter=default&filter=default",
		"malformed form":     form.Encode() + "&test_url=%ZZ",
	} {
		t.Run(name, func(t *testing.T) {
			res, _ := requestAdminTest(t, server, "POST", adminSurgeTestURLPath, encoded, nil, true)
			if res.StatusCode != http.StatusBadRequest {
				t.Fatalf("invalid form returned %d", res.StatusCode)
			}
		})
	}
	const prefix = "https://example.test/"
	limit := prefix + strings.Repeat("x", 2048-len(prefix))
	requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath,
		url.Values{"node_token": {token}, "test_url": {limit}}, http.StatusSeeOther)
	deleteNode := func(token string) {
		t.Helper()
		requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{"node_token": {token}, "confirm": {"1"}}, http.StatusSeeOther)
	}
	deleteNode(token)
	requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath, form, http.StatusConflict)
	_, withoutImport := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(withoutImport, `"node_surge_test_urls"`) {
		t.Fatal("source deletion left an override")
	}
	requestNodeFolderTest(t, server, "POST", "/nodes", url.Values{"links": {"trojan://fixture@192.0.2.9:443#Imported"}}, http.StatusSeeOther)
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	imported := nodeFolderTestToken(t, page, "Imported")
	form.Set("node_token", imported)
	requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath, form, http.StatusSeeOther)
	deleteNode(imported)
	requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath, form, http.StatusConflict)
	_, cleaned := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(cleaned, `"node_surge_test_urls"`) {
		t.Fatal("import deletion left an override")
	}
	if res := uploadAdminBackup(t, server, withoutImport, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restoring state without the import returned %d", res.StatusCode)
	}
	requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath, form, http.StatusConflict)
}

func TestAdminNodeSurgeTestURLConcurrentChanges(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "First", "Second", "Spare")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	first := nodeFolderTestToken(t, page, "First")
	second := nodeFolderTestToken(t, page, "Second")
	t.Run("different nodes", func(t *testing.T) {
		for _, tc := range []struct{ token, name string }{{first, "first"}, {second, "second"}} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				requestNodeFolderTest(t, server, "POST", adminSurgeTestURLPath,
					url.Values{"node_token": {tc.token}, "test_url": {"https://example.test/" + tc.name}}, http.StatusSeeOther)
			})
		}
	})
	_, backup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if !strings.Contains(backup, "https://example.test/first") || !strings.Contains(backup, "https://example.test/second") {
		t.Fatal("parallel changes lost an override")
	}
	t.Run("update and delete", func(t *testing.T) {
		t.Run("update", func(t *testing.T) {
			t.Parallel()
			form := url.Values{"node_token": {first}, "test_url": {"https://example.test/updated"}}
			res, _ := requestAdminTest(t, server, "POST", adminSurgeTestURLPath, form.Encode(), nil, true)
			if res.StatusCode != http.StatusSeeOther && res.StatusCode != http.StatusConflict {
				t.Fatalf("concurrent URL update returned %d", res.StatusCode)
			}
		})
		t.Run("delete", func(t *testing.T) {
			t.Parallel()
			requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{"node_token": {first}, "confirm": {"1"}}, http.StatusSeeOther)
		})
		t.Run("render", func(t *testing.T) {
			t.Parallel()
			requestNodeFolderTest(t, server, "GET", "/download/demo/surge.conf", nil, http.StatusOK)
		})
	})
	_, backup = requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(backup, "https://example.test/first") || strings.Contains(backup, "https://example.test/updated") ||
		!strings.Contains(backup, "https://example.test/second") {
		t.Fatal("concurrent deletion left an override or removed an unrelated override")
	}
}

func TestAdminNodeSurgeTestURLDefaults(t *testing.T) {
	nodes, _, err := parseSurgeNodes("[Proxy]\nNative = snell, 192.0.2.1, 443, psk=fixture, TEST-URL=https://old.example, test-url=\"https://new.example\"")
	if err != nil || len(nodes) != 1 {
		t.Fatalf("invalid native node: %v", err)
	}
	n := nodes[0]
	check := func(n node, address, source string) {
		t.Helper()
		if got, origin := defaultSurgeTestURL(n); got != address || origin != source {
			t.Errorf("default address = %q from %q, want %q from %q", got, origin, address, source)
		}
	}
	check(n, "https://new.example", "native")
	n.surgeTestURLOverride = "https://override.example"
	check(n, "https://new.example", "native")
	folder := "SaKuRa"
	n.folderOverride = &folder
	check(n, sakuraSurgeTestAddress, "sakura")
	folder = ""
	check(n, "https://new.example", "native")
	n, err = (nodeEdit{Format: "Surge", Config: "Sakura edited = snell, 192.0.2.1, 443, psk=fixture"}).apply(n)
	if err != nil {
		t.Fatal(err)
	}
	check(n, sakuraSurgeTestAddress, "sakura")
	check(node{}, "", "")
}

func TestSakuraNodeSurgeTestURL(t *testing.T) {
	const sakuraURL = "https://www.gstatic.com/generate_204"
	const existingURL = "https://example.com/ping"
	dir, config := nodeFolderTestConfig(t, "备用 JP-Sakura-1", "US-Sakura-1", "sakura-hk", "Sakura", "JP－Sakura－2", "Spare", "Ordinary")
	writeFixture(t, dir, "nodes.conf", "[Proxy]\n"+
		"Sakura-native = snell, 192.0.2.11, 443, psk=fixture, version=4, TEST-URL = "+existingURL+"\n"+
		"Other native = snell, 192.0.2.12, 443, psk=fixture, version=4, test-url="+existingURL+"\n")
	config = strings.Replace(config, "sources: [{file: nodes.txt}]", "sources: [{file: nodes.txt}, {file: nodes.conf}]", 1)
	path := writeFixture(t, dir, "profiles.yaml", config)
	server := startNodeFolderTestServer(t, path)
	enableAdminTestSubscriptions(t, server)
	_, clashBefore := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)

	checkSurge := func(t *testing.T, endpoint, body, spareURL, otherNativeURL string) {
		t.Helper()
		want := map[string]string{
			"192.0.2.1":  sakuraURL,
			"192.0.2.2":  sakuraURL,
			"192.0.2.3":  sakuraURL,
			"192.0.2.4":  sakuraURL,
			"192.0.2.5":  sakuraURL,
			"192.0.2.6":  spareURL,
			"192.0.2.7":  "",
			"192.0.2.11": sakuraURL,
			"192.0.2.12": otherNativeURL,
		}
		nodes, skipped, err := parseSurgeNodes(body)
		if err != nil || skipped != 0 || len(nodes) != len(want) {
			t.Fatalf("%s: expected %d Surge nodes, got %d, skipped %d: %v", endpoint, len(want), len(nodes), skipped, err)
		}
		for _, n := range nodes {
			host := stringValue(n.values["server"])
			address, ok := want[host]
			if !ok {
				t.Errorf("%s: unexpected or duplicate node %q", endpoint, n.name())
				continue
			}
			delete(want, host)
			var got []string
			for _, field := range n.surgeFields[3:] {
				key, value, ok := strings.Cut(field, "=")
				if ok && strings.EqualFold(strings.TrimSpace(key), "test-url") {
					got = append(got, strings.TrimSpace(value))
				}
			}
			var expected []string
			if address != "" {
				expected = []string{address}
			}
			if !slices.Equal(got, expected) {
				t.Errorf("%s: %s test URLs = %q, want %q", endpoint, n.name(), got, expected)
			}
		}
	}

	checkExports := func(stage, spareURL, otherNativeURL string) {
		t.Run(stage, func(t *testing.T) {
			const downloadPath = "/download/demo/surge.conf?group=default"
			const subscriptionPath = "/sub/demo/surge"
			_, download := requestNodeFolderTest(t, server, "GET", downloadPath, nil, http.StatusOK)
			checkSurge(t, downloadPath, download, spareURL, otherNativeURL)
			res, subscription := requestAdminTest(t, server, "GET", subscriptionPath, "", map[string]string{"Authorization": "Bearer " + testToken}, false)
			if res.StatusCode != http.StatusOK {
				t.Fatalf("Surge subscription returned %d", res.StatusCode)
			}
			checkSurge(t, subscriptionPath, subscription, spareURL, otherNativeURL)
			_, clash := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)
			if clash != clashBefore || strings.Contains(clash, sakuraURL) {
				t.Error("Clash output changed or contains the Sakura test URL")
			}
		})
	}
	setFolder := func(name, field, value string) {
		t.Helper()
		_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
		token := nodeFolderTestToken(t, page, name)
		requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {token}, field: {value}}, http.StatusSeeOther)
	}

	checkExports("initial", "", existingURL)
	setFolder("Spare", "new_folder", "Sakura")
	checkExports("Sakura folder", sakuraURL, existingURL)
	setFolder("Other native", "new_folder", "Sakura")
	checkExports("native in Sakura folder", sakuraURL, sakuraURL)
	setFolder("JP－Sakura－2", "folder", "none")
	checkExports("Sakura node without folder", sakuraURL, sakuraURL)
	setFolder("Spare", "folder", "none")
	checkExports("Spare without folder", "", sakuraURL)
	setFolder("Spare", "new_folder", "hk-sakura")
	checkExports("hk-sakura folder", sakuraURL, sakuraURL)

	server.Close()
	server = startNodeFolderTestServer(t, path)
	checkExports("after server restart", sakuraURL, sakuraURL)

	setFolder("Spare", "folder", "auto")
	setFolder("Other native", "folder", "auto")
	checkExports("restored automatic folders", "", existingURL)
}
