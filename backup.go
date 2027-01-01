package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
)

const backupVersion = 1

type dataBackup struct {
	Version int `json:"version"`
	profileConfig
}

func (a *app) exportData(w http.ResponseWriter, _ *http.Request) {
	state, err := a.readState()
	if err != nil {
		slog.Error("read current settings for export", "error", err)
		http.Error(w, "unable to export data", http.StatusInternalServerError)
		return
	}
	backup := dataBackup{Version: backupVersion, profileConfig: state.config}
	backup.Settings.ImportedNodes = backupProfiles(backup.Settings.ImportedNodes, state.profiles)
	backup.Settings.NodeSubscriptions = backupProfiles(backup.Settings.NodeSubscriptions, state.profiles)
	backup.Settings.DeletedNodes = backupProfiles(backup.Settings.DeletedNodes, state.profiles)
	backup.Settings.NodeGroups = backupProfiles(backup.Settings.NodeGroups, state.profiles)
	backup.Settings.NodeEdits = backupProfiles(backup.Settings.NodeEdits, state.profiles)
	backup.Settings.NodeFolders = backupProfiles(backup.Settings.NodeFolders, state.profiles)
	backup.Settings.NodeSurgeTestURLs = backupProfiles(backup.Settings.NodeSurgeTestURLs, state.profiles)
	backup.Settings.NodeSort = backupProfiles(backup.Settings.NodeSort, state.profiles)
	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		slog.Error("export subscription data", "error", err)
		http.Error(w, "unable to export data", http.StatusInternalServerError)
		return
	}
	if len(data)+1 > maxInputSize {
		http.Error(w, "backup exceeds 16 MiB", http.StatusRequestEntityTooLarge)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	setAttachment(w, "nodesub-data.json")
	w.Write(append(data, '\n'))
}

func backupProfiles[T any](values map[string]T, profiles map[string]profile) map[string]T {
	values = maps.Clone(values)
	for name := range values {
		if _, ok := profiles[name]; !ok {
			delete(values, name)
		}
	}
	return values
}

func (a *app) restoreData(w http.ResponseWriter, r *http.Request) {
	const maxFormSize = maxInputSize + (64 << 10)
	r.Body = http.MaxBytesReader(w, r.Body, maxFormSize)
	if err := r.ParseMultipartForm(maxFormSize); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			a.renderSettings(w, r, http.StatusRequestEntityTooLarge, adminView{RestoreError: "备份文件不能超过 16 MiB。"})
			return
		}
		a.renderSettings(w, r, http.StatusBadRequest, adminView{RestoreError: "无法读取上传，请选取 JSON 备份后重试。"})
		return
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.PostForm["confirm"]) != 1 || r.PostForm.Get("confirm") != "1" || len(r.MultipartForm.File["backup"]) != 1 {
		a.renderSettings(w, r, http.StatusBadRequest, adminView{RestoreError: "请选择一个 JSON 备份，并确认覆盖当前配置。"})
		return
	}
	file := r.MultipartForm.File["backup"][0]
	if file.Size > maxInputSize {
		a.renderSettings(w, r, http.StatusRequestEntityTooLarge, adminView{RestoreError: "备份文件不能超过 16 MiB。"})
		return
	}
	reader, err := file.Open()
	if err != nil {
		slog.Error("open uploaded backup", "error", err)
		a.renderSettings(w, r, http.StatusInternalServerError, adminView{RestoreError: "无法读取已上传的备份文件。"})
		return
	}
	defer reader.Close()
	state, err := a.decodeBackup(reader)
	if err != nil {
		a.renderSettings(w, r, http.StatusBadRequest, adminView{RestoreError: err.Error()})
		return
	}
	a.settingsMu.Lock()
	err = a.writeState(state)
	a.settingsMu.Unlock()
	if err != nil {
		slog.Error("restore configuration", "error", err)
		a.renderSettings(w, r, http.StatusInternalServerError, adminView{RestoreError: "无法保存恢复后的配置，请检查服务的状态目录权限。"})
		return
	}
	http.Redirect(w, r, "/settings?restored=1", http.StatusSeeOther)
}

func (a *app) decodeBackup(reader io.Reader) (appState, error) {
	var backup dataBackup
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&backup); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return appState{}, errors.New("文件必须包含一个有效的 JSON 备份对象。")
	}
	if backup.Version != backupVersion {
		return appState{}, errors.New("此 JSON 备份的版本不受支持。")
	}
	profiles, err := resolveProfiles(backup.profileConfig)
	if err != nil {
		return appState{}, fmt.Errorf("备份中的配置无效（%w）。", err)
	}
	state := appState{config: backup.profileConfig, profiles: profiles, restored: true}
	if err := a.validateBackupReferences(state.config); err != nil {
		return appState{}, err
	}
	if err := state.validateTokens(); err != nil {
		return appState{}, fmt.Errorf("订阅令牌不可用（%w）。", err)
	}
	for name, subscriptions := range backup.Settings.NodeSubscriptions {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的上游订阅关联了未知订阅方案。")
		}
		for _, sub := range subscriptions {
			if err := state.checkSubscription(name, sub); err != nil {
				return appState{}, err
			}
		}
	}
	for name, links := range backup.Settings.ImportedNodes {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的手动节点关联了未知订阅方案。")
		}
		for _, link := range links {
			var err error
			if config, ok := strings.CutPrefix(link, surgeProxyHeader); ok {
				_, err = (nodeEdit{Format: "Surge", Config: config}).parse()
			} else {
				_, err = parseLink(link)
			}
			if err != nil {
				return appState{}, fmt.Errorf("订阅方案 %q 包含无法解析的手动节点。", name)
			}
		}
	}
	for name := range backup.Settings.DeletedNodes {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的排除记录关联了未知订阅方案。")
		}
	}
	for name := range backup.Settings.NodeGroups {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的节点分组关联了未知订阅方案。")
		}
	}
	for name := range backup.Settings.NodeEdits {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的节点编辑记录关联了未知订阅方案。")
		}
	}
	for name := range backup.Settings.NodeFolders {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的节点文件夹记录关联了未知订阅方案。")
		}
	}
	for name := range backup.Settings.NodeSurgeTestURLs {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的节点测速地址记录关联了未知订阅方案。")
		}
	}
	for name := range backup.Settings.NodeSort {
		if _, ok := profiles[name]; !ok {
			return appState{}, errors.New("备份中的节点排序设置关联了未知订阅方案。")
		}
	}
	return state, nil
}

func (a *app) validateBackupReferences(config profileConfig) error {
	files, rules, tokenEnvs := make(map[string]bool), make(map[string]bool), make(map[string]bool)
	for _, s := range a.base.config.Sources {
		files[s.File] = true
	}
	for _, p := range a.base.config.Profiles {
		rules[p.Rules] = true
		tokenEnvs[p.TokenEnv] = true
		for _, s := range p.Sources {
			files[s.File] = true
		}
	}
	for _, s := range config.Sources {
		if !backupReferenceAllowed(s.File, files) {
			return errors.New("备份引用了启动配置中未声明的本地节点文件，或包含无效的文件地址。")
		}
	}
	for name, p := range config.Profiles {
		if p.TokenEnv != "" && !tokenEnvs[p.TokenEnv] {
			return fmt.Errorf("订阅方案 %q 引用了启动配置中未声明的令牌环境变量。", name)
		}
		if !backupReferenceAllowed(p.Rules, rules) {
			return fmt.Errorf("订阅方案 %q 的分流文件未在启动配置中声明，或地址无效。", name)
		}
		for _, s := range p.Sources {
			if !backupReferenceAllowed(s.File, files) {
				return fmt.Errorf("订阅方案 %q 引用了启动配置中未声明的本地节点文件，或包含无效的文件地址。", name)
			}
		}
	}
	return nil
}

func backupReferenceAllowed(ref string, allowed map[string]bool) bool {
	if ref == "" || allowed[ref] {
		return true
	}
	if !strings.Contains(ref, "://") {
		return false
	}
	location, err := url.Parse(ref)
	return err == nil && httpURL(location)
}
