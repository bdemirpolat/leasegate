//go:build integration

package api

import (
	"strings"
	"testing"
)

func TestSetupEndpoints(t *testing.T) {
	router, svc := newTestRouter(t)
	token, err := svc.PrepareSetup(t.Context())
	if err != nil {
		t.Fatalf("PrepareSetup() error = %v", err)
	}

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantBody   string
	}{
		{"status", "GET", "/api/setup", "", 200, `{"completed":false,"idps":[],"password_login":false,"redirect_base":"http://localhost:8080/api/auth/callback/"}`},
		{"right token", "POST", "/api/setup/verify", `{"token":"` + token + `"}`, 204, ""},
		{"wrong token", "POST", "/api/setup/verify", `{"token":"nope"}`, 403, `"code":"invalid_setup_token"`},
		{"no token", "POST", "/api/setup/verify", `{}`, 400, `"code":"invalid_request"`},
		{"not json", "POST", "/api/setup/verify", `token=x`, 400, `"code":"invalid_json"`},
		{"wrong method is not found", "GET", "/api/setup/verify", "", 404, `"code":"not_found"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := call(t, router, tt.method, tt.path, tt.body)
			if status != tt.wantStatus {
				t.Fatalf("%s %s = %d %s, want %d", tt.method, tt.path, status, body, tt.wantStatus)
			}
			if !strings.Contains(body, tt.wantBody) {
				t.Fatalf("body = %s, want it to contain %s", body, tt.wantBody)
			}
		})
	}
}
