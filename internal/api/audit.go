package api

import (
	"net/http"
)

// ListAudit returns audit events, newest first.
func (h *Handler) ListAudit(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListAudit(r.Context(), currentUser(r), r.URL.Query().Get("before"))
	h.reply(w, r, res, err)
}
