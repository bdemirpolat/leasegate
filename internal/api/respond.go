package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/bdemirpolat/leasegate/internal/service"
)

const maxBodyBytes = 1 << 20

// validate checks `validate` struct tags. It is safe for concurrent use and
// never changes after start.
var validate = func() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(f reflect.StructField) string { // report JSON names
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		return name
	})
	return v
}()

// errorBody is the JSON body of every error response.
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

var (
	errNotFound          = &service.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Not found."}
	errBadIdempotencyKey = &service.Error{Status: http.StatusBadRequest, Code: "bad_idempotency_key",
		Message: "Idempotency-Key must be at most 128 characters."}
	errCrossOrigin = &service.Error{Status: http.StatusForbidden, Code: "cross_origin",
		Message: "Requests from other websites are refused."}
	// errSetupTokenRequired: the setup cookie is missing or expired.
	errSetupTokenRequired = &service.Error{Status: http.StatusUnauthorized, Code: "setup_token_required",
		Message: "Enter the setup token first. It is valid for 30 minutes in this browser."}
	// Login errors only travel as ?login_error=<code>; their messages are in web/src/api/errors.ts.
	errLoginExpired = &service.Error{Status: http.StatusBadRequest, Code: "login_expired"}
	errLoginRefused = &service.Error{Status: http.StatusBadRequest, Code: "login_refused"}
)

// decode reads a JSON body into v and validates it. It is the only way
// handlers read a body.
func decode(r *http.Request, v any) error {
	return decodeFrom(http.MaxBytesReader(nil, r.Body, maxBodyBytes), v)
}

// decodeFrom is decode for JSON that is not the whole body.
func decodeFrom(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &service.Error{Status: http.StatusBadRequest, Code: "invalid_json",
			Message: "The request body is not valid JSON for this endpoint: " + jsonProblem(err)}
	}
	if dec.More() {
		return &service.Error{Status: http.StatusBadRequest, Code: "invalid_json",
			Message: "The request body must be one JSON object."}
	}
	if err := validate.Struct(v); err != nil {
		var fields validator.ValidationErrors
		if !errors.As(err, &fields) {
			return fmt.Errorf("validate request: %w", err)
		}
		problems := make([]string, len(fields))
		for i, f := range fields {
			problems[i] = f.Field() + ": " + f.Tag()
		}
		return &service.Error{Status: http.StatusBadRequest, Code: "invalid_request",
			Message: "Invalid fields: " + strings.Join(problems, ", ") + "."}
	}
	return nil
}

// jsonProblem describes a JSON decode error without echoing the body.
func jsonProblem(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &syntax):
		return "syntax error."
	case errors.As(err, &typ):
		return "wrong type for field " + typ.Field + "."
	case errors.As(err, &tooBig):
		return "body is too large."
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		return strings.TrimPrefix(err.Error(), "json: ") + "."
	default:
		return "empty or cut off."
	}
}

// writeJSON writes a success response. It is the only way to write one.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the status is sent; nothing to do if the client left
}

// reply ends a handler: the error if there is one, else v as JSON, or an
// empty 204 when v is nil.
func (h *Handler) reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	switch {
	case err != nil:
		h.writeError(w, r, err)
	case v == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, v)
	}
}

// writeError is the only way an error reaches the client. Service errors are
// sent as they are; anything else is logged and becomes a generic 500, so
// database or driver details never leak.
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var svcErr *service.Error
	if errors.As(err, &svcErr) {
		// 5xx service errors are logged where they happen, with their cause.
		if svcErr.Status < http.StatusInternalServerError {
			level := slog.LevelDebug // the caller's mistake
			switch svcErr.Code {
			case "forbidden", "wrong_host", errCrossOrigin.Code: // an attack or a setup problem
				level = slog.LevelWarn
			}
			h.log.Log(r.Context(), level, "request refused", "code", svcErr.Code, "status", svcErr.Status, "route", r.Pattern)
		}
		writeJSON(w, svcErr.Status, errorBody{Code: svcErr.Code, Message: svcErr.Message})
		return
	}
	level := slog.LevelError
	if errors.Is(err, context.Canceled) && r.Context().Err() != nil { // the client went away
		level = slog.LevelDebug
	}
	h.log.Log(r.Context(), level, "request failed", "method", r.Method, "route", r.Pattern, "error", err)
	writeJSON(w, http.StatusInternalServerError, errorBody{Code: "internal_error", Message: "Something went wrong. Try again later."})
}
