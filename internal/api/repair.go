package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// RepairIDP changes the client of an IdP with a repair token. It needs no login.
func (h *Handler) RepairIDP(w http.ResponseWriter, r *http.Request) {
	var in service.RepairIDPInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.RepairIDP(r.Context(), in))
}
