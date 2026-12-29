package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenDashboardEndpoint(t *testing.T) {
	recovery, _ := newTestRecovery(t)
	controller := &RuntimeController{recovery: recovery}
	handler := controller.ControlHandler()
	token := recovery.Token()

	original := openDashboardBrowser
	var opened []string
	openDashboardBrowser = func(target string) error {
		opened = append(opened, target)
		return nil
	}
	t.Cleanup(func() { openDashboardBrowser = original })

	do := func(method, bearer, host string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "http://127.0.0.1:18081/api/open-dashboard", nil)
		if host != "" {
			request.Host = host
		}
		if bearer != "" {
			request.Header.Set("Authorization", "Bearer "+bearer)
		}
		request.Header.Set("Origin", "http://localhost:5173")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	if recorder := do(http.MethodPost, "", "127.0.0.1:18081"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized open status = %d, want 401", recorder.Code)
	}
	if recorder := do(http.MethodPost, "wrong-token", "127.0.0.1:18081"); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-token open status = %d, want 401", recorder.Code)
	}
	if recorder := do(http.MethodGet, token, "127.0.0.1:18081"); recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET open status = %d, want 405", recorder.Code)
	}

	recorder := do(http.MethodPost, token, "localhost:19090")
	if recorder.Code != http.StatusOK {
		t.Fatalf("POST open status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("open CORS header = %q, want *", recorder.Header().Get("Access-Control-Allow-Origin"))
	}
	if len(opened) != 1 || opened[0] != "http://127.0.0.1:19090/" {
		t.Fatalf("opened = %v, want dashboard URL on request port", opened)
	}

	recorder = do(http.MethodPost, token, "192.168.1.20:19090")
	if recorder.Code != http.StatusOK {
		t.Fatalf("non-loopback host open status = %d", recorder.Code)
	}
	if opened[len(opened)-1] != defaultDashboardURL {
		t.Fatalf("non-loopback host opened %q, want %q", opened[len(opened)-1], defaultDashboardURL)
	}

	options := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:18081/api/open-dashboard", nil)
	options.Header.Set("Origin", "http://localhost:5173")
	options.Header.Set("Access-Control-Request-Method", "POST")
	options.Header.Set("Access-Control-Request-Headers", "authorization")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, options)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS open status = %d, want 204", recorder.Code)
	}
	if recorder.Header().Get("Access-Control-Allow-Origin") != "*" || recorder.Header().Get("Access-Control-Allow-Headers") == "" {
		t.Fatalf("OPTIONS open CORS headers = %v", recorder.Header())
	}

	openDashboardBrowser = func(string) error { return errors.New("browser failed") }
	if recorder := do(http.MethodPost, token, "127.0.0.1:18081"); recorder.Code != http.StatusInternalServerError {
		t.Fatalf("failed browser open status = %d, want 500", recorder.Code)
	}
}

func TestDashboardURLFromRequest(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:18081": "http://127.0.0.1:18081/",
		"localhost:18082": "http://127.0.0.1:18082/",
		"[::1]:18083":     "http://127.0.0.1:18083/",
		"192.168.1.5:80":  defaultDashboardURL,
		"127.0.0.1":       defaultDashboardURL,
		"":                defaultDashboardURL,
	}
	for host, want := range cases {
		request := httptest.NewRequest(http.MethodPost, "/api/open-dashboard", nil)
		request.Host = host
		if got := dashboardURLFromRequest(request); got != want {
			t.Fatalf("dashboardURLFromRequest(%q) = %q, want %q", host, got, want)
		}
	}
}
