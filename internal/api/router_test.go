package api

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bdemirpolat/leasegate/internal/config"
)

func TestRouter(t *testing.T) {
	built := fstest.MapFS{
		"index.html":    {Data: []byte("<html>app</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	tests := []struct {
		name       string
		webApp     fstest.MapFS
		method     string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"root serves index", built, "GET", "/", 200, "<html>app</html>"},
		{"asset file", built, "GET", "/assets/app.js", 200, "console.log(1)"},
		{"web app route falls back to index", built, "GET", "/requests/42", 200, "<html>app</html>"},
		{"directory is not listed", built, "GET", "/assets/", 200, "<html>app</html>"},
		{"unknown api path is 404, not index", built, "GET", "/api/nothing", 404, `"code":"not_found"`},
		{"not built", fstest.MapFS{".gitkeep": {}}, "GET", "/", 404, "The web app is not built."},
		{"post to web app is not allowed", built, "POST", "/", 405, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			NewRouter(nil, testTelemetry(t), nil, config.Config{PublicURL: "https://example.com"}, slog.New(slog.DiscardHandler), tt.webApp).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, nil))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Fatalf("body = %q, want it to contain %q", rec.Body.String(), tt.wantBody)
			}
		})
	}
}
