package main

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestConversionRejectsMissingAuthenticationOrTransport(t *testing.T) {
	baseline := Proxy{"name": "node", "type": "vless", "server": "node.example.com", "port": 443, "uuid": "116d76eb-5d54-4354-9d4e-2dece879006b", "tls": true, "network": "ws", "ws-opts": map[string]any{"path": "/authenticated"}}
	if reason := nodeReason(baseline, false); reason != "" {
		t.Fatal(reason)
	}
	for _, field := range []string{"uuid", "tls", "ws-opts", "network"} {
		rendered := cloneProxy(baseline)
		delete(rendered, field)
		if exact(baseline, rendered, "stash") {
			t.Fatalf("accepted conversion without %s", field)
		}
	}
	bad := cloneProxy(baseline)
	bad["skip-cert-verify"] = true
	if nodeReason(bad, false) == "" {
		t.Fatal("accepted TLS verification downgrade")
	}
}
func TestStrictFirstMatchAndNoDirectFallback(t *testing.T) {
	st := &State{Rules: []Rule{
		{"DOMAIN", "api.example.test", "CHAIN"},
		{"DOMAIN-SUFFIX", "example.test", "DIRECT"},
	}}
	result := explain(st, Channel{}, "API.EXAMPLE.TEST.")
	if result["Action"] != "REJECT" || result["Policy"] != "CHAIN" {
		t.Fatal(result)
	}
	if result = explain(st, Channel{}, "api.other.test"); result["Action"] != "REJECT" {
		t.Fatal(result)
	}
	b, _, _, e := build(st, Channel{Preset: "linux"}, "https://magichub.test", "", time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(b), "MATCH,PROXY") || strings.Count(string(b), "- REJECT") != 2 {
		t.Fatal(string(b))
	}
}
func TestDownloadVersionCannotReofferExpiredOrChangedCredential(t *testing.T) {
	t0 := time.Now()
	a := Asset{ID: "node", Revision: "old", Evidence: Evidence{Until: t0.Add(time.Hour)}}
	st := &State{Assets: map[string]Asset{"node": a}}
	ch := Channel{ID: "channel", Preset: "linux"}
	ver := Version{Channel: ch.ID, Assets: map[string]string{"node": a.Revision}}
	if !versionSafe(st, ch, &ver) {
		t.Fatal("valid version rejected")
	}
	a.Revision = "new"
	st.Assets[a.ID] = a
	if versionSafe(st, ch, &ver) {
		t.Fatal("old credentials could be downloaded")
	}
	a.Revision = "old"
	a.Evidence.Until = t0.Add(-time.Second)
	st.Assets[a.ID] = a
	if versionSafe(st, ch, &ver) {
		t.Fatal("expired evidence could be downloaded")
	}
	a.Evidence.Until = t0.Add(time.Hour)
	st.Assets[a.ID] = a
	revokeVersion(&ver)
	if versionSafe(st, ch, &ver) {
		t.Fatal("could download a revoked version")
	}
}
func TestPublicAddressGate(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "169.254.169.254", "::1", "fd00::1", "::ffff:192.168.0.1", "64:ff9b::1", "2002::1"} {
		if public(netip.MustParseAddr(ip)) {
			t.Fatal("accepted special-use address", ip)
		}
	}
	for _, ip := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !public(netip.MustParseAddr(ip)) {
			t.Fatal("rejected public IP", ip)
		}
	}
}
