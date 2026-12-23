package server

import (
	"context"
	"strings"
	"testing"
)

func TestDirectoryUserGet(t *testing.T) {
	e := newEnv(t)
	status, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Get User", "email": "get@local.test", "password": "password123", "groups": []string{"admins"},
	}, nil)
	if status != 201 {
		t.Fatalf("create user=%d %v", status, created)
	}
	uid := created["uid"].(string)
	status, got, _ := e.do("GET", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, nil, nil)
	if status != 200 || got["uid"] != uid || got["email"] != "get@local.test" || got["kind"] != "user" || got["hasPassword"] != true {
		t.Fatalf("get user=%d %v", status, got)
	}
	if !strings.Contains(mustJSON(got["localGroups"]), "admins") {
		t.Fatalf("get user localGroups missing admins: %v", got)
	}
	// reader has settings/read, so it may read the user like the list endpoint.
	if status, _, _ := e.do("GET", "/api/v1/tenants/acme/directory/users/"+uid, e.readerToken, nil, nil); status != 200 {
		t.Fatalf("reader get user=%d", status)
	}
	// missing user and wrong tenant resolve to 404.
	if status, _, _ := e.do("GET", "/api/v1/tenants/acme/directory/users/missing-uid", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("missing user=%d", status)
	}
}

func TestDirectoryCRUDManagedIdentityMembershipAndRBAC(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Directory User", "email": "dir@local.test", "password": "password123", "groups": []string{"admins"},
	}, nil)
	if st != 201 || created["hasPassword"] != true || created["authSource"] != "local" {
		t.Fatalf("create user=%d %v", st, created)
	}
	if !strings.Contains(mustJSON(created["localGroups"]), "admins") {
		t.Fatalf("localGroups missing admins: %v", created)
	}
	userUID := created["uid"].(string)
	st, groups, _ := e.do("GET", "/api/v1/tenants/acme/groups", e.ownerToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(groups), `"name":"admins"`) {
		t.Fatalf("auto-created admins group=%d %v", st, groups)
	}
	adminsUID := ""
	for _, raw := range groups["items"].([]any) {
		g := raw.(map[string]any)
		if g["name"] == "admins" {
			adminsUID = g["uid"].(string)
		}
	}
	if adminsUID == "" {
		t.Fatal("admins group uid missing")
	}

	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "Platform Admins"}, nil); st != 201 {
		t.Fatalf("broad group name=%d %v", st, body)
	}
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "bad/group"}, nil); st != 422 {
		t.Fatalf("invalid group name=%d", st)
	}

	st, patched, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+userUID, e.ownerToken, map[string]any{
		"name": "Directory Renamed", "email": "Dir2@Local.Test", "disabled": true,
	}, nil)
	if st != 200 || patched["name"] != "Directory Renamed" || patched["email"] != "dir2@local.test" || patched["subject"] != "dir@local.test" || patched["disabled"] != true {
		t.Fatalf("patch user=%d %v", st, patched)
	}
	if st, _, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+userUID, e.ownerToken, map[string]any{"email": "o@example.test"}, nil); st != 409 {
		t.Fatalf("patch duplicate email=%d", st)
	}
	st, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("me=%d", st)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+me["uid"].(string), e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("self delete=%d", st)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+userUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete user=%d", st)
	}
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.readerToken, map[string]any{"name": "Nope", "email": "nope@local.test", "password": "password123"}, nil); st != 403 {
		t.Fatalf("reader create=%d", st)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/groups/"+adminsUID, e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader delete group=%d", st)
	}

	// Federated user deletion blocks the next federated login until an account with the same email is recreated.
	fed, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "sub-fed-delete", "fed-del@local.test", "Federated", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+fed.UID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete federated=%d", st)
	}
	if blocked, err := e.st.IsUserBlocked(ctx, e.ten.UID, "sub-fed-delete", "fed-del@local.test"); err != nil || !blocked {
		t.Fatalf("expected federated block, blocked=%v err=%v", blocked, err)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Recreated", "email": "fed-del@local.test", "password": "password123",
	}, nil); st != 201 {
		t.Fatalf("recreate blocked email=%d %v", st, body)
	}
	if blocked, err := e.st.IsUserBlocked(ctx, e.ten.UID, "sub-fed-delete", "fed-del@local.test"); err != nil || blocked {
		t.Fatalf("block not lifted, blocked=%v err=%v", blocked, err)
	}

	// Managed identity resource flow.
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	if st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil); st != 202 {
		t.Fatalf("resource put=%d %v", st, body)
	}
	e.srv.cfg.PublicURL = e.ts.URL
	st, id, _ := e.do("PUT", base+"/identity", e.ownerToken, nil, nil)
	if st != 201 || id["principalId"] == "" {
		t.Fatalf("enable identity=%d %v", st, id)
	}
	miUID := id["principalId"].(string)

	st, sp, _ := e.do("POST", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, map[string]string{"name": "ci"}, nil)
	if st != 201 {
		t.Fatalf("sp create=%d %v", st, sp)
	}

	st, principals, _ := e.do("GET", "/api/v1/tenants/acme/directory/principals", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("principals=%d %v", st, principals)
	}
	principalKinds := map[string]bool{}
	for _, raw := range principals["items"].([]any) {
		item := raw.(map[string]any)
		principalKinds[item["kind"].(string)] = true
	}
	for _, kind := range []string{"user", "group", "service_principal", "managed_identity"} {
		if !principalKinds[kind] {
			t.Fatalf("principals missing kind %s: %v", kind, principals)
		}
	}

	st, managed, _ := e.do("GET", "/api/v1/tenants/acme/managedIdentities", e.ownerToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(managed), miUID) || !strings.Contains(mustJSON(managed), `"resourceName":"orders"`) {
		t.Fatalf("managed identities=%d %v", st, managed)
	}

	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups/"+adminsUID+"/members", e.ownerToken, map[string]string{"principalUid": miUID}, nil); st != 201 {
		t.Fatalf("managed identity group add=%d %v", st, body)
	}
	_, gA, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "group-a"}, nil)
	_, gB, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "group-b"}, nil)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups/"+gA["uid"].(string)+"/members", e.ownerToken, map[string]string{"principalUid": gB["uid"].(string)}, nil); st != 201 {
		t.Fatalf("nested group add=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups/"+gB["uid"].(string)+"/members", e.ownerToken, map[string]string{"principalUid": gA["uid"].(string)}, nil); st != 422 {
		t.Fatalf("cycle add=%d %v", st, body)
	}

	st, assignment, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": miUID, "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil)
	if st != 201 {
		t.Fatalf("direct MI role=%d %v", st, assignment)
	}
	sidecar := newMSISidecar(t, e, id["resourceUid"].(string))
	st, tok, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all", map[string]string{"Metadata": "true"})
	if st != 200 || tok["access_token"] == "" {
		t.Fatalf("MI token=%d %v", st, tok)
	}
	miToken := tok["access_token"]
	if st, body, _ := e.do("GET", "/api/v1/catalog", miToken, nil, nil); st != 200 {
		t.Fatalf("MI catalog=%d %v", st, body)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/roleAssignments/"+assignment["uid"].(string), e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete MI role=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/catalog", miToken, nil, nil); st != 403 {
		t.Fatalf("MI catalog after delete=%d", st)
	}

	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": "missing-principal", "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 422 {
		t.Fatalf("invalid principal=%d", st)
	}
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": miUID, "role": "reader", "scopeType": "project", "scopeUid": "missing-project",
	}, nil); st != 422 {
		t.Fatalf("invalid scope=%d", st)
	}

	// Deleting a group removes its assignments.
	_, tempGroup, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "temp-group"}, nil)
	tempUID := tempGroup["uid"].(string)
	st, groupAssign, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": tempUID, "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil)
	if st != 201 {
		t.Fatalf("temp group role=%d %v", st, groupAssign)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/groups/"+tempUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete temp group=%d", st)
	}
	_, assignments, _ := e.do("GET", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, nil, nil)
	if strings.Contains(mustJSON(assignments), tempUID) {
		t.Fatalf("group assignment remains after group delete: %v", assignments)
	}
}
