package meetbackend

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

// TestMeetPlatformEnvOnlySecretsNoFileSecret pins the Meet backend contract:
// every Jitsi credential stays on the Podman type=env path (SecretEnv) and no
// file secret is delivered through the deprecated FileMount.Secret path.
func TestMeetPlatformEnvOnlySecretsNoFileSecret(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	creds := PlatformSecrets{
		JWTSecret:      "jwt-secret",
		BackendToken:   "backend-token",
		InternalToken:  "internal-token",
		JicofoPassword: "jicofo-password",
		JVBPassword:    "jvb-password",
	}
	spec := PlatformContainerSpec(uid, creds, PlatformConfig{})

	if spec.SecretEnv["MEET_BACKEND_TOKEN"] != "backend-token" ||
		spec.SecretEnv["MEET_INTERNAL_TOKEN"] != "internal-token" {
		t.Fatalf("meet app env-only secrets missing: %v", spec.SecretEnv)
	}
	assertNoFileMountSecrets(t, spec.Files)
	for _, sc := range spec.Sidecars {
		assertNoFileMountSecrets(t, sc.Files)
	}
	if len(spec.SecretBindings) != 0 {
		t.Fatalf("meet must not declare file bindings (env-only): %+v", spec.SecretBindings)
	}
	for _, sc := range spec.Sidecars {
		if len(sc.SecretBindings) != 0 {
			t.Fatalf("meet sidecar %s must not declare file bindings (env-only): %+v", sc.Name, sc.SecretBindings)
		}
	}
	// Jitsi component credentials stay env-only.
	byName := map[string]cloudruntime.Sidecar{}
	for _, sc := range spec.Sidecars {
		byName[sc.Name] = sc
	}
	if byName["prosody"].SecretEnv["JWT_APP_SECRET"] != "jwt-secret" {
		t.Fatalf("prosody JWT secret env missing: %v", byName["prosody"].SecretEnv)
	}
	if byName["jicofo"].SecretEnv["JICOFO_AUTH_PASSWORD"] != "jicofo-password" {
		t.Fatalf("jicofo password env missing: %v", byName["jicofo"].SecretEnv)
	}
	if byName["jvb"].SecretEnv["JVB_AUTH_PASSWORD"] != "jvb-password" {
		t.Fatalf("jvb password env missing: %v", byName["jvb"].SecretEnv)
	}
}
