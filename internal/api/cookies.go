package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/bdemirpolat/leasegate/internal/secret"
)

// Cookies. Sealed cookies are encrypted and signed with the secret key, so
// the browser can carry them but cannot read or change them.
const (
	sessionCookie = "leasegate_session"
	loginCookie   = "leasegate_login" // state, nonce and PKCE verifier of one login
	setupCookie   = "leasegate_setup" // proves this browser entered the setup token

	loginCookieTTL = 10 * time.Minute
	setupCookieTTL = 30 * time.Minute
)

var errCookieInvalid = errors.New("cookie missing, expired or invalid")

// sealed wraps a cookie value with its expiry, checked again on read
// because a browser may keep a cookie past MaxAge.
type sealed struct {
	Value   json.RawMessage `json:"v"`
	Expires time.Time       `json:"e"`
}

func (h *Handler) setCookie(w http.ResponseWriter, name, path, value string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure is off only for an http://localhost public URL
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode, // Lax: sent on the IdP's top-level redirect back to us
	})
}

func (h *Handler) clearCookie(w http.ResponseWriter, name, path string) {
	h.setCookie(w, name, path, "", -time.Second)
}

// setSealed stores v in an encrypted cookie. The cookie name is part of the
// seal, so one cookie can never be replayed as another.
func (h *Handler) setSealed(w http.ResponseWriter, name, path string, v any, ttl time.Duration) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(sealed{Value: raw, Expires: time.Now().Add(ttl)})
	if err != nil {
		return err
	}
	h.setCookie(w, name, path, base64.RawURLEncoding.EncodeToString(h.box.Seal(payload, secret.Cookie, name)), ttl)
	return nil
}

// readSealed reads a cookie written by setSealed into v.
func (h *Handler) readSealed(r *http.Request, name string, v any) error {
	c, err := r.Cookie(name)
	if err != nil {
		return errCookieInvalid
	}
	data, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return errCookieInvalid
	}
	payload, err := h.box.Open(data, secret.Cookie, name)
	if err != nil {
		return errCookieInvalid
	}
	var s sealed
	if err := json.Unmarshal(payload, &s); err != nil || time.Now().After(s.Expires) {
		return errCookieInvalid
	}
	if err := json.Unmarshal(s.Value, v); err != nil {
		return errCookieInvalid
	}
	return nil
}

// hasSetupCookie reports whether this browser entered the setup token recently.
func (h *Handler) hasSetupCookie(r *http.Request) bool {
	var ok bool
	return h.readSealed(r, setupCookie, &ok) == nil && ok
}
