package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/providers"
)

func TestNotifyResourceRedactionAcrossAllHTTPViews(t *testing.T) {
	e := newEnv(t)
	if err := e.srv.deps.Catalog.Register(catalog.ResourceType{
		Provider: "notify", Kind: "notify", Service: "notify", ServiceVersion: "2026.1", Name: "MiniCloud Notify",
		Plans: []catalog.Plan{{Name: "small"}}, Actions: []string{"put-channel", "publish", "clear-messages"},
	}); err != nil {
		t.Fatal(err)
	}
	e.srv.deps.Resources.RegisterProvider("notify", "notify", providers.NewNotifyProvider())
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	path := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/notify/notify/alerts"
	st, body, _ := e.do("PUT", path, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 2}}, nil)
	if st != 202 {
		t.Fatalf("notify put=%d %v", st, body)
	}
	uid := body["resource"].(map[string]any)["uid"].(string)
	op := body["operation"].(map[string]any)
	if out := e.runOperationAndWait(op["uid"].(string)); out["status"] != "Succeeded" {
		t.Fatalf("notify run=%v", out)
	}
	st, action, _ := e.do("POST", path+"/actions/put-channel", e.ownerToken, map[string]any{
		"name": "gotify-secret", "type": "gotify", "target": "https://push.example.test",
		"tokenSecret": "gotify-token-value", "adminUser": "minicloud-admin",
		"adminSecret": "gotify-admin-password-value", "appName": "minicloud",
	}, nil)
	if st != 200 || action["status"] != "Succeeded" {
		t.Fatalf("put-channel=%d %v", st, action)
	}

	// Internal stored outputs retain secret fields for delivery.
	stored, err := e.st.GetResource(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	channels, _ := stored.Outputs["channels"].(map[string]any)
	channel, _ := channels["gotify-secret"].(map[string]any)
	if channel["tokenSecret"] != "gotify-token-value" || channel["adminUser"] != "minicloud-admin" || channel["adminSecret"] != "gotify-admin-password-value" {
		t.Fatalf("stored notify outputs lost secret delivery fields: %#v", channel)
	}

	forbidden := []string{"tokenSecret", "adminSecret", "adminUser", "gotify-token-value", "gotify-admin-password-value"}
	assertNoLeak := func(name string, status int, raw []byte) {
		t.Helper()
		if status != http.StatusOK && status != http.StatusAccepted && status != http.StatusCreated {
			t.Fatalf("%s status=%d body=%s", name, status, raw)
		}
		for _, marker := range forbidden {
			if strings.Contains(string(raw), marker) {
				t.Fatalf("%s leaked %q: %s", name, marker, raw)
			}
		}
	}

	views := []struct {
		name string
		path string
	}{
		{"project resource get", path},
		{"project resource list", "/api/v1/tenants/acme/projects/prod/resourceGroups/data/resources"},
		{"tenant resources list", "/api/v1/tenants/acme/resources"},
		{"tenant resources search", "/api/v1/tenants/acme/resources?q=alerts"},
		{"tenant resource get", "/api/v1/tenants/acme/resources/" + uid},
		{"notify messages", "/api/v1/notify/" + uid + "/messages"},
		{"tenant architecture", "/api/v1/tenants/acme/architecture"},
	}
	for _, view := range views {
		st, body, _ := e.do("GET", view.path, e.ownerToken, nil, nil)
		raw, _ := json.Marshal(body)
		assertNoLeak(view.name, st, raw)
	}

	// Resource update response must also be redacted.
	st, updatedBody, _ := e.do("PUT", path, e.ownerToken, map[string]any{
		"plan": "small", "spec": map[string]any{"storageGb": 2}, "tags": map[string]string{"env": "test"},
	}, nil)
	rawUpdate, _ := json.Marshal(updatedBody)
	assertNoLeak("resource update response", st, rawUpdate)

	// ARM/Cloud resource API get and list share the same redaction.
	ts := httptest.NewServer(e.srv.ResourceAPIHandler())
	t.Cleanup(ts.Close)
	for _, armPath := range []string{
		"/subscriptions/default/resourceGroups/data/providers/notify/notify/alerts?api-version=2024-01-01",
		"/subscriptions/default/resourceGroups/data/providers/notify/notify?api-version=2024-01-01",
	} {
		st, raw, _ := armServerRequest(t, http.MethodGet, ts.URL+armPath, e.ownerToken, nil)
		assertNoLeak("ARM "+armPath, st, raw)
	}
}
