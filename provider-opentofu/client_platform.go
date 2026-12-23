package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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

// SharedMeetingCreateOptions carries the supported create-meeting fields.
type SharedMeetingCreateOptions struct {
	Title            string
	Lobby            bool
	Password         string
	ExpiresInMinutes int
	MaxParticipants  int
}

// CreateSharedMeeting creates a meeting for the authenticated active user. An
// empty password disables password protection; expiresInMinutes defaults to
// the server value when zero.
func (c *Client) CreateSharedMeeting(ctx context.Context, tenant, title string, lobby bool, password string, expiresInMinutes int) (SharedMeeting, error) {
	return c.CreateSharedMeetingWithOptions(ctx, tenant, SharedMeetingCreateOptions{
		Title: title, Lobby: lobby, Password: password, ExpiresInMinutes: expiresInMinutes,
	})
}

// CreateSharedMeetingWithOptions creates a meeting with the full request
// options supported by the MiniCloud Meet API.
func (c *Client) CreateSharedMeetingWithOptions(ctx context.Context, tenant string, opts SharedMeetingCreateOptions) (SharedMeeting, error) {
	var out SharedMeeting
	body := map[string]any{
		"title":            opts.Title,
		"lobby":            opts.Lobby,
		"expiresInMinutes": opts.ExpiresInMinutes,
	}
	if opts.Password != "" {
		body["password"] = opts.Password
	}
	if opts.MaxParticipants > 0 {
		body["maxParticipants"] = opts.MaxParticipants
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

// GetSharedMeeting reads one meeting detail by UID.
func (c *Client) GetSharedMeeting(ctx context.Context, tenant, uid string) (SharedMeeting, error) {
	var out SharedMeeting
	path := sharedMeetMeetingsPath(tenant) + "/" + url.PathEscape(uid)
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}

// DeleteSharedMeeting revokes one meeting by UID.
func (c *Client) DeleteSharedMeeting(ctx context.Context, tenant, uid string) error {
	path := sharedMeetMeetingsPath(tenant) + "/" + url.PathEscape(uid)
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, nil, nil)
	return err
}

// SharedServiceConfig is the persisted configuration view of one shared
// service. Config contains the non-secret service settings accepted by the
// server; Version is used for optimistic concurrency.
type SharedServiceConfig struct {
	Service           string         `json:"service"`
	Version           int64          `json:"version"`
	Enabled           bool           `json:"enabled"`
	AutoProvision     bool           `json:"autoProvision"`
	Lobby             *bool          `json:"lobby,omitempty"`
	MaxParticipants   int            `json:"maxParticipants,omitempty"`
	DefaultQuota      int            `json:"defaultQuota,omitempty"`
	Endpoint          string         `json:"endpoint,omitempty"`
	Config            map[string]any `json:"config,omitempty"`
	AdapterConfigured bool           `json:"adapterConfigured"`
	RuntimeConfigured bool           `json:"runtimeConfigured"`
}

func sharedServiceConfigPath(tenant, service string) string {
	base := "/api/v1/tenants/" + url.PathEscape(tenant) + "/shared-services"
	if strings.TrimSpace(service) == "" {
		return base + "/config"
	}
	return base + "/" + url.PathEscape(service) + "/config"
}

// GetSharedServiceConfig reads one shared service configuration.
func (c *Client) GetSharedServiceConfig(ctx context.Context, tenant, service string) (SharedServiceConfig, error) {
	var out SharedServiceConfig
	_, _, err := c.do(ctx, http.MethodGet, sharedServiceConfigPath(tenant, service), nil, nil, &out)
	if err == nil && out.Config != nil {
		applySharedConfigFields(&out)
	}
	return out, err
}

// PutSharedServiceConfig merges non-secret configuration fields for one shared
// service. version is sent as If-Match when positive.
func (c *Client) PutSharedServiceConfig(ctx context.Context, tenant, service string, config map[string]any, version int64) (SharedServiceConfig, error) {
	var out SharedServiceConfig
	headers := map[string]string{}
	if version > 0 {
		headers["If-Match"] = `"` + strconv.FormatInt(version, 10) + `"`
	}
	_, _, err := c.do(ctx, http.MethodPut, sharedServiceConfigPath(tenant, service), config, headers, &out)
	if err == nil && out.Config != nil {
		applySharedConfigFields(&out)
	}
	return out, err
}

func applySharedConfigFields(out *SharedServiceConfig) {
	if boolValue, ok := out.Config["enabled"].(bool); ok {
		out.Enabled = boolValue
	}
	if boolValue, ok := out.Config["autoProvision"].(bool); ok {
		out.AutoProvision = boolValue
	}
	if boolValue, ok := out.Config["lobby"].(bool); ok {
		out.Lobby = &boolValue
	}
	if number, ok := out.Config["maxParticipants"].(float64); ok {
		out.MaxParticipants = int(number)
	}
	if number, ok := out.Config["defaultQuota"].(float64); ok {
		out.DefaultQuota = int(number)
	}
	if endpoint, ok := out.Config["endpoint"].(string); ok {
		out.Endpoint = endpoint
	}
}

// ResyncSharedService triggers account reconciliation for one service.
func (c *Client) ResyncSharedService(ctx context.Context, tenant, service string) (map[string]any, error) {
	var out map[string]any
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/shared-services/" + url.PathEscape(service) + "/accounts/resync"
	_, _, err := c.do(ctx, http.MethodPost, path, map[string]any{}, nil, &out)
	return out, err
}

// ResyncAllSharedServices triggers account reconciliation for every shared
// service.
func (c *Client) ResyncAllSharedServices(ctx context.Context, tenant string) (map[string]any, error) {
	var out map[string]any
	path := "/api/v1/tenants/" + url.PathEscape(tenant) + "/shared-services/resync"
	_, _, err := c.do(ctx, http.MethodPost, path, map[string]any{}, nil, &out)
	return out, err
}
