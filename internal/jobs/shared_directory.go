package jobs

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

const (
	sharedDirectoryJobName  = "directory-sync-shared"
	sharedDirectoryInterval = 30 * time.Second
	sharedDirectoryBatch    = 500
)

// SharedDirectoryHandler projects the persisted shared-service account
// registry to the configured adapters. It runs one scope per tenant and
// service so a failing adapter only backs off that tenant/service pair.
type SharedDirectoryHandler struct {
	Store   *store.Store
	Runtime *sharedservices.Runtime
	Secrets sharedservices.SecretDeleter

	batchSize int // optional test override; zero uses sharedDirectoryBatch
}

var _ Handler = (*SharedDirectoryHandler)(nil)

// NewSharedDirectoryHandler builds the shared-service directory projection
// handler. A nil runtime is allowed: unconfigured services are skipped.
func NewSharedDirectoryHandler(st *store.Store, rt *sharedservices.Runtime, secrets ...sharedservices.SecretDeleter) *SharedDirectoryHandler {
	h := &SharedDirectoryHandler{Store: st, Runtime: rt}
	if len(secrets) > 0 {
		h.Secrets = secrets[0]
	}
	return h
}

func (h *SharedDirectoryHandler) Name() string { return sharedDirectoryJobName }

func (h *SharedDirectoryHandler) DefaultInterval() time.Duration { return sharedDirectoryInterval }

func (h *SharedDirectoryHandler) DefaultBatchSize() int { return h.batchLimit() }

func (h *SharedDirectoryHandler) batchLimit() int {
	if h != nil && h.batchSize > 0 {
		return h.batchSize
	}
	return sharedDirectoryBatch
}

func sharedDirectoryScopeKey(tenantUID, serviceID string) string {
	return "tenant:" + tenantUID + "/service:" + serviceID
}

func sharedDirectoryServices(rt *sharedservices.Runtime) []string {
	set := make(map[string]struct{}, len(domain.DefaultSharedServiceIDs))
	for _, serviceID := range domain.DefaultSharedServiceIDs {
		set[serviceID] = struct{}{}
	}
	if rt != nil {
		for _, serviceID := range rt.ServiceIDs() {
			if strings.TrimSpace(serviceID) != "" {
				set[serviceID] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(set))
	for serviceID := range set {
		out = append(out, serviceID)
	}
	sort.Strings(out)
	return out
}

// Scopes returns one tenant/service scope per tenant and shared service.
func (h *SharedDirectoryHandler) Scopes(ctx context.Context) ([]Scope, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if h == nil || h.Store == nil {
		return nil, errors.New("shared directory: store required")
	}
	tenants, err := h.Store.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	services := sharedDirectoryServices(h.Runtime)
	scopes := make([]Scope, 0, len(tenants)*len(services))
	for _, tenant := range tenants {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, serviceID := range services {
			scopes = append(scopes, Scope{
				Key:         sharedDirectoryScopeKey(tenant.UID, serviceID),
				TenantUID:   tenant.UID,
				InstanceUID: serviceID,
			})
		}
	}
	return scopes, nil
}

// Run backfills missing accounts for the scope's tenant/service, then applies
// the desired lifecycle to the configured adapter. Each account failure is
// isolated and returned as a sanitized aggregate error so the scheduler retries
// this scope without losing progress or blocking other scopes.
func (h *SharedDirectoryHandler) Run(ctx context.Context, scope Scope, cursor string) (Result, error) {
	result := Result{}
	if h == nil || h.Store == nil {
		return result, errors.New("shared directory: store required")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	tenantUID := strings.TrimSpace(scope.TenantUID)
	serviceID := strings.TrimSpace(scope.InstanceUID)
	if tenantUID == "" || serviceID == "" {
		return result, errors.New("shared directory: tenant and service scope required")
	}

	var failures []string
	addFailure := func(format string, args ...any) {
		result.Failed++
		failures = append(failures, SanitizeError(fmt.Errorf(format, args...)))
	}

	if _, err := h.Store.BackfillSharedServiceAccountsFor(ctx, tenantUID, serviceID); err != nil {
		addFailure("shared directory: backfill: %v", err)
	}

	accounts, err := h.Store.ListSharedServiceAccountsAll(ctx, tenantUID, serviceID)
	if err != nil {
		addFailure("shared directory: list accounts: %v", err)
	}

	if len(accounts) > 0 {
		limit := h.batchLimit()
		start := 0
		if parsed, parseErr := strconv.Atoi(strings.TrimSpace(cursor)); parseErr == nil && parsed >= 0 {
			start = parsed % len(accounts)
		}
		count := limit
		if count > len(accounts) {
			count = len(accounts)
		}
		processedInBatch := 0
		for i := 0; i < count; i++ {
			if err := ctx.Err(); err != nil {
				addFailure("shared directory: %v", err)
				break
			}
			account := accounts[(start+i)%len(accounts)]
			processedInBatch++
			result.Processed++
			if !h.Runtime.Configured(account.ServiceID) {
				result.Skipped++
				continue
			}
			if err := h.Runtime.Sync(ctx, account); err != nil {
				addFailure("shared directory: %s/%s/%s: %v", account.TenantUID, account.ServiceID, account.PrincipalUID, err)
				continue
			}
			status := strings.ToLower(strings.TrimSpace(account.Status))
			if (status == "disabled" || status == "deleted") && sharedservices.IsNotifyStateService(account.ServiceID) {
				if err := sharedservices.DeleteNotifyAccountState(ctx, h.Secrets, account.TenantUID, account.PrincipalUID); err != nil {
					addFailure("shared directory: notify state %s/%s/%s: %v", account.TenantUID, account.ServiceID, account.PrincipalUID, err)
					continue
				}
			}
			if (status == "disabled" || status == "deleted") && sharedservices.IsBrokerStateService(account.ServiceID) {
				if err := sharedservices.DeleteBrokerAccountPassword(ctx, h.Secrets, account.TenantUID, account.PrincipalUID); err != nil {
					addFailure("shared directory: broker state %s/%s/%s: %v", account.TenantUID, account.ServiceID, account.PrincipalUID, err)
					continue
				}
			}
			if status == "deleted" {
				if err := h.Store.PurgeSharedServiceAccount(ctx, account.UID); err != nil {
					addFailure("shared directory: purge %s/%s/%s: %v", account.TenantUID, account.ServiceID, account.PrincipalUID, err)
					continue
				}
			}
			result.Succeeded++
		}
		result.Cursor = strconv.Itoa((start + processedInBatch) % len(accounts))
	} else {
		result.Cursor = "0"
	}

	if len(failures) > 0 {
		return result, errors.New(strings.Join(failures, "; "))
	}
	return result, nil
}
