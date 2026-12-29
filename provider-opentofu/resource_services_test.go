package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// TestDNSRecordResource covers create/read/drift/update/idempotent delete and
// import for minicloud_dns_record against a stateful resource-action mock.
func TestDNSRecordResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_dns_record"]
	if res == nil {
		t.Fatal("missing resource minicloud_dns_record")
	}
	if res.Schema["ttl"] == nil || res.Schema["ttl"].Default != 300 {
		t.Fatalf("dns ttl schema=%+v", res.Schema["ttl"])
	}
	for _, field := range []string{"project", "resource_group", "zone", "name", "type"} {
		s := res.Schema[field]
		if s == nil || !s.Required || !s.ForceNew {
			t.Fatalf("dns %s schema=%+v", field, s)
		}
	}
	if s := res.Schema["value"]; s == nil || !s.Required || s.ForceNew {
		t.Fatalf("dns value schema=%+v", s)
	}

	var mu sync.Mutex
	records := map[string]any{}
	zoneGone := false
	putParams := []map[string]any{}
	deleteParams := []map[string]any{}

	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/network/dns-zone/example"
	mux := http.NewServeMux()
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if zoneGone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "ressource introuvable"}})
			return
		}
		copied := map[string]any{}
		for k, v := range records {
			copied[k] = v
		}
		writeJSON(t, w, 200, map[string]any{
			"uid": "zone-1", "name": "example", "provider": "network", "type": "dns-zone",
			"outputs": map[string]any{"zone": "example.test", "records": copied},
		})
	})
	mux.HandleFunc(base+"/actions/put-record", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		putParams = append(putParams, body)
		name, _ := body["name"].(string)
		rtype, _ := body["type"].(string)
		value, _ := body["value"].(string)
		ttl := body["ttl"]
		records[strings.ToLower(name)+"/"+strings.ToUpper(rtype)] = map[string]any{
			"name": name, "type": strings.ToUpper(rtype), "value": value, "ttl": ttl,
		}
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"uid": "op-put", "status": "Succeeded"})
	})
	mux.HandleFunc(base+"/actions/delete-record", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		name, _ := body["name"].(string)
		rtype, _ := body["type"].(string)
		key := strings.ToLower(name) + "/" + strings.ToUpper(rtype)
		deleteParams = append(deleteParams, body)
		if _, ok := records[key]; !ok {
			mu.Unlock()
			writeJSON(t, w, 422, map[string]any{"error": map[string]any{"code": "validation_error", "message": "enregistrement introuvable: " + key}})
			return
		}
		delete(records, key)
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"uid": "op-del", "status": "Succeeded"})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "zone": "example",
		"name": "www", "type": "A", "value": "192.0.2.10", "ttl": 60,
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("dns create diags=%v", diags)
	}
	if d.Id() != "prod/data/example/www/A" {
		t.Fatalf("dns create id=%q", d.Id())
	}
	mu.Lock()
	if len(putParams) != 1 || putParams[0]["name"] != "www" || putParams[0]["type"] != "A" ||
		putParams[0]["value"] != "192.0.2.10" || putParams[0]["ttl"] != float64(60) {
		mu.Unlock()
		t.Fatalf("dns put params=%v", putParams)
	}
	mu.Unlock()

	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() == "" || d.Get("value") != "192.0.2.10" || d.Get("ttl") != 60 {
		t.Fatalf("dns read id=%q value=%q ttl=%v diags=%v", d.Id(), d.Get("value"), d.Get("ttl"), diags)
	}

	// Server-side drift of value/ttl is reflected by Read.
	mu.Lock()
	records["www/A"] = map[string]any{"name": "www", "type": "A", "value": "192.0.2.99", "ttl": float64(120)}
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Get("value") != "192.0.2.99" || d.Get("ttl") != 120 {
		t.Fatalf("dns drift read value=%q ttl=%v diags=%v", d.Get("value"), d.Get("ttl"), diags)
	}

	// Update in place via put-record.
	upd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "zone": "example",
		"name": "www", "type": "A", "value": "192.0.2.20", "ttl": 900,
	})
	upd.SetId(d.Id())
	if diags := res.UpdateContext(ctx, upd, meta); diags.HasError() {
		t.Fatalf("dns update diags=%v", diags)
	}
	mu.Lock()
	last := putParams[len(putParams)-1]
	if last["value"] != "192.0.2.20" || last["ttl"] != float64(900) {
		mu.Unlock()
		t.Fatalf("dns update params=%v", last)
	}
	mu.Unlock()

	// Delete is idempotent even when the record is already absent.
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("dns delete diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("dns second delete diags=%v", diags)
	}
	mu.Lock()
	if len(deleteParams) < 1 {
		mu.Unlock()
		t.Fatal("dns delete action never called")
	}
	mu.Unlock()

	// Drift: missing record clears ID.
	d.SetId("prod/data/example/www/A")
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("dns missing-record drift id=%q diags=%v", d.Id(), diags)
	}

	// Drift: missing zone clears ID.
	mu.Lock()
	records["www/A"] = map[string]any{"name": "www", "type": "A", "value": "192.0.2.20", "ttl": float64(900)}
	zoneGone = true
	mu.Unlock()
	d.SetId("prod/data/example/www/A")
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("dns missing-zone drift id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	zoneGone = false
	mu.Unlock()

	// Import project/group/zone/name/type then Read fills value/ttl.
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("prod/data/example/www/A")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("dns import err=%v len=%d", err, len(imported))
	}
	if imported[0].Get("project") != "prod" || imported[0].Get("resource_group") != "data" ||
		imported[0].Get("zone") != "example" || imported[0].Get("name") != "www" || imported[0].Get("type") != "A" {
		t.Fatalf("dns import fields project=%q group=%q zone=%q name=%q type=%q",
			imported[0].Get("project"), imported[0].Get("resource_group"), imported[0].Get("zone"), imported[0].Get("name"), imported[0].Get("type"))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("value") != "192.0.2.20" || imported[0].Get("ttl") != 900 {
		t.Fatalf("dns import read value=%q ttl=%v diags=%v", imported[0].Get("value"), imported[0].Get("ttl"), diags)
	}
	if _, err := res.Importer.StateContext(ctx, schema.TestResourceDataRaw(t, res.Schema, map[string]any{"project": "prod", "resource_group": "data", "zone": "example", "name": "www", "type": "A"}), meta); err == nil {
		t.Fatal("expected import error for invalid id")
	}
}

// TestNotifyChannelResource covers create/read/drift/update/idempotent delete
// and import for minicloud_notify_channel against a stateful action mock.
func TestNotifyChannelResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_notify_channel"]
	if res == nil {
		t.Fatal("missing resource minicloud_notify_channel")
	}
	for _, field := range []string{"project", "resource_group", "resource", "name"} {
		s := res.Schema[field]
		if s == nil || !s.Required || !s.ForceNew {
			t.Fatalf("notify %s schema=%+v", field, s)
		}
	}
	for _, field := range []string{"type", "target"} {
		if res.Schema[field] == nil || res.Schema[field].ForceNew {
			t.Fatalf("notify %s schema=%+v", field, res.Schema[field])
		}
	}
	for _, field := range []string{"token_secret", "admin_user", "admin_secret", "app_name"} {
		if res.Schema[field] == nil || res.Schema[field].ForceNew {
			t.Fatalf("notify %s schema=%+v", field, res.Schema[field])
		}
	}

	var mu sync.Mutex
	channels := map[string]any{}
	resourceGone := false
	putParams := []map[string]any{}
	deleteCalls := 0

	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/notify/notify/alerts"
	mux := http.NewServeMux()
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if resourceGone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "ressource introuvable"}})
			return
		}
		copied := map[string]any{}
		for k, v := range channels {
			ch, ok := v.(map[string]any)
			if !ok {
				copied[k] = v
				continue
			}
			clean := map[string]any{}
			for ck, cv := range ch {
				switch ck {
				case "tokenSecret", "adminUser", "adminSecret":
					continue
				}
				clean[ck] = cv
			}
			copied[k] = clean
		}
		writeJSON(t, w, 200, map[string]any{
			"uid": "notify-1", "name": "alerts", "provider": "notify", "type": "notify",
			"outputs": map[string]any{"channels": copied},
		})
	})
	mux.HandleFunc(base+"/actions/put-channel", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		putParams = append(putParams, body)
		name, _ := body["name"].(string)
		kind, _ := body["type"].(string)
		target, _ := body["target"].(string)
		ch := map[string]any{"name": name, "type": kind, "target": target}
		for _, key := range []string{"tokenSecret", "adminUser", "adminSecret", "appName"} {
			if value, _ := body[key].(string); value != "" {
				ch[key] = value
			}
		}
		channels[name] = ch
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"uid": "op-put", "status": "Succeeded"})
	})
	mux.HandleFunc(base+"/actions/delete-channel", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		deleteCalls++
		name, _ := body["name"].(string)
		if _, ok := channels[name]; !ok {
			mu.Unlock()
			writeJSON(t, w, 422, map[string]any{"error": map[string]any{"code": "validation_error", "message": "canal introuvable"}})
			return
		}
		delete(channels, name)
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"uid": "op-del", "status": "Succeeded"})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "resource": "alerts",
		"name": "ops", "type": "webhook", "target": "https://example.test/hook",
		"token_secret": "ntfy-token", "admin_user": "minicloud",
		"admin_secret": "gotify-admin-password", "app_name": "minicloud",
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("notify create diags=%v", diags)
	}
	if d.Id() != "prod/data/alerts/ops" {
		t.Fatalf("notify create id=%q", d.Id())
	}
	mu.Lock()
	if len(putParams) != 1 || putParams[0]["name"] != "ops" || putParams[0]["type"] != "webhook" || putParams[0]["target"] != "https://example.test/hook" || putParams[0]["tokenSecret"] != "ntfy-token" || putParams[0]["adminUser"] != "minicloud" || putParams[0]["adminSecret"] != "gotify-admin-password" || putParams[0]["appName"] != "minicloud" {
		mu.Unlock()
		t.Fatalf("notify put params=%v", putParams)
	}
	mu.Unlock()

	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() == "" || d.Get("type") != "webhook" || d.Get("target") != "https://example.test/hook" || d.Get("token_secret") != "ntfy-token" || d.Get("admin_user") != "minicloud" || d.Get("admin_secret") != "gotify-admin-password" || d.Get("app_name") != "minicloud" {
		t.Fatalf("notify read id=%q type=%q target=%q token_secret=%q admin_user=%q admin_secret=%q app_name=%q diags=%v", d.Id(), d.Get("type"), d.Get("target"), d.Get("token_secret"), d.Get("admin_user"), d.Get("admin_secret"), d.Get("app_name"), diags)
	}

	// Server-side drift of channel target is reflected by Read, while
	// redacted secret fields are preserved from state to avoid perpetual drift.
	mu.Lock()
	channels["ops"] = map[string]any{"name": "ops", "type": "email", "target": "ops@example.test"}
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Get("type") != "email" || d.Get("target") != "ops@example.test" || d.Get("token_secret") != "ntfy-token" || d.Get("admin_user") != "minicloud" || d.Get("admin_secret") != "gotify-admin-password" || d.Get("app_name") != "" {
		t.Fatalf("notify drift read type=%q target=%q token_secret=%q admin_user=%q admin_secret=%q app_name=%q diags=%v", d.Get("type"), d.Get("target"), d.Get("token_secret"), d.Get("admin_user"), d.Get("admin_secret"), d.Get("app_name"), diags)
	}

	// Update in place via put-channel.
	upd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "resource": "alerts",
		"name": "ops", "type": "webhook", "target": "https://example.test/v2",
		"token_secret": "ntfy-token-v2",
	})
	upd.SetId(d.Id())
	if diags := res.UpdateContext(ctx, upd, meta); diags.HasError() {
		t.Fatalf("notify update diags=%v", diags)
	}
	mu.Lock()
	last := putParams[len(putParams)-1]
	if last["name"] != "ops" || last["type"] != "webhook" || last["target"] != "https://example.test/v2" || last["tokenSecret"] != "ntfy-token-v2" {
		mu.Unlock()
		t.Fatalf("notify update params=%v", last)
	}
	mu.Unlock()
	if diags := res.ReadContext(ctx, upd, meta); diags.HasError() || upd.Get("type") != "webhook" || upd.Get("target") != "https://example.test/v2" || upd.Get("token_secret") != "ntfy-token-v2" {
		t.Fatalf("notify update read state type=%q target=%q token_secret=%q diags=%v", upd.Get("type"), upd.Get("target"), upd.Get("token_secret"), diags)
	}

	// Delete is idempotent even when the channel is already absent.
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("notify delete diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("notify second delete diags=%v", diags)
	}
	mu.Lock()
	if deleteCalls < 2 {
		mu.Unlock()
		t.Fatalf("notify delete calls=%d, want >=2", deleteCalls)
	}
	mu.Unlock()

	// Drift: missing channel clears ID.
	d.SetId("prod/data/alerts/ops")
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("notify missing-channel drift id=%q diags=%v", d.Id(), diags)
	}

	// Drift: missing Notify resource clears ID.
	mu.Lock()
	channels["ops"] = map[string]any{"name": "ops", "type": "webhook", "target": "https://example.test/v2"}
	resourceGone = true
	mu.Unlock()
	d.SetId("prod/data/alerts/ops")
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("notify missing-resource drift id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	resourceGone = false
	mu.Unlock()

	// Import project/group/resource/channel then Read fills type/target.
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("prod/data/alerts/ops")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("notify import err=%v len=%d", err, len(imported))
	}
	if imported[0].Get("project") != "prod" || imported[0].Get("resource_group") != "data" ||
		imported[0].Get("resource") != "alerts" || imported[0].Get("name") != "ops" {
		t.Fatalf("notify import fields project=%q group=%q resource=%q name=%q",
			imported[0].Get("project"), imported[0].Get("resource_group"), imported[0].Get("resource"), imported[0].Get("name"))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("type") != "webhook" || imported[0].Get("target") != "https://example.test/v2" {
		t.Fatalf("notify import read type=%q target=%q diags=%v", imported[0].Get("type"), imported[0].Get("target"), diags)
	}
	if _, err := res.Importer.StateContext(ctx, schema.TestResourceDataRaw(t, res.Schema, map[string]any{}), meta); err == nil {
		t.Fatal("expected import error for invalid id")
	}
}
