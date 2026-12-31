package resources

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func TestEdgePolicyAdmissionRejectsInvalidPublicResourcesAndOverlappingZones(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"acme", "globex"} {
		_ = st.CreateTenant(ctx, domain.Tenant{UID: "t-" + name, Name: name})
		_ = st.CreateProject(ctx, domain.Project{UID: "p-" + name, TenantUID: "t-" + name, Name: "prod"})
		_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: "g-" + name, ProjectUID: "p-" + name, Name: "apps"})
	}
	existingZone := domain.Resource{
		UID: "zone-globex", ID: "globex/prod/apps/network/dns-zone/zone", Name: "zone",
		Provider: "network", Type: "dns-zone", APIVersion: "v1", Tenant: "globex", TenantUID: "t-globex",
		Project: "prod", ProjectUID: "p-globex", ResourceGroup: "apps", GroupUID: "g-globex",
		Spec: json.RawMessage(`{"domain":"globex.example"}`),
	}
	if err := st.CreateResource(ctx, existingZone); err != nil {
		t.Fatal(err)
	}
	acmeZone := domain.Resource{
		UID: "zone-acme", ID: "acme/prod/apps/network/dns-zone/zone", Name: "zone",
		Provider: "network", Type: "dns-zone", APIVersion: "v1", Tenant: "acme", TenantUID: "t-acme",
		Project: "prod", ProjectUID: "p-acme", ResourceGroup: "apps", GroupUID: "g-acme",
		Spec: json.RawMessage(`{"domain":"acme.example"}`),
	}
	if err := st.CreateResource(ctx, acmeZone); err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: st}
	svc.EnableEdgePolicy("cloud.example.test", "home.lab")

	check := func(tenantUID, provider, kind, spec string, wantErr string) {
		t.Helper()
		res := domain.Resource{
			UID: "r-check", Provider: provider, Type: kind, TenantUID: tenantUID,
			Spec: json.RawMessage(spec),
		}
		err := svc.validateResourceHost(ctx, res)
		if wantErr == "" {
			if err != nil {
				t.Fatalf("%s/%s %s rejected: %v", provider, kind, spec, err)
			}
			return
		}
		if err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Fatalf("%s/%s %s err=%v want containing %q", provider, kind, spec, err, wantErr)
		}
	}

	// Public resources must have a valid host and cannot use the internal domain.
	check("t-acme", "compute", "container-app", `{"exposure":"public"}`, "hôte")
	check("t-acme", "compute", "container-app", `{"exposure":"public","host":"app.home.lab"}`, "plateforme")
	check("t-acme", "network", "dns-zone", `{"domain":"example.test"}`, "plateforme")
	check("t-acme", "network", "dns-zone", `{"domain":"home.lab"}`, "plateforme")
	check("t-acme", "network", "dns-zone", `{"domain":"lab"}`, "plateforme")
	// Platform host and subdomains are reserved.
	check("t-acme", "compute", "container-app", `{"exposure":"public","host":"cloud.example.test"}`, "plateforme")
	check("t-acme", "compute", "container-app", `{"exposure":"public","host":"evil.cloud.example.test"}`, "plateforme")
	// Domain ownership requires a zone owned by the same tenant.
	check("t-acme", "compute", "container-app", `{"exposure":"public","host":"app.globex.example"}`, "domaine")
	// Cross-tenant overlapping DNS zone claims are rejected.
	check("t-acme", "network", "dns-zone", `{"domain":"globex.example"}`, "domaine")
	check("t-acme", "network", "dns-zone", `{"domain":"sub.globex.example"}`, "domaine")
	// Invalid edge override is rejected at admission even outside provider schema tests.
	check("t-acme", "compute", "container-app", `{"exposure":"public","host":"app.acme.example","edge":{"profile":"api","exceptions":[{"category":"sqli"}]}}`, "edge")
}

func TestEdgePolicyAllowsAdminOptInPlatformDomainOverlap(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: st}
	svc.EnableEdgePolicy("cloud.example.test", "home.lab")
	zone := domain.Resource{UID: "r-zone", Provider: "network", Type: "dns-zone", TenantUID: "t-acme", Spec: json.RawMessage(`{"domain":"example.test"}`)}
	if err := svc.validateResourceHost(ctx, zone); err == nil || !strings.Contains(err.Error(), "plateforme") {
		t.Fatalf("overlap must be rejected by default: %v", err)
	}
	svc.AllowPlatformDomainOverlap(true)
	if err := svc.validateResourceHost(ctx, zone); err != nil {
		t.Fatalf("admin opt-in overlap rejected: %v", err)
	}
	// The platform hostname and its subdomains stay reserved for public resources.
	for _, spec := range []string{
		`{"exposure":"public","host":"cloud.example.test"}`,
		`{"exposure":"public","host":"evil.cloud.example.test"}`,
	} {
		hostRes := domain.Resource{UID: "r-host-" + spec, Provider: "compute", Type: "container-app", TenantUID: "t-acme", Spec: json.RawMessage(spec)}
		if err := svc.validateResourceHost(ctx, hostRes); err == nil || !strings.Contains(err.Error(), "plateforme") {
			t.Fatalf("platform host must remain reserved with overlap opt-in (%s): %v", spec, err)
		}
	}
}

func TestEdgePolicyValidatesBrokerConsoleHostAdmission(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"acme", "globex"} {
		_ = st.CreateTenant(ctx, domain.Tenant{UID: "t-" + name, Name: name})
		_ = st.CreateProject(ctx, domain.Project{UID: "p-" + name, TenantUID: "t-" + name, Name: "prod"})
		_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: "g-" + name, ProjectUID: "p-" + name, Name: "apps"})
	}
	zone := func(uid, tenantUID, tenant, domainName string) domain.Resource {
		return domain.Resource{
			UID: uid, ID: tenant + "/prod/apps/network/dns-zone/zone", Name: "zone",
			Provider: "network", Type: "dns-zone", APIVersion: "v1", Tenant: tenant, TenantUID: tenantUID,
			Project: "prod", ProjectUID: "p-" + tenant, ResourceGroup: "apps", GroupUID: "g-" + tenant,
			Spec: json.RawMessage(`{"domain":"` + domainName + `"}`),
		}
	}
	if err := st.CreateResource(ctx, zone("zone-acme", "t-acme", "acme", "acme.example")); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResource(ctx, zone("zone-globex", "t-globex", "globex", "globex.example")); err != nil {
		t.Fatal(err)
	}
	existing := domain.Resource{
		UID: "broker-globex", ID: "globex/prod/apps/messaging/broker/broker", Name: "broker",
		Provider: "messaging", Type: "broker", APIVersion: "v1", Tenant: "globex", TenantUID: "t-globex",
		Project: "prod", ProjectUID: "p-globex", ResourceGroup: "apps", GroupUID: "g-globex",
		Spec: json.RawMessage(`{"exposure":"public","host":"mqtt.globex.example","consoleHost":"console.globex.example"}`),
	}
	if err := st.CreateResource(ctx, existing); err != nil {
		t.Fatal(err)
	}
	existingAcme := domain.Resource{
		UID: "broker-acme-existing", ID: "acme/prod/apps/messaging/broker/other", Name: "other",
		Provider: "messaging", Type: "broker", APIVersion: "v1", Tenant: "acme", TenantUID: "t-acme",
		Project: "prod", ProjectUID: "p-acme", ResourceGroup: "apps", GroupUID: "g-acme",
		Spec: json.RawMessage(`{"exposure":"public","host":"host.acme.example","consoleHost":"console.acme.example"}`),
	}
	if err := st.CreateResource(ctx, existingAcme); err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: st}
	svc.EnableEdgePolicy("cloud.example.test", "home.lab")

	check := func(spec string, wantErr string) {
		t.Helper()
		res := domain.Resource{
			UID: "r-check", Provider: "messaging", Type: "broker", TenantUID: "t-acme",
			Spec: json.RawMessage(spec),
		}
		err := svc.validateResourceHost(ctx, res)
		if wantErr == "" {
			if err != nil {
				t.Fatalf("consoleHost spec %s rejected: %v", spec, err)
			}
			return
		}
		if err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Fatalf("consoleHost spec %s err=%v want containing %q", spec, err, wantErr)
		}
	}

	check(`{"exposure":"public","host":"mqtt.acme.example","consoleHost":"broker.acme.example"}`, "")
	check(`{"exposure":"private","host":"mqtt-private.acme.example","consoleHost":"broker-private.acme.example"}`, "exposure public")
	check(`{"exposure":"public","host":"mqtt2.acme.example","consoleHost":"cloud.example.test"}`, "plateforme")
	check(`{"exposure":"public","host":"mqtt3.acme.example","consoleHost":"broker.globex.example"}`, "domaine")
	check(`{"exposure":"public","host":"mqtt4.acme.example","consoleHost":"mqtt4.acme.example"}`, "distinct")
	// consoleHost must be globally unique against both host and consoleHost of
	// every other resource, including another tenant's MQTT host.
	check(`{"exposure":"public","host":"mqtt5.acme.example","consoleHost":"mqtt.globex.example"}`, "host already in use")
	check(`{"exposure":"public","host":"mqtt6.acme.example","consoleHost":"console.globex.example"}`, "host already in use")
	check(`{"exposure":"public","host":"mqtt7.acme.example","consoleHost":"console.acme.example"}`, "host already in use")
	check(`{"exposure":"public","host":"console.acme.example","consoleHost":"broker2.acme.example"}`, "host already in use")
}
