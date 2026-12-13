package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// ListClusters returns the clusters the user manages.
func (h *Handler) ListClusters(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListClusters(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// AddCluster checks and saves a new cluster.
func (h *Handler) AddCluster(w http.ResponseWriter, r *http.Request) {
	var in service.AddClusterInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.AddCluster(r.Context(), currentUser(r), in)
	h.reply(w, r, res, err)
}

// UpdateCluster checks and changes a cluster.
func (h *Handler) UpdateCluster(w http.ResponseWriter, r *http.Request) {
	var in service.SaveClusterInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.UpdateCluster(r.Context(), currentUser(r), r.PathValue("id"), in)
	h.reply(w, r, res, err)
}

// SaveAgentGuards changes what agents may approve on a cluster.
func (h *Handler) SaveAgentGuards(w http.ResponseWriter, r *http.Request) {
	var in service.SaveAgentGuardsInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveAgentGuards(r.Context(), currentUser(r), r.PathValue("id"), in))
}

// SavePrivateFields replaces the fields of a cluster that agents never read.
func (h *Handler) SavePrivateFields(w http.ResponseWriter, r *http.Request) {
	var in service.SavePrivateFieldsInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SavePrivateFields(r.Context(), currentUser(r), r.PathValue("id"), in))
}
