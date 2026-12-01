package main

import (
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Administrators edit the safe, device-specific part of a full configuration.
// Nodes, credentials, final fallback, hosted resources and the loopback binding
// are composed exclusively by build(). OpenClash never enters this path.
type deviceTemplate struct {
	Port *int `yaml:"mixed-port,omitempty"`
	DNS  *struct {
		Servers []string `yaml:"nameserver"`
	} `yaml:"dns,omitempty"`
	Groups []templateGroup `yaml:"proxy-groups,omitempty"`
	Rules  []string        `yaml:"rules,omitempty"`
}
type templateGroup struct {
	Name    string   `yaml:"name"`
	Type    string   `yaml:"type"`
	Members []string `yaml:"proxies"`
}

var groupLabel = regexp.MustCompile(`^[\p{L}][\p{L}\p{N}_-]{0,39}$`)

func parseTemplate(id, raw string) (deviceTemplate, error) {
	var t deviceTemplate
	p, ok := preset(id)
	if !ok || p.Target == "nodes" {
		return t, bad("路由器只下载节点，请在 OpenClash 中管理模板")
	}
	if strings.TrimSpace(raw) == "" {
		return t, nil
	}
	if len(raw) > 32<<10 {
		return t, bad("模板超过 32 KiB")
	}
	dec := yaml.NewDecoder(strings.NewReader(raw))
	dec.KnownFields(true)
	if e := dec.Decode(&t); e != nil || dec.Decode(new(any)) != io.EOF {
		return t, bad("模板格式无效。只支持 mixed-port、dns.nameserver、proxy-groups 和 rules，请对照示例检查字段和缩进")
	}
	if t.Port == nil && t.DNS == nil && t.Groups == nil && t.Rules == nil {
		return t, bad("模板没有可应用的设置；要恢复内置模板，请清空内容")
	}
	if t.Port != nil && (p.Target != "mihomo" || *t.Port < 1024 || *t.Port > 65535) {
		return t, bad("本地端口只适用于 Mihomo，范围为 1024–65535")
	}
	if t.DNS != nil {
		if len(t.DNS.Servers) < 1 || len(t.DNS.Servers) > 8 {
			return t, bad("请填写 1–8 个 DNS 服务器")
		}
		for _, s := range t.DNS.Servers {
			if ip, e := netip.ParseAddr(s); e == nil && public(ip) {
				continue
			}
			u, e := url.Parse(s)
			if e != nil || u.Scheme != "https" || !isHost(u.Hostname()) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/dns-query" || (u.Port() != "" && u.Port() != "443") {
				return t, bad("DNS 请填写公网 IP 或 HTTPS 的 /dns-query 地址")
			}
			if ip, e := netip.ParseAddr(u.Hostname()); e == nil && !public(ip) {
				return t, bad("DNS 地址不能指向内网或回环")
			}
		}
	}
	if len(t.Groups) > 16 || len(t.Rules) > 300 {
		return t, bad("模板最多添加 16 个策略组和 300 条规则")
	}
	names := map[string]bool{}
	for _, g := range t.Groups {
		if !groupLabel.MatchString(g.Name) || allowed(strings.ToUpper(g.Name), "DIRECT REJECT GLOBAL PASS COMPATIBLE REJECT-DROP PROXY CHAIN VERIFIED MAGICHUB-CHAIN-EXIT") || names[g.Name] || g.Type != "select" || len(g.Members) < 1 || len(g.Members) > 3 {
			return t, bad("自定义组须使用唯一名称和 select 类型，且至少包含一个代理组")
		}
		for _, v := range g.Members {
			if !allowed(v, "PROXY VERIFIED CHAIN") || p.Target == "stash" && v == "CHAIN" {
				return t, bad("组成员只能引用可用的内置代理组：PROXY、VERIFIED 或 Mihomo 的 CHAIN")
			}
		}
		names[g.Name] = true
	}
	for i, line := range t.Rules {
		r, ok := templateRule(line)
		v := r
		if names[r.Policy] {
			v.Policy = "PROXY"
		}
		if !ok || !validateRule(v) || p.Target == "stash" && r.Policy == "CHAIN" {
			return t, bad(fmt.Sprintf("模板第 %d 条规则的类型、匹配值或策略无效", i+1))
		}
	}
	return t, nil
}
func templateRule(line string) (Rule, bool) {
	f := strings.Split(line, ",")
	if len(f) != 3 && !(len(f) == 4 && f[3] == "no-resolve" && strings.HasPrefix(f[0], "IP-CIDR")) {
		return Rule{}, false
	}
	return Rule{f[0], f[1], f[2]}, true
}
func (t deviceTemplate) apply(doc map[string]any, target string) {
	if t.Port != nil {
		doc["mixed-port"] = *t.Port
	}
	if t.DNS != nil {
		dns := map[string]any{"nameserver": t.DNS.Servers}
		if target == "mihomo" {
			dns["enable"] = true
		}
		doc["dns"] = dns
	}
	groups := doc["proxy-groups"].([]map[string]any)
	for _, g := range t.Groups {
		groups = append(groups, map[string]any{"name": g.Name, "type": g.Type, "proxies": g.Members})
	}
	doc["proxy-groups"] = groups
	rules := doc["rules"].([]string)
	rules = rules[:len(rules)-1]
	for _, line := range t.Rules {
		r, _ := templateRule(line)
		rules = append(rules, ruleLine(r))
	}
	doc["rules"] = append(rules, "MATCH,PROXY")
}
func (h *Hub) templateRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/templates/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, e := parseTemplate(id, ""); e != nil {
			respond(w, e)
			return
		}
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		raw := st.Templates[id]
		reply(w, 200, map[string]any{"Text": raw, "Base": digest([]byte(raw)), "Rules": foundation.Rules, "Groups": foundation.Groups})
	})
	edit := func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var in struct{ Text, Base string }
		if !decode(w, r, &in) {
			return
		}
		t, e := parseTemplate(id, in.Text)
		if e != nil {
			respond(w, e)
			return
		}
		var result map[string]any
		compile := func(st *State) error {
			if digest([]byte(st.Templates[id])) != in.Base {
				return bad("模板已在其他窗口修改，请重新载入")
			}
			if st.Templates == nil {
				st.Templates = map[string]string{}
			}
			if strings.TrimSpace(in.Text) == "" {
				delete(st.Templates, id)
			} else {
				st.Templates[id] = in.Text
			}
			affected, held := 0, 0
			for _, c := range st.Channels {
				if c.Preset == id && !c.Revoked {
					if c.Hold {
						held++
					} else {
						affected++
					}
				}
			}
			body, _, a, e := build(st, Channel{Preset: id}, h.public, "preview", time.Now())
			if e != nil {
				return e
			}
			// Project only non-secret compiler output. Never return proxy credentials,
			// provider URLs or the signed Stash update header with a preview.
			var sample struct {
				Rules []string `yaml:"rules"`
				Port  int      `yaml:"mixed-port"`
			}
			if err := yaml.Unmarshal(body, &sample); err != nil {
				return bad("生成预览失败")
			}
			result = map[string]any{"RuleOrder": sample.Rules, "Port": sample.Port, "Active": affected, "Held": held, "Nodes": len(a), "Rules": len(t.Rules), "Groups": len(t.Groups), "Base": digest([]byte(st.Templates[id]))}
			return nil
		}
		if r.Method == "PUT" {
			e = h.store.change(func(st *State) error {
				if err := compile(st); err != nil {
					return err
				}
				now := time.Now()
				h.publishAll(st)
				for _, c := range st.Channels {
					if c.Preset != id || c.Hold || c.Revoked {
						continue
					}
					b, _, _, err := build(st, c, h.public, h.store.token(st.Epoch, c.ID), now)
					v := version(st, c.Version)
					if err != nil || v == nil || v.Revoked || v.Digest != digest(b) {
						return bad("此模板不能安全发布到已有地址，仍保留上一版")
					}
				}
				event(st, "更新设备模板", id)
				return nil
			})
		} else {
			var st *State
			st, e = h.store.read()
			if e == nil {
				e = compile(st)
			}
		}
		if e != nil {
			respond(w, e)
			return
		}
		reply(w, 200, result)
	}
	m.HandleFunc("POST /api/templates/{id}/preview", edit)
	m.HandleFunc("PUT /api/templates/{id}", edit)
}
