package server

import (
	"context"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
)

func TestFirstClassGroupsAndCustomRoles(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	charlie, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "sub-charlie", "charlie@example.test", "Charlie", nil)
	if err != nil {
		t.Fatal(err)
	}
	tokSvc := auth.NewTokenService(e.st)
	chToken, _, err := tokSvc.Generate(ctx, charlie.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("GET", "/api/v1/catalog", chToken, nil, nil); st != 403 {
		t.Fatalf("catalog before role=%d", st)
	}

	// Custom role: unknown permission rejected, builtin deletion rejected, valid role created.
	if st, _, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{"name": "bad-role", "permissions": []string{"does/not/exist"}}, nil); st != 422 {
		t.Fatalf("bad perms=%d", st)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/roles/owner", e.ownerToken, nil, nil); st != 403 {
		t.Fatalf("delete builtin=%d", st)
	}
	st, role, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{"name": "catalog-reader", "permissions": []string{"resources/read"}}, nil)
	if st != 201 || role["name"] != "catalog-reader" {
		t.Fatalf("role create=%d %v", st, role)
	}
	st, body, _ := e.do("PUT", "/api/v1/roles/catalog-reader", e.ownerToken, map[string]any{"permissions": []string{"resources/read", "quotas/read"}}, nil)
	if st != 200 {
		t.Fatalf("role update=%d %v", st, body)
	}
	if perms, _ := body["permissions"].([]any); len(perms) != 2 || perms[1] != "quotas/read" {
		t.Fatalf("updated permissions=%v", perms)
	}
	if st, _, _ := e.do("PUT", "/api/v1/roles/owner", e.ownerToken, map[string]any{"permissions": []string{"resources/read"}}, nil); st != 403 {
		t.Fatalf("update builtin=%d", st)
	}
	if st, _, _ := e.do("PUT", "/api/v1/roles/catalog-reader", e.ownerToken, map[string]any{"permissions": []string{"does/not/exist"}}, nil); st != 422 {
		t.Fatalf("update bad perms=%d", st)
	}
	st, roles, _ := e.do("GET", "/api/v1/roles", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("roles=%d", st)
	}
	foundRole := false
	for _, item := range roles["items"].([]any) {
		if item.(map[string]any)["name"] == "catalog-reader" {
			foundRole = true
		}
	}
	if !foundRole {
		t.Fatal("custom role missing from list")
	}

	// Group CRUD + membership.
	st, grp, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "devs"}, nil)
	if st != 201 || grp["uid"] == "" {
		t.Fatalf("group create=%d %v", st, grp)
	}
	groupUID := grp["uid"].(string)
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/groups/"+groupUID+"/members", e.ownerToken, map[string]string{"principalUid": charlie.UID}, nil); st != 201 {
		t.Fatalf("member add=%d", st)
	}

	// Grant custom role to the group; charlie inherits via membership.
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{"principalUid": groupUID, "role": "catalog-reader", "scopeType": "tenant", "scopeUid": e.ten.UID}, nil); st != 201 {
		t.Fatalf("role assign=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", "/api/v1/catalog", chToken, nil, nil); st != 200 {
		t.Fatalf("catalog via group=%d %v", st, body)
	}
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/projects", chToken, map[string]string{"name": "nope"}, nil); st != 403 {
		t.Fatalf("write via group=%d", st)
	}

	// OIDC group claim maps to a local group by name when present.
	st, admins, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "admins"}, nil)
	if st != 201 {
		t.Fatalf("admins group=%d %v", st, admins)
	}
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{"principalUid": admins["uid"].(string), "role": "owner", "scopeType": "tenant", "scopeUid": e.ten.UID}, nil); st != 201 {
		t.Fatalf("admins role=%d", st)
	}
	claimed, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "sub-claim", "claim@example.test", "Claim", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	claimToken, _, _ := tokSvc.Generate(ctx, claimed.UID, time.Hour)
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/projects", claimToken, map[string]string{"name": "from-claim"}, nil); st != 201 {
		t.Fatalf("claim group owner=%d", st)
	}

	// Removing member revokes inherited access.
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/groups/"+groupUID+"/members/"+charlie.UID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("member remove=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/catalog", chToken, nil, nil); st != 403 {
		t.Fatalf("catalog after remove=%d", st)
	}
	_ = domain.ScopeTenant
}
