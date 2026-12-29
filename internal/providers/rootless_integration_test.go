package providers

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/runtime/local"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func integrationContainerName(t *testing.T, rt *local.Driver, uid string) string {
	t.Helper()
	pod := strings.TrimSpace(rt.PodHost(uid))
	if !strings.HasSuffix(pod, "-pod") {
		t.Fatalf("pod lisible introuvable pour %s: %q", uid, pod)
	}
	return strings.TrimSuffix(pod, "-pod")
}

// TestRootlessServicesRealPodman validates that every canonical catalog
// service (container-backed and native) can actually be created, started and
// exercised by the real providers and the rootless local Podman runtime. It is
// opt-in because it pulls pinned images and creates real systemd --user units.
func TestRootlessServicesRealPodman(t *testing.T) {
	if os.Getenv("MINICLOUD_TEST_ROOTLESS_SERVICES") != "1" {
		t.Skip("MINICLOUD_TEST_ROOTLESS_SERVICES non défini")
	}
	if os.Geteuid() == 0 {
		t.Skip("test rootless: ne pas exécuter en root")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	dir := t.TempDir()
	sidecar := filepath.Join(dir, "minicloud-sidecar")
	build := exec.CommandContext(ctx, "go", "build", "-o", sidecar, "../../cmd/minicloud-sidecar")
	// Release builds set CGO_ENABLED=0 so the sidecar can run inside minimal
	// images (Alpine, distroless) that do not ship glibc.
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build sidecar: %v: %s", err, out)
	}
	stateDir := filepath.Join(dir, "state")
	rt, err := local.New(local.Config{StateDir: stateDir, SidecarBin: sidecar, InternalDomain: "home.lab"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, operations.NewManager(st, audit.NewLogger(st)), audit.NewLogger(st), quota.NewService(st))
	if err := RegisterAll(cat, rsvc, rt, sec, st, stateDir); err != nil {
		t.Fatal(err)
	}
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		provider, kind string
		spec           string
		probe          string
		logWait        string
	}{
		{"sql", "postgresql", `{"storageGb":10}`, "", "database system is ready to accept connections"},
		{"sql", "mariadb", `{"storageGb":10}`, "", "ready for connections"},
		{"cache", "valkey", `{"storageGb":10}`, "", "Ready to accept connections"},
		{"cache", "memcached", `{"storageGb":1}`, "memcached", ""},
		{"storage", "object", `{"storageGb":10}`, "http", ""},
		{"storage", "drive", `{"storageGb":10}`, "http", ""},
		{"messaging", "broker", `{"storageGb":10}`, "tcp", ""},
		{"dev", "git", `{"storageGb":10}`, "http", ""},
		{"web", "static", `{"storageGb":1,"files":{"index.html":"ok"}}`, "http", ""},
		{"network", "vpn", `{"storageGb":1}`, "http", ""},
		{"compute", "container-app", `{"image":"docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d","port":80,"exposure":"internal","files":{"usr/share/caddy/index.html":"ok"}}`, "http", ""},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.provider+"/"+tc.kind, func(t *testing.T) {
			rtType, err := cat.Get(tc.provider, tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			uid, _ := domain.NewUID()
			r := domain.Resource{
				UID: uid, ID: "acme/prod/data/" + tc.provider + "/" + tc.kind + "/svc", Name: "svc-" + tc.kind,
				Provider: tc.provider, Type: tc.kind, Tenant: "acme", TenantUID: tu,
				Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
				Location: "local", Plan: rtType.Plans[0].Name, Spec: json.RawMessage(tc.spec),
			}
			prov, ok := rsvc.Provider(tc.provider, tc.kind)
			if !ok {
				t.Fatalf("provider %s/%s absent", tc.provider, tc.kind)
			}
			cleanup := func() {
				_ = rt.Delete(context.Background(), uid)
				_ = os.Remove(filepath.Join(os.Getenv("HOME"), ".config", "systemd", "user", "minicloud-"+uid+".service"))
			}
			defer cleanup()
			status, outputs, _, err := prov.Apply(ctx, domain.Operation{UID: "op-" + uid}, r)
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			if status.ProvisioningState != domain.ProvisioningSucceeded {
				t.Fatalf("status=%+v", status)
			}
			container := integrationContainerName(t, rt, uid)
			waitContainerUp(t, ctx, container, 60*time.Second)
			if tc.logWait != "" {
				waitContainerLog(t, ctx, container, tc.logWait, 90*time.Second)
			}
			port := outputPortForTest(outputs["port"])
			if port <= 0 && tc.probe != "" {
				t.Fatalf("port de sortie absent: %v", outputs)
			}
			switch tc.probe {
			case "http":
				waitHTTP(t, ctx, "https://127.0.0.1:"+strconv.Itoa(port)+"/", 120*time.Second, container)
			case "memcached":
				waitMemcachedTLS(t, ctx, "127.0.0.1:"+strconv.Itoa(port), 90*time.Second, container)
			case "tcp":
				waitTLSOrTCP(t, ctx, "127.0.0.1:"+strconv.Itoa(port), 90*time.Second, container)
			}
		})
	}
	t.Run("storage/drive-admin-oidc", func(t *testing.T) {
		vaultUID, _ := domain.NewUID()
		adminRef := "secret://" + vaultUID + "/drive-admin-password"
		oidcRef := "secret://" + vaultUID + "/drive-oidc-secret"
		if _, err := sec.Put(ctx, tu, vaultUID, adminRef, []byte("drive-admin-secret-123")); err != nil {
			t.Fatal(err)
		}
		if _, err := sec.Put(ctx, tu, vaultUID, oidcRef, []byte("drive-oidc-secret-123")); err != nil {
			t.Fatal(err)
		}
		vault := domain.Resource{
			UID: vaultUID, ID: domain.CanonicalResourceID("acme", "prod", "data", "security", "keyvault", "drive-secrets"),
			Name: "drive-secrets", Provider: "security", Type: "keyvault", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
			SecretRefs: map[string]string{"drive-admin-password": adminRef, "drive-oidc-secret": oidcRef},
		}
		if err := st.CreateResource(ctx, vault); err != nil {
			t.Fatal(err)
		}
		rtType, err := cat.Get("storage", "drive")
		if err != nil {
			t.Fatal(err)
		}
		uid, _ := domain.NewUID()
		specRaw, _ := json.Marshal(map[string]any{
			"storageGb": 10, "vault": "drive-secrets", "exposure": "public", "host": "files.acme.home.lab",
			"drive": map[string]any{"name": "team-files", "quotaGb": 5},
			"admin": map[string]any{"username": "root", "email": "root@example.test", "passwordSecret": "drive-admin-password"},
			"oidc": map[string]any{
				"name": "minicloud", "issuer": "https://cloud.acme.home.lab/identity/" + tu + "/v1",
				"clientId": "portal", "clientSecretSecret": "drive-oidc-secret",
				"scopes": []string{"openid", "profile", "email", "groups"},
			},
		})
		r := domain.Resource{
			UID: uid, ID: "acme/prod/data/storage/drive/drive-admin", Name: "driveadmin",
			Provider: "storage", Type: "drive", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: rtType.Plans[0].Name, Spec: specRaw,
		}
		prov, ok := rsvc.Provider("storage", "drive")
		if !ok {
			t.Fatal("provider storage/drive absent")
		}
		cleanup := func() {
			_ = rt.Delete(context.Background(), uid)
			_ = os.Remove(filepath.Join(os.Getenv("HOME"), ".config", "systemd", "user", "minicloud-"+uid+".service"))
		}
		defer cleanup()
		status, outputs, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-" + uid}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
			t.Fatalf("apply drive admin/oidc: status=%+v err=%v\n%s", status, err, resourceLogs(ctx, integrationContainerName(t, rt, uid)))
		}
		port := outputPortForTest(outputs["port"])
		if port <= 0 {
			t.Fatalf("port de sortie drive absent: %v", outputs)
		}
		if outputs["driveManagedName"] != "team-files" || outputs["driveManagedAdminUser"] != "root" || outputs["driveManagedOIDCName"] != "minicloud" {
			t.Fatalf("métadonnées drive inattendues: %v", outputs)
		}
		container := integrationContainerName(t, rt, uid)
		waitContainerUp(t, ctx, container, 60*time.Second)
		waitHTTP(t, ctx, "https://127.0.0.1:"+strconv.Itoa(port)+"/", 90*time.Second, container)

		baseURL := "https://127.0.0.1:" + strconv.Itoa(port)
		httpClient := providerHTTPClient(stateDir, 10*time.Second)
		resp, err := httpClient.Get(baseURL + "/api/auth/settings")
		if err != nil {
			t.Fatalf("auth settings: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "/api/auth/oidc/login") {
			t.Fatalf("OIDC non configuré: HTTP %d body=%s", resp.StatusCode, body)
		}
		rootClient := newSyncInAdminClient(baseURL, "root", "drive-admin-secret-123", providerHTTPClient(stateDir, 10*time.Second))
		if userID, err := rootClient.login(ctx); err != nil || userID <= 0 {
			t.Fatalf("login admin drive échoué: userID=%d err=%v", userID, err)
		}
		r.Outputs, r.SecretRefs, r.Status = outputs, refs, status
		observer, ok := prov.(resources.Observer)
		if !ok {
			t.Fatal("drive provider ne satisfait pas resources.Observer")
		}
		observed, err := observer.Observe(ctx, r)
		if err != nil || observed.Health != "Healthy" {
			t.Fatalf("observe drive admin/oidc: status=%+v err=%v", observed, err)
		}
		var updatedSpec map[string]any
		_ = json.Unmarshal(specRaw, &updatedSpec)
		updatedSpec["drive"].(map[string]any)["quotaGb"] = 8
		r.Spec, _ = json.Marshal(updatedSpec)
		status, outputs, refs, err = prov.Apply(ctx, domain.Operation{UID: "op-update-" + uid}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || sqlPort(outputs["driveManagedQuotaGB"]) != 8 {
			t.Fatalf("update quota drive: status=%+v outputs=%v err=%v", status, outputs, err)
		}
		r.Outputs, r.SecretRefs, r.Status = outputs, refs, status
		if observed, err = observer.Observe(ctx, r); err != nil || observed.Health != "Healthy" {
			t.Fatalf("observe drive après quota: status=%+v err=%v", observed, err)
		}
	})
	t.Run("messaging/broker-mqtt-tls-websocket", func(t *testing.T) {
		vaultUID, _ := domain.NewUID()
		userRef := "secret://" + vaultUID + "/mqtt-app-password"
		if _, err := sec.Put(ctx, tu, vaultUID, userRef, []byte("mqtt-app-secret-123")); err != nil {
			t.Fatal(err)
		}
		vault := domain.Resource{
			UID: vaultUID, ID: domain.CanonicalResourceID("acme", "prod", "data", "security", "keyvault", "mqtt-secrets"),
			Name: "mqtt-secrets", Provider: "security", Type: "keyvault", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
			SecretRefs: map[string]string{"mqtt-app-password": userRef},
		}
		if err := st.CreateResource(ctx, vault); err != nil {
			t.Fatal(err)
		}
		rtType, err := cat.Get("messaging", "broker")
		if err != nil {
			t.Fatal(err)
		}
		uid, _ := domain.NewUID()
		specRaw, _ := json.Marshal(map[string]any{
			"storageGb": 10, "vault": "mqtt-secrets",
			"exposure": "public", "host": "mqtt.acme.home.lab", "tls": true,
			"users":     []map[string]any{{"name": "app", "passwordSecret": "mqtt-app-password", "permissions": "readwrite"}},
			"clients":   []map[string]any{{"name": "device", "permissions": "readwrite"}},
			"addresses": []map[string]any{{"name": "events", "permissions": "pubsub"}},
			"queues":    []map[string]any{{"name": "jobs", "permissions": "read"}},
			"topics":    []string{"audit"},
		})
		r := domain.Resource{
			UID: uid, ID: "acme/prod/apps/messaging/broker/broker-mqtt", Name: "broker-mqtt",
			Provider: "messaging", Type: "broker", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "apps", GroupUID: gu,
			Location: "local", Plan: rtType.Plans[0].Name, Spec: specRaw,
		}
		prov, ok := rsvc.Provider("messaging", "broker")
		if !ok {
			t.Fatal("provider messaging/broker absent")
		}
		cleanup := func() {
			_ = rt.Delete(context.Background(), uid)
			_ = os.Remove(filepath.Join(os.Getenv("HOME"), ".config", "systemd", "user", "minicloud-"+uid+".service"))
		}
		defer cleanup()
		status, outputs, _, err := prov.Apply(ctx, domain.Operation{UID: "op-" + uid}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
			t.Fatalf("apply mqtt broker: status=%+v err=%v", status, err)
		}
		container := integrationContainerName(t, rt, uid)
		waitContainerUp(t, ctx, container, 60*time.Second)
		waitContainerLog(t, ctx, container, "Server is now active", 120*time.Second)
		tlsPort := outputPortForTest(outputs["port"])
		streamPort := outputPortForTest(outputs["mqttStreamPort"])
		if tlsPort <= 0 || streamPort != tlsPort {
			t.Fatalf("mqtt stream must target the TLS sidecar port: %v", outputs)
		}
		if outputs["mqttTlsUrl"] != "mqtts://mqtt.acme.home.lab:8883" || outputs["mqttWebSocketTlsUrl"] != "wss://mqtt.acme.home.lab/mqtt" {
			t.Fatalf("mqtt public urls=%v", outputs)
		}
		// MQTT TLS through the pod-local TLS sidecar.
		assertMQTTConnect(t, "tcp", "127.0.0.1:"+strconv.Itoa(tlsPort), true, "app", "mqtt-app-secret-123")
		// MQTT over WebSocket TLS through the same TLS sidecar.
		assertMQTTWebSocketConnect(t, "127.0.0.1:"+strconv.Itoa(tlsPort), "/mqtt", "app", "mqtt-app-secret-123")
	})
	t.Run("dbstudio/studio", func(t *testing.T) {
		// Deploy a real PostgreSQL governance database first, then LibreDB Studio.
		sqlType, err := cat.Get("sql", "postgresql")
		if err != nil {
			t.Fatal(err)
		}
		dbUID, _ := domain.NewUID()
		dbRes := domain.Resource{
			UID: dbUID, ID: "acme/prod/data/sql/postgresql/gov", Name: "gov",
			Provider: "sql", Type: "postgresql", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: sqlType.Plans[0].Name, Spec: json.RawMessage(`{"storageGb":10}`),
		}
		sqlProv, _ := rsvc.Provider("sql", "postgresql")
		cleanupDB := func() {
			_ = rt.Delete(context.Background(), dbUID)
			_ = os.Remove(filepath.Join(os.Getenv("HOME"), ".config", "systemd", "user", "minicloud-"+dbUID+".service"))
		}
		defer cleanupDB()
		status, dbOutputs, dbRefs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-" + dbUID}, dbRes)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
			t.Fatalf("governance postgresql: status=%+v err=%v", status, err)
		}
		dbContainer := integrationContainerName(t, rt, dbUID)
		waitContainerUp(t, ctx, dbContainer, 30*time.Second)
		waitPostgresReady(t, ctx, dbContainer, 60*time.Second)
		dbRes.Outputs = dbOutputs
		dbRes.SecretRefs = dbRefs
		dbRes.Status = status
		if err := st.CreateResource(ctx, dbRes); err != nil {
			t.Fatal(err)
		}

		studioType, err := cat.Get("dbstudio", "studio")
		if err != nil {
			t.Fatal(err)
		}
		uid, _ := domain.NewUID()
		studio := domain.Resource{
			UID: uid, ID: "acme/prod/apps/dbstudio/studio/svc", Name: "dbstudio",
			Provider: "dbstudio", Type: "studio", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: studioType.Plans[0].Name,
			Spec: json.RawMessage(`{"governanceDatabase":"gov","schema":"bridge","studioUrl":"https://db.acme.home.lab","oidcIssuer":"https://cloud.acme.home.lab/identity/` + tu + `/v1","exposure":"public","host":"db.acme.home.lab"}`),
		}
		prov, _ := rsvc.Provider("dbstudio", "studio")
		cleanup := func() {
			_ = rt.Delete(context.Background(), uid)
			_ = os.Remove(filepath.Join(os.Getenv("HOME"), ".config", "systemd", "user", "minicloud-"+uid+".service"))
		}
		defer cleanup()
		status, studioOutputs, _, err := prov.Apply(ctx, domain.Operation{UID: "op-" + uid}, studio)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
			logs, _ := exec.CommandContext(ctx, "podman", "logs", integrationContainerName(t, rt, dbUID)).CombinedOutput()
			t.Fatalf("apply studio: status=%+v err=%v\ngovernance log:\n%s", status, err, logs)
		}
		studioContainer := integrationContainerName(t, rt, uid)
		waitContainerUp(t, ctx, studioContainer, 60*time.Second)
		studioPort := outputPortForTest(studioOutputs["port"])
		if studioPort <= 0 || !strings.HasPrefix(fmt.Sprint(studioOutputs["internalUrl"]), "https://") {
			t.Fatalf("endpoint studio interne TLS absent: %v", studioOutputs)
		}
		waitHTTP(t, ctx, "https://127.0.0.1:"+strconv.Itoa(studioPort)+"/", 90*time.Second, studioContainer)
	})
	t.Run("network/dns-zone", func(t *testing.T) {
		rtType, err := cat.Get("network", "dns-zone")
		if err != nil {
			t.Fatal(err)
		}
		uid, _ := domain.NewUID()
		r := domain.Resource{
			UID: uid, ID: "acme/prod/data/network/dns-zone/zone", Name: "acme-zone",
			Provider: "network", Type: "dns-zone", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: rtType.Plans[0].Name, Spec: json.RawMessage(`{"domain":"acme.home.lab"}`),
		}
		prov, ok := rsvc.Provider("network", "dns-zone")
		if !ok {
			t.Fatal("provider network/dns-zone absent")
		}
		status, out, _, err := prov.Apply(ctx, domain.Operation{UID: "op-" + uid}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["zone"] != "acme.home.lab" {
			t.Fatalf("dns apply: status=%+v out=%v err=%v", status, out, err)
		}
		r.Outputs = out
		out, _ = doProviderAction(t, ctx, prov, domain.Operation{UID: "op-dns-put-" + uid}, r, "put-record", map[string]any{"name": "www", "type": "A", "value": "192.0.2.10"})
		if out["records"] == nil {
			t.Fatalf("dns put-record: out=%v", out)
		}
	})
	t.Run("security/keyvault", func(t *testing.T) {
		rtType, err := cat.Get("security", "keyvault")
		if err != nil {
			t.Fatal(err)
		}
		uid, _ := domain.NewUID()
		r := domain.Resource{
			UID: uid, ID: "acme/prod/data/security/keyvault/secrets", Name: "secrets",
			Provider: "security", Type: "keyvault", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: rtType.Plans[0].Name, Spec: json.RawMessage(`{"tier":"standard"}`),
		}
		prov, ok := rsvc.Provider("security", "keyvault")
		if !ok {
			t.Fatal("provider security/keyvault absent")
		}
		status, out, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-" + uid}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["vaultUri"] == nil {
			t.Fatalf("keyvault apply: status=%+v out=%v err=%v", status, out, err)
		}
		r.Outputs, r.SecretRefs = out, refs
		out, refs = doProviderAction(t, ctx, prov, domain.Operation{UID: "op-kv-put-" + uid}, r, "put-secret", map[string]any{"name": "integration-token", "value": "s3cr3t"})
		if refs["integration-token"] == "" {
			t.Fatalf("keyvault put-secret: out=%v refs=%v", out, refs)
		}
		plain, err := sec.Reveal(ctx, tu, refs["integration-token"])
		if err != nil || string(plain) != "s3cr3t" {
			t.Fatalf("keyvault reveal=%q err=%v", plain, err)
		}
	})
	t.Run("notify/notify", func(t *testing.T) {
		rtType, err := cat.Get("notify", "notify")
		if err != nil {
			t.Fatal(err)
		}
		uid, _ := domain.NewUID()
		r := domain.Resource{
			UID: uid, ID: "acme/prod/data/notify/notify/alerts", Name: "alerts",
			Provider: "notify", Type: "notify", Tenant: "acme", TenantUID: tu,
			Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
			Location: "local", Plan: rtType.Plans[0].Name, Spec: json.RawMessage(`{"storageGb":2,"exposure":"private"}`),
		}
		prov, ok := rsvc.Provider("notify", "notify")
		if !ok {
			t.Fatal("provider notify/notify absent")
		}
		status, out, _, err := prov.Apply(ctx, domain.Operation{UID: "op-" + uid}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["apiUrl"] == nil {
			t.Fatalf("notify apply: status=%+v out=%v err=%v", status, out, err)
		}
		r.Outputs = out
		out, _ = doProviderAction(t, ctx, prov, domain.Operation{UID: "op-notify-put-" + uid}, r, "put-channel", map[string]any{"name": "ops", "type": "webhook", "target": "https://example.test/hook"})
		if out["channelCount"] == nil {
			t.Fatalf("notify put-channel: out=%v", out)
		}
		r.Outputs = out
		out, _ = doProviderAction(t, ctx, prov, domain.Operation{UID: "op-notify-pub-" + uid}, r, "publish", map[string]any{"title": "Test", "message": "hello", "channel": "ops"})
		if out["messageCount"] == nil {
			t.Fatalf("notify publish: out=%v", out)
		}
	})
}

func doProviderAction(t *testing.T, ctx context.Context, prov resources.Provider, op domain.Operation, r domain.Resource, action string, params map[string]any) (map[string]any, map[string]string) {
	t.Helper()
	pa, ok := prov.(resources.ParamActioner)
	if !ok {
		t.Fatalf("provider does not support %s", action)
	}
	_, out, refs, err := pa.ActionWithParams(ctx, op, r, action, params)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return out, refs
}

func outputPortForTest(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}

func waitContainerUp(t *testing.T, ctx context.Context, name string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		out, err := exec.CommandContext(ctx, "podman", "inspect", name, "--format", "{{.State.Status}}").CombinedOutput()
		last = strings.TrimSpace(string(out))
		if err == nil && last == "running" {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("container %s not running (last=%q):\n%s", name, last, resourceLogs(ctx, name))
}

func resourceLogs(ctx context.Context, container string) string {
	uid := strings.TrimPrefix(container, "minicloud-")
	psOut, _ := exec.CommandContext(ctx, "podman", "ps", "-a", "--filter", "label=minicloud.resource="+uid, "--format", "{{.Names}} {{.Status}}").CombinedOutput()
	var b strings.Builder
	fmt.Fprintf(&b, "containers:\n%s\n", psOut)
	for _, line := range strings.Split(strings.TrimSpace(string(psOut)), "\n") {
		name := strings.Fields(line)
		if len(name) == 0 {
			continue
		}
		logs, _ := exec.CommandContext(ctx, "podman", "logs", name[0]).CombinedOutput()
		top, _ := exec.CommandContext(ctx, "podman", "top", name[0]).CombinedOutput()
		fmt.Fprintf(&b, "--- %s ---\n%s\n%s\n", name[0], logs, top)
	}
	return b.String()
}

func waitContainerLog(t *testing.T, ctx context.Context, container, needle string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var logs string
	for time.Now().Before(deadline) {
		raw, _ := exec.CommandContext(ctx, "podman", "logs", container).CombinedOutput()
		logs = string(raw)
		if strings.Contains(logs, needle) {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("container %s log never contained %q:\n%s", container, needle, resourceLogs(ctx, container))
}

func waitPostgresReady(t *testing.T, ctx context.Context, container string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var logs string
	for time.Now().Before(deadline) {
		raw, _ := exec.CommandContext(ctx, "podman", "logs", container).CombinedOutput()
		logs = string(raw)
		initDone := strings.LastIndex(logs, "PostgreSQL init process complete")
		if initDone >= 0 {
			if ready := strings.Index(logs[initDone:], "database system is ready to accept connections"); ready >= 0 {
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("postgres container %s not ready:\n%s", container, resourceLogs(ctx, container))
}

func waitHTTP(t *testing.T, ctx context.Context, url string, timeout time.Duration, container string) {
	t.Helper()
	client := &http.Client{
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}}, //nolint:gosec // test probes the internal self-signed sidecar
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 500 {
				return
			}
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("service %s not reachable on %s: %v\n%s", container, url, lastErr, resourceLogs(ctx, container))
}

func waitMemcachedTLS(t *testing.T, ctx context.Context, addr string, timeout time.Duration, container string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		raw, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
		if err == nil {
			conn := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}) //nolint:gosec // internal test sidecar
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			if err = conn.Handshake(); err == nil {
				_, _ = conn.Write([]byte("version\r\n"))
				buf := make([]byte, 128)
				n, rerr := conn.Read(buf)
				if rerr == nil && strings.Contains(string(buf[:n]), "VERSION") {
					_ = conn.Close()
					return
				}
				err = rerr
			}
			_ = conn.Close()
		}
		lastErr = err
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("memcached %s not ready on %s: %v\n%s", container, addr, lastErr, resourceLogs(ctx, container))
}

func waitTLSOrTCP(t *testing.T, ctx context.Context, addr string, timeout time.Duration, container string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		raw, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
		if err == nil {
			conn := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}) //nolint:gosec // internal test sidecar
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			if err = conn.Handshake(); err == nil {
				_ = conn.Close()
				return
			}
			_ = conn.Close()
		}
		lastErr = err
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("service %s TLS handshake failed on %s: %v\n%s", container, addr, lastErr, resourceLogs(ctx, container))
}

func mqttConnectPacket(clientID, username, password string) []byte {
	var payload []byte
	payload = append(payload, 0x00, 0x04, 'M', 'Q', 'T', 'T', 0x04)
	if username != "" {
		payload = append(payload, 0xc2)
	} else {
		payload = append(payload, 0x02)
	}
	payload = append(payload, 0x00, 0x3c)
	appendField := func(value string) {
		payload = append(payload, byte(len(value)>>8), byte(len(value)))
		payload = append(payload, value...)
	}
	appendField(clientID)
	if username != "" {
		appendField(username)
		appendField(password)
	}
	packet := []byte{0x10}
	if len(payload) < 128 {
		packet = append(packet, byte(len(payload)))
	} else {
		packet = append(packet, byte(0x80|(len(payload)&0x7f)), byte(len(payload)>>7))
	}
	return append(packet, payload...)
}

func assertMQTTConnack(t *testing.T, reader io.Reader) {
	t.Helper()
	var header [4]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		t.Fatalf("read MQTT CONNACK: %v", err)
	}
	if header[0] != 0x20 || header[1] != 0x02 || header[2] != 0x00 || header[3] != 0x00 {
		t.Fatalf("unexpected MQTT CONNACK: %x", header)
	}
}

func assertMQTTConnect(t *testing.T, network, addr string, useTLS bool, username, password string) {
	t.Helper()
	raw, err := net.DialTimeout(network, addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial MQTT %s: %v", addr, err)
	}
	defer raw.Close()
	var conn net.Conn = raw
	if useTLS {
		tlsConn := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}) //nolint:gosec // internal test sidecar
		_ = tlsConn.SetDeadline(time.Now().Add(5 * time.Second))
		if err := tlsConn.Handshake(); err != nil {
			t.Fatalf("MQTT TLS handshake %s: %v", addr, err)
		}
		conn = tlsConn
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write(mqttConnectPacket("minicloud-probe-"+strconv.FormatInt(time.Now().UnixNano(), 10), username, password)); err != nil {
		t.Fatalf("write MQTT CONNECT: %v", err)
	}
	assertMQTTConnack(t, conn)
}

func assertMQTTWebSocketConnect(t *testing.T, addr, path, username, password string) {
	t.Helper()
	raw, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial MQTT WS %s: %v", addr, err)
	}
	defer raw.Close()
	tlsConn := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}) //nolint:gosec // internal test sidecar
	_ = tlsConn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := tlsConn.Handshake(); err != nil {
		t.Fatalf("MQTT WS TLS handshake %s: %v", addr, err)
	}
	reader := bufio.NewReader(tlsConn)
	wsKey := base64.StdEncoding.EncodeToString([]byte("minicloud-ws-16!"))
	request := "GET " + path + " HTTP/1.1\r\nHost: " + addr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: " + wsKey + "\r\nSec-WebSocket-Version: 13\r\n\r\n"
	if _, err := tlsConn.Write([]byte(request)); err != nil {
		t.Fatalf("write WebSocket upgrade: %v", err)
	}
	status, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(status, "101") {
		t.Fatalf("WebSocket upgrade status=%q err=%v", status, err)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read WebSocket headers: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}
	payload := mqttConnectPacket("minicloud-ws-"+strconv.FormatInt(time.Now().UnixNano(), 10), username, password)
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	frame := []byte{0x82}
	if len(payload) < 126 {
		frame = append(frame, byte(0x80|len(payload)))
	} else {
		frame = append(frame, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	}
	frame = append(frame, mask[:]...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := tlsConn.Write(frame); err != nil {
		t.Fatalf("write WebSocket MQTT frame: %v", err)
	}
	header := make([]byte, 2)
	if _, err := io.ReadFull(reader, header); err != nil {
		t.Fatalf("read WebSocket frame header: %v", err)
	}
	if header[0] != 0x82 {
		t.Fatalf("unexpected WebSocket opcode/frame: %x", header)
	}
	length := int(header[1] & 0x7f)
	if length == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(reader, ext[:]); err != nil {
			t.Fatal(err)
		}
		length = int(ext[0])<<8 | int(ext[1])
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(reader, body); err != nil {
		t.Fatalf("read WebSocket MQTT payload: %v", err)
	}
	if len(body) != 4 || body[0] != 0x20 || body[1] != 0x02 || body[2] != 0x00 || body[3] != 0x00 {
		t.Fatalf("unexpected WebSocket MQTT CONNACK: %x", body)
	}
}

func waitTCP(t *testing.T, ctx context.Context, addr string, timeout time.Duration, container string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		lastErr = err
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("service %s not reachable on %s: %v\n%s", container, addr, lastErr, resourceLogs(ctx, container))
}
