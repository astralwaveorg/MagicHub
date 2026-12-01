package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestFullTemplateDelivery(t *testing.T) {
	now := time.Now()
	st := &State{Assets: map[string]Asset{}}
	for id, reg := range map[string]string{"fixture-sg": "SG", "fixture-jp": "JP", "fixture-hk": "HK"} {
		proxy := Proxy{"name": "fixture", "type": "direct"}
		st.Assets[id] = Asset{ID: id, Name: id, Mihomo: proxy, Stash: proxy, Evidence: Evidence{ExitRegion: reg, Until: now.Add(time.Hour)}}
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /base/{file}", serveBase)
	for _, p := range presets {
		b, _, _, e := build(st, Channel{Preset: p.ID}, "https://hub.example", "fixture", now)
		if e != nil {
			t.Fatal(e)
		}
		var doc struct {
			Groups []struct {
				Name, Type string
				Proxies    []string
			} `yaml:"proxy-groups"`
			Rules     []string
			Providers map[string]struct{ URL string } `yaml:"rule-providers"`
		}
		if e = yaml.Unmarshal(b, &doc); e != nil {
			t.Fatal(e)
		}
		if p.Target == "nodes" {
			if len(doc.Groups)+len(doc.Rules)+len(doc.Providers) != 0 {
				t.Fatal("router provider included full policy")
			}
			continue
		}
		if len(doc.Rules) != 64 || len(doc.Providers) != 62 || len(doc.Groups) != 66 || doc.Rules[0] != "DOMAIN,hub.example,DIRECT" || doc.Rules[len(doc.Rules)-1] != "MATCH,🐟 漏网之鱼" {
			t.Fatal("invalid reference rule order/count", p.ID)
		}
		for _, g := range doc.Groups {
			switch g.Name {
			case "🤖 ChatGPT":
				if g.Type != "fallback" || !slices.Equal(g.Proxies[:3], []string{regions["SG"], regions["JP"], regions["HK"]}) || slices.Contains(g.Proxies, "🎯 全球直连") {
					t.Fatal(g)
				}
			case "📹 Zoom":
				if g.Proxies[len(g.Proxies)-1] != "🎯 全球直连" {
					t.Fatal(g)
				}
			case "🇺🇸 美国节点":
				if !slices.Equal(g.Proxies, []string{"REJECT"}) {
					t.Fatal(g)
				}
			}
		}
		if p.ID == "stash" {
			for k, f := range foundation.Files {
				path := "/base/" + f.SHA + ".yaml"
				if doc.Providers["base-"+k].URL != "https://hub.example"+path {
					t.Fatal(k)
				}
				rec := httptest.NewRecorder()
				m.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
				body, _ := io.ReadAll(rec.Result().Body)
				if rec.Code != 200 || digest(body) != f.SHA || bytes.Count(body, []byte("\n  - ")) != f.Count {
					t.Fatal(k)
				}
			}
		}
	}
	for _, x := range []struct{ host, group string }{{"api.openai.com", "🤖 ChatGPT"}, {"192.168.1.1", "🎯 全球直连"}, {"router.home.arpa", "🎯 全球直连"}} {
		if r := baseMatch(x.host); r.Target != x.group {
			t.Fatal(x, r)
		}
	}
	empty := &State{}
	for host, want := range map[string]string{"api.openai.com": "REJECT", "zoom.us": "DIRECT"} {
		if a := explain(empty, Channel{Preset: "stash"}, host)["Action"]; a != want {
			t.Fatal(host, a)
		}
	}
}
