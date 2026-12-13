package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// ListGroups returns all groups.
func (h *Handler) ListGroups(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListGroups(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// GroupLabels returns readable names of groups whose ID is not readable.
func (h *Handler) GroupLabels(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GroupLabels(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SaveLocalGroup creates or changes a local group.
func (h *Handler) SaveLocalGroup(w http.ResponseWriter, r *http.Request) {
	var in service.SaveGroupInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveLocalGroup(r.Context(), currentUser(r), r.PathValue("name"), in))
}
