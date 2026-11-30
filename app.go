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
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const maxInputSize = 16 << 20

type source struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
	File string `yaml:"file"`
	Node string `yaml:"node"`
}

type profile struct {
	Sources  []source `yaml:"sources"`
	Rules    string   `yaml:"rules"`
	Token    string   `yaml:"token"`
	TokenEnv string   `yaml:"token_env"`
}

type app struct {
	location string
	profiles map[string]profile
	client   *http.Client
}

var profileID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func loadApp(path string) (*app, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	result := &app{location: path, client: &http.Client{Timeout: 15 * time.Second}}
	data, _, err := result.read(context.Background(), "", path)
	if err != nil {
		return nil, fmt.Errorf("read profile configuration: %w", err)
	}
	var config struct {
		Sources  map[string]source  `yaml:"sources"`
		Profiles map[string]profile `yaml:"profiles"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&config); err != nil {
		return nil, fmt.Errorf("decode profile configuration: %w", err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("profile configuration must contain one YAML document")
	}
	if len(config.Profiles) == 0 {
		return nil, errors.New("configure at least one profile")
	}
	for name, entry := range config.Sources {
		if strings.TrimSpace(name) == "" || entry.Name != "" || !entry.valid() {
			return nil, fmt.Errorf("source %q must have exactly one url, file, or node", name)
		}
	}
	for name, p := range config.Profiles {
		if !profileID.MatchString(name) || len(p.Sources) == 0 || (p.Token != "" && p.TokenEnv != "") {
			return nil, fmt.Errorf("invalid profile %q: check its name, sources, and token settings", name)
		}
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
		config.Profiles[name] = p
	}
	result.profiles = config.Profiles
	return result, nil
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

func (a *app) names() []string {
	names := make([]string, 0, len(a.profiles))
	for name := range a.profiles {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /sub/{profile}/{target}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		name, target := r.PathValue("profile"), r.PathValue("target")
		p, ok := a.profiles[name]
		provided := r.URL.Query().Get("token")
		if header, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); bearer {
			provided = header
		}
		want := p.token()
		expectedHash, providedHash := sha256.Sum256([]byte(want)), sha256.Sum256([]byte(provided))
		if !ok || targetType(target) == "" || len(want) < 24 || subtle.ConstantTimeCompare(expectedHash[:], providedHash[:]) != 1 {
			http.NotFound(w, r)
			return
		}
		result, err := a.render(r.Context(), name, target)
		if err != nil {
			slog.Error("subscription generation failed", "profile", name, "target", target, "error", err)
			http.Error(w, "unable to generate subscription", http.StatusBadGateway)
			return
		}
		contentType := "text/plain; charset=utf-8"
		if targetType(target) == "clash" {
			contentType = "application/yaml; charset=utf-8"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Nodesub-Skipped", strconv.Itoa(result.skippedNodes))
		w.Header().Set("X-Nodesub-Skipped-Rules", strconv.Itoa(result.skippedRules))
		w.Write(result.data)
	})
	return mux
}

func (a *app) render(ctx context.Context, name, target string) (conversion, error) {
	p, ok := a.profiles[name]
	if !ok {
		return conversion{}, fmt.Errorf("unknown or missing profile %q", name)
	}
	target = targetType(target)
	if target == "" {
		return conversion{}, errors.New("target must be clash or surge")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	routing, err := a.loadRouting(ctx, p.Rules)
	if err != nil {
		return conversion{}, err
	}
	var nodes []node
	var skipped int
	for i, s := range p.Sources {
		data := []byte(s.Node)
		if s.Node == "" {
			location := s.File
			if s.URL != "" {
				location = s.URL
			}
			data, _, err = a.read(ctx, a.location, location)
			if err != nil {
				return conversion{}, fmt.Errorf("read source %d: %w", i+1, err)
			}
		}
		parsed, ignored, err := parseNodes(data)
		skipped += ignored
		if err != nil {
			return conversion{}, fmt.Errorf("parse source %d: %w", i+1, err)
		}
		for _, n := range parsed {
			n.source, n.sourceID = s.Name, i
			nodes = append(nodes, n)
		}
	}
	return routing.render(ctx, target, nodes, skipped)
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

func (a *app) read(ctx context.Context, base, location string) ([]byte, string, error) {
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
		req.Header.Set("User-Agent", "Clash.Meta (NodesSubManage)")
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
