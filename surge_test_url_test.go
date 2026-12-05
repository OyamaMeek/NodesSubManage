package main

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestSakuraNodeSurgeTestURL(t *testing.T) {
	const sakuraURL = "https://www.gstatic.com/generate_204"
	const existingURL = "https://example.com/ping"
	dir, config := nodeFolderTestConfig(t, "备用 JP-Sakura-1", "JP－Sakura－2", "Spare", "Ordinary")
	writeFixture(t, dir, "nodes.conf", "[Proxy]\n"+
		"JP-Sakura-native = snell, 192.0.2.11, 443, psk=fixture, version=4, TEST-URL = "+existingURL+"\n"+
		"Other native = snell, 192.0.2.12, 443, psk=fixture, version=4, test-url="+existingURL+"\n")
	config = strings.Replace(config, "sources: [{file: nodes.txt}]", "sources: [{file: nodes.txt}, {file: nodes.conf}]", 1)
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	enableAdminTestSubscriptions(t, server)
	_, clashBefore := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)

	checkSurge := func(body, spareURL, automaticURL string) {
		t.Helper()
		nodes, skipped, err := parseSurgeNodes(body)
		if err != nil || skipped != 0 || len(nodes) != 6 {
			t.Fatalf("expected six Surge nodes, got %d, skipped %d: %v", len(nodes), skipped, err)
		}
		want := map[string]string{
			"192.0.2.1": sakuraURL, "192.0.2.2": automaticURL, "192.0.2.3": spareURL,
			"192.0.2.4": "", "192.0.2.11": sakuraURL, "192.0.2.12": existingURL,
		}
		for _, n := range nodes {
			var got []string
			for _, field := range n.surgeFields[3:] {
				key, value, ok := strings.Cut(field, "=")
				if ok && strings.EqualFold(strings.TrimSpace(key), "test-url") {
					got = append(got, strings.TrimSpace(value))
				}
			}
			var expected []string
			if address := want[stringValue(n.values["server"])]; address != "" {
				expected = []string{address}
			}
			if !slices.Equal(got, expected) {
				t.Errorf("%s test URLs = %q, want %q", n.name(), got, expected)
			}
		}
	}

	_, initial := requestNodeFolderTest(t, server, "GET", "/download/demo/surge.conf", nil, http.StatusOK)
	checkSurge(initial, "", sakuraURL)

	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	spare := nodeFolderTestToken(t, page, "Spare")
	automatic := nodeFolderTestToken(t, page, "JP－Sakura－2")
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {spare}, "folder": {"folder:JP-Sakura"}}, http.StatusSeeOther)
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {automatic}, "folder": {"none"}}, http.StatusSeeOther)
	_, download := requestNodeFolderTest(t, server, "GET", "/download/demo/surge.conf?group=default", nil, http.StatusOK)
	checkSurge(download, sakuraURL, "")
	res, subscription := requestAdminTest(t, server, "GET", "/sub/demo/surge", "", map[string]string{"Authorization": "Bearer " + testToken}, false)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("Surge subscription returned %d", res.StatusCode)
	}
	checkSurge(subscription, sakuraURL, "")
	_, clashAfter := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)
	if clashAfter != clashBefore || strings.Contains(clashAfter, sakuraURL) {
		t.Error("Surge test URLs changed Clash output")
	}

	requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {spare}, "folder": {"auto"}}, http.StatusSeeOther)
	_, latest := requestNodeFolderTest(t, server, "GET", "/download/demo/surge.conf", nil, http.StatusOK)
	checkSurge(latest, "", "")
}
