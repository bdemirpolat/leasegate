package api

import (
	"net/http"
)

// ListNotifications returns the newest notifications.
func (h *Handler) ListNotifications(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListNotifications(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// ReadNotifications marks the notification in the path as read, or all.
func (h *Handler) ReadNotifications(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.ReadNotifications(r.Context(), currentUser(r), r.PathValue("id")))
}
