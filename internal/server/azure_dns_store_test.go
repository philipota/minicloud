package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func seedAzureDNSOrg(t *testing.T, st interface {
	CreateProject(context.Context, domain.Project) error
	CreateResourceGroup(context.Context, domain.ResourceGroup) error
	EnsureDefaultSubscription(context.Context, string) (domain.Subscription, error)
}, tenantUID string) (domain.Project, domain.ResourceGroup) {
	t.Helper()
	ctx := context.Background()
	sub, err := st.EnsureDefaultSubscription(ctx, tenantUID)
	if err != nil {
		t.Fatal(err)
	}
	projectUID, _ := domain.NewUID()
	project := domain.Project{UID: projectUID, TenantUID: tenantUID, SubscriptionUID: sub.UID, Subscription: sub.Name, Name: "prod"}
	if err := st.CreateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	group := domain.ResourceGroup{UID: groupUID, ProjectUID: project.UID, Name: "rg-1"}
	if err := st.CreateResourceGroup(ctx, group); err != nil {
		t.Fatal(err)
	}
	return project, group
}

func TestAzureDNSStoreBackendZonesRecordsPaginationConflictsAndDelete(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	project, group := seedAzureDNSOrg(t, e.st, e.ten.UID)

	backend := NewStoreAzureDNSBackend(e.st)
	if _, _, err := NewStoreAzureDNSBackend(e.st, e.srv.deps.Resources).ListZones(ctx, azurecompat.DNSScope{SubscriptionID: "default", ResourceGroupName: "rg-1"}, azurecompat.DNSListOptions{}); err != nil {
		t.Fatalf("constructor with resources service: %v", err)
	}
	e.srv.SetAzureDNSBackend(backend)
	ts := httptest.NewServer(e.srv.AzureDNSHandler())
	t.Cleanup(ts.Close)

	const base = "/api/v1/dns/zones"
	const api = "?api-version=2023-07-01"
	const zoneCollection = base + "/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones"
	const zonePath = zoneCollection + "/example.com"
	const recordPath = zonePath + "/A/www"

	// Zone creation via Azure DNS writes a network/dns-zone resource.
	st, raw, hdr := serverAzureDNSRequest(t, http.MethodPut, ts.URL+zonePath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"location": "global",
		"tags":     map[string]string{"env": "prod"},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put zone=%d body=%s", st, raw)
	}
	zoneETag := hdr.Get("ETag")
	var zone azurecompat.DNSZone
	if err := json.Unmarshal(raw, &zone); err != nil {
		t.Fatal(err)
	}
	if zone.ID != "/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com" ||
		zone.Name != "example.com" || zone.Tags["env"] != "prod" || zone.ETag == "" || zone.ETag != zoneETag {
		t.Fatalf("zone=%+v etag=%q body=%s", zone, zoneETag, raw)
	}

	// Direct backend lookup with the tenant context works (and single-tenant
	// fallback also resolves the subscription without context).
	storedList, err := e.st.ListResources(ctx, e.ten.UID, project.UID, group.UID)
	if err != nil || len(storedList) != 1 {
		t.Fatalf("stored resources=%+v err=%v", storedList, err)
	}
	stored := storedList[0]
	if stored.Provider != "network" || stored.Type != "dns-zone" || stored.Spec == nil || !strings.Contains(string(stored.Spec), `"domain":"example.com"`) {
		t.Fatalf("stored zone resource=%+v spec=%s", stored, stored.Spec)
	}
	if _, ok := stored.Outputs["records"].(map[string]any); !ok {
		t.Fatalf("stored zone outputs missing records map: %+v", stored.Outputs)
	}
	if direct, err := backend.GetZone(WithAzureDNSTenant(ctx, e.ten.UID), azurecompat.DNSScope{SubscriptionID: "default", ResourceGroupName: "rg-1"}, "example.com"); err != nil || direct.Name != "example.com" {
		t.Fatalf("direct get zone=%+v err=%v", direct, err)
	}

	// Read is available to readers.
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"env":"prod"`) {
		t.Fatalf("reader get zone=%d body=%s", st, raw)
	}

	// Re-PUT updates tags/ETag and returns 200 because the zone existed.
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodPut, ts.URL+zonePath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"location": "global",
		"tags":     map[string]string{"env": "staging"},
	}), nil)
	if st != http.StatusOK {
		t.Fatalf("update zone=%d body=%s", st, raw)
	}
	if hdr.Get("ETag") == "" || hdr.Get("ETag") == zoneETag {
		t.Fatalf("zone ETag did not change: old=%q new=%q", zoneETag, hdr.Get("ETag"))
	}

	// Second zone enables zone pagination.
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPut, ts.URL+zoneCollection+"/other.example.com"+api, e.ownerToken, serverAzureDNSJSON(map[string]any{"location": "global"}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put other zone=%d body=%s", st, raw)
	}
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"?api-version=2023-07-01&$top=1", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list zones page1=%d body=%s", st, raw)
	}
	var zonePage struct {
		Value    []azurecompat.DNSZone `json:"value"`
		NextLink string                `json:"nextLink"`
	}
	if err := json.Unmarshal(raw, &zonePage); err != nil {
		t.Fatal(err)
	}
	if len(zonePage.Value) != 1 || zonePage.NextLink == "" || !strings.Contains(zonePage.NextLink, "skiptoken") {
		t.Fatalf("zone page1=%+v body=%s", zonePage, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePage.NextLink, e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list zones page2=%d body=%s", st, raw)
	}
	zonePage = struct {
		Value    []azurecompat.DNSZone `json:"value"`
		NextLink string                `json:"nextLink"`
	}{}
	if err := json.Unmarshal(raw, &zonePage); err != nil {
		t.Fatal(err)
	}
	if len(zonePage.Value) != 1 || zonePage.NextLink != "" {
		t.Fatalf("zone page2=%+v body=%s", zonePage, raw)
	}

	// Record set create/read/update with ETag, and MiniCloud-compatible output.
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodPut, ts.URL+recordPath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{
			"TTL":      300,
			"metadata": map[string]string{"owner": "api"},
			"ARecords": []map[string]any{{"ipv4Address": "192.0.2.10"}},
		},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put record=%d body=%s", st, raw)
	}
	recordETag := hdr.Get("ETag")
	var record azurecompat.DNSRecordSet
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if record.ID != "/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/A/www" ||
		record.Name != "www" || record.Type != "Microsoft.Network/dnsZones/A" || recordETag == "" ||
		record.Properties.TTL == nil || *record.Properties.TTL != 300 || len(record.Properties.ARecords) != 1 {
		t.Fatalf("record=%+v etag=%q body=%s", record, recordETag, raw)
	}

	updatedZone, err := e.st.GetResource(ctx, stored.UID)
	if err != nil {
		t.Fatal(err)
	}
	storeRecords, _ := updatedZone.Outputs["records"].(map[string]any)
	entry, ok := storeRecords["www/A"].(map[string]any)
	if !ok || entry["value"] != "192.0.2.10" || entry["name"] != "www" || entry["type"] != "A" {
		t.Fatalf("stored record entry=%+v all=%+v", entry, storeRecords)
	}

	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+recordPath+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), "192.0.2.10") || !strings.Contains(string(raw), `"owner":"api"`) {
		t.Fatalf("get record=%d body=%s", st, raw)
	}
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodPatch, ts.URL+recordPath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 600},
	}), map[string]string{"If-Match": recordETag})
	if st != http.StatusOK {
		t.Fatalf("patch record=%d body=%s", st, raw)
	}
	patchedETag := hdr.Get("ETag")
	var patched azurecompat.DNSRecordSet
	if err := json.Unmarshal(raw, &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Properties.TTL == nil || *patched.Properties.TTL != 600 || len(patched.Properties.ARecords) != 1 ||
		patched.Properties.Metadata["owner"] != "api" || patchedETag == "" || patchedETag == recordETag {
		t.Fatalf("patched record=%+v etag=%q body=%s", patched, patchedETag, raw)
	}

	// Add a TXT record and exercise record list pagination/filtering.
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPut, ts.URL+zonePath+"/TXT/@"+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{
			"TTL":        60,
			"TXTRecords": []map[string]any{{"value": []string{"v=spf1 -all"}}},
		},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put txt record=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/recordsets?api-version=2023-07-01&$top=1", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list records page1=%d body=%s", st, raw)
	}
	var recordPage struct {
		Value    []azurecompat.DNSRecordSet `json:"value"`
		NextLink string                     `json:"nextLink"`
	}
	if err := json.Unmarshal(raw, &recordPage); err != nil {
		t.Fatal(err)
	}
	if len(recordPage.Value) != 1 || recordPage.NextLink == "" {
		t.Fatalf("record page1=%+v body=%s", recordPage, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+recordPage.NextLink, e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list records page2=%d body=%s", st, raw)
	}
	recordPage = struct {
		Value    []azurecompat.DNSRecordSet `json:"value"`
		NextLink string                     `json:"nextLink"`
	}{}
	if err := json.Unmarshal(raw, &recordPage); err != nil {
		t.Fatal(err)
	}
	if len(recordPage.Value) != 1 || recordPage.NextLink != "" || recordPage.Value[0].Name != "@" {
		t.Fatalf("record page2=%+v body=%s", recordPage, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/A"+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"name":"www"`) || strings.Contains(string(raw), "v=spf1") {
		t.Fatalf("list records by type=%d body=%s", st, raw)
	}

	// ETag conflicts and malformed pagination tokens map to Azure errors.
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPatch, ts.URL+recordPath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 900},
	}), map[string]string{"If-Match": recordETag})
	if st != http.StatusPreconditionFailed || serverAzureDNSDecodeError(t, raw).Error.Code != "PreconditionFailed" {
		t.Fatalf("stale record patch=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPatch, ts.URL+zonePath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"tags": map[string]string{"env": "stale"},
	}), map[string]string{"If-Match": `"stale"`})
	if st != http.StatusPreconditionFailed || serverAzureDNSDecodeError(t, raw).Error.Code != "PreconditionFailed" {
		t.Fatalf("stale zone patch=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/recordsets?api-version=2023-07-01&$skiptoken"+"="+"not-a-token", e.readerToken, nil, nil)
	if st != http.StatusBadRequest || serverAzureDNSDecodeError(t, raw).Error.Code != "InvalidRequest" {
		t.Fatalf("bad token list=%d body=%s", st, raw)
	}

	// Delete record set then zone; both disappear from the store.
	st, raw, _ = serverAzureDNSRequest(t, http.MethodDelete, ts.URL+recordPath+api, e.ownerToken, nil, map[string]string{"If-Match": patchedETag})
	if st != http.StatusNoContent {
		t.Fatalf("delete record=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+recordPath+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("get deleted record=%d body=%s", st, raw)
	}
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+api, e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("get zone before delete=%d body=%s", st, raw)
	}
	zoneETag = hdr.Get("ETag")
	st, raw, _ = serverAzureDNSRequest(t, http.MethodDelete, ts.URL+zonePath+api, e.ownerToken, nil, map[string]string{"If-Match": zoneETag})
	if st != http.StatusNoContent {
		t.Fatalf("delete zone=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("get deleted zone=%d body=%s", st, raw)
	}
	if _, err := e.st.GetResource(ctx, stored.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted zone still in store: %v", err)
	}

	// Deleting a zone cascades its stored records.
	otherZonePath := zoneCollection + "/other.example.com"
	otherRecordPath := otherZonePath + "/A/api"
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPut, ts.URL+otherRecordPath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 30, "ARecords": []map[string]any{{"ipv4Address": "192.0.2.20"}}},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put other record=%d body=%s", st, raw)
	}
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodGet, ts.URL+otherZonePath+api, e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("get other zone=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodDelete, ts.URL+otherZonePath+api, e.ownerToken, nil, map[string]string{"If-Match": hdr.Get("ETag")})
	if st != http.StatusNoContent {
		t.Fatalf("delete other zone=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+otherRecordPath+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("record after zone delete=%d body=%s", st, raw)
	}
}

func TestAzureDNSStoreBackendTenantIsolation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	seedAzureDNSOrg(t, e.st, e.ten.UID)
	backend := NewStoreAzureDNSBackend(e.st)
	e.srv.SetAzureDNSBackend(backend)
	ts := httptest.NewServer(e.srv.AzureDNSHandler())
	t.Cleanup(ts.Close)

	const base = "/api/v1/dns/zones"
	const api = "?api-version=2023-07-01"
	const zoneCollection = base + "/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones"
	const acmeZone = zoneCollection + "/acme.example.com"

	st, raw, _ := serverAzureDNSRequest(t, http.MethodPut, ts.URL+acmeZone+api, e.ownerToken, serverAzureDNSJSON(map[string]any{"location": "global"}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put acme zone=%d body=%s", st, raw)
	}

	// A second tenant has the same subscription/group names and its own zone.
	otherUID, _ := domain.NewUID()
	otherTenant := domain.Tenant{UID: otherUID, Name: "globex"}
	if err := e.st.CreateTenant(ctx, otherTenant); err != nil {
		t.Fatal(err)
	}
	seedAzureDNSOrg(t, e.st, otherTenant.UID)
	otherCtx := WithAzureDNSTenant(ctx, otherTenant.UID)
	otherScope := azurecompat.DNSScope{SubscriptionID: "default", ResourceGroupName: "rg-1"}
	if _, err := backend.CreateOrUpdateZone(otherCtx, otherScope, azurecompat.DNSZone{Name: "secret.example.com"}); err != nil {
		t.Fatalf("create other tenant zone=%v", err)
	}
	ttl := int64(60)
	if _, err := backend.CreateOrUpdateRecordSet(otherCtx, otherScope, "secret.example.com", azurecompat.DNSRecordSet{
		Name: "private",
		Type: "A",
		Properties: azurecompat.DNSRecordSetProperties{
			TTL:      &ttl,
			ARecords: []azurecompat.DNSARecord{{IPv4Address: "203.0.113.55"}},
		},
	}); err != nil {
		t.Fatalf("create other tenant record=%v", err)
	}

	// Tenant A cannot read the other tenant's zone or record.
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"/secret.example.com"+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), "203.0.113.55") {
		t.Fatalf("cross-tenant zone get=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"/secret.example.com/A/private"+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), "203.0.113.55") {
		t.Fatalf("cross-tenant record get=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+api, e.ownerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), "acme.example.com") || strings.Contains(string(raw), "secret.example.com") {
		t.Fatalf("cross-tenant zone list=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+acmeZone+"/recordsets"+api, e.ownerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), "203.0.113.55") || strings.Contains(string(raw), "private") {
		t.Fatalf("cross-tenant record list=%d body=%s", st, raw)
	}

	// A missing tenant context cannot guess between two matching subscriptions.
	if _, err := backend.GetZone(ctx, otherScope, "acme.example.com"); !errors.Is(err, azurecompat.ErrDNSZoneNotFound) {
		t.Fatalf("ambiguous tenantless lookup err=%v", err)
	}
}
