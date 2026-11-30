package main

import (
	"strings"
	"testing"
)

func TestProviderVLESSForm(t *testing.T) {
	const base = "vless://116d76eb-5d54-4354-9d4e-2dece879006b@node.example.com:443?encryption=none&headerType=none&insecure=0&pcs=&quicSecurity=none&sni=tls.example.com&fp=chrome"
	for _, extra := range []string{"&security=reality&type=tcp&flow=xtls-rprx-vision&pbk=key&sid=ab&path=&host=&serviceName=", "&security=tls&type=ws&host=front.example.com&path=%2Ftest&serviceName="} {
		p, ok := uriNode(base + extra)
		if !ok || nodeReason(p, false) != "" {
			t.Fatal("rejected neutral form defaults")
		}
		shard := cloneProxy(p)
		shard["sni"] = p["servername"]
		delete(shard, "servername")
		if !exact(p, shard, "stash") {
			t.Fatal("lost equivalent Stash SNI")
		}
		for _, k := range []string{"sni", "uuid", "tls", "client-fingerprint", "flow", "reality-opts", "ws-opts"} {
			if _, ok := shard[k]; ok {
				modified := cloneProxy(shard)
				delete(modified, k)
				if exact(p, modified, "stash") {
					t.Fatal("accepted loss of", k)
				}
			}
		}
		shard["servername"] = "unexpected.example.com"
		if exact(p, shard, "stash") {
			t.Fatal("ambiguous SNI")
		}
		for _, mut := range [][2]string{{"insecure=0", "insecure=1"}, {"insecure=0", "insecure=0&insecure=1"}, {"pcs=", "pcs=required-pin"}, {"quicSecurity=none", "quicSecurity=aes-128-gcm"}, {"headerType=none", "unrecognized=private-data"}} {
			line := strings.Replace(base+extra, mut[0], mut[1], 1)
			if _, ok := uriNode(line); ok {
				t.Fatal("accepted", mut[0])
			}
			_, counts, err := splitNodes([]byte(line))
			if err == nil || len(counts) != 1 {
				t.Fatal("missing exclusion")
			}
			for reason := range counts {
				if strings.Contains(reason, "private-data") || strings.Contains(reason, "required-pin") {
					t.Fatal("leaked parameter")
				}
				if strings.Contains(mut[1], "insecure=1") && reason != tlsBypassReason {
					t.Fatal("wrong TLS exclusion")
				}
			}
		}
	}
}
