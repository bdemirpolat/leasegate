// Package config reads the server settings from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"

	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Config holds the settings needed to start the server. Everything else is
// set in the web app and stored in the metadata database.
type Config struct {
	// DatabaseURI is the connection string of the metadata database.
	DatabaseURI string
	// DatabaseName is the database that holds leasegate's own data.
	DatabaseName string
	// SecretKey encrypts stored secrets and cookies. 32 bytes.
	SecretKey []byte
	// PublicURL is where users open leasegate, without a trailing slash.
	// The OIDC redirect URL and cookie settings come from it.
	PublicURL string
	// Listen is the HTTP listen address.
	Listen string
	// MonitorListen is the address of the monitoring page and /metrics. It has
	// no HTTPS, so by default only this computer reaches it.
	MonitorListen string
	// TrustedProxies lists IP ranges allowed to set X-Forwarded-For.
	TrustedProxies []netip.Prefix
	// LogLevel is LEASEGATE_LOG_LEVEL. nil: not set, the web app decides.
	LogLevel *slog.Level
	// PasswordLogin turns on accounts with email and password (design 5.1).
	// An env variable and not a setting, so a stolen admin session cannot do it.
	PasswordLogin bool
	// AdminEmail and AdminPassword make the first admin while setup is not finished.
	AdminEmail    string
	AdminPassword string
}

// SecureCookies is true when the public URL uses HTTPS.
func (c Config) SecureCookies() bool {
	return strings.HasPrefix(c.PublicURL, "https://")
}

// FromEnv reads the config with getenv (os.Getenv in main). It reports every
// problem at once, so the operator can fix them in one go.
func FromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		DatabaseURI:   getenv("LEASEGATE_DATABASE_URI"),
		DatabaseName:  orDefault(getenv("LEASEGATE_DATABASE_NAME"), "leasegate"),
		PublicURL:     strings.TrimSuffix(getenv("LEASEGATE_PUBLIC_URL"), "/"),
		Listen:        ListenAddr(getenv),
		MonitorListen: orDefault(getenv("LEASEGATE_MONITOR_LISTEN"), "127.0.0.1:9464"),
	}

	var errs []error
	if cfg.DatabaseURI == "" {
		errs = append(errs, errors.New("LEASEGATE_DATABASE_URI is required"))
	} else if err := options.Client().ApplyURI(cfg.DatabaseURI).Validate(); err != nil {
		// The driver's error can contain the password, so it is not wrapped.
		errs = append(errs, errors.New("LEASEGATE_DATABASE_URI is not a valid MongoDB connection string"))
	}
	if strings.ContainsAny(cfg.DatabaseName, `/\. "$`) {
		errs = append(errs, errors.New(`LEASEGATE_DATABASE_NAME must not contain /\. "$ or spaces`))
	}

	key, err := SecretKey(getenv, "LEASEGATE_SECRET_KEY")
	if err != nil {
		errs = append(errs, err)
	}
	cfg.SecretKey = key

	if err := checkPublicURL(cfg.PublicURL); err != nil {
		errs = append(errs, err)
	}
	proxies, err := parseTrustedProxies(getenv("LEASEGATE_TRUSTED_PROXIES"))
	if err != nil {
		errs = append(errs, err)
	}
	cfg.TrustedProxies = proxies
	switch getenv("LEASEGATE_LOG_LEVEL") {
	case "":
	case "info":
		cfg.LogLevel = new(slog.LevelInfo)
	case "debug":
		cfg.LogLevel = new(slog.LevelDebug)
	default:
		errs = append(errs, errors.New("LEASEGATE_LOG_LEVEL must be info or debug"))
	}
	switch getenv("LEASEGATE_PASSWORD_LOGIN") {
	case "", "false":
	case "true":
		cfg.PasswordLogin = true
	default:
		errs = append(errs, errors.New("LEASEGATE_PASSWORD_LOGIN must be true or false"))
	}
	if err := cfg.readFirstAdmin(getenv); err != nil {
		errs = append(errs, err)
	}
	return cfg, errors.Join(errs...)
}

func (c *Config) readFirstAdmin(getenv func(string) string) error {
	c.AdminEmail = getenv("LEASEGATE_ADMIN_EMAIL")
	password, file := getenv("LEASEGATE_ADMIN_PASSWORD"), getenv("LEASEGATE_ADMIN_PASSWORD_FILE")
	switch {
	case password != "" && file != "":
		return errors.New("set only one of LEASEGATE_ADMIN_PASSWORD and LEASEGATE_ADMIN_PASSWORD_FILE")
	case file != "":
		raw, err := os.ReadFile(file) //nolint:gosec // the operator chooses the file
		if err != nil {
			return fmt.Errorf("LEASEGATE_ADMIN_PASSWORD_FILE: %w", err)
		}
		password = strings.TrimSpace(string(raw))
	}
	c.AdminPassword = password
	switch {
	case c.AdminEmail == "" && password == "":
		return nil
	case !c.PasswordLogin:
		return errors.New("LEASEGATE_ADMIN_EMAIL and LEASEGATE_ADMIN_PASSWORD need LEASEGATE_PASSWORD_LOGIN=true")
	case !strings.Contains(c.AdminEmail, "@"):
		return errors.New("LEASEGATE_ADMIN_EMAIL must be an email address")
	case len([]rune(password)) < 12 || len([]rune(password)) > 128:
		return errors.New("LEASEGATE_ADMIN_PASSWORD must have 12 to 128 characters")
	}
	return nil
}

// ListenAddr is the HTTP listen address.
func ListenAddr(getenv func(string) string) string {
	return orDefault(getenv("LEASEGATE_LISTEN"), ":8080")
}

// SecretKey reads a 32-byte key in base64 from the variable name, or from the
// file in name_FILE (for Docker secrets).
func SecretKey(getenv func(string) string, name string) ([]byte, error) {
	value, file := getenv(name), getenv(name+"_FILE")
	switch {
	case value != "" && file != "":
		return nil, fmt.Errorf("set only one of %s and %s_FILE", name, name)
	case file != "":
		raw, err := os.ReadFile(file) //nolint:gosec // the operator chooses the file
		if err != nil {
			return nil, fmt.Errorf("%s_FILE: %w", name, err)
		}
		value = strings.TrimSpace(string(raw))
	case value == "":
		return nil, fmt.Errorf("%s is required (or %s_FILE); create one with: openssl rand -base64 32", name, name)
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("%s must be 32 bytes in base64; create one with: openssl rand -base64 32", name)
	}
	return key, nil
}

func checkPublicURL(raw string) error {
	if raw == "" {
		return errors.New("LEASEGATE_PUBLIC_URL is required, for example https://jit.example.com")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("LEASEGATE_PUBLIC_URL must be a scheme and host only, for example https://jit.example.com")
	}
	if !SafeURL(u) {
		return errors.New("LEASEGATE_PUBLIC_URL must use https (http is allowed only for localhost)")
	}
	return nil
}

// SafeURL allows https anywhere, and http only on this computer, because
// cookies and tokens must not travel unencrypted.
func SafeURL(u *url.URL) bool {
	switch u.Scheme {
	case "https":
		return u.Host != ""
	case "http":
		return IsLoopback(u.Hostname())
	}
	return false
}

// IsLoopback is true for a host name or address that means this computer.
func IsLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		s := strings.TrimSpace(part)
		if s == "" {
			return nil, errors.New("LEASEGATE_TRUSTED_PROXIES contains an empty entry")
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			if p.Addr().Is4In6() && p.Bits() >= 96 {
				p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
			}
			out = append(out, p)
			continue
		}
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("LEASEGATE_TRUSTED_PROXIES has invalid IP or CIDR %q", s)
		}
		addr = addr.Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
