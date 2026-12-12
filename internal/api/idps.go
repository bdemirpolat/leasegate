package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// ListIDPs returns all identity providers, for admins.
func (h *Handler) ListIDPs(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListIDPs(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// AddIDP connects one more identity provider.
func (h *Handler) AddIDP(w http.ResponseWriter, r *http.Request) {
	var in service.AddIDPInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.AddIDP(r.Context(), currentUser(r), in))
}

// UpdateIDP changes the name or client of an identity provider.
func (h *Handler) UpdateIDP(w http.ResponseWriter, r *http.Request) {
	var in service.UpdateIDPInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.UpdateIDP(r.Context(), currentUser(r), r.PathValue("id"), in))
}

// SyncIDP reads the groups of an identity provider now.
func (h *Handler) SyncIDP(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.SyncIDP(r.Context(), currentUser(r), r.PathValue("id")))
}

// SetIDPEnabled turns logins with an identity provider on or off.
func (h *Handler) SetIDPEnabled(w http.ResponseWriter, r *http.Request) {
	var in service.SetIDPEnabledInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SetIDPEnabled(r.Context(), currentUser(r), r.PathValue("id"), *in.Enabled))
}
