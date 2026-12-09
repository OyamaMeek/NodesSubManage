package main

import (
	"cmp"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	nodeSortSource   = "source"
	nodeSortNameAsc  = "name_asc"
	nodeSortNameDesc = "name_desc"
	nodeSortRegion   = "region"
	nodeSortProtocol = "protocol"
	nodeSortGroup    = "group"
	nodeSortCustom   = "custom"
)

type nodeSort struct {
	Mode        string   `json:"mode,omitempty"`
	CustomOrder []string `json:"custom_order,omitempty"`
}

type nodeSortKey struct {
	Key       string
	Name      string
	Protocol  string
	GroupID   string
	GroupName string
}

func validNodeSortMode(mode string) bool {
	switch mode {
	case nodeSortSource, nodeSortNameAsc, nodeSortNameDesc, nodeSortRegion, nodeSortProtocol, nodeSortGroup, nodeSortCustom:
		return true
	default:
		return false
	}
}

func (s nodeSort) normalizedMode() string {
	if s.Mode == "" {
		return nodeSortSource
	}
	return s.Mode
}

func (s nodeSort) active() bool {
	return s.Mode != "" && s.Mode != nodeSortSource
}

func (s nodeSort) needsKey() bool {
	return s.Mode == nodeSortCustom || s.Mode == nodeSortGroup
}

func (s nodeSort) label() string {
	switch s.normalizedMode() {
	case nodeSortNameAsc:
		return "名称升序"
	case nodeSortNameDesc:
		return "名称降序"
	case nodeSortRegion:
		return "按地区"
	case nodeSortProtocol:
		return "按协议"
	case nodeSortGroup:
		return "按分组"
	case nodeSortCustom:
		return "自定义顺序"
	default:
		return "默认顺序"
	}
}

func (s nodeSort) validate() error {
	if s.Mode != "" && !validNodeSortMode(s.Mode) {
		return errors.New("排序方式无效")
	}
	if s.Mode != nodeSortCustom && len(s.CustomOrder) > 0 {
		return errors.New("非自定义排序不应包含节点顺序列表")
	}
	seen := make(map[string]bool, len(s.CustomOrder))
	for _, key := range s.CustomOrder {
		if !validNodeEditKey(key) || seen[key] {
			return errors.New("自定义排序中的节点标识无效或重复")
		}
		seen[key] = true
	}
	return nil
}

func (s *settings) setNodeSort(profile string, cfg nodeSort) bool {
	if cfg.Mode == nodeSortSource {
		cfg.Mode = ""
	}
	if cfg.Mode != nodeSortCustom {
		cfg.CustomOrder = nil
	} else if len(cfg.CustomOrder) == 0 {
		cfg.CustomOrder = nil
	}
	current, exists := s.NodeSort[profile]
	if !cfg.active() {
		if !exists {
			return false
		}
		delete(s.NodeSort, profile)
		if len(s.NodeSort) == 0 {
			s.NodeSort = nil
		}
		return true
	}
	if exists && current.Mode == cfg.Mode && slices.Equal(current.CustomOrder, cfg.CustomOrder) {
		return false
	}
	if s.NodeSort == nil {
		s.NodeSort = make(map[string]nodeSort)
	}
	s.NodeSort[profile] = nodeSort{
		Mode:        cfg.Mode,
		CustomOrder: slices.Clone(cfg.CustomOrder),
	}
	return true
}

func (s *settings) removeNodeFromSort(profile, key string) {
	cfg, ok := s.NodeSort[profile]
	if !ok || len(cfg.CustomOrder) == 0 {
		return
	}
	remaining := slices.DeleteFunc(slices.Clone(cfg.CustomOrder), func(item string) bool {
		return item == key
	})
	if len(remaining) == len(cfg.CustomOrder) {
		return
	}
	if len(remaining) == 0 {
		remaining = nil
	}
	cfg.CustomOrder = remaining
	s.NodeSort[profile] = cfg
}

func compareNatural(a, b string) int {
	if diff := compareNaturalCore(stripLeadingFlag(a), stripLeadingFlag(b)); diff != 0 {
		return diff
	}
	return cmp.Compare(a, b)
}

func compareNaturalCore(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		if isASCIIDigit(a[ia]) && isASCIIDigit(b[ib]) {
			ja := ia
			for ja < len(a) && isASCIIDigit(a[ja]) {
				ja++
			}
			jb := ib
			for jb < len(b) && isASCIIDigit(b[jb]) {
				jb++
			}
			da, db := a[ia:ja], b[ib:jb]
			ta, tb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if diff := cmp.Or(cmp.Compare(len(ta), len(tb)), cmp.Compare(ta, tb), cmp.Compare(len(da), len(db))); diff != 0 {
				return diff
			}
			ia, ib = ja, jb
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a[ia:])
		rb, sb := utf8.DecodeRuneInString(b[ib:])
		if diff := cmp.Compare(unicode.ToLower(ra), unicode.ToLower(rb)); diff != 0 {
			return diff
		}
		ia += sa
		ib += sb
	}
	return cmp.Compare(len(a)-ia, len(b)-ib)
}

func isASCIIDigit(b byte) bool {
	return '0' <= b && b <= '9'
}

func sortItems[T any](items []T, cfg nodeSort, info func(T) nodeSortKey) {
	if !cfg.active() || len(items) < 2 {
		return
	}
	switch cfg.Mode {
	case nodeSortNameAsc:
		slices.SortStableFunc(items, func(a, b T) int {
			return compareNatural(info(a).Name, info(b).Name)
		})
	case nodeSortNameDesc:
		slices.SortStableFunc(items, func(a, b T) int {
			return -compareNatural(info(a).Name, info(b).Name)
		})
	case nodeSortRegion:
		slices.SortStableFunc(items, func(a, b T) int {
			ka, kb := info(a), info(b)
			return cmp.Or(
				cmp.Compare(nodeRegionRank(ka.Name), nodeRegionRank(kb.Name)),
				compareNatural(ka.Name, kb.Name),
			)
		})
	case nodeSortProtocol:
		slices.SortStableFunc(items, func(a, b T) int {
			ka, kb := info(a), info(b)
			return cmp.Or(
				cmp.Compare(strings.ToLower(ka.Protocol), strings.ToLower(kb.Protocol)),
				compareNatural(ka.Name, kb.Name),
			)
		})
	case nodeSortGroup:
		slices.SortStableFunc(items, func(a, b T) int {
			ka, kb := info(a), info(b)
			ra, rb := 1, 1
			if ka.GroupID == "" || ka.GroupID == defaultNodeGroup {
				ra = 0
			}
			if kb.GroupID == "" || kb.GroupID == defaultNodeGroup {
				rb = 0
			}
			return cmp.Or(
				cmp.Compare(ra, rb),
				cmp.Compare(ka.GroupName, kb.GroupName),
				compareNatural(ka.Name, kb.Name),
			)
		})
	case nodeSortCustom:
		if len(cfg.CustomOrder) == 0 {
			return
		}
		ranks := make(map[string]int, len(cfg.CustomOrder))
		for i, key := range cfg.CustomOrder {
			ranks[key] = i
		}
		fallback := len(cfg.CustomOrder)
		rankOf := func(key string) int {
			if r, ok := ranks[key]; ok {
				return r
			}
			return fallback
		}
		slices.SortStableFunc(items, func(a, b T) int {
			return cmp.Compare(rankOf(info(a).Key), rankOf(info(b).Key))
		})
	}
}

func (a *app) updateNodeSort(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil || len(r.PostForm["profile"]) != 1 ||
		len(r.PostForm["mode"]) != 1 || len(r.PostForm["filter"]) > 1 {
		http.Error(w, "无法读取节点排序表单。", http.StatusBadRequest)
		return
	}
	profile := r.PostForm.Get("profile")
	mode := r.PostForm.Get("mode")
	if !profileID.MatchString(profile) || !validNodeSortMode(mode) {
		http.Error(w, "节点排序参数无效。", http.StatusBadRequest)
		return
	}
	cfg := nodeSort{Mode: mode}
	if mode == nodeSortSource {
		cfg = nodeSort{}
	} else if mode == nodeSortCustom {
		rawOrder := r.PostForm["order"]
		keys := make([]string, 0, len(rawOrder))
		seen := make(map[string]bool, len(rawOrder))
		for _, token := range rawOrder {
			tokenProfile, key, _, ok := a.verifyNodeToken(token)
			if !ok || tokenProfile != profile || !validNodeEditKey(key) {
				http.Error(w, "节点排序列表包含无效的节点标识，请刷新后重试。", http.StatusBadRequest)
				return
			}
			if !seen[key] {
				seen[key] = true
				keys = append(keys, key)
			}
		}
		cfg.CustomOrder = keys
	}
	filter := r.PostForm.Get("filter")
	err := a.changeSettings(profile, func(saved *settings) bool {
		if !saved.NodeGroups[profile].has(filter) {
			filter = ""
		}
		if cfg.Mode == nodeSortCustom && len(cfg.CustomOrder) > 0 {
			activeImports := make(map[string]bool, len(saved.ImportedNodes[profile]))
			for _, link := range saved.ImportedNodes[profile] {
				activeImports[importedNodeKey(link)] = true
			}
			deleted := saved.DeletedNodes[profile]
			filtered := make([]string, 0, len(cfg.CustomOrder))
			for _, key := range cfg.CustomOrder {
				if _, removed := deleted[key]; removed {
					continue
				}
				if strings.HasPrefix(key, "import-") && !activeImports[key] {
					continue
				}
				filtered = append(filtered, key)
			}
			cfg.CustomOrder = filtered
		}
		return saved.setNodeSort(profile, cfg)
	})
	switch {
	case errors.Is(err, errProfileChanged):
		http.Error(w, "订阅方案已失效，请刷新列表。", http.StatusConflict)
	case err != nil:
		slog.Error("save node sort settings", "error", err)
		http.Error(w, "无法保存节点排序，请检查服务日志。", http.StatusInternalServerError)
	default:
		if r.Header.Get("X-Requested-With") == "fetch" || strings.Contains(r.Header.Get("Accept"), "application/json") {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Write([]byte("{\"ok\":true}\n"))
			return
		}
		location := "/?profile=" + url.QueryEscape(profile) + "&sort_updated=1"
		if filter != "" {
			location += "&group=" + url.QueryEscape(filter)
		}
		http.Redirect(w, r, location+"#nodes", http.StatusSeeOther)
	}
}
