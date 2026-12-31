package sharedservices

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func envTrim(key string) string { return strings.TrimSpace(os.Getenv(key)) }

func envBoolInt(key string) (int, bool) {
	raw := envTrim(key)
	if raw == "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return n, true
}

func envCSV(key string) []string {
	var out []string
	for _, part := range strings.Split(envTrim(key), ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// envSecret reads a secret from the environment or from <KEY>_FILE. Values
// read here are never logged or embedded into error messages.
func envSecret(key string) string {
	if value := envTrim(key); value != "" {
		return value
	}
	path := envTrim(key + "_FILE")
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// RuntimeConfigFromEnv builds the shared-service adapter configuration from
// the deployment environment. Callers that inject an embedded backend can
// override a service block before passing it to NewRuntime.
func RuntimeConfigFromEnv() RuntimeConfig {
	cfg := RuntimeConfig{
		Chat: ChatConfig{
			HTTP:      HTTPOptions{BaseURL: envTrim("MINICLOUD_CHAT_BACKEND_URL"), BearerToken: envSecret("MINICLOUD_CHAT_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_CHAT_CA_PEM")), CAFile: envTrim("MINICLOUD_CHAT_CA_FILE")},
			Domain:    envTrim("MINICLOUD_CHAT_DOMAIN"),
			PublicURL: envTrim("MINICLOUD_CHAT_PUBLIC_URL"),
			PortalURL: envTrim("MINICLOUD_CHAT_PORTAL_URL"),
			WebTarget: envTrim("MINICLOUD_CHAT_WEB_TARGET"),
		},
		Drive: DriveConfig{
			HTTP: HTTPOptions{BaseURL: envTrim("MINICLOUD_DRIVE_BACKEND_URL"), BearerToken: envSecret("MINICLOUD_DRIVE_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_DRIVE_CA_PEM"))},
		},
		Meet: MeetConfig{
			HTTP:      HTTPOptions{BaseURL: envTrim("MINICLOUD_MEET_BACKEND_URL"), BearerToken: envSecret("MINICLOUD_MEET_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_MEET_CA_PEM")), CAFile: envTrim("MINICLOUD_MEET_CA_FILE")},
			Audience:  envTrim("MINICLOUD_MEET_AUDIENCE"),
			Issuer:    envTrim("MINICLOUD_MEET_ISSUER"),
			Domain:    envTrim("MINICLOUD_MEET_DOMAIN"),
			JWTSecret: envSecret("MINICLOUD_MEET_JWT_SECRET"),
			PublicURL: envTrim("MINICLOUD_MEET_PUBLIC_URL"),
			Clock:     time.Now,
		},
		Git: GitConfig{
			HTTP: HTTPOptions{BaseURL: envTrim("MINICLOUD_GIT_BACKEND_URL"), BearerToken: envSecret("MINICLOUD_GIT_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_GIT_CA_PEM"))},
		},
		Gotify: GotifyConfig{
			HTTP:                HTTPOptions{BaseURL: envTrim("MINICLOUD_GOTIFY_BACKEND_URL"), CAPEM: []byte(envTrim("MINICLOUD_GOTIFY_CA_PEM")), CAFile: envTrim("MINICLOUD_GOTIFY_CA_FILE")},
			AdminUser:           envTrim("MINICLOUD_GOTIFY_ADMIN_USER"),
			AdminPassword:       envSecret("MINICLOUD_GOTIFY_ADMIN_PASSWORD"),
			AdminPasswordSecret: envTrim("MINICLOUD_GOTIFY_ADMIN_PASSWORD_SECRET"),
			PublicURL:           envTrim("MINICLOUD_GOTIFY_PUBLIC_URL"),
		},
		Ntfy: NtfyConfig{
			HTTP:                HTTPOptions{BaseURL: envTrim("MINICLOUD_NTFY_BACKEND_URL"), CAPEM: []byte(envTrim("MINICLOUD_NTFY_CA_PEM")), CAFile: envTrim("MINICLOUD_NTFY_CA_FILE")},
			AdminUser:           envTrim("MINICLOUD_NTFY_ADMIN_USER"),
			AdminPassword:       envSecret("MINICLOUD_NTFY_ADMIN_PASSWORD"),
			AdminPasswordSecret: envTrim("MINICLOUD_NTFY_ADMIN_PASSWORD_SECRET"),
			PublicURL:           envTrim("MINICLOUD_NTFY_PUBLIC_URL"),
		},
		VPN: VPNConfig{
			HTTP:            HTTPOptions{BaseURL: envTrim("MINICLOUD_VPN_BACKEND_URL"), BearerToken: envSecret("MINICLOUD_VPN_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_VPN_CA_PEM")), CAFile: envTrim("MINICLOUD_VPN_CA_FILE")},
			Endpoint:        envTrim("MINICLOUD_VPN_ENDPOINT"),
			ServerPublicKey: envTrim("MINICLOUD_VPN_SERVER_PUBLIC_KEY"),
			DNS:             envCSV("MINICLOUD_VPN_DNS"),
			AllowedIPs:      envCSV("MINICLOUD_VPN_ALLOWED_IPS"),
		},
	}
	if n, ok := envBoolInt("MINICLOUD_MEET_MAX_PARTICIPANTS"); ok {
		cfg.Meet.MaxParticipantsLimit = n
	}
	if n, ok := envBoolInt("MINICLOUD_MEET_DEFAULT_MAX_PARTICIPANTS"); ok {
		cfg.Meet.DefaultMaxParticipants = n
	}
	if n, ok := envBoolInt("MINICLOUD_MEET_DEFAULT_DURATION_MINUTES"); ok && n > 0 {
		cfg.Meet.DefaultDuration = time.Duration(n) * time.Minute
	}
	if n, ok := envBoolInt("MINICLOUD_MEET_MAX_DURATION_MINUTES"); ok && n > 0 {
		cfg.Meet.MaxDuration = time.Duration(n) * time.Minute
	}
	if n, ok := envBoolInt("MINICLOUD_VPN_MAX_PEERS"); ok {
		cfg.VPN.MaxPeersPerUser = n
	}
	if n, ok := envBoolInt("MINICLOUD_VPN_KEEPALIVE"); ok {
		cfg.VPN.PersistentKeepalive = n
	}
	return cfg
}

// RuntimeFromEnv wires the shared-service adapters from the deployment
// environment. It returns (nil, nil) when no adapter is configured and
// propagates adapter configuration errors without exposing secrets.
func RuntimeFromEnv() (*Runtime, error) {
	rt, err := NewRuntime(RuntimeConfigFromEnv())
	if err != nil {
		return nil, err
	}
	if len(rt.ServiceIDs()) == 0 {
		return nil, nil
	}
	return rt, nil
}
