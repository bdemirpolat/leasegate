package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// GetResult returns the result of a query request to who asked.
func (h *Handler) GetResult(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetResult(r.Context(), currentUser(r), r.PathValue("id"))
	h.reply(w, r, res, err)
}

// GetResultSettings returns how long query results are kept.
func (h *Handler) GetResultSettings(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetResultSettings(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SaveResultSettings changes how long query results are kept.
func (h *Handler) SaveResultSettings(w http.ResponseWriter, r *http.Request) {
	var in service.SaveResultSettingsInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveResultSettings(r.Context(), currentUser(r), in))
}
