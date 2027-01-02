package bootstrap

import (
	"context"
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
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/store"
)

func TestBootstrapAndFirstRunSetup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"})
	if err != nil {
		t.Fatal(err)
	}
	if res.SetupToken == "" || len(res.SetupToken) < 20 {
		t.Fatal("missing setup token")
	}
	for _, p := range []string{"secrets.key", "state.db", "bootstrap.json", "setup.token"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("missing %s: %v", p, err)
		}
	}
	cfgRaw, _ := os.ReadFile(filepath.Join(dir, "bootstrap.json"))
	if strings.Contains(string(cfgRaw), "setupToken") || strings.Contains(string(cfgRaw), "secret") {
		t.Fatalf("boot config leaks: %s", cfgRaw)
	}
	srv, err := OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	payload, _ := json.Marshal(map[string]any{"token": res.SetupToken, "tenant": "acme", "adminSubject": "alice", "adminEmail": "alice@example.test"})
	resp, err := http.Post(ts.URL+"/api/v1/setup", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("setup=%d", resp.StatusCode)
	}
	resp2, err := http.Post(ts.URL+"/api/v1/setup", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode == 201 {
		t.Fatal("setup replay allowed")
	}
}

func TestBootstrapRemovesSigningKeyAfterSeal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if _, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "identity_signing_key.pem")); !os.IsNotExist(err) {
		t.Fatalf("identity_signing_key.pem still present after seal: %v", err)
	}
}

func TestBootstrapRemovesSetupTokenAfterConsumption(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	payload, _ := json.Marshal(map[string]any{"token": res.SetupToken, "tenant": "acme", "adminSubject": "alice", "adminEmail": "alice@example.test"})
	resp, err := http.Post(ts.URL+"/api/v1/setup", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("setup=%d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, "setup.token")); !os.IsNotExist(err) {
		t.Fatalf("setup.token still present after consumption: %v", err)
	}
}

func clearBootstrapSharedServiceEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"MINICLOUD_CHAT_BACKEND_URL", "MINICLOUD_CHAT_BEARER_TOKEN", "MINICLOUD_CHAT_CA_PEM", "MINICLOUD_CHAT_CA_FILE",
		"MINICLOUD_CHAT_DOMAIN", "MINICLOUD_CHAT_PUBLIC_URL", "MINICLOUD_CHAT_PORTAL_URL", "MINICLOUD_CHAT_ADMIN_EMAIL",
		"MINICLOUD_CHAT_WEB_TARGET", "MINICLOUD_CHAT_EMBEDDED", "MINICLOUD_CHAT_RESOURCE_UID",
		"MINICLOUD_DRIVE_BACKEND_URL", "MINICLOUD_DRIVE_BEARER_TOKEN", "MINICLOUD_DRIVE_CA_PEM",
		"MINICLOUD_MEET_BACKEND_URL", "MINICLOUD_MEET_BEARER_TOKEN", "MINICLOUD_MEET_CA_PEM",
		"MINICLOUD_MEET_CA_FILE", "MINICLOUD_MEET_AUDIENCE", "MINICLOUD_MEET_ISSUER", "MINICLOUD_MEET_DOMAIN",
		"MINICLOUD_MEET_JWT_SECRET", "MINICLOUD_MEET_PUBLIC_URL", "MINICLOUD_MEET_EMBEDDED",
		"MINICLOUD_MEET_RESOURCE_UID", "MINICLOUD_MEET_JVB_ADVERTISE_IPS",
		"MINICLOUD_MEET_MAX_PARTICIPANTS", "MINICLOUD_MEET_DEFAULT_MAX_PARTICIPANTS",
		"MINICLOUD_VPN_BACKEND_URL", "MINICLOUD_VPN_BEARER_TOKEN", "MINICLOUD_VPN_CA_PEM",
		"MINICLOUD_VPN_ENDPOINT", "MINICLOUD_VPN_SERVER_PUBLIC_KEY", "MINICLOUD_VPN_DNS",
		"MINICLOUD_VPN_ALLOWED_IPS", "MINICLOUD_VPN_MAX_PEERS", "MINICLOUD_VPN_KEEPALIVE",
		"MINICLOUD_VPN_EMBEDDED", "MINICLOUD_VPN_RESOURCE_UID", "MINICLOUD_VPN_CA_FILE",
		"MINICLOUD_GIT_BACKEND_URL", "MINICLOUD_GIT_BEARER_TOKEN", "MINICLOUD_GIT_CA_PEM",
		"MINICLOUD_GOTIFY_BACKEND_URL", "MINICLOUD_GOTIFY_CA_PEM", "MINICLOUD_GOTIFY_CA_FILE",
		"MINICLOUD_GOTIFY_ADMIN_USER", "MINICLOUD_GOTIFY_ADMIN_PASSWORD", "MINICLOUD_GOTIFY_ADMIN_PASSWORD_FILE",
		"MINICLOUD_GOTIFY_ADMIN_PASSWORD_SECRET", "MINICLOUD_GOTIFY_PUBLIC_URL",
		"MINICLOUD_NTFY_BACKEND_URL", "MINICLOUD_NTFY_CA_PEM", "MINICLOUD_NTFY_CA_FILE",
		"MINICLOUD_NTFY_ADMIN_USER", "MINICLOUD_NTFY_ADMIN_PASSWORD", "MINICLOUD_NTFY_ADMIN_PASSWORD_FILE",
		"MINICLOUD_NTFY_ADMIN_PASSWORD_SECRET", "MINICLOUD_NTFY_PUBLIC_URL",
	} {
		t.Setenv(key, "")
	}
}

func TestOpenControllerRegistersSharedDirectoryJob(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	if _, err := Bootstrap(ctx, Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	tenantUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenantUID, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertUserBySubject(ctx, tenantUID, "alice", "alice@example.test", "Alice", nil); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	var mu sync.Mutex
	puts := 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/accounts/") {
			mu.Lock()
			puts++
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer backend.Close()
	clearBootstrapSharedServiceEnv(t)
	t.Setenv("MINICLOUD_CHAT_BACKEND_URL", backend.URL)

	eng, err := OpenController(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	fixedNow := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	report, err := eng.RunOnce(ctx, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if report.Jobs.Definitions != 12 || report.Jobs.Runs != 12 || report.Jobs.Succeeded != 12 ||
		report.Jobs.Failed != 0 || len(report.Jobs.Errors) != 0 {
		t.Fatalf("unexpected jobs report=%+v", report.Jobs)
	}
	mu.Lock()
	gotPuts := puts
	mu.Unlock()
	if gotPuts != 1 {
		t.Fatalf("chat backend PUT calls=%d want=1", gotPuts)
	}

	verify, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer verify.Close()
	def, err := verify.GetJobDefinition(ctx, "directory-sync-shared", "tenant:"+tenantUID+"/service:chat")
	if err != nil {
		t.Fatal(err)
	}
	if def.TenantUID != tenantUID || def.Status != "succeeded" || def.Cursor == "" {
		t.Fatalf("unexpected definition=%+v", def)
	}
}

func TestOpenServerAttachesSharedServiceRuntime(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	if _, err := Bootstrap(ctx, Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err != nil {
		t.Fatal(err)
	}
	clearBootstrapSharedServiceEnv(t)
	t.Setenv("MINICLOUD_CHAT_BACKEND_URL", "https://chat.example.test")
	srv, err := OpenServer(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	rt := srv.SharedServicesRuntime()
	if rt == nil || !rt.Configured("chat") {
		t.Fatalf("server shared runtime not attached: %+v", rt)
	}
}

func TestBootstrapExposesIngressDNSConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res, err := Bootstrap(context.Background(), Options{
		StateDir: dir, ListenAddr: "127.0.0.1:9443", PublicURL: "https://cloud.example",
		DNSListen: "127.0.0.1:15353", IngressHTTPListen: "127.0.0.1:18080", IngressHTTPSListen: "127.0.0.1:18443",
		ACMEEmail: "admin@example.test", TLSCertFile: "/etc/minicloud/cert.pem", TLSKeyFile: "/etc/minicloud/key.pem", PublicIP: "203.0.113.10",
		DNSProvidersFile: "/etc/minicloud/dns-providers.json",
	})
	if err != nil || res.ListenAddr != "127.0.0.1:9443" {
		t.Fatalf("bootstrap=%+v err=%v", res, err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:9443" || cfg.DNSListen != "127.0.0.1:15353" || cfg.IngressHTTPListen != "127.0.0.1:18080" || cfg.IngressHTTPSListen != "127.0.0.1:18443" || cfg.ACMEEmail != "admin@example.test" || cfg.PublicIP != "203.0.113.10" || cfg.DNSProvidersFile != "/etc/minicloud/dns-providers.json" {
		t.Fatalf("config=%+v", cfg)
	}
}

func TestOpenServerAndControllerPropagateRuntimeConfigErrors(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	if _, err := Bootstrap(ctx, Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err != nil {
		t.Fatal(err)
	}
	clearBootstrapSharedServiceEnv(t)
	t.Setenv("MINICLOUD_MEET_BACKEND_URL", "https://meet.example.test")
	if _, err := OpenServer(ctx, dir); err == nil {
		t.Fatal("OpenServer accepted incomplete shared-service config")
	}
	if _, err := OpenController(ctx, dir); err == nil {
		t.Fatal("OpenController accepted incomplete shared-service config")
	}
}

func TestBootstrapEdgeConfigForcesInternalIngressAndPinnedDefaults(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	_, err := Bootstrap(ctx, Options{
		StateDir: dir, ListenAddr: "127.0.0.1:9443", PublicURL: "https://cloud.example.test",
		EdgeEnabled: true, IngressHTTPListen: "0.0.0.0:80", IngressHTTPSListen: "0.0.0.0:443",
		ACMEEmail:          "admin@example.test",
		EdgeTrustedProxies: []string{"10.0.0.0/8"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.EdgeEnabled {
		t.Fatal("edgeEnabled not persisted")
	}
	if cfg.IngressHTTPListen != "" {
		t.Fatalf("plaintext ingress HTTP must be disabled behind Corvus, got %q", cfg.IngressHTTPListen)
	}
	if cfg.IngressHTTPSListen != edge.DefaultInternalIngressHTTPSListen {
		t.Fatalf("internal HTTPS ingress must move to loopback, got %q", cfg.IngressHTTPSListen)
	}
	if cfg.TLSTermination != edge.TLSTerminationCorvus || cfg.EdgeMQTTTLSPort != edge.DefaultCorvusMQTTTLSHostPort {
		t.Fatalf("edge termination/mqtt port = %q/%d", cfg.TLSTermination, cfg.EdgeMQTTTLSPort)
	}
	if cfg.EdgeImage != edge.DefaultCorvusImage || !strings.Contains(cfg.EdgeImage, "@sha256:") {
		t.Fatalf("edge image=%q want pinned digest %q", cfg.EdgeImage, edge.DefaultCorvusImage)
	}
	if len(cfg.EdgeTrustedProxies) != 1 || cfg.EdgeTrustedProxies[0] != "10.0.0.0/8" {
		t.Fatalf("edge trusted proxies=%v", cfg.EdgeTrustedProxies)
	}
	if cfg.EdgeAdminEmail == "" || !strings.Contains(cfg.EdgeAdminEmail, "@") {
		t.Fatalf("edge admin email=%q", cfg.EdgeAdminEmail)
	}
}

func TestBootstrapEdgeConfigPreservesExplicitInternalLoopbackIngress(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	_, err := Bootstrap(ctx, Options{
		StateDir: dir, ListenAddr: "127.0.0.1:9443", PublicURL: "https://cloud.example.test",
		EdgeEnabled: true, IngressHTTPSListen: "127.0.0.1:18081",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IngressHTTPSListen != "127.0.0.1:18081" || cfg.IngressHTTPListen != "" {
		t.Fatalf("internal ingress listen changed to http=%q https=%q", cfg.IngressHTTPListen, cfg.IngressHTTPSListen)
	}
}

func TestBootstrapMinicloudTerminationUsesLoopbackHTTPAndHTTPS(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	_, err := Bootstrap(ctx, Options{
		StateDir: dir, ListenAddr: "127.0.0.1:9443", PublicURL: "https://cloud.example.test",
		EdgeEnabled: true, TLSTermination: edge.TLSTerminationMinicloud, EdgeMQTTTLSPort: 8883,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TLSTermination != edge.TLSTerminationMinicloud || cfg.IngressHTTPListen != edge.DefaultInternalIngressListen || cfg.IngressHTTPSListen != edge.DefaultInternalIngressHTTPSListen {
		t.Fatalf("minicloud termination config=%+v", cfg)
	}
}

func TestBootstrapRejectsUnpinnedEdgeImage(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	_, err := Bootstrap(ctx, Options{
		StateDir: dir, ListenAddr: "127.0.0.1:9443", PublicURL: "https://cloud.example.test",
		EdgeEnabled: true, EdgeImage: "ghcr.io/corvus-gateway/gateway:latest",
	})
	if err == nil || !strings.Contains(err.Error(), "épingl") {
		t.Fatalf("unpinned edge image accepted: %v", err)
	}
}

func TestLoadConfigUsesStoredAdminEmailForEdgeACMEFallback(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `{"stateDir":"` + dir + `","publicUrl":"https://cloud.example.test","edgeEnabled":true,"adminEmail":"ops@example.test","edgeAdminEmail":"edge@example.test"}`
	if err := os.WriteFile(filepath.Join(dir, "bootstrap.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ACMEEmail != "ops@example.test" {
		t.Fatalf("ACME email fallback=%q want stored admin email", cfg.ACMEEmail)
	}
}

func TestResolveDSNAcceptsFileEnvAndKeyVaultRef(t *testing.T) {
	dir := t.TempDir()
	dsnFile := filepath.Join(dir, "database.dsn")
	if err := os.WriteFile(dsnFile, []byte("postgres://u:file-password@host/db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Explicit override wins.
	got, err := resolveDSN(dir, "postgres://u:override@h/db", "")
	if err != nil || got != "postgres://u:override@h/db" {
		t.Fatalf("override got=%q err=%v", got, err)
	}
	// MINICLOUD_DATABASE_URL_FILE env.
	envFile := filepath.Join(dir, "env.dsn")
	if err := os.WriteFile(envFile, []byte("postgres://u:env-file@h/db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_DATABASE_URL_FILE", envFile)
	got, err = resolveDSN(dir, "", "")
	if err != nil || got != "postgres://u:env-file@h/db" {
		t.Fatalf("env-file got=%q err=%v", got, err)
	}
	// dsnFile path fallback.
	t.Setenv("MINICLOUD_DATABASE_URL_FILE", "")
	got, err = resolveDSN(dir, "", dsnFile)
	if err != nil || got != "postgres://u:file-password@host/db" {
		t.Fatalf("dsn-file got=%q err=%v", got, err)
	}
	// Explicit secret:// ref without a resolver fails closed and never echoes the ref.
	t.Setenv("MINICLOUD_DATABASE_URL", "secret://platform/db/dsn")
	if _, err := resolveDSN(dir, "", ""); err == nil {
		t.Fatal("expected secret:// ref without resolver to fail")
	} else if strings.Contains(err.Error(), "secret://") {
		t.Fatalf("error leaked secret ref: %v", err)
	}
	// With a resolver, the ref resolves and the value is returned.
	t.Setenv("MINICLOUD_DATABASE_URL", "secret://platform/db/dsn")
	got, err = resolveDSNWithResolver(dir, "", "", func(ref string) (string, error) {
		if ref != "secret://platform/db/dsn" {
			t.Fatalf("unexpected ref=%q", ref)
		}
		return "postgres://u:kv-password@h/db", nil
	})
	if err != nil || got != "postgres://u:kv-password@h/db" {
		t.Fatalf("resolved got=%q err=%v", got, err)
	}
	t.Setenv("MINICLOUD_DATABASE_URL", "")
}
