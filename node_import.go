package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"
)

const surgeProxyHeader = "[Proxy]\n"

var (
	errImportForm    = errors.New("无法读取导入表单，请检查输入内容和大小后重试。")
	errImportPreview = errors.New("导入预览无效，请重新解析后再保存。")
)

type importPreview struct {
	Subscription *nodeSubscription
	Surge        string
	Skipped      int
}

func parseImportForm(w http.ResponseWriter, r *http.Request) error {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return errImportForm
	}
	preview := r.URL.Path == "/nodes/preview"
	switch media {
	case "multipart/form-data":
		const limit = maxInputSize + (64 << 10)
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if !preview || r.ParseMultipartForm(limit) != nil || r.PostForm.Get("mode") != "surge" ||
			len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["surge_file"]) != 1 {
			return errors.New("请选择一个不超过 16 MiB 的 Surge 配置文件。")
		}
	case "application/x-www-form-urlencoded":
		limit := int64(1 << 20)
		if !preview {
			limit = 2 * maxInputSize
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if r.ParseForm() != nil {
			return errImportForm
		}
	default:
		return errImportForm
	}
	for _, field := range []string{"mode", "profile", "group", "new_group", "edit", "links", "subscription_url", "subscription_name", "import_data"} {
		if len(r.PostForm[field]) > 1 {
			return errImportForm
		}
	}
	form := r.PostForm
	mode := form.Get("mode")
	if (!preview || mode != "subscription") && (form.Has("subscription_url") || form.Has("subscription_name")) {
		return errImportForm
	}
	if mode == "" {
		if !form.Has("links") || form.Has("import_data") || len(form.Get("links")) > 1<<20 {
			return errImportForm
		}
		return nil
	}
	if mode == "proxy" {
		if form.Has("links") || !form.Has("import_data") || (preview && form.Get("edit") != "1") || (!preview && form.Has("edit")) {
			return errImportForm
		}
		return nil
	}
	if (mode != "surge" && mode != "subscription") || form.Has("links") || form.Has("edit") {
		return errImportForm
	}
	if !preview {
		if !form.Has("import_data") || (mode == "subscription" && form.Has("node_name")) {
			return errImportForm
		}
		return nil
	}
	if form.Has("import_data") || form.Has("node_name") || (mode == "surge" && r.MultipartForm == nil) ||
		(mode == "subscription" && !form.Has("subscription_url")) {
		return errImportForm
	}
	return nil
}

func (a *app) prepareNodeImport(r *http.Request, view *adminView, state appState) ([]string, error) {
	form := &view.NodeImport
	if form.Mode == "" && isSurgeInput(form.Links) {
		if r.URL.Path != "/nodes/preview" || r.PostForm.Has("edit") || r.PostForm.Has("node_name") {
			return nil, errImportPreview
		}
		form.Mode = "proxy"
	}
	if form.Mode == "" {
		links, nodes, err := parseNodeImport(form.Links)
		if err == nil {
			form.Links, form.Preview = strings.Join(links, "\n"), nodes
		}
		return links, err
	}
	box, err := a.importPreviewCipher()
	if err != nil {
		return nil, errImportPreview
	}
	context := []byte(view.Profile + ":" + form.Mode)
	var batch importPreview
	fromPreview := r.PostForm.Has("import_data")
	switch {
	case fromPreview:
		form.Data = r.PostForm.Get("import_data")
		sealed, err := base64.RawURLEncoding.Strict().DecodeString(form.Data)
		if err != nil {
			return nil, errImportPreview
		}
		data, err := box.Open(nil, nil, sealed, context)
		if err != nil || json.Unmarshal(data, &batch) != nil {
			return nil, errImportPreview
		}
	case form.Mode == "proxy":
		batch.Surge = strings.TrimPrefix(form.Links, "\ufeff")
	case form.Mode == "subscription":
		batch.Subscription = &nodeSubscription{
			URL:  strings.TrimSpace(r.PostForm.Get("subscription_url")),
			Name: strings.TrimSpace(r.PostForm.Get("subscription_name")),
		}
		if err := batch.Subscription.validate(); err != nil {
			return nil, err
		}
	default:
		file := r.MultipartForm.File["surge_file"][0]
		if file.Size > maxInputSize {
			return nil, errors.New("Surge 配置文件不能超过 16 MiB。")
		}
		reader, err := file.Open()
		if err != nil {
			return nil, errImportForm
		}
		defer reader.Close()
		data, err := io.ReadAll(reader)
		if err != nil || !utf8.Valid(data) {
			return nil, errors.New("无法读取 Surge 配置，请选择 UTF-8 文本文件。")
		}
		batch.Surge = strings.TrimPrefix(string(data), "\ufeff")
	}

	var entries []string
	var nodes []node
	if sub := batch.Subscription; sub != nil {
		if err := state.checkSubscription(view.Profile, *sub); err != nil {
			return nil, err
		}
		nodes, batch.Skipped, err = a.loadSourceNodes(r.Context(), sub.source(), 0)
		if err != nil {
			return nil, err
		}
		form.Subscription = sub
	} else {
		var skipped int
		nodes, skipped, err = parseSurgeNodes(batch.Surge)
		if err != nil || len(nodes) == 0 {
			return nil, errors.New("请检查 Surge [Proxy] 配置，至少需要一个有效的代理节点。")
		}
		batch.Skipped += skipped
		for i, n := range nodes {
			if !validPolicyName(n.name()) {
				return nil, fmt.Errorf("第 %d 个 Surge 节点名称无效，请检查 [Proxy] 段。", i+1)
			}
			edit, err := nodeConfiguration(n)
			if err != nil {
				return nil, errImportForm
			}
			entries = append(entries, surgeProxyHeader+edit.Config)
		}
	}
	if !fromPreview {
		if len(entries) > 0 {
			batch.Surge = surgeImportText(entries)
		}
		data, err := json.Marshal(batch)
		if err != nil || len(data) > maxInputSize {
			return nil, errors.New("预览内容过大，请将节点分批导入。")
		}
		form.Data = base64.RawURLEncoding.EncodeToString(box.Seal(nil, nil, data, context))
	}
	form.Skipped = batch.Skipped
	for _, n := range nodes {
		form.Preview = append(form.Preview, adminNodeFrom(n))
	}
	return entries, nil
}

func surgeImportText(entries []string) string {
	var config strings.Builder
	config.WriteString(surgeProxyHeader)
	for _, entry := range entries {
		config.WriteString(strings.TrimPrefix(entry, surgeProxyHeader))
		config.WriteByte('\n')
	}
	return config.String()
}

// 预览随表单返回，避免在页面中明文嵌入上游令牌和代理密码。
func (a *app) importPreviewCipher() (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, a.admin.Load().SessionKey, nil, "nodesub-import-v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
