package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Only checked-in public rules are served. Older blobs stay addressable by digest.
//
//go:embed fullbase
var resources embed.FS

type baseRule struct {
	Key, Target string
	NoResolve   bool
	Interval    int
}
type baseGroup struct {
	Name, Kind string
	Refs       []string
}
type baseFile struct {
	SHA   string
	Count int
}

var foundation = func() (m struct {
	Files  map[string]baseFile
	Rules  []baseRule
	Groups []baseGroup
}) {
	b, e := resources.ReadFile("fullbase/manifest.json")
	if e != nil {
		panic(e)
	}
	if e = json.Unmarshal(b, &m); e != nil {
		panic(e)
	}
	return
}()

func basePolicy(name string) bool {
	for _, g := range foundation.Groups {
		if g.Name == name {
			return true
		}
	}
	return false
}
func policyAllowed(name string) bool {
	return allowed(name, "PROXY DIRECT REJECT CHAIN VERIFIED") || basePolicy(name)
}
func policyNames() []string {
	out := make([]string, 0, len(foundation.Groups))
	for _, g := range foundation.Groups {
		out = append(out, g.Name)
	}
	return out
}

var immutableFile = regexp.MustCompile("^[0-9a-f]{64}\\.yaml$")

func serveBase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !immutableFile.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	sha := strings.TrimSuffix(name, ".yaml")
	blob, e := resources.ReadFile("fullbase/" + sha + ".gz")
	if e != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("ETag", `"`+sha+`"`)
	if r.Header.Get("If-None-Match") == w.Header().Get("ETag") {
		w.WriteHeader(304)
		return
	}
	z, e := gzip.NewReader(bytes.NewReader(blob))
	if e != nil {
		http.Error(w, "invalid rule resource", 500)
		return
	}
	defer z.Close()
	if r.Method != "HEAD" {
		_, _ = io.Copy(w, z)
	}
}

var regions = map[string]string{"HK": "🇭🇰 香港节点", "US": "🇺🇸 美国节点", "JP": "🇯🇵 日本节点", "SG": "🇸🇬 新加坡节点", "TW": "🇼🇸 台湾节点", "KR": "🇰🇷 韩国节点", "CA": "🇨🇦 加拿大节点", "GB": "🇬🇧 英国节点", "FR": "🇫🇷 法国节点", "DE": "🇩🇪 德国节点", "NL": "🇳🇱 荷兰节点", "TR": "🇹🇷 土耳其节点", "RU": "🇷🇺 俄罗斯节点"}
var residential = regexp.MustCompile("(?i)家宽|家庭宽带|住宅|residential")
var lowCost = regexp.MustCompile("(?i)低倍|倍率[:： ]?0?\\.[0-9]+|(^|[^0-9.])0?\\.[0-9]+([x倍]|$)")

func baseGroups(st *State, labels map[string]string, target string) []map[string]any {
	members := map[string][]string{}
	live := map[string]bool{"DIRECT": true}
	for label, id := range labels {
		a := st.Assets[id]
		key := regions[strings.ToUpper(a.Evidence.ExitRegion)]
		home, low := residential.MatchString(a.Name), lowCost.MatchString(a.Name)
		if key == "" && !home && !low {
			key = "🌐 其他地区"
		}
		if key != "" {
			members[key] = append(members[key], label)
		}
		members["♻️ 自动选择"] = append(members["♻️ 自动选择"], label)
		if home {
			members["🏠 家宽节点"] = append(members["🏠 家宽节点"], label)
		}
		if low {
			members["🐢 低倍率节点"] = append(members["🐢 低倍率节点"], label)
		}
	}
	for k, v := range members {
		sort.Strings(v)
		live[k] = true
	}
	for pass := 0; pass < len(foundation.Groups); pass++ {
		changed := false
		for _, g := range foundation.Groups {
			if live[g.Name] {
				continue
			}
			for _, ref := range g.Refs {
				if live[ref] {
					live[g.Name] = true
					changed = true
					break
				}
			}
		}
		if !changed {
			break
		}
	}
	var out []map[string]any
	for _, g := range foundation.Groups {
		a := members[g.Name]
		for _, ref := range g.Refs {
			if live[ref] {
				a = append(a, ref)
			}
		}
		kind := g.Kind
		if len(a) == 0 {
			a = []string{"REJECT"}
			kind = "select"
		}
		item := map[string]any{"name": g.Name, "type": kind, "proxies": a}
		if kind != "select" {
			item["url"] = "https://www.gstatic.com/generate_204"
			item["interval"] = 300
			if kind == "url-test" {
				item["tolerance"] = 50
			}
			if target == "mihomo" && kind == "fallback" {
				item["timeout"] = 5000
			}
		}
		out = append(out, item)
	}
	return out
}
func applyFullBase(st *State, doc map[string]any, labels map[string]string, public, target string) {
	groups := doc["proxy-groups"].([]map[string]any)
	doc["proxy-groups"] = append(groups, baseGroups(st, labels, target)...)
	rules := doc["rules"].([]string)
	rules = rules[:len(rules)-1]
	providers, _ := doc["rule-providers"].(map[string]any)
	if providers == nil {
		providers = map[string]any{}
	}
	for _, r := range foundation.Rules {
		if r.Key == "" {
			rules = append(rules, "MATCH,"+r.Target)
			continue
		}
		key := "base-" + r.Key
		sha := foundation.Files[r.Key].SHA
		p := map[string]any{"type": "http", "behavior": "classical", "interval": r.Interval, "url": public + "/base/" + sha + ".yaml", "path": "./rules/base-" + sha + ".yaml"}
		if target == "mihomo" {
			p["proxy"] = "DIRECT"
		}
		providers[key] = p
		s := "RULE-SET," + key + "," + r.Target
		if r.NoResolve {
			s += ",no-resolve"
		}
		rules = append(rules, s)
	}
	doc["rule-providers"] = providers
	doc["rules"] = rules
}

type lookupList struct {
	exact, suffix map[string]bool
	keywords      []string
	rx            []*regexp.Regexp
	networks      []netip.Prefix
}

var loadLookup = sync.OnceValue(func() map[string]lookupList {
	out := map[string]lookupList{}
	for k, f := range foundation.Files {
		l := lookupList{exact: map[string]bool{}, suffix: map[string]bool{}}
		b, e := resources.ReadFile("fullbase/" + f.SHA + ".gz")
		if e != nil {
			panic(e)
		}
		z, e := gzip.NewReader(bytes.NewReader(b))
		if e != nil {
			panic(e)
		}
		sc := bufio.NewScanner(z)
		for sc.Scan() {
			s, ok := strings.CutPrefix(sc.Text(), "  - ")
			if !ok {
				continue
			}
			var raw string
			if e = json.Unmarshal([]byte(s), &raw); e != nil {
				panic(e)
			}
			kind, val, _ := strings.Cut(raw, ",")
			switch kind {
			case "DOMAIN":
				l.exact[val] = true
			case "DOMAIN-SUFFIX":
				l.suffix[val] = true
			case "DOMAIN-KEYWORD":
				l.keywords = append(l.keywords, val)
			case "DOMAIN-REGEX":
				l.rx = append(l.rx, regexp.MustCompile(val))
			case "IP-CIDR", "IP-CIDR6":
				n, e := netip.ParsePrefix(strings.TrimSuffix(val, ",no-resolve"))
				if e != nil {
					panic(e)
				}
				l.networks = append(l.networks, n)
			}
		}
		if e = sc.Err(); e != nil {
			panic(e)
		}
		z.Close()
		out[k] = l
	}
	return out
})

func baseMatch(host string) baseRule {
	lists := loadLookup()
	ip, _ := netip.ParseAddr(host)
	for _, r := range foundation.Rules {
		if r.Key == "" {
			return r
		}
		l := lists[r.Key]
		if ip.IsValid() {
			for _, p := range l.networks {
				if p.Contains(ip) {
					return r
				}
			}
			continue
		}
		if l.exact[host] {
			return r
		}
		for t := host; t != ""; {
			if l.suffix[t] {
				return r
			}
			_, t, _ = strings.Cut(t, ".")
		}
		for _, w := range l.keywords {
			if strings.Contains(host, w) {
				return r
			}
		}
		for _, rx := range l.rx {
			if rx.MatchString(host) {
				return r
			}
		}
	}
	panic("missing final rule")
}
