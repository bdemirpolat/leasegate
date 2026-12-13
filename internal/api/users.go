package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// ListUsers returns everyone who has logged in, for admins.
func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListUsers(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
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
	h.reply(w, r, nil, h.svc.SetUserEnabled(r.Context(), currentUser(r), r.PathValue("id"), in))
}

// SetAdmin makes a user an admin or a normal user.
func (h *Handler) SetAdmin(w http.ResponseWriter, r *http.Request) {
	var in service.SetAdminInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SetAdmin(r.Context(), currentUser(r), r.PathValue("id"), in))
}

// ResetAuthenticator removes the authenticator app of a user.
func (h *Handler) ResetAuthenticator(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.ResetAuthenticator(r.Context(), currentUser(r), r.PathValue("id")))
}
