package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Subscription mirrors the platform subscription object.
type Subscription struct {
	UID       string    `json:"uid"`
	TenantUID string    `json:"tenantUid"`
	Name      string    `json:"name"`
	Plan      string    `json:"plan,omitempty"`
	State     string    `json:"state,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (c *Client) CreateSubscription(ctx context.Context, tenant, name, plan string) (Subscription, error) {
	var out Subscription
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/subscriptions", map[string]string{"name": name, "plan": plan}, nil, &out)
	return out, err
}

func (c *Client) GetSubscription(ctx context.Context, tenant, ref string) (Subscription, error) {
	var out Subscription
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/subscriptions/"+url.PathEscape(ref), nil, nil, &out)
	return out, err
}

func (c *Client) ListSubscriptions(ctx context.Context, tenant string) ([]Subscription, error) {
	var out struct {
		Items []Subscription `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/subscriptions", nil, nil, &out)
	return out.Items, err
}

func (c *Client) DeleteSubscription(ctx context.Context, tenant, ref string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/subscriptions/"+url.PathEscape(ref), nil, nil, nil)
	return err
}

func (c *Client) CreateProjectInSubscription(ctx context.Context, tenant, sub, name string) (Project, error) {
	var out Project
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/subscriptions/"+url.PathEscape(sub)+"/projects", map[string]string{"name": name}, nil, &out)
	return out, err
}

// ResourceLock mirrors the platform resource lock object.
type ResourceLock struct {
	UID       string    `json:"uid"`
	ScopeType string    `json:"scopeType"`
	ScopeUID  string    `json:"scopeUid"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"` // CanNotDelete | ReadOnly
	CreatedBy string    `json:"createdBy,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// lockPath returns the lock endpoint path. When resourceUID is non-empty the
// lock is scoped to that resource; otherwise it is scoped to the resource group.
func lockPath(tenant, project, group, name, resourceUID string) string {
	base := "/api/v1/tenants/" + url.PathEscape(tenant) + "/projects/" + url.PathEscape(project) + "/resourceGroups/" + url.PathEscape(group)
	if resourceUID != "" {
		return base + "/resources/" + url.PathEscape(resourceUID) + "/locks/" + url.PathEscape(name)
	}
	return base + "/locks/" + url.PathEscape(name)
}

func (c *Client) CreateLock(ctx context.Context, tenant, project, group, name, kind, resourceUID string) (ResourceLock, error) {
	var out ResourceLock
	_, _, err := c.do(ctx, http.MethodPut, lockPath(tenant, project, group, name, resourceUID), map[string]string{"kind": kind}, nil, &out)
	return out, err
}

func (c *Client) GetLock(ctx context.Context, tenant, project, group, name, resourceUID string) (ResourceLock, error) {
	var out ResourceLock
	_, _, err := c.do(ctx, http.MethodGet, lockPath(tenant, project, group, name, resourceUID), nil, nil, &out)
	return out, err
}

func (c *Client) ListLocks(ctx context.Context, tenant, project, group string) ([]ResourceLock, error) {
	var out struct {
		Items []ResourceLock `json:"items"`
	}
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/projects/" + url.PathEscape(project) + "/resourceGroups/" + url.PathEscape(group) + "/locks"
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Items, err
}

// ListResourceLocks lists locks scoped to a single resource.
func (c *Client) ListResourceLocks(ctx context.Context, tenant, project, group, resourceUID string) ([]ResourceLock, error) {
	var out struct {
		Items []ResourceLock `json:"items"`
	}
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/projects/" + url.PathEscape(project) + "/resourceGroups/" + url.PathEscape(group) + "/resources/" + url.PathEscape(resourceUID) + "/locks"
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Items, err
}

func (c *Client) DeleteLock(ctx context.Context, tenant, project, group, name, resourceUID string) error {
	_, _, err := c.do(ctx, http.MethodDelete, lockPath(tenant, project, group, name, resourceUID), nil, nil, nil)
	return err
}

// ManagedIdentity mirrors the platform managed identity object. It exposes no
// user-held secret: token acquisition is handled inside the workload pod by
// the platform MSI sidecar.
type ManagedIdentity struct {
	PrincipalUID           string                 `json:"principalId"`
	TenantUID              string                 `json:"tenantId"`
	ResourceUID            string                 `json:"resourceUid"`
	ClientID               string                 `json:"clientId"`
	Type                   string                 `json:"type"`
	TokenEndpoint          string                 `json:"tokenEndpoint,omitempty"`
	UserAssignedIdentities []UserAssignedIdentity `json:"userAssignedIdentities,omitempty"`
	CreatedAt              time.Time              `json:"createdAt"`
}

func (c *Client) EnableManagedIdentity(ctx context.Context, tenant, project, group, provider, typ, name string) (ManagedIdentity, error) {
	var out ManagedIdentity
	_, _, err := c.do(ctx, http.MethodPut, resourcePath(tenant, project, group, provider, typ, name)+"/identity", nil, nil, &out)
	return out, err
}

func (c *Client) EnableManagedIdentityWithUserAssigned(ctx context.Context, tenant, project, group, provider, typ, name string, refs []string) (ManagedIdentity, error) {
	var out ManagedIdentity
	body := map[string]any{"userAssignedIdentities": refs}
	_, _, err := c.do(ctx, http.MethodPut, resourcePath(tenant, project, group, provider, typ, name)+"/identity", body, nil, &out)
	return out, err
}

func (c *Client) GetManagedIdentity(ctx context.Context, tenant, project, group, provider, typ, name string) (ManagedIdentity, error) {
	var out ManagedIdentity
	_, _, err := c.do(ctx, http.MethodGet, resourcePath(tenant, project, group, provider, typ, name)+"/identity", nil, nil, &out)
	return out, err
}

func (c *Client) DeleteManagedIdentity(ctx context.Context, tenant, project, group, provider, typ, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, resourcePath(tenant, project, group, provider, typ, name)+"/identity", nil, nil, nil)
	return err
}

// User mirrors the directory local user view returned by the API.
type User struct {
	UID                    string   `json:"uid"`
	TenantUID              string   `json:"tenantUid"`
	Kind                   string   `json:"kind"`
	Subject                string   `json:"subject"`
	Name                   string   `json:"name"`
	Email                  string   `json:"email"`
	AuthSource             string   `json:"authSource"`
	Groups                 []string `json:"groups"`
	LocalGroups            []string `json:"localGroups"`
	Disabled               bool     `json:"disabled"`
	HasPassword            bool     `json:"hasPassword"`
	MFAEnabled             bool     `json:"mfaEnabled"`
	MFAPending             bool     `json:"mfaPending"`
	RecoveryCodesRemaining int      `json:"recoveryCodesRemaining"`
}

// UserUpdate is a partial user profile patch; nil fields are left unchanged.
type UserUpdate struct {
	Name     *string `json:"name,omitempty"`
	Email    *string `json:"email,omitempty"`
	Disabled *bool   `json:"disabled,omitempty"`
}

func (c *Client) ListUsers(ctx context.Context, tenant string) ([]User, error) {
	var out struct {
		Items []User `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/directory/users", nil, nil, &out)
	return out.Items, err
}

func (c *Client) GetUser(ctx context.Context, tenant, uid string) (User, error) {
	var out User
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/directory/users/"+url.PathEscape(uid), nil, nil, &out)
	return out, err
}

func (c *Client) CreateUser(ctx context.Context, tenant, name, email, password string, groups []string) (User, error) {
	var out User
	body := map[string]any{"name": name, "email": email, "password": password, "groups": groups}
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/directory/users", body, nil, &out)
	return out, err
}

func (c *Client) UpdateUser(ctx context.Context, tenant, uid string, patch UserUpdate) (User, error) {
	var out User
	_, _, err := c.do(ctx, http.MethodPatch, "/api/v1/tenants/"+url.PathEscape(tenant)+"/directory/users/"+url.PathEscape(uid), patch, nil, &out)
	return out, err
}

func (c *Client) SetUserPassword(ctx context.Context, tenant, uid, password string) error {
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/directory/users/"+url.PathEscape(uid)+"/password", map[string]string{"password": password}, nil, nil)
	return err
}

func (c *Client) DeleteUser(ctx context.Context, tenant, uid string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/directory/users/"+url.PathEscape(uid), nil, nil, nil)
	return err
}

// GroupMember mirrors a principal listed in a group membership.
type GroupMember struct {
	UID       string    `json:"uid"`
	Kind      string    `json:"kind"`
	TenantUID string    `json:"tenantUid"`
	Subject   string    `json:"subject,omitempty"`
	Email     string    `json:"email,omitempty"`
	Name      string    `json:"name,omitempty"`
	Groups    []string  `json:"groups,omitempty"`
	Disabled  bool      `json:"disabled,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (c *Client) AddGroupMember(ctx context.Context, tenant, groupUID, principalUID string) error {
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/groups/" + url.PathEscape(groupUID) + "/members"
	_, _, err := c.do(ctx, http.MethodPost, path, map[string]string{"principalUid": principalUID}, nil, nil)
	return err
}

func (c *Client) ListGroupMembers(ctx context.Context, tenant, groupUID string) ([]GroupMember, error) {
	var out struct {
		Items []GroupMember `json:"items"`
	}
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/groups/" + url.PathEscape(groupUID) + "/members"
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Items, err
}

func (c *Client) RemoveGroupMember(ctx context.Context, tenant, groupUID, principalUID string) error {
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/groups/" + url.PathEscape(groupUID) + "/members/" + url.PathEscape(principalUID)
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, nil, nil)
	return err
}

// ApplicationUpdate is a partial OIDC application patch. Pointer fields are
// only applied when non-nil; slices replace the full list when non-nil.
type ApplicationUpdate struct {
	Name               *string  `json:"name,omitempty"`
	Public             *bool    `json:"public,omitempty"`
	RedirectURIs       []string `json:"redirectUris,omitempty"`
	Scopes             []string `json:"scopes,omitempty"`
	Trusted            *bool    `json:"trusted,omitempty"`
	ClientCertificate  *string  `json:"clientCertificate,omitempty"`
	RequiredPermission *string  `json:"requiredPermission,omitempty"`
}

func (c *Client) UpdateApplication(ctx context.Context, tenant, clientID string, patch ApplicationUpdate) (ApplicationCreated, error) {
	var out ApplicationCreated
	_, _, err := c.do(ctx, http.MethodPatch, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID), patch, nil, &out)
	return out, err
}

func (c *Client) RotateApplicationSecret(ctx context.Context, tenant, clientID string) (string, error) {
	var out struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID)+"/secret", nil, nil, &out)
	return out.ClientSecret, err
}

// ResourceActionOperation runs a named action and returns the operation so the
// caller can inspect its terminal status (the action completes synchronously).
func (c *Client) ResourceActionOperation(ctx context.Context, tenant, project, group, provider, typ, name, action string, params map[string]any) (Operation, error) {
	var out Operation
	_, _, err := c.do(ctx, http.MethodPost, resourcePath(tenant, project, group, provider, typ, name)+"/actions/"+url.PathEscape(action), params, nil, &out)
	return out, err
}

// ResourceBackup mirrors the durable resource backup record.
type ResourceBackup struct {
	UID          string    `json:"uid"`
	TenantUID    string    `json:"tenantUid"`
	ProjectUID   string    `json:"projectUid"`
	ResourceUID  string    `json:"resourceUid"`
	OperationUID string    `json:"operationUid"`
	Path         string    `json:"path"`
	SizeBytes    int64     `json:"sizeBytes"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (c *Client) CreateResourceBackup(ctx context.Context, tenant, project, group, provider, typ, name string) (ResourceBackup, Operation, error) {
	var out struct {
		Backup    ResourceBackup `json:"backup"`
		Operation Operation      `json:"operation"`
	}
	_, _, err := c.do(ctx, http.MethodPost, resourcePath(tenant, project, group, provider, typ, name)+"/backups", nil, nil, &out)
	return out.Backup, out.Operation, err
}

func (c *Client) ListResourceBackups(ctx context.Context, tenant, project, group, provider, typ, name string) ([]ResourceBackup, error) {
	var out struct {
		Items []ResourceBackup `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, resourcePath(tenant, project, group, provider, typ, name)+"/backups", nil, nil, &out)
	return out.Items, err
}

func (c *Client) GetResourceBackup(ctx context.Context, tenant, project, group, provider, typ, name, backupUID string) (ResourceBackup, error) {
	var out ResourceBackup
	_, _, err := c.do(ctx, http.MethodGet, resourcePath(tenant, project, group, provider, typ, name)+"/backups/"+url.PathEscape(backupUID), nil, nil, &out)
	return out, err
}

func (c *Client) DeleteResourceBackup(ctx context.Context, tenant, project, group, provider, typ, name, backupUID string) error {
	_, _, err := c.do(ctx, http.MethodDelete, resourcePath(tenant, project, group, provider, typ, name)+"/backups/"+url.PathEscape(backupUID), nil, nil, nil)
	return err
}

// RevealSecret returns the plaintext of a named resource secret. The value is
// sensitive and must never be logged or exposed in a non-sensitive attribute.
func (c *Client) RevealSecret(ctx context.Context, tenant, project, group, provider, typ, name, secret string) (string, error) {
	var out struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	_, _, err := c.do(ctx, http.MethodPost, resourcePath(tenant, project, group, provider, typ, name)+"/secrets/"+url.PathEscape(secret)+"/reveal", nil, nil, &out)
	return out.Value, err
}

// VaultSet mirrors the native vault set object (entries are never returned
// except via RevealVaultSet).
type VaultSet struct {
	UID            string    `json:"uid"`
	TenantUID      string    `json:"tenantUid,omitempty"`
	Name           string    `json:"name"`
	EntryCount     int       `json:"entryCount"`
	KeyVersion     int       `json:"keyVersion"`
	KeyFingerprint string    `json:"keyFingerprint"`
	Version        int       `json:"version"`
	CreatedBy      string    `json:"createdBy,omitempty"`
	UpdatedBy      string    `json:"updatedBy,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// VaultSetWithEntries is the reveal result: the set plus its decrypted entries.
type VaultSetWithEntries struct {
	VaultSet
	Entries map[string]string `json:"entries"`
}

func vaultSetPath(tenant, uid string) string {
	return "/api/v1/tenants/" + url.PathEscape(tenant) + "/vault/sets/" + url.PathEscape(uid)
}

// ifMatch returns an optimistic concurrency header for a positive version.
func ifMatch(version int) map[string]string {
	if version <= 0 {
		return nil
	}
	return map[string]string{"If-Match": `"` + strconv.Itoa(version) + `"`}
}

func (c *Client) CreateVaultSet(ctx context.Context, tenant, name string, entries map[string]string) (VaultSet, error) {
	var out VaultSet
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/vault/sets", map[string]any{"name": name, "entries": entries}, nil, &out)
	return out, err
}

func (c *Client) GetVaultSet(ctx context.Context, tenant, uid string) (VaultSet, error) {
	var out VaultSet
	_, _, err := c.do(ctx, http.MethodGet, vaultSetPath(tenant, uid), nil, nil, &out)
	return out, err
}

func (c *Client) UpdateVaultSet(ctx context.Context, tenant, uid, name string, entries map[string]string, version int) (VaultSet, error) {
	var out VaultSet
	_, _, err := c.do(ctx, http.MethodPut, vaultSetPath(tenant, uid), map[string]any{"name": name, "entries": entries}, ifMatch(version), &out)
	return out, err
}

func (c *Client) RevealVaultSet(ctx context.Context, tenant, uid string) (VaultSetWithEntries, error) {
	var out VaultSetWithEntries
	_, _, err := c.do(ctx, http.MethodPost, vaultSetPath(tenant, uid)+"/reveal", nil, nil, &out)
	return out, err
}

func (c *Client) RotateVaultSet(ctx context.Context, tenant, uid string, version int) (VaultSet, error) {
	var out VaultSet
	_, _, err := c.do(ctx, http.MethodPost, vaultSetPath(tenant, uid)+"/rotate", nil, ifMatch(version), &out)
	return out, err
}

func (c *Client) DeleteVaultSet(ctx context.Context, tenant, uid string, version int) error {
	_, _, err := c.do(ctx, http.MethodDelete, vaultSetPath(tenant, uid), nil, ifMatch(version), nil)
	return err
}

// TransitKey mirrors the platform transit key object.
type TransitKey struct {
	UID                  string    `json:"uid"`
	Name                 string    `json:"name"`
	Type                 string    `json:"type"`
	Derived              bool      `json:"derived"`
	Convergent           bool      `json:"convergent"`
	LatestVersion        int       `json:"latestVersion"`
	MinEncryptionVersion int       `json:"minEncryptionVersion"`
	CreatedBy            string    `json:"createdBy,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

type TransitKeyVersion struct {
	Version        int       `json:"version"`
	KeyFingerprint string    `json:"keyFingerprint"`
	CreatedAt      time.Time `json:"createdAt"`
}

// TransitKeyDetail is the get response: the key plus its versions.
type TransitKeyDetail struct {
	TransitKey
	Versions []TransitKeyVersion `json:"versions"`
}

func transitKeyPath(tenant, name string) string {
	return "/api/v1/tenants/" + url.PathEscape(tenant) + "/transit/keys/" + url.PathEscape(name)
}

func (c *Client) CreateTransitKey(ctx context.Context, tenant, name, typ string, derived, convergent bool) (TransitKey, error) {
	var out TransitKey
	body := map[string]any{"name": name, "type": typ, "derived": derived, "convergent": convergent}
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/transit/keys", body, nil, &out)
	return out, err
}

func (c *Client) GetTransitKey(ctx context.Context, tenant, name string) (TransitKeyDetail, error) {
	var out TransitKeyDetail
	_, _, err := c.do(ctx, http.MethodGet, transitKeyPath(tenant, name), nil, nil, &out)
	return out, err
}

func (c *Client) RotateTransitKey(ctx context.Context, tenant, name string, minEncryptionVersion, version int) (TransitKey, error) {
	var out TransitKey
	body := map[string]any{"minEncryptionVersion": minEncryptionVersion}
	_, _, err := c.do(ctx, http.MethodPost, transitKeyPath(tenant, name)+"/rotate", body, ifMatch(version), &out)
	return out, err
}

func (c *Client) DeleteTransitKey(ctx context.Context, tenant, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, transitKeyPath(tenant, name), nil, nil, nil)
	return err
}

// Setting mirrors a versioned platform setting section.
type Setting struct {
	Section   string          `json:"section"`
	Version   int64           `json:"version"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy string          `json:"updatedBy,omitempty"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func settingPath(section string) string {
	return "/api/v1/settings/" + url.PathEscape(section)
}

func (c *Client) GetSetting(ctx context.Context, section string) (Setting, error) {
	var out Setting
	_, _, err := c.do(ctx, http.MethodGet, settingPath(section), nil, nil, &out)
	return out, err
}

func (c *Client) PutSetting(ctx context.Context, section string, value json.RawMessage, version int64) (Setting, error) {
	var out Setting
	headers := map[string]string{}
	// version 0 is a meaningful If-Match precondition for settings ("create
	// only"); omitting it would make the write unconditional.
	if version >= 0 {
		headers["If-Match"] = `"` + strconv.FormatInt(version, 10) + `"`
	}
	_, _, err := c.do(ctx, http.MethodPut, settingPath(section), value, headers, &out)
	return out, err
}

func (c *Client) ResetSetting(ctx context.Context, section string, version int64) (Setting, error) {
	var out Setting
	headers := map[string]string{}
	if version >= 0 {
		headers["If-Match"] = `"` + strconv.FormatInt(version, 10) + `"`
	}
	_, _, err := c.do(ctx, http.MethodDelete, settingPath(section), nil, headers, &out)
	return out, err
}

// GetResourceUID resolves a resource UID from its tenant coordinates.
func (c *Client) GetResourceUID(ctx context.Context, tenant, project, group, provider, typ, name string) (string, error) {
	res, err := c.GetResource(ctx, tenant, project, group, provider, typ, name)
	if err != nil {
		return "", err
	}
	return res.UID, nil
}

// GetResourceByUID fetches a resource by its UID via the tenant-wide resource
// lookup endpoint. Used by the minicloud_resource data source when a UID is
// supplied instead of coordinates.
func (c *Client) GetResourceByUID(ctx context.Context, tenant, uid string) (Resource, error) {
	var out Resource
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/resources/"+url.PathEscape(uid), nil, nil, &out)
	return out, err
}

// CatalogType is the public catalog descriptor returned by the platform
// catalog endpoint.
type CatalogType struct {
	Provider    string `json:"provider"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ListCatalog returns the platform catalog of resource types.
func (c *Client) ListCatalog(ctx context.Context) ([]CatalogType, error) {
	var out struct {
		Items []CatalogType `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/catalog", nil, nil, &out)
	return out.Items, err
}

// GetOperation fetches an operation by UID for status polling.
func (c *Client) GetOperation(ctx context.Context, uid string) (Operation, error) {
	var out Operation
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/operations/"+url.PathEscape(uid), nil, nil, &out)
	return out, err
}
