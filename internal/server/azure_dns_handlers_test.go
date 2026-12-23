package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
)

func serverAzureDNSRequest(t *testing.T, method, url, token string, body []byte, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw, res.Header
}

func serverAzureDNSDecodeError(t *testing.T, raw []byte) azurecompat.ErrorResponse {
	t.Helper()
	var env azurecompat.ErrorResponse
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode Azure DNS error %q: %v", string(raw), err)
	}
	return env
}

func serverAzureDNSJSON(body any) []byte {
	if body == nil {
		return nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return raw
}

func TestAzureDNSHandlerZonesRecordsPaginationRBACAndErrors(t *testing.T) {
	e := newEnv(t)
	backend := azurecompat.NewInMemoryDNSBackend()
	e.srv.SetAzureDNSBackend(backend)
	ts := httptest.NewServer(e.srv.AzureDNSHandler())
	t.Cleanup(ts.Close)
	const base = "/api/v1/dns/zones"
	const api = "?api-version=2023-07-01"
	const zoneCollection = base + "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones"
	const zonePath = zoneCollection + "/example.com"
	const recordPath = zonePath + "/A/www"

	// s.auth rejects unauthenticated callers.
	st, raw, _ := serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+api, "", nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("unauth get zone=%d body=%s", st, raw)
	}

	// Missing and unsupported api-version produce Azure error envelopes.
	st, raw, hdr := serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection, e.ownerToken, nil, nil)
	if st != http.StatusBadRequest || hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing api-version=%d headers=%v body=%s", st, hdr, raw)
	}
	if env := serverAzureDNSDecodeError(t, raw); env.Error.Code != "MissingApiVersionParameter" {
		t.Fatalf("missing api-version error=%+v", env)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"?api-version=1999-01-01", e.ownerToken, nil, nil)
	if st != http.StatusBadRequest {
		t.Fatalf("invalid api-version=%d body=%s", st, raw)
	}
	if env := serverAzureDNSDecodeError(t, raw); env.Error.Code != "InvalidApiVersionParameter" {
		t.Fatalf("invalid api-version error=%+v", env)
	}

	// Owner creates a zone (201 + ETag) and can read it; reader can read it.
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodPut, ts.URL+zonePath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"location": "global",
		"tags":     map[string]string{"env": "prod"},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put zone=%d body=%s", st, raw)
	}
	zoneETag := hdr.Get("ETag")
	if zoneETag == "" || hdr.Get("x-ms-request-id") == "" || hdr.Get("x-ms-version") != "2023-07-01" {
		t.Fatalf("put zone headers=%v", hdr)
	}
	var zone azurecompat.DNSZone
	if err := json.Unmarshal(raw, &zone); err != nil {
		t.Fatal(err)
	}
	if zone.ID != "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com" ||
		zone.Name != "example.com" || zone.Tags["env"] != "prod" || zone.ETag != zoneETag {
		t.Fatalf("put zone body=%s", raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"env":"prod"`) {
		t.Fatalf("reader get zone=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPut, ts.URL+zonePath+api, e.readerToken, serverAzureDNSJSON(map[string]any{"tags": map[string]string{"hack": "secret-zone-tag"}}), nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "secret-zone-tag") {
		t.Fatalf("reader put zone=%d body=%s", st, raw)
	}
	if env := serverAzureDNSDecodeError(t, raw); env.Error.Code != "AuthorizationFailed" {
		t.Fatalf("reader put zone error=%+v", env)
	}

	// A second zone enables $top/$skiptoken pagination with nextLink.
	otherZonePath := zoneCollection + "/other.example.com"
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPut, ts.URL+otherZonePath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{"location": "global"}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put other zone=%d body=%s", st, raw)
	}
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zoneCollection+"?api-version=2023-07-01&$top=1", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list zones page1=%d body=%s", st, raw)
	}
	var page struct {
		Value    []azurecompat.DNSZone `json:"value"`
		NextLink string                `json:"nextLink"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Value) != 1 || page.NextLink == "" || !strings.Contains(page.NextLink, "skiptoken") {
		t.Fatalf("zone page1=%+v body=%s", page, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+page.NextLink, e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list zones page2=%d body=%s", st, raw)
	}
	page = struct {
		Value    []azurecompat.DNSZone `json:"value"`
		NextLink string                `json:"nextLink"`
	}{}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Value) != 1 || page.NextLink != "" {
		t.Fatalf("zone page2=%+v body=%s", page, raw)
	}

	// Record set create, get, patch with If-Match, list and stale precondition.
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
	if recordETag == "" {
		t.Fatalf("record ETag missing headers=%v", hdr)
	}
	var record azurecompat.DNSRecordSet
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if record.ID != "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/A/www" ||
		record.Name != "www" || record.Type != "Microsoft.Network/dnsZones/A" || record.Properties.TTL == nil || *record.Properties.TTL != 300 {
		t.Fatalf("put record body=%s", raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+recordPath+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), "192.0.2.10") {
		t.Fatalf("get record=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPatch, ts.URL+recordPath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 600},
	}), map[string]string{"If-Match": recordETag})
	if st != http.StatusOK {
		t.Fatalf("patch record=%d body=%s", st, raw)
	}
	var patched azurecompat.DNSRecordSet
	if err := json.Unmarshal(raw, &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Properties.TTL == nil || *patched.Properties.TTL != 600 || len(patched.Properties.ARecords) != 1 || patched.Properties.Metadata["owner"] != "api" {
		t.Fatalf("patched record=%+v body=%s", patched, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPatch, ts.URL+recordPath+api, e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 900},
	}), map[string]string{"If-Match": `"stale"`})
	if st != http.StatusPreconditionFailed {
		t.Fatalf("stale patch record=%d body=%s", st, raw)
	}
	if env := serverAzureDNSDecodeError(t, raw); env.Error.Code != "PreconditionFailed" {
		t.Fatalf("stale patch error=%+v", env)
	}

	// List record sets by type and all recordsets.
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/A"+api, e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"name":"www"`) || hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("list records by type=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPut, ts.URL+zonePath+"/TXT/@?api-version=2023-07-01", e.ownerToken, serverAzureDNSJSON(map[string]any{
		"properties": map[string]any{"TTL": 60, "TXTRecords": []map[string]any{{"value": []string{"v=spf1 -all"}}}},
	}), nil)
	if st != http.StatusCreated {
		t.Fatalf("put txt record=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+zonePath+"/recordsets?api-version=2023-07-01&$top=1", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list recordsets=%d body=%s", st, raw)
	}
	var recordsPage struct {
		Value    []azurecompat.DNSRecordSet `json:"value"`
		NextLink string                     `json:"nextLink"`
	}
	if err := json.Unmarshal(raw, &recordsPage); err != nil {
		t.Fatal(err)
	}
	if len(recordsPage.Value) != 1 || recordsPage.NextLink == "" {
		t.Fatalf("records page=%+v body=%s", recordsPage, raw)
	}

	// Scoped Azure token mapping: management audience accepted, storage refused.
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	ownerUID := me["uid"].(string)
	managementToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "dns-client", []string{azurecompat.AudienceManagement + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPatch, ts.URL+zonePath+api, managementToken, serverAzureDNSJSON(map[string]any{
		"tags": map[string]string{"env": "staging"},
	}), map[string]string{"If-Match": zoneETag})
	if st != http.StatusOK {
		t.Fatalf("management scope zone patch=%d body=%s", st, raw)
	}
	storageToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "dns-client", []string{azurecompat.AudienceStorage + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = serverAzureDNSRequest(t, http.MethodPatch, ts.URL+zonePath+api, storageToken, serverAzureDNSJSON(map[string]any{
		"tags": map[string]string{"env": "wrong-scope"},
	}), nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "wrong-scope") {
		t.Fatalf("storage scope zone patch=%d body=%s", st, raw)
	}

	// Tenant-level /providers path uses query scope parameters and defaults.
	st, raw, _ = serverAzureDNSRequest(t, http.MethodGet, ts.URL+base+"/providers/Microsoft.Network/dnsZones/example.com?subscriptionId=sub-1&resourceGroupName=rg-1&api-version=2023-07-01", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"name":"example.com"`) {
		t.Fatalf("tenant-level get zone=%d body=%s", st, raw)
	}

	// Errors: missing zone/record, malformed path, method not allowed.
	cases := []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
		wantCode   string
	}{
		{"missing zone", http.MethodGet, zoneCollection + "/missing.example.com" + api, nil, http.StatusNotFound, "NotFound"},
		{"missing record", http.MethodGet, zonePath + "/A/missing" + api, nil, http.StatusNotFound, "NotFound"},
		{"invalid record type", http.MethodGet, zonePath + "/MYSQL/www" + api, nil, http.StatusBadRequest, "InvalidRequest"},
		{"malformed path", http.MethodGet, base + "/not-a-dns-path" + api, nil, http.StatusBadRequest, "InvalidResourceId"},
		{"method not allowed", http.MethodPost, zonePath + api, []byte(`{}`), http.StatusMethodNotAllowed, "MethodNotAllowed"},
		{"invalid body", http.MethodPut, zoneCollection + "/broken.example.com" + api, []byte(`{"unknown":true}`), http.StatusBadRequest, "InvalidRequest"},
		{"delete with stale if-match", http.MethodDelete, recordPath + api, nil, http.StatusPreconditionFailed, "PreconditionFailed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{}
			if tc.name == "delete with stale if-match" {
				headers["If-Match"] = `"stale"`
			}
			st, raw, hdr := serverAzureDNSRequest(t, tc.method, ts.URL+tc.path, e.ownerToken, tc.body, headers)
			if st != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", st, tc.wantStatus, raw)
			}
			if hdr.Get("x-ms-request-id") == "" {
				t.Fatalf("missing x-ms-request-id: %v", hdr)
			}
			env := serverAzureDNSDecodeError(t, raw)
			if env.Error.Code != tc.wantCode || env.Error.RequestID == "" || env.Error.InnerError == nil {
				t.Fatalf("error=%+v body=%s", env, raw)
			}
		})
	}

	// DELETE record set and zone return 204 and then 404.
	st, raw, hdr = serverAzureDNSRequest(t, http.MethodGet, ts.URL+recordPath+api, e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("get before delete=%d body=%s", st, raw)
	}
	recordETag = hdr.Get("ETag")
	st, raw, _ = serverAzureDNSRequest(t, http.MethodDelete, ts.URL+recordPath+api, e.ownerToken, nil, map[string]string{"If-Match": recordETag})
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

	// Audit contains request metadata but never zone tags or record values.
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := string(mustJSON(events))
	for _, forbidden := range []string{"192.0.2.10", "v=spf1", "secret-zone-tag", "wrong-scope"} {
		if strings.Contains(auditJSON, forbidden) {
			t.Fatalf("audit leaked %q: %s", forbidden, auditJSON)
		}
	}
	dnsAudits := 0
	for _, ev := range events {
		if ev.Action == "azure.dns.request" {
			dnsAudits++
			if _, ok := ev.Details["tags"]; ok {
				t.Fatalf("audit contains tags: %+v", ev)
			}
			if _, ok := ev.Details["records"]; ok {
				t.Fatalf("audit contains records: %+v", ev)
			}
		}
	}
	if dnsAudits == 0 {
		t.Fatal("missing azure.dns.request audit events")
	}
}

func TestAzureDNSHandlerBackendNotConfigured(t *testing.T) {
	e := newEnv(t)
	e.srv.SetAzureDNSBackend(nil)
	ts := httptest.NewServer(e.srv.AzureDNSHandler())
	t.Cleanup(ts.Close)
	st, raw, hdr := serverAzureDNSRequest(t, http.MethodGet, ts.URL+"/api/v1/dns/zones/subscriptions/s/resourceGroups/rg/providers/Microsoft.Network/dnsZones?api-version=2023-07-01", e.ownerToken, nil, nil)
	if st != http.StatusServiceUnavailable {
		t.Fatalf("no backend status=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing request id: %v", hdr)
	}
	if env := serverAzureDNSDecodeError(t, raw); env.Error.Code != "ServiceUnavailable" {
		t.Fatalf("no backend error=%+v", env)
	}
}
