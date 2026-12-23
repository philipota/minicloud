package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
)

func armServerRequest(t *testing.T, method, url, token string, body []byte) (int, []byte, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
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

func decodeResourceError(t *testing.T, raw []byte) cloudcompat.ErrorResponse {
	t.Helper()
	var out cloudcompat.ErrorResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode resource error %q: %v", string(raw), err)
	}
	return out
}

func TestResourceRouterResourceLookupRBACAndCloudErrors(t *testing.T) {
	e := newEnv(t)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil); st != http.StatusCreated {
		t.Fatalf("project create=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil); st != http.StatusCreated {
		t.Fatalf("group create=%d %v", st, body)
	}
	resourceBase := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ := e.do("PUT", resourceBase, e.ownerToken, map[string]any{
		"plan":     "small",
		"location": "local",
		"tags":     map[string]string{"env": "prod"},
		"spec":     map[string]any{"storageGb": 10},
	}, nil)
	if st != http.StatusAccepted {
		t.Fatalf("resource put=%d %v", st, body)
	}
	opID := body["operation"].(map[string]any)["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil); st != http.StatusOK {
		t.Fatalf("operation run=%d %v", st, body)
	}

	stranger, _ := e.st.UpsertUserBySubject(context.Background(), e.ten.UID, "arm-stranger", "arm-stranger@example.test", "Stranger", nil)
	strangerToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), stranger.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(e.srv.ResourceAPIHandler())
	t.Cleanup(ts.Close)
	armPath := "/subscriptions/default/resourceGroups/data/providers/db/postgresql/orders?api-version=2024-01-01"

	// Owner reads an ARM-shaped projection of the stored resource.
	st, raw, hdr := armServerRequest(t, http.MethodGet, ts.URL+armPath, e.ownerToken, nil)
	if st != http.StatusOK {
		t.Fatalf("arm owner get=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" || hdr.Get("x-ms-version") != "2024-01-01" {
		t.Fatalf("arm headers=%v", hdr)
	}
	var resource map[string]any
	if err := json.Unmarshal(raw, &resource); err != nil {
		t.Fatal(err)
	}
	if resource["id"] != "/subscriptions/default/resourceGroups/data/providers/db/postgresql/orders" {
		t.Fatalf("arm id=%v body=%s", resource["id"], raw)
	}
	if resource["name"] != "orders" || resource["type"] != "db/postgresql" || resource["location"] != "local" {
		t.Fatalf("arm resource=%v", resource)
	}
	tags, _ := resource["tags"].(map[string]any)
	if tags["env"] != "prod" {
		t.Fatalf("arm tags=%v", resource["tags"])
	}
	props, _ := resource["properties"].(map[string]any)
	if props == nil || props["provisioningState"] != "Succeeded" {
		t.Fatalf("arm properties=%v", resource["properties"])
	}

	// Reader has resources/read and can read the same resource.
	st, raw, _ = armServerRequest(t, http.MethodGet, ts.URL+armPath, e.readerToken, nil)
	if st != http.StatusOK {
		t.Fatalf("arm reader get=%d body=%s", st, raw)
	}

	// A principal without RBAC receives an Cloud 403 error envelope.
	st, raw, hdr = armServerRequest(t, http.MethodGet, ts.URL+armPath, strangerToken, nil)
	if st != http.StatusForbidden {
		t.Fatalf("arm stranger get=%d body=%s", st, raw)
	}
	armErr := decodeResourceError(t, raw)
	if armErr.Error.Code != "AuthorizationFailed" || armErr.Error.RequestID == "" || hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("arm stranger error=%+v headers=%v", armErr, hdr)
	}
	if strings.Contains(string(raw), `"spec"`) || strings.Contains(string(raw), `"outputs"`) {
		t.Fatalf("forbidden response leaked resource details: %s", raw)
	}

	// Cloud management scope is accepted; another Cloud scope is refused.
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	ownerUID := me["uid"].(string)
	managementToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "arm-client", []string{cloudcompat.AudienceManagement + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = armServerRequest(t, http.MethodGet, ts.URL+armPath, managementToken, nil)
	if st != http.StatusOK {
		t.Fatalf("arm management scope get=%d body=%s", st, raw)
	}
	storageToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "arm-client", []string{cloudcompat.AudienceStorage + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = armServerRequest(t, http.MethodGet, ts.URL+armPath, storageToken, nil)
	if st != http.StatusForbidden {
		t.Fatalf("arm storage scope get=%d body=%s", st, raw)
	}
	if decodeResourceError(t, raw).Error.Code != "AuthorizationFailed" {
		t.Fatalf("arm storage scope error=%s", raw)
	}

	// Collection path lists only resources visible to the caller.
	collectionPath := "/subscriptions/default/resourceGroups/data/providers/db/postgresql?api-version=2024-01-01"
	st, raw, _ = armServerRequest(t, http.MethodGet, ts.URL+collectionPath, e.ownerToken, nil)
	if st != http.StatusOK {
		t.Fatalf("arm list=%d body=%s", st, raw)
	}
	var list map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	items, _ := list["value"].([]any)
	if len(items) != 1 {
		t.Fatalf("arm list value=%s", raw)
	}
	first, _ := items[0].(map[string]any)
	if first["name"] != "orders" || first["type"] != "db/postgresql" {
		t.Fatalf("arm list item=%v", first)
	}
	st, raw, _ = armServerRequest(t, http.MethodGet, ts.URL+collectionPath, strangerToken, nil)
	if st != http.StatusOK {
		t.Fatalf("arm stranger list=%d body=%s", st, raw)
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if items, _ := list["value"].([]any); len(items) != 0 {
		t.Fatalf("arm stranger list leaked resources: %s", raw)
	}

	// Cloud error envelopes for missing scopes/resources, malformed IDs and methods.
	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantCode   string
	}{
		{"missing resource", http.MethodGet, "/subscriptions/default/resourceGroups/data/providers/db/postgresql/missing?api-version=2024-01-01", http.StatusNotFound, "ResourceNotFound"},
		{"missing group", http.MethodGet, "/subscriptions/default/resourceGroups/unknown/providers/db/postgresql/orders?api-version=2024-01-01", http.StatusNotFound, "ResourceGroupNotFound"},
		{"missing subscription", http.MethodGet, "/subscriptions/unknown/resourceGroups/data/providers/db/postgresql/orders?api-version=2024-01-01", http.StatusNotFound, "SubscriptionNotFound"},
		{"malformed id", http.MethodGet, "/not-an-arm-id?api-version=2024-01-01", http.StatusBadRequest, "InvalidResourceId"},
		{"method not allowed", http.MethodPost, "/subscriptions/default/resourceGroups/data/providers/db/postgresql/orders?api-version=2024-01-01", http.StatusMethodNotAllowed, "MethodNotAllowed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, raw, hdr := armServerRequest(t, tc.method, ts.URL+tc.path, e.ownerToken, nil)
			if st != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", st, tc.wantStatus, raw)
			}
			if hdr.Get("x-ms-request-id") == "" {
				t.Fatalf("missing x-ms-request-id: %v", hdr)
			}
			env := decodeResourceError(t, raw)
			if env.Error.Code != tc.wantCode || env.Error.RequestID == "" || env.Error.InnerError == nil {
				t.Fatalf("arm error=%+v body=%s", env, raw)
			}
		})
	}
}
