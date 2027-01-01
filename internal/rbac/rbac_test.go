package rbac

import (
	"testing"

	"github.com/philipota/minicloud/internal/domain"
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

func TestDBStudioActionsAndScopeInheritance(t *testing.T) {
	if !PermissionForAction(ActionSharedDBStudioUse) || !PermissionForAction(ActionDatabasesRead) {
		t.Fatal("DB Studio actions missing from AllActions")
	}
	for _, name := range []string{"owner", "contributor", "operator"} {
		role := BuiltInRoles[name]
		foundUse, foundRead := false, false
		for _, action := range role {
			foundUse = foundUse || action == ActionSharedDBStudioUse
			foundRead = foundRead || action == ActionDatabasesRead
		}
		if !foundUse || !foundRead {
			t.Fatalf("%s must include DB Studio use and database read", name)
		}
	}
	for _, action := range BuiltInRoles["reader"] {
		if action == ActionSharedDBStudioUse || action == ActionDatabasesRead {
			t.Fatalf("reader must not receive %s by default", action)
		}
	}
	scope := Scope{Type: domain.ScopeResource, TenantUID: "t", ProjectUID: "p", ResourceGroupUID: "g", ResourceUID: "r"}
	assignments := []domain.RoleAssignment{{UID: "ra", PrincipalUID: "u", Role: "db-reader", ScopeType: "project", ScopeUID: "p", TenantUID: "t"}}
	custom := map[string][]Action{"db-reader": {ActionDatabasesRead}}
	if !AuthorizeWithRoles(assignments, nil, ActionDatabasesRead, scope, custom) {
		t.Fatal("project-scoped databases/read must inherit to resource target")
	}
	if AuthorizeWithRoles(assignments, nil, ActionSharedDBStudioUse, scope, custom) {
		t.Fatal("database read must not grant service access")
	}
}

func TestManagedIdentityForbiddenActions(t *testing.T) {
	for _, action := range []Action{
		ActionRBACManage, ActionProvidersManage, ActionServicePrincipalsManage, ActionSettingsManage,
		ActionBackupsManage, ActionSecretsReveal, ActionResourcesDelete, ActionLocksManage,
	} {
		if !IsForbiddenForManagedIdentity(action) {
			t.Fatalf("managed identity action %s must be forbidden", action)
		}
	}
	for _, action := range []Action{
		ActionResourcesRead, ActionResourcesWrite, ActionResourcesAction,
		ActionVaultRead, ActionVaultWrite, ActionVaultReveal, ActionCredentialsIssue,
		ActionTransitEncrypt,
	} {
		if IsForbiddenForManagedIdentity(action) {
			t.Fatalf("managed identity workload action %s should remain allowed", action)
		}
	}
}

func TestServiceAdminActionsAreOwnerOnlyByDefault(t *testing.T) {
	for _, action := range []Action{ActionSharedBrokerUse, ActionSharedBrokerAdmin, ActionSharedChatUse, ActionSharedChatAdmin} {
		if !PermissionForAction(action) {
			t.Fatalf("action %s missing from AllActions", action)
		}
	}
	for _, role := range []string{"contributor", "operator"} {
		for _, action := range BuiltInRoles[role] {
			if action == ActionSharedBrokerAdmin || action == ActionSharedChatAdmin {
				t.Fatalf("%s must not receive admin action %s by default", role, action)
			}
		}
	}
	for _, action := range []Action{ActionSharedBrokerAdmin, ActionSharedChatAdmin} {
		if !IsForbiddenForManagedIdentity(action) {
			t.Fatalf("managed identity must not receive admin action %s", action)
		}
	}
	owner := BuiltInRoles["owner"]
	for _, action := range []Action{ActionSharedBrokerAdmin, ActionSharedChatAdmin} {
		found := false
		for _, candidate := range owner {
			if candidate == action {
				found = true
			}
		}
		if !found {
			t.Fatalf("owner missing admin action %s", action)
		}
	}
}

func TestDeliveryActionsAndRoleDefaults(t *testing.T) {
	for _, action := range []Action{ActionRegistryPull, ActionRegistryPush, ActionSharedPipelinesUse} {
		if !PermissionForAction(action) {
			t.Fatalf("action %s missing from AllActions", action)
		}
	}
	owner := BuiltInRoles["owner"]
	for _, wanted := range []Action{ActionRegistryPull, ActionRegistryPush, ActionSharedPipelinesUse} {
		found := false
		for _, action := range owner {
			if action == wanted {
				found = true
			}
		}
		if !found {
			t.Fatalf("owner missing %s", wanted)
		}
	}
	for _, role := range []string{"contributor", "operator"} {
		found := false
		for _, action := range BuiltInRoles[role] {
			if action == ActionSharedPipelinesUse {
				found = true
			}
			if action == ActionRegistryPull || action == ActionRegistryPush {
				t.Fatalf("%s must not receive registry push/pull by default", role)
			}
		}
		if !found {
			t.Fatalf("%s missing %s", role, ActionSharedPipelinesUse)
		}
	}
}
