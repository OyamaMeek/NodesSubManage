package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var nodeFlagRules = []struct {
	flag string
	name *regexp.Regexp
}{
	{"🇭🇰", regexp.MustCompile(`(?i)\b(?:hk|hkg|hkt|hkbn)\d*\b|hong[ -]?kong|香港`)},
	{"🇹🇼", regexp.MustCompile(`(?i)\b(?:tw|twn|tpe)\d*\b|taiwan|taipei|台灣|台湾|台北|臺灣|臺北`)},
	{"🇸🇬", regexp.MustCompile(`(?i)\b(?:sg|sgp|sin)\d*\b|singapore|新加坡|狮城|獅城`)},
	{"🇯🇵", regexp.MustCompile(`(?i)\b(?:jp|jpn|nrt|hnd|kix)\d*\b|japan|tokyo|osaka|日本|东京|東京|大阪`)},
	{"🇰🇷", regexp.MustCompile(`(?i)\b(?:kr|kor|icn)\d*\b|south[ -]?korea|seoul|韩国|韓國|首尔|首爾`)},
	{"🇺🇸", regexp.MustCompile(`(?i)\b(?:us|usa|lax|sfo|sjc|sea|ord|iad|dfw|nyc)\d*\b|united states|los angeles|silicon valley|美国|美國|洛杉矶|洛杉磯|硅谷|矽谷|西雅图|西雅圖|纽约|紐約`)},
	{"🇬🇧", regexp.MustCompile(`(?i)\b(?:gb|gbr|uk|lhr)\d*\b|united kingdom|england|london|英国|英國|伦敦|倫敦`)},
	{"🇲🇾", regexp.MustCompile(`(?i)\b(?:my|mys|kul)\d*\b|malaysia|kuala lumpur|马来西亚|馬來西亞|吉隆坡`)},
	{"🇨🇦", regexp.MustCompile(`(?i)\b(?:ca|can|yyz|yvr)\d*\b|canada|toronto|vancouver|加拿大|多伦多|多倫多|温哥华|溫哥華`)},
	{"🇦🇺", regexp.MustCompile(`(?i)\b(?:au|aus|syd)\d*\b|australia|sydney|melbourne|澳大利亚|澳洲|悉尼|雪梨|墨尔本|墨爾本`)},
	{"🇩🇪", regexp.MustCompile(`(?i)\b(?:de|deu|fra)\d*\b|germany|frankfurt|德国|德國|法兰克福|法蘭克福`)},
	{"🇫🇷", regexp.MustCompile(`(?i)\b(?:fr|cdg)\d*\b|france|paris|法国|法國|巴黎`)},
	{"🇳🇱", regexp.MustCompile(`(?i)\b(?:nl|nld|ams)\d*\b|netherlands|amsterdam|荷兰|荷蘭`)},
	{"🇨🇭", regexp.MustCompile(`(?i)\b(?:ch|che|zrh)\d*\b|switzerland|zurich|瑞士|苏黎世|蘇黎世`)},
	{"🇸🇪", regexp.MustCompile(`(?i)\b(?:se|swe)\d*\b|sweden|stockholm|瑞典`)},
	{"🇫🇮", regexp.MustCompile(`(?i)\b(?:fi|fin)\d*\b|finland|helsinki|芬兰|芬蘭`)},
	{"🇮🇹", regexp.MustCompile(`(?i)\b(?:it|ita)\d*\b|italy|milan|意大利|義大利|米兰|米蘭`)},
	{"🇪🇸", regexp.MustCompile(`(?i)\b(?:es|esp)\d*\b|spain|madrid|西班牙|马德里|馬德里`)},
	{"🇮🇳", regexp.MustCompile(`(?i)\b(?:in|ind|bom)\d*\b|india|mumbai|印度|孟买|孟買`)},
	{"🇮🇩", regexp.MustCompile(`(?i)\b(?:id|idn|cgk)\d*\b|indonesia|jakarta|印度尼西亚|印尼|雅加达|雅加達`)},
	{"🇹🇭", regexp.MustCompile(`(?i)\b(?:th|tha|bkk)\d*\b|thailand|bangkok|泰国|泰國|曼谷`)},
	{"🇻🇳", regexp.MustCompile(`(?i)\b(?:vn|vnm|sgn)\d*\b|vietnam|hanoi|越南|河内|河內`)},
	{"🇵🇭", regexp.MustCompile(`(?i)\b(?:ph|phl|mnl)\d*\b|philippines|manila|菲律宾|菲律賓`)},
	{"🇷🇺", regexp.MustCompile(`(?i)\b(?:ru|rus)\d*\b|russia|moscow|俄罗斯|俄羅斯|莫斯科`)},
	{"🇧🇷", regexp.MustCompile(`(?i)\b(?:br|bra|gru)\d*\b|brazil|brasil|巴西|圣保罗|聖保羅`)},
	{"🇹🇷", regexp.MustCompile(`(?i)\b(?:tr|tur)\d*\b|turkey|türkiye|istanbul|土耳其`)},
	{"🇦🇪", regexp.MustCompile(`(?i)\b(?:ae|uae|dxb)\d*\b|dubai|阿联酋|阿聯酋|迪拜`)},
	{"🇨🇳", regexp.MustCompile(`(?i)\b(?:cn|chn|sha|pvg|pek|szx)\d*\b|china|shanghai|beijing|guangzhou|shenzhen|中国|中國|上海|北京|广州|廣州|深圳|杭州`)},
}

func leadingFlag(name string) (string, string, bool) {
	first, size := utf8.DecodeRuneInString(name)
	if first < '🇦' || first > '🇿' {
		return "", name, false
	}
	second, secondSize := utf8.DecodeRuneInString(name[size:])
	if second < '🇦' || second > '🇿' {
		return "", name, false
	}
	end := size + secondSize
	return name[:end], strings.TrimSpace(name[end:]), true
}

func stripLeadingFlag(name string) string {
	trimmed := strings.TrimSpace(name)
	if _, rest, ok := leadingFlag(trimmed); ok && rest != "" {
		return rest
	}
	return trimmed
}

func nodeRegionRank(name string) int {
	trimmed := strings.TrimSpace(name)
	if flag, _, ok := leadingFlag(trimmed); ok {
		for i, rule := range nodeFlagRules {
			if rule.flag == flag {
				return i
			}
		}
	}
	matchName := strings.ReplaceAll(name, "_", " ")
	rank, firstMatch := len(nodeFlagRules), len(matchName)
	for i, rule := range nodeFlagRules {
		if match := rule.name.FindStringIndex(matchName); match != nil && match[0] < firstMatch {
			rank, firstMatch = i, match[0]
			if firstMatch == 0 {
				break
			}
		}
	}
	return rank
}

func addNodeFlag(name string) string {
	if _, _, ok := leadingFlag(name); ok {
		return name
	}
	matchName := strings.ReplaceAll(name, "_", " ")
	flag, firstMatch := "", len(matchName)
	for _, rule := range nodeFlagRules {
		if match := rule.name.FindStringIndex(matchName); match != nil && match[0] < firstMatch {
			flag, firstMatch = rule.flag, match[0]
			if firstMatch == 0 {
				break
			}
		}
	}
	if flag != "" {
		return flag + " " + name
	}
	return name
}
