package server

import (
	"strings"
	"testing"
)

func TestPlatformSharedServicesIncludeChatMeetAndDrive(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 || body["scope"] != "platform" {
		t.Fatalf("platform services=%d %v", st, body)
	}
	items := body["items"].([]any)
	found := map[string]map[string]any{}
	for _, raw := range items {
		item := raw.(map[string]any)
		found[item["id"].(string)] = item
	}
	expected := map[string]string{"chat": "MiniCloud Chat", "meet": "MiniCloud Meet", "drive": "MiniCloud Drive"}
	for id, name := range expected {
		item := found[id]
		if item == nil {
			t.Fatalf("shared service %s missing: %v", id, items)
		}
		if item["scope"] != "platform" || item["shared"] != true || item["name"] != name {
			t.Fatalf("shared service %s metadata=%v", id, item)
		}
	}
	meet := found["meet"]
	rawCaps := strings.Join(strings.Fields(mustJSON(meet["capabilities"])), "")
	if !strings.Contains(rawCaps, "authenticated-creators-only") || !strings.Contains(rawCaps, "share-link") {
		t.Fatalf("MiniCloud Meet must advertise authenticated creator and share-link capabilities: %v", meet)
	}
	raw := mustJSON(body)
	for _, backend := range []string{"snikket", "jitsi", "sync-in"} {
		if strings.Contains(strings.ToLower(raw), backend) {
			t.Fatalf("platform services leaked backend name %q: %s", backend, raw)
		}
	}
}
