package main

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Preset struct{ ID, Name, Target, Help string }

var presets = []Preset{
	{"openclash", "家庭路由器 · OpenClash", "nodes", "把地址填入自有模板的 HTTP proxy-provider。原有规则、DNS 和策略照常使用。"},
	{"openclash-full", "家庭路由器 · OpenClash 完整配置", "mihomo", "在 OpenClash 的配置订阅中添加此地址。使用已有模板时，请切回「仅节点」。"},
	{"stash", "Apple · Stash", "stash", "在 Stash 从 URL 下载配置。要在家里暂停代理，可在 On Demand 中排除家庭 Wi-Fi。"},
	{"windows", "Windows · Clash Verge Rev", "mihomo", "在订阅页添加地址并启用配置。按需开启系统代理或 TUN。"},
	{"android", "Android · FlClash", "mihomo", "添加远程配置并选中它。按系统提示授权 VPN。"},
	{"linux", "Linux · Mihomo", "mihomo", "下载 YAML 后启动 Mihomo。默认只监听本机 127.0.0.1:7890。"},
}

func preset(id string) (Preset, bool) {
	for _, p := range presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}
func cloneProxy(p Proxy) Proxy {
	q := Proxy{}
	for k, v := range p {
		q[k] = v
	}
	return q
}
func eligible(st *State, a Asset, c Channel, now time.Time) string {
	if a.Protocol == "wireguard" {
		return "专用 WireGuard 隧道未进入基础出口组"
	}
	if c.Group != "" && a.Source != c.Group {
		return "不符合该配置的来源过滤"
	}
	if st.Settings.GroupSource != "" && a.Source != st.Settings.GroupSource {
		return "不符合基础组的来源要求"
	}
	if st.Settings.GroupProtocol != "" && a.Protocol != st.Settings.GroupProtocol {
		return "不符合基础组的协议要求"
	}
	if a.Evidence.Until.IsZero() {
		return "没有有效的本节点基础证据"
	}
	if !a.Evidence.Until.After(now) {
		return "基础证据已过期"
	}
	if c.Preset == "stash" && a.Stash == nil {
		return a.StashReason
	}
	return ""
}
func displayName(a Asset, mode string) string {
	label := a.Name
	if mode == "region" && a.Evidence.ExitRegion != "" {
		label = a.Evidence.ExitRegion + " · " + label
	}
	return label + " · " + a.ID[:6]
}
func validateRule(r Rule) bool {
	if !policyAllowed(r.Policy) {
		return false
	}
	switch r.Kind {
	case "DOMAIN", "DOMAIN-SUFFIX":
		return hostname.MatchString(r.Value) && r.Value == strings.ToLower(r.Value) && !strings.HasSuffix(r.Value, ".")
	case "IP-CIDR", "IP-CIDR6":
		p, e := netip.ParsePrefix(r.Value)
		return e == nil && ((r.Kind == "IP-CIDR6") == p.Addr().Is6())
	}
	return false
}
func ruleLine(r Rule) string {
	s := r.Kind + "," + r.Value + "," + r.Policy
	if strings.HasPrefix(r.Kind, "IP-CIDR") {
		s += ",no-resolve"
	}
	return s
}
func match(r Rule, host string) bool {
	switch r.Kind {
	case "DOMAIN":
		return host == r.Value
	case "DOMAIN-SUFFIX":
		return host == r.Value || strings.HasSuffix(host, "."+r.Value)
	default:
		p, e := netip.ParsePrefix(r.Value)
		ip, e2 := netip.ParseAddr(host)
		return e == nil && e2 == nil && p.Contains(ip)
	}
}
func setList(st *State) []RuleSet {
	a := make([]RuleSet, 0, len(st.RuleSets))
	for _, rs := range st.RuleSets {
		a = append(a, rs)
	}
	sort.Slice(a, func(i, j int) bool { return a[i].ID < a[j].ID })
	return a
}
func rulePayload(body []byte) ([]string, error) {
	var p struct{ Payload []string }
	if yaml.Unmarshal(body, &p) != nil || len(p.Payload) == 0 || len(p.Payload) > 3000 {
		return nil, bad("规则集须是 1–3000 条经典规则的 YAML payload")
	}
	for _, line := range p.Payload {
		kind, val, ok := strings.Cut(line, ",")
		val = strings.TrimSuffix(val, ",no-resolve")
		if !ok || (strings.HasSuffix(line, ",no-resolve") && !strings.HasPrefix(kind, "IP-CIDR")) || !validateRule(Rule{kind, val, "PROXY"}) {
			return nil, bad("规则集含未支持的规则")
		}
	}
	return p.Payload, nil
}
func explain(st *State, c Channel, host string, protected ...string) map[string]any {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	policy, layer, matched := "PROXY", "默认", "MATCH"
	if len(protected) > 0 && host != "" && host == protected[0] {
		return map[string]any{"Policy": "DIRECT", "Layer": "管理入口", "Rule": "DOMAIN," + host + ",DIRECT", "Action": "DIRECT", "Candidates": 0}
	}
	for _, r := range st.Rules {
		if match(r, host) {
			policy, layer, matched = r.Policy, "私有", ruleLine(r)
			break
		}
	}
	if layer == "默认" {
	OUT:
		for _, rs := range setList(st) {
			for _, line := range rs.Payload {
				k, v, _ := strings.Cut(line, ",")
				if match(Rule{k, strings.TrimSuffix(v, ",no-resolve"), rs.Policy}, host) {
					policy, layer, matched = rs.Policy, "上游", rs.Name+" · "+line
					break OUT
				}
			}
		}
	}
	var template deviceTemplate
	if raw := st.Templates[c.Preset]; raw != "" && layer == "默认" {
		template, _ = parseTemplate(c.Preset, raw)
		for _, line := range template.Rules {
			r, _ := templateRule(line)
			if match(r, host) {
				policy, layer, matched = r.Policy, "设备模板", ruleLine(r)
				break
			}
		}
	}
	count, verified := 0, 0
	for _, a := range st.Assets {
		if eligible(st, a, c, time.Now()) == "" {
			count++
			if verifiedService(st, a, time.Now()) {
				verified++
			}
		}
	}
	action := policy
	if (policy == "PROXY" && count == 0) || (policy == "CHAIN" && !chainEligible(st, c, time.Now())) || (policy == "VERIFIED" && verified == 0) {
		action = "REJECT"
	}
	for _, g := range template.Groups {
		if g.Name != policy {
			continue
		}
		possible := false
		for _, member := range g.Members {
			if member == "PROXY" && count > 0 || member == "VERIFIED" && verified > 0 || member == "CHAIN" && chainEligible(st, c, time.Now()) {
				possible = true
			}
		}
		if !possible {
			action = "REJECT"
		}
	}
	if layer == "默认" {
		r := baseMatch(host)
		matched = "MATCH"
		if r.Key != "" {
			matched = "RULE-SET,base-" + r.Key
		}
		policy, layer = r.Target, "基础模板"
	}
	if basePolicy(policy) {
		// Show the default selection. The device can change select groups or fail over.
		labels := map[string]string{}
		for id, a := range st.Assets {
			if eligible(st, a, c, time.Now()) == "" {
				labels[id] = id
			}
		}
		first := map[string]string{}
		for _, g := range baseGroups(st, labels, "mihomo") {
			first[g["name"].(string)] = g["proxies"].([]string)[0]
		}
		action = policy
		for i := 0; i <= len(first); i++ {
			next, ok := first[action]
			if !ok {
				break
			}
			action = next
		}
		if _, ok := labels[action]; ok {
			action = "PROXY"
		}
	}
	return map[string]any{"Policy": policy, "Layer": layer, "Rule": matched, "Action": action, "Candidates": count}
}
func verifiedService(st *State, a Asset, now time.Time) bool {
	return st.Settings.ServiceProbe && a.Evidence.Service.ReachableUntil.After(now) && a.Evidence.Service.QualifiedUntil.After(now)
}
func chainEligible(st *State, c Channel, now time.Time) bool {
	if c.Entry == "" || c.Exit == "" || c.Entry == c.Exit || c.Preset == "stash" || c.Preset == "openclash" {
		return false
	}
	a, ok := st.Assets[c.Entry]
	b, ok2 := st.Assets[c.Exit]
	return ok && ok2 && allowed(a.Protocol, "ss trojan vmess vless") && allowed(b.Protocol, "ss trojan vmess vless") && eligible(st, a, c, now) == "" && eligible(st, b, c, now) == ""
}
func protectedHost(public string) string {
	u, e := url.Parse(public)
	if e != nil || u.Scheme != "https" || !hostname.MatchString(u.Hostname()) {
		return ""
	}
	name := strings.ToLower(u.Hostname())
	if _, e := netip.ParseAddr(name); e == nil {
		return ""
	}
	return name
}
func build(st *State, c Channel, public string, token string, now time.Time) ([]byte, map[string][]byte, map[string]string, error) {
	p, ok := preset(c.Preset)
	if !ok {
		return nil, nil, nil, errors.New("预设不存在")
	}
	ids := make([]string, 0, len(st.Assets))
	for id := range st.Assets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var proxies []Proxy
	names := []string{}
	verified := []string{}
	assets := map[string]string{}
	labels := map[string]string{}
	for _, id := range ids {
		a := st.Assets[id]
		if eligible(st, a, c, now) != "" {
			continue
		}
		m := a.Mihomo
		if p.Target == "stash" {
			m = a.Stash
		}
		m = cloneProxy(m)
		label := displayName(a, c.Display)
		if len(label) > 240 {
			label = "节点 · " + a.ID
		}
		if _, exists := labels[label]; exists {
			label = "节点 · " + a.ID
		}
		labels[label] = a.ID
		m["name"] = label
		names = append(names, label)
		if verifiedService(st, a, now) {
			verified = append(verified, label)
		}
		proxies = append(proxies, m)
		assets[id] = a.Revision
	}
	if len(proxies) == 0 {
		if p.Target == "nodes" {
			return nil, nil, nil, errors.New("没有可以交付给自有模板的合格节点")
		}
		proxies = []Proxy{}
		names = []string{"REJECT"}
	}
	doc := map[string]any{"proxies": proxies}
	sets := map[string][]byte{}
	if p.Target != "nodes" {
		strategy := c.Strategy
		if strategy == "" {
			strategy = "fallback"
		}
		if len(assets) == 0 {
			strategy = "select"
		}
		group := map[string]any{"name": "PROXY", "type": strategy, "proxies": names}
		if strategy != "select" {
			group["url"] = "https://www.gstatic.com/generate_204"
			group["interval"] = 300
		}
		chain := []string{"REJECT"}
		if chainEligible(st, c, now) {
			getName := func(id string) string {
				for name, aid := range labels {
					if aid == id {
						return name
					}
				}
				return ""
			}
			m := cloneProxy(st.Assets[c.Exit].Mihomo)
			m["name"] = "MAGICHUB-CHAIN-EXIT"
			m["dialer-proxy"] = getName(c.Entry)
			proxies = append(proxies, m)
			doc["proxies"] = proxies
			chain = []string{"MAGICHUB-CHAIN-EXIT"}
		}
		if len(verified) == 0 {
			verified = []string{"REJECT"}
		}
		doc["proxy-groups"] = []map[string]any{group, {"name": "CHAIN", "type": "select", "proxies": chain}, {"name": "VERIFIED", "type": "select", "proxies": verified}}
		rules := []string{}
		if host := protectedHost(public); host != "" {
			rules = append(rules, "DOMAIN,"+host+",DIRECT")
		}
		for _, r := range st.Rules {
			rules = append(rules, ruleLine(r))
		}
		ruleProviders := map[string]any{}
		for _, rs := range setList(st) {
			resourceKey := rs.ID + "-" + rs.SHA256[:16]
			b, e := yaml.Marshal(map[string]any{"payload": rs.Payload})
			if e != nil {
				return nil, nil, nil, e
			}
			sets[resourceKey] = b
			ruleProviders[rs.ID] = map[string]any{"type": "http", "behavior": "classical", "format": "yaml", "interval": 86400, "path": "./rules/" + resourceKey + ".yaml", "url": public + "/d/" + c.ID + "/" + token + "/rules/" + resourceKey + ".yaml"}
			rules = append(rules, "RULE-SET,"+rs.ID+","+rs.Policy)
		}
		if len(ruleProviders) > 0 {
			doc["rule-providers"] = ruleProviders
		}
		doc["rules"] = append(rules, "MATCH,PROXY")
		if p.Target == "mihomo" {
			doc["mixed-port"] = 7890
			doc["allow-lan"] = false
			doc["bind-address"] = "127.0.0.1"
			doc["mode"] = "rule"
			doc["log-level"] = "warning"
		}
	}
	if raw := st.Templates[c.Preset]; raw != "" && p.Target != "nodes" {
		t, e := parseTemplate(c.Preset, raw)
		if e != nil {
			return nil, nil, nil, e
		}
		t.apply(doc, p.Target)
	}
	if p.Target != "nodes" {
		applyFullBase(st, doc, labels, public, p.Target)
	}
	b, e := yaml.Marshal(doc)
	if e == nil && p.Target == "stash" {
		// Stash treats the first line as its update source. Use only this
		// channel's revocable address, never the upstream subscription.
		b = append([]byte("#SUBSCRIBED "+public+"/d/"+c.ID+"/"+token+"/config.yaml\n"), b...)
	}
	return b, sets, assets, e
}
func (h *Hub) publishAll(st *State) {

	for id, c := range st.Channels {
		if c.Revoked || c.Hold {
			continue
		}
		token := h.store.token(st.Epoch, id)
		b, r, a, e := build(st, c, h.public, token, time.Now())
		if e != nil {
			continue
		}
		dg := digest(b)
		cur := version(st, c.Version)
		if cur != nil && !cur.Revoked && cur.Digest == dg {
			continue
		}
		if cur != nil && cur.Revoked && cur.Digest == dg {
			continue
		}
		blocked := false
		for _, v := range st.Versions {
			if v.Channel == id && v.Digest == dg && v.Revoked {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		qualified := []string{}
		for aID := range a {
			if p, ok := preset(c.Preset); ok && p.Target != "nodes" && verifiedService(st, st.Assets[aID], time.Now()) {
				qualified = append(qualified, aID)
			}
		}
		v := Version{Verified: qualified, ID: random(12), Channel: id, Digest: dg, At: time.Now().UTC(), Body: b, Rules: r, Assets: a}
		st.Versions = append(st.Versions, v)
		c.Version = v.ID
		st.Channels[id] = c
		event(st, "配置已生成", fmt.Sprintf("%s · %d 节点", c.Preset, len(a)))
	}
	if len(st.Versions) > 50 {
		active := map[string]bool{}
		for _, c := range st.Channels {
			if !c.Revoked {
				active[c.Version] = true
			}
		}
		cutoff := len(st.Versions) - 50
		kept := st.Versions[:0]
		for i, v := range st.Versions {
			if i >= cutoff || active[v.ID] || v.Revoked {
				kept = append(kept, v)
			}
		}
		st.Versions = kept
	}
}
func version(st *State, id string) *Version {
	for i := len(st.Versions) - 1; i >= 0; i-- {
		if st.Versions[i].ID == id {
			return &st.Versions[i]
		}
	}
	return nil
}
func versionSafe(st *State, c Channel, v *Version) bool {
	if v == nil || v.Channel != c.ID || v.Revoked || c.Revoked {
		return false
	}
	for _, id := range v.Verified {
		if !verifiedService(st, st.Assets[id], time.Now()) {
			return false
		}
	}
	for id, rev := range v.Assets {
		a, ok := st.Assets[id]
		if !ok || a.Revision != rev || eligible(st, a, c, time.Now()) != "" {
			return false
		}
	}
	return true
}
