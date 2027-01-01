package main

import (
	"cmp"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const defaultNodeGroup = "default"

var (
	errInvalidGroupName = errors.New("请输入 1 到 64 个字符的分组名称，default 为内置分组。")
	errGroupNameTaken   = errors.New("已有同名分组。")
	errGroupUnavailable = errors.New("分组已失效，请刷新后重试。")
)

type nodeGroups struct {
	Names       map[string]string `json:"names"`
	Assignments map[string]string `json:"assignments,omitempty"`
}

type adminNodeGroup struct {
	ID, Name string
}

func (g nodeGroups) validate() error {
	names := make(map[string]bool, len(g.Names))
	for id, name := range g.Names {
		if !profileID.MatchString(id) || id == defaultNodeGroup || !validNodeGroupName(name) || names[name] {
			return errors.New("分组标识或名称无效，或名称重复")
		}
		names[name] = true
	}
	for key, group := range g.Assignments {
		explicitDefault := group == defaultNodeGroup && subscriptionForNode(key) != ""
		if (!validNodeEditKey(key) && !validSubscriptionKey(key)) || (!explicitDefault && g.Names[group] == "") {
			return errors.New("节点标识或所属分组无效")
		}
	}
	return nil
}

func validNodeGroupName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && !strings.EqualFold(name, defaultNodeGroup) &&
		utf8.ValidString(name) && utf8.RuneCountInString(name) <= 64 && strings.IndexFunc(name, unicode.IsControl) == -1
}

func (g nodeGroups) has(id string) bool {
	return id == defaultNodeGroup || g.Names[id] != ""
}

func (g nodeGroups) groupFor(key string) string {
	return firstNonempty(g.Assignments[key], g.Assignments[subscriptionForNode(key)], defaultNodeGroup)
}

func (g nodeGroups) ordered() []adminNodeGroup {
	groups := make([]adminNodeGroup, 0, len(g.Names))
	for id, name := range g.Names {
		groups = append(groups, adminNodeGroup{ID: id, Name: name})
	}
	slices.SortFunc(groups, func(a, b adminNodeGroup) int { return cmp.Compare(a.Name, b.Name) })
	return groups
}

func (g *nodeGroups) setName(id, name string) error {
	if !validNodeGroupName(name) {
		return errInvalidGroupName
	}
	for otherID, otherName := range g.Names {
		if id != otherID && name == otherName {
			return errGroupNameTaken
		}
	}
	if g.Names == nil {
		g.Names = make(map[string]string)
	}
	g.Names[id] = name
	return nil
}

func (g *nodeGroups) importDestination(id, newName string) (string, error) {
	if newName != "" {
		id := rand.Text()
		return id, g.setName(id, newName)
	}
	if !g.has(id) {
		return "", errGroupUnavailable
	}
	return id, nil
}

func nodeGroupErrorStatus(err error) int {
	if errors.Is(err, errInvalidGroupName) {
		return http.StatusBadRequest
	}
	return http.StatusConflict
}

func (g *nodeGroups) assign(key, id string) {
	if id == firstNonempty(g.Assignments[subscriptionForNode(key)], defaultNodeGroup) {
		delete(g.Assignments, key)
		return
	}
	if g.Assignments == nil {
		g.Assignments = make(map[string]string)
	}
	g.Assignments[key] = id
}

func (s *settings) saveNodeGroups(profile string, groups nodeGroups) {
	if len(groups.Names) == 0 {
		delete(s.NodeGroups, profile)
		return
	}
	if s.NodeGroups == nil {
		s.NodeGroups = make(map[string]nodeGroups)
	}
	s.NodeGroups[profile] = groups
}

func (a *app) showNodeGroups(w http.ResponseWriter, r *http.Request) {
	a.renderNodeGroups(w, r, http.StatusOK, adminView{Profile: r.URL.Query().Get("profile"), Saved: r.URL.Query().Get("saved") == "1"})
}

func (a *app) renderNodeGroups(w http.ResponseWriter, r *http.Request, status int, view adminView) {
	state, err := a.readState()
	if err != nil {
		slog.Error("read node groups", "error", err)
		http.Error(w, "无法读取节点分组。", http.StatusInternalServerError)
		return
	}
	if view.Profile == "" {
		view.Profile = state.names()[0]
	}
	if _, ok := state.profiles[view.Profile]; !ok {
		http.NotFound(w, r)
		return
	}
	view.Page = "groups"
	view.Groups = state.config.Settings.NodeGroups[view.Profile].ordered()
	a.renderAdmin(w, r, state, status, view)
}

func (a *app) editNodeGroups(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["profile"]) != 1 || len(r.PostForm["operation"]) != 1 || len(r.PostForm["group"]) > 1 || len(r.PostForm["name"]) > 1 {
		http.Error(w, "无法读取节点分组表单。", http.StatusBadRequest)
		return
	}
	profile, operation, id := r.PostForm.Get("profile"), r.PostForm.Get("operation"), r.PostForm.Get("group")
	name := strings.TrimSpace(r.PostForm.Get("name"))
	if !profileID.MatchString(profile) || (operation != "create" && operation != "rename" && operation != "delete") {
		http.Error(w, "无法识别节点分组操作。", http.StatusBadRequest)
		return
	}
	var problem error
	err := a.changeSettings(profile, func(saved *settings) bool {
		groups := saved.NodeGroups[profile]
		if operation != "create" && groups.Names[id] == "" {
			problem = errGroupUnavailable
			return false
		}
		switch operation {
		case "create":
			problem = groups.setName(rand.Text(), name)
		case "rename":
			problem = groups.setName(id, name)
		case "delete":
			delete(groups.Names, id)
			for key, group := range groups.Assignments {
				if group == id {
					groups.assign(key, defaultNodeGroup)
				}
			}
		}
		if problem != nil {
			return false
		}
		saved.saveNodeGroups(profile, groups)
		return true
	})
	view := adminView{Profile: profile}
	switch {
	case errors.Is(err, errProfileChanged):
		http.Error(w, "订阅方案已失效，请返回节点列表。", http.StatusConflict)
	case err != nil:
		slog.Error("save node groups", "error", err)
		view.Error = "无法保存分组，请检查服务的状态目录权限。"
		a.renderNodeGroups(w, r, http.StatusInternalServerError, view)
	case problem != nil:
		view.Error = problem.Error()
		a.renderNodeGroups(w, r, nodeGroupErrorStatus(problem), view)
	default:
		query := url.Values{"profile": {profile}, "saved": {"1"}}
		http.Redirect(w, r, "/nodes/groups?"+query.Encode(), http.StatusSeeOther)
	}
}

func (a *app) assignNodeGroup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["node_token"]) != 1 || len(r.PostForm["group"]) != 1 || len(r.PostForm["filter"]) > 1 {
		http.Error(w, "无法读取节点分组表单。", http.StatusBadRequest)
		return
	}
	profile, key, _, ok := a.verifyNodeToken(r.PostForm.Get("node_token"))
	if !ok {
		http.Error(w, "节点标识无效，请刷新列表。", http.StatusBadRequest)
		return
	}
	id, filter := r.PostForm.Get("group"), r.PostForm.Get("filter")
	var unavailable bool
	err := a.changeSettings(profile, func(saved *settings) bool {
		groups := saved.NodeGroups[profile]
		_, removed := saved.DeletedNodes[profile][key]
		if removed || !groups.has(id) {
			unavailable = true
			return false
		}
		if !groups.has(filter) {
			filter = ""
		}
		if groups.groupFor(key) == id {
			return false
		}
		groups.assign(key, id)
		saved.saveNodeGroups(profile, groups)
		return true
	})
	switch {
	case unavailable || errors.Is(err, errProfileChanged):
		http.Error(w, "节点或分组已失效，请刷新列表。", http.StatusConflict)
	case err != nil:
		slog.Error("assign node group", "error", err)
		http.Error(w, "无法保存节点分组，请检查服务日志。", http.StatusInternalServerError)
	default:
		query := url.Values{"profile": {profile}, "group_updated": {"1"}}
		if filter != "" {
			query.Set("group", filter)
		}
		http.Redirect(w, r, "/?"+query.Encode()+"#nodes", http.StatusSeeOther)
	}
}
