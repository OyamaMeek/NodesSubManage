package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestServePrintsInitialAdminTokenOnce(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", "")
	dir := t.TempDir()
	path := writeFixture(t, dir, "profiles.yaml", adminCredentialsTestConfig())
	settings := dir + "/custom.json"
	args := []string{"serve", "-config", path, "-settings", settings, "-listen", "127.0.0.1:0"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var output bytes.Buffer
	if err := run(ctx, args, &output); err != nil {
		t.Fatal(err)
	}
	printed, found := strings.CutPrefix(strings.TrimSpace(output.String()), "Initial administrator token: ")
	randomBytes, err := hex.DecodeString(printed)
	if !found || err != nil || len(randomBytes) != 32 {
		t.Fatal("first startup did not print a 32-byte administrator token")
	}
	file := settings + ".admin.json"
	data, err := os.ReadFile(file)
	if err != nil || bytes.Contains(data, []byte(printed)) {
		t.Fatalf("initial credential was missing or contained the plaintext token: %v", err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("administrator credential file mode is %o", info.Mode().Perm())
	}

	t.Setenv("NODESUB_ADMIN_TOKEN", "stale")
	output.Reset()
	if err := run(ctx, args, &output); err != nil || output.Len() != 0 {
		t.Fatalf("restart printed administrator credentials or failed: output length %d, error %v", output.Len(), err)
	}
	a, err := loadApp(path)
	if err != nil {
		t.Fatal(err)
	}
	a.settingsPath = settings
	if err := a.initializeAdministrator(&output); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.handler())
	t.Cleanup(server.Close)
	assertCredentialLogin(t, server, "admin", printed, http.StatusSeeOther)
	assertCredentialLogin(t, server, "admin", "stale", http.StatusUnauthorized)

	writeFixture(t, dir, "custom.json.admin.json", "{}")
	if err := run(ctx, args, &output); err == nil || output.Len() != 0 {
		t.Fatal("startup silently replaced an invalid administrator credential file")
	}
}

func TestAdminChangesCredentialsFromSettings(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	path := writeFixture(t, dir, "profiles.yaml", adminCredentialsTestConfig())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var output bytes.Buffer
	if err := run(ctx, []string{"serve", "-config", path, "-listen", "127.0.0.1:0"}, &output); err != nil || output.Len() != 0 {
		t.Fatalf("migration printed credentials or failed: output length %d, error %v", output.Len(), err)
	}
	newServer := func() *httptest.Server {
		a := loadAdminTestApp(t, path)
		server := httptest.NewServer(a.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer()
	enableAdminTestSubscriptions(t, server)
	session := assertCredentialLogin(t, server, "admin", adminTestToken, http.StatusSeeOther)
	res, page := requestAdminTest(t, server, "GET", "/settings", "", session, false)
	const route = "/settings/credentials"
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `action="`+route+`"`) || strings.Contains(page, adminTestToken) {
		t.Fatalf("settings did not expose a safe credential form: status %d", res.StatusCode)
	}
	if !strings.Contains(page, `minlength="8"`) || !strings.Contains(page, "新密码至少 8 个字符") {
		t.Error("settings did not render the eight-character password minimum")
	}
	const nextUser = "新管理员"
	const nextPassword = " 秋山微风望月 "
	const shortPassword = "四季平安万事如"
	form := func(username, current, password, confirmation string) string {
		return url.Values{"username": {username}, "current_password": {current}, "new_password": {password}, "confirm_password": {confirmation}}.Encode()
	}
	for _, tc := range []struct {
		name, payload string
		headers       map[string]string
		want          int
	}{
		{"unauthenticated", form(nextUser, adminTestToken, "", ""), nil, 401},
		{"cross-origin", form(nextUser, adminTestToken, "", ""), map[string]string{"Cookie": session["Cookie"], "Origin": "https://foreign.example"}, 403},
		{"wrong current password", form(nextUser, "incorrect", "", ""), session, 403},
		{"mismatched passwords", form(nextUser, adminTestToken, nextPassword, "different"), session, 400},
		{"seven-character password", form(nextUser, adminTestToken, shortPassword, shortPassword), session, 400},
		{"invalid username", form("new:admin", adminTestToken, "", ""), session, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, body := requestAdminTest(t, server, "POST", route, tc.payload, tc.headers, false)
			if res.StatusCode != tc.want || strings.Contains(body, adminTestToken) || strings.Contains(body, nextPassword) {
				t.Fatalf("credential change returned %d, want %d, or echoed a submitted password", res.StatusCode, tc.want)
			}
		})
	}

	res, _ = requestAdminTest(t, server, "POST", route, form(nextUser, adminTestToken, "", ""), session, false)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login?credentials_updated=1" || len(res.Cookies()) != 1 || res.Cookies()[0].MaxAge >= 0 {
		t.Fatalf("username change did not return to login and clear the cookie: status %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, server, "GET", "/settings", "", session, false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("previous session survived username change: status %d", res.StatusCode)
	}
	assertCredentialLogin(t, server, "admin", adminTestToken, http.StatusUnauthorized)
	session = assertCredentialLogin(t, server, nextUser, adminTestToken, http.StatusSeeOther)
	res, _ = requestAdminTest(t, server, "POST", route, form(nextUser, adminTestToken, nextPassword, nextPassword), session, false)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("eight-character password change returned %d, want %d", res.StatusCode, http.StatusSeeOther)
	}
	if res, _ := requestAdminTest(t, server, "GET", "/settings", "", session, false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("previous session survived password change: status %d", res.StatusCode)
	}
	assertCredentialLogin(t, server, nextUser, adminTestToken, http.StatusUnauthorized)

	restarted := newServer()
	assertCredentialLogin(t, restarted, nextUser, nextPassword, http.StatusSeeOther)
	assertCredentialLogin(t, restarted, "admin", adminTestToken, http.StatusUnauthorized)
	basic := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(nextUser+":"+nextPassword))}
	res, backup := requestAdminTest(t, restarted, "GET", "/export", "", basic, false)
	if res.StatusCode != http.StatusOK || strings.Contains(backup, nextUser) || strings.Contains(backup, nextPassword) || strings.Contains(backup, "password_hash") {
		t.Fatalf("new Basic credentials failed or appeared in the backup: status %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, restarted, "GET", "/sub/home?token="+testToken, "", nil, false); res.StatusCode != http.StatusOK {
		t.Fatalf("existing subscription token returned %d after credential changes", res.StatusCode)
	}
}

func adminCredentialsTestConfig() string {
	return fmt.Sprintf("profiles:\n  home:\n    rules: routing.ini\n    token: '%s'\n    sources:\n      - node: '%s'\n", testToken, realityLink)
}

func assertCredentialLogin(t *testing.T, server *httptest.Server, username, password string, status int) map[string]string {
	t.Helper()
	form := url.Values{"username": {username}, "password": {password}}.Encode()
	res, _ := requestAdminTest(t, server, "POST", "/login", form, nil, false)
	if res.StatusCode != status {
		t.Fatalf("administrator login returned %d, want %d", res.StatusCode, status)
	}
	if status == http.StatusSeeOther {
		for _, cookie := range res.Cookies() {
			if cookie.Name == adminSessionCookieName && cookie.Value != "" {
				return map[string]string{"Cookie": cookie.Name + "=" + cookie.Value}
			}
		}
		t.Fatal("successful administrator login returned no session cookie")
	}
	return nil
}
