package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openvold-official/openvold/engine/internal/config"
	"github.com/openvold-official/openvold/engine/internal/identity"
	"github.com/openvold-official/openvold/engine/internal/models"
)

const recoveryTestSession = "ses_012345678fcdABCDEFGHIJKLMN"

type fakeRotator struct {
	calls   int
	reasons []string
	err     error
}

func (f *fakeRotator) Rotate(ctx context.Context, reason string) (int, error) {
	f.calls++
	f.reasons = append(f.reasons, reason)
	if f.err != nil {
		return 0, f.err
	}
	return 2, nil
}

func newTestRecovery(t *testing.T) (*Recovery, string) {
	t.Helper()
	statePath := filepath.Join(t.TempDir(), "config.json.openvold.json")
	recovery := loadRecovery(statePath, nil)
	if recovery == nil {
		t.Fatal("loadRecovery returned nil")
	}
	recovery.initialBackoff = 5 * time.Millisecond
	recovery.maxBackoff = 10 * time.Millisecond
	return recovery, statePath
}

func newRecoveryRequest(t *testing.T) (*http.Request, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	request.Header.Set("x-opencode-session", recoveryTestSession)
	payload := map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "hello"}},
	}
	return request, payload
}

func testResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func readResponseBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	if resp == nil || resp.Body == nil {
		t.Fatal("response body is missing")
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	_ = resp.Body.Close()
	return string(data)
}

func TestRecoverUpstreamRotatesAndRedrivesIdentity(t *testing.T) {
	previous := identity.Epoch()
	recovery, _ := newTestRecovery(t)
	gateway := &Gateway{recovery: recovery, cfg: config.Config{Retry: config.RetryConfig{TimeoutSeconds: 5}}}
	request, payload := newRecoveryRequest(t)
	route := models.Route{ID: "deepseek-v4.1-flash-free", Tier: config.TierZen, Anonymous: true}
	ids := identity.DeriveRequestIDs(request, payload, "")
	ctx, cancel := context.WithTimeout(request.Context(), 5*time.Second)
	defer cancel()

	rotator := &fakeRotator{}
	attempts := 0
	var seen []identity.RequestIDs
	attempt := func(ctx context.Context, retryIDs identity.RequestIDs) (*http.Response, models.Route, error) {
		attempts++
		seen = append(seen, retryIDs)
		return testResponse(http.StatusOK, `{"ok":true}`), route, nil
	}
	resp, _, finalIDs, err := gateway.recoverUpstream(ctx, request, payload, ids, testResponse(http.StatusTooManyRequests, `{"error":"slow down"}`), route, nil, rotator, attempt)
	if err != nil {
		t.Fatalf("recoverUpstream returned error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("final status = %d, want 200", resp.StatusCode)
	}
	if rotator.calls != 1 {
		t.Fatalf("rotation calls = %d, want 1", rotator.calls)
	}
	if attempts != 1 {
		t.Fatalf("retry attempts = %d, want 1", attempts)
	}
	if len(seen) != 1 {
		t.Fatalf("recorded identities = %d, want 1", len(seen))
	}
	if seen[0].Session == ids.Session {
		t.Fatalf("retry kept old session %q after rotation", seen[0].Session)
	}
	if seen[0].Request != ids.Request {
		t.Fatalf("retry request id = %q, want preserved %q", seen[0].Request, ids.Request)
	}
	if finalIDs.Session != seen[0].Session {
		t.Fatalf("returned session = %q, want retry session %q", finalIDs.Session, seen[0].Session)
	}
	if identity.Epoch() <= previous {
		t.Fatalf("epoch = %d, want greater than %d", identity.Epoch(), previous)
	}
	body := readResponseBody(t, resp)
	if !strings.Contains(body, `"ok":true`) {
		t.Fatalf("final body = %q, want success payload", body)
	}
}

func TestRecoverUpstreamRetriesAbuseBlockError(t *testing.T) {
	recovery, _ := newTestRecovery(t)
	gateway := &Gateway{recovery: recovery, cfg: config.Config{Retry: config.RetryConfig{TimeoutSeconds: 5}}}
	request, payload := newRecoveryRequest(t)
	route := models.Route{ID: "deepseek-v4.1-flash-free", Tier: config.TierZen, Anonymous: true}
	ids := identity.DeriveRequestIDs(request, payload, "")
	ctx, cancel := context.WithTimeout(request.Context(), 5*time.Second)
	defer cancel()

	rotator := &fakeRotator{}
	attempts := 0
	attempt := func(ctx context.Context, retryIDs identity.RequestIDs) (*http.Response, models.Route, error) {
		attempts++
		return testResponse(http.StatusOK, `{"ok":true}`), route, nil
	}
	resp, _, _, err := gateway.recoverUpstream(ctx, request, payload, ids, nil, route, errFreeTierIPBlocked, rotator, attempt)
	if err != nil {
		t.Fatalf("recoverUpstream returned error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || attempts != 1 || rotator.calls != 1 {
		t.Fatalf("status=%d attempts=%d rotations=%d, want 200/1/1", resp.StatusCode, attempts, rotator.calls)
	}
}

func TestRecoverUpstreamReturnsLastFailureWhenBudgetExhausted(t *testing.T) {
	recovery, _ := newTestRecovery(t)
	gateway := &Gateway{recovery: recovery, cfg: config.Config{Retry: config.RetryConfig{TimeoutSeconds: 5}}}
	request, payload := newRecoveryRequest(t)
	route := models.Route{ID: "deepseek-v4.1-flash-free", Tier: config.TierZen, Anonymous: true}
	ids := identity.DeriveRequestIDs(request, payload, "")
	ctx, cancel := context.WithTimeout(request.Context(), 120*time.Millisecond)
	defer cancel()

	rotator := &fakeRotator{}
	attempts := 0
	attempt := func(ctx context.Context, retryIDs identity.RequestIDs) (*http.Response, models.Route, error) {
		attempts++
		response := testResponse(http.StatusTooManyRequests, `{"error":"still limited"}`)
		response.Header.Set("Retry-After", "1")
		return response, route, nil
	}
	resp, _, _, err := gateway.recoverUpstream(ctx, request, payload, ids, testResponse(http.StatusTooManyRequests, `{"error":"first limit"}`), route, nil, rotator, attempt)
	if err != nil {
		t.Fatalf("recoverUpstream returned error: %v", err)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("final status = %d, want 429", resp.StatusCode)
	}
	body := readResponseBody(t, resp)
	if !strings.Contains(body, "still limited") {
		t.Fatalf("final body = %q, want last upstream error body", body)
	}
	if attempts == 0 {
		t.Fatal("no retry attempts were made")
	}
	if rotator.calls == 0 {
		t.Fatal("no rotation was attempted")
	}
	retryAfter := resp.Header.Get("Retry-After")
	if retryAfter != "1" {
		t.Fatalf("Retry-After = %q, want last response header preserved", retryAfter)
	}
}

func TestRecoverUpstreamStopsWhenRotationFails(t *testing.T) {
	recovery, _ := newTestRecovery(t)
	gateway := &Gateway{recovery: recovery, cfg: config.Config{Retry: config.RetryConfig{TimeoutSeconds: 5}}}
	request, payload := newRecoveryRequest(t)
	route := models.Route{ID: "deepseek-v4.1-flash-free", Tier: config.TierZen, Anonymous: true}
	ids := identity.DeriveRequestIDs(request, payload, "")
	ctx, cancel := context.WithTimeout(request.Context(), 5*time.Second)
	defer cancel()

	rotator := &fakeRotator{err: errors.New("WARP pool is closed")}
	attempts := 0
	attempt := func(ctx context.Context, retryIDs identity.RequestIDs) (*http.Response, models.Route, error) {
		attempts++
		return testResponse(http.StatusOK, `{}`), route, nil
	}
	resp, _, _, err := gateway.recoverUpstream(ctx, request, payload, ids, testResponse(http.StatusTooManyRequests, `{"error":"limited"}`), route, nil, rotator, attempt)
	if err != nil {
		t.Fatalf("recoverUpstream returned error: %v", err)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("final status = %d, want original 429", resp.StatusCode)
	}
	if attempts != 0 {
		t.Fatalf("attempts = %d, want 0 when rotation fails", attempts)
	}
	if body := readResponseBody(t, resp); !strings.Contains(body, "limited") {
		t.Fatalf("final body = %q, want original error body", body)
	}
	status := recovery.Snapshot()
	if status.LastError == "" {
		t.Fatal("rotation failure was not recorded in recovery state")
	}
}

func TestProactiveRotationCooldownAndPersistence(t *testing.T) {
	recovery, statePath := newTestRecovery(t)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	recovery.now = func() time.Time { return now }

	if recovery.ShouldProactive("chat-ignored") {
		t.Fatal("proactive rotation fired while auto is disabled")
	}
	recovery.SetAuto(true)

	if !recovery.ShouldProactive("chat-1") {
		t.Fatal("first chat did not request a proactive rotation")
	}
	rotator := &fakeRotator{}
	if _, err := recovery.proactiveRotate(context.Background(), rotator, "proactive new chat"); err != nil {
		t.Fatalf("proactiveRotate: %v", err)
	}
	if rotator.calls != 1 {
		t.Fatalf("rotator calls = %d, want 1", rotator.calls)
	}
	if recovery.ShouldProactive("chat-1") {
		t.Fatal("same chat requested a second proactive rotation")
	}
	if recovery.ShouldProactive("chat-2") {
		t.Fatal("proactive rotation ignored the cooldown")
	}
	now = now.Add(proactiveCooldown + time.Second)
	if !recovery.ShouldProactive("chat-3") {
		t.Fatal("proactive rotation did not resume after the cooldown")
	}

	if _, err := recovery.Rotate(context.Background(), rotator, "manual"); err != nil {
		t.Fatalf("manual Rotate: %v", err)
	}
	snapshot := recovery.Snapshot()
	if snapshot.AutoRotations != 1 || snapshot.ManualRotations != 1 {
		t.Fatalf("rotations auto=%d manual=%d, want 1/1", snapshot.AutoRotations, snapshot.ManualRotations)
	}

	reloaded := loadRecovery(statePath, nil)
	if !reloaded.Auto() {
		t.Fatal("auto flag was not persisted")
	}
	if reloaded.Token() != recovery.Token() || reloaded.Token() == "" {
		t.Fatal("control token was not persisted")
	}
}

func TestControlAPI(t *testing.T) {
	recovery, statePath := newTestRecovery(t)
	controller := &RuntimeController{recovery: recovery}
	handler := controller.ControlHandler()
	token := recovery.Token()
	if token == "" {
		t.Fatal("control token is empty")
	}

	do := func(method, path, body, bearer string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		if bearer != "" {
			request.Header.Set("Authorization", "Bearer "+bearer)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	if recorder := do(http.MethodGet, "/healthz", "", ""); recorder.Code != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", recorder.Code)
	}
	if recorder := do(http.MethodGet, "/status", "", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized /status status = %d, want 401", recorder.Code)
	}
	if recorder := do(http.MethodGet, "/status", "", "wrong-token"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-token /status status = %d, want 401", recorder.Code)
	}
	recorder := do(http.MethodGet, "/status", "", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("/status status = %d, want 200", recorder.Code)
	}
	var status ControlStatus
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode /status: %v", err)
	}
	if status.Auto {
		t.Fatal("/status reports auto enabled before it was enabled")
	}
	if status.Ready || status.API != "" {
		t.Fatalf("/status reports a runtime before one exists: ready=%v api=%q", status.Ready, status.API)
	}

	options := do(http.MethodOptions, "/rotate", "", "")
	if options.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d, want 204", options.Code)
	}
	if options.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS origin = %q, want *", options.Header().Get("Access-Control-Allow-Origin"))
	}

	if recorder := do(http.MethodPost, "/auto", `{"enabled":true}`, token); recorder.Code != http.StatusOK {
		t.Fatalf("POST /auto status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	if !recovery.Auto() {
		t.Fatal("/auto true did not enable auto")
	}
	reloaded := loadRecovery(statePath, nil)
	if !reloaded.Auto() {
		t.Fatal("auto flag was not persisted by /auto")
	}

	if recorder := do(http.MethodPost, "/auto", `{"enabled":"yes"}`, token); recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid /auto status = %d, want 400", recorder.Code)
	}
	if recorder := do(http.MethodPost, "/auto", `{"enabled":false}`, token); recorder.Code != http.StatusOK {
		t.Fatalf("POST /auto false status = %d, want 200", recorder.Code)
	}
	if recovery.Auto() {
		t.Fatal("/auto false did not disable auto")
	}

	rotate := do(http.MethodPost, "/rotate", "", token)
	if rotate.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /rotate without WARP status = %d, want 503: %s", rotate.Code, rotate.Body.String())
	}
}
