package azurecompat

import (
	"context"
	"errors"
	"testing"
)

func int64Ptr(v int64) *int64 { return &v }

func TestAzureDNSModelsPathParsingAndValidation(t *testing.T) {
	route, err := ParseDNSPath("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/A/www?api-version=2023-07-01")
	if err == nil {
		t.Fatalf("expected query to be rejected by ParseDNSPath, got %+v", route)
	}
	route, err = ParseDNSPath("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/A/www")
	if err != nil {
		t.Fatal(err)
	}
	if route.Kind != DNSRouteRecordSet || route.Scope.SubscriptionID != "sub-1" || route.Scope.ResourceGroupName != "rg-1" ||
		route.Zone != "example.com" || route.RecordType != "A" || route.RecordName != "www" {
		t.Fatalf("route=%+v", route)
	}
	route, err = ParseDNSPath("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/recordsets")
	if err != nil || route.Kind != DNSRouteRecordSets || route.RecordType != "" {
		t.Fatalf("recordsets route=%+v err=%v", route, err)
	}
	route, err = ParseDNSPath("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/recordsets/TXT/@")
	if err != nil || route.Kind != DNSRouteRecordSet || route.RecordType != "TXT" || route.RecordName != "@" {
		t.Fatalf("recordsets item route=%+v err=%v", route, err)
	}
	route, err = ParseDNSPath("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/AAAA")
	if err != nil || route.Kind != DNSRouteRecordSets || route.RecordType != "AAAA" {
		t.Fatalf("type list route=%+v err=%v", route, err)
	}
	route, err = ParseDNSPath("/subscriptions/sub-1/providers/Microsoft.Network/dnsZones")
	if err != nil || route.Kind != DNSRouteZones || route.Scope.SubscriptionID != "sub-1" || route.Scope.ResourceGroupName != "" {
		t.Fatalf("subscription zone list route=%+v err=%v", route, err)
	}
	route, err = ParseDNSPath("/providers/Microsoft.Network/dnsZones/example.com")
	if err != nil || route.Kind != DNSRouteZone || route.Scope.SubscriptionID != "" || route.Zone != "example.com" {
		t.Fatalf("tenant-level route=%+v err=%v", route, err)
	}
	for _, invalid := range []string{"", "/", "/subscriptions/s/resourceGroups/rg", "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Other/dnsZones", "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Network/dnsZones/z/A/www/extra", "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Network/dnsZones/z//A"} {
		if _, err := ParseDNSPath(invalid); !errors.Is(err, ErrInvalidDNSPath) {
			t.Fatalf("path %q err=%v, want ErrInvalidDNSPath", invalid, err)
		}
	}

	zone := DNSZone{Name: "Example.COM."}
	if err := ValidateDNSZone(&zone); err != nil {
		t.Fatal(err)
	}
	if zone.Name != "example.com" || zone.Location != "global" || zone.Properties.ZoneType != "Public" || len(zone.Properties.NameServers) != 2 {
		t.Fatalf("normalized zone=%+v", zone)
	}
	if err := ValidateDNSZone(&DNSZone{Name: "not-a-zone"}); !errors.Is(err, ErrDNSInvalidRequest) {
		t.Fatalf("invalid zone err=%v", err)
	}

	record := DNSRecordSet{
		Name: "WWW",
		Type: "A",
		Properties: DNSRecordSetProperties{
			TTL:      int64Ptr(300),
			ARecords: []DNSARecord{{IPv4Address: "192.0.2.10"}},
		},
	}
	if err := ValidateDNSRecordSet(&record); err != nil {
		t.Fatal(err)
	}
	if record.Name != "www" || record.Type != "Microsoft.Network/dnsZones/A" {
		t.Fatalf("normalized record=%+v", record)
	}
	invalidRecords := []DNSRecordSet{
		{Name: "www", Type: "A", Properties: DNSRecordSetProperties{TTL: int64Ptr(300), ARecords: []DNSARecord{{IPv4Address: "999.1.1.1"}}}},
		{Name: "www", Type: "A", Properties: DNSRecordSetProperties{TTL: int64Ptr(300)}},
		{Name: "www", Type: "A", Properties: DNSRecordSetProperties{TTL: int64Ptr(0), ARecords: []DNSARecord{{IPv4Address: "192.0.2.1"}}}},
		{Name: "www", Type: "A", Properties: DNSRecordSetProperties{TTL: int64Ptr(300), ARecords: []DNSARecord{{IPv4Address: "192.0.2.1"}}, CNAMERecord: &DNSCNAMERecord{CNAME: "target.example.com"}}},
		{Name: "www", Type: "CNAME", Properties: DNSRecordSetProperties{TTL: int64Ptr(300), CNAMERecord: &DNSCNAMERecord{CNAME: "bad target"}}},
		{Name: "bad name", Type: "A", Properties: DNSRecordSetProperties{TTL: int64Ptr(300), ARecords: []DNSARecord{{IPv4Address: "192.0.2.1"}}}},
	}
	for i, candidate := range invalidRecords {
		if err := ValidateDNSRecordSet(&candidate); !errors.Is(err, ErrDNSInvalidRequest) {
			t.Fatalf("invalid record %d err=%v", i, err)
		}
	}
	if _, err := NormalizeDNSRecordType("MYSQL"); !errors.Is(err, ErrDNSInvalidRequest) {
		t.Fatalf("invalid record type err=%v", err)
	}
}

func TestAzureDNSInMemoryBackendCRUDPaginationAndErrors(t *testing.T) {
	ctx := context.Background()
	backend := NewInMemoryDNSBackend()
	scope := DNSScope{SubscriptionID: "sub-1", ResourceGroupName: "rg-1"}

	if _, err := backend.GetZone(ctx, scope, "missing.example.com"); !errors.Is(err, ErrDNSZoneNotFound) {
		t.Fatalf("missing zone err=%v", err)
	}
	zone, err := backend.CreateOrUpdateZone(ctx, scope, DNSZone{Name: "example.com", Tags: map[string]string{"env": "test"}})
	if err != nil {
		t.Fatal(err)
	}
	if zone.ID != "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com" ||
		zone.Type != DNSZoneResourceType || zone.ETag == "" {
		t.Fatalf("created zone=%+v", zone)
	}
	updated, err := backend.UpdateZone(ctx, scope, "example.com", DNSZonePatch{Tags: map[string]string{"env": "prod"}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Tags["env"] != "prod" || updated.ETag == zone.ETag {
		t.Fatalf("patched zone=%+v", updated)
	}

	record, err := backend.CreateOrUpdateRecordSet(ctx, scope, "example.com", DNSRecordSet{
		Name: "www",
		Type: "A",
		Properties: DNSRecordSetProperties{
			TTL:      int64Ptr(300),
			Metadata: map[string]string{"owner": "api"},
			ARecords: []DNSARecord{{IPv4Address: "192.0.2.10"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if record.ID != "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.com/A/www" || record.ETag == "" {
		t.Fatalf("created record=%+v", record)
	}
	patched, err := backend.UpdateRecordSet(ctx, scope, "example.com", "A", "www", DNSRecordSetProperties{
		TTL:      int64Ptr(600),
		ARecords: []DNSARecord{{IPv4Address: "192.0.2.11"}, {IPv4Address: "192.0.2.12"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if *patched.Properties.TTL != 600 || len(patched.Properties.ARecords) != 2 || patched.Properties.Metadata["owner"] != "api" {
		t.Fatalf("patched record=%+v", patched)
	}
	if patched.ETag == record.ETag {
		t.Fatalf("record ETag did not change on PATCH")
	}

	// Add enough records to exercise $top/$skiptoken pagination.
	for i, name := range []string{"a", "b", "c"} {
		if _, err := backend.CreateOrUpdateRecordSet(ctx, scope, "example.com", DNSRecordSet{
			Name: name,
			Type: "A",
			Properties: DNSRecordSetProperties{
				TTL:      int64Ptr(60),
				ARecords: []DNSARecord{{IPv4Address: "192.0.2." + string(rune('2'+i))}},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	page1, next, err := backend.ListRecordSets(ctx, scope, "example.com", DNSListOptions{Top: 2})
	if err != nil || len(page1) != 2 || next == "" {
		t.Fatalf("page1=%+v next=%q err=%v", page1, next, err)
	}
	page2, next2, err := backend.ListRecordSets(ctx, scope, "example.com", DNSListOptions{Top: 2, SkipToken: next})
	if err != nil || len(page2) != 2 || next2 != "" {
		t.Fatalf("page2=%+v next=%q err=%v", page2, next2, err)
	}
	filtered, next, err := backend.ListRecordSets(ctx, scope, "example.com", DNSListOptions{RecordType: "TXT"})
	if err != nil || len(filtered) != 0 || next != "" {
		t.Fatalf("filtered=%+v next=%q err=%v", filtered, next, err)
	}
	if _, _, err := backend.ListRecordSets(ctx, scope, "example.com", DNSListOptions{SkipToken: "not-a-token"}); !errors.Is(err, ErrDNSInvalidListToken) {
		t.Fatalf("invalid token err=%v", err)
	}

	// Zones list is scoped by subscription and optionally resource group.
	otherScope := DNSScope{SubscriptionID: "sub-1", ResourceGroupName: "rg-2"}
	if _, err := backend.CreateOrUpdateZone(ctx, otherScope, DNSZone{Name: "other.example.com"}); err != nil {
		t.Fatal(err)
	}
	subZones, _, err := backend.ListZones(ctx, DNSScope{SubscriptionID: "sub-1"}, DNSListOptions{})
	if err != nil || len(subZones) != 2 {
		t.Fatalf("subscription zones=%+v err=%v", subZones, err)
	}
	rgZones, _, err := backend.ListZones(ctx, scope, DNSListOptions{Top: 1})
	if err != nil || len(rgZones) != 1 || rgZones[0].Name != "example.com" || rgZones[0].Properties.NumberOfRecordSets != 4 {
		t.Fatalf("rg zones=%+v err=%v", rgZones, err)
	}

	if _, err := backend.GetRecordSet(ctx, scope, "example.com", "A", "missing"); !errors.Is(err, ErrDNSRecordSetNotFound) {
		t.Fatalf("missing record err=%v", err)
	}
	if err := backend.DeleteRecordSet(ctx, scope, "example.com", "A", "a"); err != nil {
		t.Fatal(err)
	}
	if err := backend.DeleteRecordSet(ctx, scope, "example.com", "A", "a"); !errors.Is(err, ErrDNSRecordSetNotFound) {
		t.Fatalf("double delete record err=%v", err)
	}
	if err := backend.DeleteZone(ctx, scope, "example.com"); err != nil {
		t.Fatal(err)
	}
	if err := backend.DeleteZone(ctx, scope, "example.com"); !errors.Is(err, ErrDNSZoneNotFound) {
		t.Fatalf("double delete zone err=%v", err)
	}
	if _, err := backend.GetRecordSet(ctx, scope, "example.com", "A", "www"); !errors.Is(err, ErrDNSZoneNotFound) {
		t.Fatalf("record after zone delete err=%v", err)
	}
}
