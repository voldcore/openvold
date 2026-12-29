package warp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRegistrarDefaultsThrottleAndPause(t *testing.T) {
	if minRegistrationInterval != 3*time.Second {
		t.Fatalf("minRegistrationInterval = %s, want 3s", minRegistrationInterval)
	}
	if defaultRateLimitPause != 15*time.Second {
		t.Fatalf("defaultRateLimitPause = %s, want 15s", defaultRateLimitPause)
	}
	if got := newRegistrar().minInterval; got != 3*time.Second {
		t.Fatalf("newRegistrar minInterval = %s, want 3s", got)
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

func TestRegistrar429Pauses15Seconds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	r := &registrar{base: server.URL, client: server.Client()}
	_, err := r.register(context.Background())
	if pause := registrationPause(err); pause != defaultRateLimitPause {
		t.Fatalf("registration pause = %s (err %v), want %s", pause, err, defaultRateLimitPause)
	}
	if _, err := r.register(context.Background()); registrationPause(err) <= 0 {
		t.Fatalf("second registration error = %v, want active pause", err)
	}
}
