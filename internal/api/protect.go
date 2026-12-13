package api

import (
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/bdemirpolat/leasegate/internal/service"
)

const cspNoncePlaceholder = "__CSP_NONCE__"

var (
	errWrongHost = &service.Error{
		Status:  http.StatusMisdirectedRequest,
		Code:    "wrong_host",
		Message: "This server only answers for its configured public address.",
	}
	errUnsupportedMediaType = &service.Error{
		Status:  http.StatusUnsupportedMediaType,
		Code:    "unsupported_media_type",
		Message: "Content-Type must be application/json.",
	}
)

func contentSecurityPolicy(styleNonce string) string {
	styleSrc := "'self'"
	if styleNonce != "" {
		styleSrc += " 'nonce-" + styleNonce + "'"
	}
	return "default-src 'none'; script-src 'self'; style-src " + styleSrc +
		"; img-src 'self'; font-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
}

func (h *Handler) securityHeaders(next http.Handler) http.Handler {
	baseCSP := contentSecurityPolicy("")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("X-Content-Type-Options", "nosniff")
		hdr.Set("Referrer-Policy", "same-origin")
		// No other site may hold a window of ours or load our files.
		hdr.Set("Cross-Origin-Opener-Policy", "same-origin")
		hdr.Set("Cross-Origin-Resource-Policy", "same-origin")
		hdr.Set("Content-Security-Policy", baseCSP)
		if h.secureCookies {
			hdr.Set("Strict-Transport-Security", "max-age=31536000")
		}
		// Answers can hold temporary passwords and query results.
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
			hdr.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) checkHost(publicURL string, next http.Handler) http.Handler {
	var scheme, want string
	if u, err := url.Parse(publicURL); err == nil && u.Host != "" {
		scheme = u.Scheme
		want = canonicalHost(u.Host, scheme)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isHealthCheck(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if want == "" || canonicalHost(r.Host, scheme) != want {
			h.writeError(w, r, errWrongHost)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func canonicalHost(host, scheme string) string {
	host = strings.ToLower(host)
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		return host
	}
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		if strings.Contains(h, ":") {
			return "[" + h + "]"
		}
		return h
	}
	return host
}

func (h *Handler) requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && needsJSONBody(r) {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				h.writeError(w, r, errUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func needsJSONBody(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		return true
	case http.MethodDelete:
		return r.Header.Get("Content-Type") != "" || r.ContentLength > 0
	default:
		return false
	}
}
