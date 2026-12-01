package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var buildRevision = "dev"

type Hub struct {
	store                         *Store
	public, web, engine, probeURL string
	converter                     Converter
	local, secure                 bool
	work                          chan struct{}
	mu                            sync.Mutex
	sessions                      map[string]time.Time
	loginWindow                   time.Time
	attempts                      int
}
type clientError string

func (e clientError) Error() string { return string(e) }
func bad(s string) error            { return clientError(s) }
func eq(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
func get(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
func respond(w http.ResponseWriter, e error) {
	if e == nil {
		reply(w, 200, map[string]bool{"ok": true})
		return
	}
	var ce clientError
	if errors.As(e, &ce) {
		failure(w, 400, ce.Error())
		return
	}
	failure(w, 500, "保存失败，请检查服务和数据卷")
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimit+65536)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		failure(w, 400, "请求格式无效或超限")
		return false
	}
	return true
}
func (h *Hub) auth(r *http.Request) bool {
	c, e := r.Cookie("mh_session")
	if e != nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return time.Now().Before(h.sessions[digest([]byte(c.Value))])
}
func (h *Hub) cookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "mh_session", Value: value, Path: "/", HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func (h *Hub) limitLogin() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.loginWindow) > time.Minute {
		h.loginWindow = time.Now()
		h.attempts = 0
	}
	h.attempts++
	return h.attempts <= 10
}
func (h *Hub) login(w http.ResponseWriter, r *http.Request) {
	if !h.limitLogin() {
		failure(w, 429, "请求过多，请一分钟后重试")
		return
	}
	var in struct{ Password, Token string }
	if !decode(w, r, &in) {
		return
	}
	st, e := h.store.read()
	if e != nil {
		respond(w, e)
		return
	}
	if len(st.Password) == 0 {
		if !validNewPassword(in.Password) {
			failure(w, 400, "密码至少 6 位，且包含字母和数字。")
			return
		}
		if !eq(digest([]byte(in.Token)), st.Bootstrap) || !time.Now().Before(st.BootstrapUntil) {
			failure(w, 403, "首次设置码无效或已过期")
			return
		}
		password := hashPassword(in.Password)
		e = h.store.change(func(s *State) error {
			if len(s.Password) != 0 || !eq(digest([]byte(in.Token)), s.Bootstrap) || !time.Now().Before(s.BootstrapUntil) {
				return bad("首次设置码无效")
			}
			s.Password = password
			s.Bootstrap = ""
			s.BootstrapUntil = time.Time{}
			event(s, "管理员已初始化", "")
			return nil
		})
		if e != nil {
			respond(w, e)
			return
		}
	} else if !verifyPassword(st.Password, in.Password) {
		failure(w, 403, "密码错误")
		return
	}
	t := random(32)
	h.mu.Lock()
	for k, expiry := range h.sessions {
		if time.Now().After(expiry) {
			delete(h.sessions, k)
		}
	}
	if len(h.sessions) >= 100 {
		for k := range h.sessions {
			delete(h.sessions, k)
			break
		}
	}
	h.sessions[digest([]byte(t))] = time.Now().Add(12 * time.Hour)
	h.mu.Unlock()
	h.cookie(w, t, 43200)
	respond(w, nil)
}
func (h *Hub) dashboard(w http.ResponseWriter, r *http.Request, agent bool) {
	st, e := h.store.read()
	if e != nil {
		respond(w, e)
		return
	}
	var sources []map[string]any
	for _, s := range st.Sources {
		row := map[string]any{"ID": s.ID, "Name": s.Name, "Kind": s.Kind, "Status": s.Status, "Checked": s.Checked, "RetryAt": s.RetryAt, "Count": s.Count, "Excluded": s.Excluded}
		if !agent {
			row["Issues"] = s.Issues
		}
		sources = append(sources, row)
	}
	var nodes []map[string]any
	for _, a := range st.Assets {
		points := []PointReceipt{}
		for _, p := range st.Receipts {
			if p.Asset == a.ID && time.Since(p.At) < 36*time.Hour {
				points = append(points, p)
			}
		}
		reused := reusedEvidence(st, a)
		ev := a.Evidence
		ev.ExitKey = ""
		wgReason := ""
		if a.Protocol == "wireguard" {
			if _, e := exportWireGuard(a.Mihomo); e != nil {
				wgReason = e.Error()
			}
		}
		baseReason := eligible(st, a, Channel{}, time.Now())
		nodes = append(nodes, map[string]any{"ID": a.ID, "Name": a.Name, "Source": a.Source, "Protocol": a.Protocol, "Evidence": ev, "Points": points, "Reused": reused, "WireGuardReason": wgReason, "Reason": baseReason, "StashReason": a.StashReason, "ObservedBy": "本节点经 Mihomo 请求固定端点；服务实际通过须另有设备回执"})
	}
	data := map[string]any{"Sources": sources, "Nodes": nodes, "Revision": buildRevision}
	if !agent {
		var channels []map[string]any
		for _, c := range st.Channels {
			v := version(st, c.Version)
			a := map[string]any{"ID": c.ID, "Preset": c.Preset, "Name": c.Name, "Version": c.Version, "Revoked": c.Revoked, "Ready": versionSafe(st, c, v), "Group": c.Group, "Strategy": c.Strategy, "Hold": c.Hold}
			if !c.Revoked {
				a["URL"] = h.public + "/d/" + c.ID + "/" + h.store.token(st.Epoch, c.ID) + "/config.yaml"
			}
			if v != nil {
				a["Digest"] = v.Digest
				a["At"] = v.At
				a["Count"] = len(v.Assets)
				if c.ReceiptVersion == v.ID {
					a["Receipt"] = c.ReceiptStage
				}
			}
			channels = append(channels, a)
		}
		sets := setList(st)
		for i := range sets {
			sets[i].URL = ""
			sets[i].Payload = nil
		}
		data["Alerts"] = recentIncidents(st, time.Now())
		data["Presets"] = presets
		data["BasePolicies"] = policyNames()
		points := []map[string]string{}
		for _, p := range st.Points {
			points = append(points, map[string]string{"ID": p.ID, "Name": p.Name, "Asset": p.Asset})
		}
		data["Points"] = points
		data["Channels"] = channels
		data["Rules"] = st.Rules
		data["RuleSets"] = sets
		data["Settings"] = st.Settings
	}
	reply(w, 200, data)
}
func (h *Hub) withWork(w http.ResponseWriter) bool {
	select {
	case h.work <- struct{}{}:
		return true
	default:
		failure(w, 409, "已有同步或探测正在运行")
		return false
	}
}
func (h *Hub) sourceAdd(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Kind, Input string }
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Input = strings.TrimSpace(in.Input)
	if !safeText(in.Name, 96) || !allowed(in.Kind, "subscription manual vps wireguard") || len(in.Input) > bodyLimit {
		failure(w, 400, "来源名称、类别或内容无效")
		return
	}
	if in.Kind == "subscription" {
		if _, e := externalURL(in.Input, h.local); e != nil {
			failure(w, 400, e.Error())
			return
		}
	}
	if in.Kind == "vps" {
		if in.Input != "" {
			failure(w, 400, "自建来源使用推送，无需输入内容")
			return
		}
	} else if in.Input == "" {
		failure(w, 400, "请输入来源内容")
		return
	}
	s := Source{ID: random(12), Name: in.Name, Kind: in.Kind, Input: in.Input, Revision: random(12), Status: "尚未同步"}
	var token string
	if s.Kind == "vps" {
		token = random(32)
		s.PushHash = digest([]byte(token))
		s.Status = "等待推送"
	}
	e := h.store.change(func(st *State) error {
		if len(st.Sources) >= 16 {
			return bad("来源达到 16 个上限")
		}
		st.Sources[s.ID] = s
		event(st, "添加来源", s.ID)
		return nil
	})
	if e != nil {
		respond(w, e)
		return
	}
	reply(w, 201, map[string]string{"ID": s.ID, "PushToken": token})
}
func (h *Hub) sourceUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct{ Input string }
	if !decode(w, r, &in) {
		return
	}
	in.Input = strings.TrimSpace(in.Input)
	if in.Input == "" || len(in.Input) > bodyLimit {
		failure(w, 400, "请输入有效来源内容")
		return
	}
	respond(w, h.store.change(func(st *State) error {
		s, ok := st.Sources[id]
		if !ok || s.Kind == "vps" {
			return bad("来源不存在或不接受此操作")
		}
		if s.Kind == "subscription" {
			if _, e := externalURL(in.Input, h.local); e != nil {
				return bad(e.Error())
			}
		}
		s.Input = in.Input
		s.Revision = random(12)
		s.Status = "待重新同步"
		s.Excluded, s.Issues = nil, nil
		s.RetryAt = time.Time{}
		st.Sources[id] = s
		event(st, "修改来源", id)
		return nil
	}))
}
func (h *Hub) sourceRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, e := h.store.read()
	if e != nil {
		respond(w, e)
		return
	}
	s, ok := st.Sources[id]
	if !ok {
		failure(w, 404, "来源不存在")
		return
	}
	if !h.withWork(w) {
		return
	}
	defer func() { <-h.work }()
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	if e = h.syncSource(ctx, id, s.Revision, nil, 0); e != nil {
		failure(w, 422, e.Error())
		return
	}
	respond(w, nil)
}
func (h *Hub) sourceDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	respond(w, h.store.change(func(st *State) error {
		if _, ok := st.Sources[id]; !ok {
			return bad("来源不存在")
		}
		delete(st.Sources, id)
		for key, a := range st.Assets {
			if a.Source == id {
				delete(st.Assets, key)
			}
		}
		event(st, "撤销来源", id)
		h.publishAll(st)
		return nil
	}))
}
func (h *Hub) push(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, e := h.store.read()
	if e != nil {
		respond(w, e)
		return
	}
	s, ok := st.Sources[id]
	if !ok || s.Kind != "vps" || !bearer(r, s.PushHash) {
		failure(w, 404, "地址无效")
		return
	}
	var in struct {
		Sequence uint64
		At       time.Time
		Content  string
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Sequence <= s.Sequence || time.Since(in.At) > 5*time.Minute || time.Until(in.At) > time.Minute || len(in.Content) > bodyLimit {
		failure(w, 400, "推送已失效或序号无效")
		return
	}
	if !h.withWork(w) {
		return
	}
	defer func() { <-h.work }()
	if e = h.syncSource(r.Context(), id, s.Revision, []byte(in.Content), in.Sequence); e != nil {
		failure(w, 422, e.Error())
		return
	}
	respond(w, nil)
}
func bearer(r *http.Request, hash string) bool {
	v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && len(v) == 43 && eq(digest([]byte(v)), hash)
}
func (h *Hub) channel(w http.ResponseWriter, r *http.Request) {
	var in struct{ Preset, Name, Group, Strategy, Display, Entry, Exit string }
	if !decode(w, r, &in) {
		return
	}
	p, ok := preset(in.Preset)
	if !ok {
		failure(w, 400, "预设无效")
		return
	}
	if in.Name != "" && !safeText(in.Name, 100) || in.Strategy != "" && !allowed(in.Strategy, "select fallback url-test") || in.Display != "" && !allowed(in.Display, "original region") {
		failure(w, 400, "配置参数无效")
		return
	}
	if (in.Entry != "" || in.Exit != "") && (p.Target != "mihomo" || in.Entry == "" || in.Exit == "" || in.Entry == in.Exit) {
		failure(w, 400, "两跳只支持 Mihomo 完整配置，且需要两个不同节点")
		return
	}
	var c Channel
	e := h.store.change(func(st *State) error {
		if in.Group != "" {
			if _, ok := st.Sources[in.Group]; !ok {
				return bad("指定来源不存在")
			}
		}
		if in.Entry != "" {
			if _, ok := st.Assets[in.Entry]; !ok {
				return bad("入口不存在")
			}
			if _, ok := st.Assets[in.Exit]; !ok {
				return bad("出口不存在")
			}
		}
		if in.Name == "" {
			for _, prev := range st.Channels {
				if prev.Preset == p.ID && prev.Name == "" && !prev.Revoked {
					c = prev
					return nil
				}
			}
		}
		active := 0
		for _, x := range st.Channels {
			if !x.Revoked {
				active++
			}
		}
		if active >= 30 || len(st.Channels) >= 1000 {
			return bad("配置达到数量上限")
		}
		c = Channel{ID: random(12), Preset: p.ID, Name: in.Name, Group: in.Group, Strategy: in.Strategy, Display: in.Display, Entry: in.Entry, Exit: in.Exit}
		st.Channels[c.ID] = c
		h.publishAll(st)
		c = st.Channels[c.ID]
		event(st, "签发地址", p.ID)
		return nil
	})
	if e != nil {
		respond(w, e)
		return
	}
	st, e := h.store.read()
	if e != nil {
		respond(w, e)
		return
	}
	reply(w, 200, map[string]any{"ID": c.ID, "URL": h.public + "/d/" + c.ID + "/" + h.store.token(st.Epoch, c.ID) + "/config.yaml", "Ready": versionSafe(st, c, version(st, c.Version))})
}
func (h *Hub) download(w http.ResponseWriter, r *http.Request) {
	st, e := h.store.read()
	if e != nil {
		failure(w, 503, "服务暂不可用")
		return
	}
	id, t := r.PathValue("id"), r.PathValue("token")
	c, ok := st.Channels[id]
	if !ok || c.Revoked || !eq(t, h.store.token(st.Epoch, id)) {
		failure(w, 404, "地址无效")
		return
	}
	v := version(st, c.Version)
	if !versionSafe(st, c, v) {
		failure(w, 409, "暂时没有可安全交付的配置")
		return
	}
	name := r.PathValue("name")
	b := v.Body
	if name != "" {
		key, ok := strings.CutSuffix(name, ".yaml")
		if !ok {
			failure(w, 404, "规则资源不存在")
			return
		}
		b = v.Rules[key]
		if len(b) == 0 {
			for i := len(st.Versions) - 1; i >= 0; i-- {
				prev := &st.Versions[i]
				if len(prev.Rules[key]) > 0 && versionSafe(st, c, prev) {
					b = prev.Rules[key]
					break
				}
			}
		}
		if len(b) == 0 {
			failure(w, 404, "规则资源不存在")
			return
		}
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="magichub.yaml"`)
	w.Header().Set("ETag", "\""+digest(b)+"\"")
	if r.Header.Get("If-None-Match") == w.Header().Get("ETag") {
		w.WriteHeader(304)
		return
	}
	n, err := w.Write(b)
	if err == nil && n == len(b) && r.Method == http.MethodGet && name == "" && c.ReceiptVersion != v.ID {
		// Record a served body, never a HEAD, a 304, a rule fetch or a device import.
		if err := h.store.change(func(st *State) error {
			cur, ok := st.Channels[id]
			if ok && !cur.Revoked && cur.Version == v.ID && cur.ReceiptVersion != v.ID {
				cur.ReceiptVersion, cur.ReceiptStage = v.ID, "downloaded"
				st.Channels[id] = cur
			}
			return nil
		}); err != nil {
			log.Print("configuration download receipt could not be saved")
		}
	}
}
func (h *Hub) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if _, e := h.store.read(); e != nil {
			failure(w, 503, "数据不可读")
			return
		}
		reply(w, 200, map[string]string{"revision": buildRevision})
	})
	m.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		reply(w, 200, map[string]bool{"authenticated": h.auth(r), "setup": len(st.Password) == 0})
	})
	m.HandleFunc("POST /api/login", h.login)
	m.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, e := r.Cookie("mh_session"); e == nil {
			h.mu.Lock()
			delete(h.sessions, digest([]byte(c.Value)))
			h.mu.Unlock()
		}
		h.cookie(w, "", -1)
		respond(w, nil)
	})
	m.HandleFunc("GET /base/{file}", serveBase)
	m.HandleFunc("GET /d/{id}/{token}/config.yaml", h.download)
	m.HandleFunc("GET /d/{id}/{token}/rules/{name}", h.download)
	m.HandleFunc("POST /push/{id}", h.push)
	m.HandleFunc("GET /agent/v1/alerts", h.agentAlerts)
	m.HandleFunc("GET /agent/v1/status", func(w http.ResponseWriter, r *http.Request) {
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		if !bearer(r, st.AgentHash) {
			failure(w, 404, "地址无效")
			return
		}
		h.dashboard(w, r, true)
	})
	m.HandleFunc("GET /api/nodes/{id}/wireguard", h.wireGuard)
	h.pointRoutes(m)
	m.HandleFunc("GET /api/dashboard", func(w http.ResponseWriter, r *http.Request) { h.dashboard(w, r, false) })
	m.HandleFunc("POST /api/sources", h.sourceAdd)
	m.HandleFunc("PATCH /api/sources/{id}", h.sourceUpdate)
	m.HandleFunc("POST /api/sources/{id}/sync", h.sourceRun)
	m.HandleFunc("DELETE /api/sources/{id}", h.sourceDelete)
	m.HandleFunc("POST /api/probe", h.probeRoute)
	m.HandleFunc("POST /api/channels", h.channel)
	h.operations(m)
	h.templateRoutes(m)
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFile(w, r, filepath.Join(h.web, "index.html"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") || r.URL.Path == "/favicon.svg" || strings.HasPrefix(r.URL.Path, "/brand/") {
			http.FileServer(http.Dir(h.web)).ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			publicRoute := allowed(r.URL.Path, "/api/session /api/login")
			if !publicRoute && !h.auth(r) {
				failure(w, 401, "请重新登录")
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("Origin") != h.public {
				failure(w, 403, "请求来源不匹配")
				return
			}
		}
		m.ServeHTTP(w, r)
	})
}
func (h *Hub) probeRoute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source, ID string
		Budget     int
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Budget < 1 || in.Budget > 30 {
		failure(w, 400, "每次探测预算须在 1–30 个之间")
		return
	}
	if !h.withWork(w) {
		return
	}
	defer func() { <-h.work }()
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	respond(w, h.probeBatch(ctx, in.Source, in.ID, in.Budget))
}
func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
func run() error {
	dir := get("HUB_DATA", "./data")
	if len(os.Args) > 1 && os.Args[1] == "restore" {
		if len(os.Args) != 3 {
			return errors.New("usage: hub restore BACKUP_DB")
		}
		return restore(dir, os.Args[2])
	}
	s, e := openStore(dir)
	if e != nil {
		return e
	}
	defer s.db.Close()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "reset-password":
			if len(os.Args) != 2 {
				return errors.New("usage: hub reset-password < private-input")
			}
			return resetPassword(s, os.Stdin)
		case "bootstrap":
			token := random(24)
			e = s.change(func(st *State) error {
				if len(st.Password) > 0 {
					return bad("管理员已初始化")
				}
				st.Bootstrap = digest([]byte(token))
				st.BootstrapUntil = time.Now().Add(15 * time.Minute)
				return nil
			})
			if e == nil {
				fmt.Println(token)
			}
			return e
		case "backup":
			if len(os.Args) != 3 {
				return errors.New("usage: hub backup BACKUP_DB")
			}
			return backup(s, os.Args[2])
		default:
			return errors.New("usage: hub [bootstrap|reset-password|backup FILE|restore FILE]")
		}
	}
	public := strings.TrimRight(get("HUB_PUBLIC", "http://127.0.0.1:4180"), "/")
	u, e := url.Parse(public)
	if e != nil || u.Host == "" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackHost(u.Hostname()))) {
		return errors.New("HUB_PUBLIC must be an HTTPS origin or loopback HTTP")
	}
	local := os.Getenv("HUB_TEST_LOOPBACK") == "1"
	if local && (u.Scheme != "http" || !isLoopbackHost(u.Hostname())) {
		return errors.New("test mode requires loopback HTTP")
	}
	base := strings.TrimRight(get("HUB_OMNISUB", "http://127.0.0.1:42550"), "/")
	ou, e := url.Parse(base)
	if e != nil || ou.Scheme != "http" || ou.Host == "" || ou.Path != "" || ou.User != nil || ou.RawQuery != "" || ou.Fragment != "" || (!isLoopbackHost(ou.Hostname()) && ou.Hostname() != "omnisub") {
		return errors.New("HUB_OMNISUB must point to loopback or the private omnisub service")
	}
	probe := get("HUB_PROBE_URL", "https://www.cloudflare.com/cdn-cgi/trace")
	if !local && probe != "https://www.cloudflare.com/cdn-cgi/trace" {
		return errors.New("a custom probe target is only available in isolated test mode")
	}
	h := &Hub{store: s, public: public, web: get("HUB_WEB", "../../apps/web/dist"), engine: get("HUB_MIHOMO", "mihomo"), probeURL: probe,
		converter: Converter{Base: base, Revision: "v1.12.1"}, local: local, secure: u.Scheme == "https", work: make(chan struct{}, 1), sessions: map[string]time.Time{}}
	addr := get("HUB_LISTEN", "127.0.0.1:4180")
	if local {
		host, _, e := net.SplitHostPort(addr)
		if e != nil || !isLoopbackHost(host) {
			return errors.New("test listener must use loopback")
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	if !local || os.Getenv("HUB_TEST_DISABLE_SCHEDULE") != "1" {
		go h.schedule(ctx)
	}
	srv := &http.Server{Addr: addr, Handler: h.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 7 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	go func() {
		<-ctx.Done()
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		_ = srv.Shutdown(c)
	}()
	log.Printf("MagicHub %s listening on %s", buildRevision, addr)
	e = srv.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
func isLoopbackHost(host string) bool { return host == "127.0.0.1" || host == "::1" }
func intParam(s string, def int) int {
	v, e := strconv.Atoi(s)
	if e != nil {
		return def
	}
	return v
}
