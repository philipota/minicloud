package rbac

import (
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestAuthorizeMatrixAndInheritance(t *testing.T) {
	root := Scope{Type: domain.ScopeTenant, TenantUID: "t1"}
	other := Scope{Type: domain.ScopeProject, TenantUID: "t1", ProjectUID: "p2"}
	res := Scope{Type: domain.ScopeResource, TenantUID: "t1", ProjectUID: "p1", ResourceGroupUID: "g1", ResourceUID: "r1"}
	owner := []domain.RoleAssignment{{PrincipalUID: "u1", Role: "owner", ScopeType: "tenant", ScopeUID: "t1"}}
	if !Authorize(owner, nil, ActionSettingsManage, root) || !Authorize(owner, nil, ActionResourcesDelete, res) {
		t.Fatal("owner should be allowed everywhere")
	}
	reader := []domain.RoleAssignment{{PrincipalUID: "u1", Role: "reader", ScopeType: "tenant", ScopeUID: "t1"}}
	if !Authorize(reader, nil, ActionResourcesRead, res) {
		t.Fatal("reader read")
	}
	for _, a := range []Action{ActionResourcesWrite, ActionResourcesDelete, ActionSecretsReveal, ActionSettingsManage} {
		if Authorize(reader, nil, a, res) {
			t.Fatalf("reader should not %s", a)
		}
	}
	projReader := []domain.RoleAssignment{{PrincipalUID: "u1", Role: "reader", ScopeType: "project", ScopeUID: "p1", TenantUID: "t1"}}
	if Authorize(projReader, nil, ActionResourcesRead, other) {
		t.Fatal("sibling project must be denied")
	}
	if Authorize(projReader, nil, ActionResourcesRead, root) {
		t.Fatal("tenant must be denied")
	}
	op := []domain.RoleAssignment{{PrincipalUID: "u1", Role: "operator", ScopeType: "tenant", ScopeUID: "t1"}}
	if !Authorize(op, nil, ActionResourcesAction, res) || !Authorize(op, nil, ActionBackupsManage, res) || Authorize(op, nil, ActionResourcesWrite, res) {
		t.Fatal("operator matrix")
	}
	groupAssign := []domain.RoleAssignment{{PrincipalUID: "admins", Role: "owner", ScopeType: "tenant", ScopeUID: "t1"}}
	if !Authorize(groupAssign, []string{"users", "admins"}, ActionRBACManage, root) {
		t.Fatal("group assignment")
	}
	if Authorize([]domain.RoleAssignment{{PrincipalUID: "u1", Role: "nope", ScopeType: "tenant", ScopeUID: "t1"}}, nil, ActionResourcesRead, res) {
		t.Fatal("unknown role denied")
	}
	if len(AllActions) == 0 || !PermissionForAction(ActionResourcesRead) {
		t.Fatal("actions list")
	}
}
