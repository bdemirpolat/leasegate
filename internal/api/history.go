package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// HistoryRequests returns who asked for what and who approved, newest first.
func (h *Handler) HistoryRequests(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.HistoryRequests(r.Context(), currentUser(r), r.URL.Query().Get("before"))
	h.reply(w, r, res, err)
}

// HistoryQueries returns the queries leasegate ran, newest first.
func (h *Handler) HistoryQueries(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.HistoryQueries(r.Context(), currentUser(r), r.URL.Query().Get("before"))
	h.reply(w, r, res, err)
}

// SaveOwner hands the owner role to another admin.
func (h *Handler) SaveOwner(w http.ResponseWriter, r *http.Request) {
	var in service.SaveOwnerInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveOwner(r.Context(), currentUser(r), in))
}

// GetHistoryViewers returns who sees the history besides admins.
func (h *Handler) GetHistoryViewers(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetHistoryViewers(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SaveHistoryViewers changes who sees the history.
func (h *Handler) SaveHistoryViewers(w http.ResponseWriter, r *http.Request) {
	var in service.SaveHistoryViewersInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveHistoryViewers(r.Context(), currentUser(r), in))
}

// Activity returns who had access to what in the last 24 hours.
func (h *Handler) Activity(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Activity(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}
