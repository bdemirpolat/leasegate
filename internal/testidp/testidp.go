// Package testidp is a fake OpenID Connect provider for tests. It runs on an
// httptest server, signs real RS256 ID tokens and checks PKCE, so tests run
// the same login code as production.
package testidp

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// Client credentials the fake IdP accepts.
const (
	ClientID     = "test-client"
	ClientSecret = "test-client-secret"
)

// Server is a running fake IdP. URL is its issuer.
type Server struct {
	URL string
	// OnToken, if set, runs while the app waits for the token of a login.
	OnToken func()

	key    *rsa.PrivateKey
	mu     sync.Mutex
	next   []map[string]any   // claims for the next logins, in order
	issued map[string]pending // code -> login waiting for /token

	directory Directory
}

type pending struct {
	claims    map[string]any
	nonce     string
	challenge string
}

// New starts a fake IdP that stops when the test ends.
func New(t *testing.T) *Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	s := &Server{key: key, issued: map[string]pending{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", s.discovery)
	mux.HandleFunc("GET /jwks", s.jwks)
	mux.HandleFunc("GET /authorize", s.authorize)
	mux.HandleFunc("POST /token", s.token)
	s.handleDirectory(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s.URL = srv.URL
	return s
}

// NextLogin queues the claims of the user who logs in next. "sub" is
// required; iss, aud, exp, iat and nonce are added.
func (s *Server) NextLogin(claims map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next = append(s.next, claims)
}

// Approve plays the browser at the IdP: it opens authURL (from the app's
// redirect) and returns the URL the IdP sends the browser back to.
func (s *Server) Approve(t *testing.T, authURL string) *url.URL {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, authURL, nil)
	if err != nil {
		t.Fatalf("auth request: %v", err)
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatalf("open auth URL: %v", err)
	}
	defer func() { _ = res.Body.Close() }() // nothing to read
	if res.StatusCode != http.StatusFound {
		t.Fatalf("auth URL status = %d, want 302", res.StatusCode)
	}
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse IdP redirect: %v", err)
	}
	return back
}

func (s *Server) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"issuer":                                s.URL,
		"authorization_endpoint":                s.URL + "/authorize",
		"token_endpoint":                        s.URL + "/token",
		"jwks_uri":                              s.URL + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (s *Server) jwks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
		{Key: &s.key.PublicKey, KeyID: "test", Algorithm: string(jose.RS256), Use: "sig"},
	}})
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != ClientID || q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") == "" {
		http.Error(w, "bad authorize request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if len(s.next) == 0 {
		s.mu.Unlock()
		http.Error(w, "no login queued; call NextLogin", http.StatusBadRequest)
		return
	}
	claims := s.next[0]
	s.next = s.next[1:]
	code := rand.Text()
	s.issued[code] = pending{claims: claims, nonce: q.Get("nonce"), challenge: q.Get("code_challenge")}
	s.mu.Unlock()

	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "bad redirect_uri", http.StatusBadRequest)
		return
	}
	v := back.Query()
	v.Set("code", code)
	v.Set("state", q.Get("state"))
	back.RawQuery = v.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound) //nolint:gosec // G710: a fake IdP redirects wherever the test asks
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if s.OnToken != nil {
		s.OnToken()
	}
	directory := map[string]any{"access_token": directoryToken, "token_type": "Bearer", "expires_in": 3600}
	// Google signs in with a key, not with the client secret.
	if r.PostFormValue("grant_type") == "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		writeJSON(w, directory)
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostFormValue("client_id"), r.PostFormValue("client_secret")
	}
	if id == ClientID && secret == ClientSecret && r.PostFormValue("grant_type") == "client_credentials" {
		writeJSON(w, directory)
		return
	}
	if id != ClientID || secret != ClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	p, found := s.issued[r.PostFormValue("code")]
	delete(s.issued, r.PostFormValue("code")) // codes work once
	s.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !found || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}

	claims := maps.Clone(p.claims)
	now := time.Now()
	claims["iss"], claims["aud"], claims["nonce"] = s.URL, ClientID, p.nonce
	claims["iat"], claims["exp"] = now.Unix(), now.Add(time.Hour).Unix()
	idToken, err := s.sign(claims)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"access_token": rand.Text(), "token_type": "Bearer", "expires_in": 3600, "id_token": idToken})
}

func (s *Server) sign(claims map[string]any) (string, error) {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: s.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "test"))
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	jws, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return jws.CompactSerialize()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v) // the test client sees a broken body if this fails
}
