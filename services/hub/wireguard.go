package main

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

func exportWireGuard(p Proxy) (string, error) {
	keyOK := func(k string) bool { b, e := base64.StdEncoding.DecodeString(k); return e == nil && len(b) == 32 }
	var addresses []string
	for _, k := range []string{"ip", "ipv6"} {
		s := str(p, k)
		if s == "" {
			continue
		}
		a, e := netip.ParseAddr(s)
		if e != nil || a.Zone() != "" || (k == "ip") != a.Is4() {
			return "", bad("隧道接口地址无效")
		}
		addresses = append(addresses, netip.PrefixFrom(a, a.BitLen()).String())
	}
	priv, pub, psk := str(p, "private-key"), str(p, "public-key"), str(p, "pre-shared-key")
	if len(addresses) == 0 || !keyOK(priv) || !keyOK(pub) || psk != "" && !keyOK(psk) {
		return "", bad("接口地址或密钥格式无效")
	}
	if list, ok := p["reserved"].([]any); ok {
		for _, v := range list {
			if nint(v) != 0 {
				return "", bad("原生 WireGuard 接口不能保留该 reserved 设置")
			}
		}
	}
	allowedIPs, ok := p["allowed-ips"].([]any)
	if !ok || len(allowedIPs) == 0 {
		return "", bad("请在专用来源里显式填写 allowed-ips")
	}
	prefixes := []string{}
	for _, entry := range allowedIPs {
		s, ok := entry.(string)
		if !ok {
			return "", bad("隧道路由格式无效")
		}
		pref, e := netip.ParsePrefix(s)
		if e != nil || pref.Bits() == 0 {
			return "", bad("专用接入仅允许明确的子网，禁止默认路由")
		}
		prefixes = append(prefixes, pref.Masked().String())
	}
	content := fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = %s\n", priv, strings.Join(addresses, ", "))
	if m := nint(p["mtu"]); m != 0 {
		if m < 576 || m > 9000 {
			return "", bad("WireGuard MTU 无效")
		}
		content += fmt.Sprintf("MTU = %d\n", m)
	}
	content += fmt.Sprintf("\n[Peer]\nPublicKey = %s\n", pub)
	if psk != "" {
		content += "PresharedKey = " + psk + "\n"
	}
	content += "AllowedIPs = " + strings.Join(prefixes, ", ") + "\n"
	content += "Endpoint = " + net.JoinHostPort(str(p, "server"), fmt.Sprint(nint(p["port"]))) + "\n"
	return content, nil
}
func (h *Hub) wireGuard(w http.ResponseWriter, r *http.Request) {
	st, e := h.store.read()
	if e != nil {
		respond(w, e)
		return
	}
	a, ok := st.Assets[r.PathValue("id")]
	if !ok || a.Protocol != "wireguard" {
		failure(w, 404, "WireGuard 节点不存在")
		return
	}
	b, e := exportWireGuard(a.Mihomo)
	if e != nil {
		respond(w, e)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="magichub-tunnel.conf"`)
	_, _ = w.Write([]byte(b))
}
