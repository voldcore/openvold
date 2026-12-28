package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/openvold-official/openvold/engine/internal/config"
	"github.com/openvold-official/openvold/engine/internal/identity"
	"github.com/openvold-official/openvold/engine/internal/models"
	"github.com/openvold-official/openvold/engine/internal/telemetry"
)

const (
	recoveryInitialBackoff = time.Second
	recoveryMaxBackoff     = 20 * time.Second
	proactiveCooldown      = 60 * time.Second
	maxTrackedSessions     = 4096
)

type recoveryState struct {
	Auto         bool   `json:"auto"`
	ControlToken string `json:"control_token"`
	LastRotate   string `json:"last_rotate,omitempty"`
	LastReason   string `json:"last_reason,omitempty"`
}

type Recovery struct {
	statePath string
	logger    *slog.Logger

	mu              sync.Mutex
	auto            bool
	token           string
	rotating        bool
	lastRotate      time.Time
	lastReason      string
	lastError       string
	autoRotations   int64
	manualRotations int64
	seen            map[string]struct{}
	seenOrder       []string
	rotateMu        sync.Mutex
	now             func() time.Time
	initialBackoff  time.Duration
	maxBackoff      time.Duration
}

type recoverySnapshot struct {
	Auto              bool
	Rotating          bool
	LastRotate        time.Time
	LastReason        string
	LastError         string
	AutoRotations     int64
	ManualRotations   int64
	CooldownRemaining time.Duration
}

func loadRecovery(statePath string, logger *slog.Logger) *Recovery {
	recovery := &Recovery{
		statePath:      statePath,
		logger:         logger,
		seen:           make(map[string]struct{}),
		now:            time.Now,
		initialBackoff: recoveryInitialBackoff,
		maxBackoff:     recoveryMaxBackoff,
	}
	if statePath != "" {
		data, err := os.ReadFile(statePath)
		if err == nil {
			var state recoveryState
			if unmarshalErr := json.Unmarshal(data, &state); unmarshalErr == nil {
				recovery.auto = state.Auto
				recovery.token = strings.TrimSpace(state.ControlToken)
				recovery.lastReason = state.LastReason
				if parsed, parseErr := time.Parse(time.RFC3339Nano, state.LastRotate); parseErr == nil {
					recovery.lastRotate = parsed
				}
			} else if logger != nil {
				logger.Warn("recovery state file ignored", "component", "recovery", "event", "recovery_state_invalid", "path", statePath)
			}
		} else if !os.IsNotExist(err) && logger != nil {
			logger.Warn("recovery state file unreadable", "component", "recovery", "event", "recovery_state_unreadable", "path", statePath, "error", err)
		}
	}
	if recovery.token == "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			panic("crypto/rand failed: " + err.Error())
		}
		recovery.token = hex.EncodeToString(buf)
		recovery.saveLocked()
	}
	return recovery
}

func recoveryStatePath(configPath string) string {
	if configPath == "" {
		return ""
	}
	return configPath + ".openvold.json"
}

func (r *Recovery) saveLocked() {
	if r == nil || r.statePath == "" {
		return
	}
	state := recoveryState{Auto: r.auto, ControlToken: r.token, LastReason: r.lastReason}
	if !r.lastRotate.IsZero() {
		state.LastRotate = r.lastRotate.UTC().Format(time.RFC3339Nano)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	dir := filepath.Dir(r.statePath)
	temp, err := os.CreateTemp(dir, ".openvold-state-*.tmp")
	if err != nil {
		r.warn("recovery state could not be saved", "error", err)
		return
	}
	tempPath := temp.Name()
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr == nil {
		writeErr = os.Rename(tempPath, r.statePath)
	}
	if writeErr != nil {
		_ = os.Remove(tempPath)
		r.warn("recovery state could not be saved", "error", writeErr)
	}
}

func (r *Recovery) warn(message string, args ...any) {
	if r != nil && r.logger != nil {
		r.logger.Warn(message, append([]any{"component", "recovery", "event", "recovery_state_failed"}, args...)...)
	}
}

func (r *Recovery) Token() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.token
}

func (r *Recovery) Auto() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.auto
}

func (r *Recovery) SetAuto(enabled bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.auto == enabled {
		return
	}
	r.auto = enabled
	r.saveLocked()
}

func (r *Recovery) Snapshot() recoverySnapshot {
	if r == nil {
		return recoverySnapshot{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	snapshot := recoverySnapshot{
		Auto:            r.auto,
		Rotating:        r.rotating,
		LastRotate:      r.lastRotate,
		LastReason:      r.lastReason,
		LastError:       r.lastError,
		AutoRotations:   r.autoRotations,
		ManualRotations: r.manualRotations,
	}
	if r.auto && !r.lastRotate.IsZero() && r.now != nil {
		if remaining := proactiveCooldown - r.now().Sub(r.lastRotate); remaining > 0 {
			snapshot.CooldownRemaining = remaining
		}
	}
	return snapshot
}

func (r *Recovery) ShouldProactive(signal string) bool {
	if r == nil || signal == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.shouldProactiveLocked(signal)
}

func (r *Recovery) ClaimProactive(signal string) bool {
	if r == nil || signal == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.shouldProactiveLocked(signal) {
		return false
	}
	r.rotating = true
	return true
}

func (r *Recovery) shouldProactiveLocked(signal string) bool {
	if _, exists := r.seen[signal]; exists {
		return false
	}
	if len(r.seenOrder) >= maxTrackedSessions {
		delete(r.seen, r.seenOrder[0])
		r.seenOrder = r.seenOrder[1:]
	}
	r.seen[signal] = struct{}{}
	r.seenOrder = append(r.seenOrder, signal)
	if !r.auto || r.rotating {
		return false
	}
	if !r.lastRotate.IsZero() && r.now().Sub(r.lastRotate) < proactiveCooldown {
		return false
	}
	return true
}

type egressRotator interface {
	Rotate(ctx context.Context, reason string) (int, error)
}

func (r *Recovery) Rotate(ctx context.Context, pool egressRotator, reason string) (int, error) {
	r.rotateMu.Lock()
	defer r.rotateMu.Unlock()
	return r.rotateLocked(ctx, pool, reason, true)
}

func (r *Recovery) ensureRotate(ctx context.Context, pool egressRotator, epoch uint64, reason string) (int, error) {
	r.rotateMu.Lock()
	defer r.rotateMu.Unlock()
	if identity.Epoch() != epoch {
		return 0, nil
	}
	return r.rotateLocked(ctx, pool, reason, false)
}

func (r *Recovery) proactiveRotate(ctx context.Context, pool egressRotator, reason string) (int, error) {
	r.rotateMu.Lock()
	defer r.rotateMu.Unlock()
	return r.rotateLocked(ctx, pool, reason, false)
}

func (r *Recovery) rotateLocked(ctx context.Context, pool egressRotator, reason string, manual bool) (int, error) {
	if pool == nil {
		err := errors.New("WARP egress is not enabled")
		r.mu.Lock()
		r.rotating = false
		r.lastError = err.Error()
		r.mu.Unlock()
		return 0, err
	}
	r.mu.Lock()
	r.rotating = true
	r.lastReason = reason
	r.mu.Unlock()
	rotated, err := pool.Rotate(ctx, reason)
	r.mu.Lock()
	r.rotating = false
	if err != nil {
		r.lastError = err.Error()
		r.mu.Unlock()
		return rotated, err
	}
	identity.BumpEpoch()
	r.lastRotate = r.now()
	r.lastError = ""
	r.lastReason = reason
	if manual {
		r.manualRotations++
	} else {
		r.autoRotations++
	}
	r.saveLocked()
	r.mu.Unlock()
	if r.logger != nil {
		r.logger.Info("egress rotated", "component", "recovery", "event", "egress_rotated", "reason", reason, "rotated", rotated, "manual", manual)
	}
	return rotated, nil
}

func retryableRotationOutcome(resp *http.Response, err error) bool {
	if err != nil {
		return errors.Is(err, errFreeTierIPBlocked)
	}
	if resp == nil {
		return false
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return true
	}
	return resp.StatusCode == http.StatusForbidden && isNetworkAbuseBlock(resp.StatusCode, peekResponseBody(resp))
}

type upstreamFailure struct {
	status int
	header http.Header
	body   []byte
	err    error
}

func captureUpstreamFailure(resp *http.Response, err error) *upstreamFailure {
	failure := &upstreamFailure{err: err}
	if resp != nil {
		failure.status = resp.StatusCode
		if resp.Header != nil {
			failure.header = resp.Header.Clone()
		}
		if resp.Body != nil {
			failure.body, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
		}
	}
	return failure
}

func (f *upstreamFailure) label() string {
	if f == nil {
		return "upstream failure"
	}
	if f.status != 0 {
		return fmt.Sprintf("HTTP %d", f.status)
	}
	if f.err != nil {
		return f.err.Error()
	}
	return "upstream failure"
}

func (f *upstreamFailure) result() (*http.Response, error) {
	if f == nil {
		return nil, errors.New("upstream request failed")
	}
	if f.status != 0 {
		header := make(http.Header, len(f.header))
		for key, values := range f.header {
			header[key] = append([]string(nil), values...)
		}
		text := http.StatusText(f.status)
		if text == "" {
			return &http.Response{StatusCode: f.status, Header: header, Body: io.NopCloser(bytes.NewReader(f.body)), ContentLength: int64(len(f.body))}, nil
		}
		return &http.Response{StatusCode: f.status, Status: fmt.Sprintf("%d %s", f.status, text), Header: header, Body: io.NopCloser(bytes.NewReader(f.body)), ContentLength: int64(len(f.body))}, nil
	}
	if f.err != nil {
		return nil, f.err
	}
	return nil, errors.New("upstream request failed")
}

func (g *Gateway) autoRecoveryAvailable(ctx context.Context, route models.Route) bool {
	if g == nil || g.recovery == nil || g.warp == nil || isDiagnosticRequest(ctx) || !g.recovery.Auto() {
		return false
	}
	if _, selected := debugKeyOverrideFrom(ctx); selected {
		return false
	}
	return g.usesWARP(route.ID, config.TierZen, route.Anonymous)
}

func (g *Gateway) doUpstreamRecovering(ctx context.Context, r *http.Request, payload map[string]any, route models.Route, bodies map[config.Tier][]byte, ids identity.RequestIDs) (*http.Response, models.Route, identity.RequestIDs, error) {
	resp, effectiveRoute, err := g.doUpstream(ctx, route, bodies, ids)
	if !g.autoRecoveryAvailable(ctx, route) || !retryableRotationOutcome(resp, err) {
		return resp, effectiveRoute, ids, err
	}
	return g.recoverUpstream(ctx, r, payload, ids, resp, effectiveRoute, err, g.warp, func(retryCtx context.Context, retryIDs identity.RequestIDs) (*http.Response, models.Route, error) {
		return g.doUpstream(retryCtx, route, bodies, retryIDs)
	})
}

// recoverUpstream holds the client request after a 429 or an abuse block,
// rotates the egress pool, bumps the session epoch, and retries the same
// request with backoff until ctx's deadline. When the budget is exhausted it
// returns the last observed upstream failure.
func (g *Gateway) recoverUpstream(ctx context.Context, r *http.Request, payload map[string]any, ids identity.RequestIDs, resp *http.Response, effectiveRoute models.Route, err error, rotator egressRotator, attempt func(context.Context, identity.RequestIDs) (*http.Response, models.Route, error)) (*http.Response, models.Route, identity.RequestIDs, error) {
	deadline := time.Now().Add(time.Duration(g.cfg.Retry.TimeoutSeconds) * time.Second)
	if configured, ok := ctx.Deadline(); ok {
		deadline = configured
	}
	scope := callerScope(r.Context())
	var last *upstreamFailure
	backoff := g.recovery.initialBackoff
	if backoff <= 0 {
		backoff = recoveryInitialBackoff
	}
	maxBackoff := g.recovery.maxBackoff
	if maxBackoff <= 0 {
		maxBackoff = recoveryMaxBackoff
	}
	retries := 0
	for {
		last = captureUpstreamFailure(resp, err)
		if time.Until(deadline) <= 0 || ctx.Err() != nil {
			break
		}
		epoch := identity.Epoch()
		rotated, rotateErr := g.recovery.ensureRotate(ctx, rotator, epoch, "auto recovery after "+last.label())
		if rotateErr != nil {
			if g.logger != nil {
				g.logger.Warn("automatic egress rotation failed", "component", "recovery", "event", "auto_rotate_failed", "request_id", ids.Request, "error", rotateErr)
			}
			break
		}
		if g.anonymous != nil {
			g.anonymous.NoteSuccess()
		}
		ids = rederiveRequestIDs(r, payload, scope, ids)
		if meta := telemetry.MetaFromContext(ctx); meta != nil {
			meta.Request = ids.Request
			meta.Session = ids.Session
		}
		wait := time.Duration(0)
		if retries > 0 {
			wait = backoff
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
		retries++
		if g.logger != nil {
			g.logger.Info("retrying request after egress rotation", "component", "recovery", "event", "auto_retry", "request_id", ids.Request, "rotated", rotated, "failure", last.label(), "backoff", wait.String())
		}
		if remaining := time.Until(deadline); wait > remaining {
			wait = remaining
		}
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			break
		}
		resp, effectiveRoute, err = attempt(ctx, ids)
		if !retryableRotationOutcome(resp, err) {
			if ctx.Err() != nil {
				break
			}
			return resp, effectiveRoute, ids, err
		}
	}
	if last == nil {
		return resp, effectiveRoute, ids, err
	}
	finalResp, finalErr := last.result()
	return finalResp, effectiveRoute, ids, finalErr
}

func rederiveRequestIDs(r *http.Request, payload map[string]any, scope string, previous identity.RequestIDs) identity.RequestIDs {
	next := identity.DeriveRequestIDs(r, payload, scope)
	next.Request = previous.Request
	return next
}

func (g *Gateway) maybeProactiveRotate(ctx context.Context, r *http.Request, payload map[string]any) {
	if g == nil || g.recovery == nil || g.warp == nil || isDiagnosticRequest(r.Context()) || isTitleGenerationRequest(payload) {
		return
	}
	if _, selected := debugKeyOverrideFrom(r.Context()); selected {
		return
	}
	signal := identity.SessionSignal(r, payload)
	if !g.recovery.ClaimProactive(signal) {
		return
	}
	go func() {
		rotateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
		defer cancel()
		rotated, err := g.recovery.proactiveRotate(rotateCtx, g.warp, "proactive new chat")
		if err != nil {
			if g.logger != nil {
				g.logger.Warn("proactive egress rotation failed", "component", "recovery", "event", "proactive_rotate_failed", "error", err)
			}
			return
		}
		if g.logger != nil {
			g.logger.Info("proactive egress rotation completed", "component", "recovery", "event", "proactive_rotated", "rotated", rotated)
		}
	}()
}
