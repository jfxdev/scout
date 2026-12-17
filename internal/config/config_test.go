package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(secret, []byte("gdr_teste\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"SCOUT_PUBLIC_URL": "https://scout.example.org", "SCOUT_AUTH_MODE": "password",
		"SCOUT_OPERATOR_PASSWORD_HASH": "$2a$10$abc", "SCOUT_GARDARR_URL": "http://gardarr:3200/",
		"SCOUT_GARDARR_TOKEN_FILE": secret,
	} {
		t.Setenv(k, v)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.GardarrConfigured() || c.GardarrToken != "gdr_teste" || c.GardarrURL != "http://gardarr:3200" || c.FreshRSSConfigured() {
		t.Fatalf("%+v", c)
	}
}

func TestLoadRefusesUnsafeSettings(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"no authentication":  {"SCOUT_PUBLIC_URL": "https://scout.example.org"},
		"plain http":         {"SCOUT_PUBLIC_URL": "http://scout.example.org"},
		"plain password":     {"SCOUT_AUTH_MODE": "password", "SCOUT_OPERATOR_PASSWORD_HASH": "senha"},
		"oidc open to all":   {"SCOUT_AUTH_MODE": "oidc", "SCOUT_OIDC_ISSUER_URL": "https://id.example.org", "SCOUT_OIDC_CLIENT_ID": "a", "SCOUT_OIDC_CLIENT_SECRET": "b"},
		"credentials in url": {"SCOUT_FRESHRSS_URL": "http://u:p@freshrss"},
	} {
		t.Run(name, func(t *testing.T) {
			for k, v := range env {
				t.Setenv(k, v)
			}
			if _, err := Load(); err == nil || strings.Contains(err.Error(), "u:p@") {
				t.Fatalf("%v", err)
			}
		})
	}
}
