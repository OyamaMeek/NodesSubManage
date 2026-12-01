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
)

type settings struct {
	INIURL        string                       `json:"ini_url" yaml:"ini_url,omitempty"`
	ImportedNodes map[string][]string          `json:"imported_nodes,omitempty" yaml:"-"`
	DeletedNodes  map[string]map[string]string `json:"deleted_nodes,omitempty" yaml:"deleted_nodes,omitempty"`
}

func (s settings) withImportedSources(profile string, sources []source) []source {
	sources = slices.Clip(sources)
	for _, link := range s.ImportedNodes[profile] {
		sources = append(sources, source{Name: "手动输入", Node: link})
	}
	return sources
}

func (s settings) validate() error {
	if s.INIURL == "" {
		return nil
	}
	link, err := url.Parse(s.INIURL)
	if err != nil || len(s.INIURL) > 4096 || !httpURL(link) || link.Fragment != "" || strings.ContainsAny(s.INIURL, " \t\r\n") {
		return errors.New("INI URL must be an absolute HTTP or HTTPS URL without a fragment")
	}
	return nil
}

func (a *app) readSettings() (settings, error) {
	data, err := os.ReadFile(a.settingsPath)
	if errors.Is(err, os.ErrNotExist) {
		value := a.config.Settings
		value.DeletedNodes = maps.Clone(value.DeletedNodes)
		for name, nodes := range value.DeletedNodes {
			value.DeletedNodes[name] = maps.Clone(nodes)
		}
		return value, nil
	}
	if err != nil {
		return settings{}, fmt.Errorf("read settings: %w", err)
	}
	var saved settings
	if err := json.Unmarshal(data, &saved); err != nil {
		return settings{}, errors.New("invalid settings file")
	}
	if err := saved.validate(); err != nil {
		return settings{}, fmt.Errorf("saved settings: %w", err)
	}
	return saved, nil
}

func (a *app) changeSettings(update func(*settings) bool) error {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	value, err := a.readSettings()
	if err != nil {
		return err
	}
	if !update(&value) {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(a.settingsPath), ".nodesub-settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), a.settingsPath)
}
