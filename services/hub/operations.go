package main

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (h *Hub) operations(m *http.ServeMux) {
	m.HandleFunc("GET /api/channels/{id}/receipt", func(w http.ResponseWriter, r *http.Request) {
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		c, ok := st.Channels[r.PathValue("id")]
		if !ok || c.Revoked {
			failure(w, 404, "地址已撤销或不存在")
			return
		}
		stage := ""
		if c.Version == c.ReceiptVersion {
			stage = c.ReceiptStage
		}
		reply(w, 200, map[string]string{"Version": c.Version, "Stage": stage})
	})
	m.HandleFunc("POST /api/channels/{id}/receipt", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Version, Stage string }
		if !decode(w, r, &in) {
			return
		}
		respond(w, h.store.change(func(st *State) error {
			id := r.PathValue("id")
			c, ok := st.Channels[id]
			v := version(st, c.Version)
			if !ok || c.Revoked || c.Version != in.Version || c.ReceiptVersion != in.Version || !versionSafe(st, c, v) {
				return bad("请先下载当前版本，再确认设备结果")
			}
			if in.Stage == "used" && (len(v.Assets) == 0 || c.ReceiptStage != "imported") || in.Stage == "imported" && c.ReceiptStage != "downloaded" || !allowed(in.Stage, "used imported downloaded") {
				return bad("请先在设备导入，再确认实际代理访问")
			}
			c.ReceiptStage = in.Stage
			st.Channels[id] = c
			event(st, "更新配置使用记录", c.Preset)
			return nil
		}))
	})
	m.HandleFunc("POST /api/nodes/{id}/receipt", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Verified bool }
		if !decode(w, r, &in) {
			return
		}
		respond(w, h.store.change(func(st *State) error {
			a, ok := st.Assets[r.PathValue("id")]
			if !ok {
				return bad("节点不存在")
			}
			now := time.Now().UTC()
			if in.Verified {
				if !st.Settings.ServiceProbe || !a.Evidence.Service.ReachableUntil.After(now) {
					return bad("须先启用并获得有效服务可达证据")
				}
				a.Evidence.Service.QualifiedAt = now
				a.Evidence.Service.QualifiedUntil = now.Add(36 * time.Hour)
			} else {
				a.Evidence.Service.QualifiedAt = time.Time{}
				a.Evidence.Service.QualifiedUntil = time.Time{}
			}
			st.Assets[a.ID] = a
			event(st, "更新设备服务回执", a.ID)
			h.publishAll(st)
			return nil
		}))
	})
	m.HandleFunc("PUT /api/rules", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Rules []Rule }
		if !decode(w, r, &in) {
			return
		}
		if len(in.Rules) > 300 {
			failure(w, 400, "最多 300 条私有规则")
			return
		}
		for _, r := range in.Rules {
			if !validateRule(r) {
				failure(w, 400, "规则类型、值或策略无效")
				return
			}
		}
		respond(w, h.store.change(func(st *State) error {
			st.Rules = in.Rules
			event(st, "更新私有规则", "")
			h.publishAll(st)
			return nil
		}))
	})
	m.HandleFunc("GET /api/explain", func(w http.ResponseWriter, r *http.Request) {
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		c := st.Channels[r.URL.Query().Get("id")]
		host := r.URL.Query().Get("host")
		if _, e := netip.ParseAddr(host); e != nil && !hostname.MatchString(host) {
			failure(w, 400, "输入域名或 IP")
			return
		}
		if c.Preset == "openclash" {
			failure(w, 400, "纯节点地址的规则由 OpenClash 自有模板决定")
			return
		}
		reply(w, 200, explain(st, c, host, protectedHost(h.public)))
	})
	m.HandleFunc("POST /api/rulesets", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, URL, SHA256, License, Policy string }
		if !decode(w, r, &in) {
			return
		}
		in.SHA256 = strings.ToLower(in.SHA256)
		if !safeText(in.Name, 100) || !safeText(in.License, 150) || len(in.SHA256) != 64 || !allowed(in.Policy, "PROXY DIRECT REJECT CHAIN VERIFIED") {
			failure(w, 400, "请填写名称、许可、策略及固定 SHA-256")
			return
		}
		if !h.withWork(w) {
			return
		}
		defer func() { <-h.work }()
		b, e := fetch(r.Context(), in.URL, h.local)
		if e != nil {
			failure(w, 422, e.Error())
			return
		}
		if !eq(in.SHA256, digest(b)) {
			failure(w, 422, "上游摘要与指定 SHA-256 不符")
			return
		}
		payload, e := rulePayload(b)
		if e != nil {
			respond(w, e)
			return
		}
		respond(w, h.store.change(func(st *State) error {
			if len(st.RuleSets) >= 8 {
				return bad("规则集达到 8 个上限")
			}
			id := "remote-" + random(6)
			st.RuleSets[id] = RuleSet{ID: id, Name: in.Name, URL: in.URL, SHA256: in.SHA256, License: in.License, Policy: in.Policy, Payload: payload}
			event(st, "锁定规则资源", id)
			h.publishAll(st)
			return nil
		}))
	})
	m.HandleFunc("DELETE /api/rulesets/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		respond(w, h.store.change(func(st *State) error {
			if _, ok := st.RuleSets[id]; !ok {
				return bad("规则集不存在")
			}
			delete(st.RuleSets, id)
			for i := range st.Versions {
				if len(st.Versions[i].Rules) > 0 {
					for key := range st.Versions[i].Rules {
						if strings.HasPrefix(key, id+"-") {
							revokeVersion(&st.Versions[i])
							break
						}
					}
				}
			}
			event(st, "撤销规则资源", id)
			h.publishAll(st)
			return nil
		}))
	})
	m.HandleFunc("PUT /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var in Settings
		if !decode(w, r, &in) {
			return
		}
		if in.IntervalMinutes < 5 || in.IntervalMinutes > 1440 || in.Budget < 1 || in.Budget > 30 {
			failure(w, 400, "间隔须在 5–1440 分钟、预算须在 1–30 个节点之间")
			return
		}
		if in.GroupProtocol != "" {
			if _, ok := protocolFields[in.GroupProtocol]; !ok {
				failure(w, 400, "协议过滤无效")
				return
			}
		}
		respond(w, h.store.change(func(st *State) error {
			if in.ProbeSource != "" && in.ProbeSource != st.Settings.ProbeSource {
				if _, ok := st.Sources[in.ProbeSource]; !ok {
					return bad("自动测试来源不存在")
				}
			}
			if in.GroupSource != "" && in.GroupSource != st.Settings.GroupSource {
				if _, ok := st.Sources[in.GroupSource]; !ok {
					return bad("来源过滤无效")
				}
			}
			st.Settings = in
			event(st, "更新探测与分组计划", "")
			h.publishAll(st)
			return nil
		}))
	})
	m.HandleFunc("DELETE /api/channels/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		respond(w, h.store.change(func(st *State) error {
			c, ok := st.Channels[id]
			if !ok {
				return bad("地址不存在")
			}
			c.Revoked = true
			st.Channels[id] = c
			event(st, "撤销地址", c.Preset)
			return nil
		}))
	})
	m.HandleFunc("GET /api/channels/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		c, ok := st.Channels[r.PathValue("id")]
		if !ok {
			failure(w, 404, "配置不存在")
			return
		}
		var list []map[string]any
		for i := len(st.Versions) - 1; i >= 0; i-- {
			v := &st.Versions[i]
			if v.Channel == c.ID {
				list = append(list, map[string]any{"ID": v.ID, "At": v.At, "Digest": v.Digest, "Revoked": v.Revoked, "Safe": versionSafe(st, c, v), "Active": c.Version == v.ID})
			}
		}
		reply(w, 200, list)
	})
	m.HandleFunc("POST /api/channels/{id}/rollback", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Version string }
		if !decode(w, r, &in) {
			return
		}
		id := r.PathValue("id")
		respond(w, h.store.change(func(st *State) error {
			c, ok := st.Channels[id]
			if !ok || c.Revoked {
				return bad("地址已撤销或不存在")
			}
			if !versionSafe(st, c, version(st, in.Version)) {
				return bad("该版本已撤销、过期或依赖已变更")
			}
			c.Version = in.Version
			c.Hold = true
			st.Channels[id] = c
			event(st, "回退并冻结渠道", c.Preset)
			return nil
		}))
	})
	m.HandleFunc("POST /api/channels/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		respond(w, h.store.change(func(st *State) error {
			c, ok := st.Channels[id]
			if !ok || c.Revoked {
				return bad("地址已撤销或不存在")
			}
			c.Hold = false
			st.Channels[id] = c
			h.publishAll(st)
			event(st, "恢复自动发布", c.Preset)
			return nil
		}))
	})
	m.HandleFunc("DELETE /api/channels/{id}/versions/{version}", func(w http.ResponseWriter, r *http.Request) {
		respond(w, h.store.change(func(st *State) error {
			c, ok := st.Channels[r.PathValue("id")]
			v := version(st, r.PathValue("version"))
			if !ok || v == nil || v.Channel != c.ID {
				return bad("版本不存在")
			}
			revokeVersion(v)
			event(st, "撤销发布版本", c.Preset)
			if c.Version == v.ID {
				c.Hold = true
				for i := len(st.Versions) - 1; i >= 0; i-- {
					p := &st.Versions[i]
					if versionSafe(st, c, p) {
						c.Version = p.ID
						break
					}
				}
				st.Channels[c.ID] = c
			}
			return nil
		}))
	})
	m.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		page := max(1, min(100, intParam(r.URL.Query().Get("page"), 1)))
		list := []Event{}
		for i := len(st.Events) - 1 - (page-1)*20; i >= max(0, len(st.Events)-page*20); i-- {
			list = append(list, st.Events[i])
		}
		reply(w, 200, map[string]any{"Events": list, "Page": page, "Total": len(st.Events)})
	})
	m.HandleFunc("DELETE /api/events", func(w http.ResponseWriter, r *http.Request) {
		respond(w, h.store.change(func(st *State) error { st.Events = nil; event(st, "清理运行记录", ""); return nil }))
	})
	m.HandleFunc("POST /api/agent-token", func(w http.ResponseWriter, r *http.Request) {
		t := random(32)
		e := h.store.change(func(st *State) error {
			st.AgentHash = digest([]byte(t))
			event(st, "轮换只读 Agent 凭据", "")
			return nil
		})
		if e != nil {
			respond(w, e)
			return
		}
		reply(w, 200, map[string]string{"Token": t})
	})
	m.HandleFunc("DELETE /api/agent-token", func(w http.ResponseWriter, r *http.Request) {
		respond(w, h.store.change(func(st *State) error { st.AgentHash = ""; event(st, "撤销 Agent 凭据", ""); return nil }))
	})
}
func revokeVersion(v *Version) {
	v.Revoked = true
	v.Body = nil
	v.Rules = nil
	v.Assets = nil
	v.Verified = nil
}
func backup(s *Store, file string) error {
	file, e := filepath.Abs(file)
	if e != nil {
		return e
	}
	if _, e = os.Lstat(file); !errors.Is(e, os.ErrNotExist) {
		return errors.New("backup destination must not exist")
	}
	_, e = s.db.Exec("VACUUM INTO ?", file)
	if e != nil {
		return e
	}
	return os.Chmod(file, 0600)
}
func restore(dir, file string) error {
	dbPath := filepath.Join(dir, "hub.sqlite")
	if _, e := os.Lstat(dbPath); !errors.Is(e, os.ErrNotExist) {
		return errors.New("restore requires an empty data volume; never restore in place")
	}
	key, e := os.Stat(filepath.Join(dir, "key"))
	if e != nil || key.Size() != 32 {
		return errors.New("place the paired key in the isolated restore directory first")
	}
	in, e := os.Open(file)
	if e != nil {
		return e
	}
	defer in.Close()
	tmp, e := os.MkdirTemp(dir, ".restore-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	out, e := os.OpenFile(filepath.Join(tmp, "hub.sqlite"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = io.Copy(out, in)
	ce := out.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	keyData, e := os.ReadFile(filepath.Join(dir, "key"))
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(tmp, "key"), keyData, 0600); e != nil {
		return e
	}
	preflight, e := sql.Open("sqlite", filepath.Join(tmp, "hub.sqlite")+"?mode=ro")
	if e != nil {
		return e
	}
	var check string
	e = preflight.QueryRow("PRAGMA quick_check").Scan(&check)
	var schema int
	if e == nil {
		e = preflight.QueryRow("PRAGMA user_version").Scan(&schema)
	}
	preflight.Close()
	if e != nil || check != "ok" || schema != 1 {
		return errors.New("backup failed SQLite integrity or schema check")
	}
	s, e := openStore(tmp)
	if e != nil {
		return e
	}
	e = s.change(func(st *State) error {
		// A snapshot may precede a revocation. New addresses and explicitly re-entered sources are required.
		st.Epoch = random(24)
		st.AgentHash = ""
		st.Points = nil
		st.Receipts = nil
		st.Incidents = nil
		st.ProbeDegraded = false
		st.Bootstrap = ""
		st.Sources = map[string]Source{}
		st.Assets = map[string]Asset{}
		st.Settings.GroupSource = ""
		st.Settings.ProbeSource = ""
		for id, c := range st.Channels {
			c.Revoked = true
			c.Version = ""
			st.Channels[id] = c
		}
		for i := range st.Versions {
			revokeVersion(&st.Versions[i])
		}
		st.RuleSets = map[string]RuleSet{}
		event(st, "已从备份恢复", "旧地址、节点凭据、上游资源与 Agent 凭据已隔离")
		return nil
	})
	if e == nil {
		_, e = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	}
	s.db.Close()
	if e != nil {
		return e
	}
	return os.Link(filepath.Join(tmp, "hub.sqlite"), dbPath)
}
