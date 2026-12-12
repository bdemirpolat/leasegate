package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// SetupStatus tells the web app whether to show the setup screen.
func (h *Handler) SetupStatus(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetSetupStatus(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// VerifySetupToken checks the one-time setup token from the server log.
func (h *Handler) VerifySetupToken(w http.ResponseWriter, r *http.Request) {
	var in service.VerifySetupTokenInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.svc.VerifySetupToken(r.Context(), in); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.setSealed(w, setupCookie, "/api", true, setupCookieTTL); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RepairIDP changes the client of an IdP with a repair token. It needs no login.
func (h *Handler) RepairIDP(w http.ResponseWriter, r *http.Request) {
	var in service.RepairIDPInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.RepairIDP(r.Context(), in))
}

// SetupIDP connects the first identity provider. It needs the setup cookie from
// VerifySetupToken.
func (h *Handler) SetupIDP(w http.ResponseWriter, r *http.Request) {
	if !h.hasSetupCookie(r) {
		h.writeError(w, r, errSetupTokenRequired)
		return
	}
	var in service.AddIDPInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.svc.SetupIDP(r.Context(), in); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
