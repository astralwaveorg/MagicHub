package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const ingestVersion = "ingest-v3"

func (h *Hub) syncSource(ctx context.Context, id, revision string, uploaded []byte, seq uint64) error {
	st, e := h.store.read()
	if e != nil {
		return e
	}
	s, ok := st.Sources[id]
	if !ok || s.Revision != revision {
		return bad("来源已改变")
	}
	b := uploaded
	if b == nil {
		if s.Kind == "subscription" {
			b, e = fetch(ctx, s.Input, h.local)
		} else if s.Kind != "vps" {
			b = []byte(s.Input)
		} else {
			return bad("VPS 等待推送")
		}
	}
	var nodes []Asset
	var excluded importIssues
	snapshot := digest(append([]byte(ingestVersion+":"+h.converter.Revision+":"), b...))
	unchanged := e == nil && s.Count > 0 && s.Status == "已同步" && s.Snapshot == snapshot
	if e == nil && !unchanged {
		nodes, excluded, e = convert(ctx, h.converter, s, b, h.store.key, h.local)
	}
	cause := e
	e = h.store.change(func(st *State) error {
		current, ok := st.Sources[id]
		if !ok || current.Revision != revision || (seq > 0 && seq <= current.Sequence) {
			return bad("来源已改变或推送序号过期")
		}
		current.Checked = time.Now().UTC()
		if unchanged {
			current.Checked = time.Now().UTC()
			if seq > 0 {
				current.Sequence = seq
			}
			st.Sources[id] = current
			return nil
		}
		total := len(nodes)
		for _, a := range st.Assets {
			if a.Source != id {
				total++
			}
		}
		if cause == nil && total > maxPoolAssets {
			cause = fmt.Errorf("节点池超过 %d 个，未替换上次结果", maxPoolAssets)
		}
		current.Excluded = excluded.counts()
		current.Issues = excluded
		if cause == nil && current.Count >= 5 && len(nodes)*2 < current.Count {
			cause = errors.New("节点减少超过一半，保留上次快照")
		}
		if cause != nil {
			current.Status = cause.Error()
			current.FailureCount++
			current.RetryAt = current.Checked.Add(time.Duration(1<<min(current.FailureCount, 6)) * time.Minute)
			event(st, "来源同步失败", id+" "+current.Status)
		} else {
			existing := map[string]Asset{}
			for key, a := range st.Assets {
				if a.Source == id {
					existing[key] = a
					delete(st.Assets, key)
				}
			}
			for _, a := range nodes {
				if previous, ok := existing[a.ID]; ok && previous.Revision == a.Revision {
					a.Evidence = previous.Evidence
					delete(existing, a.ID)
				}
				st.Assets[a.ID] = a
			}
			for i := range st.Versions {
				for id := range existing {
					if _, ok := st.Versions[i].Assets[id]; ok {
						revokeVersion(&st.Versions[i])
						break
					}
				}
			}
			current.Snapshot = snapshot
			current.IngestVersion = ingestVersion
			current.Status = "已同步"
			current.RetryAt = time.Time{}
			if current.FailureCount > 0 {
				event(st, "来源同步恢复", id)
			}
			current.FailureCount = 0
			current.Count = len(nodes)
			if seq > 0 {
				current.Sequence = seq
			}
			event(st, "来源已同步", id)
			h.publishAll(st)
		}
		st.Sources[id] = current
		return nil
	})
	if e != nil {
		return e
	}
	return cause
}

type observation struct{ Region, Service, IP string }

func (h *Hub) probe(ctx context.Context, a Asset, target string, testService bool) (observation, error, bool) {
	// Resolve once and pass the vetted IP to the probe engine. Explicit SNI retains the original DNS identity.
	host := str(a.Mihomo, "server")
	ips, e := lookup(ctx, host, h.local)
	if e != nil {
		return observation{}, e, false
	}
	p := cloneProxy(a.Mihomo)
	p["server"] = ips[0].String()
	if allowed(a.Protocol, "trojan hysteria2 anytls") && str(p, "sni") == "" {
		p["sni"] = host
	}
	if allowed(a.Protocol, "vless vmess") && p["tls"] == true && str(p, "servername") == "" {
		p["servername"] = host
	}
	if str(p, "network") == "ws" && p["ws-opts"] == nil {
		p["ws-opts"] = map[string]any{"headers": map[string]any{"Host": host}}
	}
	if w, ok := p["ws-opts"].(map[string]any); ok && w["headers"] == nil {
		copy := map[string]any{}
		for k, v := range w {
			copy[k] = v
		}
		copy["headers"] = map[string]any{"Host": host}
		p["ws-opts"] = copy
	}
	p["name"] = "probe"
	bind, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return observation{}, e, true
	}
	port := bind.Addr().(*net.TCPAddr).Port
	_ = bind.Close()
	dir, e := os.MkdirTemp("", "magichub-probe-")
	if e != nil {
		return observation{}, e, true
	}
	defer os.RemoveAll(dir)
	pwd := random(18)
	config := map[string]any{"mixed-port": port, "bind-address": "127.0.0.1", "allow-lan": false, "mode": "rule", "log-level": "silent",
		"authentication": []string{"probe:" + pwd}, "proxies": []Proxy{p}, "rules": []string{"MATCH,probe"}}
	b, e := yaml.Marshal(config)
	if e != nil {
		return observation{}, e, true
	}
	path := filepath.Join(dir, "probe.yaml")
	if e = os.WriteFile(path, b, 0600); e != nil {
		return observation{}, e, true
	}
	procctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(procctx, h.engine, "-d", dir, "-f", path)
	cmd.Env = append(os.Environ(), "GOMAXPROCS=2")
	if e = cmd.Start(); e != nil {
		return observation{}, errors.New("Mihomo 无法启动"), true
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	started := false
	for i := 0; i < 45; i++ {
		conn, e := net.DialTimeout("tcp", addr, 80*time.Millisecond)
		if e == nil {
			conn.Close()
			started = true
			break
		}
		select {
		case <-ctx.Done():
			return observation{}, ctx.Err(), true
		case <-time.After(60 * time.Millisecond):
		}
	}
	if !started {
		return observation{}, errors.New("Mihomo 未就绪或不接纳该节点"), true
	}
	proxy := &url.URL{Scheme: "http", Host: addr, User: url.UserPassword("probe", pwd)}
	response, e := probeHTTP(ctx, target, proxy)
	if e == nil && testService {
		response.Service = "当前未知"
		if serviceReach(ctx, proxy) {
			response.Service = "HTTPS 首页可达"
		}
	}
	return response, e, false
}
func probeHTTP(ctx context.Context, target string, proxy *url.URL) (observation, error) {
	tr := &http.Transport{DisableKeepAlives: true, TLSHandshakeTimeout: 4 * time.Second}
	if proxy != nil {
		tr.Proxy = http.ProxyURL(proxy)
	}
	cl := &http.Client{Transport: tr, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, "GET", target, nil)
	if e != nil {
		return observation{}, e
	}
	r, e := cl.Do(req)
	if e != nil {
		return observation{}, errors.New("测试端点无有效响应")
	}
	defer r.Body.Close()
	b, e := io.ReadAll(io.LimitReader(r.Body, 8193))
	if e != nil || len(b) > 8192 || r.StatusCode != 200 {
		return observation{}, errors.New("测试端点无有效响应")
	}
	var region, ip string
	for _, line := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(line, "=")
		if k == "ip" {
			if x, e := netip.ParseAddr(v); e == nil && public(x) {
				ip = x.Unmap().String()
			}
		}
		if k == "loc" && len(v) == 2 && v[0] >= 'A' && v[0] <= 'Z' && v[1] >= 'A' && v[1] <= 'Z' {
			region = v
		}
	}
	if region == "" || ip == "" {
		return observation{}, errors.New("测试端点返回无法验证")
	}
	return observation{Region: region, IP: ip}, nil
}
func serviceReach(ctx context.Context, proxy *url.URL) bool {
	tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, TLSHandshakeTimeout: 4 * time.Second}
	cl := &http.Client{Transport: tr, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://www.wikipedia.org/", nil)
	if e != nil {
		return false
	}
	r, e := cl.Do(req)
	if e != nil {
		return false
	}
	defer r.Body.Close()
	return r.StatusCode == 200 && strings.HasPrefix(r.Header.Get("Content-Type"), "text/html")
}

// Automatic jobs drain all due work across bounded batches. A failed node
// gets two early retries, then cools down so it cannot occupy the queue.
func probeWait(e Evidence, interval time.Duration) time.Duration {
	if e.Status == "探测器或共同目标异常；保留未过期证据" {
		return max(5*time.Minute, min(interval, 30*time.Minute))
	}
	if e.Failures == 1 || e.Failures == 2 {
		return 5 * time.Minute
	}
	if e.Failures >= 3 {
		return max(interval, time.Hour*time.Duration(1<<min(e.Failures-3, 4)))
	}
	return interval
}
func probeCandidates(st *State, source, id string, budget int, auto bool, now time.Time) []Asset {
	var normal, retries []Asset
	for _, a := range st.Assets {
		if source != "" && a.Source != source || id != "" && a.ID != id || a.Protocol == "wireguard" {
			continue
		}
		wait := 5 * time.Minute
		if auto {
			wait = probeWait(a.Evidence, time.Duration(st.Settings.IntervalMinutes)*time.Minute)
		}
		if id == "" && now.Sub(a.Evidence.Checked) < wait {
			continue
		}
		if auto && a.Evidence.Failures > 0 && a.Evidence.Failures < 3 {
			retries = append(retries, a)
		} else {
			normal = append(normal, a)
		}
	}
	for _, list := range [][]Asset{normal, retries} {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Evidence.Checked.Equal(list[j].Evidence.Checked) {
				return list[i].ID < list[j].ID
			}
			return list[i].Evidence.Checked.Before(list[j].Evidence.Checked)
		})
	}
	n := min(len(retries), max(1, budget/4))
	out := append([]Asset{}, retries[:n]...)
	out = append(out, normal[:min(len(normal), budget-len(out))]...)
	return append(out, retries[n:n+min(len(retries)-n, budget-len(out))]...)
}
func (h *Hub) probeBatch(ctx context.Context, source, id string, budget int) error {
	return h.runProbeBatch(ctx, source, id, budget, false)
}
func (h *Hub) runProbeBatch(ctx context.Context, source, id string, budget int, automatic bool) error {
	st, err := h.store.read()
	if err != nil {
		return err
	}
	as := probeCandidates(st, source, id, budget, automatic, time.Now())
	if len(as) == 0 {
		return bad("当前范围没有待测节点")
	}
	cctx, cc := context.WithTimeout(ctx, 8*time.Second)
	_, direct := probeHTTP(cctx, h.probeURL, nil)
	cc()
	results := map[string]Evidence{}
	degraded := false
	var mu sync.Mutex
	var workers sync.WaitGroup
	jobs := make(chan Asset, len(as))
	for _, a := range as {
		jobs <- a
	}
	close(jobs)
	for range min(2, len(as)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for a := range jobs {
				if ctx.Err() != nil {
					return
				}
				pctx, pc := context.WithTimeout(ctx, 11*time.Second)
				obs, err, engineError := h.probe(pctx, a, h.probeURL, st.Settings.ServiceProbe)
				pc()
				e := a.Evidence
				now := time.Now().UTC()
				e.Checked = now
				e.LastFailure = ""
				if err != nil {
					switch err.Error() {
					case "DNS 查询失败", "目标包含非公网地址", "测试端点无有效响应", "测试端点返回无法验证", "Mihomo 无法启动", "Mihomo 未就绪或不接纳该节点":
						e.LastFailure = err.Error()
					default:
						e.LastFailure = "这次测试未完成"
					}
				}
				switch {
				case err == nil:
					e.Status = "基础可达"
					e.Failures = 0
					e.ExitRegion = obs.Region
					e.ExitFamily = "IPv4"
					if addr, parseErr := netip.ParseAddr(obs.IP); parseErr == nil && addr.Is6() {
						e.ExitFamily = "IPv6"
					}
					e.ExitKey = h.store.exitKey(obs.IP)
					e.Until = now.Add(36 * time.Hour)
					if obs.Service != "" {
						e.Service.Status = obs.Service
						e.Service.ReachableAt = now
						if obs.Service == "HTTPS 首页可达" {
							e.Service.ReachableUntil = now.Add(36 * time.Hour)
						} else {
							e.Service.ReachableUntil = time.Time{}
						}
					}
				case engineError || direct != nil:
					mu.Lock()
					degraded = true
					mu.Unlock()
					e.Status = "探测器或共同目标异常；保留未过期证据"
				default:
					if time.Since(a.Evidence.Checked) >= 5*time.Minute {
						e.Failures++
					}
					e.Status = "连接复测待确认"
					if e.Failures >= 3 {
						e.Until = time.Time{}
						e.Status = "连续连接失败"
					}
				}
				mu.Lock()
				results[a.ID] = e
				mu.Unlock()
			}
		}()
	}
	workers.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return h.store.change(func(st *State) error {
		for _, a := range as {
			if cur, ok := st.Assets[a.ID]; ok && cur.Revision == a.Revision {
				updated := results[a.ID]
				updated.Service.QualifiedAt = cur.Evidence.Service.QualifiedAt
				updated.Service.QualifiedUntil = cur.Evidence.Service.QualifiedUntil
				cur.Evidence = updated
				st.Assets[a.ID] = cur
			}
		}
		st.ProbeDegraded = degraded
		if degraded {
			recent := false
			for _, ev := range st.Events {
				if ev.Action == "探测降级" && time.Since(ev.At) < time.Hour {
					recent = true
				}
			}
			if !recent {
				event(st, "探测降级", "共同目标或探测器异常；未批量扣除有效证据")
			}
		}
		event(st, "探测完成", fmt.Sprintf("%d 个节点", len(as)))
		h.publishAll(st)
		return nil
	})
}

// A failed source owns its retry timer. It should not have to wait for the
// next full probe interval once its backoff expires.
func sourceDue(s Source, now time.Time, interval time.Duration) bool {
	if s.Kind != "subscription" {
		return false
	}
	if s.Status == "来源超过 120 节点，需拆分" || s.Status == "节点池达到 360 个上限" || s.Status == "来源超过输入上限" {
		return true
	}
	if s.Status == "已同步" && s.Count > 0 && s.IngestVersion != ingestVersion && s.RetryAt.IsZero() {
		return true
	}
	if !s.RetryAt.IsZero() {
		return !now.Before(s.RetryAt)
	}
	// Count-only snapshots predate per-entry details. Refresh once without overriding backoff.
	return (len(s.Excluded) > 0 && s.Issues == nil) || s.Checked.IsZero() || !now.Before(s.Checked.Add(interval))
}

func (h *Hub) schedule(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var nextProbe time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		st, err := h.store.read()
		if err != nil {
			continue
		}
		_ = h.store.change(func(st *State) error { h.publishAll(st); return nil })
		select {
		case h.work <- struct{}{}:
		default:
			continue
		}
		now := time.Now()
		interval := time.Duration(st.Settings.IntervalMinutes) * time.Minute
		for _, src := range st.Sources {
			if sourceDue(src, now, interval) {
				_ = h.syncSource(ctx, src.ID, src.Revision, nil, 0)
			}
			if ctx.Err() != nil {
				break
			}
		}
		if (!st.Settings.LimitPerInterval || !now.Before(nextProbe)) && ctx.Err() == nil {
			err := h.runProbeBatch(ctx, st.Settings.ProbeSource, "", st.Settings.Budget, true)
			// An empty installation has not spent any probe budget. Check again
			// on the next tick after its first source arrives.
			if err == nil {
				nextProbe = time.Now().Add(interval)
			}
		}
		<-h.work
	}
}
