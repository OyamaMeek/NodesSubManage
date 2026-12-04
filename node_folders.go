package main

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func autoNodeFolder(name string) string {
	var first string
	for part := range strings.FieldsFuncSeq(name, func(r rune) bool {
		return r == '-' || r == '–' || r == '－'
	}) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if first != "" {
			return first + "-" + part
		}
		first = part
	}
	return ""
}

func validNodeFolderName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && utf8.ValidString(name) &&
		utf8.RuneCountInString(name) <= 64 && strings.IndexFunc(name, unicode.IsControl) == -1
}

func (row adminNode) folderTarget() string {
	if row.HasFolderOverride {
		return row.FolderOverride
	}
	return row.AutoFolder
}

func foldNodeRows(rows []adminNode) []adminNodeFolder {
	members := make(map[string][]adminNode)
	manualFolders := make(map[string]bool)
	for _, row := range rows {
		target := row.folderTarget()
		if target == "" {
			continue
		}
		members[target] = append(members[target], row)
		if row.HasFolderOverride {
			manualFolders[target] = true
		}
	}
	var folders []adminNodeFolder
	for _, row := range rows {
		target := row.folderTarget()
		children := members[target]
		if target == "" || (!manualFolders[target] && len(children) == 1) {
			row.FolderID = 0
			folders = append(folders, adminNodeFolder{Rows: []adminNode{row}})
			continue
		}
		if len(children) == 0 {
			continue
		}
		groupName := children[0].GroupName
		for i := range children {
			children[i].FolderID = len(folders) + 1
			if children[i].GroupName != children[0].GroupName {
				groupName = "多个分组"
			}
		}
		folders = append(folders, adminNodeFolder{Name: target, GroupName: groupName, Rows: children})
		delete(members, target)
	}
	return folders
}

func availableNodeFolders(allRows []adminNode, overrides map[string]string) []string {
	counts := make(map[string]int)
	available := make(map[string]bool)
	for _, row := range allRows {
		target, manual := row.folderTarget(), row.HasFolderOverride
		if folder, ok := overrides[row.key]; ok {
			target, manual = folder, true
		}
		if target == "" {
			continue
		}
		counts[target]++
		if manual || counts[target] >= 2 {
			available[target] = true
		}
	}
	options := make([]string, 0, len(available))
	for folder := range available {
		options = append(options, folder)
	}
	slices.Sort(options)
	return options
}

func (s *settings) setNodeFolder(profile, key string, hasOverride bool, folder string) bool {
	folders, profileExists := s.NodeFolders[profile]
	current, exists := folders[key]
	if !hasOverride {
		delete(folders, key)
		if profileExists && len(folders) == 0 {
			delete(s.NodeFolders, profile)
			return true
		}
		return exists
	}
	if exists && current == folder {
		return false
	}
	if s.NodeFolders == nil {
		s.NodeFolders = make(map[string]map[string]string)
	}
	if s.NodeFolders[profile] == nil {
		s.NodeFolders[profile] = make(map[string]string)
	}
	s.NodeFolders[profile][key] = folder
	return true
}

func (a *app) assignNodeFolder(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["node_token"]) != 1 ||
		len(r.PostForm["folder"]) > 1 || len(r.PostForm["new_folder"]) > 1 || len(r.PostForm["filter"]) > 1 {
		http.Error(w, "无法读取节点文件夹表单。", http.StatusBadRequest)
		return
	}
	profile, key, _, ok := a.verifyNodeToken(r.PostForm.Get("node_token"))
	if !ok {
		http.Error(w, "节点标识无效，请刷新列表。", http.StatusBadRequest)
		return
	}
	target := strings.TrimSpace(r.PostForm.Get("new_folder"))
	folder := r.PostForm.Get("folder")
	hasOverride := true
	switch {
	case target == "" && (folder == "" || folder == "auto"):
		hasOverride = false
	case target == "" && folder == "none":
	default:
		if target == "" {
			name, found := strings.CutPrefix(folder, "folder:")
			if !found {
				http.Error(w, "节点文件夹选项无效。", http.StatusBadRequest)
				return
			}
			target = strings.TrimSpace(name)
		}
		if !validNodeFolderName(target) {
			http.Error(w, "节点文件夹名称无效。", http.StatusBadRequest)
			return
		}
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
		return saved.setNodeFolder(profile, key, hasOverride, target)
	})
	switch {
	case unavailable || errors.Is(err, errProfileChanged):
		http.Error(w, "节点已失效，请刷新列表。", http.StatusConflict)
	case err != nil:
		slog.Error("save node folder settings", "error", err)
		http.Error(w, "无法保存节点文件夹，请检查服务日志。", http.StatusInternalServerError)
	default:
		location := "/?profile=" + url.QueryEscape(profile) + "&folder_updated=1"
		if filter != "" {
			location += "&group=" + url.QueryEscape(filter)
		}
		http.Redirect(w, r, location+"#nodes", http.StatusSeeOther)
	}
}
