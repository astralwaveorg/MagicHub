package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"
)

func (s *Store) exitKey(ip string) string {
	if ip == "" {
		return ""
	}
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte("exit:" + ip))
	return hex.EncodeToString(mac.Sum(nil))
}
func reusedEvidence(st *State, a Asset) map[string]any {
	now := time.Now()
	if !st.Settings.ServiceProbe || a.Evidence.ExitKey == "" || !a.Evidence.Until.After(now) || a.Evidence.Service.ReachableUntil.After(now) {
		return nil
	}
	var best Asset
	for _, other := range st.Assets {
		if other.ID == a.ID || other.Evidence.ExitKey != a.Evidence.ExitKey || !other.Evidence.Until.After(now) || !other.Evidence.Service.ReachableUntil.After(now) {
			continue
		}
		if other.Evidence.Service.ReachableAt.After(best.Evidence.Service.ReachableAt) {
			best = other
		}
	}
	if best.ID == "" {
		return nil
	}
	return map[string]any{"Source": best.ID, "At": best.Evidence.Service.ReachableAt, "Until": best.Evidence.Service.ReachableUntil}
}
func endpointRegion(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}
func (h *Hub) pointRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/probe-points", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Asset string }
		if !decode(w, r, &in) {
			return
		}
		if !safeText(in.Name, 100) {
			failure(w, 400, "请填写观测点名称")
			return
		}
		id, t := random(12), random(32)
		e := h.store.change(func(st *State) error {
			if len(st.Points) >= 20 {
				return bad("观测点达到上限")
			}
			a, ok := st.Assets[in.Asset]
			if !ok || a.Protocol == "wireguard" {
				return bad("请选择一个出口节点")
			}
			if st.Points == nil {
				st.Points = map[string]ProbePoint{}
			}
			st.Points[id] = ProbePoint{ID: id, Name: in.Name, Asset: in.Asset, Hash: digest([]byte(t))}
			event(st, "签发补充观测凭据", id)
			return nil
		})
		if e != nil {
			respond(w, e)
			return
		}
		reply(w, 200, map[string]string{"ID": id, "Token": t, "URL": h.public + "/observe/" + id})
	})
	m.HandleFunc("DELETE /api/probe-points/{id}", func(w http.ResponseWriter, r *http.Request) {
		respond(w, h.store.change(func(st *State) error {
			id := r.PathValue("id")
			if _, ok := st.Points[id]; !ok {
				return bad("观测点不存在")
			}
			delete(st.Points, id)
			delete(st.Receipts, id)
			event(st, "撤销补充观测点", id)
			return nil
		}))
	})
	m.HandleFunc("POST /observe/{id}", func(w http.ResponseWriter, r *http.Request) {
		st, e := h.store.read()
		if e != nil {
			respond(w, e)
			return
		}
		id := r.PathValue("id")
		point, ok := st.Points[id]
		if !ok || !bearer(r, point.Hash) {
			failure(w, 404, "地址无效")
			return
		}
		var in struct {
			At        time.Time
			Region    string
			Reachable bool
		}
		if !decode(w, r, &in) {
			return
		}
		if time.Since(in.At) > 5*time.Minute || time.Until(in.At) > time.Minute || in.Reachable && !endpointRegion(in.Region) || !in.Reachable && in.Region != "" {
			failure(w, 400, "观测内容或时间无效")
			return
		}
		respond(w, h.store.change(func(st *State) error {
			p, ok := st.Points[id]
			if !ok || p.Hash != point.Hash {
				return bad("观测点凭据已更改")
			}
			if _, ok := st.Assets[p.Asset]; !ok {
				return bad("关联节点的连接已改变或移除")
			}
			if prev, ok := st.Receipts[id]; ok && in.At.Sub(prev.At) < time.Minute {
				return bad("旧回执或距离上次不足一分钟")
			}
			if st.Receipts == nil {
				st.Receipts = map[string]PointReceipt{}
			}
			st.Receipts[id] = PointReceipt{Point: p.Name, Asset: p.Asset, Region: in.Region, At: in.At, Reachable: in.Reachable}
			return nil
		}))
	})
}
