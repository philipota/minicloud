package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestResourceIdentityAllowsMultipleUserAssignedIdentities(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_resource_identity"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_identity")
	}
	if res.Schema["user_assigned_identities"].MaxItems != 0 {
		t.Fatalf("user_assigned_identities must allow multiple identities, MaxItems=%d", res.Schema["user_assigned_identities"].MaxItems)
	}

	var sent []string
	mux := http.NewServeMux()
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/identity"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			var body struct {
				UserAssignedIdentities []string `json:"userAssignedIdentities"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sent = body.UserAssignedIdentities
			writeJSON(t, w, 201, map[string]any{
				"principalId": "mi-system", "tenantId": "ten-1", "resourceUid": "res-1", "clientId": "cli-system", "type": "SystemAssigned",
				"tokenEndpoint": "http://127.0.0.1:42690",
				"userAssignedIdentities": []map[string]any{
					{"name": "worker-a", "clientId": "cli-a", "principalId": "mi-a", "type": "UserAssigned"},
					{"name": "worker-b", "clientId": "cli-b", "principalId": "mi-b", "type": "UserAssigned"},
				},
			})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			writeJSON(t, w, 200, map[string]any{"principalId": "mi-system", "clientId": "cli-system", "type": "SystemAssigned"})
		}
	})
	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
		"user_assigned_identities": []any{"worker-a", "worker-b"},
	})
	if diags := res.CreateContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("identity create diags=%v", diags)
	}
	if len(sent) != 2 || sent[0] != "worker-a" || sent[1] != "worker-b" {
		t.Fatalf("sent user_assigned_identities=%v", sent)
	}
	got := d.Get("user_assigned_identities").([]any)
	if len(got) != 2 || got[0] != "worker-a" || got[1] != "worker-b" {
		t.Fatalf("state user_assigned_identities=%v", got)
	}
}
