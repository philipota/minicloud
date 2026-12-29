package server

import (
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/providers"
)

func createNotifyReader(t *testing.T, e *testEnv, name, email string) (string, string) {
	t.Helper()
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": name, "email": email, "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user %s=%d %v", name, st, created)
	}
	uid := created["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "notify-reader", "permissions": []string{"resources/read"},
	}, nil); st != 201 && st != 409 {
		t.Fatalf("create reader role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": uid, "role": "notify-reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign reader role=%d %v", st, body)
	}
	token, _, err := e.srv.deps.Tokens.Generate(t.Context(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return uid, token
}

func TestNativeNotifyIdentitySanitizationFilteringAndInbox(t *testing.T) {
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
	res := body["resource"].(map[string]any)
	uid := res["uid"].(string)
	op := body["operation"].(map[string]any)
	if out := e.runOperationAndWait(op["uid"].(string)); out["status"] != "Succeeded" {
		t.Fatalf("notify run=%v", out)
	}
	// Channel with secret references must be sanitized in the public view.
	st, action, _ := e.do("POST", path+"/actions/put-channel", e.ownerToken, map[string]any{
		"name": "gotify-secret", "type": "gotify", "target": "https://push.example.test",
		"tokenSecret": "gotify-token", "adminUser": "minicloud", "adminSecret": "gotify-admin-password", "appName": "minicloud",
	}, nil)
	if st != 200 || action["status"] != "Succeeded" {
		t.Fatalf("put-channel gotify=%d %v", st, action)
	}
	st, action, _ = e.do("POST", path+"/actions/put-channel", e.ownerToken, map[string]any{
		"name": "bob-target", "type": "inbox", "target": "bob",
	}, nil)
	if st != 200 || action["status"] != "Succeeded" {
		t.Fatalf("put-channel inbox=%d %v", st, action)
	}

	aliceUID, aliceToken := createNotifyReader(t, e, "Alice Native", "alice.native@example.test")
	bobUID, bobToken := createNotifyReader(t, e, "Bob Native", "bob.native@example.test")

	st, list, _ := e.do("GET", "/api/v1/notify/"+uid+"/messages", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("list=%d %v", st, list)
	}
	rawList := mustJSON(list)
	for _, forbidden := range []string{"tokenSecret", "adminSecret", "adminUser", "gotify-token", "gotify-admin-password"} {
		if strings.Contains(rawList, forbidden) {
			t.Fatalf("notify channel view leaked %q: %s", forbidden, rawList)
		}
	}
	channels := list["channels"].(map[string]any)
	if channels["gotify-secret"] == nil || channels["gotify-secret"].(map[string]any)["type"] != "gotify" {
		t.Fatalf("sanitized channels=%v", channels)
	}

	publish := func(payload map[string]any) map[string]any {
		t.Helper()
		st, out, _ := e.do("POST", "/api/v1/notify/"+uid+"/messages", e.ownerToken, payload, nil)
		if st != 201 {
			t.Fatalf("publish %v=%d %v", payload, st, out)
		}
		return out["message"].(map[string]any)
	}
	broadcast := publish(map[string]any{"title": "broadcast", "message": "all users"})
	if _, ok := broadcast["recipientUid"]; ok {
		t.Fatalf("broadcast unexpectedly targeted: %v", broadcast)
	}
	publish(map[string]any{"title": "alice", "message": "for alice", "recipientUid": aliceUID})
	publish(map[string]any{"title": "bob", "message": "for bob", "recipientUid": bobUID})
	publish(map[string]any{"title": "audience", "message": "user audience", "audience": "user:" + aliceUID})
	publish(map[string]any{"title": "audience-all", "message": "all audience", "audience": "all"})

	countMessages := func(body map[string]any) int {
		messages, _ := body["messages"].([]any)
		return len(messages)
	}
	st, aliceList, _ := e.do("GET", "/api/v1/notify/"+uid+"/messages", aliceToken, nil, nil)
	if st != 200 || countMessages(aliceList) != 4 || aliceList["messageCount"].(float64) != 4 {
		t.Fatalf("alice list=%d %v", st, aliceList)
	}
	rawAlice := mustJSON(aliceList)
	if strings.Contains(rawAlice, "for bob") || !strings.Contains(rawAlice, "for alice") || !strings.Contains(rawAlice, "all audience") {
		t.Fatalf("alice filtering failed: %s", rawAlice)
	}
	st, bobList, _ := e.do("GET", "/api/v1/notify/"+uid+"/messages", bobToken, nil, nil)
	if st != 200 || countMessages(bobList) != 3 || !strings.Contains(mustJSON(bobList), "for bob") || strings.Contains(mustJSON(bobList), "for alice") {
		t.Fatalf("bob list=%d %v", st, bobList)
	}

	// Self-service inbox aggregates only messages visible to the user.
	st, aliceInbox, _ := e.do("GET", "/api/v1/tenants/acme/notify/inbox", aliceToken, nil, nil)
	if st != 200 || len(aliceInbox["items"].([]any)) != 4 || aliceInbox["messageCount"].(float64) != 4 {
		t.Fatalf("alice inbox=%d %v", st, aliceInbox)
	}
	if raw := mustJSON(aliceInbox); strings.Contains(raw, "for bob") || strings.Contains(raw, "gotify-token") {
		t.Fatalf("alice inbox leaked or included wrong message: %s", raw)
	}
	st, bobInbox, _ := e.do("GET", "/api/v1/tenants/acme/notify/inbox", bobToken, nil, nil)
	if st != 200 || len(bobInbox["items"].([]any)) != 3 || !strings.Contains(mustJSON(bobInbox), "for bob") || strings.Contains(mustJSON(bobInbox), "for alice") {
		t.Fatalf("bob inbox=%d %v", st, bobInbox)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/notify/inbox", "", nil, nil); st != 401 {
		t.Fatalf("anonymous inbox=%d", st)
	}
}
