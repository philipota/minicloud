package server

import (
	"reflect"
	"strings"
	"testing"
)

func platformServiceItem(t *testing.T, body map[string]any, id string) map[string]any {
	t.Helper()
	items, _ := body["items"].([]any)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item != nil && item["id"] == id {
			return item
		}
	}
	t.Fatalf("platform service %q not found in %v", id, body)
	return nil
}

func stringList(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestPlatformSharedServicesExposePlatformAutoUrlsAndAlternatives(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")

	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services=%d %v", st, body)
	}
	for _, id := range []string{"chat", "meet", "drive", "vpn"} {
		item := platformServiceItem(t, body, id)
		wantEndpoint := "https://" + id + ".minicloud.ar-philipot.fr"
		if got := stringList(item["endpoints"]); !reflect.DeepEqual(got, []string{wantEndpoint}) {
			t.Fatalf("%s endpoints=%v want [%s]", id, got, wantEndpoint)
		}
		wantAlternative := "https://" + id + "." + e.ten.UID + ".ar-philipot.fr"
		if got := stringList(item["alternativeEndpoints"]); !reflect.DeepEqual(got, []string{wantAlternative}) {
			t.Fatalf("%s alternativeEndpoints=%v want [%s]", id, got, wantAlternative)
		}
		if item["autoEndpoint"] != wantEndpoint || item["tenantEndpoint"] != wantAlternative {
			t.Fatalf("%s auto=%v tenant=%v", id, item["autoEndpoint"], item["tenantEndpoint"])
		}
		if item["endpointSource"] != "platform" {
			t.Fatalf("%s endpointSource=%v want platform", id, item["endpointSource"])
		}
	}
}

func TestPlatformSharedServiceUsesServerInternalDomain(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	e.srv.cfg.InternalDomain = "internal.example.test"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ignored.example.test")

	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services=%d %v", st, body)
	}
	item := platformServiceItem(t, body, "chat")
	want := []string{"https://chat." + e.ten.UID + ".internal.example.test"}
	if got := stringList(item["alternativeEndpoints"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("alternativeEndpoints=%v want %v", got, want)
	}
}

func TestPlatformSharedServiceCustomEndpointShowsAlternatives(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")
	e.srv.RegisterSharedServicesAdminRoutes()

	const custom = "https://meet.perso.example.test"
	st, updated, _ := e.do("PUT", "/api/v1/platform/services/meet", e.ownerToken, map[string]any{"endpoint": custom}, nil)
	if st != 200 {
		t.Fatalf("platform service put=%d %v", st, updated)
	}
	assertCustomMeetEndpoints := func(label string, body map[string]any) {
		t.Helper()
		if body == nil {
			t.Fatalf("%s: empty response", label)
		}
		if got := stringList(body["endpoints"]); !reflect.DeepEqual(got, []string{custom}) {
			t.Fatalf("%s: endpoints=%v want [%s]", label, got, custom)
		}
		wantAlts := []string{"https://meet.minicloud.ar-philipot.fr", "https://meet." + e.ten.UID + ".ar-philipot.fr"}
		if got := stringList(body["alternativeEndpoints"]); !reflect.DeepEqual(got, wantAlts) {
			t.Fatalf("%s: alternativeEndpoints=%v want %v", label, got, wantAlts)
		}
		if body["endpointSource"] != "custom" {
			t.Fatalf("%s: endpointSource=%v want custom", label, body["endpointSource"])
		}
		if body["autoEndpoint"] != "https://meet.minicloud.ar-philipot.fr" || body["tenantEndpoint"] != "https://meet."+e.ten.UID+".ar-philipot.fr" {
			t.Fatalf("%s: auto=%v tenant=%v", label, body["autoEndpoint"], body["tenantEndpoint"])
		}
	}
	assertCustomMeetEndpoints("put", updated)

	st, got, _ := e.do("GET", "/api/v1/platform/services/meet", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform service get=%d %v", st, got)
	}
	assertCustomMeetEndpoints("get", got)

	st, list, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("platform services list=%d %v", st, list)
	}
	assertCustomMeetEndpoints("list", platformServiceItem(t, list, "meet"))
}

func TestPlatformSharedServiceRejectsInvalidCustomEndpoint(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterSharedServicesAdminRoutes()
	for _, invalid := range []string{"javascript:alert(1)", "ftp://meet.example.test", "https://user:pass@meet.example.test", "https://meet.example.test?x=1"} {
		st, body, _ := e.do("PUT", "/api/v1/platform/services/meet", e.ownerToken, map[string]any{"endpoint": invalid}, nil)
		if st != 422 || body["error"] == nil {
			t.Fatalf("invalid endpoint %q accepted: %d %v", invalid, st, body)
		}
	}
}

func TestSharedMeetJoinURLUsesPlatformDomainAndCustomEndpoint(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")
	e.srv.RegisterSharedServicesAdminRoutes()
	_, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)

	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", path, e.ownerToken, map[string]any{"title": "Auto domain"}, nil)
	if st != 201 {
		t.Fatalf("create meeting=%d %v", st, created)
	}
	autoJoin, _ := created["joinUrl"].(string)
	if !strings.HasPrefix(autoJoin, "https://meet.minicloud.ar-philipot.fr/") {
		t.Fatalf("auto joinUrl=%q want platform domain", autoJoin)
	}

	const custom = "https://meet.perso.example.test"
	if st, body, _ := e.do("PUT", "/api/v1/platform/services/meet", e.ownerToken, map[string]any{"endpoint": custom}, nil); st != 200 {
		t.Fatalf("update meet endpoint=%d %v", st, body)
	}
	st, created, _ = e.do("POST", path, e.ownerToken, map[string]any{"title": "Custom domain"}, nil)
	if st != 201 {
		t.Fatalf("create custom meeting=%d %v", st, created)
	}
	customJoin, _ := created["joinUrl"].(string)
	if !strings.HasPrefix(customJoin, custom+"/") {
		t.Fatalf("custom joinUrl=%q want %s/", customJoin, custom)
	}
	st, list, _ := e.do("GET", path, e.ownerToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(list), custom+"/") {
		t.Fatalf("list meetings=%d %v", st, list)
	}
}
