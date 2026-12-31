// Package sharedservices implements the adapters used by MiniCloud's shared
// platform services: MiniCloud Chat (Snikket/Prosody), MiniCloud Meet (Jitsi
// Meet), MiniCloud Drive (Sync-in) and MiniCloud VPN (WireGuard).
//
// Every adapter talks to its backend over an injectable HTTP client. When no
// client is injected, the helper builds a TLS 1.2+ client that trusts the
// internal CA bundle (or an explicit CA file/PEM). Requests and error messages
// never contain credentials, JWT signing secrets, room passwords or WireGuard
// private keys.
package sharedservices

import (
	"context"
	"errors"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
)

const (
	ServiceChat   = "chat"
	ServiceMeet   = "meet"
	ServiceDrive  = "drive"
	ServiceVPN    = "vpn"
	ServiceGit    = "git"
	ServiceGotify = "gotify"
	ServiceNtfy   = "ntfy"
	ServiceBroker = "broker"
)

var (
	// ErrTokenInvalid is returned when a JWT is malformed or its signature,
	// audience, issuer or subject does not match.
	ErrTokenInvalid = errors.New("jeton invalide")
	// ErrTokenExpired is returned when a JWT has expired.
	ErrTokenExpired = errors.New("jeton expiré")
	// ErrTokenRevoked is returned when a JWT (or its room) was revoked.
	ErrTokenRevoked = errors.New("jeton révoqué")
	// ErrNotFound is returned when an upstream resource does not exist.
	ErrNotFound = errors.New("ressource introuvable")
	// ErrQuotaExceeded is returned when a per-user quota is reached.
	ErrQuotaExceeded = errors.New("quota dépassé")
)

// Account is the lifecycle view of a shared service account. It deliberately
// carries no secret material; credentials are delivered separately through an
// authorised TLS response or Key Vault.
type Account struct {
	UID          string
	TenantUID    string
	PrincipalUID string
	ServiceID    string
	ExternalID   string
	Status       string
	Name         string
	Email        string
	Groups       []string
	Roles        []string
	Quota        int64
	Disabled     bool
}

// AccountFromDomain converts the persisted registry representation into an
// adapter account. Profile fields can then be filled from the directory.
func AccountFromDomain(a domain.SharedServiceAccount) Account {
	return Account{
		UID:          a.UID,
		TenantUID:    a.TenantUID,
		PrincipalUID: a.PrincipalUID,
		ServiceID:    a.ServiceID,
		ExternalID:   a.ExternalID,
		Status:       a.Status,
		Name:         a.Name,
		Email:        a.Email,
		Groups:       append([]string(nil), a.Groups...),
		Roles:        append([]string(nil), a.Roles...),
	}
}

// Adapter is the injectable lifecycle contract implemented by every shared
// service backend adapter. Calls must be idempotent so reconciliation can
// safely replay them after a partial failure.
type Adapter interface {
	ServiceID() string
	Ensure(ctx context.Context, account Account) error
	Update(ctx context.Context, account Account) error
	Disable(ctx context.Context, account Account) error
	Delete(ctx context.Context, account Account) error
	Reconcile(ctx context.Context) error
}

// PersonalTokenManager is implemented by notification adapters that can issue,
// rotate and revoke per-user notification credentials. The user password is
// managed and encrypted by the control plane; adapters never persist it.
type PersonalTokenManager interface {
	ResetLocalPassword(ctx context.Context, account Account, password string) error
	CreatePersonalToken(ctx context.Context, account Account, password, label string) (id, token string, err error)
	RotatePersonalToken(ctx context.Context, account Account, id, password, label string) (newID, newToken string, err error)
	RevokePersonalToken(ctx context.Context, account Account, id, password string) error
}

var (
	_ Adapter              = (*ChatAdapter)(nil)
	_ Adapter              = (*DriveAdapter)(nil)
	_ Adapter              = (*MeetAdapter)(nil)
	_ Adapter              = (*VPNAdapter)(nil)
	_ Adapter              = (*GitAdapter)(nil)
	_ Adapter              = (*GotifyAdapter)(nil)
	_ Adapter              = (*NtfyAdapter)(nil)
	_ Adapter              = (*BrokerAdapter)(nil)
	_ PersonalTokenManager = (*GotifyAdapter)(nil)
	_ PersonalTokenManager = (*NtfyAdapter)(nil)
)

// accountPayload is the non-sensitive identity payload shared by all account
// provisioning endpoints. It never contains credentials or secrets.
type accountPayload struct {
	ServiceID    string   `json:"serviceId"`
	ExternalID   string   `json:"externalId"`
	TenantUID    string   `json:"tenantUid"`
	PrincipalUID string   `json:"principalUid"`
	Name         string   `json:"name,omitempty"`
	Email        string   `json:"email,omitempty"`
	Groups       []string `json:"groups,omitempty"`
	Roles        []string `json:"roles"`
	Disabled     bool     `json:"disabled"`
}

func baseAccountPayload(service string, a Account, disabled bool) accountPayload {
	if a.Groups == nil {
		a.Groups = []string{}
	}
	if a.Roles == nil {
		a.Roles = []string{}
	}
	groups := make([]string, len(a.Groups))
	copy(groups, a.Groups)
	roles := make([]string, len(a.Roles))
	copy(roles, a.Roles)
	return accountPayload{
		ServiceID:    service,
		ExternalID:   strings.TrimSpace(a.ExternalID),
		TenantUID:    strings.TrimSpace(a.TenantUID),
		PrincipalUID: strings.TrimSpace(a.PrincipalUID),
		Name:         strings.TrimSpace(a.Name),
		Email:        strings.TrimSpace(a.Email),
		Groups:       groups,
		Roles:        roles,
		Disabled:     disabled,
	}
}

func accountIsDisabled(a Account) bool {
	return a.Disabled || strings.EqualFold(strings.TrimSpace(a.Status), "Disabled")
}

func validateAccount(service string, a Account) error {
	if strings.TrimSpace(a.ExternalID) == "" {
		return errors.New("identifiant externe du compte requis")
	}
	if strings.TrimSpace(a.TenantUID) == "" || strings.TrimSpace(a.PrincipalUID) == "" {
		return errors.New("tenant et principal du compte requis")
	}
	if a.ServiceID != "" && a.ServiceID != service {
		return errors.New("service du compte incompatible")
	}
	if !safeLine(a.ExternalID, 512) || !safeLine(a.TenantUID, 256) || !safeLine(a.PrincipalUID, 256) {
		return errors.New("identifiant de compte invalide")
	}
	if a.Quota < 0 {
		return errors.New("quota de compte invalide")
	}
	return nil
}

// safeLine rejects values that could inject headers, config directives or
// newlines into upstream requests and WireGuard configuration files.
func safeLine(value string, max int) bool {
	if len(value) == 0 || len(value) > max {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f || r == '\r' || r == '\n' {
			return false
		}
	}
	return true
}
