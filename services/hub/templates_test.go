package main

import (
	"strings"
	"testing"
	"time"
)

func TestTemplateGroupsAndProtectedRules(t *testing.T) {
	raw := "proxy-groups: [{name: Work, type: select, proxies: [PROXY]}]\nrules: [\"DOMAIN-SUFFIX,example.org,Work\", \"DOMAIN,protected.example,REJECT\"]"
	st := &State{Templates: map[string]string{"linux": raw}, Rules: []Rule{{"DOMAIN", "home.example.org", "DIRECT"}}}
	c := Channel{Preset: "linux"}
	for _, x := range []struct{ host, layer, action string }{{"api.example.org", "设备模板", "REJECT"}, {"home.example.org", "私有", "DIRECT"}, {"protected.example", "管理入口", "DIRECT"}} {
		result := explain(st, c, x.host, "protected.example")
		if result["Layer"] != x.layer || result["Action"] != x.action {
			t.Fatal(result)
		}
	}
	for _, raw := range []string{"mixed-port: 80", "allow-lan: true", "proxy-groups: [{name: A, type: select, proxies: [DIRECT]}]", "rules: [\"MATCH,DIRECT\"]", "proxies: []", "{}\n---\nrules: []", "null", "dns: {nameserver: [127.0.0.1]}"} {
		if _, err := parseTemplate("linux", raw); err == nil {
			t.Fatal("accepted unsupported template", raw)
		}
	}
	if _, err := parseTemplate("stash", "mixed-port: 8080"); err == nil {
		t.Fatal("Stash accepted Mihomo listener")
	}
	b, _, _, err := build(st, c, "https://protected.example", "test", time.Now())
	if err != nil || !strings.Contains(string(b), "base-geosite-openai") {
		t.Fatal("default fallback changed")
	}
}
