// Package api is the HTTP layer: routes, middleware and handlers.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"time"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/service"
	"github.com/bdemirpolat/leasegate/internal/telemetry"
)

// Handler holds what the HTTP handlers need.
type Handler struct {
	svc            *service.Service
	tel            *telemetry.Telemetry
	box            *secret.Box // seals cookies
	secureCookies  bool
	trustedProxies []netip.Prefix
	log            *slog.Logger
	setupLimiter   *rateLimiter
	loginLimiter   *rateLimiter
	apiLimiter     *rateLimiter
	requestLimiter *rateLimiter
	checkLimiter   *rateLimiter
	queryLimiter   *rateLimiter
	accountLimiter *rateLimiter
}

// NewRouter returns the HTTP handler for the whole app. webApp is the built
// web app (the contents of web/dist).
func NewRouter(svc *service.Service, tel *telemetry.Telemetry, box *secret.Box, cfg config.Config, log *slog.Logger, webApp fs.FS) http.Handler {
	h := &Handler{
		svc:            svc,
		tel:            tel,
		box:            box,
		secureCookies:  cfg.SecureCookies(),
		trustedProxies: cfg.TrustedProxies,
		log:            log,
		setupLimiter:   newRateLimiter(10, time.Minute),
		loginLimiter:   newRateLimiter(60, time.Minute),
		apiLimiter:     newRateLimiter(300, time.Minute),
		requestLimiter: newRateLimiter(30, time.Hour),
		checkLimiter:   newRateLimiter(10, time.Minute),
		queryLimiter:   newRateLimiter(30, time.Minute),
		accountLimiter: newRateLimiter(10, time.Minute), // password tries of one account
	}
	serverKey := func(*http.Request) string { return "server" }
	ipKey := func(r *http.Request) string { return clientIP(r, h.trustedProxies) }
	userKeyFn := func(r *http.Request) string { return currentUser(r).ID.Hex() }

	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", h.Live)
	mux.HandleFunc("GET /readyz", h.Ready)

	mux.HandleFunc("GET /api/setup", h.SetupStatus)
	mux.HandleFunc("POST /api/setup/verify", h.limitBy(h.setupLimiter, serverKey, h.VerifySetupToken))
	mux.HandleFunc("PUT /api/setup/idp", h.SetupIDP)
	mux.HandleFunc("POST /api/repair", h.limitBy(h.setupLimiter, serverKey, h.RepairIDP))

	mux.HandleFunc("GET /api/auth/login/{id}", h.limitBy(h.loginLimiter, ipKey, h.Login))
	mux.HandleFunc("GET "+service.CallbackPath+"{id}", h.limitBy(h.loginLimiter, ipKey, h.Callback))
	mux.HandleFunc("POST /api/auth/logout", h.Logout)
	mux.HandleFunc("POST /api/auth/password", h.limitBy(h.loginLimiter, ipKey, h.PasswordLogin))
	mux.HandleFunc("POST /api/auth/invite", h.limitBy(h.loginLimiter, ipKey, h.OpenInvite))
	mux.HandleFunc("POST /api/auth/invite/accept", h.limitBy(h.loginLimiter, ipKey, h.AcceptInvite))
	// Everything below needs a login. The service checks who may do what.
	mux.HandleFunc("GET /api/me", h.requireUser(h.Me))
	mux.HandleFunc("PUT /api/me/password", h.requireUser(h.limitBy(h.checkLimiter, userKeyFn, h.ChangePassword)))
	mux.HandleFunc("GET /api/me/authenticator", h.requireUser(h.GetAuthenticator))
	mux.HandleFunc("POST /api/me/authenticator", h.requireUser(h.StartAuthenticator))
	mux.HandleFunc("POST /api/me/authenticator/confirm", h.requireUser(h.ConfirmAuthenticator))
	mux.HandleFunc("GET /api/me/agents", h.requireUser(h.ListAgents))
	mux.HandleFunc("POST /api/me/agents", h.requireUser(h.CreateAgent))
	mux.HandleFunc("DELETE /api/me/agents/{id}", h.requireUser(h.DeleteAgent))
	mux.HandleFunc("GET /api/notifications", h.requireUser(h.ListNotifications))
	mux.HandleFunc("POST /api/notifications/read", h.requireUser(h.ReadNotifications))
	mux.HandleFunc("POST /api/notifications/{id}/read", h.requireUser(h.ReadNotifications))

	mux.HandleFunc("GET /api/access", h.requireUser(h.ListAccess))
	mux.HandleFunc("GET /api/requests", h.requireUser(h.ListRequests))
	mux.HandleFunc("POST /api/requests", h.requireUser(h.limitBy(h.requestLimiter, userKeyFn, h.CreateRequest)))
	mux.HandleFunc("GET /api/requests/{id}", h.requireUser(h.GetRequest))
	mux.HandleFunc("POST /api/requests/{id}/approve", h.requireUser(h.ApproveRequest))
	mux.HandleFunc("POST /api/requests/{id}/reject", h.requireUser(h.RejectRequest))
	mux.HandleFunc("POST /api/requests/{id}/cancel", h.requireUser(h.CancelRequest))
	mux.HandleFunc("POST /api/requests/{id}/take", h.requireUser(h.TakeAccess))
	mux.HandleFunc("POST /api/requests/{id}/password", h.requireUser(h.NewPassword))
	mux.HandleFunc("POST /api/requests/{id}/revoke", h.requireUser(h.RevokeAccess))

	mux.HandleFunc("GET /api/requests/{id}/queries", h.requireUser(h.ListQueries))
	mux.HandleFunc("GET /api/requests/{id}/result", h.requireUser(h.GetResult))
	mux.HandleFunc("POST /api/requests/{id}/queries/{query}/approve", h.requireUser(h.ApproveQuery))
	mux.HandleFunc("POST /api/requests/{id}/queries/{query}/reject", h.requireUser(h.RejectQuery))

	// Agents, with a key instead of a session.
	mux.HandleFunc("/mcp", h.MCP)

	mux.HandleFunc("GET /api/idps", h.requireUser(h.ListIDPs))
	mux.HandleFunc("POST /api/idps", h.requireUser(h.AddIDP))
	mux.HandleFunc("PUT /api/idps/{id}", h.requireUser(h.UpdateIDP))
	mux.HandleFunc("PUT /api/idps/{id}/enabled", h.requireUser(h.SetIDPEnabled))
	mux.HandleFunc("GET /api/clusters", h.requireUser(h.ListClusters))
	mux.HandleFunc("POST /api/clusters", h.requireUser(h.limitBy(h.checkLimiter, userKeyFn, h.AddCluster)))
	mux.HandleFunc("PUT /api/clusters/{id}", h.requireUser(h.limitBy(h.checkLimiter, userKeyFn, h.UpdateCluster)))
	mux.HandleFunc("PUT /api/clusters/{id}/agent-guards", h.requireUser(h.SaveAgentGuards))
	mux.HandleFunc("PUT /api/clusters/{id}/private-fields", h.requireUser(h.SavePrivateFields))
	mux.HandleFunc("GET /api/policies", h.requireUser(h.ListPolicies))
	mux.HandleFunc("POST /api/policies", h.requireUser(h.AddPolicy))
	mux.HandleFunc("PUT /api/policies/{id}", h.requireUser(h.UpdatePolicy))
	mux.HandleFunc("DELETE /api/policies/{id}", h.requireUser(h.DeletePolicy))
	mux.HandleFunc("POST /api/idps/{id}/sync", h.requireUser(h.SyncIDP))
	mux.HandleFunc("GET /api/groups", h.requireUser(h.ListGroups))
	mux.HandleFunc("GET /api/group-labels", h.requireUser(h.GroupLabels))
	mux.HandleFunc("PUT /api/groups/local/{name}", h.requireUser(h.SaveLocalGroup))
	mux.HandleFunc("GET /api/users", h.requireUser(h.ListUsers))
	mux.HandleFunc("POST /api/users", h.requireUser(h.InviteUser))
	mux.HandleFunc("POST /api/users/{id}/invite", h.requireUser(h.ResetLogin))
	mux.HandleFunc("PUT /api/users/{id}/enabled", h.requireUser(h.SetUserEnabled))
	mux.HandleFunc("PUT /api/users/{id}/admin", h.requireUser(h.SetAdmin))
	mux.HandleFunc("DELETE /api/users/{id}/authenticator", h.requireUser(h.ResetAuthenticator))
	mux.HandleFunc("GET /api/audit", h.requireUser(h.ListAudit))
	mux.HandleFunc("GET /api/history/requests", h.requireUser(h.HistoryRequests))
	mux.HandleFunc("GET /api/history/activity", h.requireUser(h.Activity))
	mux.HandleFunc("GET /api/history/queries", h.requireUser(h.HistoryQueries))
	mux.HandleFunc("PUT /api/settings/owner", h.requireUser(h.SaveOwner))
	mux.HandleFunc("GET /api/settings/history", h.requireUser(h.GetHistoryViewers))
	mux.HandleFunc("PUT /api/settings/history", h.requireUser(h.SaveHistoryViewers))
	mux.HandleFunc("GET /api/settings/system", h.requireUser(h.GetSystemSettings))
	mux.HandleFunc("PUT /api/settings/time-zone", h.requireUser(h.SaveTimeZone))
	mux.HandleFunc("PUT /api/settings/debug", h.requireUser(h.SetDebug))
	mux.HandleFunc("GET /api/settings/results", h.requireUser(h.GetResultSettings))
	mux.HandleFunc("PUT /api/settings/results", h.requireUser(h.SaveResultSettings))
	mux.HandleFunc("GET /api/settings/monitoring", h.requireUser(h.GetMonitoring))
	mux.HandleFunc("PUT /api/settings/monitoring", h.requireUser(h.SaveMonitoring))
	mux.HandleFunc("POST /api/settings/monitoring/password", h.requireUser(h.NewMonitorPassword))
	mux.HandleFunc("PUT /api/settings/otel", h.requireUser(h.SaveOTel))
	mux.HandleFunc("POST /api/settings/otel/test", h.requireUser(h.limitBy(h.checkLimiter, userKeyFn, h.TestOTel)))
	mux.HandleFunc("GET /api/settings/email", h.requireUser(h.GetEmail))
	mux.HandleFunc("PUT /api/settings/email", h.requireUser(h.SaveEmail))
	mux.HandleFunc("DELETE /api/settings/email", h.requireUser(h.DeleteEmail))
	mux.HandleFunc("POST /api/settings/email/test", h.requireUser(h.limitBy(h.checkLimiter, userKeyFn, h.TestEmail)))

	// Any other /api/ path, or a known path with the wrong method, is a JSON 404.
	// (Go's mux answers 405 only when no pattern matches the path.)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { h.writeError(w, r, errNotFound) })

	mux.Handle("/", serveWebApp(webApp))

	// CSRF: browsers mark cross-site requests; non-GET ones are refused.
	var handler http.Handler = mux
	handler = h.requireJSON(handler)
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.writeError(w, r, errCrossOrigin) }))
	handler = csrf.Handler(handler)
	handler = h.checkHost(cfg.PublicURL, handler)
	handler = h.securityHeaders(handler)
	handler = h.logRequests(handler)
	return handler
}

// Live answers 200 while the process runs. It checks nothing else: a restart
// does not help when the database is down.
func (h *Handler) Live(http.ResponseWriter, *http.Request) {}

// Ready answers 200 when the server can work: the metadata database answers.
// On shutdown the listener closes first, so it fails then too.
func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.svc.Ping(ctx); err != nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	}
}

func isHealthCheck(path string) bool { return path == "/livez" || path == "/readyz" }

// serveWebApp serves files of the web app. Any other path gets index.html, so
// the web app's router can handle it.
func serveWebApp(webApp fs.FS) http.Handler {
	files := http.FileServerFS(webApp)
	indexHTML, indexErr := fs.ReadFile(webApp, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "index.html" {
			if info, err := fs.Stat(webApp, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		if indexErr != nil {
			http.Error(w, "The web app is not built. Run `npm run build` in web/.", http.StatusNotFound)
			return
		}
		nonce := rand.Text()
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy(nonce))
		body := bytes.ReplaceAll(indexHTML, []byte(cspNoncePlaceholder), []byte(nonce))
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(body))
	})
}
