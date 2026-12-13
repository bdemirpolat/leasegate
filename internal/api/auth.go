package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/service"
)

// loginState is kept in the sealed login cookie between Login and Callback.
type loginState struct {
	IDPID    string `json:"i"`
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Setup    bool   `json:"setup"`
	Next     string `json:"next"` // where to go after the login
}

type userKey struct{}

// requireUser lets a request through only with a valid session, and puts the
// user in the request context for currentUser.
func (h *Handler) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			h.writeError(w, r, service.ErrNotAuthenticated)
			return
		}
		user, err := h.svc.UserBySession(r.Context(), c.Value)
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		if ok, wait := h.apiLimiter.allow(user.ID.Hex()); !ok {
			h.writeRateLimited(w, r, wait)
			return
		}
		setLogUser(r.Context(), user.ID.Hex())
		next(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	}
}

// currentUser returns the user that requireUser put in the context.
func currentUser(r *http.Request) model.User {
	user, _ := r.Context().Value(userKey{}).(model.User) // always set behind requireUser
	return user
}

// Login sends the browser to the IdP in the path. It is a page navigation, not an API
// call, so errors go back to the web app as ?login_error=<code>.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	setup := h.hasSetupCookie(r)
	login, err := h.svc.StartLogin(r.Context(), r.PathValue("id"), setup)
	if err != nil {
		h.loginFailed(w, r, err)
		return
	}
	state := loginState{IDPID: r.PathValue("id"), State: login.State, Nonce: login.Nonce, Verifier: login.Verifier, Setup: setup, Next: r.URL.Query().Get("next")}
	if err := h.setSealed(w, loginCookie, "/api/auth", state, loginCookieTTL); err != nil {
		h.loginFailed(w, r, err)
		return
	}
	http.Redirect(w, r, login.URL, http.StatusFound)
}

// Callback is where the IdP sends the browser back. Each IdP has its own
// path, so one IdP cannot finish a login that was started with another.
func (h *Handler) Callback(w http.ResponseWriter, r *http.Request) {
	var state loginState
	err := h.readSealed(r, loginCookie, &state)
	h.clearCookie(w, loginCookie, "/api/auth") // one use only
	q := r.URL.Query()
	switch {
	case err != nil || state.State == "" || q.Get("state") != state.State || r.PathValue("id") != state.IDPID:
		h.loginFailed(w, r, errLoginExpired)
		return
	case q.Get("error") != "": // the user cancelled, or the IdP refused
		h.log.WarnContext(r.Context(), "IdP returned an error", "error", q.Get("error"), "description", q.Get("error_description"))
		h.loginFailed(w, r, errLoginRefused)
		return
	}

	session, err := h.svc.FinishLogin(r.Context(), service.FinishLoginInput{
		IDPID: state.IDPID,
		Code:  q.Get("code"), Verifier: state.Verifier, Nonce: state.Nonce, SetupLogin: state.Setup,
	})
	if err != nil {
		h.loginFailed(w, r, err)
		return
	}
	h.setCookie(w, sessionCookie, "/", session.Token, time.Until(session.ExpiresAt))
	if state.Setup {
		h.clearCookie(w, setupCookie, "/api")
	}
	http.Redirect(w, r, localPath(state.Next), http.StatusFound)
}

// localPath returns next if it is a page of this app, else "/". A link must
// never send someone to another site after the login. Browsers read "\\" as "/".
func localPath(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		return "/"
	}
	return next
}

// Logout ends the session.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := h.svc.Logout(r.Context(), c.Value); err != nil {
			h.writeError(w, r, err)
			return
		}
	}
	h.clearCookie(w, sessionCookie, "/")
	h.reply(w, r, nil, nil)
}

// Me returns the logged-in user.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Profile(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// loginFailed sends the browser back to the web app with an error code.
// Unexpected errors are logged and shown as a generic login_failed.
func (h *Handler) loginFailed(w http.ResponseWriter, r *http.Request, err error) {
	code := "login_failed"
	var svcErr *service.Error
	if errors.As(err, &svcErr) {
		code = svcErr.Code
		h.log.DebugContext(r.Context(), "login refused", "code", code)
	} else {
		h.log.ErrorContext(r.Context(), "login failed", "error", err)
	}
	http.Redirect(w, r, "/?login_error="+url.QueryEscape(code), http.StatusFound)
}
