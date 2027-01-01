package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	maxInputSize  = 16 << 20
	defaultINIURL = "https://document.happanetwork.com/HappaConfig/HappaConfig.ini"
)

type source struct {
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
	URL  string `yaml:"url,omitempty" json:"url,omitempty"`
	File string `yaml:"file,omitempty" json:"file,omitempty"`
	Node string `yaml:"node,omitempty" json:"node,omitempty"`

	manual          bool
	subscriptionKey string
}

type profile struct {
	Sources  []source `yaml:"sources" json:"sources"`
	Rules    string   `yaml:"rules,omitempty" json:"rules,omitempty"`
	Token    string   `yaml:"token,omitempty" json:"token,omitempty"`
	TokenEnv string   `yaml:"token_env,omitempty" json:"token_env,omitempty"`
}

type profileConfig struct {
	Settings settings           `yaml:"settings,omitempty" json:"settings"`
	Sources  map[string]source  `yaml:"sources,omitempty" json:"sources,omitempty"`
	Profiles map[string]profile `yaml:"profiles" json:"profiles"`
}

type app struct {
	location     string
	settingsPath string
	settingsMu   sync.Mutex
	admin        atomic.Pointer[administrator]
	adminMu      sync.Mutex
	base         appState
	client       *http.Client

	updateStatusDir string
}

var profileID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var errNoNodesRemaining = errors.New("no nodes remain in this profile")

func loadApp(path string) (*app, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	result := &app{
		location: path, settingsPath: path + ".settings.json",
		client: &http.Client{Timeout: 15 * time.Second},
	}
	data, _, err := result.read(context.Background(), "", path)
	if err != nil {
		return nil, fmt.Errorf("read profile configuration: %w", err)
	}
	var config profileConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&config); err != nil {
		return nil, fmt.Errorf("decode profile configuration: %w", err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("profile configuration must contain one YAML document")
	}
	profiles, err := resolveProfiles(config)
	if err != nil {
		return nil, err
	}
	result.base = appState{config: config, profiles: profiles}
	return result, nil
}

func resolveProfiles(config profileConfig) (map[string]profile, error) {
	if len(config.Profiles) == 0 {
		return nil, errors.New("configure at least one profile")
	}
	if err := config.Settings.validate(); err != nil {
		return nil, fmt.Errorf("profile settings: %w", err)
	}
	for name, entry := range config.Sources {
		if strings.TrimSpace(name) == "" || entry.Name != "" || !entry.valid() {
			return nil, fmt.Errorf("source %q must have exactly one url, file, or node", name)
		}
	}
	profiles := make(map[string]profile, len(config.Profiles))
	for name, p := range config.Profiles {
		if !profileID.MatchString(name) || len(p.Sources) == 0 || (p.Token != "" && p.TokenEnv != "") {
			return nil, fmt.Errorf("invalid profile %q: check its name, sources, and token settings", name)
		}
		p.Sources = slices.Clone(p.Sources)
		for i, s := range p.Sources {
			if s.URL == "" && s.File == "" && s.Node == "" {
				s = config.Sources[s.Name]
				s.Name = p.Sources[i].Name
			}
			if !s.valid() {
				return nil, fmt.Errorf("profile %q source %d: specify a known source name or exactly one url, file, or node", name, i+1)
			}
			p.Sources[i] = s
		}
		profiles[name] = p
	}
	return profiles, nil
}

func (s source) valid() bool {
	count := 0
	for _, value := range []string{s.URL, s.File, s.Node} {
		if value != "" {
			count++
		}
	}
	if s.URL != "" {
		u, err := url.Parse(s.URL)
		return count == 1 && err == nil && httpURL(u)
	}
	return count == 1
}

func (p profile) token() string {
	if p.TokenEnv != "" {
		return os.Getenv(p.TokenEnv)
	}
	return p.Token
}

func (s appState) names() []string {
	names := make([]string, 0, len(s.profiles))
	for name := range s.profiles {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (s appState) validateTokens() error {
	for _, name := range s.names() {
		if len(s.profiles[name].token()) < 24 {
			return fmt.Errorf("profile %q needs a subscription token of at least 24 characters", name)
		}
	}
	return nil
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /sub/{profile}", a.subscription)
	mux.HandleFunc("GET /sub/{profile}/{target}", a.subscription)
	a.registerAdmin(mux)
	return mux
}

func (a *app) subscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	name, target := r.PathValue("profile"), r.PathValue("target")
	if target == "" {
		w.Header().Set("Vary", "User-Agent")
		target = "clash"
		if agent := strings.ToLower(r.UserAgent()); strings.HasPrefix(agent, "surge") || strings.HasPrefix(agent, "com.nssurge.") {
			target = "surge"
		}
	}
	target = targetType(target)
	state, err := a.readState()
	p, ok := state.profiles[name]
	queryToken := r.URL.Query().Get("token")
	provided := queryToken
	if header, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); bearer {
		provided = header
	}
	if !ok || target == "" || !validToken(p.token(), provided) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("read settings for subscription", "error", err)
		http.Error(w, "unable to generate subscription", http.StatusBadGateway)
		return
	}
	if !state.config.Settings.SubscriptionEnabled {
		http.NotFound(w, r)
		return
	}
	managedURL := ""
	if target == "surge" && queryToken != "" && validToken(p.token(), queryToken) {
		managedURL = subscriptionURL(r, name, "surge", queryToken)
	}
	a.writeConfiguration(w, r, state, name, target, "", managedURL, nil)
}

func (a *app) writeConfiguration(w http.ResponseWriter, r *http.Request, state appState, name, target, filename, managedURL string, includedGroups map[string]bool) {
	result, err := a.render(r.Context(), state, name, target, includedGroups)
	if errors.Is(err, errNoNodesRemaining) {
		http.Error(w, errNoNodesRemaining.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		slog.Error("subscription generation failed", "profile", name, "target", target, "error", err)
		http.Error(w, "unable to generate subscription", http.StatusBadGateway)
		return
	}
	contentType := "text/plain; charset=utf-8"
	if target == "clash" {
		contentType = "application/yaml; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Nodesub-Skipped", strconv.Itoa(result.skippedNodes))
	w.Header().Set("X-Nodesub-Skipped-Rules", strconv.Itoa(result.skippedRules))
	if filename != "" {
		setAttachment(w, filename)
	}
	if managedURL != "" {
		fmt.Fprintf(w, "#!MANAGED-CONFIG %s\n", managedURL)
	}
	w.Write(result.data)
}

func setAttachment(w http.ResponseWriter, filename string) {
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
}

func validToken(want, provided string) bool {
	expected, actual := sha256.Sum256([]byte(want)), sha256.Sum256([]byte(provided))
	return len(want) >= 24 && subtle.ConstantTimeCompare(expected[:], actual[:]) == 1
}

func subscriptionURL(r *http.Request, profile, target, token string) string {
	path := "/sub/" + profile
	if target != "" {
		path += "/" + target
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	link := url.URL{Scheme: scheme, Host: r.Host, Path: path, RawQuery: url.Values{"token": {token}}.Encode()}
	return link.String()
}

func (a *app) render(ctx context.Context, state appState, name, target string, includedGroups map[string]bool) (conversion, error) {
	p, ok := state.profiles[name]
	if !ok {
		return conversion{}, fmt.Errorf("unknown or missing profile %q", name)
	}
	target = targetType(target)
	if target == "" {
		return conversion{}, errors.New("target must be clash or surge")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	settings := state.config.Settings
	routing, err := a.loadRouting(ctx, firstNonempty(settings.INIURL, p.Rules, defaultINIURL), target)
	if err != nil {
		return conversion{}, err
	}
	var nodes []node
	var skipped int
	deleted := settings.DeletedNodes[name]
	edits := settings.NodeEdits[name]
	groups := settings.NodeGroups[name]
	sortConfig := settings.NodeSort[name]
	var folders, surgeTestURLs map[string]string
	if target == "surge" {
		folders = settings.NodeFolders[name]
		surgeTestURLs = settings.NodeSurgeTestURLs[name]
	}
	excludedNames := make(map[string]bool, len(deleted))
	for _, name := range deleted {
		excludedNames[name] = true
	}
	for i, s := range settings.withImportedSources(name, p.Sources) {
		parsed, ignored, err := a.loadSourceNodes(ctx, s, i)
		if err != nil {
			return conversion{}, err
		}
		skipped += ignored
		if includedGroups == nil && len(edits) == 0 && len(folders) == 0 && len(surgeTestURLs) == 0 && !sortConfig.needsKey() && (s.manual || len(deleted) == 0) {
			nodes = append(nodes, parsed...)
			continue
		}
		for _, n := range parsed {
			key, err := nodeStateKey(s, n)
			if err != nil {
				return conversion{}, fmt.Errorf("identify node in source %d: %w", i+1, err)
			}
			if _, removed := deleted[key]; removed && !s.manual {
				continue
			}
			originalName := n.name()
			n, err = edits[key].apply(n)
			if err != nil {
				return conversion{}, fmt.Errorf("read edited node in source %d: %w", i+1, err)
			}
			if originalName != n.name() {
				excludedNames[cleanNodeName(originalName)] = true
			}
			groupID := groups.groupFor(key)
			if includedGroups != nil && !includedGroups[groupID] {
				excludedNames[cleanNodeName(n.name())] = true
				continue
			}
			n.stateKey = key
			n.groupID = groupID
			if folder, ok := folders[key]; ok {
				n.folderOverride = &folder
			}
			n.surgeTestURLOverride = surgeTestURLs[key]
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 && (len(deleted) > 0 || includedGroups != nil) {
		return conversion{}, errNoNodesRemaining
	}
	if sortConfig.active() {
		sortItems(nodes, sortConfig, func(n node) nodeSortKey {
			return nodeSortKey{
				Key:       n.stateKey,
				Name:      n.name(),
				Protocol:  n.kind(),
				GroupID:   n.groupID,
				GroupName: firstNonempty(groups.Names[n.groupID], defaultNodeGroup),
			}
		})
	}
	return routing.render(ctx, target, nodes, skipped, excludedNames)
}

func (a *app) loadSourceNodes(ctx context.Context, s source, index int) ([]node, int, error) {
	data := []byte(s.Node)
	if s.Node == "" {
		agent := defaultSourceAgent
		if s.subscriptionKey != "" {
			agent = "Surge/NodesSubManage"
		}
		content, _, err := a.readWithAgent(ctx, a.location, firstNonempty(s.URL, s.File), agent)
		if err != nil {
			if s.subscriptionKey != "" {
				return nil, 0, errSubscriptionUnavailable
			}
			return nil, 0, fmt.Errorf("read source %d: %w", index+1, err)
		}
		data = content
	}
	nodes, skipped, err := parseNodes(data)
	if s.subscriptionKey != "" && (err != nil || len(nodes) == 0) {
		return nil, skipped, errors.New("订阅内容无法解析或没有可导入的节点，请检查订阅格式。")
	}
	if err != nil {
		return nil, skipped, fmt.Errorf("parse source %d: %w", index+1, err)
	}
	for i := range nodes {
		nodes[i].source, nodes[i].sourceID = s.Name, index
	}
	return nodes, skipped, nil
}

func targetType(target string) string {
	switch target {
	case "clash", "mihomo":
		return "clash"
	case "surge":
		return target
	default:
		return ""
	}
}

func httpURL(u *url.URL) bool {
	return u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https")
}

const defaultSourceAgent = "Clash.Meta (NodesSubManage)"

func (a *app) read(ctx context.Context, base, location string) ([]byte, string, error) {
	return a.readWithAgent(ctx, base, location, defaultSourceAgent)
}

func (a *app) readWithAgent(ctx context.Context, base, location, agent string) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	origin, err := url.Parse(base)
	if err != nil {
		return nil, "", errors.New("invalid source origin")
	}
	remote := httpURL(origin) || strings.Contains(location, "://")
	var reader io.ReadCloser
	if remote {
		reference, err := url.Parse(location)
		if err != nil {
			return nil, "", errors.New("invalid remote source")
		}
		u := origin.ResolveReference(reference)
		if !httpURL(u) {
			return nil, "", errors.New("remote sources must use HTTP or HTTPS")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, "", errors.New("invalid remote source request")
		}
		req.Header.Set("User-Agent", agent)
		res, err := a.client.Do(req)
		if err != nil {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				err = urlErr.Err
			}
			return nil, "", fmt.Errorf("fetch remote source: %w", err)
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			res.Body.Close()
			return nil, "", fmt.Errorf("remote source returned HTTP %d", res.StatusCode)
		}
		reader, location = res.Body, res.Request.URL.String()
	} else {
		if !filepath.IsAbs(location) {
			location = filepath.Join(filepath.Dir(base), location)
		}
		file, err := os.Open(location)
		if err != nil {
			return nil, "", err
		}
		reader = file
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxInputSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxInputSize {
		return nil, "", errors.New("source exceeds 16 MiB")
	}
	return data, location, nil
}
