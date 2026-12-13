package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// ListAgents returns the user's agents.
func (h *Handler) ListAgents(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListAgents(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// CreateAgent returns the new agent key, once.
func (h *Handler) CreateAgent(w http.ResponseWriter, r *http.Request) {
	var in service.CreateAgentInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.CreateAgent(r.Context(), currentUser(r), in)
	h.reply(w, r, res, err)
}

// DeleteAgent removes an agent key and its access.
func (h *Handler) DeleteAgent(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.DeleteAgent(r.Context(), currentUser(r), r.PathValue("id")))
}
