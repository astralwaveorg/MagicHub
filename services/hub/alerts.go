package main

import (
	"net/http"
	"sort"
	"time"
)

// Incidents keep one open record per fault and one last recovery. They never
// contain source URLs, node addresses, service names or delivery tokens.
type Incident struct {
	Kind           string
	Active         bool
	Count          int
	Since, Changed time.Time
}

func incidentLabel(kind string) string {
	switch kind {
	case "sync":
		return "来源同步失败"
	case "probe":
		return "探测器或共同目标异常"
	default:
		return "配置没有可用节点"
	}
}
func reconcileIncidents(st *State, now time.Time) {
	failed, probed, empty := 0, false, 0
	for _, s := range st.Sources {
		if s.FailureCount > 0 {
			failed++
		}
	}
	for _, a := range st.Assets {
		if !a.Evidence.Checked.IsZero() {
			probed = true
			break
		}
	}
	if probed || failed > 0 {
		for _, c := range st.Channels {
			if c.Revoked {
				continue
			}
			v := version(st, c.Version)
			if v == nil || len(v.Assets) == 0 || !versionSafe(st, c, v) {
				empty++
			}
		}
	}
	counts := map[string]int{"sync": failed, "delivery": empty}
	if st.ProbeDegraded {
		counts["probe"] = 1
	}
	if st.Incidents == nil {
		st.Incidents = map[string]Incident{}
	}
	for _, kind := range []string{"sync", "probe", "delivery"} {
		n := counts[kind]
		rec := st.Incidents[kind]
		if n == 0 && !rec.Active {
			continue
		}
		if n > 0 && !rec.Active {
			rec = Incident{Kind: kind, Active: true, Since: now, Changed: now}
			event(st, "故障告警", incidentLabel(kind))
		} else if n == 0 {
			rec.Active = false
			rec.Changed = now
			event(st, "故障恢复", incidentLabel(kind))
		}
		rec.Count = n
		st.Incidents[kind] = rec
	}
}
func recentIncidents(st *State, now time.Time) []Incident {
	out := []Incident{}
	for _, inc := range st.Incidents {
		if inc.Active || now.Sub(inc.Changed) < 24*time.Hour {
			out = append(out, inc)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		if out[i].Changed.Equal(out[j].Changed) {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Changed.After(out[j].Changed)
	})
	return out
}
func (h *Hub) agentAlerts(w http.ResponseWriter, r *http.Request) {
	st, e := h.store.read()
	if e != nil {
		respond(w, e)
		return
	}
	if !bearer(r, st.AgentHash) {
		failure(w, 404, "地址无效")
		return
	}
	reply(w, 200, map[string]any{"Alerts": recentIncidents(st, time.Now())})
}
