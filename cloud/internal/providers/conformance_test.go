package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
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
	for _, hidden := range []string{"notify/gotify", "messaging/artemis", "messaging/eventbroker", "messaging/mqtt", "db/postgresql"} {
		if seen[hidden] {
			t.Fatalf("legacy type %s leaked into public catalog", hidden)
		}
		if _, err := cat.Get(strings.Split(hidden, "/")[0], strings.Split(hidden, "/")[1]); err != nil {
			t.Fatalf("legacy type %s must still resolve: %v", hidden, err)
		}
	}
	for _, canonical := range []string{"notify/notify", "messaging/broker", "security/keyvault", "network/dns-zone"} {
		if !seen[canonical] {
			t.Fatalf("canonical service %s missing from public catalog", canonical)
		}
	}
	raw, _ := json.Marshal(visible)
	for _, backendName := range []string{"gotify", "forgejo", "sync-in", "valkey", "artemis", "nats", "mosquitto", "wg-easy", "\"backend\""} {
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
		{"sql", "mysql", `{"storageGb":10,"exposure":"private"}`},
		{"storage", "s3", `{"storageGb":10,"exposure":"private"}`},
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
