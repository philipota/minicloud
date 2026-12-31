package vpnbackend

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/version"
)

type fakePlatformRuntime struct {
	mu      sync.Mutex
	ensure  []cloudruntime.ServiceSpec
	deletes []string
	observe cloudruntime.ObservedState
}

func (f *fakePlatformRuntime) Ensure(_ context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensure = append(f.ensure, spec)
	return cloudruntime.ObservedState{Running: true}, nil
}

func (f *fakePlatformRuntime) Observe(_ context.Context, _ string) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observe, nil
}

func (f *fakePlatformRuntime) Delete(_ context.Context, uid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, uid)
	return nil
}
func (f *fakePlatformRuntime) Logs(_ context.Context, _ string, _ int) ([]string, error) {
	return nil, nil
}

type fakePlatformSecrets struct {
	values map[string][]byte
}

func newFakePlatformSecrets() *fakePlatformSecrets {
	return &fakePlatformSecrets{values: map[string][]byte{}}
}

func (f *fakePlatformSecrets) Put(_ context.Context, _, _, ref string, plaintext []byte) (domain.Secret, error) {
	if _, ok := f.values[ref]; ok {
		return domain.Secret{}, store.ErrConflict
	}
	f.values[ref] = append([]byte(nil), plaintext...)
	return domain.Secret{}, nil
}

func (f *fakePlatformSecrets) Reveal(_ context.Context, _, ref string) ([]byte, error) {
	value, ok := f.values[ref]
	if !ok {
		return nil, store.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (f *fakePlatformSecrets) Rotate(_ context.Context, _, ref string, plaintext []byte) (domain.Secret, error) {
	f.values[ref] = append([]byte(nil), plaintext...)
	return domain.Secret{}, nil
}

func (f *fakePlatformSecrets) Delete(_ context.Context, _, ref string) error {
	delete(f.values, ref)
	return nil
}

func TestPlatformContainerSpecUsesStandardPodSidecarsAndUUID(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	spec := PlatformContainerSpec(uid, "backend-token", PlatformConfig{})
	if spec.ResourceUID != uid || spec.Image != images.WGEasy15 {
		t.Fatalf("spec id/image=%s %s", spec.ResourceUID, spec.Image)
	}
	if spec.Tenant != "global" || spec.ServiceType != "saas" || spec.Service != "vpn" || spec.Instance != "backend" {
		t.Fatalf("deployment metadata=%q/%q/%q/%q", spec.Tenant, spec.ServiceType, spec.Service, spec.Instance)
	}
	if spec.MountSidecarBinary != PlatformSidecarBinaryPath || len(spec.Command) != 2 || spec.Command[1] != "vpn-backend" {
		t.Fatalf("sidecar binary mount/command=%+v", spec)
	}
	if !spec.DisableIdentitySidecar || spec.NativeTLS {
		t.Fatalf("dormant MSI sidecar must be disabled while the TLS sidecar stays enabled: %+v", spec)
	}
	if spec.SecretEnv["VPN_BACKEND_TOKEN"] != "backend-token" {
		t.Fatalf("missing backend token secret env")
	}
	if len(spec.Capabilities) != 2 || spec.Capabilities[0] != "CAP_NET_ADMIN" || spec.Capabilities[1] != "CAP_NET_RAW" {
		t.Fatalf("capabilities=%v", spec.Capabilities)
	}
	if len(spec.Ports) != 2 {
		t.Fatalf("ports=%+v", spec.Ports)
	}
	wg, api := spec.Ports[0], spec.Ports[1]
	if wg.Name != "wireguard" || wg.ContainerPort != 51820 || wg.HostPort != 51820 || wg.Protocol != "udp" || !wg.NoTLS || wg.BindAddress != "0.0.0.0" {
		t.Fatalf("wireguard port=%+v", wg)
	}
	if api.Name != "api" || api.ContainerPort != 18090 || api.HostPort != 18090 || api.Protocol != "tcp" || api.NoTLS || api.BindAddress != "127.0.0.1" {
		t.Fatalf("api port=%+v", api)
	}
	if len(spec.Volumes) != 1 || spec.Volumes[0].Name != "data" || spec.Volumes[0].ContainerPath != "/data" {
		t.Fatalf("volumes=%+v", spec.Volumes)
	}
}

func TestPlatformManagerDeploysOnceAndPersistsUUID(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	rt := &fakePlatformRuntime{observe: cloudruntime.ObservedState{Running: true}}
	secrets := newFakePlatformSecrets()
	mgr, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	result, err := mgr.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Deployed || result.Skipped || !platformUIDRE.MatchString(result.ResourceUID) {
		t.Fatalf("result=%+v", result)
	}
	if result.PodName != "minicloud-saas-global-vpn-backend-"+result.ResourceUID[:8]+"-pod" {
		t.Fatalf("pod name=%q", result.PodName)
	}
	if result.BackendURL != "https://127.0.0.1:18090" || result.BearerToken == "" || !strings.HasSuffix(result.CAFile, "pki/trust-bundle.pem") {
		t.Fatalf("backend connection=%+v", result)
	}
	if len(rt.ensure) != 1 {
		t.Fatalf("ensure calls=%d", len(rt.ensure))
	}
	spec := rt.ensure[0]
	if spec.ResourceUID != result.ResourceUID || spec.SecretEnv["VPN_BACKEND_TOKEN"] != result.BearerToken {
		t.Fatalf("deployed spec mismatch")
	}
	stateFile := filepath.Join(stateDir, "platform-vpn.json")
	info, err := os.Stat(stateFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file mode/err=%v/%v", info, err)
	}
	rawState, _ := os.ReadFile(stateFile)
	var persisted map[string]any
	if err := json.Unmarshal(rawState, &persisted); err != nil || persisted["resourceUid"] != result.ResourceUID {
		t.Fatalf("state=%s", rawState)
	}
	if strings.Contains(string(rawState), result.BearerToken) {
		t.Fatal("bearer token persisted in state file")
	}

	// Second Ensure with same spec and running workload is a no-op.
	again, err := mgr.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Skipped || again.Deployed || len(rt.ensure) != 1 || again.ResourceUID != result.ResourceUID {
		t.Fatalf("second ensure=%+v ensure_calls=%d", again, len(rt.ensure))
	}
	// A fresh manager reloads the same UUID/token and skips deployment.
	fresh, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := fresh.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Skipped || reloaded.ResourceUID != result.ResourceUID || reloaded.BearerToken != result.BearerToken || len(rt.ensure) != 1 {
		t.Fatalf("fresh ensure=%+v calls=%d", reloaded, len(rt.ensure))
	}
	// If the workload stopped, Ensure redeploys it.
	rt.observe = cloudruntime.ObservedState{Running: false}
	restarted, err := fresh.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.Skipped || !restarted.Deployed || len(rt.ensure) != 2 {
		t.Fatalf("restart ensure=%+v calls=%d", restarted, len(rt.ensure))
	}
}

func TestPlatformManagerValidatesConfigAndResourceUID(t *testing.T) {
	if _, err := NewPlatformManager(PlatformConfig{Secrets: newFakePlatformSecrets(), StateDir: t.TempDir()}); err == nil {
		t.Fatal("nil runtime accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, StateDir: t.TempDir()}); err == nil {
		t.Fatal("nil secrets accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets()}); err == nil {
		t.Fatal("empty state dir accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets(), StateDir: t.TempDir(), ResourceUID: "../bad"}); err == nil {
		t.Fatal("invalid resource UID accepted")
	}
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	rt := &fakePlatformRuntime{observe: cloudruntime.ObservedState{Running: true}}
	mgr, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: newFakePlatformSecrets(), StateDir: t.TempDir(), ResourceUID: uid})
	if err != nil {
		t.Fatal(err)
	}
	result, err := mgr.Ensure(context.Background())
	if err != nil || result.ResourceUID != uid {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestPlatformManagerDeletesPreviousPodOnUIDChange(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	rt := &fakePlatformRuntime{observe: cloudruntime.ObservedState{Running: true}}
	firstUID := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	secondUID := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4e"
	mgr1, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: newFakePlatformSecrets(), StateDir: stateDir, ResourceUID: firstUID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr1.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	mgr2, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: newFakePlatformSecrets(), StateDir: stateDir, ResourceUID: secondUID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr2.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rt.deletes) != 1 || rt.deletes[0] != firstUID {
		t.Fatalf("deletes=%v want [%s]", rt.deletes, firstUID)
	}
	if len(rt.ensure) != 2 || rt.ensure[1].ResourceUID != secondUID {
		t.Fatalf("ensure=%+v", rt.ensure)
	}
}

func TestPlatformFingerprintTracksRuntimeVersion(t *testing.T) {
	prev := version.Version
	t.Cleanup(func() { version.Version = prev })
	spec := PlatformContainerSpec("0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d", "token", PlatformConfig{})
	version.Version = "1.0.0-test-a"
	first := platformFingerprint(spec, "token")
	version.Version = "1.0.0-test-b"
	second := platformFingerprint(spec, "token")
	if first == second {
		t.Fatal("vpn platform fingerprint did not change with runtime version")
	}
}
