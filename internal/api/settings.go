package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// GetSystemSettings returns the version, the addresses and the debug mode.
func (h *Handler) GetSystemSettings(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetSystemSettings(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SaveTimeZone changes the zone the web app shows times in.
func (h *Handler) SaveTimeZone(w http.ResponseWriter, r *http.Request) {
	var in service.SaveTimeZoneInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveTimeZone(r.Context(), currentUser(r), in))
}

// SetDebug turns debug logging on for some hours, or off.
func (h *Handler) SetDebug(w http.ResponseWriter, r *http.Request) {
	var in service.SetDebugInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SetDebug(r.Context(), currentUser(r), in))
}
