package telemetry

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/voldcore/openvold/engine/internal/protocol"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestMiddlewareObserverCapturesDashboardFields(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := MetaFromRequest(r)
		if meta == nil {
			t.Fatal("request meta missing")
		}
		meta.Model = "glm-5"
		meta.ModelAlias = "glm"
		meta.Tier = "zen"
		meta.Channel = "anonymous"
		meta.Proxy = "warp:2a09:bac5:5150:2969::/64"
		meta.RateLimitHits = 2
		meta.Usage = protocol.Usage{Input: 120, Output: 30, Total: 150}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	var observations []Observation
	wrapped := Middleware(Monitor(), discardLogger(), handler, func(observation Observation) {
		observations = append(observations, observation)
	})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	wrapped.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if len(observations) != 1 {
		t.Fatalf("observations = %d, want 1", len(observations))
	}
	got := observations[0]
	if got.Path != "/v1/chat/completions" || got.Status != 200 || !got.Success {
		t.Fatalf("observation path/status/success = %q/%d/%v", got.Path, got.Status, got.Success)
	}
	if got.Model != "glm-5" || got.Tier != "zen" || got.Proxy != "warp:2a09:bac5:5150:2969::/64" {
		t.Fatalf("observation identity = %+v", got)
	}
	if got.InputTokens != 120 || got.OutputTokens != 30 || got.TotalTokens != 150 {
		t.Fatalf("observation tokens = %d/%d/%d", got.InputTokens, got.OutputTokens, got.TotalTokens)
	}
	if got.RateLimitHits != 2 {
		t.Fatalf("observation rate limit hits = %d, want 2", got.RateLimitHits)
	}
	if got.TTFTMS <= 0 {
		t.Fatalf("observation TTFT = %d, want positive", got.TTFTMS)
	}
	if got.Time.IsZero() {
		t.Fatalf("observation time is zero")
	}
	if got.Outcome != "success" {
		t.Fatalf("observation outcome = %q, want success", got.Outcome)
	}
}

func TestMiddlewareObserverMarksStreamFailureAsError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := MetaFromRequest(r)
		meta.Outcome = "stream_error"
		meta.Usage = protocol.Usage{Input: 10, Output: 5}
		w.WriteHeader(http.StatusOK)
	})
	var observations []Observation
	wrapped := Middleware(Monitor(), discardLogger(), handler, func(observation Observation) {
		observations = append(observations, observation)
	})
	recorder := httptest.NewRecorder()
	wrapped.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	if len(observations) != 1 {
		t.Fatalf("observations = %d, want 1", len(observations))
	}
	got := observations[0]
	if got.Success {
		t.Fatalf("stream error counted as success")
	}
	if got.TotalTokens != 15 {
		t.Fatalf("fallback total tokens = %d, want 15", got.TotalTokens)
	}
	if got.Outcome != "stream_error" {
		t.Fatalf("outcome = %q, want stream_error", got.Outcome)
	}
}

func TestMiddlewareBypassesHealthz(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if MetaFromRequest(r) != nil {
			t.Fatal("healthz request received meta")
		}
		w.WriteHeader(http.StatusOK)
	})
	called := 0
	wrapped := Middleware(Monitor(), discardLogger(), handler, func(Observation) { called++ })
	recorder := httptest.NewRecorder()
	wrapped.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("healthz status = %d", recorder.Code)
	}
	if called != 0 {
		t.Fatalf("observer called %d times for healthz", called)
	}
}

func TestStatusWriterFlushRecordsFirstWrite(t *testing.T) {
	recorder := httptest.NewRecorder()
	writer := &statusWriter{ResponseWriter: recorder}
	writer.Flush()
	if writer.status != http.StatusOK || writer.firstWrite.IsZero() {
		t.Fatalf("flush status/firstWrite = %d/%v", writer.status, writer.firstWrite)
	}
	first := writer.firstWrite
	time.Sleep(2 * time.Millisecond)
	writer.WriteHeader(http.StatusTeapot)
	writer.Write([]byte("x"))
	if writer.status != http.StatusOK || !writer.firstWrite.Equal(first) || writer.bytes != 1 {
		t.Fatalf("writer mutated after commit: status=%d first=%v bytes=%d", writer.status, writer.firstWrite, writer.bytes)
	}
}
