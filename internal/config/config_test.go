package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// base sets a valid configuration and nothing else from the environment.
func base(t *testing.T) {
	t.Helper()
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "SCOUT_") {
			t.Setenv(name, "")
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("senha-de-teste"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCOUT_PUBLIC_URL", "https://scout.example.org")
	t.Setenv("SCOUT_AUTH_MODE", "password")
	t.Setenv("SCOUT_OPERATOR_PASSWORD_HASH", string(hash))
}

func TestLoad(t *testing.T) {
	base(t)
	secret := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(secret, []byte("gdr_teste\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCOUT_GARDARR_URL", "http://gardarr:3200/")
	t.Setenv("SCOUT_GARDARR_TOKEN_FILE", secret)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.GardarrConfigured() || c.GardarrToken != "gdr_teste" || c.GardarrURL != "http://gardarr:3200" || c.FreshRSSConfigured() {
		t.Fatal("unexpected Gardarr or FreshRSS settings")
	}
}

func TestPublicOriginMatchesBrowsers(t *testing.T) {
	for in, want := range map[string]string{
		"https://Scout.Example.org:443/": "https://scout.example.org",
		"https://scout.example.org:8443": "https://scout.example.org:8443",
		"http://localhost:80":            "http://localhost",
		"http://[::1]:8080":              "http://[::1]:8080",
	} {
		base(t)
		t.Setenv("SCOUT_PUBLIC_URL", in)
		c, err := Load()
		if err != nil || c.PublicURL.String() != want {
			t.Errorf("%s: %v %v, want %s", in, c.PublicURL, err, want)
		}
	}
}

func TestLoadRefusesUnsafeSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no authentication": {map[string]string{"SCOUT_AUTH_MODE": ""}, "SCOUT_AUTH_MODE"},
		"plain http":        {map[string]string{"SCOUT_PUBLIC_URL": "http://scout.example.org"}, "https is required"},
		"plain password":    {map[string]string{"SCOUT_OPERATOR_PASSWORD_HASH": "senha"}, "bcrypt hash is required"},
		"truncated hash":    {map[string]string{"SCOUT_OPERATOR_PASSWORD_HASH": "$2a$10$abc"}, "bcrypt hash is required"},
		"oidc open to all": {map[string]string{"SCOUT_AUTH_MODE": "oidc", "SCOUT_OIDC_ISSUER_URL": "https://id.example.org",
			"SCOUT_OIDC_CLIENT_ID": "a", "SCOUT_OIDC_CLIENT_SECRET": "b"}, "SCOUT_OIDC_ALLOWED"},
		"credentials in url": {map[string]string{"SCOUT_FRESHRSS_URL": "http://u:p@freshrss"}, "SCOUT_FRESHRSS_URL"},
		"empty query":        {map[string]string{"SCOUT_GARDARR_URL": "http://gardarr?"}, "SCOUT_GARDARR_URL"},
		"expired sessions":   {map[string]string{"SCOUT_SESSION_TTL": "0"}, "SCOUT_SESSION_TTL"},
	} {
		t.Run(name, func(t *testing.T) {
			base(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "u:p@") {
				t.Fatalf("%v, want %q", err, tc.want)
			}
		})
	}
}
