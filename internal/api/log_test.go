package api

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/service"
	"github.com/bdemirpolat/leasegate/internal/telemetry"
)

func TestRequestLog(t *testing.T) {
	var out bytes.Buffer
	send := func(level slog.Level, path string) string {
		out.Reset()
		log := slog.New(NewLogHandler(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: level})))
		router := NewRouter(nil, testTelemetry(t), nil, config.Config{PublicURL: "https://example.com"}, log, fstest.MapFS{})
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com"+path, nil))
		return out.String()
	}

	line := send(slog.LevelDebug, "/api/me?code=secret-code")
	for _, want := range []string{`"request_id":"`, `"route":"GET /api/me"`, `"status":401`, `"method":"GET"`} {
		if !strings.Contains(line, want) {
			t.Errorf("debug line %q has no %s", line, want)
		}
	}
	if strings.Contains(line, "secret-code") {
		t.Errorf("debug line holds the query: %q", line)
	}
	if got := send(slog.LevelDebug, "/livez"); got != "" {
		t.Errorf("health check logged: %q", got)
	}
	if got := send(slog.LevelInfo, "/api/me"); got != "" {
		t.Errorf("request logged without debug: %q", got)
	}
}

func TestErrorLevels(t *testing.T) {
	var out bytes.Buffer
	h := &Handler{log: slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		ctx   context.Context
		err   error
		level string
	}{
		{t.Context(), errNotFound, "DEBUG"}, // wrong input is not a warning
		{t.Context(), errBadIdempotencyKey, "DEBUG"},
		{t.Context(), errCrossOrigin, "WARN"},
		{t.Context(), &service.Error{Status: http.StatusForbidden, Code: "forbidden"}, "WARN"},
		{t.Context(), errors.New("boom"), "ERROR"},
		{gone, context.Canceled, "DEBUG"},
	}
	for _, tt := range tests {
		out.Reset()
		h.writeError(httptest.NewRecorder(), httptest.NewRequestWithContext(tt.ctx, http.MethodGet, "/", nil), tt.err)
		if !strings.Contains(out.String(), `"level":"`+tt.level+`"`) {
			t.Errorf("%v logged as %q, want %s", tt.err, out.String(), tt.level)
		}
	}
}

func testTelemetry(t *testing.T) *telemetry.Telemetry {
	t.Helper()
	tel, err := telemetry.New("test")
	if err != nil {
		t.Fatal(err)
	}
	return tel
}
