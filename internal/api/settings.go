package api

import (
	"net/http"

	"github.com/bdemirpolat/leasegate/internal/service"
)

// GetEmail returns the mail settings.
func (h *Handler) GetEmail(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetEmail(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SaveEmail changes the mail settings.
func (h *Handler) SaveEmail(w http.ResponseWriter, r *http.Request) {
	var in service.SaveEmailInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SaveEmail(r.Context(), currentUser(r), in))
}

// DeleteEmail turns email off.
func (h *Handler) DeleteEmail(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.DeleteEmail(r.Context(), currentUser(r)))
}

// TestEmail sends a test email to the admin.
func (h *Handler) TestEmail(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.TestEmail(r.Context(), currentUser(r)))
}

// GetSystemSettings returns the version, the addresses and the debug mode.
func (h *Handler) GetSystemSettings(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetSystemSettings(r.Context(), currentUser(r))
	h.reply(w, r, res, err)
}

// SetDebug turns debug logging on for some hours, or off.
func (h *Handler) SetDebug(w http.ResponseWriter, r *http.Request) {
	var in service.SetDebugInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.SetDebug(r.Context(), currentUser(r), in))
}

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
