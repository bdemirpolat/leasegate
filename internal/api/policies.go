package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// ListPolicies returns the policies the user manages.
func (h *Handler) ListPolicies(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListPolicies(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// ListAccess returns the policies the user can ask with.
func (h *Handler) ListAccess(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListAccess(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// AddPolicy creates a policy.
func (h *Handler) AddPolicy(w http.ResponseWriter, r *http.Request) {
	var in service.SavePolicyInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SavePolicy(r.Context(), currentUser(r), "", in))
}

// UpdatePolicy changes a policy.
func (h *Handler) UpdatePolicy(w http.ResponseWriter, r *http.Request) {
	var in service.SavePolicyInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SavePolicy(r.Context(), currentUser(r), r.PathValue("id"), in))
}

// DeletePolicy deletes a policy and ends the access it gave.
func (h *Handler) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.DeletePolicy(r.Context(), currentUser(r), r.PathValue("id")))
}
