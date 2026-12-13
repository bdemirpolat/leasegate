package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// GetMonitoring returns the monitoring and OpenTelemetry settings.
func (h *Handler) GetMonitoring(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetMonitoring(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SaveMonitoring turns the monitoring page and /metrics on or off.
func (h *Handler) SaveMonitoring(w http.ResponseWriter, r *http.Request) {
	var in service.SaveMonitoringInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	res, err := h.svc.SaveMonitoring(r.Context(), currentUser(r), in)
	h.reply(w, r, res, err)
}

// NewMonitorPassword replaces the password of the monitoring port.
func (h *Handler) NewMonitorPassword(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.NewMonitorPassword(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SaveOTel changes where OpenTelemetry data is sent.
func (h *Handler) SaveOTel(w http.ResponseWriter, r *http.Request) {
	var in service.SaveOTelInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveOTel(r.Context(), currentUser(r), in))
}

// TestOTel sends test data to the collector.
func (h *Handler) TestOTel(w http.ResponseWriter, r *http.Request) {
	var in service.SaveOTelInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.TestOTel(r.Context(), currentUser(r), in))
}
