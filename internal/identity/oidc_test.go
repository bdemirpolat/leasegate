package identity

import (
	"errors"
	"reflect"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/testidp"
)

func TestLogin(t *testing.T) {
	tests := []struct {
		name    string
		kind    Kind
		domain  string
		claims  map[string]any
		want    User
		wantErr error // nil: success; ErrNotAllowed: account rejected
	}{
		{
			name:   "oidc",
			kind:   KindOIDC,
			claims: map[string]any{"sub": "u1", "email": "Ada@Example.com", "email_verified": true, "name": "Ada", "groups": []string{"dba"}},
			want:   User{Subject: "u1", Email: "ada@example.com", Name: "Ada", Groups: []string{"dba"}},
		},
		{
			name:   "entra uses oid and preferred_username",
			kind:   KindEntra,
			claims: map[string]any{"sub": "per-app", "oid": "u2", "preferred_username": "bob@corp.com", "name": "Bob"},
			want:   User{Subject: "u2", Email: "bob@corp.com", Name: "Bob"},
		},
		{
			name:   "google in the domain",
			kind:   KindGoogle,
			domain: "corp.com",
			claims: map[string]any{"sub": "u3", "email": "cy@corp.com", "email_verified": true, "hd": "corp.com"},
			want:   User{Subject: "u3", Email: "cy@corp.com"},
		},
		{
			name:    "google outside the domain",
			kind:    KindGoogle,
			domain:  "corp.com",
			claims:  map[string]any{"sub": "u4", "email": "x@gmail.com", "email_verified": true},
			wantErr: ErrNotAllowed,
		},
		{
			name:    "unverified email",
			kind:    KindOIDC,
			claims:  map[string]any{"sub": "u5", "email": "e@example.com", "email_verified": false},
			wantErr: ErrNotAllowed,
		},
		{
			name:    "no email",
			kind:    KindOIDC,
			claims:  map[string]any{"sub": "u6"},
			wantErr: ErrNotAllowed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idp := testidp.New(t)
			p := newProvider(t, idp, tt.kind, tt.domain)
			idp.NextLogin(tt.claims)
			login := p.Start()
			back := idp.Approve(t, login.URL)
			if back.Query().Get("state") != login.State {
				t.Fatalf("state = %q, want %q", back.Query().Get("state"), login.State)
			}

			got, err := p.Finish(t.Context(), back.Query().Get("code"), login.Verifier, login.Nonce)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Finish() error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Finish() = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestLoginRejectsTampering(t *testing.T) {
	idp := testidp.New(t)
	p := newProvider(t, idp, KindOIDC, "")
	claims := map[string]any{"sub": "u1", "email": "a@example.com"}

	idp.NextLogin(claims)
	login := p.Start()
	code := idp.Approve(t, login.URL).Query().Get("code")
	if _, err := p.Finish(t.Context(), code, "wrong-verifier-wrong-verifier-wrong-verifier", login.Nonce); err == nil {
		t.Error("Finish() with a wrong PKCE verifier succeeded")
	}

	idp.NextLogin(claims)
	login = p.Start()
	code = idp.Approve(t, login.URL).Query().Get("code")
	if _, err := p.Finish(t.Context(), code, login.Verifier, "other-nonce"); err == nil {
		t.Error("Finish() with a wrong nonce succeeded")
	}
}

func newProvider(t *testing.T, idp *testidp.Server, kind Kind, domain string) *Provider {
	t.Helper()
	p, err := NewProvider(t.Context(), Config{
		Kind: kind, Domain: domain, Issuer: idp.URL,
		ClientID: testidp.ClientID, ClientSecret: testidp.ClientSecret,
		RedirectURL: "http://localhost:8080/api/auth/callback",
	})
	if err != nil {
		t.Fatalf("NewProvider() error = %v", err)
	}
	return p
}
