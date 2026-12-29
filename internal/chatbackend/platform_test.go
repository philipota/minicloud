package chatbackend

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

func TestPlatformContainerSpecUsesOfficialSnikketStackAndInternalTLS(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	spec := PlatformContainerSpec(uid, "backend-token", "admin-secret", "portal-secret", PlatformConfig{})
	if spec.ResourceUID != uid || spec.Image != images.SnikketServerStable {
		t.Fatalf("spec id/image=%s %s", spec.ResourceUID, spec.Image)
	}
	if spec.Tenant != "global" || spec.ServiceType != "saas" || spec.Service != "chat" || spec.Instance != "backend" {
		t.Fatalf("deployment metadata=%q/%q/%q/%q", spec.Tenant, spec.ServiceType, spec.Service, spec.Instance)
	}
	if spec.MountSidecarBinary != PlatformSidecarBinaryPath || len(spec.Command) != 2 || spec.Command[1] != "chat-backend" {
		t.Fatalf("sidecar binary mount/command=%+v", spec)
	}
	if spec.DisableIdentitySidecar || spec.NativeTLS {
		t.Fatalf("MSI sidecar and TLS sidecar must stay enabled: %+v", spec)
	}
	if spec.SecretEnv["CHAT_BACKEND_TOKEN"] != "backend-token" || spec.SecretEnv["CHAT_ADMIN_PASSWORD"] != "admin-secret" {
		t.Fatalf("secret env=%v", spec.SecretEnv)
	}
	if spec.Env["CHAT_DOMAIN"] != "chat.minicloud.ar-philipot.fr" || spec.Env["CHAT_PUBLIC_URL"] != "https://chat.minicloud.ar-philipot.fr" ||
		spec.Env["CHAT_PORTAL_URL"] != "https://chat.minicloud.ar-philipot.fr" ||
		spec.Env["CHAT_WEBSOCKET_URL"] != "wss://chat.minicloud.ar-philipot.fr/xmpp-websocket" ||
		spec.Env["CHAT_BOSH_URL"] != "https://chat.minicloud.ar-philipot.fr/http-bind" ||
		spec.Env["CHAT_PROSODY_URL"] != "http://127.0.0.1:5280" ||
		spec.Env["CHAT_DATA_DIR"] != "/snikket/minicloud" || spec.Env["CHAT_CLIENT_PORT"] != "5223" {
		t.Fatalf("env=%v", spec.Env)
	}
	if len(spec.Ports) != 3 {
		t.Fatalf("ports=%+v", spec.Ports)
	}
	api, web, c2s := spec.Ports[0], spec.Ports[1], spec.Ports[2]
	if api.Name != "api" || api.ContainerPort != PlatformBackendContainerPort || api.HostPort != PlatformBackendHostPort || api.BindAddress != "127.0.0.1" || api.NoTLS {
		t.Fatalf("api port=%+v", api)
	}
	if web.Name != "web" || web.ContainerPort != PlatformWebContainerPort || web.HostPort != PlatformWebHostPort || web.BindAddress != "127.0.0.1" || web.NoTLS {
		t.Fatalf("web port=%+v", web)
	}
	if c2s.Name != "c2s" || c2s.ContainerPort != 5223 || c2s.HostPort != PlatformC2SHostPort || c2s.BindAddress != "127.0.0.1" || !c2s.NoTLS || c2s.Protocol != "tcp" {
		t.Fatalf("c2s port=%+v", c2s)
	}
	if len(spec.Volumes) != 2 || spec.Volumes[0].Name != "data" || spec.Volumes[0].ContainerPath != "/snikket" ||
		spec.Volumes[1].Name != "certs" || spec.Volumes[1].ContainerPath != "/etc/prosody/certs" {
		t.Fatalf("volumes=%+v", spec.Volumes)
	}
	if len(spec.Sidecars) != 3 {
		t.Fatalf("sidecars=%+v", spec.Sidecars)
	}
	snikket, portal, proxy := spec.Sidecars[0], spec.Sidecars[1], spec.Sidecars[2]
	if snikket.Name != "snikket" || snikket.Image != images.SnikketServerStable || snikket.User != "0:0" {
		t.Fatalf("snikket sidecar=%+v", snikket)
	}
	for _, cap := range []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_SETUID", "CAP_SETGID"} {
		found := false
		for _, got := range snikket.Capabilities {
			if got == cap {
				found = true
			}
		}
		if !found {
			t.Fatalf("snikket sidecar missing capability %s: %v", cap, snikket.Capabilities)
		}
	}
	if snikket.Env["SNIKKET_DOMAIN"] != "chat.minicloud.ar-philipot.fr" || snikket.Env["SNIKKET_TWEAK_TURNSERVER"] != "0" {
		t.Fatalf("snikket env=%v", snikket.Env)
	}
	certDir := "/snikket/letsencrypt/live/chat.minicloud.ar-philipot.fr"
	foundFull, foundKey := false, false
	for _, f := range snikket.Files {
		switch f.Path {
		case certDir + "/fullchain.pem":
			foundFull = strings.Contains(f.Content, "BEGIN CERTIFICATE")
		case certDir + "/privkey.pem":
			foundKey = strings.Contains(f.Content, "BEGIN PRIVATE KEY")
		}
	}
	if !foundFull || !foundKey {
		t.Fatalf("Snikket certificate files missing: full=%v key=%v files=%+v", foundFull, foundKey, snikket.Files)
	}
	if len(snikket.Volumes) != 2 || snikket.Volumes[0].ContainerPath != "/snikket" || snikket.Volumes[1].ContainerPath != "/etc/prosody/certs" {
		t.Fatalf("snikket volumes=%+v", snikket.Volumes)
	}

	if portal.Name != "portal" || portal.Image != images.SnikketWebPortalStable || portal.SecretEnv["SNIKKET_WEB_SECRET_KEY"] != "portal-secret" {
		t.Fatalf("portal sidecar=%+v", portal)
	}
	if portal.Env["SNIKKET_WEB_PROSODY_ENDPOINT"] != "http://127.0.0.1:5280/" ||
		portal.Env["SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_INTERFACE"] != "127.0.0.1" ||
		portal.Env["SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_PORT"] != "5765" {
		t.Fatalf("portal env=%v", portal.Env)
	}

	if proxy.Name != "proxy" || proxy.Image != images.SnikketWebProxyStable || proxy.User != "0:0" {
		t.Fatalf("proxy sidecar=%+v", proxy)
	}
	if proxy.Env["SNIKKET_TWEAK_HTTP_PORT"] != "8080" || proxy.Env["SNIKKET_TWEAK_INTERNAL_HTTP_PORT"] != "5280" ||
		proxy.Env["SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_PORT"] != "5765" {
		t.Fatalf("proxy env=%v", proxy.Env)
	}
	foundTemplate := false
	for _, f := range proxy.Files {
		if f.Path == "/etc/nginx/templates/startup" {
			foundTemplate = strings.Contains(f.Content, "@portal") &&
				strings.Contains(f.Content, "location /admin_api") &&
				strings.Contains(f.Content, "location /http-bind") &&
				strings.Contains(f.Content, "location /xmpp-websocket") &&
				strings.Contains(f.Content, "location /upload") &&
				strings.Contains(f.Content, "groups.${SNIKKET_DOMAIN_ASCII}") &&
				strings.Contains(f.Content, "share.${SNIKKET_DOMAIN_ASCII}")
		}
	}
	if !foundTemplate {
		t.Fatalf("proxy startup template missing: %+v", proxy.Files)
	}
}

func TestPlatformManagerDeploysOnceAndPersistsUUIDWithoutSecrets(t *testing.T) {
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
	if result.PodName != "minicloud-saas-global-chat-backend-"+result.ResourceUID[:8]+"-pod" {
		t.Fatalf("pod name=%q", result.PodName)
	}
	if result.BackendURL != "https://127.0.0.1:18091" || result.WebTarget != "https://127.0.0.1:18092" ||
		result.C2STargetPort != 18093 ||
		result.Domain != "chat.minicloud.ar-philipot.fr" || result.PublicURL != "https://chat.minicloud.ar-philipot.fr" ||
		result.PortalURL != "https://chat.minicloud.ar-philipot.fr" ||
		result.BearerToken == "" || !strings.HasSuffix(result.CAFile, "pki/trust-bundle.pem") {
		t.Fatalf("backend connection=%+v", result)
	}
	if result.WebSocketURL != "wss://chat.minicloud.ar-philipot.fr/xmpp-websocket" ||
		result.BOSHURL != "https://chat.minicloud.ar-philipot.fr/http-bind" {
		t.Fatalf("websocket/bosh=%q/%q", result.WebSocketURL, result.BOSHURL)
	}
	if len(rt.ensure) != 1 {
		t.Fatalf("ensure calls=%d", len(rt.ensure))
	}
	spec := rt.ensure[0]
	if spec.ResourceUID != result.ResourceUID || spec.SecretEnv["CHAT_BACKEND_TOKEN"] != result.BearerToken ||
		spec.SecretEnv["CHAT_ADMIN_PASSWORD"] == "" {
		t.Fatalf("deployed spec mismatch")
	}
	if len(secrets.values) != 3 {
		t.Fatalf("secrets stored=%d want 3", len(secrets.values))
	}
	stateFile := filepath.Join(stateDir, "platform-chat.json")
	info, err := os.Stat(stateFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file mode/err=%v/%v", info, err)
	}
	rawState, _ := os.ReadFile(stateFile)
	var persisted map[string]any
	if err := json.Unmarshal(rawState, &persisted); err != nil || persisted["resourceUid"] != result.ResourceUID {
		t.Fatalf("state=%s", rawState)
	}
	for _, secret := range secrets.values {
		if strings.Contains(string(rawState), string(secret)) {
			t.Fatal("secret persisted in platform state")
		}
	}

	again, err := mgr.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Skipped || again.Deployed || len(rt.ensure) != 1 || again.ResourceUID != result.ResourceUID {
		t.Fatalf("second ensure=%+v ensure_calls=%d", again, len(rt.ensure))
	}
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
	rt.observe = cloudruntime.ObservedState{Running: false}
	restarted, err := fresh.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.Skipped || !restarted.Deployed || len(rt.ensure) != 2 {
		t.Fatalf("restart ensure=%+v calls=%d", restarted, len(rt.ensure))
	}
}

func TestPlatformManagerValidatesConfigAndDeletesPreviousPod(t *testing.T) {
	if _, err := NewPlatformManager(PlatformConfig{Secrets: newFakePlatformSecrets(), StateDir: t.TempDir()}); err == nil {
		t.Fatal("nil runtime accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, StateDir: t.TempDir()}); err == nil {
		t.Fatal("nil secrets accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets()}); err == nil {
		t.Fatal("empty state dir accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets(), StateDir: t.TempDir(), Domain: "bad domain"}); err == nil {
		t.Fatal("invalid domain accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets(), StateDir: t.TempDir(), ResourceUID: "../bad"}); err == nil {
		t.Fatal("invalid resource UID accepted")
	}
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
