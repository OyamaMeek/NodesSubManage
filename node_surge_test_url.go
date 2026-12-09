package main

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

func (s *settings) setNodeSurgeTestURL(profile, key, testURL string) bool {
	addresses, profileExists := s.NodeSurgeTestURLs[profile]
	current, exists := addresses[key]
	if testURL == "" {
		delete(addresses, key)
		if profileExists && len(addresses) == 0 {
			delete(s.NodeSurgeTestURLs, profile)
			return true
		}
		return exists
	}
	if exists && current == testURL {
		return false
	}
	if s.NodeSurgeTestURLs == nil {
		s.NodeSurgeTestURLs = make(map[string]map[string]string)
	}
	if addresses == nil {
		addresses = make(map[string]string)
		s.NodeSurgeTestURLs[profile] = addresses
	}
	addresses[key] = testURL
	return true
}

func (a *app) updateNodeSurgeTestURL(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["node_token"]) != 1 ||
		len(r.PostForm["test_url"]) > 1 || len(r.PostForm["filter"]) > 1 {
		http.Error(w, "无法读取节点测速地址表单。", http.StatusBadRequest)
		return
	}
	profile, key, _, ok := a.verifyNodeToken(r.PostForm.Get("node_token"))
	if !ok {
		http.Error(w, "节点标识无效，请刷新列表。", http.StatusBadRequest)
		return
	}
	testURL := strings.TrimSpace(r.PostForm.Get("test_url"))
	if testURL != "" && !validSurgeTestURL(testURL) {
		http.Error(w, "请输入有效的 HTTP 或 HTTPS 测速地址。", http.StatusBadRequest)
		return
	}
	filter := r.PostForm.Get("filter")
	var unavailable bool
	err := a.changeSettings(profile, func(saved *settings) bool {
		_, removed := saved.DeletedNodes[profile][key]
		missingImport := strings.HasPrefix(key, "import-") && !slices.ContainsFunc(saved.ImportedNodes[profile], func(link string) bool {
			return importedNodeKey(link) == key
		})
		unavailable = removed || missingImport
		if unavailable {
			return false
		}
		if !saved.NodeGroups[profile].has(filter) {
			filter = ""
		}
		return saved.setNodeSurgeTestURL(profile, key, testURL)
	})
	switch {
	case unavailable || errors.Is(err, errProfileChanged):
		http.Error(w, "节点已失效，请刷新列表。", http.StatusConflict)
	case err != nil:
		slog.Error("save node test URL settings", "error", err)
		http.Error(w, "无法保存节点测速地址，请检查服务日志。", http.StatusInternalServerError)
	default:
		location := "/?profile=" + url.QueryEscape(profile) + "&test_url_updated=1"
		if filter != "" {
			location += "&group=" + url.QueryEscape(filter)
		}
		http.Redirect(w, r, location+"#nodes", http.StatusSeeOther)
	}
}
