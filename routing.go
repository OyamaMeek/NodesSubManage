package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	"go.yaml.in/yaml/v3"
	"gopkg.in/ini.v1"
)

type routing struct {
	groups          []proxyGroup
	rules           []routeRule
	enableRuleGen   bool
	overwriteRules  bool
	surgeBase       string
	surgeBaseOrigin string
	clashBase       string
	clashBaseOrigin string
}

type proxyGroup struct {
	name, kind, url              string
	interval, timeout, tolerance int
	selectors                    []selector
}

type selector struct {
	literal, field string
	pattern        *regexp2.Regexp
	ranges         []sourceRange
}

type sourceRange struct {
	first, last int
	exclude     bool
}

type routeRule struct {
	kind, value, policy string
	flags               []string
}

type iniEntry struct {
	value, origin string
}

func (a *app) loadRouting(ctx context.Context, location, target string) (routing, error) {
	if location == "" {
		return routing{enableRuleGen: true}, nil
	}
	data, origin, err := a.read(ctx, a.location, location)
	if err != nil {
		return routing{}, fmt.Errorf("read routing INI: %w", err)
	}
	config, err := ini.LoadSources(ini.LoadOptions{
		InsensitiveSections: true, AllowShadows: true, AllowDuplicateShadowValues: true,
		KeyValueDelimiters: "=", IgnoreInlineComment: true, IgnoreContinuation: true,
		PreserveSurroundedQuote: true,
	}, data)
	if err != nil {
		return routing{}, errors.New("invalid Subconverter INI syntax")
	}
	groupSection, err := config.GetSection("custom")
	ruleSection := groupSection
	baseSection := groupSection
	enabledKey := "enable_rule_generator"
	if err != nil {
		groupSection = routingSection(config, "proxy_groups", "clash_proxy_group", "proxy_group")
		ruleSection = routingSection(config, "rulesets", "ruleset")
		baseSection = routingSection(config, "common")
		if ruleSection.Name() != ini.DefaultSection {
			enabledKey = "enabled"
		}
	}
	result := routing{enableRuleGen: true}
	groups, err := a.expandEntries(ctx, origin, iniEntries(groupSection, "custom_proxy_group"), 0)
	if err != nil {
		return routing{}, fmt.Errorf("read custom_proxy_group: %w", err)
	}
	for i, entry := range groups {
		group, err := parseGroup(entry.value)
		if err != nil {
			return routing{}, fmt.Errorf("custom_proxy_group %d: %w", i+1, err)
		}
		result.groups = append(result.groups, group)
	}
	for _, key := range []string{enabledKey, "overwrite_original_rules"} {
		if setting, ok := iniKey(ruleSection, key); ok {
			value, err := strconv.ParseBool(strings.TrimSpace(stripComment(setting.String())))
			if err != nil {
				return routing{}, fmt.Errorf("%s needs a boolean", key)
			}
			if key == enabledKey {
				result.enableRuleGen = value
			} else {
				result.overwriteRules = value
			}
		}
	}
	templateVars, templateVarsLower := loadTemplateVars(config)
	surgeBaseRef := iniValue(baseSection, "surge_rule_base")
	clashBaseRef := iniValue(baseSection, "clash_rule_base")
	if target == "clash" && clashBaseRef != "" {
		rendered, baseOrigin, err := a.loadRuleBase(ctx, origin, clashBaseRef, templateVars, templateVarsLower)
		if err != nil {
			return routing{}, fmt.Errorf("clash_rule_base: %w", err)
		}
		result.clashBase, result.clashBaseOrigin = rendered, baseOrigin
	}
	if surgeBaseRef != "" && (target == "surge" || (target == "clash" && clashBaseRef == "" && !result.enableRuleGen)) {
		rendered, baseOrigin, err := a.loadRuleBase(ctx, origin, surgeBaseRef, templateVars, templateVarsLower)
		if err != nil {
			return routing{}, fmt.Errorf("surge_rule_base: %w", err)
		}
		result.surgeBase, result.surgeBaseOrigin = rendered, baseOrigin
	}
	if !result.enableRuleGen {
		return result, nil
	}
	entries := iniEntries(ruleSection, "ruleset")
	if len(entries) == 0 {
		entries = iniEntries(ruleSection, "surge_ruleset")
	}
	rules, err := a.expandEntries(ctx, origin, entries, 0)
	if err != nil {
		return routing{}, fmt.Errorf("read ruleset entries: %w", err)
	}
	for i, entry := range rules {
		parsed, err := a.loadRuleSet(ctx, entry)
		if err != nil {
			return routing{}, fmt.Errorf("ruleset %d: %w", i+1, err)
		}
		result.rules = append(result.rules, parsed...)
	}
	return result, nil
}

func routingSection(config *ini.File, names ...string) *ini.Section {
	for _, name := range names {
		if section, err := config.GetSection(name); err == nil {
			return section
		}
	}
	return config.Section(ini.DefaultSection)
}

func iniKey(section *ini.Section, key string) (*ini.Key, bool) {
	for _, entry := range section.Keys() {
		if strings.EqualFold(entry.Name(), key) {
			return entry, true
		}
	}
	return nil, false
}

func iniValue(section *ini.Section, key string) string {
	if entry, ok := iniKey(section, key); ok {
		return strings.TrimSpace(stripComment(entry.String()))
	}
	return ""
}

func iniEntries(section *ini.Section, key string) []string {
	var out []string
	for _, entry := range section.Keys() {
		if strings.EqualFold(entry.Name(), key) {
			out = append(out, entry.ValueWithShadows()...)
		}
	}
	return out
}

func loadTemplateVars(config *ini.File) (map[string]string, map[string]string) {
	vars := map[string]string{"clash.new_field_name": "true"}
	lower := map[string]string{"clash.new_field_name": "true"}
	if section, err := config.GetSection("template"); err == nil {
		for _, entry := range section.Keys() {
			name := strings.TrimSpace(entry.Name())
			value := strings.TrimSpace(entry.String())
			vars[name] = value
			lower[strings.ToLower(name)] = value
		}
	}
	return vars, lower
}

func (a *app) loadRuleBase(ctx context.Context, origin, ref string, vars, lowerVars map[string]string) (string, string, error) {
	data, baseOrigin, err := a.read(ctx, origin, ref)
	if err != nil {
		return "", "", err
	}
	rendered, err := renderTemplate(string(data), vars, lowerVars)
	if err != nil {
		return "", "", err
	}
	return rendered, baseOrigin, nil
}

func renderTemplate(input string, vars, lowerVars map[string]string) (string, error) {
	normalized := strings.TrimPrefix(strings.ReplaceAll(strings.ReplaceAll(input, "\r\n", "\n"), "\r", "\n"), "\ufeff")
	var out strings.Builder
	out.Grow(len(normalized))
	for i := 0; i < len(normalized); {
		start := strings.Index(normalized[i:], "{{")
		if start < 0 {
			out.WriteString(normalized[i:])
			break
		}
		out.WriteString(normalized[i : i+start])
		exprStart := i + start + 2
		end := strings.Index(normalized[exprStart:], "}}")
		if end < 0 {
			return "", errors.New("unclosed template expression")
		}
		expr := strings.TrimSpace(normalized[exprStart : exprStart+end])
		value, err := evalTemplateExpr(expr, vars, lowerVars)
		if err != nil {
			return "", err
		}
		out.WriteString(value)
		i = exprStart + end + 2
	}
	return out.String(), nil
}

func evalTemplateExpr(expr string, vars, lowerVars map[string]string) (string, error) {
	if name, ok := strings.CutPrefix(expr, "local."); ok {
		name = strings.TrimSpace(name)
		if val, found := lookupTemplateVar(name, vars, lowerVars); found {
			return val, nil
		}
		return "", fmt.Errorf("undefined template variable %q", expr)
	}
	if body, ok := strings.CutPrefix(expr, "default("); ok && strings.HasSuffix(body, ")") {
		inner := strings.TrimSpace(body[:len(body)-1])
		args, err := splitFields(inner, false)
		if err != nil || len(args) != 2 {
			return "", fmt.Errorf("invalid default() expression %q", expr)
		}
		fallback, err := unquoteTemplateLiteral(args[1])
		if err != nil {
			return "", fmt.Errorf("invalid default() fallback in %q", expr)
		}
		if name, ok := strings.CutPrefix(args[0], "local."); ok {
			if val, found := lookupTemplateVar(strings.TrimSpace(name), vars, lowerVars); found {
				return val, nil
			}
			return fallback, nil
		}
		if strings.HasPrefix(args[0], "global.") || strings.HasPrefix(args[0], "request.") {
			return fallback, nil
		}
	}
	return "", fmt.Errorf("unsupported template expression %q", expr)
}

func lookupTemplateVar(name string, vars, lowerVars map[string]string) (string, bool) {
	if val, ok := vars[name]; ok {
		return val, true
	}
	val, ok := lowerVars[strings.ToLower(name)]
	return val, ok
}

func unquoteTemplateLiteral(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		return strconv.Unquote(value)
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1], nil
	}
	return "", errors.New("expected quoted string literal")
}

func (a *app) expandEntries(ctx context.Context, origin string, values []string, depth int) ([]iniEntry, error) {
	if depth > 8 {
		return nil, errors.New("maximum INI import depth exceeded")
	}
	var out []iniEntry
	for _, value := range values {
		value = strings.TrimSpace(stripComment(value))
		if ref, ok := strings.CutPrefix(value, "!!import:"); ok {
			data, importedOrigin, err := a.read(ctx, origin, strings.TrimSpace(ref))
			if err != nil {
				return nil, err
			}
			lines := dataLines(data)
			for i, line := range lines {
				if key, body, ok := strings.Cut(line, "="); ok && (key == "ruleset" || key == "surge_ruleset" || key == "custom_proxy_group") {
					lines[i] = body
				}
			}
			entries, err := a.expandEntries(ctx, importedOrigin, lines, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, entries...)
		} else if value != "" {
			out = append(out, iniEntry{value, origin})
		}
	}
	return out, nil
}

func parseGroup(value string) (proxyGroup, error) {
	parts := strings.Split(value, "`")
	if len(parts) < 3 {
		return proxyGroup{}, errors.New("expected name, group type, and selectors")
	}
	group := proxyGroup{name: strings.TrimSpace(parts[0]), kind: strings.TrimSpace(parts[1])}
	if !validPolicyName(group.name) || builtinPolicy(group.name) {
		return proxyGroup{}, fmt.Errorf("invalid group name %q", group.name)
	}
	selectors := parts[2:]
	switch group.kind {
	case "select":
	case "url-test", "fallback", "load-balance":
		if len(selectors) < 3 {
			return proxyGroup{}, errors.New("testing group needs selectors, a test URL, and an interval")
		}
		group.url = strings.TrimSpace(selectors[len(selectors)-2])
		u, err := url.Parse(group.url)
		if err != nil || !httpURL(u) {
			return proxyGroup{}, errors.New("invalid test URL")
		}
		timing := strings.Split(selectors[len(selectors)-1], ",")
		if len(timing) > 3 {
			return proxyGroup{}, errors.New("expected interval[,timeout][,tolerance]")
		}
		for i, item := range timing {
			item = strings.TrimSpace(item)
			if i != 0 && item == "" {
				continue
			}
			n, err := strconv.Atoi(item)
			if err != nil || n < 0 || n > 1_000_000 || (i == 0 && n == 0) {
				return proxyGroup{}, errors.New("invalid group interval, timeout, or tolerance")
			}
			*[]*int{&group.interval, &group.timeout, &group.tolerance}[i] = n
		}
		selectors = selectors[:len(selectors)-2]
	default:
		return proxyGroup{}, fmt.Errorf("unsupported group type %q", group.kind)
	}
	for _, item := range selectors {
		selector, err := parseSelector(strings.TrimSpace(item))
		if err != nil {
			return proxyGroup{}, err
		}
		group.selectors = append(group.selectors, selector)
	}
	return group, nil
}

func parseSelector(value string) (selector, error) {
	if literal, ok := strings.CutPrefix(value, "[]"); ok {
		if !validPolicyName(literal) {
			return selector{}, errors.New("invalid policy reference")
		}
		return selector{literal: literal}, nil
	}
	var selector selector
	if body, ok := strings.CutPrefix(value, "!!GROUP="); ok {
		selector.field, value, _ = strings.Cut(body, "!!")
		if selector.field == "" {
			return selector, errors.New("empty !!GROUP selector")
		}
	} else if body, ok := strings.CutPrefix(value, "!!GROUPID="); ok {
		var expr string
		expr, value, _ = strings.Cut(body, "!!")
		var err error
		selector.ranges, err = parseSourceRanges(expr)
		if err != nil {
			return selector, err
		}
	} else if strings.HasPrefix(value, "!!") || strings.HasPrefix(value, "script:") {
		return selector, errors.New("unsupported group selector")
	}
	if value != "" {
		pattern, err := regexp2.Compile(value, regexp2.None)
		if err != nil {
			return selector, fmt.Errorf("invalid group regular expression: %w", err)
		}
		pattern.MatchTimeout = 100 * time.Millisecond
		selector.pattern = pattern
	}
	return selector, nil
}

func parseSourceRanges(value string) ([]sourceRange, error) {
	var ranges []sourceRange
	for _, expr := range strings.Split(value, ",") {
		expr, exclude := strings.CutPrefix(strings.TrimSpace(expr), "!")
		r := sourceRange{exclude: exclude}
		first, last, hasRange := strings.Cut(expr, "-")
		openEnd := strings.HasSuffix(first, "+")
		var err error
		r.first, err = strconv.Atoi(strings.TrimSuffix(first, "+"))
		if err != nil || r.first < 0 || (openEnd && hasRange) {
			return nil, errors.New("invalid !!GROUPID range")
		}
		r.last = r.first
		switch {
		case openEnd:
			r.last = int(^uint(0) >> 1)
		case hasRange && last == "":
			r.first, r.last = 0, r.first
		case hasRange:
			r.last, err = strconv.Atoi(last)
			if err != nil || r.last < r.first {
				return nil, errors.New("invalid !!GROUPID range")
			}
		}
		ranges = append(ranges, r)
	}
	return ranges, nil
}

func (s selector) matches(n node) (bool, error) {
	if s.field != "" && s.field != n.source {
		return false, nil
	}
	if len(s.ranges) > 0 {
		matches, includes := false, false
		for _, r := range s.ranges {
			in := n.sourceID >= r.first && n.sourceID <= r.last
			if r.exclude && in {
				return false, nil
			}
			if !r.exclude {
				includes = true
				matches = matches || in
			}
		}
		if includes && !matches {
			return false, nil
		}
	}
	if s.pattern != nil {
		return s.pattern.MatchString(n.name())
	}
	return true, nil
}

func (a *app) loadRuleSet(ctx context.Context, entry iniEntry) ([]routeRule, error) {
	policy, ref, ok := strings.Cut(entry.value, ",")
	policy, ref = strings.TrimSpace(policy), strings.TrimSpace(ref)
	if !ok || !validPolicyName(policy) || ref == "" {
		return nil, errors.New("expected a policy and rule source")
	}
	if inline, ok := strings.CutPrefix(ref, "[]"); ok {
		rule, err := parseRule(inline, policy)
		return []routeRule{rule}, err
	}
	kind, location := "surge", ref
	for _, prefix := range []string{"surge", "quanx", "clash-domain", "clash-ipcidr", "clash-classic"} {
		if value, ok := strings.CutPrefix(ref, prefix+":"); ok {
			kind, location = prefix, value
			break
		}
	}
	if path, interval, ok := cutLast(location, ","); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(interval)); err == nil && n >= 0 {
			location = strings.TrimSpace(path)
		}
	}
	data, _, err := a.read(ctx, entry.origin, location)
	if err != nil {
		return nil, err
	}
	var lines []string
	if strings.HasPrefix(kind, "clash-") {
		var payload struct {
			Lines []string `yaml:"payload"`
		}
		if err := yaml.Unmarshal(data, &payload); err != nil || payload.Lines == nil {
			return nil, errors.New("expected a Clash rule provider payload")
		}
		lines = payload.Lines
	} else {
		lines = dataLines(data)
	}
	rules := make([]routeRule, 0, len(lines))
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || (strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]")) {
			continue
		}
		switch kind {
		case "clash-domain":
			prefix := "DOMAIN,"
			if suffix, ok := strings.CutPrefix(line, "+."); ok {
				prefix, line = "DOMAIN-SUFFIX,", suffix
			} else if suffix, ok := strings.CutPrefix(line, "."); ok {
				prefix, line = "DOMAIN-SUFFIX,", suffix
			} else if strings.Contains(line, "*") {
				prefix = "DOMAIN-WILDCARD,"
			}
			line = prefix + line
		case "clash-ipcidr":
			ip, err := netip.ParsePrefix(line)
			if err != nil {
				return nil, fmt.Errorf("rule provider entry %d: invalid IP prefix", i+1)
			}
			prefix := "IP-CIDR,"
			if ip.Addr().Is6() {
				prefix = "IP-CIDR6,"
			}
			line = prefix + ip.String()
		}
		rule, err := parseRule(line, policy)
		if err != nil {
			return nil, fmt.Errorf("rule provider entry %d: %w", i+1, err)
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func parseRule(line, policy string) (routeRule, error) {
	first, _, _ := strings.Cut(line, ",")
	first = strings.ToUpper(strings.TrimSpace(first))
	parts, err := splitFields(line, first == "AND" || first == "OR" || first == "NOT")
	if err != nil || len(parts) == 0 {
		return routeRule{}, errors.New("invalid rule syntax")
	}
	rule := routeRule{kind: first, policy: policy}
	switch first {
	case "FINAL", "MATCH":
		if len(parts) > 3 || (len(parts) == 3 && !strings.EqualFold(parts[2], "dns-failed")) {
			return routeRule{}, errors.New("invalid catch-all rule")
		}
		rule.kind = "MATCH"
		if len(parts) == 3 {
			rule.flags = []string{"dns-failed"}
		} else if len(parts) == 2 && strings.EqualFold(parts[1], "dns-failed") {
			rule.flags = []string{"dns-failed"}
		}
		return rule, nil
	case "HOST":
		rule.kind = "DOMAIN"
	case "HOST-SUFFIX":
		rule.kind = "DOMAIN-SUFFIX"
	case "HOST-KEYWORD":
		rule.kind = "DOMAIN-KEYWORD"
	case "IP6-CIDR":
		rule.kind = "IP-CIDR6"
	case "DEST-PORT":
		rule.kind = "DST-PORT"
	}
	if len(parts) < 2 || parts[1] == "" {
		return routeRule{}, errors.New("rule requires a value")
	}
	rule.value = parts[1]
	if len(parts) > 2 {
		flags := parts[2:]
		if flags[0] != "no-resolve" && flags[0] != "extended-matching" {
			flags = flags[1:]
		}
		for _, flag := range flags {
			if flag != "no-resolve" && flag != "extended-matching" {
				return routeRule{}, errors.New("unsupported rule option")
			}
		}
		rule.flags = flags
	}
	return rule, nil
}

func dataLines(data []byte) []string {
	var lines []string
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimSpace(stripComment(line))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func stripComment(line string) string {
	quoted, escaped := false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
			continue
		}
		if c == '"' {
			quoted = !quoted
			continue
		}
		if !quoted && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') &&
			(c == '#' || c == ';' || strings.HasPrefix(line[i:], "//")) {
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

func splitFields(line string, parentheses bool) ([]string, error) {
	var fields []string
	start, depth := 0, 0
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			switch c {
			case '\\':
				escaped = true
			case quote:
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			if i == 0 || strings.ContainsRune("=,( \t", rune(line[i-1])) {
				quote = c
			}
		case '(':
			if parentheses {
				depth++
			}
		case ')':
			if parentheses {
				depth--
			}
		case ',':
			if depth == 0 {
				fields = append(fields, strings.TrimSpace(line[start:i]))
				start = i + 1
			}
		}
		if depth < 0 {
			return nil, errors.New("unbalanced parentheses")
		}
	}
	if depth != 0 || quote != 0 || strings.ContainsAny(line, "\r\n\x00") {
		return nil, errors.New("unbalanced or invalid field")
	}
	return append(fields, strings.TrimSpace(line[start:])), nil
}
