package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// GetAuthenticator says if the user has a connected authenticator app.
func (h *Handler) GetAuthenticator(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetAuthenticator(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// StartAuthenticator returns a new authenticator key, once.
func (h *Handler) StartAuthenticator(w http.ResponseWriter, r *http.Request) {
	var in service.CodeInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.StartAuthenticator(r.Context(), currentUser(r), in)
	h.reply(w, r, res, err)
}

// ConfirmAuthenticator connects the app with its first code.
func (h *Handler) ConfirmAuthenticator(w http.ResponseWriter, r *http.Request) {
	var in service.CodeInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.ConfirmAuthenticator(r.Context(), currentUser(r), in))
}
