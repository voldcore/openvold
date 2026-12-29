package gateway

import (
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/voldcore/openvold/engine/internal/dashboard"
	"github.com/voldcore/openvold/engine/internal/telemetry"
)

// dashboardStats is the JSON payload behind /api/stats: the live control status
// of the gateway plus the persistent statistics store snapshot.
type dashboardStats struct {
	ControlStatus
	Today     dashboard.Totals  `json:"today"`
	AllTime   dashboard.Totals  `json:"all_time"`
	Feed      []dashboard.Entry `json:"feed"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func (m *RuntimeController) dashboardPayload() dashboardStats {
	snapshot := m.stats.Snapshot()
	return dashboardStats{
		ControlStatus: m.ControlStatus(),
		Today:         snapshot.Today,
		AllTime:       snapshot.AllTime,
		Feed:          snapshot.Feed,
		UpdatedAt:     time.Now().UTC(),
	}
}

func (m *RuntimeController) registerDashboardHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/stats", dashboardGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeControlError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeControlJSON(w, http.StatusOK, m.dashboardPayload())
	}))
	mux.HandleFunc("/api/rotate", dashboardGuard(m.controlRotate))
	mux.HandleFunc("/api/auto", dashboardGuard(m.controlAuto))
	mux.HandleFunc("/api/open-dashboard", m.controlAuth(m.controlOpenDashboard))
	mux.HandleFunc("/api/stats/reset", dashboardGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeControlError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		m.stats.Reset()
		writeControlJSON(w, http.StatusOK, map[string]any{"ok": true, "stats": m.dashboardPayload()})
	}))
}

// dashboardGuard rejects cross-origin calls to the dashboard API. The control
// listener is loopback-only, so the browser dashboard served from it is
// same-origin and needs no bearer token; mutations are still protected against
// malicious pages trying to reach localhost.
func dashboardGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOriginRequest(r) {
			writeControlError(w, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		next(w, r)
	}
}

func sameOriginRequest(r *http.Request) bool {
	if site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || !strings.EqualFold(parsed.Scheme, "http") {
		return false
	}
	host := r.Host
	if host == "" {
		host = parsed.Host
	}
	if !strings.EqualFold(parsed.Host, host) {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

// observeRequest records one finished inference request in the persistent
// dashboard store. Non-inference endpoints such as /v1/models are skipped so
// request totals and the live feed reflect real model traffic only.
func (m *RuntimeController) observeRequest(obs telemetry.Observation) {
	if m.stats == nil {
		return
	}
	switch obs.Path {
	case "/v1/chat/completions", "/v1/responses", "/v1/messages", "/v1/systemone":
	default:
		return
	}
	model := obs.Model
	if model == "" {
		model = obs.ModelAlias
	}
	totalTokens := obs.TotalTokens
	if totalTokens == 0 {
		totalTokens = obs.InputTokens + obs.OutputTokens
	}
	m.stats.Record(dashboard.Record{
		Time:               obs.Time,
		Model:              model,
		IPPrefix:           egressPrefix(obs.Proxy),
		Tier:               obs.Tier,
		InputTokens:        obs.InputTokens,
		OutputTokens:       obs.OutputTokens,
		TotalTokens:        totalTokens,
		LatencyMS:          obs.DurationMS,
		TTFTMS:             obs.TTFTMS,
		Status:             obs.Status,
		Success:            obs.Success,
		RateLimitRotations: obs.RateLimitHits,
	})
}

// egressPrefix turns the per-request proxy/egress label into the public
// quota-scope prefix shown in the dashboard feed: /64 for WARP IPv6 exits,
// /32 for IPv4 exits, and the redacted proxy name otherwise.
func egressPrefix(proxy string) string {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return ""
	}
	if raw, ok := strings.CutPrefix(proxy, "warp:"); ok {
		if prefix, err := netip.ParsePrefix(raw); err == nil {
			return prefix.Masked().String()
		}
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return raw
		}
		bits := 64
		if addr.Is4() {
			bits = 32
		}
		return netip.PrefixFrom(addr, bits).Masked().String()
	}
	return proxy
}
