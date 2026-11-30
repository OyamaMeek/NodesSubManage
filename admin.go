package main

import (
	"bytes"
	"embed"
	"html/template"
	"log/slog"
	"net/http"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed web/admin.html web/admin.css web/admin.js
var adminFiles embed.FS

var adminTemplate = template.Must(template.ParseFS(adminFiles, "web/admin.html"))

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

func (a *app) registerAdmin(mux *http.ServeMux) {
	if len(a.adminToken) < 24 {
		return
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /admin", a.requireAdmin(a.showAdmin))
	protect := http.NewCrossOriginProtection()
	mux.HandleFunc("POST /admin/settings", a.requireAdmin(protect.Handler(http.HandlerFunc(a.updateSettings)).ServeHTTP))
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

func (a *app) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "private, no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		user, password, ok := r.BasicAuth()
		if !ok || user != "admin" || !validToken(a.adminToken, password) {
			h.Set("WWW-Authenticate", `Basic realm="NodesSubManage", charset="UTF-8"`)
			http.Error(w, "administrator login required", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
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
