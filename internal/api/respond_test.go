package api

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/service"
)

func TestDecode(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantCode string // "" means no error
		wantMsg  string
	}{
		{"valid", `{"token":"abc"}`, "", ""},
		{"missing field", `{}`, "invalid_request", "token: required"},
		{"too long", `{"token":"` + strings.Repeat("a", 101) + `"}`, "invalid_request", "token: max"},
		{"unknown field", `{"token":"abc","admin":true}`, "invalid_json", `unknown field "admin"`},
		{"wrong type", `{"token":5}`, "invalid_json", "wrong type for field token"},
		{"syntax error", `{"token":`, "invalid_json", "empty or cut off"},
		{"bad syntax", `{"token" "x"}`, "invalid_json", "syntax error"},
		{"two objects", `{"token":"a"} {"token":"b"}`, "invalid_json", "one JSON object"},
		{"empty", ``, "invalid_json", "empty or cut off"},
		{"too large", `{"token":"` + strings.Repeat("a", maxBodyBytes) + `"}`, "invalid_json", "too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tt.body))
			var in service.VerifySetupTokenInput
			err := decode(r, &in)
			if tt.wantCode == "" {
				if err != nil {
					t.Fatalf("decode() error = %v, want nil", err)
				}
				return
			}
			var svcErr *service.Error
			if !errors.As(err, &svcErr) || svcErr.Code != tt.wantCode || svcErr.Status != http.StatusBadRequest {
				t.Fatalf("decode() error = %#v, want 400 %s", err, tt.wantCode)
			}
			if !strings.Contains(svcErr.Message, tt.wantMsg) {
				t.Fatalf("message = %q, want it to contain %q", svcErr.Message, tt.wantMsg)
			}
		})
	}
}

func TestWriteError(t *testing.T) {
	h := &Handler{log: slog.New(slog.DiscardHandler)}
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{"service error", &service.Error{Status: 409, Code: "x_conflict", Message: "Conflict."}, 409,
			`{"code":"x_conflict","message":"Conflict."}`},
		{"wrapped service error", errors.Join(errors.New("ctx"), errNotFound), 404, `"code":"not_found"`},
		{"unexpected error is hidden", errors.New("connection to db-7.internal refused"), 500,
			`{"code":"internal_error","message":"Something went wrong. Try again later."}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.writeError(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), tt.err)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", got)
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Fatalf("body = %s, want it to contain %s", rec.Body.String(), tt.wantBody)
			}
			if strings.Contains(rec.Body.String(), "db-7") {
				t.Fatalf("body leaks internal details: %s", rec.Body.String())
			}
		})
	}
}
