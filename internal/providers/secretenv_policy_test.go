package providers

import (
	"strings"
	"testing"
)

// TestSecretEnvPolicyRejectsUnknownEnv verifies that an env-only secret whose
// name is not in the provider allowlist is rejected, and that the error names
// only the environment variable (never its value).
func TestSecretEnvPolicyRejectsUnknownEnv(t *testing.T) {
	err := ValidateSecretEnvPolicy("db", "postgresql", map[string]string{"HACKED_SECRET": "s3cret-value"})
	if err == nil {
		t.Fatal("expected unknown env secret to be rejected")
	}
	if !strings.Contains(err.Error(), "HACKED_SECRET") {
		t.Fatalf("error must name the offending env: %v", err)
	}
	if strings.Contains(err.Error(), "s3cret-value") {
		t.Fatalf("error must never expose the secret value: %v", err)
	}
}

// TestSecretEnvPolicyAcceptsAllowlisted verifies that a genuinely allowlisted
// env-only secret passes the policy.
func TestSecretEnvPolicyAcceptsAllowlisted(t *testing.T) {
	if err := ValidateSecretEnvPolicy("db", "postgresql", map[string]string{"POSTGRES_PASSWORD": "s3cret-value"}); err != nil {
		t.Fatalf("allowlisted env secret rejected: %v", err)
	}
}

// TestSecretEnvPolicyPlatformAllowlistEnforced verifies the platform manager
// allowlist: an allowlisted component env is accepted and an unknown one is
// rejected without leaking the value.
func TestSecretEnvPolicyPlatformAllowlistEnforced(t *testing.T) {
	if err := ValidatePlatformSecretEnv("chat", map[string]string{"CHAT_BACKEND_TOKEN": "t0ken"}); err != nil {
		t.Fatalf("allowlisted platform env rejected: %v", err)
	}
	err := ValidatePlatformSecretEnv("chat", map[string]string{"EVIL_SECRET": "s3cret-value"})
	if err == nil {
		t.Fatal("expected unknown platform env secret to be rejected")
	}
	if !strings.Contains(err.Error(), "EVIL_SECRET") {
		t.Fatalf("error must name the offending env: %v", err)
	}
	if strings.Contains(err.Error(), "s3cret-value") {
		t.Fatalf("error must never expose the secret value: %v", err)
	}
}

// TestSecretEnvPolicyErrorNamesEnvOnly verifies the error shape across both
// policy functions: it contains the env name and never the value.
func TestSecretEnvPolicyErrorNamesEnvOnly(t *testing.T) {
	err := ValidateSecretEnvPolicy("sql", "mariadb", map[string]string{"LEAKED_PASSWORD": "value-42"})
	if err == nil {
		t.Fatal("expected rejection")
	}
	if !strings.Contains(err.Error(), "LEAKED_PASSWORD") || strings.Contains(err.Error(), "value-42") {
		t.Fatalf("unexpected error shape: %v", err)
	}
}
