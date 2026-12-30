package bootstrap

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/chatbackend"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	"github.com/philipota/minicloud/internal/meetbackend"
	"github.com/philipota/minicloud/internal/pki"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/vpnbackend"
)

type bootstrapFakeRuntime struct {
	specs []cloudruntime.ServiceSpec
}

func (f *bootstrapFakeRuntime) Ensure(_ context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.specs = append(f.specs, spec)
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *bootstrapFakeRuntime) Observe(_ context.Context, _ string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *bootstrapFakeRuntime) Delete(_ context.Context, _ string) error { return nil }
func (f *bootstrapFakeRuntime) Logs(_ context.Context, _ string, _ int) ([]string, error) {
	return nil, nil
}

type bootstrapFakeSecrets struct{ values map[string][]byte }

func (f *bootstrapFakeSecrets) Put(_ context.Context, _, _, ref string, plaintext []byte) (domain.Secret, error) {
	f.values[ref] = append([]byte(nil), plaintext...)
	return domain.Secret{}, nil
}
func (f *bootstrapFakeSecrets) Reveal(_ context.Context, _, ref string) ([]byte, error) {
	v, ok := f.values[ref]
	if !ok {
		return nil, store.ErrNotFound
	}
	return append([]byte(nil), v...), nil
}
func (f *bootstrapFakeSecrets) Rotate(_ context.Context, _, ref string, plaintext []byte) (domain.Secret, error) {
	return f.Put(context.Background(), "", "", ref, plaintext)
}
func (f *bootstrapFakeSecrets) Delete(_ context.Context, _, ref string) error {
	delete(f.values, ref)
	return nil
}

func TestOpenSharedServicesRuntimeDeploysEmbeddedVPNPod(t *testing.T) {
	clearBootstrapSharedServiceEnv(t)
	keyPair, err := sharedservices.GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	pkiMgr, err := pki.NewManager(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := pkiMgr.Ensure(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_VPN_EMBEDDED", "true")
	t.Setenv("MINICLOUD_VPN_RESOURCE_UID", "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d")
	t.Setenv("MINICLOUD_VPN_ENDPOINT", "vpn.example.test:51820")
	t.Setenv("MINICLOUD_VPN_SERVER_PUBLIC_KEY", keyPair.PublicKey)
	t.Setenv("MINICLOUD_VPN_DNS", "1.1.1.1")
	t.Setenv("MINICLOUD_VPN_ALLOWED_IPS", "0.0.0.0/0,::/0")
	rt := &bootstrapFakeRuntime{}
	secrets := &bootstrapFakeSecrets{values: map[string][]byte{}}
	runtime, err := openSharedServicesRuntime(context.Background(), stateDir, rt, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if runtime == nil || !runtime.Configured("vpn") {
		t.Fatalf("shared runtime=%+v", runtime)
	}
	if len(rt.specs) != 1 {
		t.Fatalf("deployed specs=%d", len(rt.specs))
	}
	spec := rt.specs[0]
	if spec.ResourceUID != "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d" ||
		spec.MountSidecarBinary != vpnbackend.PlatformSidecarBinaryPath ||
		spec.SecretEnv["VPN_BACKEND_TOKEN"] == "" ||
		!spec.DisableIdentitySidecar || spec.NativeTLS {
		t.Fatalf("unexpected embedded VPN spec: %+v", spec)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "platform-vpn.json")); err != nil {
		t.Fatalf("missing platform state: %v", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(stateDir, "platform-vpn.json")); strings.Contains(string(raw), spec.SecretEnv["VPN_BACKEND_TOKEN"]) {
		t.Fatal("backend token leaked in platform state")
	}
}

func TestOpenSharedServicesRuntimeDeploysEmbeddedChatPod(t *testing.T) {
	clearBootstrapSharedServiceEnv(t)
	stateDir := t.TempDir()
	pkiMgr, err := pki.NewManager(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := pkiMgr.Ensure(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_CHAT_EMBEDDED", "true")
	t.Setenv("MINICLOUD_CHAT_RESOURCE_UID", "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d")
	t.Setenv("MINICLOUD_CHAT_DOMAIN", "chat.example.test")
	t.Setenv("MINICLOUD_CHAT_PUBLIC_URL", "https://chat.example.test")
	rt := &bootstrapFakeRuntime{}
	secrets := &bootstrapFakeSecrets{values: map[string][]byte{}}
	runtime, err := openSharedServicesRuntime(context.Background(), stateDir, rt, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if runtime == nil || !runtime.Configured("chat") {
		t.Fatalf("shared runtime=%+v", runtime)
	}
	adapter, ok := runtime.Adapter("chat")
	if !ok {
		t.Fatal("chat adapter missing")
	}
	chatAdapter, ok := adapter.(*sharedservices.ChatAdapter)
	if !ok {
		t.Fatalf("chat adapter type=%T", adapter)
	}
	if chatAdapter.Domain() != "chat.example.test" || chatAdapter.PublicURL() != "https://chat.example.test" ||
		chatAdapter.PortalURL() != "https://chat.example.test" ||
		chatAdapter.WebTarget() != "https://127.0.0.1:18092" || chatAdapter.C2STargetPort() != 18093 {
		t.Fatalf("chat adapter metadata domain=%q public=%q portal=%q webTarget=%q c2s=%d", chatAdapter.Domain(), chatAdapter.PublicURL(), chatAdapter.PortalURL(), chatAdapter.WebTarget(), chatAdapter.C2STargetPort())
	}
	if len(rt.specs) != 1 {
		t.Fatalf("deployed specs=%d", len(rt.specs))
	}
	spec := rt.specs[0]
	if spec.ResourceUID != "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d" ||
		spec.MountSidecarBinary != chatbackend.PlatformSidecarBinaryPath ||
		spec.SecretEnv["CHAT_BACKEND_TOKEN"] == "" ||
		spec.SecretEnv["CHAT_ADMIN_PASSWORD"] == "" ||
		spec.SecretEnv["CHAT_SSO_TOKEN"] == "" ||
		!spec.DisableIdentitySidecar || spec.NativeTLS || spec.Image != images.SnikketServerStable {
		t.Fatalf("unexpected embedded Chat spec: %+v", spec)
	}
	if len(spec.Sidecars) != 3 || spec.Sidecars[0].Name != "snikket" || spec.Sidecars[1].Name != "portal" || spec.Sidecars[2].Name != "proxy" {
		t.Fatalf("chat sidecars=%+v", spec.Sidecars)
	}
	c2sFound := false
	for _, port := range spec.Ports {
		if port.Name == "c2s" && port.ContainerPort == 5223 && port.HostPort == chatbackend.PlatformC2SHostPort && port.NoTLS && port.BindAddress == "127.0.0.1" {
			c2sFound = true
		}
	}
	if !c2sFound {
		t.Fatalf("chat c2s internal port missing: %+v", spec.Ports)
	}
	rawState, err := os.ReadFile(filepath.Join(stateDir, "platform-chat.json"))
	if err != nil {
		t.Fatalf("missing platform state: %v", err)
	}
	for _, secret := range []string{spec.SecretEnv["CHAT_BACKEND_TOKEN"], spec.SecretEnv["CHAT_ADMIN_PASSWORD"], spec.Sidecars[1].SecretEnv["SNIKKET_WEB_SECRET_KEY"]} {
		if secret != "" && strings.Contains(string(rawState), secret) {
			t.Fatal("backend token or service secret leaked in platform state")
		}
	}
	if strings.Contains(string(rawState), "chat.example.test") {
		t.Fatal("platform state must only hold uid/fingerprint")
	}
}

func TestOpenSharedServicesRuntimeWithoutEmbeddedVPNUsesEnvOnly(t *testing.T) {
	clearBootstrapSharedServiceEnv(t)
	runtime, err := openSharedServicesRuntime(context.Background(), t.TempDir(), &bootstrapFakeRuntime{}, &bootstrapFakeSecrets{values: map[string][]byte{}})
	if err != nil {
		t.Fatal(err)
	}
	if runtime != nil {
		t.Fatalf("unexpected runtime=%+v", runtime)
	}
}

func TestOpenSharedServicesRuntimeDeploysEmbeddedMeetPod(t *testing.T) {
	clearBootstrapSharedServiceEnv(t)
	stateDir := t.TempDir()
	pkiMgr, err := pki.NewManager(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := pkiMgr.Ensure(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_MEET_EMBEDDED", "true")
	t.Setenv("MINICLOUD_MEET_RESOURCE_UID", "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d")
	t.Setenv("MINICLOUD_MEET_DOMAIN", "meet.minicloud.ar-philipot.fr")
	rt := &bootstrapFakeRuntime{}
	secrets := &bootstrapFakeSecrets{values: map[string][]byte{}}
	runtime, err := openSharedServicesRuntimeWithConfig(context.Background(), stateDir, rt, secrets, "https://minicloud.ar-philipot.fr", "203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	if runtime == nil || !runtime.Configured("meet") {
		t.Fatalf("shared runtime=%+v", runtime)
	}
	if len(rt.specs) != 1 {
		t.Fatalf("deployed specs=%d", len(rt.specs))
	}
	spec := rt.specs[0]
	if spec.ResourceUID != "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d" ||
		spec.MountSidecarBinary != meetbackend.PlatformSidecarBinaryPath ||
		spec.SecretEnv["MEET_BACKEND_TOKEN"] == "" || spec.SecretEnv["MEET_INTERNAL_TOKEN"] == "" ||
		!spec.DisableIdentitySidecar || spec.NativeTLS || len(spec.Sidecars) != 4 {
		t.Fatalf("unexpected embedded Meet spec: %+v", spec)
	}
	web := platformSidecar(spec, "web")
	if web.Env["PUBLIC_URL"] != "https://meet.minicloud.ar-philipot.fr" {
		t.Fatalf("web public url=%q", web.Env["PUBLIC_URL"])
	}
	jvb := platformSidecar(spec, "jvb")
	if jvb.Env["JVB_ADVERTISE_IPS"] != "203.0.113.10" {
		t.Fatalf("jvb advertise=%q", jvb.Env["JVB_ADVERTISE_IPS"])
	}
	if _, err := os.Stat(filepath.Join(stateDir, "platform-meet.json")); err != nil {
		t.Fatalf("missing platform meet state: %v", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(stateDir, "platform-meet.json")); strings.Contains(string(raw), spec.SecretEnv["MEET_BACKEND_TOKEN"]) || strings.Contains(string(raw), "jwt-secret") {
		t.Fatal("secret leaked in platform meet state")
	}
	if len(secrets.values) != 5 {
		t.Fatalf("platform secrets count=%d", len(secrets.values))
	}
}

func platformSidecar(spec cloudruntime.ServiceSpec, name string) cloudruntime.Sidecar {
	for _, sidecar := range spec.Sidecars {
		if sidecar.Name == name {
			return sidecar
		}
	}
	return cloudruntime.Sidecar{}
}

func TestOpenSharedServicesRuntimeRedeployPlatformPicksUpRotatedSecret(t *testing.T) {
	clearBootstrapSharedServiceEnv(t)
	keyPair, err := sharedservices.GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	pkiMgr, err := pki.NewManager(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := pkiMgr.Ensure(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_VPN_EMBEDDED", "true")
	t.Setenv("MINICLOUD_VPN_RESOURCE_UID", "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d")
	t.Setenv("MINICLOUD_VPN_ENDPOINT", "vpn.example.test:51820")
	t.Setenv("MINICLOUD_VPN_SERVER_PUBLIC_KEY", keyPair.PublicKey)
	t.Setenv("MINICLOUD_VPN_DNS", "1.1.1.1")
	t.Setenv("MINICLOUD_VPN_ALLOWED_IPS", "0.0.0.0/0,::/0")
	rt := &bootstrapFakeRuntime{}
	secrets := &bootstrapFakeSecrets{values: map[string][]byte{}}
	runtime, err := openSharedServicesRuntime(context.Background(), stateDir, rt, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if runtime == nil || !runtime.Configured("vpn") {
		t.Fatalf("shared runtime=%+v", runtime)
	}
	if len(rt.specs) != 1 {
		t.Fatalf("initial specs=%d", len(rt.specs))
	}
	// Rotate the platform VPN backend token, then redeploy: the pod must be
	// redeployed with the new SecretEnv value.
	if _, err := secrets.Rotate(context.Background(), "", vpnbackend.PlatformSecretRef, []byte("rotated-vpn-token")); err != nil {
		t.Fatal(err)
	}
	if err := runtime.RedeployPlatform(context.Background(), "vpn"); err != nil {
		t.Fatalf("redeploy: %v", err)
	}
	if len(rt.specs) != 2 {
		t.Fatalf("redeploy did not deploy a new spec: specs=%d", len(rt.specs))
	}
	if got := rt.specs[1].SecretEnv["VPN_BACKEND_TOKEN"]; got != "rotated-vpn-token" {
		t.Fatalf("redeployed spec token=%q want rotated-vpn-token", got)
	}
}

func TestOpenSharedServicesRuntimeRedeployPlatformFailsClosedForNonEmbedded(t *testing.T) {
	clearBootstrapSharedServiceEnv(t)
	rt := &bootstrapFakeRuntime{}
	secrets := &bootstrapFakeSecrets{values: map[string][]byte{}}
	// No embedded platform is enabled: RedeployPlatform must fail closed.
	if _, err := openSharedServicesRuntime(context.Background(), t.TempDir(), rt, secrets); err != nil {
		t.Fatal(err)
	}
	runtime, err := openSharedServicesRuntime(context.Background(), t.TempDir(), rt, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if runtime == nil {
		// No adapters configured at all: nil runtime also fails closed.
		return
	}
	if err := runtime.RedeployPlatform(context.Background(), "vpn"); err == nil {
		t.Fatal("expected RedeployPlatform to fail closed for non-embedded platform")
	}
}
