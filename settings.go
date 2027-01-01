package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

type settings struct {
	INIURL            string                         `json:"ini_url" yaml:"ini_url,omitempty"`
	ImportedNodes     map[string][]string            `json:"imported_nodes,omitempty" yaml:"-"`
	NodeSubscriptions map[string][]nodeSubscription  `json:"node_subscriptions,omitempty" yaml:"-"`
	DeletedNodes      map[string]map[string]string   `json:"deleted_nodes,omitempty" yaml:"deleted_nodes,omitempty"`
	NodeGroups        map[string]nodeGroups          `json:"node_groups,omitempty" yaml:"-"`
	NodeEdits         map[string]map[string]nodeEdit `json:"node_edits,omitempty" yaml:"-"`
	NodeFolders       map[string]map[string]string   `json:"node_folders,omitempty" yaml:"-"`
	NodeSurgeTestURLs map[string]map[string]string   `json:"node_surge_test_urls,omitempty" yaml:"-"`
	NodeSort          map[string]nodeSort            `json:"node_sort,omitempty" yaml:"-"`

	SubscriptionEnabled bool `json:"subscription_enabled,omitempty" yaml:"-"`
}

type appState struct {
	config   profileConfig
	profiles map[string]profile
	restored bool
}

type savedState struct {
	settings
	Sources  map[string]source  `json:"sources,omitempty"`
	Profiles map[string]profile `json:"profiles,omitempty"`
}

var errProfileChanged = errors.New("the subscription profile no longer exists")

func (s settings) withImportedSources(profile string, sources []source) []source {
	sources = slices.Clip(sources)
	for _, link := range s.ImportedNodes[profile] {
		sources = append(sources, source{Name: "手动输入", Node: link, manual: true})
	}
	for _, sub := range s.NodeSubscriptions[profile] {
		sources = append(sources, sub.source())
	}
	return sources
}

func (s settings) validate() error {
	if s.INIURL != "" {
		link, err := url.Parse(s.INIURL)
		if err != nil || len(s.INIURL) > 4096 || !httpURL(link) || link.Fragment != "" || strings.ContainsAny(s.INIURL, " \t\r\n") {
			return errors.New("INI URL must be an absolute HTTP or HTTPS URL without a fragment")
		}
	}
	for profile, subscriptions := range s.NodeSubscriptions {
		if !profileID.MatchString(profile) {
			return errors.New("上游订阅的方案标识无效")
		}
		seen := make(map[string]bool, len(subscriptions))
		for _, sub := range subscriptions {
			if err := sub.validate(); err != nil {
				return err
			}
			if seen[sub.URL] {
				return errDuplicateSubscription
			}
			seen[sub.URL] = true
		}
	}
	for profile, groups := range s.NodeGroups {
		if err := groups.validate(); err != nil {
			return fmt.Errorf("订阅方案 %q 的节点分组无效：%w", profile, err)
		}
	}
	for profile, edits := range s.NodeEdits {
		if !profileID.MatchString(profile) {
			return errors.New("节点编辑记录的订阅方案标识无效")
		}
		for key, edit := range edits {
			if !validNodeEditKey(key) {
				return errors.New("节点编辑记录的节点标识无效")
			}
			if _, err := edit.parse(); err != nil {
				return fmt.Errorf("订阅方案 %q 的节点编辑记录无效：%w", profile, err)
			}
		}
	}
	for profile, folders := range s.NodeFolders {
		if !profileID.MatchString(profile) {
			return errors.New("节点文件夹记录的订阅方案标识无效")
		}
		for key, folder := range folders {
			if !validNodeEditKey(key) {
				return errors.New("节点文件夹记录的节点标识无效")
			}
			if folder != "" && !validNodeFolderName(folder) {
				return errors.New("节点文件夹记录的名称无效")
			}
		}
	}
	for profile, addresses := range s.NodeSurgeTestURLs {
		if !profileID.MatchString(profile) {
			return errors.New("节点测速地址记录的订阅方案标识无效")
		}
		for key, address := range addresses {
			if !validNodeEditKey(key) {
				return errors.New("节点测速地址记录的节点标识无效")
			}
			if !validSurgeTestURL(address) {
				return errors.New("节点测速地址记录的 URL 无效")
			}
		}
	}
	for profile, sortCfg := range s.NodeSort {
		if !profileID.MatchString(profile) {
			return errors.New("节点排序设置的订阅方案标识无效")
		}
		if err := sortCfg.validate(); err != nil {
			return fmt.Errorf("订阅方案 %q 的节点排序设置无效：%w", profile, err)
		}
	}
	return nil
}

func (a *app) readState() (appState, error) {
	state := a.base
	data, err := os.ReadFile(a.settingsPath)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("read settings: %w", err)
	}
	var saved savedState
	if err := json.Unmarshal(data, &saved); err != nil {
		return state, errors.New("invalid settings file")
	}
	if saved.Profiles != nil {
		config := profileConfig{Settings: saved.settings, Sources: saved.Sources, Profiles: saved.Profiles}
		profiles, err := resolveProfiles(config)
		if err != nil {
			return state, fmt.Errorf("restored configuration: %w", err)
		}
		return appState{config: config, profiles: profiles, restored: true}, nil
	}
	if err := saved.validate(); err != nil {
		return state, fmt.Errorf("saved settings: %w", err)
	}
	state.config.Settings = saved.settings
	return state, nil
}

func (a *app) changeSettings(profile string, update func(*settings) bool) error {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	state, err := a.readState()
	if err != nil {
		return err
	}
	if _, ok := state.profiles[profile]; profile != "" && !ok {
		return errProfileChanged
	}
	value := &state.config.Settings
	value.DeletedNodes = maps.Clone(value.DeletedNodes)
	for name, nodes := range value.DeletedNodes {
		value.DeletedNodes[name] = maps.Clone(nodes)
	}
	value.NodeGroups = maps.Clone(value.NodeGroups)
	if groups, ok := value.NodeGroups[profile]; ok {
		value.NodeGroups[profile] = nodeGroups{Names: maps.Clone(groups.Names), Assignments: maps.Clone(groups.Assignments)}
	}
	value.NodeEdits = maps.Clone(value.NodeEdits)
	if edits, ok := value.NodeEdits[profile]; ok {
		value.NodeEdits[profile] = maps.Clone(edits)
	}
	value.NodeFolders = maps.Clone(value.NodeFolders)
	if folders, ok := value.NodeFolders[profile]; ok {
		value.NodeFolders[profile] = maps.Clone(folders)
	}
	value.NodeSurgeTestURLs = maps.Clone(value.NodeSurgeTestURLs)
	if addresses, ok := value.NodeSurgeTestURLs[profile]; ok {
		value.NodeSurgeTestURLs[profile] = maps.Clone(addresses)
	}
	value.NodeSort = maps.Clone(value.NodeSort)
	if sortCfg, ok := value.NodeSort[profile]; ok {
		sortCfg.CustomOrder = slices.Clone(sortCfg.CustomOrder)
		value.NodeSort[profile] = sortCfg
	}
	if !update(value) {
		return nil
	}
	return a.writeState(state)
}

func (a *app) writeState(state appState) error {
	saved := savedState{settings: state.config.Settings}
	if state.restored {
		saved.Sources, saved.Profiles = state.config.Sources, state.config.Profiles
	}
	return writeJSONFile(a.settingsPath, saved, false, nil)
}

func writeJSONFile(path string, value any, createOnly bool, owner *syscall.Stat_t) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".nodesub-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if owner != nil {
		if err := file.Chown(int(owner.Uid), int(owner.Gid)); err != nil {
			return err
		}
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if createOnly {
		return os.Link(file.Name(), path)
	}
	return os.Rename(file.Name(), path)
}
