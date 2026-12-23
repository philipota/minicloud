package main

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// SharedServiceAccount mirrors the tenant-scoped registry entry for an
// automatic shared-service account. It never carries secret material.
type SharedServiceAccount struct {
	UID          string     `json:"uid"`
	TenantUID    string     `json:"tenantUid"`
	PrincipalUID string     `json:"principalUid"`
	ServiceID    string     `json:"serviceId"`
	ExternalID   string     `json:"externalId"`
	Status       string     `json:"status"`
	LastError    string     `json:"lastError,omitempty"`
	LastSyncedAt *time.Time `json:"lastSyncedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// ListSharedServiceAccounts lists the automatic accounts for one shared
// service (chat, meet, drive or vpn).
func (c *Client) ListSharedServiceAccounts(ctx context.Context, tenant, service string) ([]SharedServiceAccount, error) {
	var out struct {
		Service string                 `json:"service"`
		Items   []SharedServiceAccount `json:"items"`
	}
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/shared-services/" + url.PathEscape(service) + "/accounts"
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Items, err
}

// SharedMeeting mirrors a MiniCloud Meet meeting. Password hashes and plaintext
// passwords are never returned by the API.
type SharedMeeting struct {
	UID               string    `json:"uid"`
	TenantUID         string    `json:"tenantUid"`
	OwnerPrincipalUID string    `json:"ownerPrincipalUid"`
	Room              string    `json:"room"`
	Title             string    `json:"title"`
	Lobby             bool      `json:"lobby"`
	HasPassword       bool      `json:"hasPassword"`
	JoinURL           string    `json:"joinUrl,omitempty"`
	ExpiresAt         time.Time `json:"expiresAt"`
	CreatedAt         time.Time `json:"createdAt"`
}

func sharedMeetMeetingsPath(tenant string) string {
	return "/api/v1/tenants/" + url.PathEscape(tenant) + "/shared-services/meet/meetings"
}

// ListSharedMeetings lists the meetings visible in the tenant.
func (c *Client) ListSharedMeetings(ctx context.Context, tenant string) ([]SharedMeeting, error) {
	var out struct {
		Items []SharedMeeting `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, sharedMeetMeetingsPath(tenant), nil, nil, &out)
	return out.Items, err
}

// CreateSharedMeeting creates a meeting for the authenticated active user. An
// empty password disables password protection; expiresInMinutes defaults to
// the server value when zero.
func (c *Client) CreateSharedMeeting(ctx context.Context, tenant, title string, lobby bool, password string, expiresInMinutes int) (SharedMeeting, error) {
	var out SharedMeeting
	body := map[string]any{
		"title":            title,
		"lobby":            lobby,
		"expiresInMinutes": expiresInMinutes,
	}
	if password != "" {
		body["password"] = password
	}
	_, _, err := c.do(ctx, http.MethodPost, sharedMeetMeetingsPath(tenant), body, nil, &out)
	return out, err
}

// CAInfo mirrors non-secret certificate authority metadata.
type CAInfo struct {
	Subject   string    `json:"subject"`
	Issuer    string    `json:"issuer"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
}

// LeafInfo mirrors non-secret metadata for a stored leaf certificate.
type LeafInfo struct {
	Name      string    `json:"name"`
	Subject   string    `json:"subject"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
	DNSNames  []string  `json:"dnsNames,omitempty"`
}

// PKIStatus is the safe internal PKI dashboard view.
type PKIStatus struct {
	Root         CAInfo     `json:"root"`
	Intermediate CAInfo     `json:"intermediate"`
	Leaves       []LeafInfo `json:"leaves"`
	TrustBundle  string     `json:"trustBundle"`
}

// GetPKIStatus returns certificate metadata without private key material.
func (c *Client) GetPKIStatus(ctx context.Context) (PKIStatus, error) {
	var out PKIStatus
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/pki/status", nil, nil, &out)
	return out, err
}

// HealthComponent is one component entry of the platform health report.
type HealthComponent struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	LatencyMS int64  `json:"latencyMs"`
	Message   string `json:"message,omitempty"`
}

// HealthReport is the aggregated platform health snapshot.
type HealthReport struct {
	Status     string            `json:"status"`
	Components []HealthComponent `json:"components"`
	Timestamp  time.Time         `json:"timestamp"`
}

// GetHealth returns the aggregated non-secret platform health report.
func (c *Client) GetHealth(ctx context.Context) (HealthReport, error) {
	var out HealthReport
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/health", nil, nil, &out)
	return out, err
}
