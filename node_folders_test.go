package main

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestAdminNodeFoldersAutomatic(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "Standalone", "US-RN-CF-1", "JP-GreenCloud", "Solo-Node",
		"JP-GreenCloud-Cloudflare", "US-RN-CF-2", "HK－ － West–One", "HK – West－Two", "Vault- – －")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolderOptions(t, page, "HK-West", "JP-GreenCloud", "US-RN")
	requireNodeFolder(t, page, "US-RN", "default", "2", "US-RN-CF-1", "US-RN-CF-2")
	requireNodeFolder(t, page, "JP-GreenCloud", "default", "3", "JP-GreenCloud", "JP-GreenCloud-Cloudflare")
	requireNodeFolder(t, page, "HK-West", "default", "5", "HK－ － West–One", "HK – West－Two")
	for _, node := range []struct{ name, automatic string }{
		{"Standalone", ""}, {"Solo-Node", "Solo-Node"}, {"Vault- – －", ""},
	} {
		row := nodeFolderTestRow(t, page, node.name)
		if strings.Contains(row, "node-folder-member") || !strings.Contains(row, `data-current-folder="auto" data-auto-folder="`+node.automatic+`"`) {
			t.Errorf("%s should be a standalone automatic row with prefix %q", node.name, node.automatic)
		}
	}
	if !strings.Contains(page, "9 个") || strings.Count(page, `class="node-folder-row"`) != 3 {
		t.Fatal("node or folder totals differ from the source list")
	}
}

func TestAdminNodeFoldersAssignment(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "JP-GreenCloud-1", "JP-GreenCloud-2", "Spare", "US-RN-1", "US-RN-2")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	spare := nodeFolderTestToken(t, page, "Spare")
	first := nodeFolderTestToken(t, page, "JP-GreenCloud-1")
	second := nodeFolderTestToken(t, page, "JP-GreenCloud-2")
	set := func(token, folder, name, filter, wantFilter string) string {
		t.Helper()
		form := url.Values{"node_token": {token}, "folder": {folder}, "new_folder": {name}, "filter": {filter}}
		res, _ := requestNodeFolderTest(t, server, "POST", "/nodes/folder", form, http.StatusSeeOther)
		want := "/?profile=demo&folder_updated=1"
		if wantFilter != "" {
			want += "&group=" + url.QueryEscape(wantFilter)
		}
		want += "#nodes"
		if got := res.Header.Get("Location"); got != want || res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("folder assignment redirect was %q, want %q with no-store", got, want)
		}
		_, page := requestNodeFolderTest(t, server, "GET", want, nil, http.StatusOK)
		if !strings.Contains(page, "节点文件夹已更新。") {
			t.Fatal("folder update confirmation is missing")
		}
		return page
	}
	page = set(spare, "folder:JP-GreenCloud", "", "default", "default")
	requireNodeFolder(t, page, "JP-GreenCloud", "default", "1", "JP-GreenCloud-1", "JP-GreenCloud-2", "Spare")
	page = set(spare, "none", "  自定义  ", "missing", "")
	requireNodeFolder(t, page, "自定义", "default", "2", "Spare")
	requireNodeFolderOptions(t, page, "JP-GreenCloud", "US-RN", "自定义")
	page = set(spare, "folder:  US-RN  ", " \t ", "", "")
	requireNodeFolder(t, page, "US-RN", "default", "2", "Spare", "US-RN-1", "US-RN-2")
	requireNodeFolderOptions(t, page, "JP-GreenCloud", "US-RN")
	page = set(first, "none", "", "", "")
	for _, node := range []struct{ name, value string }{{"JP-GreenCloud-1", "none"}, {"JP-GreenCloud-2", "auto"}} {
		row := nodeFolderTestRow(t, page, node.name)
		if strings.Contains(row, "node-folder-member") || !strings.Contains(row, `data-current-folder="`+node.value+`"`) {
			t.Fatalf("%s should be standalone with folder value %s", node.name, node.value)
		}
	}
	requireNodeFolderOptions(t, page, "US-RN")
	page = set(first, "auto", "", "", "")
	requireNodeFolder(t, page, "JP-GreenCloud", "default", "1", "JP-GreenCloud-1", "JP-GreenCloud-2")
	set(first, "invalid", "auto", "", "")
	page = set(second, "folder:none", "", "", "")
	requireNodeFolder(t, page, "auto", "default", "1", "JP-GreenCloud-1")
	requireNodeFolder(t, page, "none", "default", "2", "JP-GreenCloud-2")
	requireNodeFolderOptions(t, page, "US-RN", "auto", "none")
	for _, node := range []struct{ name, folder string }{{"JP-GreenCloud-1", "auto"}, {"JP-GreenCloud-2", "none"}} {
		if !strings.Contains(nodeFolderTestRow(t, page, node.name), `data-current-folder="folder:`+node.folder+`"`) {
			t.Fatalf("%s lost the custom folder value %s", node.name, node.folder)
		}
	}
	set(first, "", "", "", "")
	page = set(second, "auto", "", "", "")
	requireNodeFolder(t, page, "JP-GreenCloud", "default", "1", "JP-GreenCloud-1", "JP-GreenCloud-2")
}

func TestAdminNodeFoldersGroupsAndRenames(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "JP-GreenCloud-1", "JP-GreenCloud-2", "Before")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	requestNodeFolderTest(t, server, "POST", "/nodes/groups", url.Values{"profile": {"demo"}, "operation": {"create"}, "name": {"实验"}}, http.StatusSeeOther)
	_, groups := requestNodeFolderTest(t, server, "GET", "/nodes/groups?profile=demo", nil, http.StatusOK)
	_, group, found := strings.Cut(groups, `name="group" value="`)
	group, _, _ = strings.Cut(group, `"`)
	if !found || group == "" {
		t.Fatal("missing the created group")
	}
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	first := nodeFolderTestToken(t, page, "JP-GreenCloud-1")
	second := nodeFolderTestToken(t, page, "JP-GreenCloud-2")
	for _, token := range []string{first, second} {
		requestNodeFolderTest(t, server, "POST", "/nodes/group", url.Values{"node_token": {token}, "group": {group}}, http.StatusSeeOther)
	}
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolder(t, page, "JP-GreenCloud", "实验", "1", "JP-GreenCloud-1", "JP-GreenCloud-2")
	requestNodeFolderTest(t, server, "POST", "/nodes/group", url.Values{"node_token": {second}, "group": {"default"}}, http.StatusSeeOther)
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolder(t, page, "JP-GreenCloud", "多个分组", "1", "JP-GreenCloud-1", "JP-GreenCloud-2")

	filterPath := "/?profile=demo&group=" + url.QueryEscape(group)
	_, filtered := requestNodeFolderTest(t, server, "GET", filterPath, nil, http.StatusOK)
	requireNodeFolderOptions(t, filtered, "JP-GreenCloud")
	if !strings.Contains(filtered, `<span class="node-count">1 个</span>`) || strings.Contains(filtered, `class="node-folder-row"`) || strings.Contains(filtered, ">JP-GreenCloud-2</button></th>") {
		t.Fatal("group filter should show only its standalone node")
	}
	res, _ := requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{
		"node_token": {first}, "new_folder": {"仅实验组"}, "filter": {group},
	}, http.StatusSeeOther)
	if got := res.Header.Get("Location"); got != "/?profile=demo&folder_updated=1&group="+url.QueryEscape(group)+"#nodes" {
		t.Fatalf("folder assignment lost the active group, redirect %q", got)
	}
	_, filtered = requestNodeFolderTest(t, server, "GET", "/?profile=demo&group=default", nil, http.StatusOK)
	requireNodeFolderOptions(t, filtered, "仅实验组")
	row := nodeFolderTestRow(t, filtered, "Before")
	path := nodeDetailsURLFromPage(t, row, "/nodes/details/demo/0/")
	_, raw := requestNodeFolderTest(t, server, "GET", path, nil, http.StatusOK)
	var detail struct{ Config, Revision string }
	if err := json.Unmarshal([]byte(raw), &detail); err != nil {
		t.Fatal(err)
	}
	requestNodeFolderTest(t, server, "POST", path, url.Values{
		"config": {strings.Replace(detail.Config, "Before", "JP-GreenCloud-Edited", 1)}, "revision": {detail.Revision},
	}, http.StatusNoContent)
	_, filtered = requestNodeFolderTest(t, server, "GET", "/?profile=demo&group=default", nil, http.StatusOK)
	requireNodeFolderOptions(t, filtered, "JP-GreenCloud", "仅实验组")
	requireNodeFolder(t, filtered, "JP-GreenCloud", "default", "1", "JP-GreenCloud-2", "JP-GreenCloud-Edited")
}

func TestAdminNodeFoldersRejectInvalidRequests(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "Primary", "Spare")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	token := nodeFolderTestToken(t, page, "Primary")
	form := url.Values{"node_token": {token}, "new_folder": {"私有"}}
	for _, tc := range []struct {
		name    string
		form    url.Values
		headers map[string]string
		auth    bool
		status  int
	}{
		{name: "unauthenticated", form: form, status: http.StatusUnauthorized},
		{name: "cross-origin", form: form, headers: map[string]string{"Origin": "https://foreign.example"}, auth: true, status: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, _ := requestAdminTest(t, server, "POST", "/nodes/folder", tc.form.Encode(), tc.headers, tc.auth)
			if res.StatusCode != tc.status || res.Header.Get("Cache-Control") != "private, no-store" {
				t.Fatalf("returned %d, want %d with no-store", res.StatusCode, tc.status)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		fields url.Values
	}{
		{"missing token", url.Values{"node_token": nil}},
		{"invalid token", url.Values{"node_token": {"invalid"}}},
		{"tampered signature", url.Values{"node_token": {token + "A"}}},
		{"duplicate token", url.Values{"node_token": {token, token}}},
		{"duplicate folder", url.Values{"folder": {"auto", "none"}}},
		{"duplicate new folder", url.Values{"new_folder": {"One", "Two"}}},
		{"duplicate filter", url.Values{"filter": {"default", "default"}}},
		{"unknown selection", url.Values{"folder": {"existing"}}},
		{"empty selection name", url.Values{"folder": {"folder: "}}},
		{"overlong name", url.Values{"new_folder": {strings.Repeat("界", 65)}}},
		{"control character", url.Values{"folder": {"folder:One\x00Two"}}},
		{"control in new name", url.Values{"new_folder": {"One\nTwo"}}},
		{"invalid UTF-8", url.Values{"new_folder": {"One\xffTwo"}}},
		{"oversized body", url.Values{"new_folder": {strings.Repeat("x", 64<<10)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{"node_token": {token}}
			for key, values := range tc.fields {
				form[key] = values
			}
			requestNodeFolderTest(t, server, "POST", "/nodes/folder", form, http.StatusBadRequest)
		})
	}
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolderOptions(t, page)
	limitName := strings.Repeat("界", 64)
	form.Set("new_folder", limitName)
	res, _ := requestAdminTest(t, server, "POST", "/nodes/folder", form.Encode(), map[string]string{"Origin": server.URL}, true)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("valid 64-rune folder returned %d", res.StatusCode)
	}
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolder(t, page, limitName, "default", "1", "Primary")
	requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{"node_token": {token}, "confirm": {"1"}}, http.StatusSeeOther)
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", form, http.StatusConflict)

	_, beforeImport := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	requestNodeFolderTest(t, server, "POST", "/nodes", url.Values{"links": {"trojan://fixture@192.0.2.9:443#Imported"}}, http.StatusSeeOther)
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	imported := nodeFolderTestToken(t, page, "Imported")
	form.Set("node_token", imported)
	form.Set("new_folder", "已导入")
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", form, http.StatusSeeOther)
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolder(t, page, "已导入", "default", "2", "Imported")
	requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{"node_token": {imported}, "confirm": {"1"}}, http.StatusSeeOther)
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", form, http.StatusConflict)
	_, cleaned := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(cleaned, `"node_folders"`) {
		t.Fatal("deleting the imported node left its folder assignment in the backup")
	}
	if res := uploadAdminBackup(t, server, beforeImport, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restoring state without the import returned %d", res.StatusCode)
	}
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", form, http.StatusConflict)
}

func TestAdminNodeFoldersPersistence(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "JP-GreenCloud-1", "JP-GreenCloud-2", "Spare")
	config += "  work:\n    token: '" + testToken + "'\n    rules: routing.ini\n    sources: [{file: nodes.txt}]\n"
	path := writeFixture(t, dir, "profiles.yaml", config)
	server := startNodeFolderTestServer(t, path)
	enableAdminTestSubscriptions(t, server)
	_, legacy := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(legacy, `"node_folders"`) {
		t.Fatal("backup without overrides should omit node_folders")
	}
	getOutputs := func(server *httptest.Server) map[string]string {
		t.Helper()
		outputs := make(map[string]string)
		for _, format := range []string{"clash", "surge"} {
			_, outputs["download/"+format] = requestNodeFolderTest(t, server, "GET", "/download/demo/"+format, nil, http.StatusOK)
			res, body := requestAdminTest(t, server, "GET", "/sub/demo/"+format, "", map[string]string{"Authorization": "Bearer " + testToken}, false)
			if res.StatusCode != http.StatusOK {
				t.Fatalf("%s subscription returned %d", format, res.StatusCode)
			}
			outputs["subscription/"+format] = body
		}
		return outputs
	}
	before := getOutputs(server)
	_, page := requestNodeFolderTest(t, server, "GET", "/?profile=demo", nil, http.StatusOK)
	first := nodeFolderTestToken(t, page, "JP-GreenCloud-1")
	second := nodeFolderTestToken(t, page, "JP-GreenCloud-2")
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {first}, "new_folder": {"收藏"}}, http.StatusSeeOther)
	requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {second}, "folder": {"none"}}, http.StatusSeeOther)
	_, backup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if !strings.Contains(backup, `"node_folders"`) || !strings.Contains(backup, `"收藏"`) {
		t.Fatal("backup is missing the saved folder override")
	}
	server.Close()
	server = startNodeFolderTestServer(t, path)
	restored := startNodeFolderTestServer(t, writeFixture(t, dir, "restored.yaml", config))
	if res := uploadAdminBackup(t, restored, backup, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restoring folder overrides returned %d", res.StatusCode)
	}
	for _, instance := range []*httptest.Server{server, restored} {
		_, page := requestNodeFolderTest(t, instance, "GET", "/?profile=demo", nil, http.StatusOK)
		requireNodeFolder(t, page, "收藏", "default", "1", "JP-GreenCloud-1")
		if row := nodeFolderTestRow(t, page, "JP-GreenCloud-2"); !strings.Contains(row, `data-current-folder="none"`) || strings.Contains(row, "node-folder-member") {
			t.Fatal("explicit standalone state did not survive restart or restore")
		}
		_, other := requestNodeFolderTest(t, instance, "GET", "/?profile=work", nil, http.StatusOK)
		requireNodeFolderOptions(t, other, "JP-GreenCloud")
		for key, body := range getOutputs(instance) {
			if body != before[key] {
				t.Errorf("changing the folder altered %s output", key)
			}
		}
	}

	for _, invalid := range []struct{ name, old, new string }{
		{"unknown profile", `"node_folders": {`, `"node_folders": {"missing": {},`},
		{"malformed profile", `"node_folders": {`, `"node_folders": {"bad profile": {},`},
		{"malformed key", `"收藏"`, `"收藏", "bad-key": "Test"`},
		{"untrimmed name", `"收藏"`, `" 收藏 "`},
		{"overlong name", `"收藏"`, `"` + strings.Repeat("界", 65) + `"`},
		{"control character", `"收藏"`, `"藏\u0001夹"`},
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
	_, page = requestNodeFolderTest(t, restored, "GET", "/?profile=demo", nil, http.StatusOK)
	requireNodeFolder(t, page, "JP-GreenCloud", "default", "1", "JP-GreenCloud-1", "JP-GreenCloud-2")
	requireNodeFolderOptions(t, page, "JP-GreenCloud")

	for _, token := range []string{first, second} {
		requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{"node_token": {token}, "confirm": {"1"}}, http.StatusSeeOther)
	}
	_, page = requestNodeFolderTest(t, server, "GET", "/?profile=demo", nil, http.StatusOK)
	requireNodeFolderOptions(t, page)
	_, cleaned := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(cleaned, `"node_folders"`) {
		t.Fatal("deleting all overridden nodes left folder state in the backup")
	}
}

func TestAdminNodeFoldersConcurrentChanges(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "First", "Second", "Spare")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	first := nodeFolderTestToken(t, page, "First")
	second := nodeFolderTestToken(t, page, "Second")
	t.Run("assign to different nodes", func(t *testing.T) {
		for _, tc := range []struct{ token, folder string }{{first, "One"}, {second, "Two"}} {
			t.Run(tc.folder, func(t *testing.T) {
				t.Parallel()
				requestNodeFolderTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {tc.token}, "new_folder": {tc.folder}}, http.StatusSeeOther)
			})
		}
	})
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolderOptions(t, page, "One", "Two")
	t.Run("assign and delete a node", func(t *testing.T) {
		t.Run("assign", func(t *testing.T) {
			t.Parallel()
			form := url.Values{"node_token": {first}, "new_folder": {"Three"}}
			res, _ := requestAdminTest(t, server, "POST", "/nodes/folder", form.Encode(), nil, true)
			if res.StatusCode != http.StatusSeeOther && res.StatusCode != http.StatusConflict {
				t.Fatalf("concurrent folder assignment returned %d", res.StatusCode)
			}
		})
		t.Run("delete", func(t *testing.T) {
			t.Parallel()
			requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{"node_token": {first}, "confirm": {"1"}}, http.StatusSeeOther)
		})
	})
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	requireNodeFolderOptions(t, page, "Two")
	_, backup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(backup, `"One"`) || strings.Contains(backup, `"Three"`) || !strings.Contains(backup, `"Two"`) {
		t.Fatal("concurrent deletion left an override or removed an unrelated override")
	}
}

func nodeFolderTestConfig(t *testing.T, names ...string) (string, string) {
	t.Helper()
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	var links []string
	for i, name := range names {
		link := url.URL{Scheme: "trojan", User: url.User("fixture"), Host: fmt.Sprintf("192.0.2.%d:443", i+1), Fragment: name}
		links = append(links, link.String())
	}
	writeFixture(t, dir, "nodes.txt", strings.Join(links, "\n"))
	config := "profiles:\n  demo:\n    token: '" + testToken + "'\n    rules: routing.ini\n    sources: [{file: nodes.txt}]\n"
	return dir, config
}

func startNodeFolderTestServer(t *testing.T, path string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(loadAdminTestApp(t, path).handler())
	t.Cleanup(server.Close)
	return server
}

func requestNodeFolderTest(t *testing.T, server *httptest.Server, method, path string, form url.Values, want int) (*http.Response, string) {
	t.Helper()
	res, body := requestAdminTest(t, server, method, path, form.Encode(), nil, true)
	if res.StatusCode != want {
		t.Fatalf("%s %s returned %d, want %d", method, path, res.StatusCode, want)
	}
	return res, body
}

func nodeFolderTestRow(t *testing.T, page, name string) string {
	t.Helper()
	label := ">" + html.EscapeString(name) + "</button></th>"
	before, after, ok := strings.Cut(page, label)
	start := strings.LastIndex(before, "<tr ")
	rowEnd, _, closed := strings.Cut(after, "</tr>")
	if !ok || start < 0 || !closed {
		t.Fatalf("missing node row for %q", name)
	}
	return before[start:] + label + rowEnd
}

func nodeFolderTestToken(t *testing.T, page, name string) string {
	t.Helper()
	_, token, found := strings.Cut(nodeFolderTestRow(t, page, name), `data-folder-token="`)
	token, _, _ = strings.Cut(token, `"`)
	if !found || token == "" {
		t.Fatalf("missing folder token for %q", name)
	}
	return token
}

func requireNodeFolder(t *testing.T, page, name, group, id string, members ...string) {
	t.Helper()
	heading := "<span>" + html.EscapeString(name) + "</span>"
	before, after, found := strings.Cut(page, heading)
	start := strings.LastIndex(before, `<tr class="node-folder-row">`)
	end, _, _ := strings.Cut(after, "</tr>")
	if !found || start < 0 || !strings.Contains(before[start:], `data-folder-id="`+id+`"`) ||
		!strings.Contains(end, `<td class="node-group-cell" colspan="2">`+html.EscapeString(group)+`</td>`) ||
		!strings.Contains(end, fmt.Sprintf(`<span class="node-count">%d 个节点</span>`, len(members))) {
		t.Fatalf("folder %q is missing its heading, ID %s, group %q or count %d", name, id, group, len(members))
	}
	attribute := `data-folder-member="` + id + `"`
	if strings.Count(page, attribute) != len(members) {
		t.Fatalf("folder %q has unexpected member rows", name)
	}
	for _, member := range members {
		row := nodeFolderTestRow(t, page, member)
		_, rest, ordered := strings.Cut(after, row)
		if !ordered || !strings.Contains(row, attribute) {
			t.Fatalf("folder %q has missing or out-of-order member %q", name, member)
		}
		after = rest
	}
}

var nodeFolderOptionPattern = regexp.MustCompile(`<option value="folder:([^"]*)">`)

func requireNodeFolderOptions(t *testing.T, page string, want ...string) {
	t.Helper()
	_, selector, found := strings.Cut(page, `<select id="destination-folder"`)
	selector, _, _ = strings.Cut(selector, "</select>")
	var options []string
	for _, match := range nodeFolderOptionPattern.FindAllStringSubmatch(selector, -1) {
		options = append(options, html.UnescapeString(match[1]))
	}
	if !found || !slices.Equal(options, want) {
		t.Fatalf("folder options were %q, want %q", options, want)
	}
}

func TestAdminNodeRowActionsMenu(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "Standalone", "JP-Sakura-1", "JP-Sakura-2")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))
	_, page := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	if strings.Contains(page, `data-group-token="`) {
		t.Fatal("group action appeared with no custom groups")
	}
	requestNodeFolderTest(t, server, "POST", "/nodes/groups", url.Values{"profile": {"demo"}, "operation": {"create"}, "name": {"实验"}}, http.StatusSeeOther)
	_, page = requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	for _, name := range []string{"Standalone", "JP-Sakura-1", "JP-Sakura-2"} {
		row := nodeFolderTestRow(t, page, name)
		_, cell, hasCell := strings.Cut(row, `<td class="node-actions-cell">`)
		cell, _, hasCellEnd := strings.Cut(cell, "</td>")
		if !hasCell || !hasCellEnd {
			t.Fatalf("%s is missing its actions cell", name)
		}
		beforeMenu, rest, hasMenu := strings.Cut(cell, `<details class="node-actions-menu">`)
		menu, afterMenu, hasMenuEnd := strings.Cut(rest, "</details>")
		if !hasMenu || !hasMenuEnd {
			t.Fatalf("%s is missing the unified actions menu", name)
		}
		if strings.Contains(beforeMenu+afterMenu, `data-group-token="`) {
			t.Fatalf("%s still renders the group action outside the actions menu", name)
		}
		if !strings.Contains(menu, `aria-controls="node-group-dialog"`) ||
			!strings.Contains(menu, `data-group-token="`) || !strings.Contains(menu, `>分组</button>`) {
			t.Fatalf("%s actions menu is missing the 分组 action", name)
		}
		if strings.Contains(beforeMenu, "data-folder-token=") || strings.Contains(beforeMenu, "data-delete-token=") ||
			strings.Contains(beforeMenu, "data-copy-node-link=") || strings.Contains(beforeMenu, "data-surge-test-url-token=") ||
			strings.Contains(afterMenu, "data-folder-token=") || strings.Contains(afterMenu, "data-delete-token=") ||
			strings.Contains(afterMenu, "data-copy-node-link=") || strings.Contains(afterMenu, "data-surge-test-url-token=") {
			t.Fatalf("%s still renders node actions outside the actions menu", name)
		}
		if !strings.Contains(menu, "<span>操作</span>") ||
			!strings.Contains(menu, `data-copy-node-link="/nodes/link/demo/0/`) ||
			!strings.Contains(menu, `>复制链接</button>`) ||
			!strings.Contains(menu, `aria-controls="node-surge-test-url-dialog"`) ||
			!strings.Contains(menu, `data-surge-test-url-token="`) ||
			!strings.Contains(menu, `>Surge 测速地址</button>`) ||
			!strings.Contains(menu, `aria-controls="node-folder-dialog"`) ||
			!strings.Contains(menu, `data-folder-token="`) ||
			!strings.Contains(menu, `aria-controls="node-delete-dialog"`) ||
			!strings.Contains(menu, `data-delete-token="`) {
			t.Fatalf("%s actions menu is missing expected actions: %s", name, menu)
		}
		if strings.HasPrefix(name, "JP-Sakura") {
			if !strings.Contains(menu, `data-default-surge-test-url="https://www.gstatic.com/generate_204"`) ||
				!strings.Contains(menu, `data-default-surge-test-url-source="sakura"`) {
				t.Fatalf("%s actions menu is missing Sakura default Surge test URL metadata: %s", name, menu)
			}
		}
	}
	for _, want := range []string{
		`id="node-surge-test-url-dialog"`, `action="/nodes/surge-test-url"`, `id="node-link-dialog"`, `id="node-copy-notice"`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("home page missing %s", want)
		}
	}
	token := nodeFolderTestToken(t, page, "Standalone")
	res, _ := requestNodeFolderTest(t, server, "POST", "/nodes/surge-test-url", url.Values{
		"node_token": {token}, "test_url": {"http://cp.cloudflare.com/generate_204"},
	}, http.StatusSeeOther)
	_, updated := requestNodeFolderTest(t, server, "GET", res.Header.Get("Location"), nil, http.StatusOK)
	if !strings.Contains(updated, "Surge 测速地址已更新。") ||
		!strings.Contains(nodeFolderTestRow(t, updated, "Standalone"), `data-current-surge-test-url="http://cp.cloudflare.com/generate_204"`) {
		t.Fatal("home page did not show updated Surge test URL notice or attribute")
	}
}
