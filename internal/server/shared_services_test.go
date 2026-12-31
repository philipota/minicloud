package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/sharedservices"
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
	expected := map[string]string{"chat": "MiniCloud Chat", "meet": "MiniCloud Meet", "drive": "MiniCloud Drive", "vpn": "MiniCloud VPN", "broker": "MiniCloud Message Broker"}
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

func TestSharedServiceAccountsFollowUserLifecycle(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Alice Shared", "email": "alice.shared@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	uid := created["uid"].(string)
	check := func(service, status string) map[string]map[string]any {
		st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/"+service+"/accounts", e.ownerToken, nil, nil)
		if st != 200 {
			t.Fatalf("accounts %s=%d %v", service, st, body)
		}
		out := map[string]map[string]any{}
		for _, raw := range body["items"].([]any) {
			item := raw.(map[string]any)
			if item["principalUid"] == uid {
				out[item["serviceId"].(string)] = item
				if item["externalId"] == "" || item["status"] != status {
					t.Fatalf("account %s unexpected=%v", service, item)
				}
				raw := mustJSON(item)
				if strings.Contains(strings.ToLower(raw), "secret") || strings.Contains(strings.ToLower(raw), "password") {
					t.Fatalf("account leaked secret material: %s", raw)
				}
			}
		}
		return out
	}
	for _, service := range []string{"chat", "meet", "drive", "vpn"} {
		accounts := check(service, "Active")
		if accounts[service] == nil {
			t.Fatalf("missing automatic %s account: %v", service, accounts)
		}
	}
	// Disabling the user propagates to shared-service accounts.
	if st, body, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, map[string]any{"disabled": true}, nil); st != 200 {
		t.Fatalf("disable user=%d %v", st, body)
	}
	for _, service := range []string{"chat", "meet", "drive", "vpn"} {
		check(service, "Disabled")
	}
	// Deleting removes the registry entries from the API list; desired deletion
	// tombstones remain in the store for asynchronous reconciliation.
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete user=%d", st)
	}
	st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/chat/accounts", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("accounts after delete=%d %v", st, body)
	}
	for _, raw := range body["items"].([]any) {
		if raw.(map[string]any)["principalUid"] == uid {
			t.Fatalf("deleted user account still present: %v", raw)
		}
	}
	// Unknown service is rejected cleanly.
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/unknown/accounts", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("unknown shared service status=%d", st)
	}
}

func TestSharedMeetMeetingCreationRequiresActiveUserAndShareLink(t *testing.T) {
	e := newEnv(t)
	// Anonymous guest cannot create a meeting.
	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"
	if st, _, _ := e.do("POST", meetingPath, "", map[string]any{"title": "guest"}, nil); st != 401 {
		t.Fatalf("anonymous meeting creation=%d", st)
	}
	// Service principal cannot create a user meeting.
	spUID, _ := domain.NewUID()
	if err := e.st.CreateServicePrincipal(t.Context(), domain.Principal{UID: spUID, Kind: "service_principal", TenantUID: e.ten.UID, Name: "bot-meet"}); err != nil {
		t.Fatal(err)
	}
	spToken, _, err := e.srv.deps.Tokens.Generate(t.Context(), spUID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("POST", meetingPath, spToken, map[string]any{"title": "bot"}, nil); st != 403 {
		t.Fatalf("service principal meeting creation=%d", st)
	}
	// Active user creates a meeting with a shareable link.
	st, body, _ := e.do("POST", meetingPath, e.ownerToken, map[string]any{
		"title": "Weekly family call", "lobby": true, "password": "s3cret-room", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create meeting=%d %v", st, body)
	}
	room, _ := body["room"].(string)
	join, _ := body["joinUrl"].(string)
	if room == "" || !strings.Contains(join, "meet."+e.ten.UID+".home.lab") || !strings.Contains(join, room) {
		t.Fatalf("meeting response=%v", body)
	}
	raw := mustJSON(body)
	if strings.Contains(raw, "s3cret-room") || strings.Contains(raw, "passwordHash") {
		t.Fatalf("meeting leaked password material: %s", raw)
	}
	if body["hasPassword"] != true || body["lobby"] != true {
		t.Fatalf("meeting policy missing: %v", body)
	}
	// Listing returns the meeting for the tenant without secrets.
	st, list, _ := e.do("GET", meetingPath, e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 || strings.Contains(mustJSON(list), "s3cret-room") {
		t.Fatalf("list meetings=%d %v", st, list)
	}
	// Disabled user cannot create meetings even with an old bearer token.
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Disabled Meet User", "email": "disabled.meet@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, user)
	}
	uid := user["uid"].(string)
	userToken, _, err := e.srv.deps.Tokens.Generate(t.Context(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, map[string]any{"disabled": true}, nil); st != 200 {
		t.Fatal("disable user")
	}
	if st, _, _ := e.do("POST", meetingPath, userToken, map[string]any{"title": "blocked"}, nil); st != 401 {
		t.Fatalf("disabled user meeting creation=%d", st)
	}
}

func TestSharedServicePermissionsControlMeetAndVPNAndPortalAccess(t *testing.T) {
	e := newEnv(t)
	// Owner has all shared permissions.
	st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/access", e.ownerToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(body), `"canCreate":true`) || !strings.Contains(mustJSON(body), `"canConnect":true`) {
		t.Fatalf("owner access=%d %v", st, body)
	}
	// Reader has no shared create/connect permission by default.
	st, body, _ = e.do("GET", "/api/v1/tenants/acme/shared-services/access", e.readerToken, nil, nil)
	if st != 200 || strings.Contains(mustJSON(body), `"canCreate":true`) || strings.Contains(mustJSON(body), `"canConnect":true`) {
		t.Fatalf("reader access=%d %v", st, body)
	}
	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"
	if st, _, _ := e.do("POST", meetingPath, e.readerToken, map[string]any{"title": "blocked"}, nil); st != 403 {
		t.Fatalf("reader meeting creation=%d", st)
	}
	// A user granted a specific custom permission can create a meeting and connect VPN.
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Meet Member", "email": "member@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, user)
	}
	uid := user["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "meet-vpn-member", "permissions": []string{"shared/meet/create", "shared/vpn/connect"},
	}, nil); st != 201 {
		t.Fatalf("create role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": uid, "role": "meet-vpn-member", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role=%d %v", st, body)
	}
	memberToken, _, err := e.srv.deps.Tokens.Generate(t.Context(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, body, _ = e.do("GET", "/api/v1/tenants/acme/shared-services/access", memberToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(body), `"canCreate":true`) || !strings.Contains(mustJSON(body), `"canConnect":true`) || !strings.Contains(mustJSON(body), `"canManageOwn":true`) {
		t.Fatalf("member access=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", meetingPath, memberToken, map[string]any{"title": "Member call"}, nil); st != 201 {
		t.Fatalf("member meeting create=%d %v", st, body)
	}
}

func TestDirectoryUserLifecycleDoesNotCallSharedServiceAdapterSynchronously(t *testing.T) {
	e := newEnv(t)
	adapter := &countingSharedAdapter{serviceID: sharedservices.ServiceChat}
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{sharedservices.ServiceChat: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.AttachSharedServicesRuntime(rt)
	adapterCalls := func() int {
		adapter.mu.Lock()
		defer adapter.mu.Unlock()
		return adapter.ensured
	}

	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Async Alice", "email": "async.alice@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	uid := created["uid"].(string)
	if calls := adapterCalls(); calls != 0 {
		t.Fatalf("create called shared-service adapter synchronously: %d", calls)
	}
	st, _, _ = e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, map[string]any{"disabled": true}, nil)
	if st != 200 {
		t.Fatalf("disable user=%d", st)
	}
	if calls := adapterCalls(); calls != 0 {
		t.Fatalf("update called shared-service adapter synchronously: %d", calls)
	}
	visible, err := e.st.ListSharedServiceAccounts(context.Background(), e.ten.UID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	disabledSeen := false
	for _, account := range visible {
		if account.PrincipalUID == uid {
			disabledSeen = true
			if account.Status != "Disabled" {
				t.Fatalf("desired disabled status not stored: %+v", account)
			}
		}
	}
	if !disabledSeen {
		t.Fatalf("chat account missing after disable: %+v", visible)
	}
	st, _, _ = e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, nil, nil)
	if st != 204 {
		t.Fatalf("delete user=%d", st)
	}
	if calls := adapterCalls(); calls != 0 {
		t.Fatalf("delete called shared-service adapter synchronously: %d", calls)
	}
	visible, err = e.st.ListSharedServiceAccounts(context.Background(), e.ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range visible {
		if account.PrincipalUID == uid {
			t.Fatalf("deleted user account still visible: %+v", account)
		}
	}
	all, err := e.st.ListSharedServiceAccountsAll(context.Background(), e.ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	tombstones := 0
	for _, account := range all {
		if account.PrincipalUID == uid {
			tombstones++
			if account.Status != "Deleted" {
				t.Fatalf("expected deletion tombstone, got %+v", account)
			}
		}
	}
	if tombstones != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("tombstones=%d want=%d", tombstones, len(domain.DefaultSharedServiceIDs))
	}
}
