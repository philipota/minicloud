package server

import (
	"reflect"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func platformServiceItem(t *testing.T, body map[string]any, id string) map[string]any {
	t.Helper()
	items, _ := body["items"].([]any)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item != nil && item["id"] == id {
			return item
		}
	}
	t.Fatalf("platform service %q not found in %v", id, body)
	return nil
}

func stringList(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestPlatformSharedServicesExposePlatformAutoUrlsAndAlternatives(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")

	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services=%d %v", st, body)
	}
	for _, id := range []string{"chat", "meet", "drive", "vpn"} {
		item := platformServiceItem(t, body, id)
		wantEndpoint := "https://" + id + ".minicloud.ar-philipot.fr"
		if got := stringList(item["endpoints"]); !reflect.DeepEqual(got, []string{wantEndpoint}) {
			t.Fatalf("%s endpoints=%v want [%s]", id, got, wantEndpoint)
		}
		wantAlternative := "https://" + id + "." + e.ten.UID + ".ar-philipot.fr"
		if got := stringList(item["alternativeEndpoints"]); !reflect.DeepEqual(got, []string{wantAlternative}) {
			t.Fatalf("%s alternativeEndpoints=%v want [%s]", id, got, wantAlternative)
		}
		if item["autoEndpoint"] != wantEndpoint || item["tenantEndpoint"] != wantAlternative {
			t.Fatalf("%s auto=%v tenant=%v", id, item["autoEndpoint"], item["tenantEndpoint"])
		}
		if item["endpointSource"] != "platform" {
			t.Fatalf("%s endpointSource=%v want platform", id, item["endpointSource"])
		}
	}
}

func TestPlatformSharedServiceUsesServerInternalDomain(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	e.srv.cfg.InternalDomain = "internal.example.test"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ignored.example.test")

	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services=%d %v", st, body)
	}
	item := platformServiceItem(t, body, "chat")
	want := []string{"https://chat." + e.ten.UID + ".internal.example.test"}
	if got := stringList(item["alternativeEndpoints"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("alternativeEndpoints=%v want %v", got, want)
	}
}

func TestPlatformSharedServiceCustomEndpointShowsAlternatives(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")
	e.srv.RegisterSharedServicesAdminRoutes()

	const custom = "https://meet.perso.example.test"
	st, updated, _ := e.do("PUT", "/api/v1/platform/services/meet", e.ownerToken, map[string]any{"endpoint": custom}, nil)
	if st != 200 {
		t.Fatalf("platform service put=%d %v", st, updated)
	}
	assertCustomMeetEndpoints := func(label string, body map[string]any) {
		t.Helper()
		if body == nil {
			t.Fatalf("%s: empty response", label)
		}
		if got := stringList(body["endpoints"]); !reflect.DeepEqual(got, []string{custom}) {
			t.Fatalf("%s: endpoints=%v want [%s]", label, got, custom)
		}
		wantAlts := []string{"https://meet.minicloud.ar-philipot.fr", "https://meet." + e.ten.UID + ".ar-philipot.fr"}
		if got := stringList(body["alternativeEndpoints"]); !reflect.DeepEqual(got, wantAlts) {
			t.Fatalf("%s: alternativeEndpoints=%v want %v", label, got, wantAlts)
		}
		if body["endpointSource"] != "custom" {
			t.Fatalf("%s: endpointSource=%v want custom", label, body["endpointSource"])
		}
		if body["autoEndpoint"] != "https://meet.minicloud.ar-philipot.fr" || body["tenantEndpoint"] != "https://meet."+e.ten.UID+".ar-philipot.fr" {
			t.Fatalf("%s: auto=%v tenant=%v", label, body["autoEndpoint"], body["tenantEndpoint"])
		}
	}
	assertCustomMeetEndpoints("put", updated)

	st, got, _ := e.do("GET", "/api/v1/platform/services/meet", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform service get=%d %v", st, got)
	}
	assertCustomMeetEndpoints("get", got)

	st, list, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services list=%d %v", st, list)
	}
	assertCustomMeetEndpoints("list", platformServiceItem(t, list, "meet"))
}

func TestPlatformBrokerUnavailableWithoutResourceAndResolvedWithResource(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")

	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services=%d %v", st, body)
	}
	broker := platformServiceItem(t, body, "broker")
	if broker["name"] != "MiniCloud Message Broker" || broker["shared"] != true || broker["alwaysOn"] != false {
		t.Fatalf("broker metadata=%v", broker)
	}
	if caps := strings.Join(strings.Fields(mustJSON(broker["capabilities"])), ""); !strings.Contains(caps, "web-console") || !strings.Contains(caps, "mqtt5") {
		t.Fatalf("broker capabilities=%v", broker["capabilities"])
	}
	// Without a messaging/broker resource the service stays unresolved: the
	// advertised endpoint is still the tenant placeholder and no source is set.
	if _, ok := broker["endpointSource"]; ok {
		t.Fatalf("broker must not resolve without a resource: %v", broker)
	}
	if got := stringList(broker["endpoints"]); len(got) != 1 || !strings.Contains(got[0], "{tenantUid}") {
		t.Fatalf("broker unresolved endpoints=%v", got)
	}

	ctx := t.Context()
	projectUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: "apps"}); err != nil {
		t.Fatal(err)
	}
	res := domain.Resource{UID: "res-broker", ID: "acme/prod/apps/messaging/broker/broker", Name: "broker", Provider: "messaging", Type: "broker",
		APIVersion: "v1", Tenant: "acme", TenantUID: e.ten.UID, Project: "prod", ProjectUID: projectUID, ResourceGroup: "apps", GroupUID: groupUID,
		Plan: "small", Spec: []byte(`{"exposure":"public","host":"mqtt.acme.example.test","consoleHost":"broker.acme.example.test"}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}}
	if err := e.st.CreateResource(ctx, res); err != nil {
		t.Fatalf("create broker resource: %v", err)
	}
	st, body, _ = e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services=%d %v", st, body)
	}
	broker = platformServiceItem(t, body, "broker")
	if broker["endpointSource"] != "resource" || stringList(broker["endpoints"])[0] != "https://broker.acme.example.test" {
		t.Fatalf("broker endpoint=%v source=%v", broker["endpoints"], broker["endpointSource"])
	}
}

func TestPlatformDedicatedDriveAndGitResourcesProvideEndpoints(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")
	ctx := t.Context()
	projectUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: "apps"}); err != nil {
		t.Fatal(err)
	}
	for _, res := range []domain.Resource{
		{UID: "res-drive", ID: "acme/prod/apps/storage/drive/drive", Name: "drive", Provider: "storage", Type: "drive",
			APIVersion: "v1", Tenant: "acme", TenantUID: e.ten.UID, Project: "prod", ProjectUID: projectUID, ResourceGroup: "apps", GroupUID: groupUID,
			Plan: "small", Spec: []byte(`{"exposure":"public","host":"drive.acme.example.test"}`),
			Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}},
		{UID: "res-git", ID: "acme/prod/apps/dev/git/forgejo", Name: "forgejo", Provider: "dev", Type: "git",
			APIVersion: "v1", Tenant: "acme", TenantUID: e.ten.UID, Project: "prod", ProjectUID: projectUID, ResourceGroup: "apps", GroupUID: groupUID,
			Plan: "small", Spec: []byte(`{"exposure":"public","host":"git.acme.example.test"}`),
			Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}},
	} {
		if err := e.st.CreateResource(ctx, res); err != nil {
			t.Fatalf("create resource %s: %v", res.Name, err)
		}
	}
	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services=%d %v", st, body)
	}
	drive := platformServiceItem(t, body, "drive")
	if drive["endpointSource"] != "resource" || stringList(drive["endpoints"])[0] != "https://drive.acme.example.test" {
		t.Fatalf("drive endpoint=%v source=%v", drive["endpoints"], drive["endpointSource"])
	}
	git := platformServiceItem(t, body, "git")
	if git["endpointSource"] != "resource" || stringList(git["endpoints"])[0] != "https://git.acme.example.test" {
		t.Fatalf("git endpoint=%v source=%v", git["endpoints"], git["endpointSource"])
	}
}

func TestPlatformSharedServiceRejectsInvalidCustomEndpoint(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterSharedServicesAdminRoutes()
	for _, invalid := range []string{"javascript:alert(1)", "ftp://meet.example.test", "https://user:pass@meet.example.test", "https://meet.example.test?x=1"} {
		st, body, _ := e.do("PUT", "/api/v1/platform/services/meet", e.ownerToken, map[string]any{"endpoint": invalid}, nil)
		if st != 422 || body["error"] == nil {
			t.Fatalf("invalid endpoint %q accepted: %d %v", invalid, st, body)
		}
	}
}

func TestSharedMeetJoinURLUsesPlatformDomainAndCustomEndpoint(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")
	e.srv.RegisterSharedServicesAdminRoutes()
	_, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)

	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", path, e.ownerToken, map[string]any{"title": "Auto domain"}, nil)
	if st != 201 {
		t.Fatalf("create meeting=%d %v", st, created)
	}
	autoJoin, _ := created["joinUrl"].(string)
	if !strings.HasPrefix(autoJoin, "https://meet.minicloud.ar-philipot.fr/") {
		t.Fatalf("auto joinUrl=%q want platform domain", autoJoin)
	}

	const custom = "https://meet.perso.example.test"
	if st, body, _ := e.do("PUT", "/api/v1/platform/services/meet", e.ownerToken, map[string]any{"endpoint": custom}, nil); st != 200 {
		t.Fatalf("update meet endpoint=%d %v", st, body)
	}
	st, created, _ = e.do("POST", path, e.ownerToken, map[string]any{"title": "Custom domain"}, nil)
	if st != 201 {
		t.Fatalf("create custom meeting=%d %v", st, created)
	}
	customJoin, _ := created["joinUrl"].(string)
	if !strings.HasPrefix(customJoin, custom+"/") {
		t.Fatalf("custom joinUrl=%q want %s/", customJoin, custom)
	}
	st, list, _ := e.do("GET", path, e.ownerToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(list), custom+"/") {
		t.Fatalf("list meetings=%d %v", st, list)
	}
}

func TestPlatformBrokerResourceEndpointRequiresUsableConsoleHostResource(t *testing.T) {
	ok := domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}
	withConsole := domain.Resource{Provider: "messaging", Type: "broker", Status: ok, Spec: []byte(`{"exposure":"public","host":"mqtt.acme.example.test","consoleHost":"broker.acme.example.test"}`)}
	if got := platformResourceEndpoint("broker", []domain.Resource{withConsole}); got != "https://broker.acme.example.test" {
		t.Fatalf("broker consoleHost endpoint=%q", got)
	}
	privateConsole := withConsole
	privateConsole.Spec = []byte(`{"exposure":"private","host":"mqtt.acme.example.test","consoleHost":"broker.acme.example.test"}`)
	if got := platformResourceEndpoint("broker", []domain.Resource{privateConsole}); got != "" {
		t.Fatalf("private broker consoleHost must not resolve an endpoint: %q", got)
	}
	withoutConsole := domain.Resource{Provider: "messaging", Type: "broker", Status: ok, Spec: []byte(`{"host":"broker.acme.example.test"}`)}
	if got := platformResourceEndpoint("broker", []domain.Resource{withoutConsole}); got != "" {
		t.Fatalf("broker without consoleHost must not advertise an endpoint: %q", got)
	}
	for _, state := range []string{domain.ProvisioningPending, domain.ProvisioningDeleting, domain.ProvisioningFailed, domain.ProvisioningUpdating} {
		res := withConsole
		res.Status = domain.ResourceStatus{ProvisioningState: state}
		if got := platformResourceEndpoint("broker", []domain.Resource{res}); got != "" {
			t.Fatalf("broker resource in state %s must not resolve an endpoint: %q", state, got)
		}
	}
	other := withConsole
	other.UID = "res-broker-2"
	other.Name = "broker2"
	if got := platformResourceEndpoint("broker", []domain.Resource{withConsole, other}); got != "" {
		t.Fatalf("ambiguous broker resources must not resolve an endpoint: %q", got)
	}
	alias := withConsole
	alias.Type = "artemis"
	if got := platformResourceEndpoint("broker", []domain.Resource{alias}); got != "https://broker.acme.example.test" {
		t.Fatalf("broker alias endpoint=%q", got)
	}
}

func TestPlatformServicesBrokerRequiresSingleUsableResource(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	projectUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: "broker-state"}); err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: "apps"}); err != nil {
		t.Fatal(err)
	}
	createBroker := func(uid, name, consoleHost, state string) {
		t.Helper()
		res := domain.Resource{UID: uid, ID: "acme/broker-state/apps/messaging/broker/" + name, Name: name, Provider: "messaging", Type: "broker",
			APIVersion: "v1", Tenant: "acme", TenantUID: e.ten.UID, Project: "broker-state", ProjectUID: projectUID, ResourceGroup: "apps", GroupUID: groupUID,
			Plan: "small", Spec: []byte(`{"exposure":"public","host":"mqtt.` + name + `.acme.example.test","consoleHost":"` + consoleHost + `"}`),
			Status: domain.ResourceStatus{ProvisioningState: state}}
		if err := e.st.CreateResource(ctx, res); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	brokerEndpoint := func() (string, string) {
		t.Helper()
		st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
		if st != 200 {
			t.Fatalf("platform services=%d %v", st, body)
		}
		item := platformServiceItem(t, body, "broker")
		source, _ := item["endpointSource"].(string)
		eps := stringList(item["endpoints"])
		primary := ""
		if len(eps) > 0 {
			primary = eps[0]
		}
		return source, primary
	}

	createBroker("broker-1", "broker-one", "broker.acme.example.test", domain.ProvisioningPending)
	if source, primary := brokerEndpoint(); source != "" || !strings.Contains(primary, "{tenantUid}") {
		t.Fatalf("pending broker must stay unresolved: source=%q primary=%q", source, primary)
	}
	if _, err := e.st.UpdateResourceObserved(ctx, "broker-1", 1, domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if source, _ := brokerEndpoint(); source != "" {
		t.Fatalf("failed broker resolved: source=%q", source)
	}
	if _, err := e.st.UpdateResourceObserved(ctx, "broker-1", 1, domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if source, primary := brokerEndpoint(); source != "resource" || primary != "https://broker.acme.example.test" {
		t.Fatalf("succeeded broker endpoint: source=%q primary=%q", source, primary)
	}
	createBroker("broker-2", "broker-two", "broker2.acme.example.test", domain.ProvisioningSucceeded)
	if source, primary := brokerEndpoint(); source != "" || !strings.Contains(primary, "{tenantUid}") {
		t.Fatalf("ambiguous broker resources must stay unresolved: source=%q primary=%q", source, primary)
	}
	if _, err := e.st.UpdateResourceObserved(ctx, "broker-2", 1, domain.ResourceStatus{ProvisioningState: domain.ProvisioningDeleting}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if source, primary := brokerEndpoint(); source != "resource" || primary != "https://broker.acme.example.test" {
		t.Fatalf("usable broker should resolve once other is deleting: source=%q primary=%q", source, primary)
	}
}
