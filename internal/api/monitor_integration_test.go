//go:build integration

package api

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/testidp"
)

// TestMonitoring turns the monitoring port on and sends to a fake collector.
func TestMonitoring(t *testing.T) {
	app, svc, _ := newTestServer(t)
	idp := testidp.New(t)
	token, err := svc.PrepareSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	admin := newBrowser(t, app)
	admin.want(http.MethodPost, "/api/setup/verify", `{"token":"`+token+`"}`, 204, "")
	admin.want(http.MethodPut, "/api/setup/idp", addIDPBody("acme", idp), 204, "")
	idp.NextLogin(map[string]any{"sub": "a", "email": "a@example.com", "email_verified": true, "name": "a"})
	if got := admin.login("acme"); got != "/" {
		t.Fatalf("login ended at %q", got)
	}

	monitor := httptest.NewServer(NewMonitorHandler(svc))
	t.Cleanup(monitor.Close)
	get := func(path, password string) (int, string) {
		t.Helper()
		auth := ""
		if password != "" {
			auth = "Basic " + base64.StdEncoding.EncodeToString([]byte("any:"+password))
		}
		return send(t, monitor.URL, http.MethodGet, path, auth, "")
	}
	if status, _ := get("/metrics", ""); status != 404 {
		t.Fatalf("/metrics while off = %d, want 404", status)
	}

	var made struct{ Password string }
	status, _, body := admin.do(http.MethodPut, "/api/settings/monitoring", `{"page_on":true,"metrics_on":true}`)
	if err := json.Unmarshal([]byte(body), &made); err != nil || status != 200 || made.Password == "" {
		t.Fatalf("turn on = %d %s", status, body)
	}
	for _, password := range []string{"", "wrong"} {
		if status, _ := get("/", password); status != 401 {
			t.Fatalf("page with %q = %d, want 401", password, status)
		}
	}
	for path, want := range map[string]string{
		"/":        "PUT /api/settings/monitoring",
		"/metrics": `http_server_request_duration_seconds_count{http_request_method="PUT",http_response_status_code="200",http_route="PUT /api/settings/monitoring"} 1`,
	} {
		if status, body := get(path, made.Password); status != 200 || !strings.Contains(body, want) {
			t.Fatalf("GET %s = %d, want %q in:\n%s", path, status, want, body)
		}
	}
	_, metrics := get("/metrics", made.Password)
	for _, want := range []string{"leasegate_grants_overdue 0", "leasegate_requests_pending 0", `kind="metadata database"`, "leasegate_goroutines"} {
		if !strings.Contains(metrics, want) {
			t.Fatalf("/metrics lacks %q:\n%s", want, metrics)
		}
	}

	sent := make(chan string, 10)
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // only the path and header matter
		sent <- r.URL.Path + " " + r.Header.Get("X-Key")
	}))
	t.Cleanup(collector.Close)
	form := `{"on":true,"endpoint":"` + collector.URL + `","headers":"X-Key: k1","metrics":true,"traces":true,"sample_percent":100}`
	admin.want(http.MethodPost, "/api/settings/otel/test", form, 204, "")
	for _, want := range []string{"/v1/traces k1", "/v1/metrics k1"} {
		if got := <-sent; got != want {
			t.Fatalf("collector got %q, want %q", got, want)
		}
	}
	admin.want(http.MethodPut, "/api/settings/otel", form, 204, "")
	admin.want(http.MethodGet, "/api/settings/monitoring", "", 200, `"has_headers":true`)
	if _, _, body := admin.do(http.MethodGet, "/api/settings/monitoring", ""); strings.Contains(body, "k1") || strings.Contains(body, made.Password) {
		t.Fatalf("a secret is in the answer: %s", body)
	}
	// The stored API key must not go to a new address.
	admin.want(http.MethodPut, "/api/settings/otel",
		`{"on":true,"endpoint":"https://other.example.com","metrics":true,"traces":false,"sample_percent":10}`, 400, "otel_headers_again")
	admin.want(http.MethodPut, "/api/settings/otel",
		`{"on":true,"endpoint":"http://collector.example.com","metrics":true,"traces":false,"sample_percent":10}`, 400, "otel_endpoint")
}
