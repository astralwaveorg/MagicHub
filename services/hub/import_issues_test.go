package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestIssueEntriesAfterRejections(t *testing.T) {
	const id = "116d76eb-5d54-4354-9d4e-2dece879006b"
	input := "# heading\n\nunknown://sensitive@node.example#private\nvless://" + id + "@node.example:443?insecure=1#东京\ntrojan://privatepass@192.168.1.1:443#privatepass"
	_, report, err := convert(context.Background(), Converter{}, Source{}, []byte(base64.StdEncoding.EncodeToString([]byte(input))), nil, false)
	if err == nil || len(report) != 3 {
		t.Fatal("expected three excluded groups")
	}
	if x := report[tlsBypassReason][0]; x.Position != 2 || x.Name != "东京" || x.Protocol != "vless" {
		t.Fatal("missing safe identification")
	}
	if x := report["服务器使用非公网地址"][0]; x.Position != 3 || x.Name != "" {
		t.Fatal("credential used as name")
	}
	raw, _ := json.Marshal(report)
	for _, secret := range []string{id, "private", "192.168", "node.example", "sensitive", "://"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("report leaked a connection field")
		}
	}
}
func TestCountOnlySyncBackfill(t *testing.T) {
	now := time.Now()
	s := Source{Kind: "subscription", Checked: now, Excluded: map[string]int{"old": 1}}
	if !sourceDue(s, now, time.Hour) {
		t.Fatal("old report not refreshed")
	}
	s.RetryAt = now.Add(time.Minute)
	if sourceDue(s, now, time.Hour) {
		t.Fatal("ignored retry timer")
	}
	s.RetryAt = time.Time{}
	s.Issues = importIssues{"old": {{Position: 2}}}
	if sourceDue(s, now, time.Hour) {
		t.Fatal("repeated backfill")
	}
}
