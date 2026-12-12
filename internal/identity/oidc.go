// Package identity logs users in with the company's identity provider (IdP).
// Entra ID, Google Workspace and other providers all use OpenID Connect; they
// differ only in the issuer URL and in a few claim rules.
package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Kind is the type of identity provider.
type Kind string

// Supported identity providers.
const (
	KindEntra  Kind = "entra"
	KindGoogle Kind = "google"
	KindOIDC   Kind = "oidc"
)

// ErrNotAllowed means the IdP logged the user in, but the account does not
// meet our rules (wrong Google domain, unverified or missing email).
var ErrNotAllowed = errors.New("identity: account not allowed")

// Config is what an admin enters to connect an IdP.
type Config struct {
	Kind         Kind
	TenantID     string // Entra ID only
	Domain       string // Google only: the Workspace domain users must belong to
	Issuer       string // other OIDC providers; for Entra and Google only tests set it, to point at a fake IdP
	ClientID     string
	ClientSecret string
	RedirectURL  string
	// Google group sync only: the key of a service account and the Workspace
	// admin it acts as.
	ServiceAccount []byte
	AdminEmail     string
}

// IssuerURL returns the OIDC issuer for the config.
func (c Config) IssuerURL() string {
	if c.Issuer != "" {
		return c.Issuer
	}
	switch c.Kind {
	case KindEntra:
		return "https://login.microsoftonline.com/" + c.TenantID + "/v2.0"
	case KindGoogle:
		return "https://accounts.google.com"
	}
	return ""
}

// Provider runs logins with one IdP. It is safe for concurrent use.
type Provider struct {
	cfg      Config
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// scopeGroups makes many OIDC servers (Dex, Okta) send the groups claim.
const scopeGroups = "groups"

// NewProvider loads the IdP's OIDC discovery document. It fails when the
// issuer is wrong or unreachable, so a bad config is caught when it is saved.
func NewProvider(ctx context.Context, cfg Config) (*Provider, error) {
	p, err := oidc.NewProvider(ctx, cfg.IssuerURL())
	if err != nil {
		return nil, fmt.Errorf("load OIDC discovery from %s: %w", cfg.IssuerURL(), err)
	}
	scopes := []string{oidc.ScopeOpenID, "email", "profile"}
	var meta struct {
		Scopes []string `json:"scopes_supported"`
	}
	if err := p.Claims(&meta); err != nil {
		return nil, fmt.Errorf("read OIDC discovery: %w", err)
	}
	if cfg.Kind == KindOIDC && slices.Contains(meta.Scopes, scopeGroups) {
		scopes = append(scopes, scopeGroups)
	}
	return &Provider{
		cfg: cfg,
		oauth: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			Endpoint:     p.Endpoint(),
			RedirectURL:  cfg.RedirectURL,
			Scopes:       scopes,
		},
		verifier: p.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
	}, nil
}

// SendsGroups is true when Finish returns the user's groups. An empty list
// then means "no groups".
func (p *Provider) SendsGroups() bool { return p.cfg.Kind == KindOIDC }

// Login holds the values of one login attempt. They must come back unchanged
// to Finish, so the caller keeps them in a tamper-proof place.
type Login struct {
	URL      string // send the browser here
	State    string
	Nonce    string
	Verifier string // PKCE
}

// Start begins a login.
func (p *Provider) Start() Login {
	l := Login{State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier()}
	opts := []oauth2.AuthCodeOption{oidc.Nonce(l.Nonce), oauth2.S256ChallengeOption(l.Verifier)}
	if p.cfg.Kind == KindGoogle {
		opts = append(opts, oauth2.SetAuthURLParam("hd", p.cfg.Domain)) // only a hint; Finish checks the claim
	}
	l.URL = p.oauth.AuthCodeURL(l.State, opts...)
	return l
}

// User is a person the IdP logged in.
type User struct {
	Subject string // stable ID at the IdP
	Email   string // lower case
	Name    string
	// Groups the IdP sent at login (generic OIDC only). Entra and Google need a sync.
	Groups []string
}

// Finish exchanges the code from the IdP redirect and checks the ID token.
func (p *Provider) Finish(ctx context.Context, code, verifier, nonce string) (User, error) {
	tok, err := p.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return User{}, fmt.Errorf("exchange code: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return User{}, errors.New("token response has no id_token")
	}
	idToken, err := p.verifier.Verify(ctx, raw)
	if err != nil {
		return User{}, fmt.Errorf("verify id_token: %w", err)
	}
	if idToken.Nonce != nonce {
		return User{}, errors.New("id_token nonce does not match")
	}

	var c struct {
		Email             string   `json:"email"`
		EmailVerified     *bool    `json:"email_verified"`
		PreferredUsername string   `json:"preferred_username"`
		Name              string   `json:"name"`
		HostedDomain      string   `json:"hd"`
		ObjectID          string   `json:"oid"`
		Groups            []string `json:"groups"`
	}
	if err := idToken.Claims(&c); err != nil {
		return User{}, fmt.Errorf("read id_token claims: %w", err)
	}
	email, subject := c.Email, idToken.Subject
	switch p.cfg.Kind {
	case KindEntra:
		// Entra's sub is different for every app; oid is the ID that group sync sees too.
		if c.ObjectID == "" {
			return User{}, errors.New("id_token from Entra ID has no oid claim")
		}
		subject = c.ObjectID
		if email == "" {
			email = c.PreferredUsername // Entra often sends the address only here
		}
	case KindGoogle:
		if !strings.EqualFold(c.HostedDomain, p.cfg.Domain) {
			return User{}, fmt.Errorf("%w: Google account is not in domain %s", ErrNotAllowed, p.cfg.Domain)
		}
	}
	if c.EmailVerified != nil && !*c.EmailVerified {
		return User{}, fmt.Errorf("%w: email is not verified", ErrNotAllowed)
	}
	if email == "" {
		return User{}, fmt.Errorf("%w: the IdP sent no email address", ErrNotAllowed)
	}
	user := User{Subject: subject, Email: strings.ToLower(email), Name: c.Name}
	if p.SendsGroups() {
		user.Groups = c.Groups
	}
	return user, nil
}
