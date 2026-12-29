package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/voldcore/openvold/engine/internal/dashboard"
	"github.com/voldcore/openvold/engine/internal/telemetry"
)

func TestEgressPrefix(t *testing.T) {
	cases := map[string]string{
		"":                                     "",
		"warp:2a09:bac5:5150:2969::/64":        "2a09:bac5:5150:2969::/64",
		"warp:2a09:bac5:5150:2969::420:4c":     "2a09:bac5:5150:2969::/64",
		"warp:104.28.1.2":                      "104.28.1.2/32",
		"warp:104.28.1.0/32":                   "104.28.1.0/32",
		"socks5://user:pass@example.test:1080": "socks5://user:pass@example.test:1080",
		"  warp:2a09:bac5:0000:0001::1  ":      "2a09:bac5:0:1::/64",
		"warp:not-an-ip":                       "not-an-ip",
	}
	for input, want := range cases {
		if got := egressPrefix(input); got != want {
			t.Fatalf("egressPrefix(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSameOriginRequest(t *testing.T) {
	cases := []struct {
		name   string
		host   string
		origin string
		site   string
		want   bool
	}{
		{name: "no headers", host: "127.0.0.1:18081", want: true},
		{name: "same origin post", host: "127.0.0.1:18081", origin: "http://127.0.0.1:18081", site: "same-origin", want: true},
		{name: "localhost same origin", host: "localhost:18081", origin: "http://localhost:18081", site: "same-origin", want: true},
		{name: "ipv6 loopback", host: "[::1]:18081", origin: "http://[::1]:18081", want: true},
		{name: "cross site fetch", host: "127.0.0.1:18081", site: "cross-site", want: false},
		{name: "same site subresource", host: "127.0.0.1:18081", site: "same-site", want: false},
		{name: "foreign origin", host: "127.0.0.1:18081", origin: "https://evil.example", want: false},
		{name: "wrong scheme", host: "127.0.0.1:18081", origin: "https://127.0.0.1:18081", want: false},
		{name: "wrong port", host: "127.0.0.1:18081", origin: "http://127.0.0.1:18080", want: false},
		{name: "non loopback host", host: "192.168.1.10:18081", origin: "http://192.168.1.10:18081", want: false},
	}
	for _, tc := range cases {
		request := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/api/rotate", nil)
		request.Host = tc.host
		if tc.origin != "" {
			request.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			request.Header.Set("Sec-Fetch-Site", tc.site)
		}
		if got := sameOriginRequest(request); got != tc.want {
			t.Fatalf("%s: sameOriginRequest = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDashboardAPIStatsAndReset(t *testing.T) {
	stats, err := dashboard.Open("", nil)
	if err != nil {
		t.Fatalf("dashboard.Open: %v", err)
	}
	manager := &RuntimeController{stats: stats}
	mux := http.NewServeMux()
	manager.registerDashboardHandlers(mux)

	manager.observeRequest(telemetry.Observation{
		Time: time.Now().UTC(), Path: "/v1/chat/completions", Status: 200, DurationMS: 900, TTFTMS: 250,
		Success: true, Model: "glm-5", Tier: "zen", Proxy: "warp:2a09:bac5:5150:2969::420:4c",
		InputTokens: 100, OutputTokens: 40, TotalTokens: 140, RateLimitHits: 1,
	})
	manager.observeRequest(telemetry.Observation{
		Time: time.Now().UTC(), Path: "/v1/models", Status: 200, Success: true, Model: "should-be-ignored",
	})

	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18081/api/stats", nil)
	request.Host = "127.0.0.1:18081"
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/stats status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var payload dashboardStats
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if payload.Today.Requests != 1 || payload.Today.AutoSaves != 1 || payload.AllTime.TotalTokens != 140 {
		t.Fatalf("stats totals = today %+v all %+v", payload.Today, payload.AllTime)
	}
	if len(payload.Feed) != 1 {
		t.Fatalf("feed length = %d, want 1", len(payload.Feed))
	}
	entry := payload.Feed[0]
	if entry.Kind != "saved" || entry.StatusLabel != "429 -> Смена IP" || entry.IPPrefix != "2a09:bac5:5150:2969::/64" {
		t.Fatalf("feed entry = %+v", entry)
	}
	if payload.UpdatedAt.IsZero() {
		t.Fatalf("updated_at is zero")
	}

	crossSite := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18081/api/stats", nil)
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, crossSite)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-site stats status = %d, want 403", recorder.Code)
	}

	wrongMethod := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18081/api/stats/reset", nil)
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, wrongMethod)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET reset status = %d, want 405", recorder.Code)
	}

	reset := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18081/api/stats/reset", nil)
	reset.Host = "127.0.0.1:18081"
	reset.Header.Set("Origin", "http://127.0.0.1:18081")
	reset.Header.Set("Sec-Fetch-Site", "same-origin")
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, reset)
	if recorder.Code != http.StatusOK {
		t.Fatalf("POST /api/stats/reset status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if snapshot := stats.Snapshot(); snapshot.AllTime.Requests != 0 || len(snapshot.Feed) != 0 {
		t.Fatalf("reset did not clear store: %+v", snapshot)
	}
}

func TestDashboardAPIMutations(t *testing.T) {
	stats, _ := dashboard.Open("", nil)
	manager := &RuntimeController{stats: stats}
	mux := http.NewServeMux()
	manager.registerDashboardHandlers(mux)

	rotate := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18081/api/rotate", nil)
	rotate.Host = "127.0.0.1:18081"
	rotate.Header.Set("Origin", "http://127.0.0.1:18081")
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, rotate)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("rotate without WARP status = %d, want 503", recorder.Code)
	}

	rotateGet := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18081/api/rotate", nil)
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, rotateGet)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET rotate status = %d, want 405", recorder.Code)
	}

	evil := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18081/api/auto", strings.NewReader(`{"enabled":false}`))
	evil.Header.Set("Origin", "https://evil.example")
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, evil)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-origin auto status = %d, want 403", recorder.Code)
	}

	invalid := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18081/api/auto", strings.NewReader(`not-json`))
	invalid.Header.Set("Origin", "http://127.0.0.1:18081")
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, invalid)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid auto body status = %d, want 400", recorder.Code)
	}
}

func TestControlCORSLeavesDashboardSameOrigin(t *testing.T) {
	handler := controlCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, path := range []string{"/", "/assets/app.js", "/api/stats"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("dashboard path %s got permissive CORS header %q", path, got)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/status", nil))
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("/status CORS header = %q, want *", got)
	}
}
