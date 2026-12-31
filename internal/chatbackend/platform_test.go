package chatbackend

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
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

func TestPlatformContainerSpecUsesOfficialSnikketStackAndInternalTLS(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	spec := PlatformContainerSpec(uid, "backend-token", "admin-secret", "portal-secret", "sso-token", PlatformConfig{})
	if spec.ResourceUID != uid || spec.Image != images.SnikketServerStable {
		t.Fatalf("spec id/image=%s %s", spec.ResourceUID, spec.Image)
	}
	if spec.Tenant != "global" || spec.ServiceType != "saas" || spec.Service != "chat" || spec.Instance != "backend" {
		t.Fatalf("deployment metadata=%q/%q/%q/%q", spec.Tenant, spec.ServiceType, spec.Service, spec.Instance)
	}
	if spec.MountSidecarBinary != PlatformSidecarBinaryPath || len(spec.Command) != 2 || spec.Command[1] != "chat-backend" {
		t.Fatalf("sidecar binary mount/command=%+v", spec)
	}
	if !spec.DisableIdentitySidecar || spec.NativeTLS {
		t.Fatalf("dormant MSI sidecar must be disabled while the TLS sidecar stays enabled: %+v", spec)
	}
	if spec.SecretEnv["CHAT_BACKEND_TOKEN"] != "backend-token" || spec.SecretEnv["CHAT_ADMIN_PASSWORD"] != "admin-secret" || spec.SecretEnv["CHAT_SSO_TOKEN"] != "sso-token" {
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
	if len(spec.Ports) != 5 {
		t.Fatalf("ports=%+v", spec.Ports)
	}
	api, web, c2s, turn, relay := spec.Ports[0], spec.Ports[1], spec.Ports[2], spec.Ports[3], spec.Ports[4]
	if api.Name != "api" || api.ContainerPort != PlatformBackendContainerPort || api.HostPort != PlatformBackendHostPort || api.BindAddress != "127.0.0.1" || api.NoTLS {
		t.Fatalf("api port=%+v", api)
	}
	if web.Name != "web" || web.ContainerPort != PlatformWebContainerPort || web.HostPort != PlatformWebHostPort || web.BindAddress != "127.0.0.1" || web.NoTLS {
		t.Fatalf("web port=%+v", web)
	}
	if c2s.Name != "c2s" || c2s.ContainerPort != 5223 || c2s.HostPort != PlatformC2SHostPort || c2s.BindAddress != "127.0.0.1" || !c2s.NoTLS || c2s.Protocol != "tcp" {
		t.Fatalf("c2s port=%+v", c2s)
	}
	if turn.Name != "turn" || turn.ContainerPort != PlatformTURNContainerPort || turn.HostPort != PlatformTURNPlainHostPort ||
		turn.BindAddress != "127.0.0.1" || !turn.NoTLS || turn.Protocol != "tcp" {
		t.Fatalf("turn port=%+v", turn)
	}
	if relay.Name != "turn-relay" || relay.ContainerPort != PlatformTURNRelayMinPort || relay.ContainerPortEnd != PlatformTURNRelayMaxPort ||
		relay.HostPort != PlatformTURNRelayMinPort || relay.HostPortEnd != PlatformTURNRelayMaxPort ||
		relay.BindAddress != "0.0.0.0" || !relay.NoTLS || relay.Protocol != "udp" {
		t.Fatalf("turn relay port=%+v", relay)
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
	if snikket.Env["SNIKKET_DOMAIN"] != "chat.minicloud.ar-philipot.fr" ||
		snikket.Env["SNIKKET_TWEAK_TURNSERVER"] != "1" ||
		snikket.Env["SNIKKET_TWEAK_TURNSERVER_PORT"] != "3478" ||
		snikket.Env["SNIKKET_TWEAK_TURNSERVER_MIN_PORT"] != fmt.Sprintf("%d", PlatformTURNRelayMinPort) ||
		snikket.Env["SNIKKET_TWEAK_TURNSERVER_MAX_PORT"] != fmt.Sprintf("%d", PlatformTURNRelayMaxPort) {
		t.Fatalf("snikket env=%v", snikket.Env)
	}
	turnModule := false
	for _, f := range snikket.Files {
		if f.Path == PlatformTURNExternalModulePath && strings.Contains(f.Content, `type = "turns"`) &&
			strings.Contains(f.Content, `transport = "tcp"`) {
			turnModule = true
		}
	}
	if !turnModule {
		t.Fatalf("Snikket TURN-over-TLS Prosody module override missing: %+v", snikket.Files)
	}
	foundSSO := false
	for _, f := range snikket.Files {
		if f.Path == PlatformPortalSSOModulePath && strings.Contains(f.Content, `default_path = "/minicloud_sso"`) && strings.Contains(f.Content, `["POST /login"]`) && strings.Contains(f.Content, "create_authorization_code") {
			foundSSO = true
		}
	}
	if !foundSSO || snikket.SecretEnv["MINICLOUD_SSO_TOKEN"] != "sso-token" {
		t.Fatalf("Snikket portal SSO module/token missing: files=%+v secretEnv=%v", snikket.Files, snikket.SecretEnv)
	}
	foundSSOConfig := false
	for _, f := range snikket.Files {
		if f.Path == PlatformPortalSSOConfigPath && strings.Contains(f.Content, `VirtualHost (ENV_SNIKKET_DOMAIN)`) &&
			strings.Contains(f.Content, `modules_enabled:append { "minicloud_portal_sso" }`) &&
			strings.Contains(f.Content, `"SCRAM-SHA-1-PLUS"`) &&
			!strings.Contains(f.Content, "modules_enabled = modules_enabled or") {
			foundSSOConfig = true
		}
	}
	if !foundSSOConfig {
		t.Fatalf("Snikket portal SSO config must append inside the main VirtualHost without clobbering global modules: %+v", snikket.Files)
	}
	// The mounted Lua module must remain valid Lua.
	if luac, err := exec.LookPath("luac"); err == nil {
		tmp := filepath.Join(t.TempDir(), "mod_minicloud_portal_sso.lua")
		if err := os.WriteFile(tmp, []byte(platformPortalSSOModule), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(luac, "-p", tmp).CombinedOutput(); err != nil {
			t.Fatalf("Lua module syntax invalid: %v\n%s", err, out)
		}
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
	foundAdminBridge := false
	for _, f := range proxy.Files {
		if f.Path == "/etc/nginx/templates/startup" {
			foundTemplate = strings.Contains(f.Content, "@portal") &&
				strings.Contains(f.Content, "location /admin_api") &&
				strings.Contains(f.Content, "location /http-bind") &&
				strings.Contains(f.Content, "location /xmpp-websocket") &&
				strings.Contains(f.Content, "location /upload") &&
				strings.Contains(f.Content, "location = /minicloud-admin") &&
				strings.Contains(f.Content, "groups.${SNIKKET_DOMAIN_ASCII}") &&
				strings.Contains(f.Content, "share.${SNIKKET_DOMAIN_ASCII}")
		}
		if f.Path == platformAdminLoginFile {
			foundAdminBridge = strings.Contains(f.Content, "/login_result") &&
				strings.Contains(f.Content, "/admin/") &&
				strings.Contains(f.Content, "window.location.replace")
		}
	}
	if !foundTemplate || !foundAdminBridge {
		t.Fatalf("proxy startup template/admin bridge missing: %+v", proxy.Files)
	}
}

func TestPlatformFingerprintIncludesSidecarFileContentAndMetadata(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	certPEM := []byte("test-cert")
	keyPEM := []byte("test-key")
	spec := PlatformContainerSpec(uid, "backend-token", "admin-secret", "portal-secret", "sso-token", PlatformConfig{
		CertificatePEM: certPEM, PrivateKeyPEM: keyPEM,
	})
	fingerprint := func(s cloudruntime.ServiceSpec) string {
		return platformFingerprint(s, "backend-token", "admin-secret", "portal-secret", "sso-token", certPEM, keyPEM)
	}
	base := fingerprint(spec)

	// Changing only the proxy template content must change the fingerprint so
	// an existing running pod is redeployed with the new nginx configuration.
	changedTemplate := spec
	changedTemplate.Sidecars = append([]cloudruntime.Sidecar(nil), spec.Sidecars...)
	proxy := changedTemplate.Sidecars[2]
	proxy.Files = append([]cloudruntime.FileMount(nil), proxy.Files...)
	proxy.Files[0].Content = strings.Replace(proxy.Files[0].Content, "proxy_read_timeout 900s;", "proxy_read_timeout 600s;", 1)
	changedTemplate.Sidecars[2] = proxy
	if fingerprint(changedTemplate) == base {
		t.Fatal("proxy template content change did not change platform fingerprint")
	}

	// Secret/cert file metadata (mode) and content changes must also change it.
	changedMode := spec
	changedMode.Sidecars = append([]cloudruntime.Sidecar(nil), spec.Sidecars...)
	snikket := changedMode.Sidecars[0]
	snikket.Files = append([]cloudruntime.FileMount(nil), snikket.Files...)
	snikket.Files[1].Mode = 0o600
	changedMode.Sidecars[0] = snikket
	if fingerprint(changedMode) == base {
		t.Fatal("sidecar file mode change did not change platform fingerprint")
	}
	changedContent := changedMode
	changedContent.Sidecars = append([]cloudruntime.Sidecar(nil), changedMode.Sidecars...)
	snikket = changedContent.Sidecars[0]
	snikket.Files = append([]cloudruntime.FileMount(nil), snikket.Files...)
	snikket.Files[1].Content = "rotated-key"
	changedContent.Sidecars[0] = snikket
	if fingerprint(changedContent) == fingerprint(changedMode) {
		t.Fatal("sidecar file content change did not change platform fingerprint")
	}
}

func TestPlatformManagerRedeploysWhenFingerprintChanges(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	rt := &fakePlatformRuntime{observe: cloudruntime.ObservedState{Running: true}}
	secrets := newFakePlatformSecrets()
	mgr, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	first, err := mgr.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Deployed || len(rt.ensure) != 1 {
		t.Fatalf("first ensure=%+v calls=%d", first, len(rt.ensure))
	}
	state, _, err := mgr.loadState()
	if err != nil {
		t.Fatal(err)
	}
	state.Fingerprint = "stale-proxy-template-fingerprint"
	if err := mgr.saveState(state); err != nil {
		t.Fatal(err)
	}
	redeployed, err := mgr.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !redeployed.Deployed || redeployed.Skipped || len(rt.ensure) != 2 {
		t.Fatalf("fingerprint change ensure=%+v calls=%d", redeployed, len(rt.ensure))
	}
}

func TestPlatformManagerDeploysOnceAndPersistsUUIDWithoutSecrets(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	rt := &fakePlatformRuntime{observe: cloudruntime.ObservedState{Running: true}}
	secrets := newFakePlatformSecrets()
	mgr, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir, TURNInternalIP: "192.168.1.163"})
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
	if result.BackendURL != "https://127.0.0.1:18094" || result.WebTarget != "https://127.0.0.1:18092" ||
		result.C2STargetPort != 18093 || result.TURNTargetPort != PlatformTURNPlainHostPort ||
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
	if spec.Sidecars[0].Env["SNIKKET_TWEAK_TURNSERVER_INTERNAL_IP"] != "192.168.1.163" {
		t.Fatalf("TURN internal IP not propagated: %v", spec.Sidecars[0].Env)
	}
	if len(secrets.values) != 4 {
		t.Fatalf("secrets stored=%d want 4", len(secrets.values))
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
	fresh, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir, TURNInternalIP: "192.168.1.163"})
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

func TestPlatformFingerprintTracksRuntimeVersion(t *testing.T) {
	prev := version.Version
	t.Cleanup(func() { version.Version = prev })
	spec := PlatformContainerSpec("0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d", "backend-token", "admin-secret", "portal-secret", "sso-token", PlatformConfig{})
	version.Version = "1.0.0-test-a"
	first := platformFingerprint(spec, "backend-token", "admin-secret", "portal-secret", "sso-token", []byte("cert"), []byte("key"))
	version.Version = "1.0.0-test-b"
	second := platformFingerprint(spec, "backend-token", "admin-secret", "portal-secret", "sso-token", []byte("cert"), []byte("key"))
	if first == second {
		t.Fatal("platform fingerprint did not change with runtime version; embedded pods would keep stale systemd units")
	}
}
