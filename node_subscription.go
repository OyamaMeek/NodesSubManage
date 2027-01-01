package main

import (
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type nodeSubscription struct {
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
}

type adminSubscription struct {
	ID, Name, Host, Group string
	Count                 int
	Unavailable           bool
}

var (
	errDuplicateSubscription   = errors.New("当前方案已包含这个订阅地址。")
	errSubscriptionUnavailable = errors.New("无法读取上游订阅，请检查地址、访问权限和网络后重试。")
)

func (sub nodeSubscription) validate() error {
	u, err := url.Parse(sub.URL)
	if err != nil || !httpURL(u) || u.User != nil || len(sub.URL) > 4096 || !utf8.ValidString(sub.URL) ||
		strings.ContainsAny(sub.URL, "# \t\r\n") {
		return errors.New("请输入完整的 HTTP 或 HTTPS 订阅地址，不能包含用户信息、空格或片段。")
	}
	if sub.Name != strings.TrimSpace(sub.Name) || !utf8.ValidString(sub.Name) || utf8.RuneCountInString(sub.Name) > 64 || strings.ContainsFunc(sub.Name, unicode.IsControl) {
		return errors.New("订阅名称最多 64 个字符，不能包含控制字符。")
	}
	return nil
}

func (sub nodeSubscription) key() string {
	return "sub-" + nodeDigest([]byte(sub.URL))
}

func (s appState) checkSubscription(name string, sub nodeSubscription) error {
	for _, source := range s.profiles[name].Sources {
		if source.URL == sub.URL || source.File == sub.URL {
			return errDuplicateSubscription
		}
	}
	// 同一实例可能经不同域名访问，以方案路径和令牌识别内置订阅。
	seen := make(map[string]bool)
	pending := []nodeSubscription{sub}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		u, _ := url.Parse(current.URL)
		route, ok := strings.CutPrefix(path.Clean(u.Path), "/sub/")
		next, target, _ := strings.Cut(route, "/")
		if !ok || seen[next] || (target != "" && targetType(target) == "") || !validToken(s.profiles[next].token(), u.Query().Get("token")) {
			continue
		}
		if next == name {
			return errors.New("订阅来源会循环引用当前方案，请选择其他订阅地址。")
		}
		seen[next] = true
		pending = append(pending, s.config.Settings.NodeSubscriptions[next]...)
	}
	return nil
}

func (sub nodeSubscription) source() source {
	return source{Name: sub.Name, URL: sub.URL, subscriptionKey: sub.key()}
}

func validSubscriptionKey(key string) bool {
	digest, ok := strings.CutPrefix(key, "sub-")
	return ok && validNodeDigest(digest)
}

func subscriptionForNode(key string) string {
	if strings.HasPrefix(key, "sub-") {
		if parent, _, ok := cutLast(key, "-"); ok && parent != "sub" {
			return parent
		}
	}
	return ""
}

func (s *settings) addSubscription(profile string, sub nodeSubscription, group, newGroup string) error {
	for _, existing := range s.NodeSubscriptions[profile] {
		if existing.URL == sub.URL {
			return errDuplicateSubscription
		}
	}
	groups := s.NodeGroups[profile]
	id, err := groups.importDestination(group, newGroup)
	if err != nil {
		return err
	}
	groups.assign(sub.key(), id)
	s.saveNodeGroups(profile, groups)
	if s.NodeSubscriptions == nil {
		s.NodeSubscriptions = make(map[string][]nodeSubscription)
	}
	s.NodeSubscriptions[profile] = append(s.NodeSubscriptions[profile], sub)
	return nil
}

func (s *settings) removeSubscription(profile, id string) bool {
	subscriptions := s.NodeSubscriptions[profile]
	index := slices.IndexFunc(subscriptions, func(sub nodeSubscription) bool { return sub.key() == id })
	if index < 0 {
		return false
	}
	if len(subscriptions) == 1 {
		delete(s.NodeSubscriptions, profile)
	} else {
		s.NodeSubscriptions[profile] = slices.Delete(subscriptions, index, index+1)
	}
	// 上游失效时也要能移除整个订阅，包括已经从上游消失的节点记录。
	belongs := func(key string) bool { return strings.HasPrefix(key, id+"-") }
	for _, entries := range []map[string]string{s.DeletedNodes[profile], s.NodeGroups[profile].Assignments, s.NodeFolders[profile], s.NodeSurgeTestURLs[profile]} {
		maps.DeleteFunc(entries, func(key, _ string) bool { return key == id || belongs(key) })
	}
	maps.DeleteFunc(s.NodeEdits[profile], func(key string, _ nodeEdit) bool { return belongs(key) })
	if cfg, ok := s.NodeSort[profile]; ok {
		cfg.CustomOrder = slices.DeleteFunc(cfg.CustomOrder, belongs)
		s.NodeSort[profile] = cfg
	}
	return true
}

func (a *app) removeSubscription(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["profile"]) != 1 || len(r.PostForm["subscription_id"]) != 1 ||
		len(r.PostForm["confirm"]) != 1 || r.PostForm.Get("confirm") != "1" || !validSubscriptionKey(r.PostForm.Get("subscription_id")) {
		http.Error(w, "请确认要移除的订阅。", http.StatusBadRequest)
		return
	}
	profile := r.PostForm.Get("profile")
	var removed bool
	err := a.changeSettings(profile, func(saved *settings) bool {
		removed = saved.removeSubscription(profile, r.PostForm.Get("subscription_id"))
		return removed
	})
	switch {
	case errors.Is(err, errProfileChanged) || err == nil && !removed:
		http.Error(w, "订阅已变更，请刷新后重试。", http.StatusConflict)
	case err != nil:
		slog.Error("remove node subscription", "error", err)
		http.Error(w, "无法移除订阅，请检查服务日志。", http.StatusInternalServerError)
	default:
		http.Redirect(w, r, "/?profile="+url.QueryEscape(profile)+"&subscription_removed=1#nodes", http.StatusSeeOther)
	}
}
