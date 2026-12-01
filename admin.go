package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

//go:embed web/admin.html web/admin.css web/admin.js web/login.html web/login.css web/login.js
var adminFiles embed.FS

var (
	adminTemplate = template.Must(template.ParseFS(adminFiles, "web/admin.html"))
	loginTemplate = template.Must(template.ParseFS(adminFiles, "web/login.html"))
)

const (
	adminSessionCookieName = "nodesub_admin_session"
	adminSessionTTL        = 24 * time.Hour
	adminLoginPath         = "/Happadmin"
)

type adminView struct {
	INIURL   string
	Saved    bool
	Error    string
	Profiles []adminProfile
}

type adminProfile struct {
	Name         string
	Sources      int
	Subscription string
}

type loginView struct {
	Username  string
	Error     string
	LoggedOut bool
}

func (a *app) registerAdmin(mux *http.ServeMux) {
	if len(a.adminToken) < 24 {
		return
	}
	protect := http.NewCrossOriginProtection()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		setAdminHeaders(w)
		if a.isAdminAuthenticated(r) {
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET "+adminLoginPath, a.withAdminHeaders(a.showLogin))
	mux.HandleFunc("POST "+adminLoginPath, a.withAdminHeaders(protect.Handler(http.HandlerFunc(a.submitLogin)).ServeHTTP))
	mux.HandleFunc("GET "+adminLoginPath+"/assets/{name}", a.withAdminHeaders(func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if name != "login.css" && name != "login.js" {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, adminFiles, "web/"+name)
	}))
	mux.HandleFunc("GET /admin", a.requireAdmin(a.showAdmin))
	mux.HandleFunc("POST /admin/settings", a.requireAdmin(protect.Handler(http.HandlerFunc(a.updateSettings)).ServeHTTP))
	mux.HandleFunc("POST /admin/logout", a.requireAdmin(protect.Handler(http.HandlerFunc(a.logoutAdmin)).ServeHTTP))
	mux.HandleFunc("GET /admin/export", a.requireAdmin(a.exportData))
	mux.HandleFunc("GET /admin/download/{profile}/{target}", a.requireAdmin(a.downloadConfig))
	mux.HandleFunc("GET /admin/assets/{name}", a.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if name != "admin.css" && name != "admin.js" {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, adminFiles, "web/"+name)
	}))
}

func setAdminHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
}

func (a *app) withAdminHeaders(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setAdminHeaders(w)
		next(w, r)
	}
}

func (a *app) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setAdminHeaders(w)
		if !a.isAdminAuthenticated(r) {
			http.Error(w, "administrator login required", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (a *app) isAdminAuthenticated(r *http.Request) bool {
	if a.validAdminSession(r) {
		return true
	}
	user, password, ok := r.BasicAuth()
	return ok && user == "admin" && validToken(a.adminToken, password)
}

func (a *app) sessionSecret() []byte {
	sum := sha256.Sum256([]byte("nodesub-admin-session-v1\x00" + a.adminToken))
	return sum[:]
}

func (a *app) issueAdminSession(now time.Time) (string, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	payload := strconv.FormatInt(now.Add(adminSessionTTL).Unix(), 16) + "." + hex.EncodeToString(nonce)
	mac := hmac.New(sha256.New, a.sessionSecret())
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil)), nil
}

func (a *app) validAdminSession(r *http.Request) bool {
	if len(a.adminToken) < 24 {
		return false
	}
	cookie, err := r.Cookie(adminSessionCookieName)
	if err != nil {
		return false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 || len(parts[1]) != 32 {
		return false
	}
	if _, err := hex.DecodeString(parts[1]); err != nil {
		return false
	}
	expires, err := strconv.ParseInt(parts[0], 16, 64)
	if err != nil || time.Now().Unix() >= expires {
		return false
	}
	providedMAC, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, a.sessionSecret())
	mac.Write([]byte(parts[0] + "." + parts[1]))
	return hmac.Equal(mac.Sum(nil), providedMAC)
}

func setAdminSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (a *app) showLogin(w http.ResponseWriter, r *http.Request) {
	if a.isAdminAuthenticated(r) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	a.renderLogin(w, http.StatusOK, loginView{
		Username:  "admin",
		LoggedOut: r.URL.Query().Get("logged_out") == "1",
	})
}

func (a *app) submitLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["username"]) != 1 || len(r.PostForm["password"]) != 1 {
		http.Error(w, "invalid login form", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.PostForm.Get("username"))
	password := r.PostForm.Get("password")
	if username != "admin" || !validToken(a.adminToken, password) {
		a.renderLogin(w, http.StatusUnauthorized, loginView{
			Username: username,
			Error:    "用户名或管理员令牌不正确，请核对后重试。",
		})
		return
	}
	token, err := a.issueAdminSession(time.Now())
	if err != nil {
		slog.Error("issue administrator session", "error", err)
		http.Error(w, "unable to create login session", http.StatusInternalServerError)
		return
	}
	setAdminSessionCookie(w, r, token, int(adminSessionTTL.Seconds()))
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (a *app) logoutAdmin(w http.ResponseWriter, r *http.Request) {
	setAdminSessionCookie(w, r, "", -1)
	http.Redirect(w, r, adminLoginPath+"?logged_out=1", http.StatusSeeOther)
}

func (a *app) renderLogin(w http.ResponseWriter, status int, view loginView) {
	var output bytes.Buffer
	if err := loginTemplate.Execute(&output, view); err != nil {
		slog.Error("render administrator login page", "error", err)
		http.Error(w, "unable to display login page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(output.Bytes())
}

func (a *app) showAdmin(w http.ResponseWriter, r *http.Request) {
	value, err := a.readSettings()
	if err != nil {
		slog.Error("read administrator settings", "error", err)
		a.renderAdmin(w, r, http.StatusInternalServerError, adminView{Error: "无法读取保存的设置。请检查服务日志。"})
		return
	}
	a.renderAdmin(w, r, http.StatusOK, adminView{INIURL: value.INIURL, Saved: r.URL.Query().Get("saved") == "1"})
}

func (a *app) updateSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["ini_url"]) != 1 {
		http.Error(w, "invalid settings form", http.StatusBadRequest)
		return
	}
	value := settings{INIURL: strings.TrimSpace(r.PostForm.Get("ini_url"))}
	if err := value.validate(); err != nil {
		a.renderAdmin(w, r, http.StatusBadRequest, adminView{INIURL: value.INIURL, Error: "请输入完整的 HTTP 或 HTTPS 直链，或留空。"})
		return
	}
	if err := a.saveSettings(value); err != nil {
		slog.Error("save administrator settings", "error", err)
		a.renderAdmin(w, r, http.StatusInternalServerError, adminView{INIURL: value.INIURL, Error: "未能保存设置。请检查服务的状态目录权限。"})
		return
	}
	http.Redirect(w, r, "/admin?saved=1", http.StatusSeeOther)
}

func (a *app) renderAdmin(w http.ResponseWriter, r *http.Request, status int, view adminView) {
	for _, name := range a.names() {
		p := a.profiles[name]
		view.Profiles = append(view.Profiles, adminProfile{
			Name: name, Sources: len(p.Sources), Subscription: subscriptionURL(r, name, "", p.token()),
		})
	}
	var output bytes.Buffer
	if err := adminTemplate.Execute(&output, view); err != nil {
		slog.Error("render administrator page", "error", err)
		http.Error(w, "unable to display settings", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(output.Bytes())
}

func (a *app) exportData(w http.ResponseWriter, r *http.Request) {
	config := a.config
	var err error
	config.Settings, err = a.readSettings()
	if err != nil {
		slog.Error("read current settings for export", "error", err)
		http.Error(w, "unable to export data", http.StatusInternalServerError)
		return
	}
	data, err := yaml.Marshal(config)
	if err != nil {
		slog.Error("export subscription data", "error", err)
		http.Error(w, "unable to export data", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	setAttachment(w, "nodesub-data.yaml")
	w.Write(data)
}

func (a *app) downloadConfig(w http.ResponseWriter, r *http.Request) {
	name, target := r.PathValue("profile"), targetType(r.PathValue("target"))
	if _, ok := a.profiles[name]; !ok || target == "" {
		http.NotFound(w, r)
		return
	}
	extension := ".yaml"
	if target == "surge" {
		extension = ".conf"
	}
	a.writeConfiguration(w, r, name, target, name+"-"+target+extension, "")
}
