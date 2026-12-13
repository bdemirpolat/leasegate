package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// SetupStatus tells the web app whether to show the setup screen.
func (h *Handler) SetupStatus(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetSetupStatus(r.Context())
	h.reply(w, r, res, err)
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
	h.reply(w, r, nil, h.setSealed(w, setupCookie, "/api", true, setupCookieTTL))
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
	h.reply(w, r, nil, h.svc.SetupIDP(r.Context(), in))
}
