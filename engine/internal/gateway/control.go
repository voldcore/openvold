package gateway

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/voldcore/openvold/engine/internal/buildinfo"
	"github.com/voldcore/openvold/engine/internal/dashboard"
	"github.com/voldcore/openvold/engine/internal/identity"
)

// ControlStatus is the local control API's view of the gateway and its egress
// rotation state. It never includes secrets or the control token.
type ControlStatus struct {
	Version         string      `json:"version"`
	Ready           bool        `json:"ready"`
	API             string      `json:"api"`
	Auto            bool        `json:"auto"`
	Rotating        bool        `json:"rotating"`
	Epoch           uint64      `json:"epoch"`
	CooldownSeconds float64     `json:"cooldown_seconds"`
	LastRotate      *time.Time  `json:"last_rotate,omitempty"`
	LastReason      string      `json:"last_reason,omitempty"`
	LastError       string      `json:"last_error,omitempty"`
	AutoRotations   int64       `json:"auto_rotations"`
	ManualRotations int64       `json:"manual_rotations"`
	Warp            *WarpStatus `json:"warp,omitempty"`
	Egress          []string    `json:"egress"`
}

// ControlStatus reports the current runtime and rotation state.
func (m *RuntimeController) ControlStatus() ControlStatus {
	status := ControlStatus{
		Version: buildinfo.Version,
		Epoch:   identity.Epoch(),
		Egress:  []string{},
	}
	if runtime := m.current.Load(); runtime != nil {
		status.Ready = true
		status.API = runtime.config.Listen
	}
	if m.recovery != nil {
		snapshot := m.recovery.Snapshot()
		status.Auto = snapshot.Auto
		status.Rotating = snapshot.Rotating
		status.LastReason = snapshot.LastReason
		status.LastError = snapshot.LastError
		status.AutoRotations = snapshot.AutoRotations
		status.ManualRotations = snapshot.ManualRotations
		status.CooldownSeconds = snapshot.CooldownRemaining.Seconds()
		if !snapshot.LastRotate.IsZero() {
			last := snapshot.LastRotate.UTC()
			status.LastRotate = &last
		}
	}
	if resources := m.Resources(); resources.Warp != nil {
		status.Warp = resources.Warp
		if len(resources.Warp.Egress) > 0 {
			status.Egress = append(status.Egress, resources.Warp.Egress...)
		}
	}
	return status
}

// ControlHandler serves the loopback-only control API used by the GUI panel.
// Every endpoint except /healthz requires the bearer token persisted alongside
// the configuration.
func (m *RuntimeController) ControlHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeControlError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeControlJSON(w, http.StatusOK, map[string]any{"ok": true, "author": "voldcore", "repo": "https://github.com/voldcore/openvold"})
	})
	mux.HandleFunc("/status", m.controlAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeControlError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeControlJSON(w, http.StatusOK, m.ControlStatus())
	}))
	mux.HandleFunc("/rotate", m.controlAuth(m.controlRotate))
	mux.HandleFunc("/auto", m.controlAuth(m.controlAuto))
	m.registerDashboardHandlers(mux)
	mux.Handle("/", dashboard.Handler())
	return controlCORS(mux)
}

// controlRotate handles a manual egress rotation. It is shared by the
// token-protected /rotate control endpoint and the same-origin /api/rotate
// endpoint used by the embedded dashboard.
func (m *RuntimeController) controlRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeControlError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	runtime := m.current.Load()
	if runtime == nil || runtime.gateway == nil || m.warpPool == nil {
		writeControlError(w, http.StatusServiceUnavailable, "WARP egress is not enabled")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()
	rotated, err := m.recovery.Rotate(ctx, m.warpPool, "manual rotation")
	if err != nil {
		writeControlJSON(w, http.StatusBadGateway, map[string]any{
			"ok":      false,
			"error":   err.Error(),
			"rotated": rotated,
			"status":  m.ControlStatus(),
		})
		return
	}
	writeControlJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"rotated": rotated,
		"status":  m.ControlStatus(),
	})
}

// controlAuto handles enabling or disabling auto-rotation. It is shared by the
// token-protected /auto control endpoint and the same-origin /api/auto endpoint
// used by the embedded dashboard.
func (m *RuntimeController) controlAuto(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeControlError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		writeControlError(w, http.StatusBadRequest, "request body could not be read")
		return
	}
	enabled, ok := parseAutoEnabled(r, body)
	if !ok {
		writeControlError(w, http.StatusBadRequest, "expected JSON body {\"enabled\": true|false}")
		return
	}
	m.recovery.SetAuto(enabled)
	writeControlJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"auto":   enabled,
		"status": m.ControlStatus(),
	})
}

func (m *RuntimeController) controlAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		expected := ""
		if m.recovery != nil {
			expected = m.recovery.Token()
		}
		if expected == "" {
			writeControlError(w, http.StatusServiceUnavailable, "control token is unavailable")
			return
		}
		provided := ""
		if header := strings.TrimSpace(r.Header.Get("Authorization")); len(header) > 7 && strings.EqualFold(header[:7], "Bearer ") {
			provided = strings.TrimSpace(header[7:])
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			writeControlError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func controlCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The embedded dashboard is served from the control listener itself:
		// its pages and API are same-origin and must not inherit the permissive
		// CORS policy meant for the token-authenticated panel endpoints.
		if isDashboardPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isDashboardPath(path string) bool {
	if path == "/api/open-dashboard" {
		// The desktop panel calls this token-protected endpoint cross-origin.
		return false
	}
	return path == "/" || strings.HasPrefix(path, "/assets/") || strings.HasPrefix(path, "/api/")
}

func parseAutoEnabled(r *http.Request, body []byte) (bool, bool) {
	if query := strings.TrimSpace(r.URL.Query().Get("enabled")); query != "" {
		switch strings.ToLower(query) {
		case "true", "1", "on":
			return true, true
		case "false", "0", "off":
			return false, true
		}
		return false, false
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return false, false
	}
	var payload struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err == nil && payload.Enabled != nil {
		return *payload.Enabled, true
	}
	switch strings.ToLower(text) {
	case "true", "on":
		return true, true
	case "false", "off":
		return false, true
	}
	return false, false
}

func writeControlJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeControlError(w http.ResponseWriter, status int, message string) {
	writeControlJSON(w, status, map[string]any{"ok": false, "error": message})
}
