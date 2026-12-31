package credentials

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const (
	// PasswordBytes is the amount of entropy generated for each credential.
	PasswordBytes = 32
	// MaxTTL bounds how long a short-lived database credential may live.
	MaxTTL = 24 * time.Hour
	// DefaultLeaseTTL is the TTL used by providers for credentialMode:"lease"
	// application credentials when no shorter TTL is requested. It stays
	// within the MaxTTL bound so a lease is always short-lived relative to a
	// static, never-expiring password.
	DefaultLeaseTTL = 24 * time.Hour
)

var (
	ErrInvalidTTL     = errors.New("credentials: invalid ttl")
	ErrInvalidRequest = errors.New("credentials: invalid issue request")
)

// SecretStore is the encrypted secret persistence seam used by the broker.
// It is satisfied by secrets.Service.
type SecretStore interface {
	Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
	Delete(ctx context.Context, tenantUID, ref string) error
}

// IssuedCredential is returned only by Issue. Password is the plaintext value
// and must never be logged or persisted outside the encrypted secret store.
type IssuedCredential struct {
	Lease    domain.CredentialLease `json:"lease"`
	Password string                 `json:"password"`
}

// Broker issues, revokes and expires short-lived database credentials.
type Broker struct {
	store   *store.Store
	secrets SecretStore
	now     func() time.Time
}

func NewBroker(st *store.Store, secrets SecretStore) *Broker {
	return &Broker{
		store:   st,
		secrets: secrets,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (b *Broker) clock() time.Time {
	if b != nil && b.now != nil {
		return b.now().UTC()
	}
	return time.Now().UTC()
}

func credentialSecretRef(leaseUID string) string {
	return "secret://credentials/" + leaseUID
}

func generatePassword() (string, error) {
	buf := make([]byte, PasswordBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("credentials: generate password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// Issue generates a random credential, stores it encrypted and creates an
// active lease referencing it. The plaintext password is returned only here.
func (b *Broker) Issue(ctx context.Context, tenantUID, resourceUID, username string, ttl time.Duration) (IssuedCredential, error) {
	if b == nil || b.store == nil || b.secrets == nil {
		return IssuedCredential{}, errors.New("credentials: broker not configured")
	}
	tenantUID = strings.TrimSpace(tenantUID)
	resourceUID = strings.TrimSpace(resourceUID)
	username = strings.TrimSpace(username)
	if tenantUID == "" || resourceUID == "" || username == "" {
		return IssuedCredential{}, ErrInvalidRequest
	}
	if ttl <= 0 || ttl > MaxTTL {
		return IssuedCredential{}, ErrInvalidTTL
	}
	leaseUID, err := domain.NewUID()
	if err != nil {
		return IssuedCredential{}, err
	}
	password, err := generatePassword()
	if err != nil {
		return IssuedCredential{}, err
	}
	now := b.clock()
	secretRef := credentialSecretRef(leaseUID)
	if _, err := b.secrets.Put(ctx, tenantUID, resourceUID, secretRef, []byte(password)); err != nil {
		return IssuedCredential{}, err
	}
	lease := domain.CredentialLease{
		UID:         leaseUID,
		TenantUID:   tenantUID,
		ResourceUID: resourceUID,
		Username:    username,
		ExpiresAt:   now.Add(ttl),
		SecretRef:   secretRef,
		Status:      domain.CredentialLeaseStatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := b.store.CreateCredentialLease(ctx, lease); err != nil {
		// Best effort rollback so a failed lease does not leave an orphan secret.
		_ = b.secrets.Delete(ctx, tenantUID, secretRef)
		return IssuedCredential{}, err
	}
	return IssuedCredential{Lease: lease, Password: password}, nil
}

// ActiveLease returns the active, non-expired lease for a resource and
// username, or (domain.CredentialLease{}, false, nil) when none is active.
// Providers use it to reuse an in-flight short-lived credential across
// reconciles instead of issuing a new password each time.
func (b *Broker) ActiveLease(ctx context.Context, resourceUID, username string) (domain.CredentialLease, bool, error) {
	if b == nil || b.store == nil {
		return domain.CredentialLease{}, false, errors.New("credentials: broker not configured")
	}
	leases, err := b.store.ListCredentialLeases(ctx, resourceUID)
	if err != nil {
		return domain.CredentialLease{}, false, err
	}
	now := b.clock()
	for _, lease := range leases {
		if lease.Username == username && lease.Status == domain.CredentialLeaseStatusActive && lease.ExpiresAt.After(now) {
			return lease, true, nil
		}
	}
	return domain.CredentialLease{}, false, nil
}

// Revoke marks a lease as revoked and deletes its encrypted secret. It is
// idempotent: revoking an already revoked lease succeeds and retries deletion.
func (b *Broker) Revoke(ctx context.Context, leaseUID string) error {
	if b == nil || b.store == nil || b.secrets == nil {
		return errors.New("credentials: broker not configured")
	}
	lease, err := b.store.GetCredentialLease(ctx, leaseUID)
	if err != nil {
		return err
	}
	if err := b.store.RevokeCredentialLease(ctx, leaseUID); err != nil {
		return err
	}
	return b.secrets.Delete(ctx, lease.TenantUID, lease.SecretRef)
}

// CleanupExpired revokes expired active leases and deletes their encrypted
// secrets. It returns the number of leases cleaned up and is idempotent.
func (b *Broker) CleanupExpired(ctx context.Context, now time.Time) (int, error) {
	return b.cleanupExpiredForTenant(ctx, "", now)
}

func (b *Broker) CleanupExpiredForTenant(ctx context.Context, tenantUID string, now time.Time) (int, error) {
	return b.cleanupExpiredForTenant(ctx, tenantUID, now)
}

func (b *Broker) cleanupExpiredForTenant(ctx context.Context, tenantUID string, now time.Time) (int, error) {
	if b == nil || b.store == nil || b.secrets == nil {
		return 0, errors.New("credentials: broker not configured")
	}
	if now.IsZero() {
		now = b.clock()
	}
	expired, err := b.store.ListExpiredCredentialLeases(ctx, now)
	if err != nil {
		return 0, err
	}
	cleaned := 0
	for _, lease := range expired {
		if tenantUID != "" && lease.TenantUID != tenantUID {
			continue
		}
		// Delete the secret before revoking so a failed secret deletion can be
		// retried on the next sweep while the lease is still active.
		if err := b.secrets.Delete(ctx, lease.TenantUID, lease.SecretRef); err != nil {
			return cleaned, err
		}
		if err := b.store.RevokeCredentialLease(ctx, lease.UID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return cleaned, err
		}
		cleaned++
	}
	return cleaned, nil
}
