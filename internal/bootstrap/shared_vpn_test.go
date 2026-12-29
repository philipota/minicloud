package bootstrap

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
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
		spec.DisableIdentitySidecar || spec.NativeTLS {
		t.Fatalf("unexpected embedded VPN spec: %+v", spec)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "platform-vpn.json")); err != nil {
		t.Fatalf("missing platform state: %v", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(stateDir, "platform-vpn.json")); strings.Contains(string(raw), spec.SecretEnv["VPN_BACKEND_TOKEN"]) {
		t.Fatal("backend token leaked in platform state")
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
