package warp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const flatDeviceJSON = `{
  "id": "flat-id",
  "token": "flat-token",
  "warp_enabled": true,
  "config": {
    "interface": {"addresses": {"v4": "172.16.0.2", "v6": "2606:4700:110::1"}},
    "peers": [{
      "public_key": "flat-peer",
      "endpoint": {"v4": "162.159.192.1:2408", "v6": "", "host": "engage.cloudflareclient.com:2408", "ports": [2408]}
    }]
  }
}`

func newTestClient() *http.Client {
	return &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func TestRegistrarDefaultsThrottleAndPause(t *testing.T) {
	if minRegistrationInterval != 3*time.Second {
		t.Fatalf("minRegistrationInterval = %s, want 3s", minRegistrationInterval)
	}
	if defaultRateLimitPause != 15*time.Second {
		t.Fatalf("defaultRateLimitPause = %s, want 15s", defaultRateLimitPause)
	}
	if maxRateLimitPause != 5*time.Minute {
		t.Fatalf("maxRateLimitPause = %s, want 5m", maxRateLimitPause)
	}
	r := newRegistrar()
	if r.minInterval != 3*time.Second {
		t.Fatalf("newRegistrar minInterval = %s, want 3s", r.minInterval)
	}
	if len(r.bases) != 2 || r.bases[0] != defaultAPIBase || r.bases[1] != alternateAPIBase {
		t.Fatalf("newRegistrar bases = %v, want [%s %s]", r.bases, defaultAPIBase, alternateAPIBase)
	}
}

func TestRegistrarReserveSlotSpacesRegistrations(t *testing.T) {
	r := &registrar{minInterval: 60 * time.Millisecond}
	started := time.Now()
	if err := r.reserveSlot(context.Background()); err != nil {
		t.Fatalf("first reserveSlot: %v", err)
	}
	if err := r.reserveSlot(context.Background()); err != nil {
		t.Fatalf("second reserveSlot: %v", err)
	}
	if elapsed := time.Since(started); elapsed < 50*time.Millisecond {
		t.Fatalf("second slot opened after %s, want at least ~60ms", elapsed)
	}
}

func TestRegistrar429FailsOverToAlternateAndReturnsToPrimary(t *testing.T) {
	var primaryCalls, alternateCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if primaryCalls.Add(1) == 1 {
			w.Header().Set("Retry-After", "42")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, strings.Replace(flatDeviceJSON, `"flat-id"`, `"primary-id"`, 1))
	}))
	defer primary.Close()
	alternate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		alternateCalls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/reg" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"warp_enabled":true`) {
			t.Errorf("alternate registration body = %s, want warp_enabled true", body)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, flatDeviceJSON)
	}))
	defer alternate.Close()

	r := &registrar{
		bases:       []string{primary.URL, alternate.URL},
		client:      newTestClient(),
		minInterval: time.Millisecond,
	}

	reg, err := r.register(context.Background())
	if err != nil {
		t.Fatalf("first register: %v", err)
	}
	if reg.ID != "flat-id" || reg.Token != "flat-token" || reg.AddressV4 != "172.16.0.2" || reg.AddressV6 != "2606:4700:110::1" {
		t.Fatalf("first registration = %+v, want alternate device", reg)
	}
	if primaryCalls.Load() != 1 || alternateCalls.Load() != 1 {
		t.Fatalf("calls after first register: primary=%d alternate=%d, want 1/1", primaryCalls.Load(), alternateCalls.Load())
	}

	// While the primary host is blocked, the next registration goes straight
	// to the alternate host without touching the primary again.
	reg, err = r.register(context.Background())
	if err != nil {
		t.Fatalf("second register: %v", err)
	}
	if reg.ID != "flat-id" {
		t.Fatalf("second registration id = %q, want flat-id", reg.ID)
	}
	if primaryCalls.Load() != 1 {
		t.Fatalf("primary calls = %d while blocked, want 1", primaryCalls.Load())
	}
	if alternateCalls.Load() != 2 {
		t.Fatalf("alternate calls = %d, want 2", alternateCalls.Load())
	}

	// Once the primary block expires, registration returns to the primary host
	// on its own.
	r.mu.Lock()
	r.blockedTill[primary.URL] = time.Now().Add(-time.Second)
	r.mu.Unlock()
	reg, err = r.register(context.Background())
	if err != nil {
		t.Fatalf("third register: %v", err)
	}
	if reg.ID != "primary-id" {
		t.Fatalf("third registration id = %q, want primary-id", reg.ID)
	}
	if primaryCalls.Load() != 2 {
		t.Fatalf("primary calls after recovery = %d, want 2", primaryCalls.Load())
	}
	if alternateCalls.Load() != 2 {
		t.Fatalf("alternate calls after recovery = %d, want 2", alternateCalls.Load())
	}
}

func TestRegistrarWaitsOnlyWhenEveryHostIsLimited(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "42")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer primary.Close()
	alternate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer alternate.Close()

	r := &registrar{
		bases:       []string{primary.URL, alternate.URL},
		client:      newTestClient(),
		minInterval: time.Millisecond,
	}
	_, err := r.register(context.Background())
	pause := registrationPause(err)
	if pause <= 0 {
		t.Fatalf("error = %v, want registration pause", err)
	}
	if pause < 29*time.Second || pause > 30*time.Second {
		t.Fatalf("pause = %s, want soonest host window (~30s)", pause)
	}
}

func TestParseRetryAfter(t *testing.T) {
	cases := []struct {
		header string
		want   time.Duration
	}{
		{"", defaultRateLimitPause},
		{"42", 42 * time.Second},
		{"3600", maxRateLimitPause},
		{"0", defaultRateLimitPause},
		{"not-a-number", defaultRateLimitPause},
	}
	for _, tc := range cases {
		resp := &http.Response{Header: http.Header{}}
		if tc.header != "" {
			resp.Header.Set("Retry-After", tc.header)
		}
		if got := parseRetryAfter(resp); got != tc.want {
			t.Errorf("parseRetryAfter(%q) = %s, want %s", tc.header, got, tc.want)
		}
	}
}

func TestRegistrarEnvelopeResponseEnablesDevice(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/reg":
			io.WriteString(w, `{"result":{"id":"env-id","token":"env-token","warp_enabled":false}}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/reg/env-id":
			io.WriteString(w, `{"result":{"id":"env-id","token":"env-token","warp_enabled":true}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/reg/env-id":
			io.WriteString(w, `{"result":{"id":"env-id","token":"env-token","warp_enabled":true,"config":{"interface":{"addresses":{"v4":"172.16.0.3","v6":""}},"peers":[]}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	r := &registrar{
		bases:       []string{server.URL},
		client:      server.Client(),
		minInterval: time.Millisecond,
	}
	reg, err := r.register(context.Background())
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if reg.ID != "env-id" || reg.Token != "env-token" || reg.AddressV4 != "172.16.0.3" {
		t.Fatalf("registration = %+v, want envelope device", reg)
	}
	if calls.Load() != 3 {
		t.Fatalf("API calls = %d, want 3 (POST, PATCH, GET)", calls.Load())
	}
}
