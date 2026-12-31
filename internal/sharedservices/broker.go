package sharedservices

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"sync"
)

// ErrBrokerResourceUnavailable reports that the tenant has no usable
// messaging/broker resource. Lifecycle synchronization treats it as a no-op
// (no console account is created without a broker resource), while the HTTP
// access endpoints turn it into a clear unavailable state.
var ErrBrokerResourceUnavailable = errors.New("ressource messaging/broker indisponible")

// ErrBrokerConsoleUnavailable is the sanitized error returned when a console
// account mutation fails. Backend diagnostics (which may contain credentials)
// are deliberately dropped at the adapter boundary.
var ErrBrokerConsoleUnavailable = errors.New("broker: opération du compte console indisponible")

type brokerAccountLock struct {
	mu   sync.Mutex
	refs int
}

var (
	brokerAccountLocksMu sync.Mutex
	brokerAccountLocks   = map[string]*brokerAccountLock{}
)

// LockBrokerAccount serializes console-account credential operations for one
// tenant principal. The same per-principal lock is used by the adapter
// lifecycle, HTTP reveal/rotation handlers and the background controller, so
// password resolution, provider mutation and encrypted-secret persistence
// cannot interleave for the same account.
func LockBrokerAccount(tenantUID, principalUID string) func() {
	key := strings.TrimSpace(tenantUID) + "\x00" + strings.TrimSpace(principalUID)
	brokerAccountLocksMu.Lock()
	entry := brokerAccountLocks[key]
	if entry == nil {
		entry = &brokerAccountLock{}
		brokerAccountLocks[key] = entry
	}
	entry.refs++
	brokerAccountLocksMu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		brokerAccountLocksMu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(brokerAccountLocks, key)
		}
		brokerAccountLocksMu.Unlock()
	}
}

// BrokerAccountBackend is the console-account seam implemented by the
// messaging/broker provider. Implementations must send the password only
// through the admin command's environment/stdin (never argv) and must never
// include it in returned errors.
//
// EnsureAccount is idempotent: it upserts the console login with the supplied
// password. DisableAccount blocks the login immediately; DeleteAccount removes
// the console account (404-equivalent results are treated as success).
// ResetPassword replaces the account's password with the supplied value and is
// also used by the rotation endpoint.
type BrokerAccountBackend interface {
	EnsureAccount(ctx context.Context, tenantUID, principalUID, username, password string) error
	DisableAccount(ctx context.Context, tenantUID, principalUID string) error
	DeleteAccount(ctx context.Context, tenantUID, principalUID string) error
	ResetPassword(ctx context.Context, tenantUID, principalUID, password string) error
}

// BrokerPasswordSource resolves the console password for a tenant principal,
// generating and persisting it (encrypted) on first use. The returned password
// must never be logged, returned in an error or included in an audit record by
// the caller.
type BrokerPasswordSource interface {
	Resolve(ctx context.Context, tenantUID, principalUID string) (string, error)
}

// BrokerConfig configures the MiniCloud Message Broker (ActiveMQ Artemis)
// console-account adapter.
type BrokerConfig struct {
	// Backend provisions Artemis web-console accounts. It must not be nil.
	Backend BrokerAccountBackend
	// Password resolves the per-principal console password. It must not be nil.
	Password BrokerPasswordSource
}

// BrokerAdapter implements the shared-services lifecycle for the Message
// Broker console. It provisions one Artemis web-console login per active user
// (deterministic username), disables/deletes it on user lifecycle transitions
// and synchronises on Update. Credentials never appear in logs or errors.
type BrokerAdapter struct {
	backend   BrokerAccountBackend
	passwords BrokerPasswordSource
}

func NewBrokerAdapter(cfg BrokerConfig) (*BrokerAdapter, error) {
	if cfg.Backend == nil {
		return nil, errors.New("broker: backend de comptes console requis")
	}
	if cfg.Password == nil {
		return nil, errors.New("broker: source de mot de passe console requise")
	}
	return &BrokerAdapter{backend: cfg.Backend, passwords: cfg.Password}, nil
}

const sharedBrokerStatePath = "secret://shared-services/"

// IsBrokerStateService reports whether serviceID keeps per-principal encrypted
// broker console password material that must be removed on disable/delete.
func IsBrokerStateService(serviceID string) bool {
	return strings.TrimSpace(serviceID) == ServiceBroker
}

// BrokerAccountPasswordRef returns the stable encrypted-secret reference used
// for a principal's Message Broker console password.
func BrokerAccountPasswordRef(tenantUID, principalUID string) string {
	return sharedBrokerStatePath + "broker/accounts/" + url.PathEscape(strings.TrimSpace(tenantUID)) + "/" + url.PathEscape(strings.TrimSpace(principalUID)) + "/password"
}

// DeleteBrokerAccountPassword idempotently removes the encrypted broker console
// password for one principal. Missing records are ignored by the deleter.
func DeleteBrokerAccountPassword(ctx context.Context, deleter SecretDeleter, tenantUID, principalUID string) error {
	tenantUID = strings.TrimSpace(tenantUID)
	principalUID = strings.TrimSpace(principalUID)
	if tenantUID == "" || principalUID == "" {
		return nil
	}
	if deleter == nil {
		return errors.New("sharedservices: nettoyage du mot de passe broker indisponible")
	}
	unlock := LockBrokerAccount(tenantUID, principalUID)
	defer unlock()
	return deleter.Delete(ctx, tenantUID, BrokerAccountPasswordRef(tenantUID, principalUID))
}

// BrokerConsoleUsername returns the deterministic, tenant-isolated Artemis
// console username for a principal. It is shared by the adapter and the
// backend so EnsureAccount and ResetPassword always target the same login.
func BrokerConsoleUsername(tenantUID, principalUID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(tenantUID) + "\x00" + strings.TrimSpace(principalUID)))
	return "mc-" + hex.EncodeToString(sum[:8])
}

func (a *BrokerAdapter) ServiceID() string { return ServiceBroker }

func (a *BrokerAdapter) username(account Account) string {
	return BrokerConsoleUsername(account.TenantUID, account.PrincipalUID)
}

// Ensure idempotently provisions the console account for an active user. The
// password is resolved from the injected source (never logged).
func (a *BrokerAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceBroker, account); err != nil {
		return err
	}
	unlock := LockBrokerAccount(account.TenantUID, account.PrincipalUID)
	defer unlock()
	if accountIsDisabled(account) {
		return brokerBackendError(a.backend.DisableAccount(ctx, account.TenantUID, account.PrincipalUID))
	}
	if !a.resourceAvailable(ctx, account) {
		return nil
	}
	password, err := a.passwords.Resolve(ctx, account.TenantUID, account.PrincipalUID)
	if err != nil {
		return err
	}
	return brokerBackendError(a.backend.EnsureAccount(ctx, account.TenantUID, account.PrincipalUID, a.username(account), password))
}

// Update synchronises the console account (idempotent upsert).
func (a *BrokerAdapter) Update(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceBroker, account); err != nil {
		return err
	}
	unlock := LockBrokerAccount(account.TenantUID, account.PrincipalUID)
	defer unlock()
	if accountIsDisabled(account) {
		return brokerBackendError(a.backend.DisableAccount(ctx, account.TenantUID, account.PrincipalUID))
	}
	if !a.resourceAvailable(ctx, account) {
		return nil
	}
	password, err := a.passwords.Resolve(ctx, account.TenantUID, account.PrincipalUID)
	if err != nil {
		return err
	}
	return brokerBackendError(a.backend.EnsureAccount(ctx, account.TenantUID, account.PrincipalUID, a.username(account), password))
}

// Disable blocks the console login immediately.
func (a *BrokerAdapter) Disable(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceBroker, account); err != nil {
		return err
	}
	unlock := LockBrokerAccount(account.TenantUID, account.PrincipalUID)
	defer unlock()
	return brokerBackendError(a.backend.DisableAccount(ctx, account.TenantUID, account.PrincipalUID))
}

// Delete removes the console account.
func (a *BrokerAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceBroker, account); err != nil {
		return err
	}
	unlock := LockBrokerAccount(account.TenantUID, account.PrincipalUID)
	defer unlock()
	return brokerBackendError(a.backend.DeleteAccount(ctx, account.TenantUID, account.PrincipalUID))
}

// resourceAvailable avoids resolving or generating a password for tenants
// that have no broker resource (the password source may persist a generated
// secret, so this check must happen before Resolve).
func (a *BrokerAdapter) resourceAvailable(ctx context.Context, account Account) bool {
	type availabilityProbe interface {
		BrokerResourceAvailable(ctx context.Context, tenantUID string) bool
	}
	if probe, ok := a.backend.(availabilityProbe); ok {
		return probe.BrokerResourceAvailable(ctx, account.TenantUID)
	}
	return true
}

// brokerBackendError maps a missing broker resource to a lifecycle no-op and
// sanitizes every other backend failure so raw command diagnostics (which may
// echo credentials) never cross the adapter boundary.
func brokerBackendError(err error) error {
	if err == nil || errors.Is(err, ErrBrokerResourceUnavailable) {
		return nil
	}
	return ErrBrokerConsoleUnavailable
}

// Reconcile is a no-op for the resource-backed broker: availability is driven
// by the tenant's messaging/broker resource health, tracked by the provider.
func (a *BrokerAdapter) Reconcile(ctx context.Context) error {
	return nil
}
