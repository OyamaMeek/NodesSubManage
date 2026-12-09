package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"
)

const adminNodeSortPath = "/nodes/sort"

func TestNodeSortNaturalAndRegionHelpers(t *testing.T) {
	names := []string{"JP-Sakura-10", "🇭🇰 HK-2", "jp-sakura-2", "HK-10", "JP-Sakura-01", "JP-Sakura-1", "US-Edge"}
	got := slices.Clone(names)
	slices.SortStableFunc(got, compareNatural)
	want := []string{"🇭🇰 HK-2", "HK-10", "JP-Sakura-1", "JP-Sakura-01", "jp-sakura-2", "JP-Sakura-10", "US-Edge"}
	if !slices.Equal(got, want) {
		t.Fatalf("compareNatural order = %q, want %q", got, want)
	}

	if got := stripLeadingFlag("🇯🇵 JP-Sakura-1"); got != "JP-Sakura-1" {
		t.Fatalf("stripLeadingFlag = %q, want JP-Sakura-1", got)
	}
	if got := stripLeadingFlag("🇯🇵"); got != "🇯🇵" {
		t.Fatalf("stripLeadingFlag bare flag = %q, want 🇯🇵", got)
	}

	regionInput := []string{"Mystery", "US-LA", "🇯🇵 Alpha", "TW-Taipei", "HK-Direct", "JP-Beta", "SG-One"}
	sortItems(regionInput, nodeSort{Mode: nodeSortRegion}, func(name string) nodeSortKey {
		return nodeSortKey{Name: name}
	})
	wantRegion := []string{"HK-Direct", "TW-Taipei", "SG-One", "🇯🇵 Alpha", "JP-Beta", "US-LA", "Mystery"}
	if !slices.Equal(regionInput, wantRegion) {
		t.Fatalf("region sort = %q, want %q", regionInput, wantRegion)
	}
}

func TestNodeSortValidation(t *testing.T) {
	validKey := "source-" + strings.Repeat("a", 64)
	validCases := []nodeSort{
		{},
		{Mode: nodeSortSource},
		{Mode: nodeSortNameAsc},
		{Mode: nodeSortNameDesc},
		{Mode: nodeSortRegion},
		{Mode: nodeSortProtocol},
		{Mode: nodeSortGroup},
		{Mode: nodeSortCustom},
		{Mode: nodeSortCustom, CustomOrder: []string{validKey}},
	}
	for _, tc := range validCases {
		if err := tc.validate(); err != nil {
			t.Errorf("validate(%+v) failed: %v", tc, err)
		}
	}
	invalidCases := []nodeSort{
		{Mode: "random"},
		{Mode: nodeSortNameAsc, CustomOrder: []string{validKey}},
		{Mode: nodeSortCustom, CustomOrder: []string{"bad-key"}},
		{Mode: nodeSortCustom, CustomOrder: []string{validKey, validKey}},
	}
	for _, tc := range invalidCases {
		if err := tc.validate(); err == nil {
			t.Errorf("validate(%+v) succeeded, want error", tc)
		}
	}
}

func TestAdminNodeSortModesAndExports(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	rawNodes := strings.Join([]string{
		"trojan://pass@192.0.2.1:443#US-West-10",
		"vless://11111111-1111-1111-1111-111111111111@192.0.2.2:443?security=tls#JP-Sakura-10",
		"ss://YWVzLTEyOC1nY206c2VjcmV0@192.0.2.3:8388#HK-Core-1",
		"vless://11111111-1111-1111-1111-111111111111@192.0.2.4:443?security=tls#JP-Sakura-2",
		"trojan://pass@192.0.2.5:443#Mystery-Node",
	}, "\n") + "\n"
	writeFixture(t, dir, "nodes.txt", rawNodes)
	writeFixture(t, dir, "routing.ini", strings.Join([]string{
		"[custom]",
		"custom_proxy_group=Proxy`select`[]DIRECT`.*",
		"custom_proxy_group=Japan`select`(JP|Sakura)",
		"ruleset=Proxy,[]FINAL",
	}, "\n")+"\n")
	config := "profiles:\n  demo:\n    token: " + testToken + "\n    rules: routing.ini\n    sources:\n      - {name: list, file: nodes.txt}\n"
	path := writeFixture(t, dir, "profiles.yaml", config)
	server := startNodeFolderTestServer(t, path)
	enableAdminTestSubscriptions(t, server)

	// 创建自定义分组并将部分节点归入该组
	requestNodeFolderTest(t, server, "POST", "/nodes/groups", url.Values{
		"profile": {"demo"}, "operation": {"create"}, "name": {"专线"},
	}, http.StatusSeeOther)
	_, groupsPage := requestNodeFolderTest(t, server, "GET", "/nodes/groups?profile=demo", nil, http.StatusOK)
	_, customGroupID, found := strings.Cut(groupsPage, `name="group" value="`)
	customGroupID, _, _ = strings.Cut(customGroupID, `"`)
	if !found || customGroupID == "" {
		t.Fatal("failed to locate created custom group ID")
	}

	_, initialPage := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	tokens := map[string]string{
		"US-West-10":   nodeFolderTestToken(t, initialPage, "US-West-10"),
		"JP-Sakura-10": nodeFolderTestToken(t, initialPage, "JP-Sakura-10"),
		"HK-Core-1":    nodeFolderTestToken(t, initialPage, "HK-Core-1"),
		"JP-Sakura-2":  nodeFolderTestToken(t, initialPage, "JP-Sakura-2"),
		"Mystery-Node": nodeFolderTestToken(t, initialPage, "Mystery-Node"),
	}
	for _, name := range []string{"US-West-10", "HK-Core-1"} {
		requestNodeFolderTest(t, server, "POST", "/nodes/group", url.Values{
			"node_token": {tokens[name]}, "group": {customGroupID},
		}, http.StatusSeeOther)
	}

	// 初始默认顺序：备份不应包含 node_sort
	_, legacyBackup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(legacyBackup, `"node_sort"`) {
		t.Fatal("default sort should omit node_sort in backup")
	}

	subscribe := func(target string) string {
		t.Helper()
		res, body := requestAdminTest(t, server, "GET", "/sub/demo/"+target, "", map[string]string{"Authorization": "Bearer " + testToken}, false)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET /sub/demo/%s returned %d", target, res.StatusCode)
		}
		return body
	}
	cliExport := func(cfgPath, target string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(t.Context(), []string{"convert", "-config", cfgPath, "-profile", "demo", "-target", target}, &out); err != nil {
			t.Fatalf("cli convert %s failed: %v", target, err)
		}
		return out.String()
	}
	verifyOrder := func(t *testing.T, srv *httptest.Server, cfgPath string, wantAdmin, wantExport []string) {
		t.Helper()
		_, page := requestNodeFolderTest(t, srv, "GET", "/", nil, http.StatusOK)
		gotAdmin := extractAdminNodeOrder(page)
		if !slices.Equal(gotAdmin, wantAdmin) {
			t.Fatalf("admin table order = %q, want %q", gotAdmin, wantAdmin)
		}
		_, clashDL := requestNodeFolderTest(t, srv, "GET", "/download/demo/index.html", nil, http.StatusOK)
		_, surgeDL := requestNodeFolderTest(t, srv, "GET", "/download/demo/surge.conf", nil, http.StatusOK)
		clashSources := []string{clashDL, cliExport(cfgPath, "clash")}
		surgeSources := []string{surgeDL, cliExport(cfgPath, "surge")}
		if srv == server {
			clashSources = append(clashSources, subscribe("clash"))
			surgeSources = append(surgeSources, subscribe("surge"))
		}
		for idx, body := range clashSources {
			proxies, proxyGroup := parseClashExportOrder(t, body, "Proxy")
			if !slices.Equal(proxies, wantExport) {
				t.Fatalf("clash[%d] proxies = %q, want %q", idx, proxies, wantExport)
			}
			wantGroup := append([]string{"DIRECT"}, wantExport...)
			if !slices.Equal(proxyGroup, wantGroup) {
				t.Fatalf("clash[%d] Proxy group = %q, want %q", idx, proxyGroup, wantGroup)
			}
		}
		for idx, body := range surgeSources {
			proxies, proxyGroup := parseSurgeExportOrder(t, body, "Proxy")
			if !slices.Equal(proxies, wantExport) {
				t.Fatalf("surge[%d] proxies = %q, want %q", idx, proxies, wantExport)
			}
			wantGroup := append([]string{"DIRECT"}, wantExport...)
			if !slices.Equal(proxyGroup, wantGroup) {
				t.Fatalf("surge[%d] Proxy group = %q, want %q", idx, proxyGroup, wantGroup)
			}
		}
	}

	setSort := func(mode string, orderTokens []string, filter string) string {
		t.Helper()
		form := url.Values{"profile": {"demo"}, "mode": {mode}}
		if filter != "" {
			form.Set("filter", filter)
		}
		for _, tok := range orderTokens {
			form.Add("order", tok)
		}
		res, _ := requestNodeFolderTest(t, server, "POST", adminNodeSortPath, form, http.StatusSeeOther)
		return res.Header.Get("Location")
	}

	// 1. 名称自然升序（JP-Sakura-2 排在 JP-Sakura-10 之前，文件夹成员同步顺序）
	loc := setSort(nodeSortNameAsc, nil, customGroupID)
	wantLoc := "/?profile=demo&sort_updated=1&group=" + url.QueryEscape(customGroupID) + "#nodes"
	if loc != wantLoc {
		t.Fatalf("redirect location = %q, want %q", loc, wantLoc)
	}
	verifyOrder(t, server, path,
		[]string{"HK-Core-1", "JP-Sakura-2", "JP-Sakura-10", "Mystery-Node", "US-West-10"},
		[]string{"🇭🇰 HK-Core-1", "🇯🇵 JP-Sakura-2", "🇯🇵 JP-Sakura-10", "Mystery-Node", "🇺🇸 US-West-10"},
	)

	// 2. 名称降序
	setSort(nodeSortNameDesc, nil, "missing-group")
	verifyOrder(t, server, path,
		[]string{"US-West-10", "Mystery-Node", "JP-Sakura-10", "JP-Sakura-2", "HK-Core-1"},
		[]string{"🇺🇸 US-West-10", "Mystery-Node", "🇯🇵 JP-Sakura-10", "🇯🇵 JP-Sakura-2", "🇭🇰 HK-Core-1"},
	)

	// 3. 按地区顺序（HK -> JP -> US -> 未识别）
	setSort(nodeSortRegion, nil, "")
	verifyOrder(t, server, path,
		[]string{"HK-Core-1", "JP-Sakura-2", "JP-Sakura-10", "US-West-10", "Mystery-Node"},
		[]string{"🇭🇰 HK-Core-1", "🇯🇵 JP-Sakura-2", "🇯🇵 JP-Sakura-10", "🇺🇸 US-West-10", "Mystery-Node"},
	)

	// 4. 按协议排序（ss -> trojan -> vless）
	setSort(nodeSortProtocol, nil, "")
	verifyOrder(t, server, path,
		[]string{"HK-Core-1", "Mystery-Node", "US-West-10", "JP-Sakura-2", "JP-Sakura-10"},
		[]string{"🇭🇰 HK-Core-1", "Mystery-Node", "🇺🇸 US-West-10", "🇯🇵 JP-Sakura-2", "🇯🇵 JP-Sakura-10"},
	)

	// 5. 按分组排序（default 在前，专线在后，组内按名称自然升序）
	setSort(nodeSortGroup, nil, "")
	verifyOrder(t, server, path,
		[]string{"JP-Sakura-2", "JP-Sakura-10", "Mystery-Node", "HK-Core-1", "US-West-10"},
		[]string{"🇯🇵 JP-Sakura-2", "🇯🇵 JP-Sakura-10", "Mystery-Node", "🇭🇰 HK-Core-1", "🇺🇸 US-West-10"},
	)

	// 按组筛选下载保持分组内排序
	_, filteredClash := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html?filter_groups=1&group="+url.QueryEscape(customGroupID), nil, http.StatusOK)
	filteredProxies, _ := parseClashExportOrder(t, filteredClash, "Proxy")
	if !slices.Equal(filteredProxies, []string{"🇭🇰 HK-Core-1", "🇺🇸 US-West-10"}) {
		t.Fatalf("filtered clash proxies = %q, want HK then US", filteredProxies)
	}

	// 6. 自定义顺序（只指定前 3 个，其余按来源顺序追加末尾；含重复 token 去重）
	setSort(nodeSortCustom, []string{
		tokens["Mystery-Node"],
		tokens["JP-Sakura-2"],
		tokens["Mystery-Node"],
		tokens["HK-Core-1"],
	}, "")
	// 注意：在列表展示中 foldNodeRows 会将自动文件夹 JP-Sakura 的两个成员聚合到首次出现位置（JP-Sakura-2 处），
	// 因此列表展示为 Mystery-Node, JP-Sakura-2, JP-Sakura-10, HK-Core-1, US-West-10；
	// 而导出不做 UI 文件夹折叠，严格按照自定义顺序（Mystery, JP-2, HK-1, 再追加剩余来源顺序 US-10, JP-10）。
	_, customPage := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	wantCustomAdmin := []string{"Mystery-Node", "JP-Sakura-2", "JP-Sakura-10", "HK-Core-1", "US-West-10"}
	if got := extractAdminNodeOrder(customPage); !slices.Equal(got, wantCustomAdmin) {
		t.Fatalf("custom admin order = %q, want %q", got, wantCustomAdmin)
	}
	wantCustomExport := []string{"Mystery-Node", "🇯🇵 JP-Sakura-2", "🇭🇰 HK-Core-1", "🇺🇸 US-West-10", "🇯🇵 JP-Sakura-10"}
	_, clashCustom := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)
	if got, _ := parseClashExportOrder(t, clashCustom, "Proxy"); !slices.Equal(got, wantCustomExport) {
		t.Fatalf("custom clash export = %q, want %q", got, wantCustomExport)
	}
	_, surgeCustom := requestNodeFolderTest(t, server, "GET", "/download/demo/surge.conf", nil, http.StatusOK)
	if got, _ := parseSurgeExportOrder(t, surgeCustom, "Proxy"); !slices.Equal(got, wantCustomExport) {
		t.Fatalf("custom surge export = %q, want %q", got, wantCustomExport)
	}
	if got, _ := parseClashExportOrder(t, subscribe("clash"), "Proxy"); !slices.Equal(got, wantCustomExport) {
		t.Fatalf("custom clash subscription = %q, want %q", got, wantCustomExport)
	}
	if got, _ := parseSurgeExportOrder(t, cliExport(path, "surge"), "Proxy"); !slices.Equal(got, wantCustomExport) {
		t.Fatalf("custom surge CLI = %q, want %q", got, wantCustomExport)
	}

	// 备份导出包含 node_sort，重启后持久化生效，恢复到新实例同样生效
	_, backup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	var exported dataBackup
	if err := json.Unmarshal([]byte(backup), &exported); err != nil {
		t.Fatalf("unmarshal backup: %v", err)
	}
	if exported.Settings.NodeSort["demo"].Mode != nodeSortCustom || len(exported.Settings.NodeSort["demo"].CustomOrder) != 3 {
		t.Fatalf("unexpected backup node_sort: %+v", exported.Settings.NodeSort["demo"])
	}

	server.Close()
	server = startNodeFolderTestServer(t, path)
	_, afterRestart := requestNodeFolderTest(t, server, "GET", "/download/demo/index.html", nil, http.StatusOK)
	if got, _ := parseClashExportOrder(t, afterRestart, "Proxy"); !slices.Equal(got, wantCustomExport) {
		t.Fatalf("after restart clash export = %q, want %q", got, wantCustomExport)
	}

	restoredPath := writeFixture(t, dir, "restored.yaml", config)
	restored := startNodeFolderTestServer(t, restoredPath)
	if res := uploadAdminBackup(t, restored, backup, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restore backup returned %d", res.StatusCode)
	}
	_, restoredClash := requestNodeFolderTest(t, restored, "GET", "/download/demo/index.html", nil, http.StatusOK)
	if got, _ := parseClashExportOrder(t, restoredClash, "Proxy"); !slices.Equal(got, wantCustomExport) {
		t.Fatalf("restored clash export = %q, want %q", got, wantCustomExport)
	}
	// 旧备份（无 node_sort）仍可恢复
	if res := uploadAdminBackup(t, restored, legacyBackup, "1", "", true); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restore legacy backup returned %d", res.StatusCode)
	}
	_, legacyClash := requestNodeFolderTest(t, restored, "GET", "/download/demo/index.html", nil, http.StatusOK)
	wantDefaultExport := []string{"🇺🇸 US-West-10", "🇯🇵 JP-Sakura-10", "🇭🇰 HK-Core-1", "🇯🇵 JP-Sakura-2", "Mystery-Node"}
	if got, _ := parseClashExportOrder(t, legacyClash, "Proxy"); !slices.Equal(got, wantDefaultExport) {
		t.Fatalf("legacy restored clash export = %q, want %q", got, wantDefaultExport)
	}

	// 删除节点会从 CustomOrder 中清理对应 key
	requestNodeFolderTest(t, server, "POST", "/nodes/delete", url.Values{
		"node_token": {tokens["Mystery-Node"]}, "confirm": {"1"},
	}, http.StatusSeeOther)
	_, afterDeleteBackup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	var afterDelete dataBackup
	if err := json.Unmarshal([]byte(afterDeleteBackup), &afterDelete); err != nil {
		t.Fatalf("unmarshal after-delete backup: %v", err)
	}
	if len(afterDelete.Settings.NodeSort["demo"].CustomOrder) != 2 {
		t.Fatalf("deleted node remained in custom_order: %+v", afterDelete.Settings.NodeSort["demo"].CustomOrder)
	}

	// 恢复默认顺序后，备份省略 node_sort
	setSort(nodeSortSource, nil, "")
	_, resetBackup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	if strings.Contains(resetBackup, `"node_sort"`) {
		t.Fatalf("reset to source should omit node_sort in backup: %s", resetBackup)
	}
}

func TestAdminNodeSortSecurityBackupAndConcurrency(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "US-1", "JP-1", "HK-1")
	config = strings.Replace(config, "profiles:\n", "profiles:\n  other:\n    token: "+testToken+"-other\n    sources:\n      - {name: list, file: nodes.txt}\n", 1)
	path := writeFixture(t, dir, "profiles.yaml", config)
	server := startNodeFolderTestServer(t, path)

	_, pageDemo := requestNodeFolderTest(t, server, "GET", "/?profile=demo", nil, http.StatusOK)
	_, pageOther := requestNodeFolderTest(t, server, "GET", "/?profile=other", nil, http.StatusOK)
	demoTok := nodeFolderTestToken(t, pageDemo, "HK-1")
	otherTok := nodeFolderTestToken(t, pageOther, "HK-1")

	// 401 未鉴权
	res, _ := requestAdminTest(t, server, "POST", adminNodeSortPath, url.Values{"profile": {"demo"}, "mode": {nodeSortRegion}}.Encode(), nil, false)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated sort returned %d, want 401", res.StatusCode)
	}
	// 403 跨源
	res, _ = requestAdminTest(t, server, "POST", adminNodeSortPath, url.Values{"profile": {"demo"}, "mode": {nodeSortRegion}}.Encode(), map[string]string{"Origin": "https://evil.example"}, true)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin sort returned %d, want 403", res.StatusCode)
	}
	// 400 非法参数与跨方案令牌
	for name, form := range map[string]url.Values{
		"missing mode":        {"profile": {"demo"}},
		"invalid mode":        {"profile": {"demo"}, "mode": {"bogus"}},
		"invalid profile":     {"profile": {"bad profile"}, "mode": {nodeSortRegion}},
		"tampered token":      {"profile": {"demo"}, "mode": {nodeSortCustom}, "order": {"invalid-token"}},
		"cross-profile token": {"profile": {"demo"}, "mode": {nodeSortCustom}, "order": {otherTok}},
	} {
		requestNodeFolderTest(t, server, "POST", adminNodeSortPath, form, http.StatusBadRequest)
		_ = name
	}
	// 409 不存在的方案
	requestNodeFolderTest(t, server, "POST", adminNodeSortPath, url.Values{"profile": {"missing"}, "mode": {nodeSortRegion}}, http.StatusConflict)

	// 无效备份拒绝
	requestNodeFolderTest(t, server, "POST", adminNodeSortPath, url.Values{"profile": {"demo"}, "mode": {nodeSortCustom}, "order": {demoTok}}, http.StatusSeeOther)
	_, backup := requestNodeFolderTest(t, server, "GET", "/export", nil, http.StatusOK)
	var exported dataBackup
	if err := json.Unmarshal([]byte(backup), &exported); err != nil {
		t.Fatal(err)
	}
	savedKey := exported.Settings.NodeSort["demo"].CustomOrder[0]
	for _, tc := range []struct{ name, old, new string }{
		{"unknown profile", `"node_sort": {`, `"node_sort": {"missing": {"mode": "region"},`},
		{"invalid mode", `"mode": "custom"`, `"mode": "invalid"`},
		{"custom_order with non-custom", `"mode": "custom"`, `"mode": "region"`},
		{"invalid custom key", `"` + savedKey + `"`, `"bad-key"`},
		{"duplicate custom key", `"` + savedKey + `"`, `"` + savedKey + `", "` + savedKey + `"`},
	} {
		bad := strings.Replace(backup, tc.old, tc.new, 1)
		if bad == backup {
			t.Fatalf("failed to mutate backup for %s", tc.name)
		}
		if res := uploadAdminBackup(t, server, bad, "1", "", true); res.StatusCode != http.StatusBadRequest {
			t.Errorf("invalid backup %s returned %d, want 400", tc.name, res.StatusCode)
		}
	}

	// 并发保存排序与文件夹设置（配合 -race 检测）
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := range 6 {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			mode := nodeSortNameAsc
			if idx%2 == 1 {
				mode = nodeSortRegion
			}
			res, _ := requestAdminTest(t, server, "POST", adminNodeSortPath, url.Values{"profile": {"demo"}, "mode": {mode}}.Encode(), nil, true)
			if res.StatusCode != http.StatusSeeOther {
				errs <- fmt.Errorf("concurrent sort %d returned %d", idx, res.StatusCode)
			}
		}(i)
		go func(idx int) {
			defer wg.Done()
			folder := "folder:并发"
			if idx%2 == 1 {
				folder = "auto"
			}
			res, _ := requestAdminTest(t, server, "POST", "/nodes/folder", url.Values{"node_token": {demoTok}, "folder": {folder}}.Encode(), nil, true)
			if res.StatusCode != http.StatusSeeOther {
				errs <- fmt.Errorf("concurrent folder %d returned %d", idx, res.StatusCode)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

var adminNodeButtonPattern = regexp.MustCompile(`class="node-details-trigger"[^>]*>([^<]+)</button>`)

func extractAdminNodeOrder(page string) []string {
	matches := adminNodeButtonPattern.FindAllStringSubmatch(page, -1)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, html.UnescapeString(m[1]))
	}
	return names
}

func parseClashExportOrder(t *testing.T, body, groupName string) ([]string, []string) {
	t.Helper()
	var parsed struct {
		Proxies     []struct{ Name string `yaml:"name"` } `yaml:"proxies"`
		ProxyGroups []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal([]byte(body), &parsed); err != nil {
		t.Fatalf("parse clash yaml: %v", err)
	}
	proxies := make([]string, 0, len(parsed.Proxies))
	for _, p := range parsed.Proxies {
		proxies = append(proxies, p.Name)
	}
	for _, g := range parsed.ProxyGroups {
		if g.Name == groupName {
			return proxies, g.Proxies
		}
	}
	t.Fatalf("clash export missing proxy group %q", groupName)
	return nil, nil
}

func parseSurgeExportOrder(t *testing.T, body, groupName string) ([]string, []string) {
	t.Helper()
	_, sections := parseSurgeSections(body)
	var proxies, groupMembers []string
	for _, sec := range sections {
		switch sec.header {
		case "[Proxy]":
			for _, line := range sec.lines {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
					continue
				}
				name, _, ok := strings.Cut(trimmed, "=")
				if ok {
					proxies = append(proxies, strings.TrimSpace(name))
				}
			}
		case "[Proxy Group]":
			for _, line := range sec.lines {
				trimmed := strings.TrimSpace(line)
				name, rest, ok := strings.Cut(trimmed, "=")
				if !ok || strings.TrimSpace(name) != groupName {
					continue
				}
				parts := strings.Split(rest, ",")
				for _, part := range parts[1:] {
					item := strings.TrimSpace(part)
					if item != "" && !strings.Contains(item, "=") {
						groupMembers = append(groupMembers, item)
					}
				}
			}
		}
	}
	if len(groupMembers) == 0 {
		t.Fatalf("surge export missing proxy group %q", groupName)
	}
	return proxies, groupMembers
}

func TestAdminNodeSortInlineDragTemplateAndFetch(t *testing.T) {
	dir, config := nodeFolderTestConfig(t, "US-2", "HK-1", "JP-Sakura-10", "JP-Sakura-2")
	server := startNodeFolderTestServer(t, writeFixture(t, dir, "profiles.yaml", config))

	// 创建分组并将 HK-1 移入自定义组，验证筛选状态下隐藏的完整顺序列表仍包含全部节点
	requestNodeFolderTest(t, server, "POST", "/nodes/groups", url.Values{
		"profile": {"demo"}, "operation": {"create"}, "name": {"香港组"},
	}, http.StatusSeeOther)
	_, groupsPage := requestNodeFolderTest(t, server, "GET", "/nodes/groups?profile=demo", nil, http.StatusOK)
	_, groupID, _ := strings.Cut(groupsPage, `name="group" value="`)
	groupID, _, _ = strings.Cut(groupID, `"`)

	_, initial := requestNodeFolderTest(t, server, "GET", "/", nil, http.StatusOK)
	// 不再渲染单独的排序按钮与排序弹窗
	for _, unwanted := range []string{`id="node-sort-trigger"`, `id="node-sort-dialog"`} {
		if strings.Contains(initial, unwanted) {
			t.Fatalf("home page should not contain %s", unwanted)
		}
	}
	// 主列表直接渲染左侧拖动手柄与完整顺序状态
	for _, want := range []string{
		`class="node-table node-table-sortable"`,
		`class="node-drag-cell"`,
		`class="node-drag-handle"`,
		`data-drag-kind="folder"`,
		`data-drag-kind="member"`,
		`data-drag-kind="node"`,
		`id="node-sort-state"`,
		`data-profile="demo"`,
	} {
		if !strings.Contains(initial, want) {
			t.Fatalf("initial home page missing %s", want)
		}
	}
	if strings.Contains(initial, "fixture") {
		t.Fatal("home page leaked node credentials in drag handles or sort state")
	}

	hkTok := nodeFolderTestToken(t, initial, "HK-1")
	jp2Tok := nodeFolderTestToken(t, initial, "JP-Sakura-2")
	jp10Tok := nodeFolderTestToken(t, initial, "JP-Sakura-10")
	us2Tok := nodeFolderTestToken(t, initial, "US-2")
	requestNodeFolderTest(t, server, "POST", "/nodes/group", url.Values{
		"node_token": {hkTok}, "group": {groupID},
	}, http.StatusSeeOther)

	// 模拟前端直接拖动后通过 fetch 保存自定义顺序（返回 200 JSON）
	form := url.Values{"profile": {"demo"}, "mode": {nodeSortCustom}}
	for _, tok := range []string{jp2Tok, jp10Tok, hkTok, us2Tok} {
		form.Add("order", tok)
	}
	res, body := requestAdminTest(t, server, "POST", adminNodeSortPath, form.Encode(), map[string]string{
		"X-Requested-With": "fetch",
		"Accept":           "application/json",
	}, true)
	if res.StatusCode != http.StatusOK || strings.TrimSpace(body) != `{"ok":true}` {
		t.Fatalf("fetch sort returned %d %q, want 200 {\"ok\":true}", res.StatusCode, body)
	}

	// 验证筛选状态下 #node-sort-state 仍保留全部 4 个节点的新顺序
	_, filtered := requestNodeFolderTest(t, server, "GET", "/?profile=demo&group="+url.QueryEscape(groupID), nil, http.StatusOK)
	_, stateHTML, found := strings.Cut(filtered, `id="node-sort-state"`)
	stateHTML, _, _ = strings.Cut(stateHTML, `</div>`)
	if !found {
		t.Fatal("missing node-sort-state in filtered page")
	}
	tokenPattern := regexp.MustCompile(`data-full-order-token="([^"]+)"`)
	matches := tokenPattern.FindAllStringSubmatch(stateHTML, -1)
	var gotTokens []string
	for _, m := range matches {
		gotTokens = append(gotTokens, html.UnescapeString(m[1]))
	}
	if !slices.Equal(gotTokens, []string{jp2Tok, jp10Tok, hkTok, us2Tok}) {
		t.Fatalf("full-order state tokens mismatch: got %d tokens", len(gotTokens))
	}
}

