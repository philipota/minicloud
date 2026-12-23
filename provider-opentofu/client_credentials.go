package main

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// CredentialLease mirrors a short-lived database credential lease. The
// plaintext password is never part of this object.
type CredentialLease struct {
	UID         string    `json:"uid"`
	TenantUID   string    `json:"tenantUid"`
	ResourceUID string    `json:"resourceUid"`
	Username    string    `json:"username"`
	ExpiresAt   time.Time `json:"expiresAt"`
	SecretRef   string    `json:"secretRef"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// DatabaseCredentialIssued is returned only by the issue call. Password is
// sensitive and must never be logged or included in diagnostics.
type DatabaseCredentialIssued struct {
	Lease    CredentialLease `json:"lease"`
	Password string          `json:"password"`
}

func databaseCredentialPath(tenant, project, group, provider, typ, name string) string {
	return resourcePath(tenant, project, group, provider, typ, name) + "/credentials"
}

// IssueDatabaseCredential issues a short-lived credential for a database
// resource. The plaintext password is returned only in this response.
func (c *Client) IssueDatabaseCredential(ctx context.Context, tenant, project, group, provider, typ, name, user string, ttlSeconds int) (DatabaseCredentialIssued, error) {
	var out DatabaseCredentialIssued
	body := map[string]any{"user": user}
	if ttlSeconds > 0 {
		body["ttlSeconds"] = ttlSeconds
	}
	_, _, err := c.do(ctx, http.MethodPost, databaseCredentialPath(tenant, project, group, provider, typ, name)+":issue", body, nil, &out)
	return out, err
}

// ListDatabaseCredentials lists the leases for a database resource without
// any password material.
func (c *Client) ListDatabaseCredentials(ctx context.Context, tenant, project, group, provider, typ, name string) ([]CredentialLease, error) {
	var out struct {
		Items []CredentialLease `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, databaseCredentialPath(tenant, project, group, provider, typ, name), nil, nil, &out)
	return out.Items, err
}

// RevokeDatabaseCredential revokes a lease and removes its encrypted secret.
func (c *Client) RevokeDatabaseCredential(ctx context.Context, tenant, project, group, provider, typ, name, leaseUID string) error {
	path := databaseCredentialPath(tenant, project, group, provider, typ, name) + "/" + url.PathEscape(leaseUID)
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, nil, nil)
	return err
}

// SharedServiceAccessItem mirrors the effective permissions for one shared
// service (chat, meet, drive or vpn).
type SharedServiceAccessItem struct {
	ServiceID    string `json:"serviceId"`
	CanUse       bool   `json:"canUse,omitempty"`
	CanCreate    bool   `json:"canCreate,omitempty"`
	CanConnect   bool   `json:"canConnect,omitempty"`
	CanManageOwn bool   `json:"canManageOwn,omitempty"`
}

// SharedServiceAccess mirrors GET /api/v1/tenants/{tenant}/shared-services/access.
type SharedServiceAccess struct {
	PrincipalUID string                    `json:"principalUid"`
	Items        []SharedServiceAccessItem `json:"items"`
}

// ListSharedServiceAccess returns the caller's effective shared-service
// permissions.
func (c *Client) ListSharedServiceAccess(ctx context.Context, tenant string) (SharedServiceAccess, error) {
	var out SharedServiceAccess
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/shared-services/access"
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}
