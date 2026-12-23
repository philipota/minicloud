package sharedservices

import (
	"context"
	"errors"
	"strings"
)

// DefaultDriveQuotaBytes is the personal space default when an account does
// not carry an explicit quota.
const DefaultDriveQuotaBytes int64 = 10 << 30

// DriveConfig configures the MiniCloud Drive adapter (internal Sync-in
// backend).
type DriveConfig struct {
	HTTP              HTTPOptions
	DefaultQuotaBytes int64
}

// DriveAdapter provisioning contract:
//
//	PUT    /accounts/{externalID}          ensure/update personal space + quota
//	POST   /accounts/{externalID}/disable  block access
//	DELETE /accounts/{externalID}          remove account/space (404 is idempotent)
//	GET    /health                         reconcile/health probe
type DriveAdapter struct {
	svc          *httpService
	defaultQuota int64
}

func NewDriveAdapter(cfg DriveConfig) (*DriveAdapter, error) {
	svc, err := newHTTPService(ServiceDrive, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	quota := cfg.DefaultQuotaBytes
	if quota == 0 {
		quota = DefaultDriveQuotaBytes
	}
	if quota < 0 {
		return nil, errors.New("drive: quota par défaut invalide")
	}
	return &DriveAdapter{svc: svc, defaultQuota: quota}, nil
}

func (a *DriveAdapter) ServiceID() string { return ServiceDrive }

type driveAccountPayload struct {
	accountPayload
	QuotaBytes    int64 `json:"quotaBytes"`
	PersonalSpace bool  `json:"personalSpace"`
	OIDC          bool  `json:"oidc"`
}

func (a *DriveAdapter) payload(account Account, disabled bool) driveAccountPayload {
	quota := account.Quota
	if quota <= 0 {
		quota = a.defaultQuota
	}
	return driveAccountPayload{
		accountPayload: baseAccountPayload(ServiceDrive, account, disabled),
		QuotaBytes:     quota,
		PersonalSpace:  true,
		OIDC:           true,
	}
}

// Ensure idempotently provisions the personal Sync-in account and space.
func (a *DriveAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceDrive, account); err != nil {
		return err
	}
	return a.svc.ensureAccount(ctx, strings.TrimSpace(account.ExternalID), a.payload(account, accountIsDisabled(account)))
}

// Update synchronises profile, groups, quota and SSO identity.
func (a *DriveAdapter) Update(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceDrive, account); err != nil {
		return err
	}
	return a.svc.updateAccount(ctx, strings.TrimSpace(account.ExternalID), a.payload(account, accountIsDisabled(account)))
}

// Disable blocks the account and therefore all Drive/WebDAV access.
func (a *DriveAdapter) Disable(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceDrive, account); err != nil {
		return err
	}
	return a.svc.disableAccount(ctx, strings.TrimSpace(account.ExternalID))
}

// Delete removes the account and its personal space.
func (a *DriveAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceDrive, account); err != nil {
		return err
	}
	return a.svc.deleteAccount(ctx, strings.TrimSpace(account.ExternalID))
}

// Reconcile probes the Sync-in backend health.
func (a *DriveAdapter) Reconcile(ctx context.Context) error {
	return a.svc.reconcile(ctx)
}
