package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// PasswordLogin logs in with email, password and code. The first login of the
// first admin gets a token to set a new password instead of a session.
func (h *Handler) PasswordLogin(w http.ResponseWriter, r *http.Request) {
	var in service.PasswordLoginInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	if ok, wait := h.accountLimiter.allow(strings.ToLower(in.Email)); !ok {
		h.writeRateLimited(w, r, wait)
		return
	}
	res, err := h.svc.LoginWithPassword(r.Context(), in)
	if err == nil && res.Enroll == "" {
		h.setCookie(w, sessionCookie, "/", res.Session.Token, time.Until(res.Session.ExpiresAt))
	}
	h.reply(w, r, res, err)
}

// OpenInvite shows an invited person the key for their authenticator app.
func (h *Handler) OpenInvite(w http.ResponseWriter, r *http.Request) {
	var in service.InviteInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.OpenInvite(r.Context(), in)
	h.reply(w, r, res, err)
}

// AcceptInvite sets the password of an invited person and logs them in.
func (h *Handler) AcceptInvite(w http.ResponseWriter, r *http.Request) {
	var in service.AcceptInviteInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	session, err := h.svc.AcceptInvite(r.Context(), in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.setCookie(w, sessionCookie, "/", session.Token, time.Until(session.ExpiresAt))
	w.WriteHeader(http.StatusNoContent)
}

// ChangePassword changes the own password and ends the other sessions.
func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var in service.ChangePasswordInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		h.writeError(w, r, service.ErrNotAuthenticated)
		return
	}
	h.reply(w, r, nil, h.svc.ChangePassword(r.Context(), currentUser(r), c.Value, in))
}

// InviteUser adds a person with a password account.
func (h *Handler) InviteUser(w http.ResponseWriter, r *http.Request) {
	var in service.InviteUserInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.InviteUser(r.Context(), currentUser(r), in)
	h.reply(w, r, res, err)
}

// ResetLogin makes a new login link for a person.
func (h *Handler) ResetLogin(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ResetLogin(r.Context(), currentUser(r), r.PathValue("id"))
	h.reply(w, r, res, err)
}

// SetUserEnabled turns a password account on or off.
func (h *Handler) SetUserEnabled(w http.ResponseWriter, r *http.Request) {
	var in service.SetUserEnabledInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SetUserEnabled(r.Context(), currentUser(r), r.PathValue("id"), *in.Enabled))
}
