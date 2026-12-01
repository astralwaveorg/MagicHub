package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const bodyLimit = 2 << 20

// Bound memory independently from the eight-node request size of private OmniSub.
const maxSourceEntries = 4096
const maxPoolAssets = 8192

func sourceSizeError() error {
	return fmt.Errorf("单个订阅超过 %d 条，未替换上次结果", maxSourceEntries)
}

// yaml.v3 uses the named map type of its parent when decoding nested maps.
// Decode the document into ordinary maps so nested transport options have
// the same representation as URI input and assets reloaded from JSON.
type proxyDocument struct {
	Proxies []map[string]any `yaml:"proxies"`
}

var hostname = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$`)
var uuid = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)
var protocolFields = map[string]string{
	"ss":        "cipher password ip-version",
	"trojan":    "password sni alpn network ws-opts grpc-opts",
	"vless":     "uuid tls servername network ws-opts grpc-opts reality-opts client-fingerprint flow alpn packet-encoding",
	"vmess":     "uuid alterId cipher tls servername network ws-opts grpc-opts client-fingerprint alpn",
	"hysteria2": "password sni alpn obfs obfs-password up down fingerprint",
	"anytls":    "password sni alpn client-fingerprint fingerprint",
	"wireguard": "ip ipv6 private-key public-key pre-shared-key reserved mtu allowed-ips",
}
var ssCiphers = map[string]bool{
	"aes-128-gcm": true, "aes-192-gcm": true, "aes-256-gcm": true, "chacha20-ietf-poly1305": true, "xchacha20-ietf-poly1305": true,
	"2022-blake3-aes-128-gcm": true, "2022-blake3-aes-256-gcm": true, "2022-blake3-chacha20-poly1305": true,
}
var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("64:ff9b::/96"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
func lookup(ctx context.Context, host string, local bool) ([]netip.Addr, error) {
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return nil, errors.New("DNS 查询失败")
	}
	for _, a := range addrs {
		if a.IsLoopback() && local {
			continue
		}
		if !public(a) {
			return nil, errors.New("目标包含非公网地址")
		}
	}
	return addrs, nil
}
func externalURL(raw string, local bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && !(local && u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return nil, errors.New("地址须为 HTTPS，且不得包含用户信息或片段")
	}
	return u, nil
}
func fetch(ctx context.Context, raw string, local bool) ([]byte, error) {
	u, err := externalURL(raw, local)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(addr)
		if e != nil {
			return nil, e
		}
		ips, e := lookup(ctx, host, local)
		if e != nil {
			return nil, e
		}
		d := &net.Dialer{Timeout: 4 * time.Second}
		for _, ip := range ips {
			c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return c, nil
			}
		}
		return nil, errors.New("连接失败")
	}, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return errors.New("重定向次数过多")
		}
		_, e := externalURL(r.URL.String(), local)
		return e
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("无法创建请求")
	}
	req.Header.Set("User-Agent", "Mihomo/1.19 MagicHub")
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("上游连接失败或超时")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("上游 HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, bodyLimit+1))
	if err != nil || len(b) > bodyLimit {
		return nil, errors.New("响应无法读取或超过 2 MiB")
	}
	return b, nil
}
func str(m Proxy, k string) string { v, _ := m[k].(string); return v }
func nint(v any) int {
	switch i := v.(type) {
	case int:
		return i
	case float64:
		if i == float64(int(i)) {
			return int(i)
		}
	case json.Number:
		j, _ := strconv.Atoi(string(i))
		return j
	}
	return 0
}
func safeText(s string, n int) bool {
	return s != "" && len(s) <= n && !strings.ContainsAny(s, "\x00\r\n\t")
}
func isHost(s string) bool {
	if ip, e := netip.ParseAddr(s); e == nil {
		return ip.Zone() == ""
	}
	return hostname.MatchString(s) && !strings.HasSuffix(s, ".local") && strings.Contains(s, ".")
}
func allowed(value, options string) bool {
	return strings.Contains(" "+options+" ", " "+value+" ") && value != "" && !strings.Contains(value, " ")
}
func nodeReason(m Proxy, local bool) string {
	proto := str(m, "type")
	keys, ok := protocolFields[proto]
	if !ok {
		return "协议未列入转换能力范围"
	}
	port := nint(m["port"])
	host := str(m, "server")
	if !safeText(str(m, "name"), 256) || !isHost(host) || port < 1 || port > 65535 {
		return "名称、服务器或端口无效"
	}
	if ip, e := netip.ParseAddr(host); e == nil && !public(ip) && !(local && ip.IsLoopback()) {
		return "服务器使用非公网地址"
	}
	if v, ok := m["skip-cert-verify"]; ok && v != false {
		return "不接纳关闭 TLS 验证的节点"
	}
	for k, v := range m {
		if !allowed(k, "name type server port udp tfo skip-cert-verify "+keys) {
			return "包含尚未支持的连接字段"
		}
		switch k {
		case "tls", "udp", "tfo":
			if _, ok := v.(bool); !ok {
				return "布尔设置无效"
			}
		case "skip-cert-verify":
			if v != false {
				return "不接纳关闭 TLS 验证的节点"
			}
		case "up", "down":
			if nint(v) <= 0 {
				if val, ok := v.(string); !ok || !safeText(val, 32) {
					return "带宽设置无效"
				}
			}
		case "port", "alterId", "mtu":
			if nint(v) == 0 && !(k == "alterId" && fmt.Sprint(v) == "0") {
				return "数值字段无效"
			}
		case "alpn", "allowed-ips":
			l, ok := v.([]any)
			if !ok || len(l) > 16 {
				return "列表字段无效"
			}
			for _, x := range l {
				s, ok := x.(string)
				if !ok || !safeText(s, 250) {
					return "列表字段无效"
				}
			}
		case "reserved":
			l, ok := v.([]any)
			if !ok || len(l) != 3 {
				return "WireGuard reserved 无效"
			}
			for _, x := range l {
				if nint(x) < 0 || nint(x) > 255 || (nint(x) == 0 && fmt.Sprint(x) != "0") {
					return "WireGuard reserved 无效"
				}
			}
		case "ws-opts", "grpc-opts", "reality-opts":
			if !validTransport(k, v) {
				return "传输设置含未支持字段"
			}
		default:
			if s, ok := v.(string); !ok || !safeText(s, 512) {
				return "文本连接字段无效"
			}
		}
	}
	if allowed(proto, "ss trojan hysteria2 anytls") && str(m, "password") == "" {
		return "缺少认证密码"
	}
	if proto == "ss" && !ssCiphers[str(m, "cipher")] {
		return "Shadowsocks 加密方式不在支持范围"
	}
	if allowed(proto, "vless vmess") && !uuid.MatchString(str(m, "uuid")) {
		return "缺少有效 UUID"
	}
	if proto == "wireguard" && (str(m, "ip") == "" || str(m, "private-key") == "" || str(m, "public-key") == "") {
		return "缺少 WireGuard 地址或密钥"
	}
	if v := str(m, "network"); v != "" && !allowed(v, "tcp ws grpc") {
		return "传输类型不在支持范围"
	}
	return ""
}
func validTransport(k string, v any) bool {
	m, ok := v.(map[string]any)
	if !ok || len(m) > 8 {
		return false
	}
	choices := map[string]string{"ws-opts": "path headers", "grpc-opts": "grpc-service-name", "reality-opts": "public-key short-id support-x25519mlkem768"}
	for key, v := range m {
		if !allowed(key, choices[k]) {
			return false
		}
		if key == "support-x25519mlkem768" {
			if _, ok := v.(bool); !ok {
				return false
			}
			continue
		}
		if key == "headers" {
			h, ok := v.(map[string]any)
			if !ok || len(h) > 1 {
				return false
			}
			for hk, hv := range h {
				s, ok := hv.(string)
				if !strings.EqualFold(hk, "host") || !ok || !safeText(s, 255) {
					return false
				}
			}
		} else if s, ok := v.(string); !ok || !safeText(s, 512) {
			return false
		}
	}
	return true
}
func decode64(s string) ([]byte, error) {
	for _, e := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := e.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("base64 格式无效")
}
func ssURI(line string) (Proxy, bool) {
	raw, frag, _ := strings.Cut(strings.TrimPrefix(line, "ss://"), "#")
	name, e := url.PathUnescape(frag)
	if e != nil {
		return nil, false
	}
	if strings.Contains(raw, "?") {
		return nil, false
	}
	cred, host, found := strings.Cut(raw, "@")
	if !found {
		b, e := decode64(raw)
		if e != nil {
			return nil, false
		}
		i := strings.LastIndexByte(string(b), '@')
		if i < 0 {
			return nil, false
		}
		cred, host = string(b[:i]), string(b[i+1:])
	} else {
		cred, e = url.PathUnescape(cred)
		if e != nil {
			return nil, false
		}
		if b, e := decode64(cred); e == nil {
			cred = string(b)
		}
	}
	cipher, password, ok := strings.Cut(cred, ":")
	if !ok {
		return nil, false
	}
	server, p, e := net.SplitHostPort(strings.TrimSuffix(host, "/"))
	if e != nil {
		return nil, false
	}
	port, e := strconv.Atoi(p)
	if e != nil {
		return nil, false
	}
	if name == "" {
		name = server
	}
	return Proxy{"name": name, "type": "ss", "server": server, "port": port, "cipher": cipher, "password": password}, true
}

const tlsBypassReason = "节点要求跳过 TLS 证书校验"

// Providers often serialize their entire share form. Only discard settings
// whose value is explicitly inactive for the selected transport.
func vlessOptionIssue(q url.Values) string {
	for _, k := range []string{"insecure", "allowInsecure", "skip-cert-verify"} {
		if v, ok := q[k]; ok && (len(v) != 1 || (v[0] != "0" && v[0] != "false")) {
			return tlsBypassReason
		}
	}
	if v, ok := q["pcs"]; ok && (len(v) != 1 || v[0] != "") {
		return "VLESS 使用了尚不能保留的证书参数 pcs"
	}
	if v, ok := q["quicSecurity"]; ok && (len(v) != 1 || (v[0] != "" && v[0] != "none") || !allowed(q.Get("type"), "tcp ws grpc") && q.Get("type") != "") {
		return "VLESS 使用了尚不能保留的 QUIC 参数"
	}
	return ""
}

func rejectedURI(line string) string {
	u, err := url.Parse(line)
	if err != nil {
		return "分享链接格式无效"
	}
	if u.Scheme == "vless" {
		if q, e := url.ParseQuery(u.RawQuery); e == nil {
			if reason := vlessOptionIssue(q); reason != "" {
				return reason
			}
			if t := q.Get("type"); t != "" && !allowed(t, "tcp ws grpc") {
				return "VLESS 传输类型尚不支持"
			}
		}
		return "VLESS 链接参数无效或无法完整保留"
	}
	if !allowed(u.Scheme, "ss trojan hysteria2 hy2 vmess anytls") {
		return "分享链接的协议尚不支持"
	}
	return "分享链接中的认证或传输参数无法完整保留"
}

func uriNode(line string) (Proxy, bool) {
	if strings.HasPrefix(line, "vmess://") {
		return vmessURI(line)
	}
	if strings.HasPrefix(line, "ss://") {
		return ssURI(line)
	}
	u, e := url.Parse(line)
	if e != nil || u.User == nil || u.Hostname() == "" {
		return nil, false
	}
	p, e := strconv.Atoi(u.Port())
	if e != nil {
		return nil, false
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return nil, false
	}
	name := u.Fragment
	if name == "" {
		name = u.Hostname()
	}
	m := Proxy{"type": u.Scheme, "name": name, "server": u.Hostname(), "port": p}
	if u.Path != "" && u.Path != "/" {
		return nil, false
	}
	if _, has := u.User.Password(); has {
		return nil, false
	}
	switch u.Scheme {
	case "trojan", "hysteria2", "hy2", "anytls":
		if u.Scheme == "hy2" {
			m["type"] = "hysteria2"
		}
		m["password"] = u.User.Username()
		for k, v := range q {
			if len(v) != 1 {
				return nil, false
			}
			switch k {
			case "sni", "obfs", "obfs-password":
				m[k] = v[0]
			case "insecure", "allowInsecure":
				if v[0] != "0" && v[0] != "false" {
					return nil, false
				}
			case "alpn":
				l := []any{}
				for _, s := range strings.Split(v[0], ",") {
					l = append(l, s)
				}
				m[k] = l
			default:
				return nil, false
			}
		}
	case "vless":
		if vlessOptionIssue(q) != "" {
			return nil, false
		}
		m["uuid"] = u.User.Username()
		for k, v := range q {
			if len(v) != 1 {
				return nil, false
			}
			x := v[0]
			switch k {
			case "type":
				m["network"] = x
			case "sni":
				if x != "" {
					m["servername"] = x
				}
			case "encryption":
				if x != "none" {
					return nil, false
				}
			case "security":
				if x == "tls" || x == "reality" {
					m["tls"] = true
				} else if x != "none" {
					return nil, false
				}
			case "fp":
				if x != "" {
					m["client-fingerprint"] = x
				}
			case "flow":
				if x != "" {
					m["flow"] = x
				}
			case "alpn":
				a := []any{}
				for _, item := range strings.Split(x, ",") {
					a = append(a, item)
				}
				m["alpn"] = a
			case "headerType":
				if x != "none" {
					return nil, false
				}
			case "insecure", "allowInsecure", "skip-cert-verify", "pcs", "quicSecurity":
				// Verified as neutral before decoding.
			case "path", "host", "serviceName", "pbk", "sid":
			case "spx":
				if x != "/" && x != "" {
					return nil, false
				}
			default:
				return nil, false
			}
		}
		if q.Get("security") == "reality" {
			if q.Get("pbk") == "" || q.Get("sni") == "" {
				return nil, false
			}
			params := map[string]any{"public-key": q.Get("pbk")}
			if v := q.Get("sid"); v != "" {
				params["short-id"] = v
			}
			m["reality-opts"] = params
		} else if q.Has("pbk") || q.Has("sid") || q.Has("spx") {
			return nil, false
		}
		if !addURITransport(m, q.Get("type"), q.Get("path"), q.Get("host"), q.Get("serviceName")) {
			return nil, false
		}

	default:
		return nil, false
	}
	return m, true
}
func addURITransport(m Proxy, transport, path, host, service string) bool {
	switch transport {
	case "", "tcp":
		return path == "" && host == "" && service == ""
	case "ws":
		if service != "" {
			return false
		}
		params := map[string]any{}
		if path != "" {
			params["path"] = path
		}
		if host != "" {
			params["headers"] = map[string]any{"Host": host}
		}
		if len(params) > 0 {
			m["ws-opts"] = params
		}
		return true
	case "grpc":
		if path != "" || host != "" || service == "" {
			return false
		}
		m["grpc-opts"] = map[string]any{"grpc-service-name": service}
		return true
	}
	return false
}
func vmessURI(line string) (Proxy, bool) {
	data, e := decode64(strings.TrimPrefix(line, "vmess://"))
	if e != nil {
		return nil, false
	}
	var j map[string]json.RawMessage
	if json.Unmarshal(data, &j) != nil {
		return nil, false
	}
	fields := map[string]string{}
	for k, v := range j {
		if !allowed(k, "v ps add port id aid scy net type host path tls sni alpn fp") {
			return nil, false
		}
		var x string
		if json.Unmarshal(v, &x) != nil {
			if k != "port" && k != "aid" && k != "v" {
				return nil, false
			}
			x = string(v)
		}
		fields[k] = x
	}
	if x := fields["type"]; x != "" && x != "none" {
		return nil, false
	}
	if x := fields["v"]; x != "" && x != "2" {
		return nil, false
	}
	port, e := strconv.Atoi(fields["port"])
	if e != nil {
		return nil, false
	}
	if fields["ps"] == "" {
		fields["ps"] = fields["add"]
	}
	m := Proxy{"type": "vmess", "name": fields["ps"], "server": fields["add"], "port": port, "uuid": fields["id"]}
	if x := fields["aid"]; x != "" {
		i, e := strconv.Atoi(x)
		if e != nil || i < 0 || i > 65535 {
			return nil, false
		}
		m["alterId"] = i
	}
	cipher := fields["scy"]
	if cipher == "" {
		cipher = "auto"
	}
	m["cipher"] = cipher
	if x := fields["tls"]; x == "tls" {
		m["tls"] = true
	} else if x != "" && x != "none" {
		return nil, false
	}
	if x := fields["sni"]; x != "" {
		m["servername"] = x
	}
	if x := fields["fp"]; x != "" {
		m["client-fingerprint"] = x
	}
	if x := fields["alpn"]; x != "" {
		a := []any{}
		for _, v := range strings.Split(x, ",") {
			a = append(a, v)
		}
		m["alpn"] = a
	}
	transport := fields["net"]
	if transport != "" {
		m["network"] = transport
	}
	if !addURITransport(m, transport, fields["path"], fields["host"], "") {
		return nil, false
	}
	return m, true
}

type sourceEntry struct {
	node Proxy
	item ImportIssue
}

func splitNodes(b []byte) ([]sourceEntry, importIssues, error) {
	rej := importIssues{}
	var doc proxyDocument
	if yaml.Unmarshal(b, &doc) == nil && len(doc.Proxies) > 0 {
		if len(doc.Proxies) > maxSourceEntries {
			return nil, nil, sourceSizeError()
		}
		entries := make([]sourceEntry, 0, len(doc.Proxies))
		for i, m := range doc.Proxies {
			entries = append(entries, sourceEntry{m, proxyIssue(i+1, m)})
		}
		return entries, rej, nil
	}
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "\ufeff"))
	lower := strings.ToLower(s[:min(len(s), 128)])
	if strings.HasPrefix(lower, "<html") || strings.HasPrefix(lower, "<!doctype html") {
		return nil, rej, errors.New("来源返回了网页，请检查是否使用了订阅地址")
	}
	if b, e := decode64(s); e == nil {
		s = strings.TrimSpace(string(b))
	}
	var nodes []sourceEntry
	pos := 0
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pos++
		if pos > maxSourceEntries {
			return nil, nil, sourceSizeError()
		}
		if m, ok := uriNode(line); ok {
			nodes = append(nodes, sourceEntry{m, proxyIssue(pos, m)})
		} else {
			rej.add(rejectedURI(line), uriIssue(pos, line))
		}
	}
	if len(nodes) == 0 {
		if len(rej) == 1 {
			for reason := range rej {
				return nil, rej, errors.New(reason)
			}
		}
		if len(rej) > 0 {
			return nil, rej, errors.New("订阅中的节点均未导入，请查看各项原因")
		}
		return nil, rej, errors.New("上游未提供可识别节点")
	}
	return nodes, rej, nil
}

type Converter struct{ Base, Revision string }

var conversionClient = &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c Converter) render(ctx context.Context, nodes []Proxy, target string) (map[string]Proxy, error) {
	b, err := yaml.Marshal(map[string]any{"proxies": nodes})
	if err != nil {
		return nil, err
	}
	return c.renderData(ctx, b, "text/yaml", target, "")
}
func (c Converter) renderData(ctx context.Context, b []byte, media, target, udp string) (map[string]Proxy, error) {
	if len(b) > 61440 {
		return nil, errors.New("转换分批超限")
	}
	q := url.Values{"target": {target}, "list": {"true"}, "url": {"data:" + media + ";base64," + base64.StdEncoding.EncodeToString(b)}, "expand": {"false"}, "emoji": {"false"}, "append_type": {"false"}, "config": {"data:,enable_rule_generator%3Dfalse"}}
	if udp != "" {
		q.Set("udp", udp)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.Base+"/sub?"+q.Encode(), nil)
	if err != nil {
		return nil, errors.New("转换器地址无效")
	}
	rsp, err := conversionClient.Do(req)
	if err != nil {
		return nil, errors.New("OmniSub 连接失败")
	}
	defer rsp.Body.Close()
	if rsp.StatusCode != 200 {
		// v1.12.1 explicitly reports that *none* of these entries can be
		// represented. Other 400s (e.g. a broken template) remain fatal.
		if rsp.StatusCode == http.StatusBadRequest {
			msg, _ := io.ReadAll(io.LimitReader(rsp.Body, 512))
			if strings.HasPrefix(string(msg), "Invalid request: none of the parsed proxy nodes can be represented by the selected output target.") {
				return map[string]Proxy{}, nil
			}
		}
		return nil, fmt.Errorf("OmniSub HTTP %d", rsp.StatusCode)
	}
	out, err := io.ReadAll(io.LimitReader(rsp.Body, bodyLimit+1))
	if err != nil || len(out) > bodyLimit {
		return nil, errors.New("OmniSub 响应超限")
	}
	var p proxyDocument
	if yaml.Unmarshal(out, &p) != nil {
		return nil, errors.New("OmniSub 响应不是节点列表")
	}
	r := map[string]Proxy{}
	for _, m := range p.Proxies {
		name := str(m, "name")
		if name == "" || r[name] != nil {
			return nil, errors.New("OmniSub 返回无效节点标识")
		}
		r[name] = m
	}
	return r, nil
}

// v1.12.1's Clash-YAML reader and share-link reader handle implicit
// Trojan TLS differently. Retry only the representable TCP subset, using
// explicit per-bucket UDP and the same exact field check on the output.
func (c Converter) stashTrojan(ctx context.Context, input []Proxy, out map[string]Proxy) error {
	groups := map[string][]string{}
	for _, m := range input {
		if str(m, "type") != "trojan" || exact(m, out[str(m, "name")], "stash") || (str(m, "network") != "" && str(m, "network") != "tcp") || m["tfo"] == true || m["ws-opts"] != nil || m["grpc-opts"] != nil {
			continue
		}
		q := url.Values{}
		if s := str(m, "sni"); s != "" {
			q.Set("sni", s)
		}
		if list, ok := m["alpn"].([]any); ok {
			v := []string{}
			for _, part := range list {
				v = append(v, fmt.Sprint(part))
			}
			q.Set("alpn", strings.Join(v, ","))
		}
		u := url.URL{Scheme: "trojan", User: url.User(str(m, "password")), Host: net.JoinHostPort(str(m, "server"), fmt.Sprint(nint(m["port"]))), RawQuery: q.Encode(), Fragment: str(m, "name")}
		k := ""
		if v, ok := m["udp"].(bool); ok {
			k = strconv.FormatBool(v)
		}
		groups[k] = append(groups[k], u.String())
	}
	for udp, lines := range groups {
		result, e := c.renderData(ctx, []byte(strings.Join(lines, "\n")), "text/plain", "stash", udp)
		if e != nil {
			return e
		}
		for _, m := range input {
			id := str(m, "name")
			if exact(m, result[id], "stash") {
				out[id] = result[id]
			}
		}
	}
	return nil
}

func semantic(m Proxy, target string) []byte {
	n := Proxy{}
	for k, v := range m {
		if k == "name" {
			continue
		}
		if (k == "udp" || k == "tfo" || k == "tls" || k == "skip-cert-verify") && v == false {
			continue
		}
		if k == "network" && v == "tcp" {
			continue
		}
		if k == "alterId" && nint(v) == 0 {
			continue
		}
		if k == "sni" && target == "stash" && allowed(str(m, "type"), "vless vmess") {
			k = "servername"
		}
		if k == "auth" && target == "stash" && str(m, "type") == "hysteria2" {
			k = "password"
		}
		n[k] = v
	}
	b, _ := json.Marshal(n)
	return b
}
func exact(input, output Proxy, target string) bool {
	if target == "stash" && output != nil {
		for _, pair := range [][2]string{{"sni", "servername"}, {"auth", "password"}} {
			_, a := output[pair[0]]
			_, b := output[pair[1]]
			if a && b {
				return false
			}
		}
	}
	return output != nil && bytes.Equal(semantic(input, "clash"), semantic(output, target))
}
func convert(ctx context.Context, c Converter, source Source, b, key []byte, local bool) ([]Asset, importIssues, error) {
	ns, r, e := splitNodes(b)
	if e != nil {
		return nil, r, e
	}
	var as []Asset
	var batch []Proxy
	originals := map[string]Asset{}
	meta := map[string]ImportIssue{}
	for _, entry := range ns {
		m, item := entry.node, entry.item
		if reason := nodeReason(m, local); reason != "" {
			r.add(reason, item)
			continue
		}
		typ := str(m, "type")
		if typ == "wireguard" && source.Kind != "wireguard" {
			r.add("WireGuard 必须作为专用来源添加", item)
			continue
		}
		if source.Kind == "wireguard" && typ != "wireguard" {
			r.add("专用来源只接纳 WireGuard", item)
			continue
		}
		rev := digest(semantic(m, "clash"))
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write([]byte("asset:" + source.ID + ":" + rev))
		id := hex.EncodeToString(mac.Sum(nil)[:12])
		if _, ok := originals[id]; ok {
			item.SameAs = meta[id].Position
			r.add("来源内重复连接", item)
			continue
		}
		meta[id] = item
		originals[id] = Asset{ID: id, Source: source.ID, Name: str(m, "name"), Protocol: typ, Revision: rev}
		m["name"] = id
		batch = append(batch, m)
	}
	for i := 0; i < len(batch); i += 8 {
		end := min(i+8, len(batch))
		sub := batch[i:end]
		mh, e := c.render(ctx, sub, "clash")
		if e != nil {
			return nil, r, e
		}
		var stInput []Proxy
		for _, m := range sub {
			if str(m, "type") != "wireguard" {
				stInput = append(stInput, m)
			}
		}
		st := map[string]Proxy{}
		if len(stInput) > 0 {
			st, e = c.render(ctx, stInput, "stash")
			if e == nil {
				e = c.stashTrojan(ctx, stInput, st)
			}
			if e != nil {
				return nil, r, e
			}
		}
		for _, m := range sub {
			id := str(m, "name")
			a := originals[id]
			if !exact(m, mh[id], "clash") {
				r.add("Mihomo 无法确认完整保留连接参数", meta[id])
				continue
			}
			a.Mihomo = mh[id]
			if a.Protocol == "wireguard" {
				a.StashReason = "Stash 未开放 WireGuard 交付"
			} else if exact(m, st[id], "stash") {
				a.Stash = st[id]
			} else {
				a.StashReason = "Stash 未完整保留连接参数"
			}
			as = append(as, a)
		}
	}
	if len(as) == 0 {
		return nil, r, errors.New("没有可以无损接纳的节点")
	}
	return as, r, nil
}
