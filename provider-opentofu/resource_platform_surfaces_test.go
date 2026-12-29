package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestSharedServiceMeetAndCloudProviderSurfaces(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"minicloud_shared_service", "minicloud_shared_service_resync", "minicloud_meet_meeting",
		"minicloud_messaging_queue", "minicloud_messaging_topic",
		"minicloud_messaging_subscription", "minicloud_dns_zone", "minicloud_dns_record_set",
	} {
		if p.ResourcesMap[name] == nil {
			t.Fatalf("missing resource %s", name)
		}
	}
	if p.DataSourcesMap["minicloud_shared_service_configs"] == nil {
		t.Fatal("missing data source minicloud_shared_service_configs")
	}
	var mu sync.Mutex
	config := map[string]any{
		"service": "meet", "version": 1, "enabled": true, "autoProvision": true,
		"maxParticipants": 20, "endpoint": "https://meet.acme.test",
		"config":            map[string]any{"enabled": true, "autoProvision": true, "maxParticipants": 20, "endpoint": "https://meet.acme.test"},
		"adapterConfigured": true, "runtimeConfigured": false,
	}
	meeting := map[string]any{
		"uid": "mt-1", "tenantUid": "ten-1", "ownerPrincipalUid": "prin-1", "room": "mc-1",
		"title": "Weekly", "lobby": true, "hasPassword": true,
		"joinUrl": "https://meet.acme.test/mc-1", "expiresAt": "2026-12-23T11:00:00Z", "createdAt": "2026-12-23T10:00:00Z",
	}
	queues := map[string]map[string]any{}
	topics := map[string]map[string]any{}
	subs := map[string]map[string]any{}
	zones := map[string]map[string]any{}
	records := map[string]map[string]any{}
	var lastConfigPut string
	var lastResync string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"items": []any{config}, "services": map[string]any{"meet": config["config"]}, "version": 1})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/meet/config", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, config)
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			lastConfigPut = string(raw)
			mu.Unlock()
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			body["service"] = "meet"
			body["version"] = 2
			body["adapterConfigured"] = true
			body["runtimeConfigured"] = true
			cfgCopy := map[string]any{}
			for k, v := range body {
				cfgCopy[k] = v
			}
			body["config"] = cfgCopy
			config = body
			writeJSON(t, w, 200, config)
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/meet/accounts/resync", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastResync = "/meet/accounts/resync"
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"service": "meet", "status": "Succeeded", "synced": 2, "failed": 0})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/chat/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"service": "chat", "version": 1, "enabled": true, "autoProvision": true, "config": map[string]any{"enabled": true, "autoProvision": true}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/drive/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"service": "drive", "version": 1, "enabled": true, "autoProvision": true, "config": map[string]any{"enabled": true, "autoProvision": true}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/vpn/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"service": "vpn", "version": 1, "enabled": true, "autoProvision": true, "config": map[string]any{"enabled": true, "autoProvision": true}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/gotify/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"service": "gotify", "version": 1, "enabled": true, "autoProvision": true, "config": map[string]any{"enabled": true, "autoProvision": true}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/ntfy/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"service": "ntfy", "version": 1, "enabled": true, "autoProvision": true, "config": map[string]any{"enabled": true, "autoProvision": true}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/meet/meetings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			_ = raw
			writeJSON(t, w, 201, meeting)
			return
		}
		writeJSON(t, w, 200, map[string]any{"items": []any{meeting}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/meet/meetings/mt-1", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, meeting)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})

	// messaging mock.
	mux.HandleFunc("/api/v1/messaging/ns1/queues", func(w http.ResponseWriter, r *http.Request) {
		values := []any{}
		for _, q := range queues {
			values = append(values, q)
		}
		writeJSON(t, w, 200, map[string]any{"value": values})
	})
	mux.HandleFunc("/api/v1/messaging/ns1/queues/q1", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			body["name"] = "q1"
			body["namespace"] = "ns1"
			body["status"] = "Active"
			body["etag"] = `"1"`
			queues["q1"] = body
			writeJSON(t, w, 201, body)
		case http.MethodGet:
			writeJSON(t, w, 200, queues["q1"])
		case http.MethodDelete:
			delete(queues, "q1")
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/api/v1/messaging/ns1/topics", func(w http.ResponseWriter, r *http.Request) {
		values := []any{}
		for _, q := range topics {
			values = append(values, q)
		}
		writeJSON(t, w, 200, map[string]any{"value": values})
	})
	mux.HandleFunc("/api/v1/messaging/ns1/topics/t1", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			body["name"], body["namespace"], body["status"], body["etag"] = "t1", "ns1", "Active", `"2"`
			topics["t1"] = body
			writeJSON(t, w, 201, body)
		case http.MethodGet:
			writeJSON(t, w, 200, topics["t1"])
		case http.MethodDelete:
			delete(topics, "t1")
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/api/v1/messaging/ns1/topics/t1/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		values := []any{}
		for _, q := range subs {
			values = append(values, q)
		}
		writeJSON(t, w, 200, map[string]any{"value": values})
	})
	mux.HandleFunc("/api/v1/messaging/ns1/topics/t1/subscriptions/s1", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			body["name"], body["namespace"], body["topic"], body["status"], body["etag"] = "s1", "ns1", "t1", "Active", `"3"`
			subs["s1"] = body
			writeJSON(t, w, 201, body)
		case http.MethodGet:
			writeJSON(t, w, 200, subs["s1"])
		case http.MethodDelete:
			delete(subs, "s1")
			w.WriteHeader(http.StatusNoContent)
		}
	})

	// Cloud DNS mock.
	zoneCollection := "/api/v1/dns/zones/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones"
	mux.HandleFunc(zoneCollection, func(w http.ResponseWriter, r *http.Request) {
		values := []any{}
		for _, z := range zones {
			values = append(values, z)
		}
		writeJSON(t, w, 200, map[string]any{"value": values})
	})
	mux.HandleFunc(zoneCollection+"/example.com", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			zone := map[string]any{
				"id": zoneCollection + "/example.com", "name": "example.com", "location": body["location"], "tags": body["tags"],
				"etag": `"z1"`, "properties": map[string]any{"nameServers": []string{"ns1.example.test"}},
			}
			zones["example.com"] = zone
			writeJSON(t, w, 201, zone)
		case http.MethodGet:
			writeJSON(t, w, 200, zones["example.com"])
		case http.MethodDelete:
			delete(zones, "example.com")
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc(zoneCollection+"/example.com/recordsets", func(w http.ResponseWriter, r *http.Request) {
		values := []any{}
		for _, rec := range records {
			values = append(values, rec)
		}
		writeJSON(t, w, 200, map[string]any{"value": values})
	})
	mux.HandleFunc(zoneCollection+"/example.com/A/www", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut, http.MethodPatch:
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			props, _ := body["properties"].(map[string]any)
			rec := map[string]any{
				"id": zoneCollection + "/example.com/A/www", "name": "www", "type": "Microsoft.Network/dnsZones/A",
				"etag": `"r1"`, "properties": props,
			}
			records["www"] = rec
			writeJSON(t, w, 201, rec)
		case http.MethodGet:
			writeJSON(t, w, 200, records["www"])
		case http.MethodDelete:
			delete(records, "www")
			w.WriteHeader(http.StatusNoContent)
		}
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	// Shared service config resource lifecycle.
	res := p.ResourcesMap["minicloud_shared_service"]
	rd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"service": "meet", "enabled": true, "auto_provision": true, "max_participants": 25, "endpoint": "https://meet.new.test",
	})
	if diags := res.CreateContext(ctx, rd, meta); diags.HasError() || rd.Id() != "acme/meet" || rd.Get("version") != 2 {
		t.Fatalf("shared service create id=%q version=%v diags=%v", rd.Id(), rd.Get("version"), diags)
	}
	if !strings.Contains(lastConfigPut, `"maxParticipants":25`) || !strings.Contains(lastConfigPut, `"endpoint":"https://meet.new.test"`) {
		t.Fatalf("config put body=%s", lastConfigPut)
	}
	if diags := res.ReadContext(ctx, rd, meta); diags.HasError() || rd.Get("adapter_configured") != true {
		t.Fatalf("shared service read diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, rd, meta); diags.HasError() || rd.Id() != "" {
		t.Fatalf("shared service delete should clear state only: id=%q diags=%v", rd.Id(), diags)
	}

	// Shared service configs data source.
	ds := p.DataSourcesMap["minicloud_shared_service_configs"]
	dd := schema.TestResourceDataRaw(t, ds.Schema, map[string]any{})
	if diags := ds.ReadContext(ctx, dd, meta); diags.HasError() || len(dd.Get("services").([]any)) != 6 {
		t.Fatalf("configs ds id=%q diags=%v", dd.Id(), diags)
	}

	// Shared service resync resource.
	rr := schema.TestResourceDataRaw(t, p.ResourcesMap["minicloud_shared_service_resync"].Schema, map[string]any{"service": "meet"})
	if diags := p.ResourcesMap["minicloud_shared_service_resync"].CreateContext(ctx, rr, meta); diags.HasError() {
		t.Fatalf("resync diags=%v", diags)
	}
	if lastResync != "/meet/accounts/resync" || rr.Get("status") != "Succeeded" {
		t.Fatalf("resync=%q status=%v", lastResync, rr.Get("status"))
	}

	// Meet meeting resource lifecycle.
	mres := p.ResourcesMap["minicloud_meet_meeting"]
	md := schema.TestResourceDataRaw(t, mres.Schema, map[string]any{"title": "Weekly", "password": "secret", "lobby": true, "expires_in_minutes": 60})
	if diags := mres.CreateContext(ctx, md, meta); diags.HasError() || md.Id() != "mt-1" || md.Get("room") != "mc-1" {
		t.Fatalf("meet create id=%q room=%v diags=%v", md.Id(), md.Get("room"), diags)
	}
	if diags := mres.ReadContext(ctx, md, meta); diags.HasError() || md.Get("join_url") == "" {
		t.Fatalf("meet read diags=%v", diags)
	}
	if diags := mres.DeleteContext(ctx, md, meta); diags.HasError() {
		t.Fatalf("meet delete diags=%v", diags)
	}

	// messaging surfaces.
	qres := p.ResourcesMap["minicloud_messaging_queue"]
	qd := schema.TestResourceDataRaw(t, qres.Schema, map[string]any{"namespace": "ns1", "name": "q1", "max_size_in_megabytes": 1024})
	if diags := qres.CreateContext(ctx, qd, meta); diags.HasError() || qd.Id() != "ns1/q1" {
		t.Fatalf("queue create id=%q diags=%v", qd.Id(), diags)
	}
	if diags := qres.ReadContext(ctx, qd, meta); diags.HasError() || qd.Get("etag") != `"1"` {
		t.Fatalf("queue read diags=%v etag=%v", diags, qd.Get("etag"))
	}
	if diags := qres.DeleteContext(ctx, qd, meta); diags.HasError() {
		t.Fatalf("queue delete diags=%v", diags)
	}
	tres := p.ResourcesMap["minicloud_messaging_topic"]
	td := schema.TestResourceDataRaw(t, tres.Schema, map[string]any{"namespace": "ns1", "name": "t1"})
	if diags := tres.CreateContext(ctx, td, meta); diags.HasError() || td.Id() != "ns1/t1" {
		t.Fatalf("topic create id=%q diags=%v", td.Id(), diags)
	}
	if diags := tres.DeleteContext(ctx, td, meta); diags.HasError() {
		t.Fatalf("topic delete diags=%v", diags)
	}
	sres := p.ResourcesMap["minicloud_messaging_subscription"]
	sd := schema.TestResourceDataRaw(t, sres.Schema, map[string]any{"namespace": "ns1", "topic": "t1", "name": "s1"})
	if diags := sres.CreateContext(ctx, sd, meta); diags.HasError() || sd.Id() != "ns1/t1/s1" {
		t.Fatalf("subscription create id=%q diags=%v", sd.Id(), diags)
	}
	if diags := sres.DeleteContext(ctx, sd, meta); diags.HasError() {
		t.Fatalf("subscription delete diags=%v", diags)
	}

	// Cloud DNS zone + record set resources.
	zres := p.ResourcesMap["minicloud_dns_zone"]
	zd := schema.TestResourceDataRaw(t, zres.Schema, map[string]any{
		"subscription_id": "sub1", "resource_group": "rg1", "name": "example.com", "tags": map[string]any{"env": "prod"},
	})
	if diags := zres.CreateContext(ctx, zd, meta); diags.HasError() || zd.Get("etag") != `"z1"` {
		t.Fatalf("zone create id=%q etag=%v diags=%v", zd.Id(), zd.Get("etag"), diags)
	}
	if diags := zres.ReadContext(ctx, zd, meta); diags.HasError() {
		t.Fatalf("zone read diags=%v", diags)
	}
	rres := p.ResourcesMap["minicloud_dns_record_set"]
	rd2 := schema.TestResourceDataRaw(t, rres.Schema, map[string]any{
		"subscription_id": "sub1", "resource_group": "rg1", "zone": "example.com",
		"name": "www", "type": "A", "ttl": 300, "a_records": []any{"192.0.2.10"},
	})
	if diags := rres.CreateContext(ctx, rd2, meta); diags.HasError() || rd2.Get("etag") != `"r1"` {
		t.Fatalf("record create id=%q etag=%v diags=%v", rd2.Id(), rd2.Get("etag"), diags)
	}
	if diags := rres.ReadContext(ctx, rd2, meta); diags.HasError() || len(rd2.Get("a_records").([]any)) != 1 {
		t.Fatalf("record read diags=%v records=%v", diags, rd2.Get("a_records"))
	}
	if diags := rres.DeleteContext(ctx, rd2, meta); diags.HasError() {
		t.Fatalf("record delete diags=%v", diags)
	}
	if diags := zres.DeleteContext(ctx, zd, meta); diags.HasError() {
		t.Fatalf("zone delete diags=%v", diags)
	}

	// Client list helpers and message endpoints are covered by paths used below.
	qs, err := c.ListMessagingQueues(ctx, "ns1", 0)
	if err != nil || len(qs) != 0 {
		t.Fatalf("queues=%v err=%v", qs, err)
	}
	zonesList, err := c.ListDNSZones(ctx, "sub1", "rg1", "2023-07-01")
	if err != nil || len(zonesList) != 0 {
		t.Fatalf("zones=%v err=%v", zonesList, err)
	}
}
