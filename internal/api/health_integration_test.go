//go:build integration

package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bdemirpolat/leasegate/internal/service"
	"github.com/bdemirpolat/leasegate/internal/testdb"
)

// newTestRouter returns the real router on a fresh test database.
func newTestRouter(t *testing.T) (http.Handler, *service.Service) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	cfg := testdb.Config(t)
	box := testdb.Box(t, cfg)
	svc, err := service.New(t.Context(), cfg, box, log, nil)
	if err != nil {
		t.Fatalf("service.New() error = %v", err)
	}
	t.Cleanup(func() { _ = svc.Close(context.Background()) }) // may already be closed by the test
	return NewRouter(svc, svc.Telemetry(), box, cfg, log, fstest.MapFS{}), svc
}

// call sends one request and returns the status and body.
func call(t *testing.T, router http.Handler, method, path, body string) (int, string) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), method, "http://localhost:8080"+path, r)
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/json")
	}
	router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// Database down = live but not ready. Both answer for any Host.
func TestHealth(t *testing.T) {
	router, svc := newTestRouter(t)
	check := func(path string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Host = "wrong.example"
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("GET %s = %d, want %d", path, rec.Code, want)
		}
	}
	check("/livez", http.StatusOK)
	check("/readyz", http.StatusOK)
	if err := svc.Close(t.Context()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	check("/livez", http.StatusOK)
	check("/readyz", http.StatusServiceUnavailable)
}
