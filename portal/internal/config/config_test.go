package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadFromFiles(t *testing.T) {
	dir := t.TempDir()
	oidcFile := filepath.Join(dir, "oidc")
	sessionFile := filepath.Join(dir, "session")
	if err := os.WriteFile(oidcFile, []byte("client-secret-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionFile, []byte("session-secret-value-that-is-long-enough-1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(map[string]string{
		"PORTAL_PUBLIC_URL":              "https://portal.ar-philipot.fr/",
		"PORTAL_ALLOWED_ORIGINS":         "https://portal.ar-philipot.fr,https://portal.home.lab",
		"PORTAL_OIDC_ISSUER":             "https://auth.ar-philipot.fr/",
		"PORTAL_OIDC_CLIENT_SECRET_FILE": oidcFile,
		"PORTAL_SESSION_SECRET_FILE":     sessionFile,
		"PORTAL_COOKIE_SECURE":           "false",
		"PORTAL_SESSION_TTL":             "2h",
		"PORTAL_STATUS_TIMEOUT":          "500ms",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.PublicURL != "https://portal.ar-philipot.fr" {
		t.Fatalf("PublicURL = %q", cfg.PublicURL)
	}
	if cfg.OIDCIssuer != "https://auth.ar-philipot.fr" {
		t.Fatalf("OIDCIssuer = %q", cfg.OIDCIssuer)
	}
	if cfg.OIDCClientSecret != "client-secret-value" {
		t.Fatalf("OIDCClientSecret mismatch")
	}
	if cfg.CookieSecure {
		t.Fatal("CookieSecure should be false")
	}
	if cfg.SessionTTL != 2*time.Hour || cfg.StatusTimeout != 500*time.Millisecond {
		t.Fatalf("durations: %v %v", cfg.SessionTTL, cfg.StatusTimeout)
	}
	if len(cfg.AllowedOrigins) != 2 {
		t.Fatalf("origins = %v", cfg.AllowedOrigins)
	}
}

func TestLoadRequiresIssuerAndSecrets(t *testing.T) {
	if _, err := Load(map[string]string{"PORTAL_PUBLIC_URL": "https://portal.example"}); err == nil {
		t.Fatal("expected error for missing issuer")
	}
	if _, err := Load(map[string]string{
		"PORTAL_PUBLIC_URL":  "https://portal.example",
		"PORTAL_OIDC_ISSUER": "https://auth.example",
	}); err == nil {
		t.Fatal("expected error for missing secrets")
	}
	if _, err := Load(map[string]string{
		"PORTAL_PUBLIC_URL":         "https://portal.example",
		"PORTAL_OIDC_ISSUER":        "https://auth.example",
		"PORTAL_OIDC_CLIENT_SECRET": "oidc-secret",
		"PORTAL_SESSION_SECRET":     "too-short",
	}); err == nil {
		t.Fatal("expected error for short session secret")
	}
}
