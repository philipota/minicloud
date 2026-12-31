package providers

import (
	"fmt"
)

// SecretEnvException documents a single audited env-only secret: a secret that
// must remain delivered through the Podman `type=env` path because the workload
// only reads it at startup or through a perpetual cache with no native reload,
// so a rotation requires a container restart.
type SecretEnvException struct {
	Provider        string
	Type            string
	Sidecar         string
	Env             string
	Reason          string
	RestartRequired bool
}

// envOnlyReason is the single rationale recorded for every allowlisted entry:
// the component cannot consume the secret from a projected file, so the value
// is injected only as an environment variable.
const envOnlyReason = "strictement env-only"

// secretEnvAllowlist returns the audited set of env-only secrets injected by
// simpleProvider providers, keyed by provider/type/ENV. Every entry is verified
// against the provider code that generates or injects it; no entry is invented.
// This is the source of truth for ValidateSecretEnvPolicy and mirrors
// docs/operations/secret-env-exceptions.md.
func secretEnvAllowlist() map[string]SecretEnvException {
	entries := []SecretEnvException{
		// Generated credentials (secretEnvNames) — legacy catalog.
		{Provider: "db", Type: "postgresql", Env: "POSTGRES_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "db", Type: "redis", Env: "VALKEY_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "messaging", Type: "mqtt", Env: "ARTEMIS_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "storage", Type: "s3", Env: "MINIO_ROOT_PASSWORD", Reason: envOnlyReason, RestartRequired: true},

		// Generated credentials (secretEnvNames) — canonical catalog.
		{Provider: "cache", Type: "valkey", Env: "VALKEY_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "messaging", Type: "eventbroker", Env: "ARTEMIS_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "messaging", Type: "broker", Env: "ARTEMIS_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "storage", Type: "drive", Env: "SYNCIN_AUTH_TOKEN_ACCESS_SECRET", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "storage", Type: "drive", Env: "SYNCIN_AUTH_TOKEN_REFRESH_SECRET", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "dev", Type: "git", Env: "FORGEJO__security__SECRET_KEY", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "network", Type: "vpn", Env: "INIT_PASSWORD", Reason: envOnlyReason, RestartRequired: true},

		// Provider prepare() additions to the main container SecretEnv.
		{Provider: "storage", Type: "drive", Env: "SYNCIN_MYSQL_URL", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "storage", Type: "drive", Env: "MINICLOUD_INTERNAL_ADMIN_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "dbstudio", Type: "studio", Env: "OIDC_CLIENT_SECRET", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "dbstudio", Type: "studio", Env: "GOVERNANCE_POSTGRES_URL", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "dbstudio", Type: "studio", Env: "STORAGE_POSTGRES_URL", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "dbstudio", Type: "studio", Env: "STORAGE_ENCRYPTION_KEY", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "dbstudio", Type: "studio", Env: "JWT_SECRET", Reason: envOnlyReason, RestartRequired: true},

		// User-declared vault-referenced env names (spec.secrets[].env). These
		// never enter generatedEnv, so ValidateSecretEnvPolicy does not police
		// them; they are inventoried here only for completeness. Their fixed
		// names are instead constrained by the caller-facing code (office
		// requires exactly JWT_SECRET via parseOfficeSpec; drive rewrites them
		// via withSyncInSecrets), not by this guard.
		{Provider: "office", Type: "eurooffice", Env: "JWT_SECRET", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "storage", Type: "drive", Env: "SYNCIN_AUTH_OIDC_CLIENTSECRET", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "storage", Type: "drive", Env: "SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_SECRET", Reason: envOnlyReason, RestartRequired: true},
	}

	allow := make(map[string]SecretEnvException, len(entries))
	for _, e := range entries {
		allow[e.Provider+"/"+e.Type+"/"+e.Env] = e
	}
	return allow
}

// ValidateSecretEnvPolicy rejects any env-only secret whose name is not in the
// provider allowlist. The error names only the offending environment variable,
// never its value, so secret material can never leak through logs, audit or
// error output.
func ValidateSecretEnvPolicy(provider, typ string, env map[string]string) error {
	allow := secretEnvAllowlist()
	for name := range env {
		if _, ok := allow[provider+"/"+typ+"/"+name]; !ok {
			return fmt.Errorf("secrets env-only non allowlisté: %s", name)
		}
	}
	return nil
}

// platformSecretEnvAllowlist returns the audited set of env-only secrets for the
// embedded platform managers (Chat/Meet/VPN), keyed by component/ENV. Like the
// provider allowlist, every entry is verified against the platform spec code.
func platformSecretEnvAllowlist() map[string]SecretEnvException {
	entries := []SecretEnvException{
		// Chat (Snikket) — app + snikket/portal sidecars.
		{Provider: "chat", Type: "app", Env: "CHAT_BACKEND_TOKEN", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "chat", Type: "app", Env: "CHAT_ADMIN_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "chat", Type: "app", Env: "CHAT_SSO_TOKEN", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "chat", Type: "snikket", Env: "MINICLOUD_SSO_TOKEN", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "chat", Type: "portal", Env: "SNIKKET_WEB_SECRET_KEY", Reason: envOnlyReason, RestartRequired: true},

		// Meet (Jitsi) — app + prosody/jicofo/jvb sidecars. JICOFO_AUTH_PASSWORD
		// and JVB_AUTH_PASSWORD are shared by prosody and their own sidecars.
		{Provider: "meet", Type: "app", Env: "MEET_BACKEND_TOKEN", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "meet", Type: "app", Env: "MEET_INTERNAL_TOKEN", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "meet", Type: "prosody", Env: "JWT_APP_SECRET", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "meet", Type: "prosody", Env: "JICOFO_AUTH_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "meet", Type: "prosody", Env: "JVB_AUTH_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "meet", Type: "prosody", Env: "MINICLOUD_MEET_INTERNAL_TOKEN", Reason: envOnlyReason, RestartRequired: true},
		{Provider: "meet", Type: "prosody", Env: "XMPP_CONFIGURATION", Reason: envOnlyReason, RestartRequired: true},

		// VPN (wg-easy) — app.
		{Provider: "vpn", Type: "app", Env: "VPN_BACKEND_TOKEN", Reason: envOnlyReason, RestartRequired: true},
	}

	allow := make(map[string]SecretEnvException, len(entries))
	for _, e := range entries {
		allow[e.Provider+"/"+e.Env] = e
	}
	return allow
}

// ValidatePlatformSecretEnv rejects any env-only secret injected by an embedded
// platform manager whose name is not in the platform allowlist. The error names
// only the offending environment variable, never its value.
func ValidatePlatformSecretEnv(component string, env map[string]string) error {
	allow := platformSecretEnvAllowlist()
	for name := range env {
		if _, ok := allow[component+"/"+name]; !ok {
			return fmt.Errorf("secrets env-only non allowlisté: %s", name)
		}
	}
	return nil
}

// sidecarSecretEnvAllowlist returns the audited set of env-only secrets injected
// by a provider into a sidecar SecretEnv, keyed by provider/type/sidecar/ENV.
// ValidateSecretEnvPolicy only covers the main container (secretEnvNames plus
// prepare() additions); sidecar SecretEnv maps are a distinct injection surface
// and must be policed separately so a new sidecar env secret cannot slip in.
func sidecarSecretEnvAllowlist() map[string]SecretEnvException {
	entries := []SecretEnvException{
		// storage/drive embeds a MariaDB sidecar ("db") whose entrypoint reads
		// MARIADB_ROOT_PASSWORD only from the environment at startup; it cannot
		// consume a projected file.
		{Provider: "storage", Type: "drive", Sidecar: "db", Env: "MARIADB_ROOT_PASSWORD", Reason: envOnlyReason, RestartRequired: true},
	}

	allow := make(map[string]SecretEnvException, len(entries))
	for _, e := range entries {
		allow[e.Provider+"/"+e.Type+"/"+e.Sidecar+"/"+e.Env] = e
	}
	return allow
}

// ValidateSidecarSecretEnvPolicy rejects any env-only secret injected by a
// provider sidecar whose name is not in the sidecar allowlist. Like the main
// container policy, the error names only the offending environment variable,
// never its value.
func ValidateSidecarSecretEnvPolicy(provider, typ, sidecar string, env map[string]string) error {
	allow := sidecarSecretEnvAllowlist()
	for name := range env {
		if _, ok := allow[provider+"/"+typ+"/"+sidecar+"/"+name]; !ok {
			return fmt.Errorf("secrets env-only non allowlisté: %s", name)
		}
	}
	return nil
}
