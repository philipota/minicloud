package domain

import "time"

const (
	CredentialLeaseStatusActive  = "active"
	CredentialLeaseStatusRevoked = "revoked"
)

// CredentialLease is a short-lived credential issued for a database resource.
// It carries only the reference to the encrypted secret; the plaintext value
// is returned once when the lease is issued and is never persisted here.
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
