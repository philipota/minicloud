package domain

import (
	"encoding/json"
	"time"
)

type Tenant struct {
	UID       string    `json:"uid"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Subscription struct {
	UID       string    `json:"uid"`
	TenantUID string    `json:"tenantUid"`
	Name      string    `json:"name"`
	Plan      string    `json:"plan,omitempty"`
	State     string    `json:"state,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Project struct {
	UID             string    `json:"uid"`
	TenantUID       string    `json:"tenantUid"`
	SubscriptionUID string    `json:"subscriptionUid,omitempty"`
	Subscription    string    `json:"subscription,omitempty"`
	Name            string    `json:"name"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type ResourceGroup struct {
	UID        string    `json:"uid"`
	ProjectUID string    `json:"projectUid"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type Resource struct {
	UID             string            `json:"uid"`
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Provider        string            `json:"provider"`
	Type            string            `json:"type"`
	APIVersion      string            `json:"apiVersion"`
	Tenant          string            `json:"tenant"`
	TenantUID       string            `json:"tenantUid,omitempty"`
	Subscription    string            `json:"subscription,omitempty"`
	SubscriptionUID string            `json:"subscriptionUid,omitempty"`
	Project         string            `json:"project"`
	ProjectUID      string            `json:"projectUid,omitempty"`
	ResourceGroup   string            `json:"resourceGroup"`
	GroupUID        string            `json:"groupUid,omitempty"`
	Location        string            `json:"location"`
	Plan            string            `json:"plan"`
	Tags            map[string]string `json:"tags,omitempty"`
	Spec            json.RawMessage   `json:"spec"`
	Generation      int64             `json:"generation"`
	Status          ResourceStatus    `json:"status"`
	Outputs         map[string]any    `json:"outputs,omitempty"`
	SecretRefs      map[string]string `json:"secretRefs,omitempty"`
	ETag            string            `json:"etag"`
	CreatedAt       time.Time         `json:"createdAt"`
	UpdatedAt       time.Time         `json:"updatedAt"`
}

type ResourceStatus struct {
	ProvisioningState  string             `json:"provisioningState"`
	ObservedGeneration int64              `json:"observedGeneration"`
	Conditions         []Condition        `json:"conditions,omitempty"`
	Health             string             `json:"health,omitempty"`
	Usage              map[string]float64 `json:"usage,omitempty"`
}

type Condition struct {
	Type           string    `json:"type"`
	Status         string    `json:"status"`
	Reason         string    `json:"reason,omitempty"`
	Message        string    `json:"message,omitempty"`
	LastTransition time.Time `json:"lastTransition"`
}

const (
	ProvisioningPending   = "Pending"
	ProvisioningCreating  = "Creating"
	ProvisioningSucceeded = "Succeeded"
	ProvisioningUpdating  = "Updating"
	ProvisioningDeleting  = "Deleting"
	ProvisioningFailed    = "Failed"
	ProvisioningCanceled  = "Canceled"
)

type Operation struct {
	UID              string     `json:"uid"`
	TargetUID        string     `json:"targetUid,omitempty"`
	TargetKind       string     `json:"targetKind,omitempty"`
	TargetID         string     `json:"targetId,omitempty"`
	ProjectUID       string     `json:"projectUid,omitempty"`
	Kind             string     `json:"kind"`
	Status           string     `json:"status"`
	TargetGeneration int64      `json:"targetGeneration,omitempty"`
	Progress         int        `json:"progress"`
	Error            string     `json:"error,omitempty"`
	Actor            string     `json:"actor,omitempty"`
	RequestID        string     `json:"requestId,omitempty"`
	IdempotencyKey   string     `json:"idempotencyKey,omitempty"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	LeaseOwner       string     `json:"-"`
	LeaseExpiresAt   *time.Time `json:"-"`
}

const (
	OpPending   = "Pending"
	OpRunning   = "Running"
	OpSucceeded = "Succeeded"
	OpFailed    = "Failed"
	OpCanceled  = "Canceled"
)

type ResourceLock struct {
	UID       string    `json:"uid"`
	ScopeType string    `json:"scopeType"`
	ScopeUID  string    `json:"scopeUid"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"` // CanNotDelete | ReadOnly
	CreatedBy string    `json:"createdBy,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type RoleDefinition struct {
	TenantUID   string   `json:"tenantUid,omitempty"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	BuiltIn     bool     `json:"builtIn"`
	Legacy      bool     `json:"legacy,omitempty"`
}

type RoleAssignment struct {
	UID          string `json:"uid"`
	PrincipalUID string `json:"principalUid"`
	Role         string `json:"role"`
	ScopeType    string `json:"scopeType"`
	ScopeUID     string `json:"scopeUid"`
	TenantUID    string `json:"tenantUid,omitempty"`
}

type Principal struct {
	UID                 string    `json:"uid"`
	Kind                string    `json:"kind"` // user | group | service_principal
	TenantUID           string    `json:"tenantUid"`
	Subject             string    `json:"subject,omitempty"`
	ExternalIssuer      string    `json:"-"`
	ExternalSubject     string    `json:"-"`
	ExternalIdentityKey string    `json:"-"`
	Email               string    `json:"email,omitempty"`
	Name                string    `json:"name,omitempty"`
	Groups              []string  `json:"groups,omitempty"`
	SecretHash          string    `json:"-"`
	SecurityStamp       string    `json:"-"`
	Disabled            bool      `json:"disabled,omitempty"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type ManagedIdentity struct {
	PrincipalUID           string    `json:"principalId"`
	TenantUID              string    `json:"tenantId"`
	ResourceUID            string    `json:"resourceUid,omitempty"`
	ClientID               string    `json:"clientId"`
	Name                   string    `json:"name,omitempty"`
	Type                   string    `json:"type"`
	CertificateFingerprint string    `json:"-"`
	CreatedAt              time.Time `json:"createdAt"`
}

type FederatedIdentityCredential struct {
	IdentityPrincipalUID string    `json:"identityPrincipalUid"`
	Name                 string    `json:"name"`
	Issuer               string    `json:"issuer"`
	Subject              string    `json:"subject"`
	Audiences            []string  `json:"audiences"`
	CreatedAt            time.Time `json:"createdAt"`
}

type Token struct {
	UID          string     `json:"uid"`
	PrincipalUID string     `json:"principalUid"`
	TokenHash    string     `json:"-"`
	Name         string     `json:"name,omitempty"`
	ClientID     string     `json:"clientId,omitempty"`
	Scopes       []string   `json:"scopes,omitempty"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	RevokedAt    *time.Time `json:"revokedAt,omitempty"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
}

type OAuthClient struct {
	TenantUID          string    `json:"tenantUid"`
	ClientID           string    `json:"clientId"`
	Name               string    `json:"name"`
	Public             bool      `json:"public"`
	ServicePrincipalID string    `json:"servicePrincipalId,omitempty"`
	SecretHash         string    `json:"-"`
	ClientCertificate  string    `json:"clientCertificate,omitempty"`
	RedirectURIs       []string  `json:"redirectUris"`
	Scopes             []string  `json:"scopes"`
	Trusted            bool      `json:"trusted"`
	RequiredPermission string    `json:"requiredPermission"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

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
	Name         string     `json:"-"`
	Email        string     `json:"-"`
	Groups       []string   `json:"-"`
	Roles        []string   `json:"-"`
}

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
	PasswordHash      string    `json:"-"`
}

var DefaultSharedServiceIDs = []string{"chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "broker"}

type AppRole struct {
	Role        string `json:"role"`
	Description string `json:"description"`
}

type AppRoleMapping struct {
	Group string `json:"group"`
	Role  string `json:"role"`
}

type OAuthRefreshToken struct {
	TokenHash    string     `json:"-"`
	TenantUID    string     `json:"tenantUid"`
	PrincipalUID string     `json:"principalUid"`
	ClientID     string     `json:"clientId"`
	Scopes       []string   `json:"scopes"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	RevokedAt    *time.Time `json:"revokedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
}

type AuditEvent struct {
	UID        string         `json:"uid"`
	TenantUID  string         `json:"tenantUid,omitempty"`
	ProjectUID string         `json:"projectUid,omitempty"`
	ActorUID   string         `json:"actorUid,omitempty"`
	Action     string         `json:"action"`
	TargetUID  string         `json:"targetUid,omitempty"`
	TargetKind string         `json:"targetKind,omitempty"`
	Result     string         `json:"result"`
	RequestID  string         `json:"requestId,omitempty"`
	SourceIP   string         `json:"sourceIp,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
	CreatedAt  time.Time      `json:"createdAt"`
}

type Setting struct {
	Section   string          `json:"section"`
	Version   int64           `json:"version"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy string          `json:"updatedBy,omitempty"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

type Secret struct {
	UID        string    `json:"uid"`
	TenantUID  string    `json:"tenantUid"`
	ScopeUID   string    `json:"scopeUid"`
	Ref        string    `json:"ref"`
	Version    int       `json:"version"`
	KeyID      string    `json:"-"`
	Ciphertext []byte    `json:"-"`
	Nonce      []byte    `json:"-"`
	CreatedAt  time.Time `json:"createdAt"`
}

type JobDefinition struct {
	JobName         string     `json:"jobName"`
	TenantUID       string     `json:"tenantUid,omitempty"`
	ScopeKey        string     `json:"scopeKey"`
	Status          string     `json:"status"`
	LastError       string     `json:"lastError,omitempty"`
	Cursor          string     `json:"cursor"`
	IntervalSeconds int        `json:"intervalSeconds"`
	BatchSize       int        `json:"batchSize"`
	FailureCount    int        `json:"failureCount"`
	Enabled         bool       `json:"enabled"`
	NextRunAt       time.Time  `json:"nextRunAt"`
	LastRunAt       *time.Time `json:"lastRunAt,omitempty"`
	LastSucceededAt *time.Time `json:"lastSucceededAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

type JobDefinitionUpdate struct {
	NextRunAt       time.Time
	Cursor          string
	LastStatus      string
	LastError       string
	FailureCount    int
	Enabled         *bool
	LastRunAt       *time.Time
	LastSucceededAt *time.Time
}

type JobRun struct {
	UID          string     `json:"uid"`
	JobName      string     `json:"jobName"`
	TenantUID    string     `json:"tenantUid,omitempty"`
	ScopeKey     string     `json:"scopeKey"`
	Trigger      string     `json:"trigger"`
	Status       string     `json:"status"`
	CursorBefore string     `json:"cursorBefore,omitempty"`
	CursorAfter  string     `json:"cursorAfter,omitempty"`
	Error        string     `json:"error,omitempty"`
	Processed    int        `json:"processed"`
	Succeeded    int        `json:"succeeded"`
	Failed       int        `json:"failed"`
	Skipped      int        `json:"skipped"`
	Attempt      int        `json:"attempt"`
	StartedAt    *time.Time `json:"startedAt,omitempty"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

type PrincipalMFA struct {
	PrincipalUID           string    `json:"principalUid"`
	TotpRef                string    `json:"-"`
	Confirmed              bool      `json:"confirmed"`
	RecoveryHashes         []string  `json:"-"`
	RecoveryCodesRemaining int       `json:"recoveryCodesRemaining"`
	LastUsedStep           int64     `json:"-"`
	Revision               int64     `json:"-"`
	ExpiresAt              time.Time `json:"-"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

// PasskeyCredential is a WebAuthn credential enrolled by a principal.
type PasskeyCredential struct {
	CredentialID   string    `json:"id"`
	PrincipalUID   string    `json:"principalUid"`
	Name           string    `json:"name"`
	CredentialJSON string    `json:"-"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
