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

// SetAdmin makes a user an admin or a normal user.
func (h *Handler) SetAdmin(w http.ResponseWriter, r *http.Request) {
	var in service.SetAdminInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SetAdmin(r.Context(), currentUser(r), r.PathValue("id"), *in.IsAdmin))
}

// ResetAuthenticator removes the authenticator app of a user.
func (h *Handler) ResetAuthenticator(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.ResetAuthenticator(r.Context(), currentUser(r), r.PathValue("id")))
}

// ListGroups returns all groups.
func (h *Handler) ListGroups(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListGroups(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// GroupLabels returns readable names of groups whose ID is not readable.
func (h *Handler) GroupLabels(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GroupLabels(r.Context())
	h.reply(w, r, res, err)
}

// SaveLocalGroup creates or changes a local group.
func (h *Handler) SaveLocalGroup(w http.ResponseWriter, r *http.Request) {
	var in service.SaveGroupInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveLocalGroup(r.Context(), currentUser(r), r.PathValue("name"), in))
}
