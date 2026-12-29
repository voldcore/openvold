package dashboard

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesEmbeddedAssets(t *testing.T) {
	handler := Handler()

	cases := []struct {
		method      string
		path        string
		wantStatus  int
		wantType    string
		wantBody    string
		cacheHeader string
	}{
		{http.MethodGet, "/", http.StatusOK, "text/html", "<title>openvold", "no-store"},
		{http.MethodHead, "/", http.StatusOK, "text/html", "", "no-store"},
		{http.MethodGet, "/assets/app.js", http.StatusOK, "javascript", "/api/stats", "no-store"},
		{http.MethodGet, "/assets/app.css", http.StatusOK, "text/css", "--lime", "public, max-age=300"},
		{http.MethodGet, "/assets/missing.js", http.StatusNotFound, "", "", ""},
		{http.MethodGet, "/store.go", http.StatusNotFound, "", "", ""},
		{http.MethodGet, "/assets/../index.html", http.StatusNotFound, "", "", ""},
		{http.MethodGet, "/index.html", http.StatusNotFound, "", "", ""},
		{http.MethodPost, "/", http.StatusMethodNotAllowed, "", "", ""},
	}
	for _, tc := range cases {
		request := httptest.NewRequest(tc.method, tc.path, nil)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != tc.wantStatus {
			t.Fatalf("%s %s status = %d, want %d", tc.method, tc.path, recorder.Code, tc.wantStatus)
		}
		if tc.wantType != "" && !strings.Contains(recorder.Header().Get("Content-Type"), tc.wantType) {
			t.Fatalf("%s %s content type = %q, want %q", tc.method, tc.path, recorder.Header().Get("Content-Type"), tc.wantType)
		}
		if tc.wantBody != "" && !strings.Contains(recorder.Body.String(), tc.wantBody) {
			t.Fatalf("%s %s body missing %q", tc.method, tc.path, tc.wantBody)
		}
		if tc.wantBody == "" && tc.method == http.MethodHead && recorder.Body.Len() != 0 {
			t.Fatalf("HEAD %s returned a body", tc.path)
		}
		if tc.wantStatus == http.StatusOK {
			if got := recorder.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") {
				t.Fatalf("%s %s CSP = %q", tc.method, tc.path, got)
			}
			if got := recorder.Header().Get("Cache-Control"); got != tc.cacheHeader {
				t.Fatalf("%s %s Cache-Control = %q, want %q", tc.method, tc.path, got, tc.cacheHeader)
			}
		}
	}
}

func TestHandlerIndexReferencesLocalAssetsOnly(t *testing.T) {
	recorder := httptest.NewRecorder()
	Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	body, _ := io.ReadAll(recorder.Body)
	html := string(body)
	if !strings.Contains(html, `src="/assets/app.js"`) || !strings.Contains(html, `href="/assets/app.css"`) {
		t.Fatalf("index does not reference embedded assets")
	}
	if strings.Contains(html, "http://") || strings.Contains(html, "https://cdn") {
		t.Fatalf("index references external resources")
	}
}

func TestHandlerDoesNotExposeResetControl(t *testing.T) {
	cases := []struct {
		path      string
		forbidden []string
	}{
		{
			path:      "/",
			forbidden: []string{"Сбросить статистику", "resetBtn", "resetDialog", "resetTitle"},
		},
		{
			path:      "/assets/app.js",
			forbidden: []string{"/api/stats/reset", "resetStats", "resetBtn", "resetDialog"},
		},
	}
	for _, tc := range cases {
		recorder := httptest.NewRecorder()
		Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want %d", tc.path, recorder.Code, http.StatusOK)
		}
		body := recorder.Body.String()
		for _, forbidden := range tc.forbidden {
			if strings.Contains(body, forbidden) {
				t.Fatalf("GET %s still exposes reset UI marker %q", tc.path, forbidden)
			}
		}
	}
}
