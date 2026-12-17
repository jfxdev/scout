// Package config reads the Scout configuration from the environment.
// Every secret may also be given as a file through the NAME_FILE variable.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	AuthOIDC     = "oidc"
	AuthPassword = "password"
)

type Config struct {
	Addr      string
	PublicURL *url.URL
	DataDir   string
	StaticDir string

	AuthMode           string
	PasswordHash       string
	OIDCIssuer         string
	OIDCClientID       string
	OIDCClientSecret   string
	OIDCAllowedSubject []string
	OIDCAllowedEmails  []string
	SessionTTL         time.Duration
	TrustProxy         bool

	FreshRSSURL      string
	FreshRSSUser     string
	FreshRSSPassword string

	GardarrURL   string
	GardarrToken string

	SyncInterval time.Duration
}

func Load() (Config, error) {
	var errs []error
	get := func(name, fallback string) string {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v
		}
		return fallback
	}
	secret := func(name string) string {
		if v := get(name, ""); v != "" {
			return v
		}
		path := get(name+"_FILE", "")
		if path == "" {
			return ""
		}
		data, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s_FILE: %w", name, err))
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	duration := func(name, fallback string) time.Duration {
		d, err := time.ParseDuration(get(name, fallback))
		if err != nil || d < 0 {
			errs = append(errs, fmt.Errorf("%s: invalid duration", name))
		}
		return d
	}
	// Integration destinations come only from this trusted configuration.
	endpoint := func(name string) string {
		raw := get(name, "")
		if raw == "" {
			return ""
		}
		if _, err := parseHTTPURL(raw); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
		return strings.TrimRight(raw, "/")
	}
	list := func(name string) []string {
		var out []string
		for _, v := range strings.Split(get(name, ""), ",") {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
		return out
	}

	c := Config{
		Addr:      get("SCOUT_ADDR", ":8080"),
		DataDir:   get("SCOUT_DATA_DIR", "/data"),
		StaticDir: get("SCOUT_STATIC_DIR", "/app/web"),

		AuthMode:           get("SCOUT_AUTH_MODE", ""),
		PasswordHash:       secret("SCOUT_OPERATOR_PASSWORD_HASH"),
		OIDCIssuer:         get("SCOUT_OIDC_ISSUER_URL", ""),
		OIDCClientID:       get("SCOUT_OIDC_CLIENT_ID", ""),
		OIDCClientSecret:   secret("SCOUT_OIDC_CLIENT_SECRET"),
		OIDCAllowedSubject: list("SCOUT_OIDC_ALLOWED_SUBJECTS"),
		OIDCAllowedEmails:  list("SCOUT_OIDC_ALLOWED_EMAILS"),
		SessionTTL:         duration("SCOUT_SESSION_TTL", "12h"),
		TrustProxy:         get("SCOUT_TRUST_PROXY", "false") == "true",

		FreshRSSURL:      endpoint("SCOUT_FRESHRSS_URL"),
		FreshRSSUser:     get("SCOUT_FRESHRSS_USER", ""),
		FreshRSSPassword: secret("SCOUT_FRESHRSS_API_PASSWORD"),

		GardarrURL:   endpoint("SCOUT_GARDARR_URL"),
		GardarrToken: secret("SCOUT_GARDARR_TOKEN"),

		SyncInterval: duration("SCOUT_SYNC_INTERVAL", "15m"),
	}

	public, err := parseHTTPURL(get("SCOUT_PUBLIC_URL", ""))
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("SCOUT_PUBLIC_URL: %w", err))
	case public.Path != "" && public.Path != "/":
		errs = append(errs, errors.New("SCOUT_PUBLIC_URL: must be an origin, without a path"))
	case public.Scheme != "https" && !isLoopback(public.Hostname()):
		errs = append(errs, errors.New("SCOUT_PUBLIC_URL: https is required outside localhost"))
	default:
		c.PublicURL = origin(public)
	}

	if c.SessionTTL < time.Second {
		errs = append(errs, errors.New("SCOUT_SESSION_TTL: at least 1s"))
	}

	switch c.AuthMode {
	case AuthPassword:
		// Cost parses the hash; an unusable one would refuse every login.
		if _, err := bcrypt.Cost([]byte(c.PasswordHash)); err != nil {
			errs = append(errs, errors.New("SCOUT_OPERATOR_PASSWORD_HASH: a bcrypt hash is required (scout hash-password)"))
		}
	case AuthOIDC:
		if c.OIDCIssuer == "" || c.OIDCClientID == "" || c.OIDCClientSecret == "" {
			errs = append(errs, errors.New("OIDC requires SCOUT_OIDC_ISSUER_URL, SCOUT_OIDC_CLIENT_ID and SCOUT_OIDC_CLIENT_SECRET"))
		}
		if len(c.OIDCAllowedSubject)+len(c.OIDCAllowedEmails) == 0 {
			errs = append(errs, errors.New("OIDC requires SCOUT_OIDC_ALLOWED_SUBJECTS or SCOUT_OIDC_ALLOWED_EMAILS"))
		}
	default:
		errs = append(errs, errors.New("SCOUT_AUTH_MODE: must be oidc or password"))
	}
	return c, errors.Join(errs...)
}

// origin writes the address as browsers send it in the Origin header: lower
// case host and no default port.
func origin(u *url.URL) *url.URL {
	host := strings.ToLower(u.Host)
	switch u.Scheme {
	case "https":
		host = strings.TrimSuffix(host, ":443")
	case "http":
		host = strings.TrimSuffix(host, ":80")
	}
	return &url.URL{Scheme: u.Scheme, Host: host}
}

func parseHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("must be an http(s) URL")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("must not carry credentials, query or fragment")
	}
	return u, nil
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// FreshRSSConfigured reports whether the FreshRSS integration is usable.
func (c Config) FreshRSSConfigured() bool {
	return c.FreshRSSURL != "" && c.FreshRSSUser != "" && c.FreshRSSPassword != ""
}

// GardarrConfigured reports whether the Gardarr integration is usable.
func (c Config) GardarrConfigured() bool {
	return c.GardarrURL != "" && c.GardarrToken != ""
}
