package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/chatbackend"
	"github.com/philipota/minicloud/internal/meetbackend"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/vpnbackend"
)

// TestPlatformPodsDisableDormantIdentitySidecar pins the dormant-MSI cleanup:
// the embedded Chat/Meet/VPN platform pods are env-only (bearer tokens) and
// carry neither a managed identity nor file projection, so the pod-local MSI
// sidecar must be disabled rather than left running with no identity.
func TestPlatformPodsDisableDormantIdentitySidecar(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	vpnToken := "vpn-bearer-token"
	chatBackend, chatAdmin, chatPortal, chatSSO := "chat-backend-token", "chat-admin-password", "chat-portal-secret", "chat-sso-token"
	meetCreds := meetbackend.PlatformSecrets{
		JWTSecret: "meet-jwt-secret", BackendToken: "meet-backend-token", InternalToken: "meet-internal-token",
		JicofoPassword: "meet-jicofo-password", JVBPassword: "meet-jvb-password",
	}
	specs := []struct {
		name   string
		spec   cloudruntime.ServiceSpec
		secret string
	}{
		{"vpn", vpnbackend.PlatformContainerSpec(uid, vpnToken, vpnbackend.PlatformConfig{}), vpnToken},
		{"chat", chatbackend.PlatformContainerSpec(uid, chatBackend, chatAdmin, chatPortal, chatSSO, chatbackend.PlatformConfig{}), chatBackend},
		{"meet", meetbackend.PlatformContainerSpec(uid, meetCreds, meetbackend.PlatformConfig{PublicURL: "https://meet.minicloud.ar-philipot.fr"}), meetCreds.BackendToken},
	}
	for _, tc := range specs {
		t.Run(tc.name, func(t *testing.T) {
			if !tc.spec.DisableIdentitySidecar {
				t.Fatalf("platform pod must disable the dormant MSI sidecar (no identity, no projection)")
			}
			if len(tc.spec.SecretBindings) != 0 || tc.spec.SecretProjection != nil {
				t.Fatalf("env-only platform pod must not declare file projection: bindings=%v projection=%v", tc.spec.SecretBindings, tc.spec.SecretProjection)
			}
			// The application container receives no managed-identity material.
			for _, f := range tc.spec.Files {
				if strings.Contains(f.Path, "/run/minicloud/msi") {
					t.Fatalf("app must not mount identity cert path: %s", f.Path)
				}
			}
			for _, sc := range tc.spec.Sidecars {
				for _, f := range sc.Files {
					if f.Secret {
						t.Fatalf("sidecar %s must not use FileMount.Secret (projection only): %s", sc.Name, f.Path)
					}
				}
			}
			// SecretEnv values are `json:"-"` and never leak into a serialized
			// spec (resource.json / logs).
			raw, err := json.Marshal(tc.spec)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), tc.secret) {
				t.Fatalf("secret value leaked into serialized platform spec")
			}
		})
	}
}

// TestPlatformSecretRefsAreKeyVaultRefs pins that platform bootstrap secrets
// are stored under canonical KeyVault references, never literal values in the
// spec.
func TestPlatformSecretRefsAreKeyVaultRefs(t *testing.T) {
	refs := []string{
		vpnbackend.PlatformSecretRef,
		chatbackend.PlatformSecretRef,
		chatbackend.PlatformPortalSecretRef,
		chatbackend.PlatformAdminSecretRef,
		chatbackend.PlatformSSOSecretRef,
		meetbackend.PlatformSecretRef,
		meetbackend.PlatformJWTSecretRef,
		meetbackend.PlatformInternalTokenRef,
		meetbackend.PlatformJicofoPasswordRef,
		meetbackend.PlatformJVBPasswordRef,
	}
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "secret://platform/") {
			t.Fatalf("platform secret ref must be a KeyVault reference: %q", ref)
		}
	}
}
