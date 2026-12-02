package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const (
	defaultAdminUsername  = "admin"
	adminPasswordRounds   = 600_000
	adminPasswordSaltSize = 16
	adminPasswordRules    = "请输入至少 15 个字符、至多 512 字节的新密码。密码不能全为空白或包含控制字符。"
)

type administrator struct {
	Username     string `json:"username"`
	PasswordSalt []byte `json:"password_salt"`
	PasswordHash []byte `json:"password_hash"`
	SessionKey   []byte `json:"session_key"`
}

func (a *app) administratorPath() string {
	return a.settingsPath + ".admin.json"
}

func lockAdministrator(path string, serving bool) (*os.File, error) {
	flags, mode := os.O_RDWR, syscall.LOCK_EX
	if serving {
		flags, mode = os.O_RDWR|os.O_CREATE, syscall.LOCK_SH
	}
	file, err := os.OpenFile(path+".lock", flags, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), mode|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func readAdministrator(path string) (*administrator, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var saved administrator
	if err := json.Unmarshal(data, &saved); err != nil || !validAdminUsername(saved.Username) ||
		len(saved.PasswordSalt) != adminPasswordSaltSize || len(saved.PasswordHash) != sha256.Size || len(saved.SessionKey) != sha256.Size {
		return nil, errors.New("invalid administrator credentials file")
	}
	return &saved, nil
}

func (a *app) initializeAdministrator(out io.Writer) error {
	path := a.administratorPath()
	credentials, err := readAdministrator(path)
	if err == nil {
		a.admin.Store(credentials)
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read administrator credentials: %w", err)
	}
	password := os.Getenv("NODESUB_ADMIN_TOKEN")
	generated := password == ""
	if generated {
		var token [32]byte
		rand.Read(token[:])
		password = hex.EncodeToString(token[:])
	} else if len(password) < 24 {
		return errors.New("NODESUB_ADMIN_TOKEN must have at least 24 characters")
	}
	credentials = &administrator{Username: defaultAdminUsername}
	credentials.rotateSessionKey()
	if err := credentials.setPassword(password); err != nil {
		return fmt.Errorf("hash administrator password: %w", err)
	}
	if err := writeJSONFile(path, credentials, true, nil); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("save administrator credentials: %w", err)
		}
		credentials, err = readAdministrator(path)
		if err != nil {
			return fmt.Errorf("read administrator credentials: %w", err)
		}
		generated = false
	}
	a.admin.Store(credentials)
	if generated {
		if _, err := fmt.Fprintln(out, "Initial administrator token:", password); err != nil {
			return fmt.Errorf("print initial administrator token: %w", err)
		}
	}
	return nil
}

func validAdminUsername(username string) bool {
	return username != "" && utf8.ValidString(username) && utf8.RuneCountInString(username) <= 64 &&
		!strings.ContainsFunc(username, func(r rune) bool { return r == ':' || unicode.IsSpace(r) || unicode.IsControl(r) })
}

func validAdminPassword(password string) bool {
	return utf8.ValidString(password) && len(password) <= 512 && utf8.RuneCountInString(password) >= 15 &&
		strings.TrimSpace(password) != "" && !strings.ContainsFunc(password, unicode.IsControl)
}

func (a *administrator) rotateSessionKey() {
	a.SessionKey = make([]byte, sha256.Size)
	rand.Read(a.SessionKey)
}

func (a *administrator) setPassword(password string) error {
	a.PasswordSalt = make([]byte, adminPasswordSaltSize)
	rand.Read(a.PasswordSalt)
	hash, err := pbkdf2.Key(sha256.New, password, a.PasswordSalt, adminPasswordRounds, sha256.Size)
	a.PasswordHash = hash
	return err
}

func (a *administrator) matchesPassword(password string) bool {
	if password == "" {
		return false
	}
	hash, err := pbkdf2.Key(sha256.New, password, a.PasswordSalt, adminPasswordRounds, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(a.PasswordHash, hash) == 1
}

func (a *app) updateAdminCredentials(w http.ResponseWriter, r *http.Request) {
	current := a.admin.Load()
	if !current.authenticated(r) {
		http.Error(w, "administrator login required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["username"]) != 1 || len(r.PostForm["current_password"]) != 1 ||
		len(r.PostForm["new_password"]) != 1 || len(r.PostForm["confirm_password"]) != 1 {
		http.Error(w, "invalid administrator credentials form", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.PostForm.Get("username"))
	password := r.PostForm.Get("new_password")
	showError := func(status int, message string) {
		a.renderSettings(w, r, status, adminView{CredentialUsername: username, CredentialError: message})
	}
	if !validAdminUsername(username) {
		username = current.Username
		showError(http.StatusBadRequest, "用户名须为 1 至 64 个字符，且不能包含空白、冒号或控制字符。")
		return
	}
	if password != r.PostForm.Get("confirm_password") {
		showError(http.StatusBadRequest, "两次输入的新密码不一致。")
		return
	}
	if password != "" && !validAdminPassword(password) {
		showError(http.StatusBadRequest, adminPasswordRules)
		return
	}
	if username == current.Username && password == "" {
		showError(http.StatusBadRequest, "请输入新的用户名或密码。")
		return
	}
	if !current.matchesPassword(r.PostForm.Get("current_password")) {
		showError(http.StatusForbidden, "当前密码不正确。")
		return
	}
	updated := *current
	updated.Username = username
	updated.rotateSessionKey()
	if password != "" {
		if err := updated.setPassword(password); err != nil {
			slog.Error("hash administrator password", "error", err)
			showError(http.StatusInternalServerError, "无法保存管理员凭据，请检查服务日志。")
			return
		}
	}
	a.adminMu.Lock()
	if a.admin.Load() != current {
		a.adminMu.Unlock()
		setAdminSessionCookie(w, r, "", -1)
		http.Redirect(w, r, loginPath+"?credentials_updated=1", http.StatusSeeOther)
		return
	}
	err := writeJSONFile(a.administratorPath(), &updated, false, nil)
	if err == nil {
		a.admin.Store(&updated)
	}
	a.adminMu.Unlock()
	if err != nil {
		slog.Error("save administrator credentials", "error", err)
		showError(http.StatusInternalServerError, "无法保存管理员凭据，请检查服务的状态目录权限。")
		return
	}
	setAdminSessionCookie(w, r, "", -1)
	http.Redirect(w, r, loginPath+"?credentials_updated=1", http.StatusSeeOther)
}
