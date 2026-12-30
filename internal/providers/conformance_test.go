package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
)

func TestServiceCatalogHidesBackendsAndGroupsVersions(t *testing.T) {
	cat, rsvc, _, _, _ := setup(t)
	visible := cat.List()
	seen := map[string]bool{}
	for _, rt := range visible {
		key := rt.Provider + "/" + rt.Kind
		seen[key] = true
		if rt.Hidden {
			t.Fatalf("hidden type returned by List: %s", key)
		}
		if rt.Service == "" || rt.ServiceVersion == "" || rt.Description == "" || len(rt.Capabilities) == 0 {
			t.Fatalf("incomplete service metadata for %s: %+v", key, rt)
		}
	}
	for _, hidden := range []string{"notify/gotify", "messaging/artemis", "messaging/eventbroker", "messaging/mqtt", "db/postgresql", "sql/mysql", "db/redis", "storage/s3"} {
		if seen[hidden] {
			t.Fatalf("legacy type %s leaked into public catalog", hidden)
		}
		if _, err := cat.Get(strings.Split(hidden, "/")[0], strings.Split(hidden, "/")[1]); err != nil {
			t.Fatalf("legacy type %s must still resolve: %v", hidden, err)
		}
	}
	for _, canonical := range []string{"notify/notify", "messaging/broker", "security/keyvault", "network/dns-zone", "cache/valkey", "cache/memcached", "storage/object"} {
		if !seen[canonical] {
			t.Fatalf("canonical service %s missing from public catalog", canonical)
		}
	}
	raw, _ := json.Marshal(visible)
	for _, backendName := range []string{"gotify", "forgejo", "sync-in", "artemis", "nats", "mosquitto", "wg-easy", "\"backend\""} {
		if strings.Contains(strings.ToLower(string(raw)), strings.ToLower(backendName)) {
			t.Fatalf("public catalog leaks backend metadata %q: %s", backendName, raw)
		}
	}
	rt, _ := cat.Get("notify", "notify")
	legacy, _ := cat.Get("notify", "gotify")
	if rt.Backend != "native" || legacy.Backend != "native" || !legacy.Hidden {
		t.Fatalf("native Notify metadata mismatch: canonical=%+v legacy=%+v", rt, legacy)
	}
	if fmt.Sprintf("%p", mustProvider(t, rsvc, "notify", "notify")) != fmt.Sprintf("%p", mustProvider(t, rsvc, "notify", "gotify")) {
		t.Fatal("legacy notify alias must resolve to the same native backend")
	}
	services := cat.Services()
	if len(services) == 0 {
		t.Fatal("no service definitions")
	}
	foundSQL := false
	for _, svc := range services {
		if svc.Service == "sql" && svc.ServiceVersion == "2026.1" {
			foundSQL = len(svc.Variants) == 2
		}
		if svc.Service == "notify" {
			if len(svc.Variants) != 1 || svc.Variants[0].Provider != "notify" || svc.Variants[0].Kind != "notify" {
				t.Fatalf("notify service variants unexpected: %+v", svc)
			}
		}
	}
	if !foundSQL {
		t.Fatalf("SQL service should group PostgreSQL and MySQL variants: %+v", services)
	}
}

func TestManagedServiceSpecSchemasAreStrict(t *testing.T) {
	cat, _, _, _, _ := setup(t)
	common := []string{"image", "version", "exposure", "host", "storageGb", "tls"}
	propsOf := func(rt catalog.ResourceType) map[string]any {
		t.Helper()
		var schema struct {
			AdditionalProperties *bool          `json:"additionalProperties"`
			Properties           map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(rt.SpecSchema, &schema); err != nil {
			t.Fatalf("schema %s/%s invalid JSON: %v", rt.Provider, rt.Kind, err)
		}
		if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
			t.Fatalf("schema %s/%s must set additionalProperties:false", rt.Provider, rt.Kind)
		}
		return schema.Properties
	}
	for _, rt := range cat.All() {
		props := propsOf(rt)
		for _, field := range common {
			if _, ok := props[field]; !ok {
				t.Fatalf("schema %s/%s missing common field %q", rt.Provider, rt.Kind, field)
			}
		}
	}
	typed := map[string][]string{
		"dev/git":               {"admin", "oidc"},
		"sql/postgresql":        {"databases", "users"},
		"sql/mariadb":           {"databases", "users"},
		"storage/s3":            {"buckets"},
		"storage/object":        {"buckets"},
		"storage/drive":         {"admin", "oidc", "editors"},
		"messaging/broker":      {"users", "clients", "addresses", "queues", "topics"},
		"messaging/eventbroker": {"users", "clients", "addresses", "queues", "topics"},
		"network/vpn":           {"peers"},
		"web/static":            {"files"},
		"compute/container-app": {"files"},
	}
	for key, fields := range typed {
		parts := strings.SplitN(key, "/", 2)
		rt, err := cat.Get(parts[0], parts[1])
		if err != nil {
			t.Fatalf("catalog type %s: %v", key, err)
		}
		props := propsOf(rt)
		for _, field := range fields {
			if _, ok := props[field]; !ok {
				t.Fatalf("schema %s missing typed field %q", key, field)
			}
		}
	}
	samples := []struct {
		provider, kind string
		spec           string
	}{
		{provider: "dev", kind: "git", spec: `{"version":"13","image":"codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088","storageGb":20,"admin":{"username":"root","email":"root@example.test","passwordSecret":"forgejo-admin-password"},"oidc":{"name":"minicloud","issuer":"https://cloud.example.test/identity/acme/v1","clientId":"portal","clientSecretSecret":"forgejo-client-secret","scopes":["openid","profile","email","groups"]}}`},
		{provider: "sql", kind: "postgresql", spec: `{"version":"17","storageGb":10,"databases":[{"name":"app","owner":"app","encoding":"UTF8"}],"users":[{"name":"app","databases":["app"],"privileges":["ALL"],"passwordSecret":"db-password"}]}`},
		{provider: "sql", kind: "mariadb", spec: `{"version":"11.4","storageGb":10,"databases":[{"name":"app","collation":"utf8mb4_general_ci"}],"users":[{"name":"app","databases":["app"],"privileges":"ALL","passwordSecret":"db-password"}]}`},
		{provider: "storage", kind: "s3", spec: `{"image":"docker.io/dappros/minio:RELEASE.2025-09-07T16-13-09Z@sha256:624bad2fe79a8613aa3c5c9b765ebcab365080b8445cf1b05c357cc7753725f0","storageGb":50,"buckets":[{"name":"assets","versioning":true}]}`},
		{provider: "storage", kind: "drive", spec: `{"storageGb":20,"editors":{"onlyoffice":{"externalServer":"https://office.example.test","secretSecret":"onlyoffice-jwt","verifySSL":true},"drawio":{"externalServer":"https://drawio.example.test/"}},"admin":{"username":"root","email":"root@example.test","passwordSecret":"drive-admin"},"oidc":{"name":"minicloud","issuer":"https://cloud.example.test/identity/acme/v1","clientId":"portal","clientSecretSecret":"drive-oidc"}}`},
		{provider: "office", kind: "documentserver", spec: `{"image":"docker.io/onlyoffice/documentserver:10.0.0.1@sha256:ca17889f10b11141cc6441836aebdd2835cf3e1b49681b2fd6e155c94b7850b3","storageGb":10,"vault":"secrets","secrets":[{"name":"onlyoffice-jwt-secret","path":"/run/secrets/onlyoffice_jwt","mode":384}]}`},
		{provider: "office", kind: "eurooffice", spec: `{"image":"ghcr.io/euro-office/documentserver:v9.3.1@sha256:bb7ba0a9609f395c7848f48f86c3219f187d804a28239ec949bc5e97e1e778a5","storageGb":10,"vault":"secrets","secrets":[{"name":"eurooffice-jwt-secret","env":"JWT_SECRET"}]}`},
		{provider: "messaging", kind: "broker", spec: `{"storageGb":10,"users":[{"name":"app","passwordSecret":"mq-user"}],"clients":[{"name":"mqtt","passwordSecret":"mqtt-secret"}],"addresses":[{"name":"events","permissions":"pubsub"}],"queues":[{"name":"jobs"}],"topics":["events"]}`},
		{provider: "network", kind: "vpn", spec: `{"storageGb":1,"server":{"port":51820,"network":"10.8.0.0/24","dns":["1.1.1.1"]},"peers":[{"name":"laptop","addresses":["10.8.0.2"],"enabled":true}]}`},
		{provider: "web", kind: "static", spec: `{"image":"docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d","storageGb":1,"files":{"index.html":"hello"}}`},
		{provider: "compute", kind: "container-app", spec: `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"portal.example.test","files":{"config/app.conf":{"content":"x=1","mode":420}},"sidecars":[{"name":"gateway","image":"docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d","args":["run"],"capabilities":["CAP_NET_BIND_SERVICE"],"env":{"XDG_DATA_HOME":"/tmp/caddy"},"files":{"etc/caddy/Caddyfile":"x"}}]}`},
	}
	for _, sample := range samples {
		rt, err := cat.Get(sample.provider, sample.kind)
		if err != nil {
			t.Fatal(err)
		}
		if err := resources.ValidateSpec(rt, json.RawMessage(sample.spec)); err != nil {
			t.Fatalf("sample spec rejected for %s/%s: %v", sample.provider, sample.kind, err)
		}
	}
}

func TestDeclarativeServiceContractsAndDefaultSpecs(t *testing.T) {
	cat, rsvc, _, _, _ := setup(t)
	if len(cat.Services()) == 0 {
		t.Fatal("no public services")
	}
	typeChecks := map[string]any{
		"dev/git":               (*gitProvider)(nil),
		"sql/postgresql":        (*sqlProvider)(nil),
		"sql/mariadb":           (*sqlProvider)(nil),
		"storage/s3":            (*s3Provider)(nil),
		"storage/object":        (*s3Provider)(nil),
		"cache/valkey":          (*simpleProvider)(nil),
		"cache/memcached":       (*simpleProvider)(nil),
		"storage/drive":         (*driveProvider)(nil),
		"office/documentserver": (*officeProvider)(nil),
		"office/eurooffice":     (*officeProvider)(nil),
		"messaging/broker":      (*messagingProvider)(nil),
		"messaging/eventbroker": (*messagingProvider)(nil),
		"network/vpn":           (*vpnProvider)(nil),
	}
	for key, want := range typeChecks {
		parts := strings.SplitN(key, "/", 2)
		prov := mustProvider(t, rsvc, parts[0], parts[1])
		if fmt.Sprintf("%T", prov) != fmt.Sprintf("%T", want) {
			t.Fatalf("provider %s type=%T want %T", key, prov, want)
		}
		if _, ok := prov.(resources.ParamActioner); !ok {
			t.Fatalf("provider %s missing ParamActioner", key)
		}
		if _, ok := prov.(resources.Observer); !ok {
			t.Fatalf("provider %s missing Observer", key)
		}
	}
	if _, ok := mustProvider(t, rsvc, "storage", "drive").(DriveBackend); !ok {
		t.Fatal("drive provider missing DriveBackend")
	}
	if _, ok := mustProvider(t, rsvc, "messaging", "broker").(BrokerBackend); !ok {
		t.Fatal("messaging provider missing BrokerBackend")
	}
	if _, ok := mustProvider(t, rsvc, "network", "vpn").(VPNBackend); !ok {
		t.Fatal("vpn provider missing VPNBackend")
	}
	// Existing default/minimal specs remain accepted and apply across every
	// declarative service contract.
	for _, key := range []string{
		"sql/postgresql", "sql/mariadb", "storage/s3", "storage/object", "storage/drive", "cache/valkey", "cache/memcached",
		"dev/git", "messaging/broker", "messaging/eventbroker", "network/vpn", "web/static",
	} {
		parts := strings.SplitN(key, "/", 2)
		rtType, err := cat.Get(parts[0], parts[1])
		if err != nil {
			t.Fatalf("catalog %s: %v", key, err)
		}
		prov := mustProvider(t, rsvc, parts[0], parts[1])
		uid, _ := domain.NewUID()
		spec := json.RawMessage(`{"storageGb":10}`)
		if key == "network/vpn" || key == "web/static" {
			spec = json.RawMessage(`{"storageGb":1}`)
		}
		r := domain.Resource{UID: uid, Name: "svc", Provider: parts[0], Type: parts[1], TenantUID: "t1", Plan: rtType.Plans[0].Name, Spec: spec}
		status, out, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-default"}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["port"] == nil {
			t.Fatalf("default spec %s apply=%+v out=%v err=%v", key, status, out, err)
		}
	}
}

func mustProvider(t *testing.T, rsvc *resources.Service, provider, kind string) resources.Provider {
	t.Helper()
	p, ok := rsvc.Provider(provider, kind)
	if !ok {
		t.Fatalf("provider %s/%s missing", provider, kind)
	}
	return p
}

func TestBackendConformanceVaultDNSNotify(t *testing.T) {
	cat, rsvc, sec, rt, _ := setup(t)
	ctx := context.Background()

	// Vault contract: native backend without runtime container.
	vaultProv, ok := rsvc.Provider("security", "keyvault")
	if !ok {
		t.Fatal("vault provider missing")
	}
	vaultBackend, ok := vaultProv.(VaultBackend)
	if !ok {
		t.Fatal("vault backend does not satisfy VaultBackend contract")
	}
	vault := domain.Resource{UID: mustUID(t), Name: "vault", Provider: "security", Type: "keyvault", TenantUID: "t1", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`)}
	status, out, refs, err := vaultBackend.Apply(ctx, domain.Operation{UID: "v1"}, vault)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["vaultUri"] == nil {
		t.Fatalf("vault apply=%+v out=%v err=%v", status, out, err)
	}
	vault.Outputs, vault.SecretRefs = out, refs
	status, out, refs, err = vaultBackend.ActionWithParams(ctx, domain.Operation{UID: "v2"}, vault, "put-secret", map[string]any{"name": "token", "value": "s1"})
	if err != nil || refs["token"] == "" {
		t.Fatalf("vault put=%+v refs=%v err=%v", status, refs, err)
	}
	plain, _ := sec.Reveal(ctx, "t1", refs["token"])
	if string(plain) != "s1" {
		t.Fatalf("vault reveal=%q", plain)
	}
	vault.Outputs, vault.SecretRefs = out, refs
	_, _, refs, _ = vaultBackend.ActionWithParams(ctx, domain.Operation{UID: "v3"}, vault, "rotate-secret", map[string]any{"name": "token", "value": "s2"})
	plain, _ = sec.Reveal(ctx, "t1", refs["token"])
	if string(plain) != "s2" {
		t.Fatalf("vault rotated reveal=%q", plain)
	}

	// DNS contract: authoritative in-process backend.
	dnsProv, ok := rsvc.Provider("network", "dns-zone")
	if !ok {
		t.Fatal("dns provider missing")
	}
	dnsBackend, ok := dnsProv.(DNSBackend)
	if !ok {
		t.Fatal("dns backend does not satisfy DNSBackend contract")
	}
	zone := domain.Resource{UID: mustUID(t), Name: "zone", Provider: "network", Type: "dns-zone", TenantUID: "t1", Plan: "standard", Spec: json.RawMessage(`{"domain":"example.test"}`)}
	status, out, _, err = dnsBackend.Apply(ctx, domain.Operation{UID: "d1"}, zone)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["zone"] != "example.test" {
		t.Fatalf("dns apply=%+v out=%v err=%v", status, out, err)
	}
	zone.Outputs = out
	_, out, _, err = dnsBackend.ActionWithParams(ctx, domain.Operation{UID: "d2"}, zone, "put-record", map[string]any{"name": "www", "type": "A", "value": "192.0.2.1"})
	if err != nil || out["records"].(map[string]any)["www/A"] == nil {
		t.Fatalf("dns put=%v err=%v", out, err)
	}
	zone.Outputs = out
	_, out, _, err = dnsBackend.ActionWithParams(ctx, domain.Operation{UID: "d3"}, zone, "delete-record", map[string]any{"name": "www", "type": "A"})
	if err != nil || len(out["records"].(map[string]any)) != 0 {
		t.Fatalf("dns delete=%v err=%v", out, err)
	}

	// Notify contract: native control-plane backend, no container runtime.
	notifyProv, ok := rsvc.Provider("notify", "notify")
	if !ok {
		t.Fatal("notify provider missing")
	}
	notifyBackend, ok := notifyProv.(NotifyBackend)
	if !ok {
		t.Fatal("notify backend does not satisfy NotifyBackend contract")
	}
	runtimeBefore := len(rt.specs)
	note := domain.Resource{UID: mustUID(t), Name: "alerts", Provider: "notify", Type: "notify", TenantUID: "t1", Plan: "small", Spec: json.RawMessage(`{"storageGb":2,"exposure":"private"}`)}
	status, out, _, err = notifyBackend.Apply(ctx, domain.Operation{UID: "n1"}, note)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["apiUrl"] == nil {
		t.Fatalf("notify apply=%+v out=%v err=%v", status, out, err)
	}
	if len(rt.specs) != runtimeBefore {
		t.Fatal("native Notify must not use the container runtime")
	}
	note.Outputs = out
	_, out, _, err = notifyBackend.ActionWithParams(ctx, domain.Operation{UID: "n2"}, note, "put-channel", map[string]any{"name": "ops", "type": "webhook", "target": "https://example.test/hook"})
	if err != nil || out["channelCount"].(float64) != 1 {
		t.Fatalf("notify put-channel=%v err=%v", out, err)
	}
	note.Outputs = out
	_, out, _, err = notifyBackend.ActionWithParams(ctx, domain.Operation{UID: "n3"}, note, "publish", map[string]any{"title": "Alerte", "message": "hello", "channel": "ops"})
	if err != nil || out["messageCount"].(float64) != 1 {
		t.Fatalf("notify publish=%v err=%v", out, err)
	}
	msgs := out["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["message"] != "hello" {
		t.Fatalf("notify messages=%v", msgs)
	}
	note.Outputs = out
	_, out, _, err = notifyBackend.ActionWithParams(ctx, domain.Operation{UID: "n4"}, note, "delete-channel", map[string]any{"name": "ops"})
	if err != nil || out["channelCount"].(float64) != 0 {
		t.Fatalf("notify delete-channel=%v err=%v", out, err)
	}
	note.Outputs = out
	_, out, _, err = notifyBackend.ActionWithParams(ctx, domain.Operation{UID: "n5"}, note, "clear-messages", nil)
	if err != nil || out["messageCount"].(float64) != 0 {
		t.Fatalf("notify clear-messages=%v err=%v", out, err)
	}
	_ = cat
}

func TestRuntimeBackendContractsStillWork(t *testing.T) {
	_, rsvc, _, _, _ := setup(t)
	contracts := []struct {
		provider, kind string
		spec           string
	}{
		{"sql", "postgresql", `{"storageGb":10,"exposure":"private"}`},
		{"sql", "mariadb", `{"storageGb":10,"exposure":"private"}`},
		{"storage", "s3", `{"storageGb":10,"exposure":"private"}`},
		{"storage", "object", `{"storageGb":10,"exposure":"private"}`},
		{"cache", "valkey", `{"storageGb":2,"exposure":"private"}`},
		{"cache", "memcached", `{"storageGb":1,"exposure":"private"}`},
		{"storage", "drive", `{"storageGb":10,"exposure":"private"}`},
		{"dev", "git", `{"storageGb":10,"exposure":"private"}`},
		{"messaging", "broker", `{"storageGb":10,"exposure":"private"}`},
		{"db", "redis", `{"storageGb":2,"exposure":"private"}`},
		{"web", "static", `{"storageGb":1,"exposure":"public"}`},
		{"network", "vpn", `{"storageGb":1,"exposure":"public"}`},
	}
	for _, tc := range contracts {
		prov, ok := rsvc.Provider(tc.provider, tc.kind)
		if !ok {
			t.Fatalf("backend %s/%s missing", tc.provider, tc.kind)
		}
		uid := mustUID(t)
		r := domain.Resource{UID: uid, Name: "svc", Provider: tc.provider, Type: tc.kind, TenantUID: "t1", Plan: "small", Spec: json.RawMessage(tc.spec)}
		// Plan small may not exist for all providers; choose first plan? tests above cover plans; here use known names where needed.
		if tc.provider == "sql" || tc.provider == "web" || tc.provider == "network" || tc.provider == "nats" {
			// keep small
		}
		status, out, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-" + tc.kind}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || out["port"] == nil {
			t.Fatalf("backend %s/%s apply=%+v out=%v err=%v", tc.provider, tc.kind, status, out, err)
		}
	}
}

func mustUID(t *testing.T) string {
	t.Helper()
	uid, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	return uid
}
