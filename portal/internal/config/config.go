package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	ListenAddr             string
	PublicURL              string
	AllowedOrigins         []string
	OIDCIssuer             string
	OIDCClientID           string
	OIDCClientSecretFile   string
	OIDCClientSecret       string
	SessionSecretFile      string
	SessionSecret          string
	CookieSecure           bool
	SessionTTL             time.Duration
	SessionIdleTTL         time.Duration
	AdminGroup             string
	DataFile               string
	SeedFile               string
	CAFile                 string
	HealthcheckURL         string
	StatusTimeout          time.Duration
	StatusCacheTTL         time.Duration
	AgentSocket            string
	AgentTokenFile         string
	AgentToken             string
	LLDAPUpstreamURL       string
	LLDAPAdminUser         string
	LLDAPAdminPasswordFile string
	LLDAPAdminPassword     string
}

func getenv(env map[string]string, key, fallback string) string {
	if v, ok := env[key]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func parseBool(value string, fallback bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return fallback, nil
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("valeur booléenne invalide: %q", value)
	}
}

func parseDuration(value string, fallback time.Duration) (time.Duration, error) {
	if strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("durée invalide: %q", value)
	}
	return d, nil
}

func readSecretFile(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("chemin de secret vide")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", fmt.Errorf("secret vide: %s", path)
	}
	return value, nil
}

func loadSecret(env map[string]string, valueKey, fileKey string) (string, error) {
	if direct := strings.TrimSpace(env[valueKey]); direct != "" {
		return direct, nil
	}
	path := strings.TrimSpace(env[fileKey])
	if path == "" {
		return "", fmt.Errorf("%s ou %s requis", valueKey, fileKey)
	}
	return readSecretFile(path)
}

func Load(env map[string]string) (Config, error) {
	cfg := Config{
		ListenAddr:             getenv(env, "PORTAL_LISTEN_ADDR", ":8080"),
		PublicURL:              strings.TrimRight(getenv(env, "PORTAL_PUBLIC_URL", ""), "/"),
		OIDCIssuer:             strings.TrimRight(getenv(env, "PORTAL_OIDC_ISSUER", ""), "/"),
		OIDCClientID:           getenv(env, "PORTAL_OIDC_CLIENT_ID", "portal"),
		OIDCClientSecretFile:   getenv(env, "PORTAL_OIDC_CLIENT_SECRET_FILE", ""),
		SessionSecretFile:      getenv(env, "PORTAL_SESSION_SECRET_FILE", ""),
		AdminGroup:             getenv(env, "PORTAL_ADMIN_GROUP", "admins"),
		DataFile:               getenv(env, "PORTAL_DATA_FILE", "/data/portal.json"),
		SeedFile:               getenv(env, "PORTAL_SEED_FILE", ""),
		CAFile:                 getenv(env, "PORTAL_CA_FILE", ""),
		HealthcheckURL:         getenv(env, "PORTAL_HEALTHCHECK_URL", "http://127.0.0.1:8080/healthz"),
		AgentSocket:            getenv(env, "PORTAL_AGENT_SOCKET", ""),
		AgentTokenFile:         getenv(env, "PORTAL_AGENT_TOKEN_FILE", ""),
		LLDAPUpstreamURL:       strings.TrimRight(getenv(env, "PORTAL_LLDAP_UPSTREAM_URL", ""), "/"),
		LLDAPAdminUser:         getenv(env, "PORTAL_LLDAP_ADMIN_USER", "admin"),
		LLDAPAdminPasswordFile: getenv(env, "PORTAL_LLDAP_ADMIN_PASSWORD_FILE", ""),
	}

	var err error
	if cfg.PublicURL == "" {
		return cfg, errors.New("PORTAL_PUBLIC_URL requis")
	}
	if !strings.HasPrefix(cfg.PublicURL, "https://") && !strings.HasPrefix(cfg.PublicURL, "http://") {
		return cfg, errors.New("PORTAL_PUBLIC_URL doit être une URL http(s)")
	}
	if cfg.OIDCIssuer == "" {
		return cfg, errors.New("PORTAL_OIDC_ISSUER requis")
	}
	if !strings.HasPrefix(cfg.OIDCIssuer, "https://") && !strings.HasPrefix(cfg.OIDCIssuer, "http://") {
		return cfg, errors.New("PORTAL_OIDC_ISSUER doit être une URL http(s)")
	}
	if cfg.CookieSecure, err = parseBool(getenv(env, "PORTAL_COOKIE_SECURE", "true"), true); err != nil {
		return cfg, fmt.Errorf("PORTAL_COOKIE_SECURE: %w", err)
	}
	if cfg.SessionTTL, err = parseDuration(getenv(env, "PORTAL_SESSION_TTL", "12h"), 12*time.Hour); err != nil {
		return cfg, fmt.Errorf("PORTAL_SESSION_TTL: %w", err)
	}
	if cfg.SessionIdleTTL, err = parseDuration(getenv(env, "PORTAL_SESSION_IDLE_TTL", "30m"), 30*time.Minute); err != nil {
		return cfg, fmt.Errorf("PORTAL_SESSION_IDLE_TTL: %w", err)
	}
	if cfg.StatusTimeout, err = parseDuration(getenv(env, "PORTAL_STATUS_TIMEOUT", "2s"), 2*time.Second); err != nil {
		return cfg, fmt.Errorf("PORTAL_STATUS_TIMEOUT: %w", err)
	}
	if cfg.StatusCacheTTL, err = parseDuration(getenv(env, "PORTAL_STATUS_CACHE_TTL", "30s"), 30*time.Second); err != nil {
		return cfg, fmt.Errorf("PORTAL_STATUS_CACHE_TTL: %w", err)
	}
	if cfg.OIDCClientSecret, err = loadSecret(env, "PORTAL_OIDC_CLIENT_SECRET", "PORTAL_OIDC_CLIENT_SECRET_FILE"); err != nil {
		return cfg, fmt.Errorf("secret client OIDC: %w", err)
	}
	if cfg.SessionSecret, err = loadSecret(env, "PORTAL_SESSION_SECRET", "PORTAL_SESSION_SECRET_FILE"); err != nil {
		return cfg, fmt.Errorf("secret de session: %w", err)
	}
	if len(cfg.SessionSecret) < 32 {
		return cfg, errors.New("secret de session trop court (minimum 32 octets)")
	}
	if cfg.AgentSocket != "" {
		if cfg.AgentTokenFile == "" {
			return cfg, errors.New("PORTAL_AGENT_TOKEN_FILE requis avec PORTAL_AGENT_SOCKET")
		}
		if cfg.AgentToken, err = readSecretFile(cfg.AgentTokenFile); err != nil {
			return cfg, fmt.Errorf("secret agent: %w", err)
		}
	}
	if cfg.LLDAPUpstreamURL != "" {
		if cfg.LLDAPAdminPasswordFile == "" {
			return cfg, errors.New("PORTAL_LLDAP_ADMIN_PASSWORD_FILE requis avec PORTAL_LLDAP_UPSTREAM_URL")
		}
		if cfg.LLDAPAdminPassword, err = readSecretFile(cfg.LLDAPAdminPasswordFile); err != nil {
			return cfg, fmt.Errorf("secret admin LLDAP: %w", err)
		}
	}

	origins := getenv(env, "PORTAL_ALLOWED_ORIGINS", cfg.PublicURL)
	for _, raw := range strings.Split(origins, ",") {
		origin := strings.TrimRight(strings.TrimSpace(raw), "/")
		if origin == "" {
			continue
		}
		if !strings.HasPrefix(origin, "https://") && !strings.HasPrefix(origin, "http://") {
			return cfg, fmt.Errorf("PORTAL_ALLOWED_ORIGINS invalide: %q", origin)
		}
		cfg.AllowedOrigins = append(cfg.AllowedOrigins, origin)
	}
	if len(cfg.AllowedOrigins) == 0 {
		return cfg, errors.New("PORTAL_ALLOWED_ORIGINS vide")
	}
	return cfg, nil
}
