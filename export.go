package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

type resolvedGroup struct {
	proxyGroup
	names []string
}

type conversion struct {
	data         []byte
	skippedNodes int
	skippedRules int
}

var unsupportedRule = errors.New("rule unavailable on the target client")

type clashConfig struct {
	MixedPort   int              `yaml:"mixed-port"`
	AllowLAN    bool             `yaml:"allow-lan"`
	Mode        string           `yaml:"mode"`
	Proxies     []map[string]any `yaml:"proxies"`
	ProxyGroups []map[string]any `yaml:"proxy-groups"`
	Rules       []string         `yaml:"rules"`
}

func (r routing) render(ctx context.Context, target string, input []node, skipped int, deletedNames map[string]bool) (conversion, error) {
	if len(r.groups) == 0 {
		r.groups = []proxyGroup{{name: "Proxy", kind: "select", selectors: []selector{{}, {literal: "DIRECT"}}}}
	}
	groupNames := make(map[string]bool, len(r.groups))
	for _, g := range r.groups {
		if groupNames[g.name] {
			return conversion{}, fmt.Errorf("duplicate policy group %q", g.name)
		}
		groupNames[g.name] = true
	}
	var nodes []node
	var surgeLines []string
	nodeNames := map[string]bool{}
	excluded := map[string]bool{}
	for name := range deletedNames {
		excluded[name] = true
	}
	for _, n := range input {
		if err := ctx.Err(); err != nil {
			return conversion{}, err
		}
		var proxy string
		var err error
		if target == "surge" {
			proxy, err = surgeProxy(n)
		} else {
			err = n.clashError
		}
		if errors.Is(err, unsupportedNode) {
			skipped++
			excluded[n.name()] = true
			continue
		}
		if err != nil {
			return conversion{}, err
		}
		name := cleanNodeName(n.name())
		baseName := name
		for i := 2; groupNames[name] || nodeNames[name] || builtinPolicy(name); i++ {
			name = fmt.Sprintf("%s (%d)", baseName, i)
		}
		n.values["name"] = name
		nodeNames[name] = true
		nodes = append(nodes, n)
		if target == "surge" {
			surgeLines = append(surgeLines, name+" = "+proxy)
		}
	}
	if len(nodes) == 0 {
		return conversion{}, fmt.Errorf("no nodes can be exported to %s (%d skipped)", target, skipped)
	}
	groups, err := resolveGroups(ctx, r.groups, nodes, groupNames, nodeNames, excluded)
	if err != nil {
		return conversion{}, err
	}
	rules, skippedRules, err := renderRules(r.rules, groups[0].name, target, groupNames, nodeNames, deletedNames)
	if err != nil {
		return conversion{}, err
	}
	result := conversion{skippedNodes: skipped, skippedRules: skippedRules}
	if target == "surge" {
		result.data = renderSurge(surgeLines, groups, rules)
		return result, nil
	}
	result.data, err = renderClash(nodes, groups, rules)
	return result, err
}

func resolveGroups(ctx context.Context, groups []proxyGroup, nodes []node, groupNames, nodeNames, excluded map[string]bool) ([]resolvedGroup, error) {
	var resolved []resolvedGroup
	index := make(map[string]int, len(groups))
	for i, g := range groups {
		index[g.name] = i
		var names []string
		seen := map[string]bool{}
		add := func(name string) {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		for _, s := range g.selectors {
			if s.literal != "" {
				if builtinPolicy(s.literal) || groupNames[s.literal] || nodeNames[s.literal] {
					add(normalizePolicy(s.literal))
				} else if !excluded[s.literal] {
					return nil, fmt.Errorf("group %q references unknown policy %q", g.name, s.literal)
				}
				continue
			}
			for _, n := range nodes {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				match, err := s.matches(n)
				if err != nil {
					return nil, fmt.Errorf("group %q regular expression failed: %w", g.name, err)
				}
				if match {
					add(n.name())
				}
			}
		}
		if len(names) == 0 {
			add("DIRECT")
		}
		resolved = append(resolved, resolvedGroup{proxyGroup: g, names: names})
	}
	visiting, visited := make([]bool, len(resolved)), make([]bool, len(resolved))
	var visit func(int) error
	visit = func(i int) error {
		if visited[i] {
			return nil
		}
		if visiting[i] {
			return fmt.Errorf("policy group cycle at %q", resolved[i].name)
		}
		visiting[i] = true
		for _, name := range resolved[i].names {
			if next, ok := index[name]; ok {
				if err := visit(next); err != nil {
					return err
				}
			}
		}
		visiting[i], visited[i] = false, true
		return nil
	}
	for i := range resolved {
		if err := visit(i); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

func renderRules(rules []routeRule, defaultPolicy, target string, groupNames, nodeNames, deletedNames map[string]bool) ([]string, int, error) {
	var out []string
	var skipped int
	catchAll := "MATCH"
	if target == "surge" {
		catchAll = "FINAL"
	}
	for i, rule := range rules {
		if !groupNames[rule.policy] && !nodeNames[rule.policy] && !builtinPolicy(rule.policy) {
			if !deletedNames[rule.policy] {
				return nil, skipped, fmt.Errorf("rule %d references unknown policy %q", i+1, rule.policy)
			}
			rule.policy = "REJECT"
		}
		policy := normalizePolicy(rule.policy)
		if rule.kind == "MATCH" {
			if i != len(rules)-1 {
				return nil, skipped, fmt.Errorf("rule %d: catch-all must be the last rule", i+1)
			}
			return append(out, catchAll+","+policy), skipped, nil
		}
		kind, err := renderRuleType(rule.kind, target)
		if errors.Is(err, unsupportedRule) || (target == "clash" && slices.Contains(rule.flags, "extended-matching")) {
			skipped++
			continue
		}
		if err != nil {
			return nil, skipped, fmt.Errorf("rule %d: %w", i+1, err)
		}
		parts := []string{kind, rule.value, policy}
		parts = append(parts, rule.flags...)
		out = append(out, strings.Join(parts, ","))
	}
	return append(out, catchAll+","+defaultPolicy), skipped, nil
}

func renderRuleType(kind, target string) (string, error) {
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-WILDCARD", "IP-CIDR", "IP-CIDR6", "IP-ASN", "GEOIP", "PROCESS-NAME", "SRC-PORT", "IN-PORT", "AND", "OR", "NOT":
		return kind, nil
	case "DST-PORT":
		if target == "surge" {
			return "DEST-PORT", nil
		}
		return kind, nil
	case "SRC-IP-CIDR":
		if target == "surge" {
			return "SRC-IP", nil
		}
		return kind, nil
	case "SRC-IP":
		return renderRuleType("SRC-IP-CIDR", target)
	case "GEOSITE", "DOMAIN-REGEX", "PROCESS-PATH", "NETWORK", "DSCP":
		if target == "clash" {
			return kind, nil
		}
	case "URL-REGEX", "USER-AGENT", "SUBNET", "PROTOCOL", "IN-ADDR":
		if target == "surge" {
			return kind, nil
		}
	default:
		return "", fmt.Errorf("unknown rule type %q", kind)
	}
	return "", unsupportedRule
}

func renderClash(nodes []node, groups []resolvedGroup, rules []string) ([]byte, error) {
	config := clashConfig{MixedPort: 7890, Mode: "rule", Rules: rules}
	for _, n := range nodes {
		config.Proxies = append(config.Proxies, n.values)
	}
	for _, g := range groups {
		group := map[string]any{"name": g.name, "type": g.kind, "proxies": g.names}
		if g.kind != "select" {
			group["url"], group["interval"] = g.url, g.interval
			if g.timeout > 0 {
				group["timeout"] = g.timeout * 1000
			}
			if g.kind == "url-test" && g.tolerance > 0 {
				group["tolerance"] = g.tolerance
			}
		}
		config.ProxyGroups = append(config.ProxyGroups, group)
	}
	return yaml.Marshal(config)
}

func renderSurge(proxies []string, groups []resolvedGroup, rules []string) []byte {
	var out strings.Builder
	out.WriteString("[General]\n\n[Proxy]\n")
	out.WriteString(strings.Join(proxies, "\n"))
	out.WriteString("\n\n[Proxy Group]\n")
	for _, g := range groups {
		parts := append([]string{g.kind}, g.names...)
		if g.kind != "select" {
			u, _ := quoteSurge(g.url)
			parts = append(parts, "url="+u, "interval="+strconv.Itoa(g.interval))
			if g.timeout > 0 {
				parts = append(parts, "timeout="+strconv.Itoa(g.timeout))
			}
			if g.kind == "url-test" && g.tolerance > 0 {
				parts = append(parts, "tolerance="+strconv.Itoa(g.tolerance))
			}
		}
		fmt.Fprintf(&out, "%s = %s\n", g.name, strings.Join(parts, ", "))
	}
	out.WriteString("\n[Rule]\n")
	out.WriteString(strings.Join(rules, "\n"))
	out.WriteByte('\n')
	return []byte(out.String())
}

func builtinPolicy(name string) bool {
	switch strings.ToUpper(name) {
	case "DIRECT", "REJECT", "REJECT-DROP":
		return true
	default:
		return false
	}
}

func normalizePolicy(name string) string {
	if builtinPolicy(name) {
		return strings.ToUpper(name)
	}
	return name
}

func validPolicyName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && !strings.ContainsAny(name, ",=\r\n\x00\"\\") &&
		!strings.HasPrefix(name, "[") && stripComment(name) == name
}

func cleanNodeName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(",=\"\\", r) {
			return ' '
		}
		return r
	}, name))
	name = strings.ReplaceAll(name, " #", "#")
	name = strings.ReplaceAll(name, " ;", ";")
	name = strings.ReplaceAll(name, " //", "//")
	if name == "" {
		return "Node"
	}
	if !validPolicyName(name) {
		name = "Node " + strings.TrimLeft(name, "[#;/")
	}
	return strings.TrimSpace(name)
}
