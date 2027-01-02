package edge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
)

type fakeRuntime struct {
	mu        sync.Mutex
	ensures   int
	observes  int
	running   bool
	lastSpec  cloudruntime.ServiceSpec
	ensureErr error
	restarts  int
}

func (f *fakeRuntime) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensures++
	f.lastSpec = spec
	if f.ensureErr != nil {
		return cloudruntime.ObservedState{}, f.ensureErr
	}
	f.running = true
	return cloudruntime.ObservedState{Running: true, Unit: "minicloud-platform-edge-corvus.service"}, nil
}

func (f *fakeRuntime) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observes++
	return cloudruntime.ObservedState{Running: f.running}, nil
}

func (f *fakeRuntime) Restart(ctx context.Context, resourceUID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restarts++
	return nil
}

func (f *fakeRuntime) Delete(ctx context.Context, resourceUID string) error { return nil }
func (f *fakeRuntime) Logs(ctx context.Context, resourceUID string, lines int) ([]string, error) {
	return nil, nil
}

type fakeGateway struct {
	mu              sync.Mutex
	bootstrapCalls  int
	syncCalls       int
	healthCalls     int
	lastDesired     EdgeDesired
	bootstrapErr    error
	syncErr         error
	healthErr       error
	health          EdgeHealth
	notBootstrapped bool
	backupCalls     int
	backupData      []byte
	backupErr       error
	restoreCalls    int
	restoreData     []byte
	restoreErr      error
}

func (f *fakeGateway) Provider() string { return "fake-edge" }
func (f *fakeGateway) Bootstrap(ctx context.Context) (EdgeBootstrapResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bootstrapCalls++
	f.notBootstrapped = false
	return EdgeBootstrapResult{Provider: "fake-edge", TokenVerified: true}, f.bootstrapErr
}
func (f *fakeGateway) Sync(ctx context.Context, desired EdgeDesired) (EdgeSyncResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.syncCalls++
	f.lastDesired = desired
	if f.notBootstrapped {
		return EdgeSyncResult{}, ErrNotBootstrapped
	}
	return EdgeSyncResult{Provider: "fake-edge", Revision: desired.Revision, Routes: len(desired.Routes), Exceptions: len(desired.Exceptions), DeploymentID: 42}, f.syncErr
}
func (f *fakeGateway) Health(ctx context.Context) (EdgeHealth, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.healthCalls++
	h := f.health
	if h.Provider == "" {
		h = EdgeHealth{Provider: "fake-edge", Available: true, Version: "1.0.0", CheckedAt: time.Now().UTC()}
	}
	return h, f.healthErr
}
func (f *fakeGateway) Rollback(ctx context.Context, versionID int64) error { return nil }
func (f *fakeGateway) Backup(ctx context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.backupCalls++
	if f.backupErr != nil {
		return nil, f.backupErr
	}
	return append([]byte(nil), f.backupData...), nil
}

func (f *fakeGateway) Restore(ctx context.Context, archive []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restoreCalls++
	if f.restoreErr != nil {
		return f.restoreErr
	}
	f.restoreData = append([]byte(nil), archive...)
	return nil
}

func makeTestCorvusBackupArchive(t *testing.T, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	manifest := []byte(`{"format":1,"files":[{"path":"corvus.db"}]}`)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(manifest))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(manifest); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "corvus.db", Mode: 0o600, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testManagerConfig(t *testing.T) (ManagerConfig, *fakeRuntime, *fakeGateway, *store.Store) {
	t.Helper()
	secStore := newEdgeTestStore(t)
	sec := newTestSecretService(t)
	rt := &fakeRuntime{running: false}
	gw := &fakeGateway{notBootstrapped: true}
	cfg := ManagerConfig{
		Store: secStore.st, Secrets: sec, Runtime: rt, Adapter: gw,
		PublicURL: "https://minicloud.example.test", InternalDomain: "home.lab",
		InternalIngressListen: "127.0.0.1:18080", ACMEEmail: "admin@example.test",
		AdminEmail: "edge@example.test", TrustedProxies: []string{"10.0.0.0/8"},
	}
	return cfg, rt, gw, secStore.st
}

type hostLoopbackRuntime struct {
	*fakeRuntime
	host string
}

func (r hostLoopbackRuntime) HostLoopbackHost() string  { return r.host }
func (r hostLoopbackRuntime) PodHost(uid string) string { return "minicloud-" + uid + "-pod" }

func TestEdgeManagerDesiredUsesRootlessHostLoopbackUpstream(t *testing.T) {
	ctx := context.Background()
	cfg, rt, _, _ := testManagerConfig(t)
	cfg.Runtime = hostLoopbackRuntime{fakeRuntime: rt, host: cloudruntime.RootlessHostLoopbackAddr}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	desired, err := mgr.Desired(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if desired.InternalUpstream.Host != cloudruntime.RootlessHostLoopbackAddr || desired.InternalUpstream.Port != 18080 {
		t.Fatalf("rootless upstream=%+v", desired.InternalUpstream)
	}
}

func TestEdgeManagerBootstrapDeploysHardenedRuntimeOnceAndStoresSecrets(t *testing.T) {
	ctx := context.Background()
	cfg, rt, gw, st := testManagerConfig(t)
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	res, err := mgr.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if res.Runtime.ResourceUID != CorvusResourceUID || !res.Runtime.Deployed {
		t.Fatalf("runtime state=%+v", res.Runtime)
	}
	if gw.bootstrapCalls != 1 || rt.ensures != 1 {
		t.Fatalf("bootstrap calls: gateway=%d runtime=%d", gw.bootstrapCalls, rt.ensures)
	}
	spec := rt.lastSpec
	if !spec.ReadOnlyRootFS || !spec.NoNewPrivileges || !spec.DisableIdentitySidecar || spec.HostNetwork || !spec.HostLoopback || spec.User != "" || spec.VolumeOwner != "" {
		t.Fatalf("deployed spec is not hardened rootless or does not use the configured app account: %+v", spec)
	}
	setupToken, err := cfg.Secrets.Reveal(ctx, "", SecretRefCorvusSetupToken)
	if err != nil || len(setupToken) < 12 {
		t.Fatalf("setup token missing len=%d err=%v", len(setupToken), err)
	}
	if _, err := cfg.Secrets.Reveal(ctx, "", SecretRefCorvusAdminPassword); err != nil {
		t.Fatalf("admin password missing: %v", err)
	}
	content := ""
	for _, f := range spec.Files {
		if f.Path == "/tmp/corvus_setup_token" {
			content = f.Content
		}
	}
	if content != "" {
		t.Fatalf("setup token must not be a plain file mount: %q", content)
	}
	foundBinding := false
	for _, b := range spec.SecretBindings {
		if b.Path == "corvus_setup_token" && b.Ref == SecretRefCorvusSetupToken {
			foundBinding = true
		}
	}
	if !foundBinding {
		t.Fatalf("deployed spec must reference the KeyVault setup token via a projected binding: %+v", spec.SecretBindings)
	}
	// Second bootstrap is idempotent: no restart/redeploy while running with same fingerprint.
	res2, err := mgr.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rt.ensures != 1 || !res2.Runtime.Skipped {
		t.Fatalf("second bootstrap redeployed: ensures=%d state=%+v", rt.ensures, res2.Runtime)
	}
	if gw.bootstrapCalls != 2 {
		t.Fatalf("gateway bootstrap should still verify token: calls=%d", gw.bootstrapCalls)
	}
	// Drift: runtime stopped -> Ensure is called again.
	rt.mu.Lock()
	rt.running = false
	rt.mu.Unlock()
	res3, err := mgr.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rt.ensures != 2 || res3.Runtime.Skipped {
		t.Fatalf("stopped runtime was not reconciled: ensures=%d state=%+v", rt.ensures, res3.Runtime)
	}
	_ = st
}

func TestEdgeManagerRejectsPublicPortCollisions(t *testing.T) {
	for _, ports := range [][2]int{{9443, 8443}, {8080, 9200}, {18080, 8443}, {8080, 8080}} {
		cfg, _, _, _ := testManagerConfig(t)
		cfg.HTTPPort, cfg.HTTPSPort = ports[0], ports[1]
		if _, err := NewManager(cfg); err == nil {
			t.Fatalf("public edge port collision accepted: %v", ports)
		}
	}
}

func TestEdgeManagerRejectsPublicOrPrivilegedIngressPort(t *testing.T) {
	for _, listen := range []string{"127.0.0.1:80", "127.0.0.1:443", "0.0.0.0:18080"} {
		cfg, _, _, _ := testManagerConfig(t)
		cfg.InternalIngressListen = listen
		if _, err := NewManager(cfg); err == nil {
			t.Fatalf("unsafe internal ingress listen accepted: %q", listen)
		}
	}
}

func TestEdgeManagerRuntimeFingerprintChangesWithImageAndSecretRotation(t *testing.T) {
	ctx := context.Background()
	cfg, rt, _, _ := testManagerConfig(t)
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	if rt.ensures != 1 {
		t.Fatalf("ensures=%d want 1", rt.ensures)
	}
	cfg.Image = "ghcr.io/corvus-gateway/gateway:1.12.3@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	cfg2 := cfg
	mgr2, err := NewManager(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr2.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	if rt.ensures != 2 {
		t.Fatalf("image change did not redeploy: ensures=%d", rt.ensures)
	}
	if rt.lastSpec.Image != cfg.Image {
		t.Fatalf("image=%q want %q", rt.lastSpec.Image, cfg.Image)
	}
}

func TestEdgeManagerSyncBuildsDesiredStateAndBootstrapsOnDemand(t *testing.T) {
	ctx := context.Background()
	cfg, rt, gw, st := testManagerConfig(t)
	ts := &testStore{st: st, tenantUIDs: map[string]string{}}
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "app-acme", "compute", "container-app", "web", `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"app.acme.example"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	res, err := mgr.Sync(ctx)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if rt.ensures != 1 {
		t.Fatalf("sync should ensure runtime: ensures=%d", rt.ensures)
	}
	// First sync hit ErrNotBootstrapped, so manager bootstrapped then retried.
	if gw.bootstrapCalls != 1 || gw.syncCalls != 2 {
		t.Fatalf("calls bootstrap=%d sync=%d", gw.bootstrapCalls, gw.syncCalls)
	}
	desired := gw.lastDesired
	if len(desired.Routes) != 8 {
		t.Fatalf("routes=%+v", desired.Routes)
	}
	for _, r := range desired.Routes {
		if r.UpstreamHost != "127.0.0.1" || r.UpstreamPort != 18080 {
			t.Fatalf("route %s upstream=%s:%d", r.Host, r.UpstreamHost, r.UpstreamPort)
		}
	}
	if res.Result.Routes != 8 || res.Result.DeploymentID != 42 {
		t.Fatalf("sync result=%+v", res)
	}
	// Persist last sync metadata for observability.
	raw, err := st.GetSetting(ctx, SettingEdgeSync)
	if err != nil {
		t.Fatalf("sync setting: %v", err)
	}
	var saved map[string]any
	if err := json.Unmarshal(raw.Value, &saved); err != nil {
		t.Fatal(err)
	}
	if saved["revision"] != desired.Revision {
		t.Fatalf("saved sync=%v", saved)
	}
}

func TestEdgeManagerSyncQuarantinesInvalidPublicResourceAndContinues(t *testing.T) {
	ctx := context.Background()
	cfg, _, gw, st := testManagerConfig(t)
	gw.notBootstrapped = false
	ts := &testStore{st: st, tenantUIDs: map[string]string{}}
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "bad-acme", "compute", "container-app", "bad", `{"image":"nginx","exposure":"public","host":"evil.other.example"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
	ts.addResource(t, "acme", "ok-acme", "compute", "container-app", "ok", `{"image":"nginx","exposure":"public","host":"ok.acme.example"}`, map[string]any{"host": "127.0.0.1", "port": float64(20002)})
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := mgr.Sync(ctx)
	if err != nil {
		t.Fatalf("one invalid tenant resource must not stall global sync: %v", err)
	}
	if len(outcome.Desired.Rejected) != 1 || outcome.Desired.Rejected[0].ResourceUID != "bad-acme" {
		t.Fatalf("rejected resources=%+v", outcome.Desired.Rejected)
	}
	if len(gw.lastDesired.Routes) != 8 {
		t.Fatalf("valid routes not synchronized: %+v", gw.lastDesired.Routes)
	}
}

func TestEdgeManagerSyncFailureIsVisibleInHealthStatus(t *testing.T) {
	ctx := context.Background()
	cfg, _, gw, st := testManagerConfig(t)
	gw.notBootstrapped = false
	gw.syncErr = ErrUnavailable
	ts := &testStore{st: st, tenantUIDs: map[string]string{}}
	ts.addTenant(t, "acme")
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Sync(ctx); err == nil {
		t.Fatal("expected sync failure")
	}
	raw, err := st.GetSetting(ctx, SettingEdgeSync)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw.Value), `"status":"Failed"`) || !strings.Contains(string(raw.Value), "edge gateway unavailable") {
		t.Fatalf("sync failure not stored: %s", raw.Value)
	}
	gw.health = EdgeHealth{Provider: "fake-edge", Available: true, Version: "1.2.3", CheckedAt: time.Now().UTC()}
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	statusRaw, err := st.GetSetting(ctx, SettingEdgeStatus)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(statusRaw.Value), `"syncStatus":"Failed"`) {
		t.Fatalf("health status hides failed sync: %s", statusRaw.Value)
	}
}

func TestEdgeManagerHealthAndJobsStoreStatus(t *testing.T) {
	ctx := context.Background()
	cfg, _, gw, st := testManagerConfig(t)
	gw.notBootstrapped = false
	gw.health = EdgeHealth{Provider: "fake-edge", Available: true, Version: "1.2.3", Bans: 4, Certificates: 2, ConfigVersion: "7", CheckedAt: time.Now().UTC()}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bootstrapJob := NewBootstrapJob(mgr)
	syncJob := NewSyncJob(mgr)
	healthJob := NewHealthJob(mgr)
	for _, h := range []interface {
		Name() string
		DefaultInterval() time.Duration
		Scopes(context.Context) ([]jobs.Scope, error)
	}{bootstrapJob, syncJob, healthJob} {
		scopes, err := h.Scopes(ctx)
		if err != nil || len(scopes) != 1 || scopes[0].Key != "platform" {
			t.Fatalf("%s scopes=%v err=%v", h.Name(), scopes, err)
		}
	}
	if bootstrapJob.Name() != "edge-bootstrap" || syncJob.Name() != "edge-sync" || healthJob.Name() != "edge-health" {
		t.Fatalf("job names=%q %q %q", bootstrapJob.Name(), syncJob.Name(), healthJob.Name())
	}
	if _, err := bootstrapJob.Run(ctx, jobs.Scope{Key: "platform"}, ""); err != nil {
		t.Fatalf("bootstrap job: %v", err)
	}
	if _, err := syncJob.Run(ctx, jobs.Scope{Key: "platform"}, ""); err != nil {
		t.Fatalf("sync job: %v", err)
	}
	res, err := healthJob.Run(ctx, jobs.Scope{Key: "platform"}, "")
	if err != nil || res.Succeeded != 1 {
		t.Fatalf("health job res=%+v err=%v", res, err)
	}
	setting, err := st.GetSetting(ctx, SettingEdgeStatus)
	if err != nil {
		t.Fatalf("health setting: %v", err)
	}
	if !strings.Contains(string(setting.Value), `"version":"1.2.3"`) || !strings.Contains(string(setting.Value), `"bans":4`) {
		t.Fatalf("stored health=%s", setting.Value)
	}
	if strings.Contains(string(setting.Value), "cvs_") {
		t.Fatalf("health setting leaked token material: %s", setting.Value)
	}
	// Health failure must be surfaced and stored as unavailable, not panic.
	gw.healthErr = ErrUnavailable
	if res, err := healthJob.Run(ctx, jobs.Scope{Key: "platform"}, ""); err == nil || res.Failed != 1 {
		t.Fatalf("health failure res=%+v err=%v", res, err)
	}
}

func TestEdgeManagerAlertsOnUnhealthyAndRecoveryWithCooldown(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var alerts []map[string]any
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		alerts = append(alerts, payload)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer webhook.Close()
	cfg, _, gw, st := testManagerConfig(t)
	cfg.AlertClient = webhook.Client()
	gw.notBootstrapped = false
	if err := st.SaveSetting(ctx, domain.Setting{Section: "notifications", UpdatedBy: "test", Value: json.RawMessage(`{"enabled":true,"url":"` + webhook.URL + `"}`)}); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	gw.health = EdgeHealth{Provider: "fake-edge", Available: false, CheckedAt: time.Now().UTC()}
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	count := len(alerts)
	var first map[string]any
	if count > 0 {
		first = alerts[0]
	}
	mu.Unlock()
	if count != 1 || first["status"] != "alert" || first["reason"] != "unavailable" {
		t.Fatalf("alerts after unhealthy=%d first=%v", count, first)
	}
	raw, _ := json.Marshal(first)
	if strings.Contains(string(raw), "cvs_") || strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatalf("alert payload leaked secret: %s", raw)
	}
	// Repeated unhealthy health checks must respect the cooldown.
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	count = len(alerts)
	mu.Unlock()
	if count != 1 {
		t.Fatalf("alert cooldown not applied: %d alerts", count)
	}
	// Recovery alert is sent once and clears active state.
	gw.health = EdgeHealth{Provider: "fake-edge", Available: true, Version: "1.0.0", CheckedAt: time.Now().UTC()}
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	count = len(alerts)
	var last map[string]any
	if count > 0 {
		last = alerts[len(alerts)-1]
	}
	mu.Unlock()
	if count != 2 || last["status"] != "recovered" {
		t.Fatalf("recovery alerts count=%d last=%v", count, last)
	}
}

func TestEdgeManagerEncryptedBackupRetentionAndJob(t *testing.T) {
	ctx := context.Background()
	cfg, rt, gw, _ := testManagerConfig(t)
	cfg.StateDir = t.TempDir()
	cfg.BackupRetention = 2
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	cfg.Now = func() time.Time { return now }
	gw.notBootstrapped = false
	payload := makeTestCorvusBackupArchive(t, "corvus-encrypted-backup-payload-0123456789")
	gw.backupData = payload
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var last BackupResult
	for i := 0; i < 3; i++ {
		now = now.Add(time.Minute)
		last, err = mgr.Backup(ctx)
		if err != nil {
			t.Fatalf("backup %d: %v", i, err)
		}
		if !last.Encrypted || last.Size == 0 || last.Path == "" {
			t.Fatalf("backup result=%+v", last)
		}
	}
	if gw.backupCalls != 3 {
		t.Fatalf("backup calls=%d", gw.backupCalls)
	}
	entries, err := os.ReadDir(filepath.Join(cfg.StateDir, "edge", "backups"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("retention kept %d files, want 2", len(entries))
	}
	blob, err := os.ReadFile(last.Path)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(last.Path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode=%o", info.Mode().Perm())
	}
	if !strings.HasPrefix(string(blob), "MCE1") || strings.Contains(string(blob), string(payload)) {
		t.Fatalf("backup is not encrypted with MCE1 header")
	}
	keyRaw, err := cfg.Secrets.Reveal(ctx, "", SecretRefCorvusBackupKey)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := decryptEdgeBackup(blob, sha256.Sum256([]byte(keyRaw)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain, payload) {
		t.Fatalf("decrypted backup mismatch")
	}
	// Restore decrypts and uploads the archive, then restarts the runtime.
	if err := mgr.RestoreBackupFile(ctx, last.Path); err != nil {
		t.Fatalf("restore backup: %v", err)
	}
	if gw.restoreCalls != 1 || !bytes.Equal(gw.restoreData, payload) {
		t.Fatalf("restore calls=%d dataMatch=%v", gw.restoreCalls, bytes.Equal(gw.restoreData, payload))
	}
	if rt.restarts != 1 {
		t.Fatalf("restore restarts=%d want 1", rt.restarts)
	}
	// Backup job contract.
	job := NewBackupJob(mgr)
	if job.Name() != "edge-backup" {
		t.Fatalf("backup job name=%q", job.Name())
	}
	scopes, err := job.Scopes(ctx)
	if err != nil || len(scopes) != 1 || scopes[0].Key != "platform" {
		t.Fatalf("backup job scopes=%v err=%v", scopes, err)
	}
	now = now.Add(time.Minute)
	res, err := job.Run(ctx, jobs.Scope{Key: "platform"}, "")
	if err != nil || res.Succeeded != 1 {
		t.Fatalf("backup job res=%+v err=%v", res, err)
	}
}

func TestEdgeManagerBackupRejectsInvalidArchiveAndKeyLoss(t *testing.T) {
	ctx := context.Background()
	cfg, _, gw, _ := testManagerConfig(t)
	cfg.StateDir = t.TempDir()
	gw.notBootstrapped = false
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Bootstrap provisions the backup key in KeyVault.
	if _, err := mgr.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Secrets.Reveal(ctx, "", SecretRefCorvusBackupKey); err != nil {
		t.Fatalf("backup key not provisioned by bootstrap: %v", err)
	}
	gw.backupData = []byte("not a gzip tar archive")
	if _, err := mgr.Backup(ctx); err == nil {
		t.Fatal("invalid backup archive accepted")
	}
	dir := filepath.Join(cfg.StateDir, "edge", "backups")
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("invalid archive wrote backup files: %v", entries)
	}
	gw.backupData = makeTestCorvusBackupArchive(t, "good")
	first, err := mgr.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadDir(dir)
	if err := cfg.Secrets.Delete(ctx, "", SecretRefCorvusBackupKey); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Backup(ctx); err == nil || !strings.Contains(strings.ToLower(err.Error()), "clé") {
		t.Fatalf("backup with lost key should fail explicitly: %v", err)
	}
	after, _ := os.ReadDir(dir)
	if len(after) != len(before) {
		t.Fatalf("lost-key backup changed files: before=%d after=%d", len(before), len(after))
	}
	if _, err := os.Stat(first.Path); err != nil {
		t.Fatalf("existing backup removed: %v", err)
	}
	if err := mgr.RestoreBackupFile(ctx, "/etc/passwd"); err == nil {
		t.Fatal("restore outside backup directory accepted")
	}
}

func TestEdgeManagerAlertRecoveryRetriesAfterWebhookFailure(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	recoveryAttempts := 0
	alerts := 0
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		alerts++
		if payload["status"] == "recovered" {
			recoveryAttempts++
			if recoveryAttempts == 1 {
				mu.Unlock()
				http.Error(w, "temporary webhook outage", http.StatusInternalServerError)
				return
			}
		}
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer webhook.Close()
	cfg, _, gw, st := testManagerConfig(t)
	cfg.AlertClient = webhook.Client()
	cfg.Now = func() time.Time { return now }
	gw.notBootstrapped = false
	if err := st.SaveSetting(ctx, domain.Setting{Section: "notifications", UpdatedBy: "test", Value: json.RawMessage(`{"enabled":true,"url":"` + webhook.URL + `"}`)}); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	gw.health = EdgeHealth{Provider: "fake-edge", Available: false, CheckedAt: now}
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	gw.health = EdgeHealth{Provider: "fake-edge", Available: true, Version: "1.0.0", CheckedAt: now}
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(31 * time.Minute)
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if recoveryAttempts != 2 || alerts != 3 {
		t.Fatalf("recovery retry not attempted: recoveryAttempts=%d alerts=%d", recoveryAttempts, alerts)
	}
}

func TestEdgeManagerTracksActivityWithoutRewritingStableSettings(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)
	cfg, _, gw, st := testManagerConfig(t)
	cfg.Now = func() time.Time { return now }
	gw.notBootstrapped = false
	gw.health = EdgeHealth{Provider: "fake-edge", Available: true, Version: "1.2.3", Bans: 1, CheckedAt: now}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	syncSetting, err := st.GetSetting(ctx, SettingEdgeSync)
	if err != nil {
		t.Fatal(err)
	}
	statusSetting, err := st.GetSetting(ctx, SettingEdgeStatus)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(5 * time.Minute)
	if _, err := mgr.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Health(ctx); err != nil {
		t.Fatal(err)
	}
	syncSetting2, _ := st.GetSetting(ctx, SettingEdgeSync)
	statusSetting2, _ := st.GetSetting(ctx, SettingEdgeStatus)
	if syncSetting2.Version != syncSetting.Version || string(syncSetting2.Value) != string(syncSetting.Value) {
		t.Fatalf("unchanged sync rewrote setting: v%d=%s -> v%d=%s", syncSetting.Version, syncSetting.Value, syncSetting2.Version, syncSetting2.Value)
	}
	if statusSetting2.Version != statusSetting.Version || string(statusSetting2.Value) != string(statusSetting.Value) {
		t.Fatalf("unchanged health rewrote status: v%d=%s -> v%d=%s", statusSetting.Version, statusSetting.Value, statusSetting2.Version, statusSetting2.Value)
	}
	activity, ok := ReadEdgeActivity(ctx, st)
	if !ok || !activity.HealthCheckedAt.Equal(now) || !activity.SyncAttemptedAt.Equal(now) || !activity.SyncSucceededAt.Equal(now) || activity.SyncRevision == "" {
		t.Fatalf("activity timestamps not refreshed: %+v ok=%v", activity, ok)
	}
	status, err := mgr.Health(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Provider == "" {
		t.Fatalf("health returned empty status: %+v", status)
	}
}

func TestEdgeManagerPublishesChatDirectTLS5223OnlyWhenConfigured(t *testing.T) {
	ctx := context.Background()
	cfg, rt, _, st := testManagerConfig(t)
	cfg.Runtime = hostLoopbackRuntime{fakeRuntime: rt, host: cloudruntime.RootlessHostLoopbackAddr}
	cfg.ChatC2SPublicPort = DefaultCorvusXMPPTLSHostPort
	cfg.ChatC2SForwardPort = 18093
	cfg.ChatBridgePort = DefaultCorvusXMPPBridgePort
	cfg.PublicURL = "https://minicloud.example.test"
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	desired, err := mgr.Desired(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var chatStream *EdgeStream
	for i := range desired.Streams {
		if desired.Streams[i].Host == "chat.minicloud.example.test" {
			chatStream = &desired.Streams[i]
		}
	}
	if chatStream == nil || chatStream.IncomingPort != 5223 || chatStream.ForwardHost == "" ||
		chatStream.ForwardPort != DefaultCorvusXMPPBridgePort || !chatStream.TLS ||
		chatStream.BackendHost != cloudruntime.RootlessHostLoopbackAddr || chatStream.BackendPort != 18093 ||
		chatStream.BackendServerName != "chat.minicloud.example.test" {
		t.Fatalf("chat stream=%+v desired=%+v", chatStream, desired.Streams)
	}
	if _, err := mgr.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range rt.lastSpec.Ports {
		if p.Name == "xmpp-client" && p.ContainerPort == 5223 && p.HostPort == 5223 && p.BindAddress == "0.0.0.0" && p.Protocol == "tcp" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Corvus spec missing 5223 xmpp-client port: %+v", rt.lastSpec.Ports)
	}
	foundBridge := false
	for _, bridge := range rt.lastSpec.TCPTLSBridges {
		if bridge.Name == "xmpp" && bridge.ListenPort == DefaultCorvusXMPPBridgePort &&
			bridge.TargetHost == cloudruntime.RootlessHostLoopbackAddr && bridge.TargetPort == 18093 &&
			bridge.ServerName == "chat.minicloud.example.test" {
			foundBridge = true
		}
	}
	if !foundBridge {
		t.Fatalf("Corvus spec missing XMPP internal-CA TLS bridge: %+v", rt.lastSpec.TCPTLSBridges)
	}
	// Without Chat configuration the 5223 port is not published.
	cfg2, rt2, _, _ := testManagerConfig(t)
	cfg2.Runtime = hostLoopbackRuntime{fakeRuntime: rt2, host: cloudruntime.RootlessHostLoopbackAddr}
	mgr2, err := NewManager(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr2.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range rt2.lastSpec.Ports {
		if p.Name == "xmpp-client" {
			t.Fatalf("unconfigured Corvus published xmpp-client port: %+v", rt2.lastSpec.Ports)
		}
	}
	if st == nil {
		t.Fatal("missing test store")
	}
}

func TestEdgeManagerEnsureRuntimeWiresMQTTBridgeOnlyInCorvusMode(t *testing.T) {
	ctx := context.Background()
	cfg, rt, _, st := testManagerConfig(t)
	cfg.Runtime = hostLoopbackRuntime{fakeRuntime: rt, host: cloudruntime.RootlessHostLoopbackAddr}
	ts := &testStore{st: st, tenantUIDs: map[string]string{}}
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "broker-acme", "messaging", "broker", "broker",
		`{"exposure":"public","host":"mqtt.acme.example","tls":true}`,
		map[string]any{
			"host": "127.0.0.1", "port": float64(20010),
			"internalHost": "broker.prod.acme.home.lab", "internalPort": float64(20010),
			"mqttPort": float64(20010), "mqttStreamPort": float64(20010),
		})
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rt.lastSpec.TCPTLSBridges) != 1 {
		t.Fatalf("Corvus mode must start MQTT TLS bridge: %+v", rt.lastSpec.TCPTLSBridges)
	}
	bridge := rt.lastSpec.TCPTLSBridges[0]
	if bridge.TargetHost != cloudruntime.RootlessHostLoopbackAddr || bridge.TargetPort != 20010 || bridge.ServerName != "broker.prod.acme.home.lab" {
		t.Fatalf("bridge=%+v", bridge)
	}

	cfg2, rt2, _, _ := testManagerConfig(t)
	cfg2.Store = st
	cfg2.Runtime = hostLoopbackRuntime{fakeRuntime: rt2, host: cloudruntime.RootlessHostLoopbackAddr}
	cfg2.TLSProvider = TLSTerminationMinicloud
	mgr2, err := NewManager(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr2.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rt2.lastSpec.TCPTLSBridges) != 0 {
		t.Fatalf("minicloud mode must not start Corvus bridge: %+v", rt2.lastSpec.TCPTLSBridges)
	}
	byName := map[string]cloudruntime.Port{}
	for _, p := range rt2.lastSpec.Ports {
		byName[p.Name] = p
	}
	if byName["http"].ContainerPort != DefaultCorvusPassthroughHTTPPort || byName["https"].ContainerPort != DefaultCorvusPassthroughHTTPSPort {
		t.Fatalf("minicloud passthrough ports=%+v", rt2.lastSpec.Ports)
	}
}

func TestEdgeManagerPublishesChatTURNSTLS5349WithoutBridge(t *testing.T) {
	ctx := context.Background()
	cfg, rt, _, _ := testManagerConfig(t)
	cfg.Runtime = hostLoopbackRuntime{fakeRuntime: rt, host: cloudruntime.RootlessHostLoopbackAddr}
	cfg.ChatC2SPublicPort = DefaultCorvusXMPPTLSHostPort
	cfg.ChatC2SForwardPort = 18093
	cfg.ChatBridgePort = DefaultCorvusXMPPBridgePort
	cfg.ChatTURNForwardPort = 18095
	cfg.PublicURL = "https://minicloud.example.test"
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	desired, err := mgr.Desired(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, stream := range desired.Streams {
		if stream.IncomingPort == DefaultCorvusTURNSTLSContainerPort {
			found = stream.Host == "chat.minicloud.example.test" && stream.TLS &&
				stream.ForwardHost == cloudruntime.RootlessHostLoopbackAddr && stream.ForwardPort == 18095 &&
				stream.BackendHost == ""
		}
	}
	if !found {
		t.Fatalf("TURN-over-TLS stream missing/invalid: %+v", desired.Streams)
	}
	if _, err := mgr.EnsureRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	portFound := false
	for _, p := range rt.lastSpec.Ports {
		if p.Name == "turns-client" && p.ContainerPort == DefaultCorvusTURNSTLSContainerPort &&
			p.HostPort == DefaultCorvusTURNSTLSHostPort && p.Protocol == "tcp" && p.BindAddress == "0.0.0.0" {
			portFound = true
		}
	}
	if !portFound {
		t.Fatalf("Corvus spec missing 5349 turns-client port: %+v", rt.lastSpec.Ports)
	}
	for _, bridge := range rt.lastSpec.TCPTLSBridges {
		if bridge.Name != "xmpp" {
			t.Fatalf("unexpected TURN bridge (must forward plaintext TURN to loopback): %+v", rt.lastSpec.TCPTLSBridges)
		}
	}
}

func TestEdgeTenantUIDSelectsLowestUIDAndPersists(t *testing.T) {
	ctx := context.Background()
	_, _, _, st := testManagerConfig(t)
	m := &Manager{cfg: ManagerConfig{Store: st}}
	// Name ordering differs from UID ordering: "aaa" is first by name but has
	// UID "t-b"; "zzz" is last by name but has the lowest UID "t-a".
	if err := st.CreateTenant(ctx, domain.Tenant{UID: "t-b", Name: "aaa"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: "t-a", Name: "zzz"}); err != nil {
		t.Fatal(err)
	}
	uid, err := m.edgeTenantUID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if uid != "t-a" {
		t.Fatalf("edgeTenantUID=%q want lowest UID t-a (not first-by-name)", uid)
	}
	raw, err := st.GetSetting(ctx, SettingEdgeProjectionTenant)
	if err != nil {
		t.Fatalf("selection not persisted: %v", err)
	}
	if !strings.Contains(string(raw.Value), `"t-a"`) {
		t.Fatalf("persisted selection=%s", raw.Value)
	}
}

func TestEdgeTenantUIDReusesPersistedSelection(t *testing.T) {
	ctx := context.Background()
	_, _, _, st := testManagerConfig(t)
	m := &Manager{cfg: ManagerConfig{Store: st}}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: "t-a", Name: "zzz"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: "t-b", Name: "aaa"}); err != nil {
		t.Fatal(err)
	}
	// Pre-persist a stable selection that is not the lowest UID.
	if err := st.SaveSetting(ctx, domain.Setting{
		Section: SettingEdgeProjectionTenant, UpdatedBy: "test",
		Value: json.RawMessage(`{"tenantUid":"t-b"}`),
	}); err != nil {
		t.Fatal(err)
	}
	uid, err := m.edgeTenantUID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if uid != "t-b" {
		t.Fatalf("edgeTenantUID=%q want persisted t-b", uid)
	}
}

func TestEdgeTenantUIDReselectsWhenPersistedTenantGone(t *testing.T) {
	ctx := context.Background()
	_, _, _, st := testManagerConfig(t)
	m := &Manager{cfg: ManagerConfig{Store: st}}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: "t-a", Name: "zzz"}); err != nil {
		t.Fatal(err)
	}
	// Persisted tenant no longer exists: re-select from the remaining tenants.
	if err := st.SaveSetting(ctx, domain.Setting{
		Section: SettingEdgeProjectionTenant, UpdatedBy: "test",
		Value: json.RawMessage(`{"tenantUid":"t-missing"}`),
	}); err != nil {
		t.Fatal(err)
	}
	uid, err := m.edgeTenantUID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if uid != "t-a" {
		t.Fatalf("edgeTenantUID=%q want re-selected t-a", uid)
	}
}

func TestEdgeTenantUIDDefersWhenNoTenant(t *testing.T) {
	ctx := context.Background()
	_, _, _, st := testManagerConfig(t)
	m := &Manager{cfg: ManagerConfig{Store: st}}
	uid, err := m.edgeTenantUID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if uid != "" {
		t.Fatalf("edgeTenantUID=%q want empty defer with no tenant", uid)
	}
}
