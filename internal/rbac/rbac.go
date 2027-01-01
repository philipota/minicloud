package rbac

import "github.com/philipota/minicloud/internal/domain"

type Action string

const (
	ActionResourcesRead           Action = "resources/read"
	ActionResourcesWrite          Action = "resources/write"
	ActionResourcesDelete         Action = "resources/delete"
	ActionResourcesAction         Action = "resources/action"
	ActionSecretsReveal           Action = "secrets/reveal"
	ActionLocksManage             Action = "locks/manage"
	ActionRBACManage              Action = "rbac/manage"
	ActionAuditRead               Action = "audit/read"
	ActionProjectsManage          Action = "projects/manage"
	ActionServicePrincipalsManage Action = "serviceprincipals/manage"
	ActionQuotasRead              Action = "quotas/read"
	ActionSettingsRead            Action = "settings/read"
	ActionSettingsManage          Action = "settings/manage"
	ActionProvidersManage         Action = "providers/manage"
	ActionBackupsManage           Action = "backups/manage"
	ActionVaultRead               Action = "vault/read"
	ActionVaultWrite              Action = "vault/write"
	ActionVaultReveal             Action = "vault/reveal"
	ActionTransitRead             Action = "transit/read"
	ActionTransitWrite            Action = "transit/write"
	ActionTransitEncrypt          Action = "transit/encrypt"
	ActionTransitDecrypt          Action = "transit/decrypt"
	ActionSharedChatUse           Action = "shared/chat/use"
	ActionSharedChatAdmin         Action = "shared/chat/admin"
	ActionSharedMeetCreate        Action = "shared/meet/create"
	ActionSharedDriveUse          Action = "shared/drive/use"
	ActionSharedVPNConnect        Action = "shared/vpn/connect"
	ActionSharedGitUse            Action = "shared/git/use"
	ActionSharedNotifyUse         Action = "shared/notify/use"
	ActionSharedDBStudioUse       Action = "shared/dbstudio/use"
	ActionSharedBrokerUse         Action = "shared/broker/use"
	ActionSharedBrokerAdmin       Action = "shared/broker/admin"
	ActionSharedPipelinesUse      Action = "shared/pipelines/use"
	ActionRegistryPull            Action = "registry/pull"
	ActionRegistryPush            Action = "registry/push"
	ActionDatabasesRead           Action = "databases/read"
	ActionCredentialsIssue        Action = "credentials/issue"
)

var AllActions = []Action{
	ActionResourcesRead, ActionResourcesWrite, ActionResourcesDelete, ActionResourcesAction,
	ActionSecretsReveal, ActionLocksManage, ActionRBACManage, ActionAuditRead, ActionProjectsManage,
	ActionServicePrincipalsManage, ActionQuotasRead, ActionSettingsRead, ActionSettingsManage,
	ActionProvidersManage, ActionBackupsManage, ActionVaultRead, ActionVaultWrite, ActionVaultReveal,
	ActionTransitRead, ActionTransitWrite, ActionTransitEncrypt, ActionTransitDecrypt,
	ActionSharedChatUse, ActionSharedChatAdmin, ActionSharedMeetCreate, ActionSharedDriveUse, ActionSharedVPNConnect,
	ActionSharedGitUse, ActionSharedNotifyUse, ActionSharedDBStudioUse, ActionSharedBrokerUse, ActionSharedBrokerAdmin, ActionSharedPipelinesUse, ActionRegistryPull, ActionRegistryPush, ActionDatabasesRead, ActionCredentialsIssue,
}

var BuiltInRoles = map[string][]Action{
	"owner":       AllActions,
	"contributor": {ActionResourcesRead, ActionResourcesWrite, ActionResourcesDelete, ActionResourcesAction, ActionSecretsReveal, ActionLocksManage, ActionAuditRead, ActionQuotasRead, ActionSettingsRead, ActionVaultRead, ActionVaultWrite, ActionVaultReveal, ActionTransitRead, ActionTransitWrite, ActionTransitEncrypt, ActionTransitDecrypt, ActionSharedChatUse, ActionSharedMeetCreate, ActionSharedDriveUse, ActionSharedVPNConnect, ActionSharedGitUse, ActionSharedNotifyUse, ActionSharedDBStudioUse, ActionSharedBrokerUse, ActionSharedPipelinesUse, ActionDatabasesRead, ActionCredentialsIssue},
	"operator":    {ActionResourcesRead, ActionResourcesAction, ActionQuotasRead, ActionSettingsRead, ActionBackupsManage, ActionVaultRead, ActionTransitRead, ActionSharedChatUse, ActionSharedMeetCreate, ActionSharedDriveUse, ActionSharedVPNConnect, ActionSharedGitUse, ActionSharedNotifyUse, ActionSharedDBStudioUse, ActionSharedBrokerUse, ActionSharedPipelinesUse, ActionDatabasesRead, ActionCredentialsIssue},
	"reader":      {ActionResourcesRead, ActionQuotasRead, ActionSettingsRead, ActionAuditRead, ActionVaultRead, ActionTransitRead},
}

type Scope struct {
	Type             domain.ScopeType
	TenantUID        string
	ProjectUID       string
	ResourceGroupUID string
	ResourceUID      string
}

func PermissionForAction(action Action) bool {
	for _, a := range AllActions {
		if a == action {
			return true
		}
	}
	return false
}
func ValidRole(role string) bool { _, ok := BuiltInRoles[role]; return ok }

// IsForbiddenForManagedIdentity lists administrative permissions that must
// never be granted to a workload managed identity, regardless of whether they
// come from a direct assignment, a group, or a custom role.
func IsForbiddenForManagedIdentity(action Action) bool {
	switch action {
	case ActionRBACManage, ActionProvidersManage, ActionServicePrincipalsManage, ActionSettingsManage,
		ActionBackupsManage, ActionSecretsReveal, ActionResourcesDelete, ActionLocksManage,
		ActionSharedChatAdmin, ActionSharedBrokerAdmin:
		return true
	default:
		return false
	}
}

func hasPermission(role string, action Action) bool {
	for _, a := range BuiltInRoles[role] {
		if a == action {
			return true
		}
	}
	return false
}

func InheritedScopes(target Scope) []Scope {
	out := []Scope{target}
	switch target.Type {
	case domain.ScopeResource:
		out = append(out, Scope{Type: domain.ScopeResourceGroup, TenantUID: target.TenantUID, ProjectUID: target.ProjectUID, ResourceGroupUID: target.ResourceGroupUID})
		fallthrough
	case domain.ScopeResourceGroup:
		out = append(out, Scope{Type: domain.ScopeProject, TenantUID: target.TenantUID, ProjectUID: target.ProjectUID})
		fallthrough
	case domain.ScopeProject:
		out = append(out, Scope{Type: domain.ScopeTenant, TenantUID: target.TenantUID})
	}
	return out
}

func scopeMatches(assignment domain.RoleAssignment, scope Scope) bool {
	if assignment.ScopeType != string(scope.Type) {
		return false
	}
	switch scope.Type {
	case domain.ScopeTenant:
		return assignment.ScopeUID == scope.TenantUID
	case domain.ScopeProject:
		return assignment.ScopeUID == scope.ProjectUID && (assignment.TenantUID == "" || assignment.TenantUID == scope.TenantUID)
	case domain.ScopeResourceGroup:
		return assignment.ScopeUID == scope.ResourceGroupUID
	case domain.ScopeResource:
		return assignment.ScopeUID == scope.ResourceUID
	}
	return false
}

func Authorize(assignments []domain.RoleAssignment, groups []string, action Action, target Scope) bool {
	return AuthorizeWithRoles(assignments, groups, action, target, nil)
}

func AuthorizeWithRoles(assignments []domain.RoleAssignment, groups []string, action Action, target Scope, custom map[string][]Action) bool {
	scopes := InheritedScopes(target)
	for _, a := range assignments {
		if a.PrincipalUID == "" {
			continue
		}
		perms, ok := BuiltInRoles[a.Role]
		if !ok && custom != nil {
			perms, ok = custom[a.Role]
		}
		if !ok {
			continue
		}
		allowed := false
		for _, p := range perms {
			if p == action {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}
		for _, s := range scopes {
			if scopeMatches(a, s) {
				return true
			}
		}
	}
	return false
}

// ScopeVaultSecret marks a role assignment that grants access to a single Key
// Vault secret (or key/certificate name). The assignment's ScopeUID encodes the
// binding as "<vaultUID>/<name>"; TenantUID is the tenant that owns the vault.
const ScopeVaultSecret = "vault_secret"

// AuthorizeKeyVaultSecret checks whether a principal holds an explicit
// vault/secret binding (scope type "vault_secret") for the named secret. Vault
// wide grants are not considered here; callers combine this with Authorize over
// the vault resource scope.
func AuthorizeKeyVaultSecret(assignments []domain.RoleAssignment, action Action, tenantUID, vaultUID, secret string, custom map[string][]Action) bool {
	want := vaultUID + "/" + secret
	for _, a := range assignments {
		if a.PrincipalUID == "" || a.ScopeType != ScopeVaultSecret {
			continue
		}
		perms, ok := BuiltInRoles[a.Role]
		if !ok && custom != nil {
			perms, ok = custom[a.Role]
		}
		if !ok {
			continue
		}
		allowed := false
		for _, p := range perms {
			if p == action {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}
		if a.ScopeUID == want && (a.TenantUID == "" || a.TenantUID == tenantUID) {
			return true
		}
	}
	return false
}
