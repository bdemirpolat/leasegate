//go:build integration

package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bdemirpolat/leasegate/internal/service"
	"github.com/bdemirpolat/leasegate/internal/testdb"
)

func TestSetupRateLimitAndHealthExempt(t *testing.T) {
	router, _ := newTestRouter(t)
	for i := range 10 {
		status, _ := call(t, router, http.MethodPost, "/api/setup/verify", `{"token":"wrong"}`)
		if status == http.StatusTooManyRequests {
			t.Fatalf("call %d hit rate limit too early", i+1)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://localhost:8080/api/setup/verify", strings.NewReader(`{"token":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("11th call status = %d, want 429 (%s)", rec.Code, rec.Body.String())
	}
	if secs, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || secs < 1 {
		t.Fatalf("Retry-After = %q, want positive seconds", rec.Header().Get("Retry-After"))
	}
	if !strings.Contains(rec.Body.String(), `"code":"rate_limited"`) {
		t.Fatalf("body = %s, want rate_limited", rec.Body.String())
	}

	if got, _ := call(t, router, http.MethodGet, "/readyz", ""); got != http.StatusOK {
		t.Fatalf("GET /readyz after rate limit = %d, want 200", got)
	}
}

func TestLoginRateLimitIgnoresFakeXForwardedFor(t *testing.T) {
	cfg := testdb.Config(t)
	box := testdb.Box(t, cfg)
	log := slog.New(slog.DiscardHandler)
	svc, err := service.New(t.Context(), cfg, box, log, nil)
	if err != nil {
		t.Fatalf("service.New() error = %v", err)
	}
	t.Cleanup(func() { _ = svc.Close(context.Background()) })

	// Without LEASEGATE_TRUSTED_PROXIES, changing X-Forwarded-For changes nothing.
	untrusted := NewRouter(svc, svc.Telemetry(), box, cfg, log, fstest.MapFS{})
	for i := range 60 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:8080/api/auth/login/acme", nil)
		req.RemoteAddr = "198.51.100.10:1234"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("1.1.1.%d", i+1))
		untrusted.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d hit rate limit early", i+1)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:8080/api/auth/login/acme", nil)
	req.RemoteAddr = "198.51.100.10:1234"
	req.Header.Set("X-Forwarded-For", "1.1.1.99")
	untrusted.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("61st request = %d (Retry-After=%q), want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}

	// With a trusted proxy, the rightmost untrusted IP is used and a spoofed left IP is ignored.
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	trusted := NewRouter(svc, svc.Telemetry(), box, cfg, log, fstest.MapFS{})
	for i := range 60 {
		r := httptest.NewRecorder()
		q := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:8080/api/auth/login/acme", nil)
		q.RemoteAddr = "10.0.0.1:1234"
		q.Header.Set("X-Forwarded-For", fmt.Sprintf("2.2.2.%d, 198.51.100.20", i+1))
		trusted.ServeHTTP(r, q)
		if r.Code == http.StatusTooManyRequests {
			t.Fatalf("trusted proxy request %d hit rate limit early", i+1)
		}
	}
	r61 := httptest.NewRecorder()
	q61 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:8080/api/auth/login/acme", nil)
	q61.RemoteAddr = "10.0.0.1:1234"
	q61.Header.Set("X-Forwarded-For", "2.2.2.99, 198.51.100.20")
	trusted.ServeHTTP(r61, q61)
	if r61.Code != http.StatusTooManyRequests {
		t.Fatalf("61st request via trusted proxy = %d, want 429", r61.Code)
	}

	// A different real client behind the same proxy is not blocked.
	other := httptest.NewRecorder()
	qOther := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:8080/api/auth/login/acme", nil)
	qOther.RemoteAddr = "10.0.0.1:1234"
	qOther.Header.Set("X-Forwarded-For", "198.51.100.21")
	trusted.ServeHTTP(other, qOther)
	if other.Code == http.StatusTooManyRequests {
		t.Fatal("other client IP behind trusted proxy was rate limited")
	}
}

func TestAPIRoutesSendNoStore(t *testing.T) {
	router, _ := newTestRouter(t)
	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/setup"},
		{http.MethodGet, "/api/me"},
		{http.MethodGet, "/api/requests"},
		{http.MethodGet, "/api/auth/login/acme"},
		{http.MethodPost, "/api/auth/logout"},
		{http.MethodPost, "/api/requests"},
		{http.MethodPost, "/api/requests/000000000000000000000001/password"},
	}
	for _, rt := range routes {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), rt.method, "http://localhost:8080"+rt.path, nil)
		if rt.method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		router.ServeHTTP(rec, req)
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s %s Cache-Control = %q, want no-store (status=%d)", rt.method, rt.path, got, rec.Code)
		}
	}
}
