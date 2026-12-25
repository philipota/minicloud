package server

import (
	"context"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
)

func roleListContains(t *testing.T, body map[string]any, name string) bool {
	t.Helper()
	items, _ := body["items"].([]any)
	for _, item := range items {
		if m, ok := item.(map[string]any); ok && m["name"] == name {
			return true
		}
	}
	return false
}

func TestCustomRolesAreTenantScoped(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	bUID, _ := domain.NewUID()
	tenB := domain.Tenant{UID: bUID, Name: "globex"}
	if err := e.st.CreateTenant(ctx, tenB); err != nil {
		t.Fatal(err)
	}
	ownerB, err := e.st.UpsertUserBySubject(ctx, tenB.UID, "owner-b", "ownerb@example.test", "Owner B", nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerBRA, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ownerBRA, PrincipalUID: ownerB.UID, Role: "owner", ScopeType: "tenant", ScopeUID: tenB.UID, TenantUID: tenB.UID}); err != nil {
		t.Fatal(err)
	}
	userB, err := e.st.UpsertUserBySubject(ctx, tenB.UID, "user-b", "userb@example.test", "User B", nil)
	if err != nil {
		t.Fatal(err)
	}
	tokSvc := auth.NewTokenService(e.st)
	ownerBToken, _, err := tokSvc.Generate(ctx, ownerB.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	userBToken, _, err := tokSvc.Generate(ctx, userB.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// Custom role created in tenant A.
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "catalog-reader", "permissions": []string{"resources/read"},
	}, nil); st != 201 {
		t.Fatalf("role create A=%d %v", st, body)
	}

	// Tenant B list must not expose tenant A's role.
	st, rolesB, _ := e.do("GET", "/api/v1/roles", ownerBToken, nil, nil)
	if st != 200 || roleListContains(t, rolesB, "catalog-reader") {
		t.Fatalf("tenant B roles=%d %v", st, rolesB)
	}

	// Tenant B cannot assign a role that only exists in tenant A.
	st, body, _ := e.do("POST", "/api/v1/tenants/globex/roleAssignments", ownerBToken, map[string]string{
		"principalUid": userB.UID, "role": "catalog-reader", "scopeType": "tenant", "scopeUid": tenB.UID,
	}, nil)
	if st != 422 {
		t.Fatalf("assign tenant A role in B=%d %v", st, body)
	}

	// Even a pre-existing assignment in tenant B cannot use tenant A's role.
	raUID, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: raUID, PrincipalUID: userB.UID, Role: "catalog-reader",
		ScopeType: string(domain.ScopeTenant), ScopeUID: tenB.UID, TenantUID: tenB.UID,
	}); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("GET", "/api/v1/catalog", userBToken, nil, nil); st != 403 {
		t.Fatalf("tenant B used tenant A role: %d", st)
	}

	// Once tenant B defines its own role with the same name, the assignment works.
	st, body, _ = e.do("POST", "/api/v1/roles", ownerBToken, map[string]any{
		"name": "catalog-reader", "permissions": []string{"resources/read"},
	}, nil)
	if st != 201 {
		t.Fatalf("role create B=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", "/api/v1/catalog", userBToken, nil, nil); st != 200 {
		t.Fatalf("tenant B own role=%d %v", st, body)
	}

	// Deleting a role still assigned in the same tenant is refused.
	charlie, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "charlie", "charlie@example.test", "Charlie", nil)
	if err != nil {
		t.Fatal(err)
	}
	raA, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: raA, PrincipalUID: charlie.UID, Role: "catalog-reader",
		ScopeType: string(domain.ScopeTenant), ScopeUID: e.ten.UID, TenantUID: e.ten.UID,
	}); err != nil {
		t.Fatal(err)
	}
	if st, body, _ := e.do("DELETE", "/api/v1/roles/catalog-reader", e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("delete assigned role=%d %v", st, body)
	}

	// An assignment in tenant A must not block deleting a same-named role in B.
	st, body, _ = e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "tenant-a-only", "permissions": []string{"resources/read"},
	}, nil)
	if st != 201 {
		t.Fatalf("a-only create A=%d %v", st, body)
	}
	raA2, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: raA2, PrincipalUID: charlie.UID, Role: "tenant-a-only",
		ScopeType: string(domain.ScopeTenant), ScopeUID: e.ten.UID, TenantUID: e.ten.UID,
	}); err != nil {
		t.Fatal(err)
	}
	st, body, _ = e.do("POST", "/api/v1/roles", ownerBToken, map[string]any{
		"name": "tenant-a-only", "permissions": []string{"resources/read"},
	}, nil)
	if st != 201 {
		t.Fatalf("a-only create B=%d %v", st, body)
	}
	if st, body, _ := e.do("DELETE", "/api/v1/roles/tenant-a-only", ownerBToken, nil, nil); st != 204 {
		t.Fatalf("delete B role blocked by A assignment=%d %v", st, body)
	}
	if st, _, _ := e.do("GET", "/api/v1/roles", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("list A after B delete=%d", st)
	}
}
