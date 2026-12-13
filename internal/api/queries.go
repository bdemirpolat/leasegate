package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// ListQueries returns the queries that the agent sent for a request.
func (h *Handler) ListQueries(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListQueries(r.Context(), currentUser(r), r.PathValue("id"))
	h.reply(w, r, res, err)
}

// ApproveQuery runs a waiting write.
func (h *Handler) ApproveQuery(w http.ResponseWriter, r *http.Request) {
	var in service.CodeInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.ApproveQuery(r.Context(), currentUser(r), r.PathValue("id"), r.PathValue("query"), in))
}

// RejectQuery refuses a waiting write.
func (h *Handler) RejectQuery(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.RejectQuery(r.Context(), currentUser(r), r.PathValue("id"), r.PathValue("query")))
}
