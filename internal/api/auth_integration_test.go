//go:build integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/service"
	"github.com/bdemirpolat/leasegate/internal/testdb"
	"github.com/bdemirpolat/leasegate/internal/testidp"
)

// TestSetupAndLogin runs setup and logins like real browsers: with cookies,
// following every redirect through the fake IdP.
func TestSetupAndLogin(t *testing.T) {
	var logs bytes.Buffer
	app, svc, cfg := newTestServer(t, &logs)
	idp := testidp.New(t)
	token, err := svc.PrepareSetup(t.Context())
	if err != nil {
		t.Fatalf("PrepareSetup() error = %v", err)
	}
	operator, stranger := newBrowser(t, app), newBrowser(t, app)
	idpBody := addIDPBody("acme", idp)

	// Only the browser that entered the setup token may connect the IdP.
	stranger.want(http.MethodPut, "/api/setup/idp", idpBody, 401, "setup_token_required")
	operator.want(http.MethodPost, "/api/setup/verify", `{"token":"`+token+`"}`, 204, "")
	helper := newBrowser(t, app)
	helper.want(http.MethodPost, "/api/setup/verify", `{"token":"`+token+`"}`, 204, "")
	operator.want(http.MethodPut, "/api/setup/idp", addIDPBody("typo", idp), 204, "")
	operator.want(http.MethodPut, "/api/setup/idp", idpBody, 204, "") // replaces the first try
	operator.want(http.MethodGet, "/api/setup", "", 200,
		`{"completed":false,"idps":[{"id":"acme","name":"IdP acme"}],"password_login":false,"redirect_base":"`+app+`/api/auth/callback/"}`)

	// Nobody else can log in first and become admin.
	if got := stranger.login("acme"); got != "/?login_error=setup_in_progress" {
		t.Fatalf("stranger login during setup ended at %q", got)
	}

	idp.NextLogin(map[string]any{"sub": "op", "email": "op@example.com", "email_verified": true, "name": "Op"})
	if got := operator.login("acme"); got != "/" {
		t.Fatalf("operator login ended at %q, want /", got)
	}
	operator.want(http.MethodGet, "/api/me", "", 200, `"email":"op@example.com","name":"Op","is_admin":true`)
	operator.want(http.MethodGet, "/api/setup", "", 200, `{"completed":true,`)
	operator.want(http.MethodPost, "/api/setup/verify", `{"token":"`+token+`"}`, 409, "setup_completed")
	operator.want(http.MethodPut, "/api/setup/idp", idpBody, 401, "setup_token_required")
	helper.want(http.MethodPut, "/api/setup/idp", idpBody, 409, "setup_completed") // its setup cookie is still valid

	// After setup, everyone may log in, as a normal user.
	idp.NextLogin(map[string]any{"sub": "dev", "email": "dev@example.com"})
	if got := stranger.login("acme"); got != "/" {
		t.Fatalf("second login ended at %q, want /", got)
	}
	stranger.want(http.MethodGet, "/api/me", "", 200, `"email":"dev@example.com","name":"","is_admin":false`)

	idp.NextLogin(map[string]any{"sub": "x", "email": "x@example.com", "email_verified": false})
	if got := newBrowser(t, app).login("acme"); got != "/?login_error=login_not_allowed" {
		t.Fatalf("unverified login ended at %q", got)
	}

	operator.want(http.MethodPost, "/api/auth/logout", "", 204, "")
	operator.want(http.MethodGet, "/api/me", "", 401, "not_authenticated")
	stranger.want(http.MethodGet, "/api/me", "", 200, "dev@example.com") // other sessions stay

	if !regexp.MustCompile(`"route":"GET /api/me","status":200,"duration_ms":\d+,"user_id":"[0-9a-f]{24}"`).Match(logs.Bytes()) {
		t.Fatal("no request log line with a user ID")
	}
	for name, value := range map[string]string{"setup token": token, "client secret": testidp.ClientSecret} {
		if strings.Contains(logs.String(), value) {
			t.Fatalf("the debug log holds the %s", name)
		}
	}
	if !strings.Contains(logs.String(), `"msg":"event","action":"login"`) {
		t.Fatal("no log line for a login")
	}

	want := []string{"setup_token_created", "idp_configured", "idp_configured", "setup_completed", "login", "login", "logout"}
	if got := auditActions(t, cfg); !slices.Equal(got, want) {
		t.Fatalf("audit actions = %v, want %v", got, want)
	}
}

func TestLoginErrors(t *testing.T) {
	app, _, _ := newTestServer(t)
	b := newBrowser(t, app)
	b.want(http.MethodGet, "/api/me", "", 401, "not_authenticated")
	if got := b.get("/api/auth/callback/acme?code=x&state=y"); got != "/?login_error=login_expired" {
		t.Fatalf("callback without a login cookie ended at %q", got)
	}
	// The setup cookie is checked even before an IdP exists.
	if got := b.login("acme"); got != "/?login_error=setup_in_progress" {
		t.Fatalf("login before setup ended at %q", got)
	}
}

func TestCrossOriginRequestsAreRefused(t *testing.T) {
	app, _, _ := newTestServer(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, app+"/api/auth/logout", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }() // nothing to read
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site POST status = %d, want 403", res.StatusCode)
	}
}

// Nobody can log in when the IdP refuses our client secret: an error.
func TestRefusedClientSecretIsAnError(t *testing.T) {
	var logs bytes.Buffer
	app, svc, _ := newTestServer(t, &logs)
	idp := testidp.New(t)
	token, err := svc.PrepareSetup(t.Context())
	if err != nil {
		t.Fatalf("PrepareSetup() error = %v", err)
	}
	b := newBrowser(t, app)
	b.want(http.MethodPost, "/api/setup/verify", `{"token":"`+token+`"}`, 204, "")
	b.want(http.MethodPut, "/api/setup/idp", strings.Replace(addIDPBody("acme", idp), testidp.ClientSecret, "wrong-secret", 1), 204, "")
	idp.NextLogin(map[string]any{"sub": "op", "email": "op@example.com"})
	if got := b.login("acme"); got != "/?login_error=login_failed" {
		t.Fatalf("login ended at %q", got)
	}
	if !strings.Contains(logs.String(), `"level":"ERROR","msg":"login failed"`) || strings.Contains(logs.String(), "wrong-secret") {
		t.Fatalf("log = %s", logs.String())
	}
}

// TestManyIDPs connects a second IdP next to the first one.
func TestManyIDPs(t *testing.T) {
	app, svc, cfg := newTestServer(t)
	acme, partner := testidp.New(t), testidp.New(t)
	token, err := svc.PrepareSetup(t.Context())
	if err != nil {
		t.Fatalf("PrepareSetup() error = %v", err)
	}
	admin, guest := newBrowser(t, app), newBrowser(t, app)
	admin.want(http.MethodPost, "/api/setup/verify", `{"token":"`+token+`"}`, 204, "")
	admin.want(http.MethodPut, "/api/setup/idp", addIDPBody("acme", acme), 204, "")
	login := func(b *browser, id string, idp *testidp.Server, want string) {
		t.Helper()
		idp.NextLogin(map[string]any{"sub": "same", "email": "same@example.com"})
		if got := b.login(id); got != want {
			t.Fatalf("login with %s ended at %q, want %q", id, got, want)
		}
	}
	login(admin, "acme", acme, "/")

	admin.want(http.MethodPost, "/api/idps", addIDPBody("partner", partner), 204, "")
	admin.want(http.MethodPost, "/api/idps", addIDPBody("partner", partner), 409, "idp_exists")
	admin.want(http.MethodPost, "/api/idps", addIDPBody("local", partner), 400, "invalid_request")
	admin.want(http.MethodPost, "/api/idps", addIDPBody("a/b", partner), 400, "invalid_request")
	admin.want(http.MethodGet, "/api/idps", "", 200, `"client_id":"test-client","enabled":true,"syncs":false},{"id":"partner"`)
	if _, _, body := admin.do(http.MethodGet, "/api/idps", ""); strings.Contains(body, "secret") {
		t.Fatalf("IdP list has a secret field: %s", body)
	}

	// The same subject and email at another IdP is another user, not the admin.
	login(guest, "partner", partner, "/")
	guest.want(http.MethodGet, "/api/me", "", 200, `"is_admin":false,"idp_id":"partner"`)
	update := `{"name":"Partner","client_id":"` + testidp.ClientID + `","client_secret":""}`
	guest.want(http.MethodGet, "/api/idps", "", 403, "forbidden")
	guest.want(http.MethodPost, "/api/idps", addIDPBody("evil", partner), 403, "forbidden")
	guest.want(http.MethodPut, "/api/idps/partner", update, 403, "forbidden")
	guest.want(http.MethodPut, "/api/idps/acme/enabled", `{"enabled":false}`, 403, "forbidden")
	newBrowser(t, app).want(http.MethodGet, "/api/idps", "", 401, "not_authenticated")

	// A login started with one IdP cannot be finished on the path of another.
	mixed := newBrowser(t, app)
	partner.NextLogin(map[string]any{"sub": "same", "email": "same@example.com"})
	back := partner.Approve(t, mixed.redirectOf("/api/auth/login/partner"))
	if got := mixed.get("/api/auth/callback/acme?" + back.RawQuery); got != "/?login_error=login_expired" {
		t.Fatalf("callback on another IdP's path ended at %q", got)
	}

	// A change is used at once; an empty secret keeps the old one.
	admin.want(http.MethodPut, "/api/idps/partner", strings.Replace(update, `"client_secret":""`, `"client_secret":"wrong"`, 1), 204, "")
	login(newBrowser(t, app), "partner", partner, "/?login_error=login_failed")
	admin.want(http.MethodPut, "/api/idps/partner", strings.Replace(update, `"client_secret":""`, `"client_secret":"`+testidp.ClientSecret+`"`, 1), 204, "")
	admin.want(http.MethodPut, "/api/idps/partner", update, 204, "")
	login(newBrowser(t, app), "partner", partner, "/")
	admin.want(http.MethodPut, "/api/idps/nope", update, 404, "idp_not_available")

	// Turning it off while a login is on its way stops that login.
	partner.OnToken = func() {
		admin.want(http.MethodPut, "/api/idps/partner/enabled", `{"enabled":false}`, 204, "")
	}
	login(newBrowser(t, app), "partner", partner, "/?login_error=idp_not_available")
	partner.OnToken = nil
	admin.want(http.MethodPut, "/api/idps/partner/enabled", `{"enabled":true}`, 204, "")
	login(guest, "partner", partner, "/")

	// Turning an IdP off ends its sessions and logins, but not the others.
	admin.want(http.MethodPut, "/api/idps/acme/enabled", `{"enabled":false}`, 409, "own_idp")
	admin.want(http.MethodPut, "/api/idps/partner/enabled", `{}`, 400, "invalid_request")
	admin.want(http.MethodPut, "/api/idps/partner/enabled", `{"enabled":false}`, 204, "")
	guest.want(http.MethodGet, "/api/me", "", 401, "not_authenticated")
	guest.want(http.MethodGet, "/api/setup", "", 200, `"idps":[{"id":"acme","name":"IdP acme"}]`)
	if got := guest.login("partner"); got != "/?login_error=idp_not_available" {
		t.Fatalf("login with a disabled IdP ended at %q", got)
	}
	admin.want(http.MethodGet, "/api/me", "", 200, `"is_admin":true,"idp_id":"acme"`)
	admin.want(http.MethodPut, "/api/idps/partner/enabled", `{"enabled":true}`, 204, "")
	guest.want(http.MethodGet, "/api/me", "", 401, "not_authenticated") // the old session stays dead
	login(guest, "partner", partner, "/")

	want := []string{"setup_token_created", "idp_configured", "setup_completed", "login", "idp_configured", "login",
		"idp_changed", "idp_changed", "idp_changed", "login", "idp_disabled", "idp_enabled", "login",
		"idp_disabled", "idp_enabled", "login"}
	if got := auditActions(t, cfg); !slices.Equal(got, want) {
		t.Fatalf("audit actions = %v, want %v", got, want)
	}
}

func addIDPBody(id string, idp *testidp.Server) string {
	return `{"id":"` + id + `","name":"IdP ` + id + `","kind":"oidc","issuer":"` + idp.URL +
		`","client_id":"` + testidp.ClientID + `","client_secret":"` + testidp.ClientSecret + `"}`
}

// newTestServer serves the real router on a local port, with the public URL
// set to that port, so the IdP redirects back to it.
// logs, when given, gets the debug log of the server.
func newTestServer(t *testing.T, logs ...io.Writer) (string, *service.Service, config.Config) {
	t.Helper()
	var router http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { router.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)

	cfg := testdb.Config(t)
	cfg.PublicURL = srv.URL
	box := testdb.Box(t, cfg)
	log := slog.New(slog.DiscardHandler)
	if len(logs) > 0 {
		log = slog.New(NewLogHandler(slog.NewJSONHandler(logs[0], &slog.HandlerOptions{Level: slog.LevelDebug})))
	}
	svc, err := service.New(t.Context(), cfg, box, log, nil)
	if err != nil {
		t.Fatalf("service.New() error = %v", err)
	}
	t.Cleanup(func() { _ = svc.Close(context.Background()) }) // t.Context() is done in cleanup
	router = NewRouter(svc, svc.Telemetry(), box, cfg, log, fstest.MapFS{"index.html": {Data: []byte("app")}})
	return srv.URL, svc, cfg
}

// auditActions reads the audit log straight from the database, oldest first.
func auditActions(t *testing.T, cfg config.Config) []string {
	t.Helper()
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.DatabaseURI))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background()) //nolint:errcheck // test cleanup
	cur, err := client.Database(cfg.DatabaseName).Collection(model.AuditEventCollection).Find(t.Context(), bson.D{},
		options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	var events []model.AuditEvent
	if err := cur.All(t.Context(), &events); err != nil {
		t.Fatal(err)
	}
	actions := make([]string, len(events))
	for i, e := range events {
		actions[i] = e.Action
	}
	return actions
}

type browser struct {
	t      *testing.T
	app    string
	client *http.Client
}

func newBrowser(t *testing.T, app string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, app: app, client: &http.Client{Jar: jar}}
}

// login opens the login link of an IdP and returns where the browser ends up in the
// web app (path and query), after the IdP round trip.
func (b *browser) login(idpID string) string { return b.get("/api/auth/login/" + idpID) }

func (b *browser) get(path string) string {
	b.t.Helper()
	status, at, body := b.do(http.MethodGet, path, "")
	if status != http.StatusOK || body != "app" {
		b.t.Fatalf("GET %s ended with status %d and body %q, want the web app", path, status, body)
	}
	return at
}

// redirectOf returns where path redirects to, without going there.
func (b *browser) redirectOf(path string) string {
	b.t.Helper()
	client := *b.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(b.t.Context(), http.MethodGet, b.app+path, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }() // nothing to read
	return res.Header.Get("Location")
}

// want sends a request and checks the status and that the body contains wantBody.
func (b *browser) want(method, path, body string, wantStatus int, wantBody string) {
	b.t.Helper()
	status, _, got := b.do(method, path, body)
	if status != wantStatus || !strings.Contains(got, wantBody) {
		b.t.Fatalf("%s %s = %d %s, want %d containing %s", method, path, status, got, wantStatus, wantBody)
	}
	if wantBody != "" && strings.HasPrefix(got, "{") && !json.Valid([]byte(got)) {
		b.t.Fatalf("%s %s body is not valid JSON: %s", method, path, got)
	}
}

// do sends a request, follows redirects, and returns the final status, the
// final path with query, and the body.
func (b *browser) do(method, path, body string) (int, string, string) {
	b.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(b.t.Context(), method, b.app+path, r)
	if err != nil {
		b.t.Fatal(err)
	}
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := b.client.Do(req) //nolint:gosec,nolintlint // our own test server; gosec reports this only in some runs
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = res.Body.Close() }() // fully read below
	data, err := io.ReadAll(res.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return res.StatusCode, res.Request.URL.RequestURI(), strings.TrimSpace(string(data))
}
