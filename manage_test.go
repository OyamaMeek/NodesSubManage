package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestManagementOpensDefaultMenu(t *testing.T) {
	managementTerminal(t, "", []terminalStep{
		{"服务状态", ""},
		{"强制重置管理员密码", ""},
		{"2. 启动服务", ""},
		{"3. 停止服务", ""},
		{"请选择", "0\r"},
	})
}

func TestManagementReportsUnavailableSystemd(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	managementTerminal(t, "", []terminalStep{
		{"服务状态：无法查询", ""},
		{"请选择", "2\r"},
		{"启动服务失败", ""},
		{"服务状态：无法查询", ""},
		{"请选择", "0\r"},
	})
}

func TestManagementResetFromTerminal(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	dir := t.TempDir()
	writeMinimalRouting(t, dir)
	path := writeFixture(t, dir, "profiles.yaml", adminCredentialsTestConfig())
	settings := dir + "/custom.json"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	serveArgs := []string{"serve", "-config", path, "-settings", settings, "-listen", "127.0.0.1:0"}
	if err := run(ctx, serveArgs, io.Discard); err != nil {
		t.Fatal(err)
	}
	newServer := func() *httptest.Server {
		a, err := loadApp(path)
		if err != nil {
			t.Fatal(err)
		}
		a.settingsPath = settings
		if err := a.initializeAdministrator(io.Discard); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(a.handler())
		t.Cleanup(server.Close)
		return server
	}
	server := newServer()
	enableAdminTestSubscriptions(t, server)
	session := assertCredentialLogin(t, server, "admin", adminTestToken, http.StatusSeeOther)
	const username = "本机管理员"
	form := url.Values{"username": {username}, "current_password": {adminTestToken}, "new_password": {""}, "confirm_password": {""}}.Encode()
	if res, _ := requestAdminTest(t, server, "POST", "/settings/credentials", form, session, false); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("renaming administrator returned %d", res.StatusCode)
	}
	session = assertCredentialLogin(t, server, username, adminTestToken, http.StatusSeeOther)
	server.Close()

	const password = "nsm-8-ok"
	credentialPath := settings + ".admin.json"
	before, err := os.ReadFile(credentialPath)
	if err != nil {
		t.Fatal(err)
	}
	transcript := managementTerminal(t, settings, []terminalStep{
		{"请选择", "7\r"},
		{"请选择", "1\r"},
		{"新密码", "seven-7\r"},
		{"至少 8 个字符", ""},
		{"请选择", "1\r"},
		{"新密码", password + "\r"},
		{"确认新密码", "different password\r"},
		{"两次输入的新密码不一致", ""},
		{"请选择", "1\r"},
		{"新密码", "\x03"},
	})
	if strings.Contains(transcript, password) || strings.Contains(transcript, "different password") {
		t.Fatal("terminal echoed a password")
	}
	afterCancel, err := os.ReadFile(credentialPath)
	if err != nil || !bytes.Equal(before, afterCancel) {
		t.Fatalf("cancelled reset modified credentials: %v", err)
	}
	transcript = managementTerminal(t, settings, []terminalStep{
		{"请选择", "1\r"},
		{"新密码", password + "\r"},
		{"确认新密码", password + "\r"},
		{"密码已重置", ""},
		{"请选择", "0\r"},
	})
	if strings.Contains(transcript, password) || strings.Contains(transcript, "当前密码") {
		t.Fatal("reset exposed a password or asked for the old password")
	}
	data, err := os.ReadFile(credentialPath)
	if err != nil || bytes.Contains(data, []byte(password)) {
		t.Fatalf("credentials missing or plaintext password saved: %v", err)
	}
	info, err := os.Stat(credentialPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("credential file has mode %o", info.Mode().Perm())
	}
	if err := run(ctx, serveArgs, io.Discard); err != nil {
		t.Fatal(err)
	}
	restarted := newServer()
	assertCredentialLogin(t, restarted, username, password, http.StatusSeeOther)
	assertCredentialLogin(t, restarted, username, adminTestToken, http.StatusUnauthorized)
	if res, _ := requestAdminTest(t, restarted, "GET", "/settings", "", session, false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session from before the reset returned %d", res.StatusCode)
	}
	if res, _ := requestAdminTest(t, restarted, "GET", "/sub/home?token="+testToken, "", nil, false); res.StatusCode != http.StatusOK {
		t.Fatalf("existing subscription returned %d after reset", res.StatusCode)
	}
}

func TestManagementRejectsResetWhileServing(t *testing.T) {
	t.Setenv("NODESUB_ADMIN_TOKEN", "")
	dir := t.TempDir()
	path := writeFixture(t, dir, "profiles.yaml", adminCredentialsTestConfig())
	settings := dir + "/custom.json"
	reader, writer := io.Pipe()
	t.Cleanup(func() { reader.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		err := run(ctx, []string{"serve", "-config", path, "-settings", settings, "-listen", "127.0.0.1:0"}, writer)
		writer.CloseWithError(err)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	if line, err := bufio.NewReader(reader).ReadString('\n'); err != nil || !strings.HasPrefix(line, "Initial administrator token: ") {
		t.Fatalf("service did not start: %v", err)
	}
	managementTerminal(t, settings, []terminalStep{
		{"服务状态：自定义实例", ""},
		{"请选择", "3\r"},
		{"请输入 0 或 1", ""},
		{"请选择", "1\r"},
		{"请先停止服务", ""},
		{"请选择", "0\r"},
	})
}

func TestManagementResetRunningService(t *testing.T) {
	service := newManagementTestService(t)
	service.start(t)
	oldSession := service.login(t, adminTestToken, http.StatusSeeOther)
	service.request(t, http.MethodPost, "/settings/subscription", "enabled=1", oldSession, http.StatusSeeOther)
	pid := service.pid(t)
	const password = "new-management-password"
	transcript := managementTerminal(t, "", []terminalStep{
		{"服务状态：运行中", ""},
		{"请选择", "1\r"},
		{"正在停止服务...", ""},
		{"新密码：", password + "\r"},
		{"确认新密码：", password + "\r"},
		{"正在重新启动服务...", ""},
		{"管理员密码已重置，服务已重新启动。请使用新密码登录。", ""},
		{"服务状态：运行中", ""},
		{"请选择", "0\r"},
	})
	if strings.Contains(transcript, password) || strings.Contains(transcript, "当前密码") {
		t.Fatal("reset exposed a password or asked for the old password")
	}
	service.assertCalls(t, "show", "show", "stop", "start", "show")
	if service.pid(t) == pid {
		t.Fatal("service process was not replaced")
	}
	if bytes.Contains(service.credentials(t), []byte(password)) {
		t.Fatal("credentials contain the plaintext password")
	}
	newSession := service.login(t, password, http.StatusSeeOther)
	service.login(t, adminTestToken, http.StatusUnauthorized)
	service.request(t, http.MethodGet, "/settings", "", oldSession, http.StatusUnauthorized)
	service.request(t, http.MethodGet, "/settings", "", newSession, http.StatusOK)
	service.request(t, http.MethodGet, "/sub/home?token="+testToken, "", nil, http.StatusOK)
}

func TestManagementRestoresServiceAfterUnsuccessfulReset(t *testing.T) {
	tests := []struct {
		name        string
		activeState string
		steps       []terminalStep
		conflict    bool
		cancelled   bool
		signal      bool
		startFails  bool
	}{
		{
			name: "short password while activating", activeState: "activating",
			steps: []terminalStep{{"新密码：", "short\r"}, {"至少 8 个字符", ""}},
		},
		{
			name: "mismatch while reloading", activeState: "reloading",
			steps: []terminalStep{{"新密码：", "new-password\r"}, {"确认新密码：", "different-password\r"}, {"两次输入的新密码不一致。", ""}},
		},
		{name: "lock conflict", conflict: true, steps: []terminalStep{{"请先停止服务并结束其他重置后重试。", ""}}},
		{name: "Ctrl+C", cancelled: true, steps: []terminalStep{{"新密码：", "\x03"}}},
		{name: "Ctrl+D", cancelled: true, steps: []terminalStep{{"新密码：", "\x04"}}},
		{name: "SIGTERM during password input", cancelled: true, signal: true, steps: []terminalStep{{"新密码：", ""}}},
		{name: "cancel and start fails", cancelled: true, startFails: true, steps: []terminalStep{{"新密码：", "\x03"}}},
		{name: "validation and start fails", startFails: true, steps: []terminalStep{{"新密码：", "short\r"}, {"至少 8 个字符", ""}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := newManagementTestService(t)
			service.start(t)
			pid := service.pid(t)
			before := service.credentials(t)
			if tt.conflict {
				lock, err := lockAdministrator(service.settings+".admin.json", true)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
			}
			t.Setenv("NODESUB_TEST_SYSTEMCTL_ACTIVE_STATE", tt.activeState)
			if tt.startFails {
				t.Setenv("NODESUB_TEST_SYSTEMCTL_FAILURE", "start")
			}
			inputs := slices.Clone(tt.steps)
			var resetMessage []terminalStep
			if !tt.cancelled {
				last := len(inputs) - 1
				resetMessage = inputs[last:]
				inputs = inputs[:last]
			}
			steps := append([]terminalStep{{"请选择", "1\r"}, {"正在停止服务...", ""}}, inputs...)
			steps = append(steps, terminalStep{"正在重新启动服务...", ""})
			steps = append(steps, resetMessage...)
			switch {
			case tt.signal:
				steps = append(steps, terminalStep{"服务已重新启动。", ""})
			case tt.cancelled && tt.startFails:
				steps = append(steps, terminalStep{"已取消重置，但重新启动服务失败：", ""})
			case tt.cancelled:
				steps = append(steps, terminalStep{"已取消重置，服务已重新启动。", ""})
			case tt.startFails:
				steps = append(steps, terminalStep{"重新启动服务失败：", ""})
			default:
				steps = append(steps, terminalStep{"服务已重新启动。", ""})
			}
			wantCalls := []string{"show", "show", "stop", "start"}
			if !tt.cancelled {
				steps = append(steps, terminalStep{"请选择", "0\r"})
				wantCalls = append(wantCalls, "show")
			}
			var transcript string
			if tt.signal {
				transcript = managementTerminalProcess(t, "", steps, "新密码：")
			} else {
				transcript = managementTerminal(t, "", steps)
			}
			if strings.Contains(transcript, "new-password") || strings.Contains(transcript, "different-password") ||
				strings.Contains(transcript, "short") || (tt.conflict && strings.Contains(transcript, "新密码：")) {
				t.Fatal("terminal exposed a password or prompted despite a lock conflict")
			}
			service.assertCalls(t, wantCalls...)
			if !bytes.Equal(before, service.credentials(t)) {
				t.Fatal("unsuccessful reset modified credentials")
			}
			if tt.startFails {
				service.assertStopped(t)
				t.Setenv("NODESUB_TEST_SYSTEMCTL_FAILURE", "")
				service.start(t)
			}
			if service.pid(t) == pid {
				t.Fatal("service process was not replaced")
			}
			service.login(t, adminTestToken, http.StatusSeeOther)
		})
	}
}

func TestManagementResetWithoutAutomaticallyChangingService(t *testing.T) {
	tests := []struct {
		name, loadState, activeState, status string
		queryFails, custom                   bool
	}{
		{name: "inactive", status: "已停止"},
		{name: "failed", activeState: "failed", status: "故障"},
		{name: "deactivating", activeState: "deactivating", status: "停止中"},
		{name: "unit missing", loadState: "not-found", activeState: "active", status: "未安装"},
		{name: "systemd unavailable", queryFails: true, status: "无法查询"},
		{name: "custom", custom: true, status: "自定义实例"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := newManagementTestService(t)
			service.start(t)
			if err := service.stopProcess(); err != nil {
				t.Fatal(err)
			}
			t.Setenv("NODESUB_TEST_SYSTEMCTL_LOAD_STATE", tt.loadState)
			t.Setenv("NODESUB_TEST_SYSTEMCTL_ACTIVE_STATE", tt.activeState)
			if tt.queryFails {
				t.Setenv("NODESUB_TEST_SYSTEMCTL_FAILURE", "show")
			}
			settings := ""
			wantCalls := []string{"show", "show", "show"}
			if tt.custom {
				t.Setenv("NODESUB_TEST_MANAGEMENT_SETTINGS", filepath.Join(t.TempDir(), "default.json"))
				settings = service.settings
				wantCalls = nil
			}
			const password = "new-password"
			managementTerminal(t, settings, []terminalStep{
				{"服务状态：" + tt.status, ""},
				{"请选择", "1\r"},
				{"新密码：", password + "\r"},
				{"确认新密码：", password + "\r"},
				{"管理员密码已重置。请启动服务后用新密码登录。", ""},
				{"服务状态：" + tt.status, ""},
				{"请选择", "0\r"},
			})
			service.assertCalls(t, wantCalls...)
			service.assertStopped(t)
			service.start(t)
			service.login(t, password, http.StatusSeeOther)
		})
	}
}

func TestManagementResetReportsSystemctlFailures(t *testing.T) {
	t.Run("stop", func(t *testing.T) {
		service := newManagementTestService(t)
		service.start(t)
		pid := service.pid(t)
		before := service.credentials(t)
		t.Setenv("NODESUB_TEST_SYSTEMCTL_FAILURE", "stop")
		transcript := managementTerminal(t, "", []terminalStep{
			{"请选择", "1\r"},
			{"正在停止服务...", ""},
			{"停止服务失败：exit status 1：test systemctl stop failed", ""},
			{"服务状态：运行中", ""},
			{"请选择", "0\r"},
		})
		if strings.Contains(transcript, "新密码：") {
			t.Fatal("terminal prompted for a password after stopping failed")
		}
		service.assertCalls(t, "show", "show", "stop", "show")
		if service.pid(t) != pid || !bytes.Equal(before, service.credentials(t)) {
			t.Fatal("failed stop changed the process or credentials")
		}
		service.login(t, adminTestToken, http.StatusSeeOther)
	})
	t.Run("start", func(t *testing.T) {
		service := newManagementTestService(t)
		service.start(t)
		t.Setenv("NODESUB_TEST_SYSTEMCTL_FAILURE", "start")
		const password = "new-password"
		managementTerminal(t, "", []terminalStep{
			{"请选择", "1\r"},
			{"新密码：", password + "\r"},
			{"确认新密码：", password + "\r"},
			{"正在重新启动服务...", ""},
			{"管理员密码已重置，但重新启动服务失败：exit status 1：test systemctl start failed", ""},
			{"服务状态：已停止", ""},
			{"请选择", "0\r"},
		})
		service.assertCalls(t, "show", "show", "stop", "start", "show")
		service.assertStopped(t)
		service.start(t)
		service.login(t, password, http.StatusSeeOther)
		service.login(t, adminTestToken, http.StatusUnauthorized)
	})
}

const managementTestSystemctl = `#!/bin/sh
set -eu
[ "$1" = --no-ask-password ]
case "$2" in
	show)
		[ "$#" -eq 5 ] && [ "$3" = --property=LoadState ] && [ "$4" = --property=ActiveState ] && [ "$5" = nodesub.service ]
		;;
	start|stop)
		[ "$#" -eq 3 ] && [ "$3" = nodesub.service ]
		;;
	*) exit 2 ;;
esac
printf '%s\n' "$2" >> "$NODESUB_TEST_SYSTEMCTL_CALLS"
case "${NODESUB_TEST_SYSTEMCTL_FAILURE:-}" in
	"$2") printf 'test systemctl %s failed\n' "$2" >&2; exit 1 ;;
esac
exec curl -q --noproxy '*' -fsS --max-time 12 -X POST "$NODESUB_TEST_SYSTEMCTL_URL/$2"
`

type managementTestService struct {
	settings string
	config   string
	address  string
	calls    string
	control  *httptest.Server
	mu       sync.Mutex
	process  *exec.Cmd
	exited   chan error
}

func newManagementTestService(t *testing.T) *managementTestService {
	t.Helper()
	dir := t.TempDir()
	bin := t.TempDir()
	writeMinimalRouting(t, dir)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	service := &managementTestService{
		settings: filepath.Join(dir, "settings.json"),
		config:   writeFixture(t, dir, "profiles.yaml", adminCredentialsTestConfig()),
		address:  address,
		calls:    filepath.Join(dir, "systemctl.calls"),
	}
	service.control = httptest.NewServer(http.HandlerFunc(service.systemctl))
	t.Cleanup(func() {
		service.control.Close()
		if err := service.stopProcess(); err != nil {
			t.Error(err)
		}
	})
	script := filepath.Join(bin, "systemctl")
	if err := os.WriteFile(script, []byte(managementTestSystemctl), 0700); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("/bin/sh", "-n", script).Run(); err != nil {
		t.Fatalf("systemctl script syntax: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("NODESUB_ADMIN_TOKEN", adminTestToken)
	t.Setenv("NODESUB_TEST_MANAGEMENT_SETTINGS", service.settings)
	t.Setenv("NODESUB_TEST_SYSTEMCTL_CALLS", service.calls)
	t.Setenv("NODESUB_TEST_SYSTEMCTL_URL", service.control.URL)
	t.Setenv("NODESUB_TEST_SYSTEMCTL_FAILURE", "")
	t.Setenv("NODESUB_TEST_SYSTEMCTL_LOAD_STATE", "")
	t.Setenv("NODESUB_TEST_SYSTEMCTL_ACTIVE_STATE", "")
	return service
}

func (s *managementTestService) systemctl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	switch r.URL.Path {
	case "/show":
		loadState := os.Getenv("NODESUB_TEST_SYSTEMCTL_LOAD_STATE")
		if loadState == "" {
			loadState = "loaded"
		}
		activeState := os.Getenv("NODESUB_TEST_SYSTEMCTL_ACTIVE_STATE")
		if activeState == "" {
			activeState = "inactive"
			if s.process != nil {
				activeState = "active"
			}
		}
		fmt.Fprintf(w, "LoadState=%s\nActiveState=%s\n", loadState, activeState)
	case "/start":
		err = s.startProcess()
	case "/stop":
		err = s.stopProcess()
	default:
		http.NotFound(w, r)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *managementTestService) startProcess() error {
	if s.process != nil {
		return nil
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestManagementProcess$", "--",
		"serve", "-config", s.config, "-settings", s.settings, "-listen", s.address)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	s.process, s.exited = cmd, exited
	client := &http.Client{Timeout: 500 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	defer client.CloseIdleConnections()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-exited:
			s.process, s.exited = nil, nil
			return fmt.Errorf("serve exited before accepting requests: %v", err)
		case <-ctx.Done():
			return fmt.Errorf("serve startup timed out: %v", s.stopProcess())
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+s.address+"/login", nil)
			if err != nil {
				return err
			}
			if response, err := client.Do(req); err == nil {
				response.Body.Close()
				if response.StatusCode == http.StatusOK {
					return nil
				}
			}
		}
	}
}

func (s *managementTestService) stopProcess() error {
	if s.process == nil {
		return nil
	}
	process, exited := s.process.Process, s.exited
	s.process, s.exited = nil, nil
	if err := process.Signal(syscall.SIGTERM); err != nil {
		<-exited
		return err
	}
	select {
	case err := <-exited:
		return err
	case <-time.After(8 * time.Second):
		_ = process.Kill()
		<-exited
		return fmt.Errorf("serve shutdown timed out")
	}
}

func (s *managementTestService) start(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.startProcess(); err != nil {
		t.Fatal(err)
	}
}

func (s *managementTestService) pid(t *testing.T) int {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.process == nil {
		t.Fatal("no running serve process")
	}
	return s.process.Process.Pid
}

func (s *managementTestService) assertStopped(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.process != nil {
		t.Fatal("serve process was not stopped")
	}
}

func (s *managementTestService) credentials(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(s.settings + ".admin.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (s *managementTestService) assertCalls(t *testing.T, want ...string) {
	t.Helper()
	data, err := os.ReadFile(s.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if calls := strings.Fields(string(data)); !slices.Equal(calls, want) {
		t.Fatalf("systemctl calls = %v, want %v", calls, want)
	}
}

func (s *managementTestService) login(t *testing.T, password string, status int) *http.Cookie {
	t.Helper()
	form := url.Values{"username": {"admin"}, "password": {password}}.Encode()
	response := s.request(t, http.MethodPost, "/login", form, nil, status)
	if status != http.StatusSeeOther {
		return nil
	}
	for _, cookie := range response.Cookies() {
		if cookie.Name == adminSessionCookieName && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatal("successful administrator login returned no session cookie")
	return nil
}

func (s *managementTestService) request(t *testing.T, method, path, form string, cookie *http.Cookie, status int) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, "http://"+s.address+path, strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("service HTTP request failed: %T", err)
	}
	response.Body.Close()
	if response.StatusCode != status {
		t.Fatalf("service returned %d, want %d", response.StatusCode, status)
	}
	return response
}

func TestManagementProcess(t *testing.T) {
	sep := slices.Index(os.Args, "--")
	if sep == -1 {
		return
	}
	if path := os.Getenv("NODESUB_TEST_MANAGEMENT_SETTINGS"); path != "" {
		managementSettingsPath = path
	}
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[sep+1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

type terminalStep struct {
	prompt string
	input  string
}

func managementTerminal(t *testing.T, settings string, steps []terminalStep) string {
	t.Helper()
	return managementTerminalProcess(t, settings, steps, "")
}

func managementTerminalProcess(t *testing.T, settings string, steps []terminalStep, interruptAt string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	args := []string{"-test.run=^TestManagementProcess$", "--", "-manage"}
	if settings != "" {
		args = append(args, "-settings", settings)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	terminal, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	defer func() {
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	}()
	var transcript strings.Builder
	reader := bufio.NewReader(io.TeeReader(terminal, &transcript))
	for _, step := range steps {
		var seen strings.Builder
		for !strings.Contains(seen.String(), step.prompt) {
			b, err := reader.ReadByte()
			if err != nil {
				if strings.Contains(seen.String(), "请先停止服务并结束其他重置后重试。") {
					t.Fatalf("terminal did not display %q: reset was blocked by the administrator file lock", step.prompt)
				}
				t.Fatalf("terminal did not display %q: %v", step.prompt, err)
			}
			seen.WriteByte(b)
			if strings.HasSuffix(seen.String(), "请选择 [") && !strings.Contains(seen.String(), step.prompt) {
				if strings.Contains(seen.String(), "请先停止服务并结束其他重置后重试。") {
					t.Fatalf("terminal returned to the menu before %q: reset was blocked by the administrator file lock", step.prompt)
				}
				t.Fatalf("terminal returned to the menu before %q", step.prompt)
			}
		}
		if step.prompt == interruptAt {
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := io.WriteString(terminal, step.input); err != nil {
			t.Fatal(err)
		}
	}
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		_, _ = io.Copy(io.Discard, reader)
	}()
	err = cmd.Wait()
	_ = terminal.Close()
	<-drainDone
	if interruptAt != "" {
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
			t.Fatalf("unexpected exit after SIGTERM: %v", err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	return transcript.String()
}
