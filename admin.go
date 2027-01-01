package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed web/admin.html web/admin.css web/admin.js web/login.html web/login.css web/login.js web/favicon.svg web/favicon.ico
var adminFiles embed.FS

var (
	adminTemplate = template.Must(template.ParseFS(adminFiles, "web/admin.html"))
	loginTemplate = template.Must(template.ParseFS(adminFiles, "web/login.html"))
)

const (
	adminSessionCookieName = "nodesub_admin_session"
	adminSessionTTL        = 24 * time.Hour
	loginPath              = "/login"
)

type adminView struct {
	Page               string
	Profile            string
	Profiles           []adminProfile
	Nodes              []adminNode
	NodeCount          int
	NodeFolders        []adminNodeFolder
	FolderOptions      []string
	FolderUpdated      bool
	TestURLUpdated     bool
	SortMode           string
	SortLabel          string
	SortActive         bool
	SortUpdated        bool
	SortNodes          []adminNode
	Groups             []adminNodeGroup
	GroupFilter        string
	GroupUpdated       bool
	UnavailableSources int
	Subscriptions      []adminSubscription
	NodeImport         nodeImportView
	INIURL             string
	DefaultINIURL      string
	Saved              bool
	NodeUpdated        bool
	Deleted            bool
	Error              string
	Restored           bool
	RestoreError       string
	CredentialUsername string
	CredentialError    string

	SubscriptionEnabled bool
	SubscriptionRemoved bool
	SubscriptionError   string
	ProgramVersion      string
	ProgramUpdate       string
	ProgramUpdateError  string
}

type adminProfile struct {
	Name         string
	Subscription string
	Groups       []adminNodeGroup
}

type nodeImportView struct {
	Links, GroupID, NewGroup string
	Mode, Data               string
	Subscription             *nodeSubscription
	Skipped                  int
	Preview                  []adminNode
}

type adminNode struct {
	Name, Protocol, Address, DeleteToken, DetailsURL             string
	LinkURL                                                      string
	GroupID, GroupName                                           string
	AutoFolder, FolderOverride, FolderValue                      string
	SurgeTestURL, DefaultSurgeTestURL, DefaultSurgeTestURLSource string
	HasFolderOverride                                            bool
	CanGroup                                                     bool
	FolderID                                                     int
	key                                                          string
}

type adminNodeFolder struct {
	Name, GroupName string
	Rows            []adminNode
}

type loginView struct {
	Username           string
	Error              string
	LoggedOut          bool
	CredentialsUpdated bool
}

func (a *app) registerAdmin(mux *http.ServeMux) {
	if a.admin.Load() == nil {
		return
	}
	protect := http.NewCrossOriginProtection()
	mux.HandleFunc("GET /{$}", a.withAdminHeaders(a.showAdminEntry))
	mux.HandleFunc("GET "+loginPath, a.withAdminHeaders(a.showLogin))
	mux.HandleFunc("GET "+loginPath+"/{$}", a.withAdminHeaders(func(w http.ResponseWriter, r *http.Request) {
		target := *r.URL
		target.Path, target.RawPath = loginPath, ""
		http.Redirect(w, r, target.RequestURI(), http.StatusPermanentRedirect)
	}))
	mux.HandleFunc("POST "+loginPath, a.withAdminHeaders(protect.Handler(http.HandlerFunc(a.submitLogin)).ServeHTTP))
	mux.HandleFunc("GET /assets/{name}", a.withAdminHeaders(func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		switch name {
		case "login.css", "login.js", "favicon.svg":
		case "admin.css", "admin.js":
			if !a.isAdminAuthenticated(r) {
				http.NotFound(w, r)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		if name == "favicon.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
		}
		http.ServeFileFS(w, r, adminFiles, "web/"+name)
	}))
	mux.HandleFunc("GET /favicon.ico", a.withAdminHeaders(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/x-icon")
		http.ServeFileFS(w, r, adminFiles, "web/favicon.ico")
	}))
	mux.HandleFunc("GET /settings", a.requireAdmin(a.showAdminSettings))
	mux.HandleFunc("POST /settings", a.requireAdmin(protect.Handler(http.HandlerFunc(a.updateSettings)).ServeHTTP))
	mux.HandleFunc("GET /settings/update", a.requireAdmin(a.showProgramUpdate))
	mux.HandleFunc("POST /settings/update", a.requireAdmin(protect.Handler(http.HandlerFunc(a.requestProgramUpdate)).ServeHTTP))
	mux.HandleFunc("POST /settings/subscription", a.requireAdmin(protect.Handler(http.HandlerFunc(a.updateSubscription)).ServeHTTP))
	mux.HandleFunc("POST /settings/credentials", a.withAdminHeaders(protect.Handler(http.HandlerFunc(a.updateAdminCredentials)).ServeHTTP))
	nodeImport := a.requireAdmin(protect.Handler(http.HandlerFunc(a.importNodes)).ServeHTTP)
	mux.HandleFunc("GET /nodes/new", a.requireAdmin(a.showNodeImport))
	mux.HandleFunc("GET /nodes/details/{profile}/{source}/{key}", a.requireAdmin(a.showNodeDetails))
	mux.HandleFunc("GET /nodes/link/{profile}/{source}/{key}", a.requireAdmin(a.showNodeLink))
	mux.HandleFunc("POST /nodes/details/{profile}/{source}/{key}", a.requireAdmin(protect.Handler(http.HandlerFunc(a.editNodeDetails)).ServeHTTP))
	mux.HandleFunc("POST /nodes/preview", nodeImport)
	mux.HandleFunc("POST /nodes", nodeImport)
	mux.HandleFunc("POST /nodes/subscriptions/remove", a.requireAdmin(protect.Handler(http.HandlerFunc(a.removeSubscription)).ServeHTTP))
	mux.HandleFunc("POST /nodes/delete", a.requireAdmin(protect.Handler(http.HandlerFunc(a.deleteNode)).ServeHTTP))
	mux.HandleFunc("GET /nodes/groups", a.requireAdmin(a.showNodeGroups))
	mux.HandleFunc("POST /nodes/groups", a.requireAdmin(protect.Handler(http.HandlerFunc(a.editNodeGroups)).ServeHTTP))
	mux.HandleFunc("POST /nodes/group", a.requireAdmin(protect.Handler(http.HandlerFunc(a.assignNodeGroup)).ServeHTTP))
	mux.HandleFunc("POST /nodes/folder", a.requireAdmin(protect.Handler(http.HandlerFunc(a.assignNodeFolder)).ServeHTTP))
	mux.HandleFunc("POST /nodes/surge-test-url", a.requireAdmin(protect.Handler(http.HandlerFunc(a.updateNodeSurgeTestURL)).ServeHTTP))
	mux.HandleFunc("POST /nodes/sort", a.requireAdmin(protect.Handler(http.HandlerFunc(a.updateNodeSort)).ServeHTTP))
	mux.HandleFunc("POST /logout", a.requireAdmin(protect.Handler(http.HandlerFunc(a.logoutAdmin)).ServeHTTP))
	mux.HandleFunc("GET /export", a.requireAdmin(a.exportData))
	mux.HandleFunc("POST /restore", a.requireAdmin(protect.Handler(http.HandlerFunc(a.restoreData)).ServeHTTP))
	mux.HandleFunc("GET /download/{profile}/{target}", a.requireAdmin(a.downloadConfig))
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
	return a.admin.Load().authenticated(r)
}

func (a *administrator) authenticated(r *http.Request) bool {
	if a.validSession(r) {
		return true
	}
	user, password, ok := r.BasicAuth()
	return ok && user == a.Username && a.matchesPassword(password)
}

func (a *administrator) issueSession(now time.Time) (string, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	payload := strconv.FormatInt(now.Add(adminSessionTTL).Unix(), 16) + "." + hex.EncodeToString(nonce)
	mac := hmac.New(sha256.New, a.SessionKey)
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil)), nil
}

func (a *administrator) validSession(r *http.Request) bool {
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
	mac := hmac.New(sha256.New, a.SessionKey)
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

func (a *app) showAdminEntry(w http.ResponseWriter, r *http.Request) {
	if !a.isAdminAuthenticated(r) {
		http.Redirect(w, r, loginPath, http.StatusSeeOther)
		return
	}
	a.showAdmin(w, r)
}

func (a *app) showLogin(w http.ResponseWriter, r *http.Request) {
	credentials := a.admin.Load()
	if credentials.authenticated(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	query := r.URL.Query()
	view := loginView{LoggedOut: query.Get("logged_out") == "1", CredentialsUpdated: query.Get("credentials_updated") == "1"}
	if credentials.Username == defaultAdminUsername {
		view.Username = defaultAdminUsername
	}
	a.renderLogin(w, http.StatusOK, view)
}

func (a *app) submitLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["username"]) != 1 || len(r.PostForm["password"]) != 1 {
		http.Error(w, "invalid login form", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.PostForm.Get("username"))
	password := r.PostForm.Get("password")
	credentials := a.admin.Load()
	if username != credentials.Username || !credentials.matchesPassword(password) {
		a.renderLogin(w, http.StatusUnauthorized, loginView{
			Username: username,
			Error:    "用户名或密码不正确，请核对后重试。",
		})
		return
	}
	token, err := credentials.issueSession(time.Now())
	if err != nil {
		slog.Error("issue administrator session", "error", err)
		http.Error(w, "unable to create login session", http.StatusInternalServerError)
		return
	}
	setAdminSessionCookie(w, r, token, int(adminSessionTTL.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *app) logoutAdmin(w http.ResponseWriter, r *http.Request) {
	setAdminSessionCookie(w, r, "", -1)
	http.Redirect(w, r, loginPath+"?logged_out=1", http.StatusSeeOther)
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
	query := r.URL.Query()
	a.renderNodeList(w, r, http.StatusOK, adminView{
		Profile: query.Get("profile"), GroupFilter: query.Get("group"), GroupUpdated: query.Get("group_updated") == "1",
		Saved: query.Get("nodes_saved") == "1", Deleted: query.Get("node_deleted") == "1",
		NodeUpdated: query.Get("node_updated") == "1", FolderUpdated: query.Get("folder_updated") == "1",
		TestURLUpdated: query.Get("test_url_updated") == "1", SortUpdated: query.Get("sort_updated") == "1",
		SubscriptionRemoved: query.Get("subscription_removed") == "1",
	})
}

func (a *app) renderNodeList(w http.ResponseWriter, r *http.Request, status int, view adminView) {
	view.Page = "home"
	state, err := a.readState()
	if view.Profile == "" {
		view.Profile = state.names()[0]
	}
	p, ok := state.profiles[view.Profile]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("read administrator settings", "error", err)
		if view.Error == "" {
			view.Error = "无法读取保存的节点。请检查服务日志。"
		}
		a.renderAdmin(w, r, state, http.StatusInternalServerError, view)
		return
	}
	value := state.config.Settings
	groups := value.NodeGroups[view.Profile]
	sortConfig := value.NodeSort[view.Profile]
	view.SortMode = sortConfig.normalizedMode()
	view.SortLabel = sortConfig.label()
	view.SortActive = sortConfig.active()
	view.Groups = groups.ordered()
	if !groups.has(view.GroupFilter) {
		view.GroupFilter = ""
	}
	remoteCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	deleted := value.DeletedNodes[view.Profile]
	folderOverrides := value.NodeFolders[view.Profile]
	surgeTestURLs := value.NodeSurgeTestURLs[view.Profile]
	var allRows []adminNode
	for i, source := range value.withImportedSources(view.Profile, p.Sources) {
		ctx := r.Context()
		if source.URL != "" || strings.Contains(source.File, "://") {
			ctx = remoteCtx
		}
		nodes, _, err := a.loadSourceNodes(ctx, source, i)
		if source.subscriptionKey != "" {
			u, _ := url.Parse(source.URL)
			view.Subscriptions = append(view.Subscriptions, adminSubscription{
				ID: source.subscriptionKey, Name: source.Name, Host: u.Host, Count: len(nodes), Unavailable: err != nil,
				Group: firstNonempty(groups.Names[groups.groupFor(source.subscriptionKey)], defaultNodeGroup),
			})
		}
		if err != nil {
			view.UnavailableSources++
			continue
		}
		for _, n := range nodes {
			key, err := nodeStateKey(source, n)
			if err != nil {
				slog.Error("identify node for administrator", "source", i+1, "error", err)
				view.UnavailableSources++
				break
			}
			if _, removed := deleted[key]; removed && !source.manual {
				continue
			}
			view.NodeCount++
			groupID := groups.groupFor(key)
			n, err = value.NodeEdits[view.Profile][key].apply(n)
			if err != nil {
				slog.Error("read edited node for administrator", "source", i+1, "error", err)
				view.UnavailableSources++
				break
			}
			row := adminNodeFrom(n)
			row.key = key
			row.DetailsURL = fmt.Sprintf("/nodes/details/%s/%d/%s", view.Profile, i, key)
			row.LinkURL = fmt.Sprintf("/nodes/link/%s/%d/%s", view.Profile, i, key)
			row.DeleteToken = a.nodeDeletionToken(view.Profile, key, row.Name)
			row.GroupID, row.GroupName, row.CanGroup = groupID, firstNonempty(groups.Names[groupID], defaultNodeGroup), len(view.Groups) > 0
			row.AutoFolder = autoNodeFolder(row.Name)
			row.FolderOverride, row.HasFolderOverride = folderOverrides[key]
			if row.HasFolderOverride {
				n.folderOverride = &row.FolderOverride
			}
			row.DefaultSurgeTestURL, row.DefaultSurgeTestURLSource = defaultSurgeTestURL(n)
			row.SurgeTestURL = surgeTestURLs[key]
			switch {
			case !row.HasFolderOverride:
				row.FolderValue = "auto"
			case row.FolderOverride == "":
				row.FolderValue = "none"
			default:
				row.FolderValue = "folder:" + row.FolderOverride
			}
			allRows = append(allRows, row)
		}
	}
	if sortConfig.active() {
		sortItems(allRows, sortConfig, func(row adminNode) nodeSortKey {
			return nodeSortKey{
				Key:       row.key,
				Name:      row.Name,
				Protocol:  row.Protocol,
				GroupID:   row.GroupID,
				GroupName: row.GroupName,
			}
		})
	}
	view.SortNodes = allRows
	view.FolderOptions = availableNodeFolders(allRows, folderOverrides)
	for _, row := range allRows {
		if view.GroupFilter == "" || row.GroupID == view.GroupFilter {
			view.Nodes = append(view.Nodes, row)
		}
	}
	view.NodeFolders = foldNodeRows(view.Nodes)
	a.renderAdmin(w, r, state, status, view)
}

func (a *app) loadAdminNode(w http.ResponseWriter, r *http.Request) (settings, node, bool) {
	profile, key := r.PathValue("profile"), r.PathValue("key")
	state, err := a.readState()
	p, ok := state.profiles[profile]
	index, indexErr := strconv.Atoi(r.PathValue("source"))
	if !ok || indexErr != nil || index < 0 {
		http.NotFound(w, r)
		return settings{}, node{}, false
	}
	if err != nil {
		slog.Error("read settings for node details", "error", err)
		http.Error(w, "无法读取节点设置。", http.StatusInternalServerError)
		return settings{}, node{}, false
	}
	value := state.config.Settings
	sources := value.withImportedSources(profile, p.Sources)
	_, removed := value.DeletedNodes[profile][key]
	if index >= len(sources) || (removed && !sources[index].manual) {
		http.NotFound(w, r)
		return settings{}, node{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	source := sources[index]
	nodes, _, err := a.loadSourceNodes(ctx, source, index)
	if err != nil {
		http.Error(w, "无法读取节点来源。", http.StatusBadGateway)
		return settings{}, node{}, false
	}
	for _, n := range nodes {
		nodeKey, err := nodeStateKey(source, n)
		if err != nil {
			slog.Error("identify node for administrator", "source", index+1, "error", err)
			http.Error(w, "无法识别节点。", http.StatusInternalServerError)
			return settings{}, node{}, false
		}
		if nodeKey == key {
			return value, n, true
		}
	}
	http.NotFound(w, r)
	return settings{}, node{}, false
}

func (a *app) showAdminSettings(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	a.renderSettings(w, r, http.StatusOK, adminView{Saved: query.Get("saved") == "1", Restored: query.Get("restored") == "1"})
}

func (a *app) renderSettings(w http.ResponseWriter, r *http.Request, status int, view adminView) {
	view.Page = "settings"
	view.ProgramVersion = version
	view.ProgramUpdate = a.programUpdateStatus()
	if view.CredentialUsername == "" {
		view.CredentialUsername = a.admin.Load().Username
	}
	state, err := a.readState()
	if err != nil {
		slog.Error("read administrator settings", "error", err)
		if view.Error == "" {
			view.Error = "无法读取保存的设置。请检查服务日志。"
		}
		status = http.StatusInternalServerError
	} else {
		view.SubscriptionEnabled = state.config.Settings.SubscriptionEnabled
		if view.Error == "" {
			view.INIURL = state.config.Settings.INIURL
		}
	}
	a.renderAdmin(w, r, state, status, view)
}

func (a *app) updateSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["ini_url"]) != 1 {
		http.Error(w, "invalid settings form", http.StatusBadRequest)
		return
	}
	value := settings{INIURL: strings.TrimSpace(r.PostForm.Get("ini_url"))}
	if err := value.validate(); err != nil {
		a.renderSettings(w, r, http.StatusBadRequest, adminView{INIURL: value.INIURL, Error: "请输入完整的 HTTP 或 HTTPS 直链，或留空。"})
		return
	}
	if err := a.changeSettings("", func(saved *settings) bool {
		saved.INIURL = value.INIURL
		return true
	}); err != nil {
		slog.Error("save administrator settings", "error", err)
		a.renderSettings(w, r, http.StatusInternalServerError, adminView{INIURL: value.INIURL, Error: "未能保存设置。请检查服务的状态目录权限。"})
		return
	}
	http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
}

func (a *app) updateSubscription(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["enabled"]) != 1 {
		http.Error(w, "invalid subscription settings form", http.StatusBadRequest)
		return
	}
	value := r.PostForm.Get("enabled")
	if value != "0" && value != "1" {
		http.Error(w, "invalid subscription setting", http.StatusBadRequest)
		return
	}
	enabled := value == "1"
	if err := a.changeSettings("", func(saved *settings) bool {
		if saved.SubscriptionEnabled == enabled {
			return false
		}
		saved.SubscriptionEnabled = enabled
		return true
	}); err != nil {
		slog.Error("save subscription settings", "error", err)
		a.renderSettings(w, r, http.StatusInternalServerError, adminView{SubscriptionError: "未能保存内置订阅设置。请检查服务的状态目录权限。"})
		return
	}
	http.Redirect(w, r, "/settings#subscriptions", http.StatusSeeOther)
}

func (a *app) showNodeImport(w http.ResponseWriter, r *http.Request) {
	state, err := a.readState()
	if err != nil {
		http.Error(w, "unable to read node settings", http.StatusInternalServerError)
		return
	}
	mode := r.URL.Query().Get("mode")
	if mode != "" && mode != "subscription" && mode != "surge" {
		http.Error(w, "无法识别导入方式。", http.StatusBadRequest)
		return
	}
	a.renderAdmin(w, r, state, http.StatusOK, adminView{Page: "import", Profile: r.URL.Query().Get("profile"), NodeImport: nodeImportView{Mode: mode}})
}

func (a *app) importNodes(w http.ResponseWriter, r *http.Request) {
	state, err := a.readState()
	if err != nil {
		http.Error(w, "unable to read node settings", http.StatusInternalServerError)
		return
	}
	if err := parseImportForm(w, r); err != nil {
		a.renderAdmin(w, r, state, http.StatusBadRequest, adminView{Page: "import", Error: err.Error()})
		return
	}
	view := adminView{Page: "import", Profile: r.PostForm.Get("profile"), NodeImport: nodeImportView{
		Mode:  r.PostForm.Get("mode"),
		Links: r.PostForm.Get("links"), GroupID: firstNonempty(r.PostForm.Get("group"), defaultNodeGroup), NewGroup: strings.TrimSpace(r.PostForm.Get("new_group")),
	}}
	if view.Profile == "" && len(state.profiles) == 1 {
		view.Profile = state.names()[0]
	}
	form := &view.NodeImport
	if _, ok := state.profiles[view.Profile]; !ok {
		view.Error = "请选择要加入节点的订阅方案。"
		a.renderAdmin(w, r, state, http.StatusBadRequest, view)
		return
	}
	preview := r.URL.Path == "/nodes/preview"
	edit := preview && r.PostForm.Get("edit") == "1"
	names := r.PostForm["node_name"]
	if edit && len(names) == 0 && form.Mode == "" {
		a.renderAdmin(w, r, state, http.StatusOK, view)
		return
	}
	links, err := a.prepareNodeImport(r, &view, state)
	if err != nil {
		view.Error = err.Error()
		status := http.StatusBadRequest
		if errors.Is(err, errSubscriptionUnavailable) {
			status = http.StatusBadGateway
		} else if errors.Is(err, errDuplicateSubscription) {
			status = http.StatusConflict
		}
		a.renderAdmin(w, r, state, status, view)
		return
	}
	if len(names) > 0 {
		if err := applyNodeImportNames(links, form.Preview, names); err != nil {
			view.Error = err.Error()
			a.renderAdmin(w, r, state, http.StatusBadRequest, view)
			return
		}
	}
	if preview {
		if edit {
			if form.Mode == "proxy" {
				form.Links = surgeImportText(links)
			} else {
				form.Links = strings.Join(links, "\n")
			}
			form.Preview = nil
		}
		a.renderAdmin(w, r, state, http.StatusOK, view)
		return
	}
	var saveProblem error
	if err := a.changeSettings(view.Profile, func(saved *settings) bool {
		if form.Subscription != nil {
			state.config.Settings = *saved
			if saveProblem = state.checkSubscription(view.Profile, *form.Subscription); saveProblem != nil {
				return false
			}
			saveProblem = saved.addSubscription(view.Profile, *form.Subscription, form.GroupID, form.NewGroup)
			return saveProblem == nil
		}
		existing := saved.ImportedNodes[view.Profile]
		seen := make(map[string]bool, len(existing)+len(links))
		for _, link := range existing {
			seen[link] = true
		}
		added := slices.DeleteFunc(links, func(link string) bool {
			alreadyAdded := seen[link]
			seen[link] = true
			return alreadyAdded
		})
		if len(added) == 0 {
			return false
		}
		groups := saved.NodeGroups[view.Profile]
		id, destinationErr := groups.importDestination(form.GroupID, form.NewGroup)
		if destinationErr != nil {
			saveProblem = destinationErr
			return false
		}
		for _, link := range added {
			key := importedNodeKey(link)
			delete(saved.DeletedNodes[view.Profile], key)
			groups.assign(key, id)
		}
		saved.saveNodeGroups(view.Profile, groups)
		if saved.ImportedNodes == nil {
			saved.ImportedNodes = make(map[string][]string)
		}
		saved.ImportedNodes[view.Profile] = append(slices.Clip(existing), added...)
		return true
	}); err != nil {
		if errors.Is(err, errProfileChanged) {
			http.Error(w, "the subscription profile changed; reopen the node form", http.StatusConflict)
			return
		}
		slog.Error("save imported nodes", "error", err)
		view.Error = "未能保存节点。请检查服务的状态目录权限。"
		a.renderAdmin(w, r, state, http.StatusInternalServerError, view)
		return
	}
	if saveProblem != nil {
		view.Error = saveProblem.Error()
		a.renderAdmin(w, r, state, nodeGroupErrorStatus(saveProblem), view)
		return
	}
	location := "/?nodes_saved=1"
	if len(state.profiles) > 1 {
		location += "&profile=" + view.Profile
	}
	http.Redirect(w, r, location+"#nodes", http.StatusSeeOther)
}

func (a *app) nodeDeletionToken(profile, key, name string) string {
	payload := profile + "." + key + "." + base64.RawURLEncoding.EncodeToString([]byte(name))
	return payload + "." + base64.RawURLEncoding.EncodeToString(a.signNodeDeletion(payload))
}

func (a *app) signNodeDeletion(payload string) []byte {
	mac := hmac.New(sha256.New, a.admin.Load().SessionKey)
	mac.Write([]byte("nodesub-delete-v1\x00" + payload))
	return mac.Sum(nil)
}

func (a *app) verifyNodeToken(token string) (profile, key, name string, ok bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 4 {
		return "", "", "", false
	}
	decodedName, nameErr := base64.RawURLEncoding.DecodeString(parts[2])
	signature, signatureErr := base64.RawURLEncoding.DecodeString(parts[3])
	if nameErr != nil || signatureErr != nil || !hmac.Equal(signature, a.signNodeDeletion(strings.Join(parts[:3], "."))) {
		return "", "", "", false
	}
	return parts[0], parts[1], string(decodedName), true
}

func (a *app) deleteNode(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["node_token"]) != 1 || len(r.PostForm["confirm"]) != 1 || r.PostForm.Get("confirm") != "1" {
		http.Error(w, "invalid node deletion form", http.StatusBadRequest)
		return
	}
	profile, key, name, ok := a.verifyNodeToken(r.PostForm.Get("node_token"))
	if !ok {
		http.Error(w, "invalid node deletion token", http.StatusBadRequest)
		return
	}
	state, err := a.readState()
	if err != nil {
		slog.Error("read settings for node deletion", "error", err)
		http.Error(w, "unable to read node settings", http.StatusInternalServerError)
		return
	}
	if _, ok := state.profiles[profile]; !ok {
		http.Error(w, "invalid node deletion token", http.StatusBadRequest)
		return
	}
	if err := a.changeSettings(profile, func(saved *settings) bool {
		if _, removed := saved.DeletedNodes[profile][key]; removed {
			return false
		}
		if strings.HasPrefix(key, "import-") {
			links, ok := saved.ImportedNodes[profile]
			if !ok {
				return false
			}
			remaining := slices.DeleteFunc(links, func(link string) bool {
				return importedNodeKey(link) == key
			})
			if len(remaining) == len(links) {
				return false
			}
			saved.ImportedNodes[profile] = remaining
		}
		if saved.DeletedNodes == nil {
			saved.DeletedNodes = make(map[string]map[string]string)
		}
		if saved.DeletedNodes[profile] == nil {
			saved.DeletedNodes[profile] = make(map[string]string)
		}
		saved.DeletedNodes[profile][key] = cleanNodeName(name)
		delete(saved.NodeGroups[profile].Assignments, key)
		delete(saved.NodeEdits[profile], key)
		if len(saved.NodeEdits[profile]) == 0 {
			delete(saved.NodeEdits, profile)
		}
		saved.setNodeFolder(profile, key, false, "")
		saved.setNodeSurgeTestURL(profile, key, "")
		saved.removeNodeFromSort(profile, key)
		return true
	}); err != nil {
		if errors.Is(err, errProfileChanged) {
			http.Error(w, "the subscription profile changed; reopen the node list", http.StatusConflict)
			return
		}
		slog.Error("delete administrator node", "error", err)
		a.renderNodeList(w, r, http.StatusInternalServerError, adminView{Profile: profile, Error: "未能删除节点。请检查服务的状态目录权限。"})
		return
	}
	location := "/?node_deleted=1"
	if len(state.profiles) > 1 {
		location += "&profile=" + profile
	}
	http.Redirect(w, r, location+"#nodes", http.StatusSeeOther)
}

func parseNodeImport(input string) ([]string, []adminNode, error) {
	var links []string
	var nodes []adminNode
	seen := make(map[string]bool)
	for i, line := range strings.Split(strings.TrimPrefix(input, "\ufeff"), "\n") {
		link := strings.TrimSpace(line)
		if link == "" || seen[link] {
			continue
		}
		n, err := parseLink(link)
		if err != nil {
			return nil, nil, fmt.Errorf("第 %d 行无法解析，请检查节点分享链接及协议", i+1)
		}
		seen[link] = true
		links = append(links, link)
		nodes = append(nodes, adminNodeFrom(n))
	}
	if len(links) == 0 {
		return nil, nil, fmt.Errorf("请至少输入一条节点分享链接")
	}
	return links, nodes, nil
}

func applyNodeImportNames(links []string, nodes []adminNode, names []string) error {
	if len(names) != len(nodes) {
		return errors.New("节点名称数量与解析结果不一致，请重新确认预览")
	}
	var nameError error
	var renamed map[string]string
	for i, value := range names {
		name := strings.TrimSpace(value)
		if name == "" || value == nodes[i].Name || name == nodes[i].Name {
			continue
		}
		original := nodes[i].Name
		nodes[i].Name = name
		if !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
			if nameError == nil {
				nameError = fmt.Errorf("第 %d 个节点的名称包含无效字符", i+1)
			}
			continue
		}
		if strings.HasPrefix(links[i], surgeProxyHeader) {
			if !validPolicyName(name) {
				return fmt.Errorf("第 %d 个节点名称不符合 Surge 格式，请检查标点符号", i+1)
			}
			if renamed == nil {
				renamed = make(map[string]string)
			}
			renamed[original] = name
			continue
		}
		link, err := renameNodeLink(links[i], name)
		if err != nil {
			if nameError == nil {
				nameError = fmt.Errorf("无法修改第 %d 个节点的名称，请检查分享链接", i+1)
			}
			continue
		}
		links[i] = link
	}
	if nameError != nil || len(renamed) == 0 {
		return nameError
	}
	for i, entry := range links {
		_, fields, _ := strings.Cut(entry, " = ")
		proxy, err := rewriteSurgeProxyChain(fields, renamed)
		if err != nil {
			return fmt.Errorf("无法更新第 %d 个节点的前置代理，请检查配置", i+1)
		}
		links[i] = surgeProxyHeader + nodes[i].Name + " = " + proxy
	}
	return nil
}

func adminNodeFrom(n node) adminNode {
	return adminNode{
		Name: n.name(), Protocol: n.kind(), Address: net.JoinHostPort(stringValue(n.values["server"]), stringValue(n.values["port"])),
	}
}

func (a *app) renderAdmin(w http.ResponseWriter, r *http.Request, state appState, status int, view adminView) {
	view.DefaultINIURL = defaultINIURL
	names := state.names()
	if view.Page == "import" {
		if view.NodeImport.Mode == "proxy" && len(view.NodeImport.Preview) == 0 {
			view.NodeImport.Mode = ""
		}
		if view.Profile == "" && len(names) == 1 {
			view.Profile = names[0]
		}
		view.Groups = state.config.Settings.NodeGroups[view.Profile].ordered()
		view.NodeImport.GroupID = firstNonempty(view.NodeImport.GroupID, defaultNodeGroup)
	}
	canSwitchImportProfile := view.Page == "import" && len(names) > 1 && len(view.NodeImport.Preview) == 0
	for _, name := range names {
		p := adminProfile{Name: name}
		if view.SubscriptionEnabled {
			p.Subscription = subscriptionURL(r, name, "", state.profiles[name].token())
		}
		if canSwitchImportProfile {
			p.Groups = state.config.Settings.NodeGroups[name].ordered()
		}
		view.Profiles = append(view.Profiles, p)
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

func (a *app) downloadConfig(w http.ResponseWriter, r *http.Request) {
	name, target := r.PathValue("profile"), r.PathValue("target")
	switch target {
	case "index.html", "index.yaml":
		target = "clash"
	case "surge.conf":
		target = "surge"
	}
	target = targetType(target)
	state, err := a.readState()
	if _, ok := state.profiles[name]; !ok || target == "" {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("read settings for download", "error", err)
		http.Error(w, "unable to generate subscription", http.StatusBadGateway)
		return
	}
	var includedGroups map[string]bool
	query := r.URL.Query()
	if query.Has("group") || query.Has("filter_groups") {
		ids := query["group"]
		if len(ids) == 0 {
			http.Error(w, "请至少选择一个分组。", http.StatusBadRequest)
			return
		}
		groups := state.config.Settings.NodeGroups[name]
		includedGroups = make(map[string]bool, len(ids))
		for _, id := range ids {
			if !groups.has(id) {
				http.Error(w, errGroupUnavailable.Error(), http.StatusBadRequest)
				return
			}
			includedGroups[id] = true
		}
	}
	filename := "index.html"
	if target == "surge" {
		filename = time.Now().In(time.FixedZone("Asia/Taipei", 8*60*60)).Format("060102") + ".conf"
	}
	a.writeConfiguration(w, r, state, name, target, filename, "", includedGroups)
}
