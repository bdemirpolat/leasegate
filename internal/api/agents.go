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

// ListQueries returns the queries that the agent sent for a request.
func (h *Handler) ListQueries(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListQueries(r.Context(), currentUser(r), r.PathValue("id"))
	h.reply(w, r, res, err)
}

// RunRequest runs the approved query of a person and returns its result.
func (h *Handler) RunRequest(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.RunRequest(r.Context(), currentUser(r), r.PathValue("id"))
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
