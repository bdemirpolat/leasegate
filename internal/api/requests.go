package api

import (
	"net/http"
	"strings"

	"github.com/bdemirpolat/leasegate/internal/service"
)

const maxIdempotencyKeyLen = 128

// ListRequests returns the list named by ?view=.
func (h *Handler) ListRequests(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListRequests(r.Context(), currentUser(r), r.URL.Query().Get("view"))
	h.reply(w, r, res, err)
}

// GetRequest returns one request.
func (h *Handler) GetRequest(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetRequest(r.Context(), currentUser(r), r.PathValue("id"))
	h.reply(w, r, res, err)
}

// CreateRequest asks for access.
func (h *Handler) CreateRequest(w http.ResponseWriter, r *http.Request) {
	var in service.CreateRequestInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	in.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(in.IdempotencyKey) > maxIdempotencyKeyLen {
		h.writeError(w, r, errBadIdempotencyKey)
		return
	}
	res, err := h.svc.CreateRequest(r.Context(), currentUser(r), in)
	h.reply(w, r, res, err)
}

// ApproveRequest approves the current step.
func (h *Handler) ApproveRequest(w http.ResponseWriter, r *http.Request) {
	var in service.CodeInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.ApproveRequest(r.Context(), currentUser(r), r.PathValue("id"), in))
}

// RejectRequest rejects a request.
func (h *Handler) RejectRequest(w http.ResponseWriter, r *http.Request) {
	var in service.RejectInput
	if err := decode(r, &in); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.reply(w, r, nil, h.svc.RejectRequest(r.Context(), currentUser(r), r.PathValue("id"), in))
}

// CancelRequest takes back a request.
func (h *Handler) CancelRequest(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.CancelRequest(r.Context(), currentUser(r), r.PathValue("id")))
}

// TakeAccess creates the temporary user and returns its password, once.
func (h *Handler) TakeAccess(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.TakeAccess(r.Context(), currentUser(r), r.PathValue("id"))
	h.reply(w, r, res, err)
}

// NewPassword replaces the active temporary user of a request and returns the
// new password, once.
func (h *Handler) NewPassword(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.NewPassword(r.Context(), currentUser(r), r.PathValue("id"))
	h.reply(w, r, res, err)
}

// RevokeAccess removes the temporary user now.
func (h *Handler) RevokeAccess(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, nil, h.svc.RevokeAccess(r.Context(), currentUser(r), r.PathValue("id")))
}
