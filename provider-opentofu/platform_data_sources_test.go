package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestPlatformDataSourcesSchemaClientAndRead(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"minicloud_shared_service_accounts",
		"minicloud_meet_meetings",
		"minicloud_pki_status",
		"minicloud_health",
	} {
		if p.DataSourcesMap[name] == nil {
			t.Fatalf("missing data source %s", name)
		}
	}
	// Meeting data source must never expose password fields or hashes.
	meetSchema := p.DataSourcesMap["minicloud_meet_meetings"].Schema["meetings"].Elem.(*schema.Resource).Schema
	if meetSchema["password"] != nil || meetSchema["password_hash"] != nil {
		t.Fatal("meet data source must not expose password material")
	}
	pkiSchema := p.DataSourcesMap["minicloud_pki_status"].Schema
	if pkiSchema["private_key"] != nil || pkiSchema["root_key"] != nil {
		t.Fatal("pki status data source must not expose private key fields")
	}

	mux := http.NewServeMux()
	var createdBody string
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/chat/accounts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"service": "chat",
			"items": []any{map[string]any{
				"uid": "acct-1", "tenantUid": "ten-1", "principalUid": "prin-1",
				"serviceId": "chat", "externalId": "alice@chat.acme.test", "status": "Active",
				"lastSyncedAt": "2026-12-23T10:00:00Z", "createdAt": "2026-12-23T09:00:00Z", "updatedAt": "2026-12-23T10:00:00Z",
			}},
		})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/meet/meetings", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{
				"items": []any{map[string]any{
					"uid": "mt-1", "tenantUid": "ten-1", "ownerPrincipalUid": "prin-1",
					"room": "mc-abc", "title": "Weekly call", "lobby": true, "hasPassword": true,
					"joinUrl":   "https://meet.acme.home.lab/mc-abc",
					"expiresAt": "2026-12-23T11:00:00Z", "createdAt": "2026-12-23T10:00:00Z",
				}},
			})
		case http.MethodPost:
			rec := &recordingServer{}
			rec.record(r)
			createdBody = rec.last().Body
			writeJSON(t, w, 201, map[string]any{
				"uid": "mt-2", "tenantUid": "ten-1", "ownerPrincipalUid": "prin-1",
				"room": "mc-new", "title": "Created call", "lobby": false, "hasPassword": true,
				"joinUrl":   "https://meet.acme.home.lab/mc-new",
				"expiresAt": "2026-12-23T12:00:00Z", "createdAt": "2026-12-23T10:30:00Z",
			})
		}
	})
	mux.HandleFunc("/api/v1/pki/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"root":         map[string]any{"subject": "CN=MiniCloud Root CA", "issuer": "CN=MiniCloud Root CA", "notBefore": "2026-01-01T00:00:00Z", "notAfter": "2031-01-01T00:00:00Z"},
			"intermediate": map[string]any{"subject": "CN=MiniCloud Intermediate CA", "issuer": "CN=MiniCloud Root CA", "notBefore": "2026-01-01T00:00:00Z", "notAfter": "2027-01-01T00:00:00Z"},
			"leaves": []any{map[string]any{
				"name": "api.acme.home.lab", "subject": "CN=api.acme.home.lab",
				"notBefore": "2026-12-01T00:00:00Z", "notAfter": "2027-03-01T00:00:00Z",
				"dnsNames": []string{"api.acme.home.lab"},
			}},
			"trustBundle": "/var/lib/minicloud/pki/trust-bundle.pem",
		})
	})
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"status": "degraded",
			"components": []any{
				map[string]any{"name": "pki", "status": "ok", "latencyMs": 3},
				map[string]any{"name": "sharedServices", "status": "degraded", "latencyMs": 7, "message": "retry"},
			},
			"timestamp": "2026-12-23T10:00:00Z",
		})
	})

	c := newClient(t, mux)
	ctx := context.Background()
	meta := &providerMeta{client: c, tenant: "acme"}

	// Client methods.
	accounts, err := c.ListSharedServiceAccounts(ctx, "acme", "chat")
	if err != nil || len(accounts) != 1 || accounts[0].ExternalID != "alice@chat.acme.test" || accounts[0].Status != "Active" {
		t.Fatalf("accounts=%+v err=%v", accounts, err)
	}
	meetings, err := c.ListSharedMeetings(ctx, "acme")
	if err != nil || len(meetings) != 1 || meetings[0].Room != "mc-abc" || meetings[0].JoinURL == "" {
		t.Fatalf("meetings=%+v err=%v", meetings, err)
	}
	created, err := c.CreateSharedMeeting(ctx, "acme", "Created call", false, "s3cret-room", 90)
	if err != nil || created.Room != "mc-new" {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	for _, want := range []string{`"title":"Created call"`, `"lobby":false`, `"expiresInMinutes":90`, `"password":"s3cret-room"`} {
		if !strings.Contains(createdBody, want) {
			t.Fatalf("create meeting body missing %q: %s", want, createdBody)
		}
	}
	pki, err := c.GetPKIStatus(ctx)
	if err != nil || pki.Root.Subject != "CN=MiniCloud Root CA" || len(pki.Leaves) != 1 {
		t.Fatalf("pki=%+v err=%v", pki, err)
	}
	health, err := c.GetHealth(ctx)
	if err != nil || health.Status != "degraded" || len(health.Components) != 2 {
		t.Fatalf("health=%+v err=%v", health, err)
	}

	// Data sources.
	acctDS := p.DataSourcesMap["minicloud_shared_service_accounts"]
	ad := schema.TestResourceDataRaw(t, acctDS.Schema, map[string]any{"service": "chat"})
	if diags := acctDS.ReadContext(ctx, ad, meta); diags.HasError() || ad.Id() != "acme/chat" {
		t.Fatalf("accounts read id=%q diags=%v", ad.Id(), diags)
	}
	gotAccounts := ad.Get("accounts").([]any)
	if len(gotAccounts) != 1 || gotAccounts[0].(map[string]any)["external_id"] != "alice@chat.acme.test" {
		t.Fatalf("accounts ds=%v", gotAccounts)
	}
	missingService := schema.TestResourceDataRaw(t, acctDS.Schema, map[string]any{})
	if diags := acctDS.ReadContext(ctx, missingService, meta); !diags.HasError() {
		t.Fatal("shared service accounts without service should fail")
	}

	meetDS := p.DataSourcesMap["minicloud_meet_meetings"]
	md := schema.TestResourceDataRaw(t, meetDS.Schema, map[string]any{})
	if diags := meetDS.ReadContext(ctx, md, meta); diags.HasError() || md.Id() != "acme/meet-meetings" {
		t.Fatalf("meetings read id=%q diags=%v", md.Id(), diags)
	}
	gotMeetings := md.Get("meetings").([]any)
	if len(gotMeetings) != 1 {
		t.Fatalf("meetings ds=%v", gotMeetings)
	}
	meeting := gotMeetings[0].(map[string]any)
	if meeting["room"] != "mc-abc" || meeting["join_url"] != "https://meet.acme.home.lab/mc-abc" || meeting["lobby"] != true {
		t.Fatalf("meeting ds=%v", meeting)
	}

	pkiDS := p.DataSourcesMap["minicloud_pki_status"]
	pd := schema.TestResourceDataRaw(t, pkiDS.Schema, map[string]any{})
	if diags := pkiDS.ReadContext(ctx, pd, meta); diags.HasError() || pd.Id() != "pki-status" {
		t.Fatalf("pki read id=%q diags=%v", pd.Id(), diags)
	}
	root := pd.Get("root").([]any)[0].(map[string]any)
	if root["subject"] != "CN=MiniCloud Root CA" || root["not_after"] == "" {
		t.Fatalf("pki root=%v", root)
	}
	leaves := pd.Get("leaves").([]any)
	if len(leaves) != 1 || leaves[0].(map[string]any)["name"] != "api.acme.home.lab" {
		t.Fatalf("pki leaves=%v", leaves)
	}
	if pd.Get("trust_bundle") != "/var/lib/minicloud/pki/trust-bundle.pem" {
		t.Fatalf("pki trust_bundle=%q", pd.Get("trust_bundle"))
	}

	healthDS := p.DataSourcesMap["minicloud_health"]
	hd := schema.TestResourceDataRaw(t, healthDS.Schema, map[string]any{})
	if diags := healthDS.ReadContext(ctx, hd, meta); diags.HasError() || hd.Id() != "health" {
		t.Fatalf("health read id=%q diags=%v", hd.Id(), diags)
	}
	if hd.Get("status") != "degraded" || hd.Get("timestamp") == "" {
		t.Fatalf("health status=%q timestamp=%q", hd.Get("status"), hd.Get("timestamp"))
	}
	components := hd.Get("components").([]any)
	if len(components) != 2 || components[1].(map[string]any)["status"] != "degraded" {
		t.Fatalf("health components=%v", components)
	}
}
