package chatbackend

import (
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func assertNoFileMountSecrets(t *testing.T, files []cloudruntime.FileMount) {
	t.Helper()
	for _, f := range files {
		if f.Secret {
			t.Fatalf("file secret must not use FileMount.Secret; use SecretBinding: %+v", f)
		}
	}
}

// TestChatPlatformEnvOnlySecretsNoFileSecret pins the Chat backend contract:
// all platform secrets stay on the Podman type=env path (SecretEnv) and no
// file secret is delivered through the deprecated FileMount.Secret path.
func TestChatPlatformEnvOnlySecretsNoFileSecret(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	spec := PlatformContainerSpec(uid, "backend-token", "admin-secret", "portal-secret", "sso-token", PlatformConfig{})

	if spec.SecretEnv["CHAT_BACKEND_TOKEN"] != "backend-token" ||
		spec.SecretEnv["CHAT_ADMIN_PASSWORD"] != "admin-secret" ||
		spec.SecretEnv["CHAT_SSO_TOKEN"] != "sso-token" {
		t.Fatalf("chat env-only secrets missing: %v", spec.SecretEnv)
	}
	assertNoFileMountSecrets(t, spec.Files)
	for _, sc := range spec.Sidecars {
		assertNoFileMountSecrets(t, sc.Files)
	}
	if len(spec.SecretBindings) != 0 {
		t.Fatalf("chat must not declare file bindings (env-only): %+v", spec.SecretBindings)
	}
	for _, sc := range spec.Sidecars {
		if len(sc.SecretBindings) != 0 {
			t.Fatalf("chat sidecar %s must not declare file bindings (env-only): %+v", sc.Name, sc.SecretBindings)
		}
	}
	// The Snikket portal session secret stays env-only.
	if spec.Sidecars[1].SecretEnv["SNIKKET_WEB_SECRET_KEY"] != "portal-secret" {
		t.Fatalf("portal secret env missing: %v", spec.Sidecars[1].SecretEnv)
	}
	// The Snikket SSO token stays env-only in the server sidecar.
	if spec.Sidecars[0].SecretEnv["MINICLOUD_SSO_TOKEN"] != "sso-token" {
		t.Fatalf("snikket SSO token env missing: %v", spec.Sidecars[0].SecretEnv)
	}
}
