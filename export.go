package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path"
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

type clashRuleProvider struct {
	Type     string `yaml:"type"`
	Behavior string `yaml:"behavior"`
	Format   string `yaml:"format"`
	URL      string `yaml:"url"`
	Interval int    `yaml:"interval"`
}

type clashConfig struct {
	MixedPort     int                          `yaml:"mixed-port"`
	AllowLAN      bool                         `yaml:"allow-lan"`
	Mode          string                       `yaml:"mode"`
	Proxies       []map[string]any             `yaml:"proxies"`
	ProxyGroups   []map[string]any             `yaml:"proxy-groups"`
	RuleProviders map[string]clashRuleProvider `yaml:"rule-providers,omitempty"`
	Rules         []string                     `yaml:"rules"`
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
	originalNodeNames := map[string]bool{}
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
			excluded[cleanNodeName(n.name())] = true
			continue
		}
		if err != nil {
			return conversion{}, err
		}
		name := cleanNodeName(n.name())
		baseName := name
		for i := 2; groupNames[name] || originalNodeNames[name] || builtinPolicy(name); i++ {
			name = fmt.Sprintf("%s (%d)", baseName, i)
		}
		n.values = maps.Clone(n.values)
		n.values["name"] = name
		originalNodeNames[name] = true
		nodes = append(nodes, n)
		if target == "surge" {
			surgeLines = append(surgeLines, proxy)
		}
	}
	if len(nodes) == 0 {
		return conversion{}, fmt.Errorf("no nodes can be exported to %s (%d skipped)", target, skipped)
	}
	policyNames := make(map[string]string, len(nodes))
	usedNames := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		original := n.name()
		baseName := addNodeFlag(original)
		name := baseName
		for i := 2; groupNames[name] || usedNames[name] || (name != original && originalNodeNames[name]); i++ {
			name = fmt.Sprintf("%s (%d)", baseName, i)
		}
		policyNames[original], policyNames[name] = name, name
		usedNames[name] = true
	}
	groups, err := resolveGroups(ctx, r.groups, nodes, groupNames, excluded, policyNames)
	if err != nil {
		return conversion{}, err
	}
	groups = slices.DeleteFunc(groups, func(g resolvedGroup) bool {
		if len(g.names) != 0 {
			return false
		}
		delete(groupNames, g.name)
		policyNames[g.name] = "DIRECT"
		return true
	})
	defaultPolicy := r.groups[0].name
	if !groupNames[defaultPolicy] {
		defaultPolicy = "DIRECT"
	}
	for i, n := range nodes {
		name := policyNames[n.name()]
		n.values["name"] = name
		if target == "surge" {
			proxy, err := rewriteSurgeProxyChain(surgeLines[i], policyNames)
			if err != nil {
				return conversion{}, err
			}
			surgeLines[i] = name + " = " + proxy
		} else {
			dialer := stringValue(n.values["dialer-proxy"])
			switch name := policyNames[dialer]; name {
			case "DIRECT":
				delete(n.values, "dialer-proxy")
			case "", dialer:
			default:
				n.values["dialer-proxy"] = name
			}
		}
	}
	if target == "surge" {
		if r.surgeBase != "" {
			data, skippedRules, err := renderSurgeWithBase(r, surgeLines, groups, defaultPolicy, groupNames, deletedNames, policyNames)
			if err != nil {
				return conversion{}, err
			}
			return conversion{data: data, skippedNodes: skipped, skippedRules: skippedRules}, nil
		}
		rules, skippedRules, err := renderRules(r.rules, defaultPolicy, target, groupNames, deletedNames, policyNames, true)
		if err != nil {
			return conversion{}, err
		}
		return conversion{data: renderSurge(surgeLines, groups, rules), skippedNodes: skipped, skippedRules: skippedRules}, nil
	}
	if r.clashBase != "" {
		data, skippedRules, err := renderClashWithBase(r, nodes, groups, defaultPolicy, groupNames, deletedNames, policyNames)
		if err != nil {
			return conversion{}, err
		}
		return conversion{data: data, skippedNodes: skipped, skippedRules: skippedRules}, nil
	}
	if !r.enableRuleGen && r.surgeBase != "" {
		providers, rules, skippedRules, err := convertSurgeBaseRulesToClash(r.surgeBase, r.surgeBaseOrigin, defaultPolicy, groupNames, deletedNames, policyNames)
		if err != nil {
			return conversion{}, err
		}
		data, err := renderClash(nodes, groups, providers, rules)
		return conversion{data: data, skippedNodes: skipped, skippedRules: skippedRules}, err
	}
	rules, skippedRules, err := renderRules(r.rules, defaultPolicy, target, groupNames, deletedNames, policyNames, true)
	if err != nil {
		return conversion{}, err
	}
	result := conversion{skippedNodes: skipped, skippedRules: skippedRules}
	result.data, err = renderClash(nodes, groups, nil, rules)
	return result, err
}

func resolveGroups(ctx context.Context, groups []proxyGroup, nodes []node, groupNames, excluded map[string]bool, nodeNames map[string]string) ([]resolvedGroup, error) {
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
				if builtinPolicy(s.literal) || groupNames[s.literal] {
					add(normalizePolicy(s.literal))
				} else if name := nodeNames[s.literal]; name != "" {
					add(name)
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
					add(nodeNames[n.name()])
				}
			}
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
		g := &resolved[i]
		retained := g.names[:0]
		for _, name := range g.names {
			if next, ok := index[name]; ok {
				if err := visit(next); err != nil {
					return err
				}
				if len(resolved[next].names) == 0 {
					continue
				}
			}
			retained = append(retained, name)
		}
		g.names = retained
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

func renderRules(rules []routeRule, defaultPolicy, target string, groupNames, deletedNames map[string]bool, nodeNames map[string]string, appendCatchAll bool) ([]string, int, error) {
	var out []string
	var skipped int
	catchAll := "MATCH"
	if target == "surge" {
		catchAll = "FINAL"
	}
	for i, rule := range rules {
		policy, err := resolveRulePolicy(rule.policy, target, groupNames, deletedNames, nodeNames)
		if err != nil {
			return nil, skipped, fmt.Errorf("rule %d %w", i+1, err)
		}
		if rule.kind == "MATCH" {
			if i != len(rules)-1 {
				return nil, skipped, fmt.Errorf("rule %d: catch-all must be the last rule", i+1)
			}
			line := catchAll + "," + policy
			if target == "surge" && slices.Contains(rule.flags, "dns-failed") {
				line += ",dns-failed"
			}
			return append(out, line), skipped, nil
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
	if appendCatchAll {
		out = append(out, catchAll+","+defaultPolicy)
	}
	return out, skipped, nil
}

func renderRuleType(kind, target string) (string, error) {
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-WILDCARD", "IP-CIDR", "IP-CIDR6", "IP-ASN", "GEOIP", "PROCESS-NAME", "SRC-PORT", "IN-PORT", "AND", "OR", "NOT":
		return kind, nil
	case "HOST":
		return "DOMAIN", nil
	case "HOST-SUFFIX":
		return "DOMAIN-SUFFIX", nil
	case "HOST-KEYWORD":
		return "DOMAIN-KEYWORD", nil
	case "IP6-CIDR":
		return "IP-CIDR6", nil
	case "DST-PORT", "DEST-PORT":
		if target == "surge" {
			return "DEST-PORT", nil
		}
		return "DST-PORT", nil
	case "SRC-IP-CIDR", "SRC-IP":
		if target == "surge" {
			return "SRC-IP", nil
		}
		return "SRC-IP-CIDR", nil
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

func renderClash(nodes []node, groups []resolvedGroup, providers map[string]clashRuleProvider, rules []string) ([]byte, error) {
	config := clashConfig{MixedPort: 7890, Mode: "rule", RuleProviders: providers, Rules: rules}
	for _, n := range nodes {
		config.Proxies = append(config.Proxies, n.values)
	}
	config.ProxyGroups = clashProxyGroups(groups)
	return yaml.Marshal(config)
}

func clashProxyGroups(groups []resolvedGroup) []map[string]any {
	out := make([]map[string]any, 0, len(groups))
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
		out = append(out, group)
	}
	return out
}

func renderClashWithBase(r routing, nodes []node, groups []resolvedGroup, defaultPolicy string, groupNames, deletedNames map[string]bool, nodeNames map[string]string) ([]byte, int, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(r.clashBase), &doc); err != nil {
		return nil, 0, fmt.Errorf("parse clash_rule_base YAML: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, 0, errors.New("clash_rule_base must be a YAML mapping")
	}
	root := doc.Content[0]
	proxies := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		proxies = append(proxies, n.values)
	}
	if err := setYAMLMapValue(root, "proxies", proxies); err != nil {
		return nil, 0, err
	}
	deleteYAMLMapKey(root, "Proxy")
	if err := setYAMLMapValue(root, "proxy-groups", clashProxyGroups(groups)); err != nil {
		return nil, 0, err
	}
	deleteYAMLMapKey(root, "Proxy Group")

	var baseRules []string
	if existing := findYAMLMapValue(root, "rules"); existing != nil {
		if err := existing.Decode(&baseRules); err != nil {
			return nil, 0, fmt.Errorf("parse clash_rule_base rules: %w", err)
		}
	} else if existing := findYAMLMapValue(root, "Rule"); existing != nil {
		if err := existing.Decode(&baseRules); err != nil {
			return nil, 0, fmt.Errorf("parse clash_rule_base Rule: %w", err)
		}
	}
	deleteYAMLMapKey(root, "Rule")

	var finalRules []string
	var skipped int
	if !r.enableRuleGen {
		rewritten, err := rewriteClashBaseRules(baseRules, groupNames, deletedNames, nodeNames)
		if err != nil {
			return nil, 0, err
		}
		finalRules = rewritten
		if len(finalRules) == 0 {
			finalRules = []string{"MATCH," + defaultPolicy}
		}
	} else if r.overwriteRules {
		generated, s, err := renderRules(r.rules, defaultPolicy, "clash", groupNames, deletedNames, nodeNames, true)
		if err != nil {
			return nil, s, err
		}
		finalRules, skipped = generated, s
	} else {
		rewritten, err := rewriteClashBaseRules(baseRules, groupNames, deletedNames, nodeNames)
		if err != nil {
			return nil, 0, err
		}
		hasCatchAll := hasClashCatchAll(rewritten)
		if len(r.rules) == 0 {
			finalRules = rewritten
			if len(finalRules) == 0 {
				finalRules = []string{"MATCH," + defaultPolicy}
			}
		} else {
			generated, s, err := renderRules(r.rules, defaultPolicy, "clash", groupNames, deletedNames, nodeNames, !hasCatchAll)
			if err != nil {
				return nil, s, err
			}
			skipped = s
			finalRules = mergeRulesWithCatchAll(rewritten, generated, isClashCatchAll)
		}
	}
	if err := setYAMLMapValue(root, "rules", finalRules); err != nil {
		return nil, skipped, err
	}
	data, err := yaml.Marshal(root)
	return data, skipped, err
}

func findYAMLMapValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func deleteYAMLMapKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

func setYAMLMapValue(mapping *yaml.Node, key string, value any) error {
	var encoded yaml.Node
	if err := encoded.Encode(value); err != nil {
		return err
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = &encoded
			return nil
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &encoded)
	return nil
}

func rewriteClashBaseRules(lines []string, groupNames, deletedNames map[string]bool, nodeNames map[string]string) ([]string, error) {
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		rewritten, err := rewriteRuleLinePolicy(trimmed, "clash", groupNames, deletedNames, nodeNames)
		if err != nil {
			return nil, fmt.Errorf("clash_rule_base rule %d: %w", i+1, err)
		}
		out = append(out, rewritten)
	}
	return out, nil
}

func isClashCatchAll(line string) bool {
	head, _, _ := strings.Cut(strings.TrimSpace(line), ",")
	return strings.EqualFold(strings.TrimSpace(head), "MATCH")
}

func hasClashCatchAll(lines []string) bool {
	return slices.ContainsFunc(lines, isClashCatchAll)
}

func isSurgeCatchAll(line string) bool {
	head, _, _ := strings.Cut(strings.TrimSpace(line), ",")
	return strings.EqualFold(strings.TrimSpace(head), "FINAL")
}

func mergeRulesWithCatchAll(base, generated []string, isCatchAll func(string) bool) []string {
	if len(base) == 0 {
		return generated
	}
	if len(generated) == 0 {
		return base
	}
	baseCatchIdx := -1
	for i, line := range base {
		if isCatchAll(line) {
			baseCatchIdx = i
			break
		}
	}
	genHasCatchAll := isCatchAll(generated[len(generated)-1])
	if baseCatchIdx < 0 {
		return append(slices.Clone(base), generated...)
	}
	if genHasCatchAll {
		// 生成规则自带兜底时，移除底板原有兜底并由生成规则兜底。
		out := append(slices.Clone(base[:baseCatchIdx]), base[baseCatchIdx+1:]...)
		return append(out, generated...)
	}
	out := slices.Clone(base[:baseCatchIdx])
	out = append(out, generated...)
	out = append(out, base[baseCatchIdx:]...)
	return out
}

type surgeSection struct {
	header string
	name   string
	lines  []string
}

func parseSurgeSections(base string) ([]string, []surgeSection) {
	var preamble []string
	var sections []surgeSection
	for _, line := range strings.Split(base, "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) > 2 && strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sections = append(sections, surgeSection{header: trimmed, name: strings.TrimSpace(trimmed[1 : len(trimmed)-1])})
			continue
		}
		if len(sections) == 0 {
			preamble = append(preamble, line)
		} else {
			last := &sections[len(sections)-1]
			last.lines = append(last.lines, line)
		}
	}
	return trimTrailingBlankLines(preamble), sections
}

func trimTrailingBlankLines(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func formatSurgeGroups(groups []resolvedGroup) []string {
	lines := make([]string, 0, len(groups))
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
		lines = append(lines, fmt.Sprintf("%s = %s", g.name, strings.Join(parts, ", ")))
	}
	return lines
}

func renderSurgeWithBase(r routing, proxies []string, groups []resolvedGroup, defaultPolicy string, groupNames, deletedNames map[string]bool, nodeNames map[string]string) ([]byte, int, error) {
	preamble, sections := parseSurgeSections(r.surgeBase)
	groupLines := formatSurgeGroups(groups)

	findSection := func(name string) int {
		for i, sec := range sections {
			if strings.EqualFold(sec.name, name) {
				return i
			}
		}
		return -1
	}

	if idx := findSection("Proxy"); idx >= 0 {
		sections[idx].lines = proxies
	} else {
		insertAt := 0
		if genIdx := findSection("General"); genIdx >= 0 {
			insertAt = genIdx + 1
		}
		sections = slices.Insert(sections, insertAt, surgeSection{header: "[Proxy]", name: "Proxy", lines: proxies})
	}

	if idx := findSection("Proxy Group"); idx >= 0 {
		sections[idx].lines = groupLines
	} else {
		proxyIdx := findSection("Proxy")
		sections = slices.Insert(sections, proxyIdx+1, surgeSection{header: "[Proxy Group]", name: "Proxy Group", lines: groupLines})
	}

	ruleIdx := findSection("Rule")
	var baseRuleLines []string
	if ruleIdx >= 0 {
		baseRuleLines = trimTrailingBlankLines(sections[ruleIdx].lines)
	}
	var finalRuleLines []string
	var skipped int
	if !r.enableRuleGen {
		processed, active, _, err := rewriteSurgeBaseRules(baseRuleLines, groupNames, deletedNames, nodeNames)
		if err != nil {
			return nil, 0, err
		}
		finalRuleLines = processed
		if active == 0 {
			finalRuleLines = append(finalRuleLines, "FINAL,"+defaultPolicy)
		}
	} else if r.overwriteRules {
		generated, s, err := renderRules(r.rules, defaultPolicy, "surge", groupNames, deletedNames, nodeNames, true)
		if err != nil {
			return nil, s, err
		}
		finalRuleLines, skipped = generated, s
	} else {
		processed, active, hasCatchAll, err := rewriteSurgeBaseRules(baseRuleLines, groupNames, deletedNames, nodeNames)
		if err != nil {
			return nil, 0, err
		}
		if len(r.rules) == 0 {
			finalRuleLines = processed
			if active == 0 {
				finalRuleLines = append(finalRuleLines, "FINAL,"+defaultPolicy)
			}
		} else {
			generated, s, err := renderRules(r.rules, defaultPolicy, "surge", groupNames, deletedNames, nodeNames, !hasCatchAll)
			if err != nil {
				return nil, s, err
			}
			skipped = s
			finalRuleLines = mergeRulesWithCatchAll(processed, generated, isSurgeCatchAll)
		}
	}

	if ruleIdx >= 0 {
		sections[ruleIdx].lines = finalRuleLines
	} else {
		groupIdx := findSection("Proxy Group")
		sections = slices.Insert(sections, groupIdx+1, surgeSection{header: "[Rule]", name: "Rule", lines: finalRuleLines})
	}

	var out strings.Builder
	if len(preamble) > 0 {
		out.WriteString(strings.Join(preamble, "\n"))
		out.WriteByte('\n')
	}
	for i, sec := range sections {
		if i > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(sec.header)
		out.WriteByte('\n')
		body := trimTrailingBlankLines(sec.lines)
		if len(body) > 0 {
			out.WriteString(strings.Join(body, "\n"))
			out.WriteByte('\n')
		}
	}
	return []byte(out.String()), skipped, nil
}

func isCommentOrBlank(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "//")
}

func rewriteSurgeBaseRules(lines []string, groupNames, deletedNames map[string]bool, nodeNames map[string]string) ([]string, int, bool, error) {
	out := make([]string, 0, len(lines))
	active := 0
	hasCatchAll := false
	for i, line := range lines {
		if isCommentOrBlank(line) {
			out = append(out, line)
			continue
		}
		rewritten, err := rewriteRuleLinePolicy(strings.TrimSpace(line), "surge", groupNames, deletedNames, nodeNames)
		if err != nil {
			return nil, active, hasCatchAll, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
		}
		active++
		if isSurgeCatchAll(rewritten) {
			hasCatchAll = true
		}
		out = append(out, rewritten)
	}
	return out, active, hasCatchAll, nil
}

func rewriteRuleLinePolicy(line, target string, groupNames, deletedNames map[string]bool, nodeNames map[string]string) (string, error) {
	head, _, _ := strings.Cut(line, ",")
	kind := strings.ToUpper(strings.TrimSpace(head))
	parts, err := splitFields(line, kind == "AND" || kind == "OR" || kind == "NOT")
	if err != nil || len(parts) < 2 {
		return "", errors.New("invalid rule syntax")
	}
	policyIdx := 2
	if kind == "FINAL" || kind == "MATCH" {
		policyIdx = 1
	}
	if len(parts) <= policyIdx {
		return "", errors.New("rule missing policy")
	}
	policy, err := resolveRulePolicy(parts[policyIdx], target, groupNames, deletedNames, nodeNames)
	if err != nil {
		return "", err
	}
	if policy == parts[policyIdx] {
		return line, nil
	}
	parts[policyIdx] = policy
	return strings.Join(parts, ","), nil
}

func resolveRulePolicy(policy, target string, groupNames, deletedNames map[string]bool, nodeNames map[string]string) (string, error) {
	policy = strings.TrimSpace(policy)
	if groupNames[policy] || builtinPolicy(policy) {
		return normalizePolicyForTarget(policy, target), nil
	}
	if name := nodeNames[policy]; name != "" {
		return name, nil
	}
	if deletedNames[policy] {
		return "REJECT", nil
	}
	return "", fmt.Errorf("references unknown policy %q", policy)
}

func convertSurgeBaseRulesToClash(surgeBase, baseOrigin, defaultPolicy string, groupNames, deletedNames map[string]bool, nodeNames map[string]string) (map[string]clashRuleProvider, []string, int, error) {
	_, sections := parseSurgeSections(surgeBase)
	var ruleLines []string
	for _, sec := range sections {
		if strings.EqualFold(sec.name, "Rule") {
			ruleLines = sec.lines
			break
		}
	}
	providers := make(map[string]clashRuleProvider)
	providerKeys := make(map[string]string)
	usedNames := make(map[string]bool)
	var rules []string
	var skipped int
	hasMatch := false

	registerProvider := func(behavior, rawRef string) (string, error) {
		resolved, err := resolveRuleProviderURL(baseOrigin, rawRef)
		if err != nil {
			return "", err
		}
		dedupeKey := behavior + "\x00" + resolved
		if existing, ok := providerKeys[dedupeKey]; ok {
			return existing, nil
		}
		name := uniqueProviderName(resolved, usedNames)
		usedNames[name] = true
		providerKeys[dedupeKey] = name
		providers[name] = clashRuleProvider{
			Type:     "http",
			Behavior: behavior,
			Format:   "text",
			URL:      resolved,
			Interval: 86400,
		}
		return name, nil
	}

	for i, rawLine := range ruleLines {
		if isCommentOrBlank(rawLine) {
			continue
		}
		line := strings.TrimSpace(stripComment(rawLine))
		if line == "" {
			continue
		}
		head, _, _ := strings.Cut(line, ",")
		kind := strings.ToUpper(strings.TrimSpace(head))
		parts, err := splitFields(line, kind == "AND" || kind == "OR" || kind == "NOT")
		if err != nil || len(parts) < 2 {
			return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: invalid rule syntax", i+1)
		}
		switch kind {
		case "FINAL", "MATCH":
			policy, err := resolveRulePolicy(parts[1], "clash", groupNames, deletedNames, nodeNames)
			if err != nil {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
			}
			rules = append(rules, "MATCH,"+policy)
			hasMatch = true
		case "RULE-SET", "DOMAIN-SET":
			if len(parts) < 3 {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %s requires url and policy", i+1, kind)
			}
			policy, err := resolveRulePolicy(parts[2], "clash", groupNames, deletedNames, nodeNames)
			if err != nil {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
			}
			behavior := "classical"
			if kind == "DOMAIN-SET" {
				behavior = "domain"
			}
			providerName, err := registerProvider(behavior, parts[1])
			if err != nil {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
			}
			outParts := []string{"RULE-SET", providerName, policy}
			for _, flag := range parts[3:] {
				if strings.EqualFold(flag, "no-resolve") {
					outParts = append(outParts, "no-resolve")
				}
			}
			rules = append(rules, strings.Join(outParts, ","))
		case "AND", "OR", "NOT":
			if len(parts) < 3 {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %s requires condition and policy", i+1, kind)
			}
			policy, err := resolveRulePolicy(parts[2], "clash", groupNames, deletedNames, nodeNames)
			if err != nil {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
			}
			convertedExpr, err := convertSurgeLogicExprToClash(parts[1])
			if errors.Is(err, unsupportedRule) {
				skipped++
				continue
			}
			if err != nil {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
			}
			outParts := []string{kind, convertedExpr, policy}
			for _, flag := range parts[3:] {
				if strings.EqualFold(flag, "no-resolve") {
					outParts = append(outParts, "no-resolve")
				}
			}
			rules = append(rules, strings.Join(outParts, ","))
		default:
			if len(parts) < 3 {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: rule missing policy", i+1)
			}
			policy, err := resolveRulePolicy(parts[2], "clash", groupNames, deletedNames, nodeNames)
			if err != nil {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
			}
			mappedKind, mappedVal, err := convertSurgeRuleAtomToClash(kind, parts[1])
			if errors.Is(err, unsupportedRule) {
				skipped++
				continue
			}
			if err != nil {
				return nil, nil, skipped, fmt.Errorf("surge_rule_base rule line %d: %w", i+1, err)
			}
			flags := parts[3:]
			if slices.ContainsFunc(flags, func(f string) bool { return strings.EqualFold(f, "extended-matching") }) {
				skipped++
				continue
			}
			outParts := []string{mappedKind, mappedVal, policy}
			outParts = append(outParts, flags...)
			rules = append(rules, strings.Join(outParts, ","))
		}
	}
	if !hasMatch {
		rules = append(rules, "MATCH,"+defaultPolicy)
	}
	if len(providers) == 0 {
		providers = nil
	}
	return providers, rules, skipped, nil
}

func convertSurgeRuleAtomToClash(kind, value string) (string, string, error) {
	kind = strings.ToUpper(strings.TrimSpace(kind))
	value = strings.TrimSpace(value)
	if kind == "PROTOCOL" {
		if strings.EqualFold(value, "UDP") || strings.EqualFold(value, "TCP") {
			return "NETWORK", strings.ToUpper(value), nil
		}
		return "", "", unsupportedRule
	}
	mapped, err := renderRuleType(kind, "clash")
	if err != nil {
		return "", "", err
	}
	return mapped, value, nil
}

func convertSurgeLogicExprToClash(expr string) (string, error) {
	expr = strings.TrimSpace(expr)
	if !strings.HasPrefix(expr, "(") || !strings.HasSuffix(expr, ")") {
		return "", errors.New("logical rule condition must be enclosed in parentheses")
	}
	clauses, err := splitFields(expr[1:len(expr)-1], true)
	if err != nil || len(clauses) == 0 {
		return "", errors.New("invalid logical rule condition")
	}
	converted := make([]string, 0, len(clauses))
	for _, clause := range clauses {
		clause = strings.TrimSpace(clause)
		if !strings.HasPrefix(clause, "(") || !strings.HasSuffix(clause, ")") {
			return "", errors.New("logical rule sub-clause must be enclosed in parentheses")
		}
		inner := strings.TrimSpace(clause[1 : len(clause)-1])
		head, _, _ := strings.Cut(inner, ",")
		kind := strings.ToUpper(strings.TrimSpace(head))
		parts, err := splitFields(inner, kind == "AND" || kind == "OR" || kind == "NOT")
		if err != nil || len(parts) < 2 {
			return "", errors.New("invalid logical rule sub-clause")
		}
		if kind == "AND" || kind == "OR" || kind == "NOT" {
			if len(parts) != 2 {
				return "", errors.New("nested logical rule requires one condition list")
			}
			nested, err := convertSurgeLogicExprToClash(parts[1])
			if err != nil {
				return "", err
			}
			converted = append(converted, "("+kind+","+nested+")")
			continue
		}
		mappedKind, mappedVal, err := convertSurgeRuleAtomToClash(kind, parts[1])
		if err != nil {
			return "", err
		}
		outParts := []string{mappedKind, mappedVal}
		outParts = append(outParts, parts[2:]...)
		converted = append(converted, "("+strings.Join(outParts, ",")+")")
	}
	return "(" + strings.Join(converted, ",") + ")", nil
}

func resolveRuleProviderURL(baseOrigin, rawRef string) (string, error) {
	ref, err := url.Parse(strings.TrimSpace(rawRef))
	if err != nil {
		return "", errors.New("invalid rule-set URL")
	}
	if !httpURL(ref) && baseOrigin != "" {
		if origin, err := url.Parse(baseOrigin); err == nil && httpURL(origin) {
			ref = origin.ResolveReference(ref)
		}
	}
	if !httpURL(ref) {
		return "", fmt.Errorf("Clash rule-provider requires an HTTP or HTTPS URL, got %q", rawRef)
	}
	return ref.String(), nil
}

func uniqueProviderName(rawURL string, used map[string]bool) string {
	base := "ruleset"
	if parsed, err := url.Parse(rawURL); err == nil {
		file := path.Base(parsed.Path)
		if ext := path.Ext(file); ext != "" && len(ext) < len(file) {
			file = strings.TrimSuffix(file, ext)
		}
		var b strings.Builder
		for _, r := range file {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
				b.WriteRune(r)
			} else if b.Len() > 0 {
				b.WriteByte('_')
			}
		}
		if cleaned := strings.Trim(b.String(), "_-"); cleaned != "" {
			base = cleaned
		}
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if !used[candidate] {
			return candidate
		}
	}
}

func renderSurge(proxies []string, groups []resolvedGroup, rules []string) []byte {
	var out strings.Builder
	out.WriteString("[General]\n\n[Proxy]\n")
	out.WriteString(strings.Join(proxies, "\n"))
	out.WriteString("\n\n[Proxy Group]\n")
	out.WriteString(strings.Join(formatSurgeGroups(groups), "\n"))
	out.WriteString("\n\n[Rule]\n")
	out.WriteString(strings.Join(rules, "\n"))
	out.WriteByte('\n')
	return []byte(out.String())
}

func builtinPolicy(name string) bool {
	switch strings.ToUpper(name) {
	case "DIRECT", "REJECT", "REJECT-DROP", "REJECT-NO-DROP", "REJECT-TINYGIF":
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

func normalizePolicyForTarget(name, target string) string {
	upper := strings.ToUpper(name)
	if target == "clash" && (upper == "REJECT-NO-DROP" || upper == "REJECT-TINYGIF") {
		return "REJECT"
	}
	return normalizePolicy(name)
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
