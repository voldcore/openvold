package gateway

import (
	"net"
	"net/http"
	"os/exec"
	"strings"
)

const defaultDashboardURL = "http://127.0.0.1:18081/"

// openDashboardBrowser launches the system default browser on Windows. It is a
// variable so tests can observe the requested URL without starting a browser.
var openDashboardBrowser = func(target string) error {
	command := exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}

func (m *RuntimeController) controlOpenDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeControlError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	target := dashboardURLFromRequest(r)
	if err := openDashboardBrowser(target); err != nil {
		if m.logger != nil {
			m.logger.Warn("dashboard browser could not be opened", "component", "dashboard", "event", "dashboard_open_failed", "error", err)
		}
		writeControlError(w, http.StatusInternalServerError, "could not open dashboard in browser")
		return
	}
	writeControlJSON(w, http.StatusOK, map[string]any{"ok": true, "url": target})
}

// dashboardURLFromRequest keeps the local control listener's port while always
// pointing the browser at IPv4 loopback. Non-loopback Host values fall back to
// the default dashboard address so the endpoint cannot be aimed at remote URLs.
func dashboardURLFromRequest(r *http.Request) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(r.Host))
	if err != nil || port == "" {
		return defaultDashboardURL
	}
	switch strings.Trim(host, "[]") {
	case "127.0.0.1", "localhost", "::1":
		return "http://127.0.0.1:" + port + "/"
	default:
		return defaultDashboardURL
	}
}
