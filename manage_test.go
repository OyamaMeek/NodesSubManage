package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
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
	session := assertCredentialLogin(t, server, "admin", adminTestToken, http.StatusSeeOther)
	const username = "本机管理员"
	form := url.Values{"username": {username}, "current_password": {adminTestToken}, "new_password": {""}, "confirm_password": {""}}.Encode()
	if res, _ := requestAdminTest(t, server, "POST", "/settings/credentials", form, session, false); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("renaming administrator returned %d", res.StatusCode)
	}
	session = assertCredentialLogin(t, server, username, adminTestToken, http.StatusSeeOther)
	server.Close()

	const password = " new local admin password "
	credentialPath := settings + ".admin.json"
	before, err := os.ReadFile(credentialPath)
	if err != nil {
		t.Fatal(err)
	}
	transcript := managementTerminal(t, settings, []terminalStep{
		{"请选择", "7\r"},
		{"请选择", "1\r"},
		{"新密码", "too short\r"},
		{"至少 15 个字符", ""},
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

func TestManagementProcess(t *testing.T) {
	sep := slices.Index(os.Args, "--")
	if sep == -1 {
		return
	}
	if err := run(t.Context(), os.Args[sep+1:], os.Stdout); err != nil {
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
				t.Fatalf("terminal did not display %q: %v", step.prompt, err)
			}
			seen.WriteByte(b)
		}
		if _, err := io.WriteString(terminal, step.input); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return transcript.String()
}
