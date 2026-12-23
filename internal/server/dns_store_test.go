package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func seedDNSOrg(t *testing.T, st interface {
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

func TestDNSStoreBackendZonesRecordsPaginationConflictsAndDelete(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	project, group := seedDNSOrg(t, e.st, e.ten.UID)

	backend := NewStoreDNSBackend(e.st)
	if _, _, err := NewStoreDNSBackend(e.st, e.srv.deps.Resources).ListZones(ctx, cloudcompat.DNSScope{SubscriptionID: "default", ResourceGroupName: "rg-1"}, cloudcompat.DNSListOptions{}); err != nil {
		t.Fatalf("constructor with resources service: %v", err)
	}
	e.srv.SetDNSBackend(backend)
	ts := httptest.NewServer(e.srv.DNSHandler())
	t.Cleanup(ts.Close)

	const base = "/api/v1/dns/zones"
	const api = "?api-version=2023-07-01"
	const zoneCollection = base + "/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones"
	const zonePath = zoneCollection + "/example.com"
	const recordPath = zonePath + "/A/www"

	// Zone creation via Cloud DNS writes a network/dns-zone resource.
	st, raw, hdr := serverDNSRequest(t, http.MethodPut, ts.URL+zonePath+api, e.ownerToken, serverDNSJSON(map[string]any{
		"location": "global",
		"tags":     map[string]string{"env": "prod"},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put zone=%d body=%s", st, raw)
	}
	zoneETag := hdr.Get("ETag")
	var zone cloudcompat.DNSZone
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
	if direct, err := backend.GetZone(WithDNSTenant(ctx, e.ten.UID), cloudcompat.DNSScope{SubscriptionID: "default", ResourceGroupName: "rg-1"}, "example.com"); err != nil || direct.Name != "example.com" {
		t.Fatalf("direct get zone=%+v err=%v", direct, err)
	}

	// Read is available to readers.
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zonePath+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"env":"prod"`) {
		t.Fatalf("reader get zone=%d body=%s", st, raw)
	}

	// Re-PUT updates tags/ETag and returns 200 because the zone existed.
	st, raw, hdr = serverDNSRequest(t, http.MethodPut, ts.URL+zonePath+api, e.ownerToken, serverDNSJSON(map[string]any{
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
	st, raw, _ = serverDNSRequest(t, http.MethodPut, ts.URL+zoneCollection+"/other.example.com"+api, e.ownerToken, serverDNSJSON(map[string]any{"location": "global"}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put other zone=%d body=%s", st, raw)
	}
	st, raw, hdr = serverDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"?api-version=2023-07-01&$top=1", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list zones page1=%d body=%s", st, raw)
	}
	var zonePage struct {
		Value    []cloudcompat.DNSZone `json:"value"`
		NextLink string                `json:"nextLink"`
	}
	if err := json.Unmarshal(raw, &zonePage); err != nil {
		t.Fatal(err)
	}
	if len(zonePage.Value) != 1 || zonePage.NextLink == "" || !strings.Contains(zonePage.NextLink, "skiptoken") {
		t.Fatalf("zone page1=%+v body=%s", zonePage, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zonePage.NextLink, e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list zones page2=%d body=%s", st, raw)
	}
	zonePage = struct {
		Value    []cloudcompat.DNSZone `json:"value"`
		NextLink string                `json:"nextLink"`
	}{}
	if err := json.Unmarshal(raw, &zonePage); err != nil {
		t.Fatal(err)
	}
	if len(zonePage.Value) != 1 || zonePage.NextLink != "" {
		t.Fatalf("zone page2=%+v body=%s", zonePage, raw)
	}

	// Record set create/read/update with ETag, and MiniCloud-compatible output.
	st, raw, hdr = serverDNSRequest(t, http.MethodPut, ts.URL+recordPath+api, e.ownerToken, serverDNSJSON(map[string]any{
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
	var record cloudcompat.DNSRecordSet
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

	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+recordPath+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), "192.0.2.10") || !strings.Contains(string(raw), `"owner":"api"`) {
		t.Fatalf("get record=%d body=%s", st, raw)
	}
	st, raw, hdr = serverDNSRequest(t, http.MethodPatch, ts.URL+recordPath+api, e.ownerToken, serverDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 600},
	}), map[string]string{"If-Match": recordETag})
	if st != http.StatusOK {
		t.Fatalf("patch record=%d body=%s", st, raw)
	}
	patchedETag := hdr.Get("ETag")
	var patched cloudcompat.DNSRecordSet
	if err := json.Unmarshal(raw, &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Properties.TTL == nil || *patched.Properties.TTL != 600 || len(patched.Properties.ARecords) != 1 ||
		patched.Properties.Metadata["owner"] != "api" || patchedETag == "" || patchedETag == recordETag {
		t.Fatalf("patched record=%+v etag=%q body=%s", patched, patchedETag, raw)
	}

	// Add a TXT record and exercise record list pagination/filtering.
	st, raw, _ = serverDNSRequest(t, http.MethodPut, ts.URL+zonePath+"/TXT/@"+api, e.ownerToken, serverDNSJSON(map[string]any{
		"properties": map[string]any{
			"TTL":        60,
			"TXTRecords": []map[string]any{{"value": []string{"v=spf1 -all"}}},
		},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put txt record=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/recordsets?api-version=2023-07-01&$top=1", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list records page1=%d body=%s", st, raw)
	}
	var recordPage struct {
		Value    []cloudcompat.DNSRecordSet `json:"value"`
		NextLink string                     `json:"nextLink"`
	}
	if err := json.Unmarshal(raw, &recordPage); err != nil {
		t.Fatal(err)
	}
	if len(recordPage.Value) != 1 || recordPage.NextLink == "" {
		t.Fatalf("record page1=%+v body=%s", recordPage, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+recordPage.NextLink, e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list records page2=%d body=%s", st, raw)
	}
	recordPage = struct {
		Value    []cloudcompat.DNSRecordSet `json:"value"`
		NextLink string                     `json:"nextLink"`
	}{}
	if err := json.Unmarshal(raw, &recordPage); err != nil {
		t.Fatal(err)
	}
	if len(recordPage.Value) != 1 || recordPage.NextLink != "" || recordPage.Value[0].Name != "@" {
		t.Fatalf("record page2=%+v body=%s", recordPage, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/A"+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"name":"www"`) || strings.Contains(string(raw), "v=spf1") {
		t.Fatalf("list records by type=%d body=%s", st, raw)
	}

	// ETag conflicts and malformed pagination tokens map to Cloud errors.
	st, raw, _ = serverDNSRequest(t, http.MethodPatch, ts.URL+recordPath+api, e.ownerToken, serverDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 900},
	}), map[string]string{"If-Match": recordETag})
	if st != http.StatusPreconditionFailed || serverDNSDecodeError(t, raw).Error.Code != "PreconditionFailed" {
		t.Fatalf("stale record patch=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodPatch, ts.URL+zonePath+api, e.ownerToken, serverDNSJSON(map[string]any{
		"tags": map[string]string{"env": "stale"},
	}), map[string]string{"If-Match": `"stale"`})
	if st != http.StatusPreconditionFailed || serverDNSDecodeError(t, raw).Error.Code != "PreconditionFailed" {
		t.Fatalf("stale zone patch=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/recordsets?api-version=2023-07-01&$skiptoken"+"="+"not-a-token", e.readerToken, nil, nil)
	if st != http.StatusBadRequest || serverDNSDecodeError(t, raw).Error.Code != "InvalidRequest" {
		t.Fatalf("bad token list=%d body=%s", st, raw)
	}

	// Delete record set then zone; both disappear from the store.
	st, raw, _ = serverDNSRequest(t, http.MethodDelete, ts.URL+recordPath+api, e.ownerToken, nil, map[string]string{"If-Match": patchedETag})
	if st != http.StatusNoContent {
		t.Fatalf("delete record=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+recordPath+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("get deleted record=%d body=%s", st, raw)
	}
	st, raw, hdr = serverDNSRequest(t, http.MethodGet, ts.URL+zonePath+api, e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("get zone before delete=%d body=%s", st, raw)
	}
	zoneETag = hdr.Get("ETag")
	st, raw, _ = serverDNSRequest(t, http.MethodDelete, ts.URL+zonePath+api, e.ownerToken, nil, map[string]string{"If-Match": zoneETag})
	if st != http.StatusNoContent {
		t.Fatalf("delete zone=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zonePath+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("get deleted zone=%d body=%s", st, raw)
	}
	if _, err := e.st.GetResource(ctx, stored.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted zone still in store: %v", err)
	}

	// Deleting a zone cascades its stored records.
	otherZonePath := zoneCollection + "/other.example.com"
	otherRecordPath := otherZonePath + "/A/api"
	st, raw, _ = serverDNSRequest(t, http.MethodPut, ts.URL+otherRecordPath+api, e.ownerToken, serverDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 30, "ARecords": []map[string]any{{"ipv4Address": "192.0.2.20"}}},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put other record=%d body=%s", st, raw)
	}
	st, raw, hdr = serverDNSRequest(t, http.MethodGet, ts.URL+otherZonePath+api, e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("get other zone=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodDelete, ts.URL+otherZonePath+api, e.ownerToken, nil, map[string]string{"If-Match": hdr.Get("ETag")})
	if st != http.StatusNoContent {
		t.Fatalf("delete other zone=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+otherRecordPath+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("record after zone delete=%d body=%s", st, raw)
	}
}

func TestDNSStoreBackendTenantIsolation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	seedDNSOrg(t, e.st, e.ten.UID)
	backend := NewStoreDNSBackend(e.st)
	e.srv.SetDNSBackend(backend)
	ts := httptest.NewServer(e.srv.DNSHandler())
	t.Cleanup(ts.Close)

	const base = "/api/v1/dns/zones"
	const api = "?api-version=2023-07-01"
	const zoneCollection = base + "/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones"
	const acmeZone = zoneCollection + "/acme.example.com"

	st, raw, _ := serverDNSRequest(t, http.MethodPut, ts.URL+acmeZone+api, e.ownerToken, serverDNSJSON(map[string]any{"location": "global"}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put acme zone=%d body=%s", st, raw)
	}

	// A second tenant has the same subscription/group names and its own zone.
	otherUID, _ := domain.NewUID()
	otherTenant := domain.Tenant{UID: otherUID, Name: "globex"}
	if err := e.st.CreateTenant(ctx, otherTenant); err != nil {
		t.Fatal(err)
	}
	seedDNSOrg(t, e.st, otherTenant.UID)
	otherCtx := WithDNSTenant(ctx, otherTenant.UID)
	otherScope := cloudcompat.DNSScope{SubscriptionID: "default", ResourceGroupName: "rg-1"}
	if _, err := backend.CreateOrUpdateZone(otherCtx, otherScope, cloudcompat.DNSZone{Name: "secret.example.com"}); err != nil {
		t.Fatalf("create other tenant zone=%v", err)
	}
	ttl := int64(60)
	if _, err := backend.CreateOrUpdateRecordSet(otherCtx, otherScope, "secret.example.com", cloudcompat.DNSRecordSet{
		Name: "private",
		Type: "A",
		Properties: cloudcompat.DNSRecordSetProperties{
			TTL:      &ttl,
			ARecords: []cloudcompat.DNSARecord{{IPv4Address: "203.0.113.55"}},
		},
	}); err != nil {
		t.Fatalf("create other tenant record=%v", err)
	}

	// Tenant A cannot read the other tenant's zone or record.
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"/secret.example.com"+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), "203.0.113.55") {
		t.Fatalf("cross-tenant zone get=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"/secret.example.com/A/private"+api, e.ownerToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), "203.0.113.55") {
		t.Fatalf("cross-tenant record get=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+api, e.ownerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), "acme.example.com") || strings.Contains(string(raw), "secret.example.com") {
		t.Fatalf("cross-tenant zone list=%d body=%s", st, raw)
	}
	st, raw, _ = serverDNSRequest(t, http.MethodGet, ts.URL+acmeZone+"/recordsets"+api, e.ownerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), "203.0.113.55") || strings.Contains(string(raw), "private") {
		t.Fatalf("cross-tenant record list=%d body=%s", st, raw)
	}

	// A missing tenant context cannot guess between two matching subscriptions.
	if _, err := backend.GetZone(ctx, otherScope, "acme.example.com"); !errors.Is(err, cloudcompat.ErrDNSZoneNotFound) {
		t.Fatalf("ambiguous tenantless lookup err=%v", err)
	}
}

func TestDNSStoreBackendLegacyAzurePropertiesFallback(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	project, group := seedDNSOrg(t, e.st, e.ten.UID)
	tenantCtx := WithDNSTenant(ctx, e.ten.UID)
	backend := NewStoreDNSBackend(e.st)
	scope := cloudcompat.DNSScope{SubscriptionID: "default", ResourceGroupName: "rg-1"}
	const zone = "legacy.example.com"

	if _, err := backend.CreateOrUpdateZone(tenantCtx, scope, cloudcompat.DNSZone{Name: zone}); err != nil {
		t.Fatalf("create zone: %v", err)
	}
	ttl := int64(600)
	if _, err := backend.CreateOrUpdateRecordSet(tenantCtx, scope, zone, cloudcompat.DNSRecordSet{
		Name: "www",
		Type: "A",
		Properties: cloudcompat.DNSRecordSetProperties{
			TTL:      &ttl,
			Metadata: map[string]string{"owner": "legacy"},
			ARecords: []cloudcompat.DNSARecord{{IPv4Address: "192.0.2.44"}},
		},
	}); err != nil {
		t.Fatalf("create record: %v", err)
	}

	resources, err := e.st.ListResources(ctx, e.ten.UID, project.UID, group.UID)
	if err != nil || len(resources) != 1 {
		t.Fatalf("list resources=%+v err=%v", resources, err)
	}
	resource := resources[0]
	records := storeDNSRecordsMap(resource.Outputs)
	entry, ok := records["www/A"].(map[string]any)
	if !ok {
		t.Fatalf("stored record entry missing: %+v", records)
	}
	newProps, hasNewProps := entry["dnsProperties"]
	if !hasNewProps {
		t.Fatalf("new record entry missing dnsProperties: %+v", entry)
	}
	if _, hasLegacyProps := entry["azureProperties"]; hasLegacyProps {
		t.Fatalf("new record entry unexpectedly has azureProperties: %+v", entry)
	}

	// Simulate a resource persisted before the key rename and make the scalar
	// fields disagree so a decode that ignores azureProperties is detected.
	delete(entry, "dnsProperties")
	entry["azureProperties"] = newProps
	entry["value"] = "192.0.2.99"
	entry["ttl"] = int64(30)
	entry["metadata"] = map[string]any{"owner": "scalar"}
	resource.Outputs["records"] = records
	if _, err := e.st.UpdateResourceObserved(ctx, resource.UID, resource.Generation, resource.Status, resource.Outputs, resource.SecretRefs); err != nil {
		t.Fatalf("persist legacy resource: %v", err)
	}

	legacyRead, err := backend.GetRecordSet(tenantCtx, scope, zone, "A", "www")
	if err != nil {
		t.Fatalf("get legacy record: %v", err)
	}
	if legacyRead.Properties.TTL == nil || *legacyRead.Properties.TTL != 600 ||
		legacyRead.Properties.Metadata["owner"] != "legacy" ||
		len(legacyRead.Properties.ARecords) != 1 || legacyRead.Properties.ARecords[0].IPv4Address != "192.0.2.44" {
		t.Fatalf("legacy record properties=%+v", legacyRead.Properties)
	}

	// A nil dnsProperties value also falls back to the legacy key safely.
	entry["dnsProperties"] = nil
	resource.Outputs["records"] = records
	if _, err := e.st.UpdateResourceObserved(ctx, resource.UID, resource.Generation, resource.Status, resource.Outputs, resource.SecretRefs); err != nil {
		t.Fatalf("persist nil dnsProperties resource: %v", err)
	}
	nilRead, err := backend.GetRecordSet(tenantCtx, scope, zone, "A", "www")
	if err != nil {
		t.Fatalf("get record with nil dnsProperties: %v", err)
	}
	if nilRead.Properties.TTL == nil || *nilRead.Properties.TTL != 600 || len(nilRead.Properties.ARecords) != 1 || nilRead.Properties.ARecords[0].IPv4Address != "192.0.2.44" {
		t.Fatalf("nil dnsProperties record properties=%+v", nilRead.Properties)
	}

	updatedTTL := int64(900)
	updated, err := backend.UpdateRecordSet(tenantCtx, scope, zone, "A", "www", cloudcompat.DNSRecordSetProperties{TTL: &updatedTTL})
	if err != nil {
		t.Fatalf("update legacy record: %v", err)
	}
	if updated.Properties.TTL == nil || *updated.Properties.TTL != 900 ||
		updated.Properties.Metadata["owner"] != "legacy" ||
		len(updated.Properties.ARecords) != 1 || updated.Properties.ARecords[0].IPv4Address != "192.0.2.44" {
		t.Fatalf("updated record properties=%+v", updated.Properties)
	}
	reloaded, err := e.st.GetResource(ctx, resource.UID)
	if err != nil {
		t.Fatalf("reload resource: %v", err)
	}
	reloadedEntry, ok := storeDNSRecordsMap(reloaded.Outputs)["www/A"].(map[string]any)
	if !ok {
		t.Fatalf("reloaded record entry missing: %+v", reloaded.Outputs)
	}
	if _, ok := reloadedEntry["dnsProperties"]; !ok {
		t.Fatalf("updated record entry missing dnsProperties: %+v", reloadedEntry)
	}
	if _, ok := reloadedEntry["azureProperties"]; ok {
		t.Fatalf("updated record entry still has azureProperties: %+v", reloadedEntry)
	}
}
