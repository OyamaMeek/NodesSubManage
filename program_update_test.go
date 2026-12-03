package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProgramUpdateSettings(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeFixture(t, dir, "profiles.yaml", "profiles:\n  demo:\n    sources: [{node: 'trojan://sample@192.0.2.1:443#Node'}]\n")
	a := loadAdminTestApp(t, filepath.Join(dir, "profiles.yaml"))
	a.updateStatusDir = t.TempDir()
	server := httptest.NewServer(a.handler())
	defer server.Close()
	response, body := requestAdminTest(t, server, "GET", "/settings", "", nil, true)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "程序更新") || strings.Contains(body, `action="/settings/update"`) {
		t.Fatalf("settings should display the version without an update action: HTTP %d", response.StatusCode)
	}
	response, _ = requestAdminTest(t, server, "POST", "/settings/update", "", nil, true)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("missing updater should reject updates: HTTP %d", response.StatusCode)
	}

	writeFixture(t, a.updateStatusDir, "ready", "")
	response, body = requestAdminTest(t, server, "GET", "/settings", "", nil, true)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `action="/settings/update"`) {
		t.Fatalf("settings should offer an update: HTTP %d", response.StatusCode)
	}
	for _, method := range []string{"GET", "POST"} {
		response, _ = requestAdminTest(t, server, method, "/settings/update", "", nil, false)
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("anonymous %s should be rejected: HTTP %d", method, response.StatusCode)
		}
	}
	response, _ = requestAdminTest(t, server, "POST", "/settings/update", "", map[string]string{"Sec-Fetch-Site": "cross-site"}, true)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site update should be rejected: HTTP %d", response.StatusCode)
	}
	requestPath := filepath.Join(dir, "update.request")
	if _, err := os.Stat(requestPath); !os.IsNotExist(err) {
		t.Fatalf("unexpected update request before authorized submission: %v", err)
	}
	for range 2 {
		response, _ = requestAdminTest(t, server, "POST", "/settings/update", "", nil, true)
		if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/settings#program-update" {
			t.Fatalf("authorized update should return to settings: HTTP %d", response.StatusCode)
		}
	}
	info, err := os.Stat(requestPath)
	if err != nil || info.Size() != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("update should create one private, empty request: %v, %v", info, err)
	}
	response, body = requestAdminTest(t, server, "GET", "/settings/update", "", nil, true)
	if response.StatusCode != http.StatusOK || strings.TrimSpace(body) != "pending" {
		t.Fatalf("expected pending update: HTTP %d, %q", response.StatusCode, body)
	}
	response, body = requestAdminTest(t, server, "GET", "/settings", "", nil, true)
	if !strings.Contains(body, "data-program-update-pending") || !strings.Contains(body, `type="submit" disabled>一键更新`) {
		t.Fatal("pending update should disable the button and start polling")
	}
	if err := os.Remove(requestPath); err != nil {
		t.Fatal(err)
	}
	for status, message := range map[string]string{
		"current": "已是最新正式版", "updated": "程序更新成功", "failed": "更新失败",
		"rolled-back": "已恢复上一版", "rollback-failed": "自动恢复失败",
	} {
		writeFixture(t, a.updateStatusDir, "result", status+"\n")
		_, body = requestAdminTest(t, server, "GET", "/settings", "", nil, true)
		if !strings.Contains(body, message) {
			t.Errorf("settings should show the %q result", status)
		}
	}
}
