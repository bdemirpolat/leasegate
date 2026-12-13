package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bdemirpolat/leasegate/internal/config"
)

func newProtectTestRouter(t *testing.T, publicURL string) http.Handler {
	t.Helper()
	webApp := fstest.MapFS{"index.html": {Data: []byte(`<html><meta name="csp-nonce" content="__CSP_NONCE__" /></html>`)}}
	return NewRouter(nil, testTelemetry(t), nil, config.Config{PublicURL: publicURL}, slog.New(slog.DiscardHandler), webApp)
}

func TestHostCheck(t *testing.T) {
	tests := []struct {
		name       string
		publicURL  string
		host       string
		path       string
		wantStatus int
	}{
		{"exact https host", "https://jit.example.com", "jit.example.com", "/api/nothing", 404},
		{"uppercase host", "https://jit.example.com", "JIT.EXAMPLE.COM", "/api/nothing", 404},
		{"https default port 443", "https://jit.example.com", "jit.example.com:443", "/api/nothing", 404},
		{"http default port 80", "http://localhost", "localhost:80", "/api/nothing", 404},
		{"explicit port matches", "http://localhost:8080", "localhost:8080", "/api/nothing", 404},
		{"wrong host refused", "https://jit.example.com", "evil.com", "/api/nothing", 421},
		{"wrong port refused", "https://jit.example.com", "jit.example.com:8443", "/api/nothing", 421},
		{"missing public URL fails closed", "", "jit.example.com", "/api/nothing", 421},
		{"web path wrong host refused", "https://jit.example.com", "evil.com", "/", 421},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := newProtectTestRouter(t, tt.publicURL)
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.path, nil)
			req.Host = tt.host
			router.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == 421 && !strings.Contains(rec.Body.String(), `"code":"wrong_host"`) {
				t.Fatalf("body = %s, want wrong_host", rec.Body.String())
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Fatalf("X-Content-Type-Options = %q on status %d", got, rec.Code)
			}
		})
	}
}

func TestCrossSiteRefused(t *testing.T) {
	router := newProtectTestRouter(t, "https://jit.example.com")
	for _, header := range []struct{ k, v string }{
		{"Sec-Fetch-Site", "cross-site"},
		{"Origin", "https://evil.com"},
	} {
		t.Run(header.k, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://jit.example.com/api/nothing", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(header.k, header.v)
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
		})
	}
}

func TestRequireJSON(t *testing.T) {
	router := newProtectTestRouter(t, "https://jit.example.com")
	tests := []struct {
		name        string
		method      string
		path        string
		contentType string
		body        string
		wantStatus  int
	}{
		{"form post refused", http.MethodPost, "/api/nothing", "application/x-www-form-urlencoded", "a=1", 415},
		{"multipart post refused", http.MethodPost, "/api/nothing", "multipart/form-data; boundary=abc", "--abc--", 415},
		{"text plain post refused", http.MethodPost, "/api/nothing", "text/plain", "hi", 415},
		{"missing content type post refused", http.MethodPost, "/api/nothing", "", "", 415},
		{"form put refused", http.MethodPut, "/api/nothing", "application/x-www-form-urlencoded", "a=1", 415},
		{"json with charset allowed", http.MethodPost, "/api/nothing", "application/json; charset=utf-8", "{}", 404},
		{"bodyless delete without content type allowed", http.MethodDelete, "/api/nothing", "", "", 404},
		{"delete with form content type refused", http.MethodDelete, "/api/nothing", "application/x-www-form-urlencoded", "a=1", 415},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), tt.method, "https://jit.example.com"+tt.path, strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			router.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == 415 && !strings.Contains(rec.Body.String(), `"code":"unsupported_media_type"`) {
				t.Fatalf("body = %s, want unsupported_media_type", rec.Body.String())
			}
		})
	}
}

func TestSecurityHeadersAndCSPNonce(t *testing.T) {
	httpsRouter := newProtectTestRouter(t, "https://jit.example.com")
	httpRouter := newProtectTestRouter(t, "http://localhost:8080")

	rec1 := httptest.NewRecorder()
	httpsRouter.ServeHTTP(rec1, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://jit.example.com/", nil))
	rec2 := httptest.NewRecorder()
	httpsRouter.ServeHTTP(rec2, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://jit.example.com/", nil))

	for _, rec := range []*httptest.ResponseRecorder{rec1, rec2} {
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q", got)
		}
		if got := rec.Header().Get("Referrer-Policy"); got != "same-origin" {
			t.Fatalf("Referrer-Policy = %q", got)
		}
		if got := rec.Header().Get("Strict-Transport-Security"); got != "max-age=31536000" {
			t.Fatalf("Strict-Transport-Security = %q", got)
		}
		for _, k := range []string{"Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy"} {
			if got := rec.Header().Get(k); got != "same-origin" {
				t.Fatalf("%s = %q", k, got)
			}
		}
		for k := range rec.Header() {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Fatalf("unexpected CORS header %s", k)
			}
		}
	}

	csp1 := rec1.Header().Get("Content-Security-Policy")
	csp2 := rec2.Header().Get("Content-Security-Policy")
	if strings.Contains(csp1, "unsafe-inline") || strings.Contains(csp1, "unsafe-eval") {
		t.Fatalf("CSP allows unsafe directive: %s", csp1)
	}
	for _, want := range []string{"default-src 'none'", "script-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "style-src 'self' 'nonce-"} {
		if !strings.Contains(csp1, want) {
			t.Fatalf("CSP %q missing %q", csp1, want)
		}
	}
	nonce1 := extractMetaNonce(t, rec1.Body.String())
	nonce2 := extractMetaNonce(t, rec2.Body.String())
	if nonce1 == "" || nonce1 == cspNoncePlaceholder || nonce1 == nonce2 {
		t.Fatalf("nonces not fresh/unique: %q vs %q", nonce1, nonce2)
	}
	if !strings.Contains(csp1, "'nonce-"+nonce1+"'") {
		t.Fatalf("CSP %q does not match HTML nonce %q", csp1, nonce1)
	}
	if !strings.Contains(csp2, "'nonce-"+nonce2+"'") {
		t.Fatalf("CSP %q does not match HTML nonce %q", csp2, nonce2)
	}

	// Agents get passwords and results here: no cache may keep them.
	recMCP := httptest.NewRecorder()
	httpsRouter.ServeHTTP(recMCP, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://jit.example.com/mcp", nil))
	if got := recMCP.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control of /mcp = %q", got)
	}

	// HSTS must not be set on http://localhost.
	recHTTP := httptest.NewRecorder()
	httpRouter.ServeHTTP(recHTTP, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:8080/api/nothing", nil))
	if got := recHTTP.Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("HSTS set on http://localhost: %q", got)
	}
	if got := recHTTP.Header().Get("Content-Security-Policy"); strings.Contains(got, "'nonce-") {
		t.Fatalf("API CSP should not include style nonce: %q", got)
	}
}

func TestCacheHeaders(t *testing.T) {
	webApp := fstest.MapFS{
		"index.html":        {Data: []byte(`<html><meta name="csp-nonce" content="__CSP_NONCE__" /></html>`)},
		"assets/app-abc.js": {Data: []byte(`console.log("ok")`)},
	}
	router := NewRouter(nil, testTelemetry(t), nil, config.Config{PublicURL: "https://jit.example.com"}, slog.New(slog.DiscardHandler), webApp)

	tests := []struct {
		name   string
		method string
		path   string
		host   string
		want   string
	}{
		{"api 404 is no-store", http.MethodGet, "/api/nothing", "jit.example.com", "no-store"},
		{"api 415 is no-store", http.MethodPost, "/api/nothing", "jit.example.com", "no-store"},
		{"api wrong host is no-store", http.MethodGet, "/api/nothing", "evil.com", "no-store"},
		{"index root is no-cache", http.MethodGet, "/", "jit.example.com", "no-cache"},
		{"spa route is no-cache", http.MethodGet, "/requests/42", "jit.example.com", "no-cache"},
		{"explicit index.html is no-cache", http.MethodGet, "/index.html", "jit.example.com", "no-cache"},
		{"hashed asset is cached immutable", http.MethodGet, "/assets/app-abc.js", "jit.example.com", "public, max-age=31536000, immutable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), tt.method, "https://jit.example.com"+tt.path, nil)
			req.Host = tt.host
			router.ServeHTTP(rec, req)
			if got := rec.Header().Get("Cache-Control"); got != tt.want {
				t.Fatalf("Cache-Control = %q, want %q (status=%d)", got, tt.want, rec.Code)
			}
		})
	}
}

func extractMetaNonce(t *testing.T, html string) string {
	t.Helper()
	const prefix = `<meta name="csp-nonce" content="`
	_, after, ok := strings.Cut(html, prefix)
	if !ok {
		t.Fatalf("meta csp-nonce missing in %q", html)
	}
	nonce, _, ok := strings.Cut(after, `"`)
	if !ok {
		t.Fatalf("malformed meta csp-nonce in %q", html)
	}
	return nonce
}
