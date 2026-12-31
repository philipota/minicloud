package controller

import (
	"context"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/sharedservices"
)

const (
	sharedServiceSyncAuditAction = "shared.services.resync"
	// maxSharedServiceAccountsPerRun bounds one controller tick. When more
	// accounts exist, the engine rotates through the registry on later ticks.
	maxSharedServiceAccountsPerRun = 500
)

// SharedServiceRuntime is the injectable shared-service seam used by the
// controller. *sharedservices.Runtime satisfies it. Implementations must be
// idempotent because every tick replays accounts that previously failed.
type SharedServiceRuntime interface {
	Configured(serviceID string) bool
	Sync(ctx context.Context, account domain.SharedServiceAccount) error
}

// SharedServicesReport is the additive controller report for shared-service
// account reconciliation.
type SharedServicesReport struct {
	Accounts int                         `json:"accounts"`
	Synced   int                         `json:"synced"`
	Skipped  int                         `json:"skipped"`
	Failed   int                         `json:"failed"`
	Errors   []SharedServiceAccountError `json:"errors,omitempty"`
}

// SharedServiceAccountError identifies one failed account reconciliation. It
// never contains secret material: error messages are redacted before being
// reported or audited.
type SharedServiceAccountError struct {
	AccountUID   string `json:"accountUid,omitempty"`
	TenantUID    string `json:"tenantUid,omitempty"`
	PrincipalUID string `json:"principalUid,omitempty"`
	ServiceID    string `json:"serviceId,omitempty"`
	Status       string `json:"status,omitempty"`
	Error        string `json:"error"`
}

// sanitizeSharedServiceError caps and redacts common secret-bearing fragments
// from adapter errors before they are stored in the report or audit log.
func sanitizeSharedServiceError(err error) string {
	return jobs.SanitizeError(err)
}

func (e *Engine) listSharedServiceAccounts(ctx context.Context) ([]domain.SharedServiceAccount, error) {
	tenants, err := e.deps.Store.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]domain.SharedServiceAccount, 0)
	for _, tenant := range tenants {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		list, err := e.deps.Store.ListSharedServiceAccountsAll(ctx, tenant.UID, "")
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, list...)
	}
	return accounts, nil
}

func (e *Engine) reconcileSharedServices(ctx context.Context) SharedServicesReport {
	report := SharedServicesReport{}
	if e.deps.SharedServices == nil {
		return report
	}
	accounts, err := e.listSharedServiceAccounts(ctx)
	if err != nil {
		safe := sanitizeSharedServiceError(err)
		report.Failed = 1
		report.Errors = append(report.Errors, SharedServiceAccountError{Error: safe})
		e.auditSharedServiceFailure(ctx, domain.SharedServiceAccount{}, safe)
		return report
	}
	return e.syncSharedServiceAccounts(ctx, accounts)
}

func (e *Engine) syncSharedServiceAccounts(ctx context.Context, accounts []domain.SharedServiceAccount) SharedServicesReport {
	report := SharedServicesReport{Accounts: len(accounts)}
	rt := e.deps.SharedServices
	if rt == nil || len(accounts) == 0 {
		return report
	}
	start := 0
	limit := len(accounts)
	if limit > maxSharedServiceAccountsPerRun {
		e.mu.Lock()
		start = e.sharedCursor % len(accounts)
		limit = maxSharedServiceAccountsPerRun
		e.sharedCursor = (start + limit) % len(accounts)
		e.mu.Unlock()
	}
	for i := 0; i < limit; i++ {
		if err := ctx.Err(); err != nil {
			safe := sanitizeSharedServiceError(err)
			report.Failed++
			report.Errors = append(report.Errors, SharedServiceAccountError{Error: safe})
			break
		}
		account := accounts[(start+i)%len(accounts)]
		if !rt.Configured(account.ServiceID) {
			report.Skipped++
			continue
		}
		if err := rt.Sync(ctx, account); err != nil {
			safe := sanitizeSharedServiceError(err)
			report.Failed++
			report.Errors = append(report.Errors, SharedServiceAccountError{
				AccountUID:   account.UID,
				TenantUID:    account.TenantUID,
				PrincipalUID: account.PrincipalUID,
				ServiceID:    account.ServiceID,
				Status:       account.Status,
				Error:        safe,
			})
			e.auditSharedServiceFailure(ctx, account, safe)
			continue
		}
		status := strings.ToLower(strings.TrimSpace(account.Status))
		if (status == "disabled" || status == "deleted") && sharedservices.IsNotifyStateService(account.ServiceID) {
			if err := sharedservices.DeleteNotifyAccountState(ctx, e.deps.Secrets, account.TenantUID, account.PrincipalUID); err != nil {
				safe := sanitizeSharedServiceError(err)
				report.Failed++
				report.Errors = append(report.Errors, SharedServiceAccountError{
					AccountUID:   account.UID,
					TenantUID:    account.TenantUID,
					PrincipalUID: account.PrincipalUID,
					ServiceID:    account.ServiceID,
					Status:       account.Status,
					Error:        safe,
				})
				e.auditSharedServiceFailure(ctx, account, safe)
				continue
			}
		}
		if (status == "disabled" || status == "deleted") && sharedservices.IsBrokerStateService(account.ServiceID) {
			if err := sharedservices.DeleteBrokerAccountPassword(ctx, e.deps.Secrets, account.TenantUID, account.PrincipalUID); err != nil {
				safe := sanitizeSharedServiceError(err)
				report.Failed++
				report.Errors = append(report.Errors, SharedServiceAccountError{
					AccountUID:   account.UID,
					TenantUID:    account.TenantUID,
					PrincipalUID: account.PrincipalUID,
					ServiceID:    account.ServiceID,
					Status:       account.Status,
					Error:        safe,
				})
				e.auditSharedServiceFailure(ctx, account, safe)
				continue
			}
		}
		if status == "deleted" && e.deps.Store != nil && strings.TrimSpace(account.UID) != "" {
			if err := e.deps.Store.PurgeSharedServiceAccount(ctx, account.UID); err != nil {
				safe := sanitizeSharedServiceError(err)
				report.Failed++
				report.Errors = append(report.Errors, SharedServiceAccountError{
					AccountUID:   account.UID,
					TenantUID:    account.TenantUID,
					PrincipalUID: account.PrincipalUID,
					ServiceID:    account.ServiceID,
					Status:       account.Status,
					Error:        safe,
				})
				e.auditSharedServiceFailure(ctx, account, safe)
				continue
			}
		}
		report.Synced++
	}
	return report
}

func (e *Engine) auditSharedServiceFailure(ctx context.Context, account domain.SharedServiceAccount, safeError string) {
	if e.deps.Audit == nil {
		return
	}
	targetUID := account.UID
	targetKind := "shared_service_account"
	details := map[string]any{
		"accountUid":   account.UID,
		"principalUid": account.PrincipalUID,
		"serviceId":    account.ServiceID,
		"status":       account.Status,
		"error":        safeError,
	}
	if account.UID == "" {
		targetUID = "all"
		targetKind = "shared_service"
		details["phase"] = "list"
	}
	_ = e.deps.Audit.Record(ctx, domain.AuditEvent{
		TenantUID:  account.TenantUID,
		ActorUID:   "system",
		Action:     sharedServiceSyncAuditAction,
		TargetUID:  targetUID,
		TargetKind: targetKind,
		Result:     "Failed",
		Details:    details,
	})
}
