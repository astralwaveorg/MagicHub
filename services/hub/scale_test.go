package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSubscriptionCountsEntriesNotComments(t *testing.T) {
	const link = "trojan://fixture@outside.example:443#Node"
	lines := strings.Repeat("# note\n\n", 5000) + strings.Repeat(link+"\n", 512)
	for _, v := range []string{lines, base64.StdEncoding.EncodeToString([]byte(lines))} {
		entries, _, err := splitNodes([]byte(v))
		if err != nil || len(entries) != 512 || entries[511].item.Position != 512 {
			t.Fatal(len(entries), err)
		}
	}
	for _, v := range []string{strings.Repeat("x://unsupported\n", maxSourceEntries+1), "proxies:\n" + strings.Repeat("  - {name: n}\n", maxSourceEntries+1)} {
		entries, _, err := splitNodes([]byte(v))
		if err == nil || len(entries) > 0 {
			t.Fatal("accepted partial oversized source")
		}
	}
}
func TestYAMLTransportAndTargetRefusal(t *testing.T) {
	entries, _, err := splitNodes([]byte("proxies:\n  - {name: w, server: outside.example, port: 443, type: trojan, password: fixture, network: ws, ws-opts: {path: /p, headers: {Host: outside.example}}}\n"))
	if err != nil || len(entries) != 1 || nodeReason(entries[0].node, false) != "" {
		t.Fatal("lost nested YAML transport")
	}
	var status int
	var body string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); fmt.Fprint(w, body) }))
	defer s.Close()
	c := Converter{Base: s.URL}
	for _, tc := range []struct {
		code int
		msg  string
		skip bool
	}{{400, "Invalid request: none of the parsed proxy nodes can be represented by the selected output target.", true}, {400, "Invalid request: broken base template", false}, {503, "temporary failure", false}} {
		status, body = tc.code, tc.msg
		subset, e := c.render(context.Background(), []Proxy{entries[0].node}, "stash")
		if (e == nil) != tc.skip || len(subset) != 0 {
			t.Fatal(tc.code, e)
		}
	}
}
func TestScheduledQueueDrainsNewNodesAndRetries(t *testing.T) {
	now := time.Now()
	st := State{Assets: map[string]Asset{}, Settings: Settings{IntervalMinutes: 60}}
	for i := range 500 {
		id := fmt.Sprint(i)
		st.Assets[id] = Asset{ID: id}
	}
	st.Assets["retry"] = Asset{ID: "retry", Evidence: Evidence{Checked: now.Add(-6 * time.Minute), Failures: 1}}
	st.Assets["cooldown"] = Asset{ID: "cooldown", Evidence: Evidence{Checked: now.Add(-6 * time.Minute), Failures: 3}}
	seen := map[string]bool{}
	for i := range 26 {
		batch := probeCandidates(&st, "", "", 20, true, now)
		if i == 0 && batch[0].ID != "retry" {
			t.Fatal("retry starved")
		}
		for _, a := range batch {
			if seen[a.ID] || a.ID == "cooldown" {
				t.Fatal("repeated early")
			}
			seen[a.ID] = true
			a.Evidence = Evidence{Checked: now}
			st.Assets[a.ID] = a
		}
	}
	if len(seen) != 501 {
		t.Fatal(len(seen))
	}
}
