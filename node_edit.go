package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

type nodeEdit struct {
	Format string `json:"format"`
	Config string `json:"config"`
}

func nodeConfiguration(n node) (nodeEdit, error) {
	if len(n.surgeFields) > 0 {
		return nodeEdit{Format: "Surge", Config: n.name() + " = " + strings.Join(n.surgeFields, ", ")}, nil
	}
	config, err := yaml.Marshal(n.values)
	return nodeEdit{Format: "YAML", Config: string(config)}, err
}

func (edit nodeEdit) revision() string {
	return nodeDigest([]byte(edit.Format + "\x00" + edit.Config))
}

func (edit nodeEdit) parse() (node, error) {
	if edit.Format == "Surge" {
		name, _, found := strings.Cut(edit.Config, "=")
		if !found || !validPolicyName(strings.TrimSpace(name)) || strings.ContainsAny(edit.Config, "\r\n\x00") {
			return node{}, errors.New("请输入一条完整的 Surge 节点配置")
		}
		nodes, _, err := parseSurgeNodes("[Proxy]\n" + edit.Config)
		if err != nil || len(nodes) != 1 {
			return node{}, errors.New("Surge 节点配置无效，请检查协议、地址、端口及必填选项")
		}
		return nodes[0], nil
	}
	if edit.Format != "YAML" {
		return node{}, errors.New("节点配置格式无效")
	}
	var values map[string]any
	decoder := yaml.NewDecoder(strings.NewReader(edit.Config))
	if err := decoder.Decode(&values); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return node{}, errors.New("请输入一个有效的 YAML 节点对象")
	}
	name, _ := values["name"].(string)
	if strings.TrimSpace(name) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return node{}, errors.New("请输入有效的节点名称")
	}
	n := node{values: values}
	if !supportedClashNodeType(n.kind()) {
		return node{}, errors.New("节点协议不受支持")
	}
	if err := validateEndpoint(values); err != nil {
		return node{}, errors.New("YAML 节点配置无效，请检查地址、端口及协议必填字段")
	}
	return n, nil
}

func validNodeEditKey(key string) bool {
	prefix, digest, _ := cutLast(key, "-")
	return (prefix == "source" || prefix == "import" || validSubscriptionKey(prefix)) && validNodeDigest(digest)
}

func validNodeDigest(digest string) bool {
	_, err := hex.DecodeString(digest)
	return len(digest) == 64 && err == nil
}

func (edit nodeEdit) apply(original node) (node, error) {
	if edit.Format == "" {
		return original, nil
	}
	n, err := edit.parse()
	n.source, n.sourceID = original.source, original.sourceID
	return n, err
}

func (s *settings) setNodeEdit(profile, key string, edit nodeEdit) {
	if s.NodeEdits == nil {
		s.NodeEdits = make(map[string]map[string]nodeEdit)
	}
	if s.NodeEdits[profile] == nil {
		s.NodeEdits[profile] = make(map[string]nodeEdit)
	}
	s.NodeEdits[profile][key] = edit
}

func (a *app) editNodeDetails(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxInputSize)
	if err := r.ParseForm(); err != nil || len(r.PostForm["config"]) != 1 || len(r.PostForm["revision"]) != 1 {
		http.Error(w, "无法读取节点配置表单。", http.StatusBadRequest)
		return
	}
	state, original, ok := a.loadAdminNode(w, r)
	if !ok {
		return
	}
	profile, key := r.PathValue("profile"), r.PathValue("key")
	previous := state.NodeEdits[profile][key]
	current := previous
	if current.Format == "" {
		var err error
		current, err = nodeConfiguration(original)
		if err != nil {
			slog.Error("read node configuration for editing", "error", err)
			http.Error(w, "无法读取节点配置。", http.StatusInternalServerError)
			return
		}
	}
	if current.revision() != r.PostForm.Get("revision") {
		http.Error(w, "节点配置已更新，请重新打开详情后再编辑。", http.StatusConflict)
		return
	}
	edit := nodeEdit{Format: current.Format, Config: r.PostForm.Get("config")}
	if edit.Format == "Surge" {
		edit.Config = strings.TrimSpace(edit.Config)
	}
	if _, err := edit.parse(); err != nil {
		http.Error(w, err.Error()+"。", http.StatusBadRequest)
		return
	}
	var stale bool
	err := a.changeSettings(profile, func(saved *settings) bool {
		_, removed := saved.DeletedNodes[profile][key]
		missingImport := strings.HasPrefix(key, "import-") && !slices.ContainsFunc(saved.ImportedNodes[profile], func(link string) bool {
			return importedNodeKey(link) == key
		})
		stale = removed || missingImport || saved.NodeEdits[profile][key] != previous
		if stale || edit == current {
			return false
		}
		saved.setNodeEdit(profile, key, edit)
		return true
	})
	switch {
	case stale || errors.Is(err, errProfileChanged):
		http.Error(w, "节点配置已更新，请重新打开详情后再编辑。", http.StatusConflict)
	case err != nil:
		slog.Error("save node configuration", "error", err)
		http.Error(w, "无法保存节点配置，请检查服务日志。", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *app) showNodeDetails(w http.ResponseWriter, r *http.Request) {
	state, n, ok := a.loadAdminNode(w, r)
	if !ok {
		return
	}
	config := state.NodeEdits[r.PathValue("profile")][r.PathValue("key")]
	if config.Format == "" {
		var err error
		config, err = nodeConfiguration(n)
		if err != nil {
			slog.Error("render administrator node configuration", "error", err)
			http.Error(w, "无法读取节点配置。", http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		nodeEdit
		Revision string `json:"revision"`
	}{config, config.revision()})
}
