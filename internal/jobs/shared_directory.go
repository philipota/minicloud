package jobs

import (
	"context"
	"errors"
	"fmt"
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
// registry to the configured adapters. It runs in a single platform scope so
// every tenant is reconciled by the same idempotent job.
type SharedDirectoryHandler struct {
	Store   *store.Store
	Runtime *sharedservices.Runtime
}

var _ Handler = (*SharedDirectoryHandler)(nil)

// NewSharedDirectoryHandler builds the shared-service directory projection
// handler. A nil runtime is allowed: unconfigured services are skipped.
func NewSharedDirectoryHandler(st *store.Store, rt *sharedservices.Runtime) *SharedDirectoryHandler {
	return &SharedDirectoryHandler{Store: st, Runtime: rt}
}

func (h *SharedDirectoryHandler) Name() string { return sharedDirectoryJobName }

func (h *SharedDirectoryHandler) DefaultInterval() time.Duration { return sharedDirectoryInterval }

func (h *SharedDirectoryHandler) DefaultBatchSize() int { return sharedDirectoryBatch }

// Scopes returns the single platform scope that spans every tenant.
func (h *SharedDirectoryHandler) Scopes(ctx context.Context) ([]Scope, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []Scope{{Key: "platform"}}, nil
}

// Run backfills missing accounts, then applies the desired lifecycle to the
// configured adapters. Each account failure is isolated and returned as a
// sanitized aggregate error so the scheduler retries without losing progress.
func (h *SharedDirectoryHandler) Run(ctx context.Context, scope Scope, cursor string) (Result, error) {
	result := Result{}
	if h == nil || h.Store == nil {
		return result, errors.New("shared directory: store required")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	var failures []string
	addFailure := func(format string, args ...any) {
		result.Failed++
		failures = append(failures, SanitizeError(fmt.Errorf(format, args...)))
	}

	if _, err := h.Store.BackfillSharedServiceAccounts(ctx); err != nil {
		addFailure("shared directory: backfill: %v", err)
	}

	accounts, err := h.listAccounts(ctx)
	if err != nil {
		addFailure("shared directory: list accounts: %v", err)
	}

	if len(accounts) > 0 {
		limit := h.DefaultBatchSize()
		if limit <= 0 {
			limit = sharedDirectoryBatch
		}
		start := 0
		if parsed, parseErr := strconv.Atoi(strings.TrimSpace(cursor)); parseErr == nil && parsed >= 0 {
			start = parsed % len(accounts)
		}
		count := limit
		if count > len(accounts) {
			count = len(accounts)
		}
		for i := 0; i < count; i++ {
			if err := ctx.Err(); err != nil {
				addFailure("shared directory: %v", err)
				break
			}
			account := accounts[(start+i)%len(accounts)]
			result.Processed++
			if !h.Runtime.Configured(account.ServiceID) {
				result.Skipped++
				continue
			}
			if err := h.Runtime.Sync(ctx, account); err != nil {
				addFailure("shared directory: %s/%s/%s: %v", account.TenantUID, account.ServiceID, account.PrincipalUID, err)
				continue
			}
			if strings.EqualFold(strings.TrimSpace(account.Status), "deleted") {
				if err := h.Store.PurgeSharedServiceAccount(ctx, account.UID); err != nil {
					addFailure("shared directory: purge %s/%s/%s: %v", account.TenantUID, account.ServiceID, account.PrincipalUID, err)
					continue
				}
			}
			result.Succeeded++
		}
		result.Cursor = strconv.Itoa((start + count) % len(accounts))
	} else {
		result.Cursor = "0"
	}

	if len(failures) > 0 {
		return result, errors.New(strings.Join(failures, "; "))
	}
	return result, nil
}

func (h *SharedDirectoryHandler) listAccounts(ctx context.Context) ([]domain.SharedServiceAccount, error) {
	tenants, err := h.Store.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]domain.SharedServiceAccount, 0)
	for _, tenant := range tenants {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		list, err := h.Store.ListSharedServiceAccountsAll(ctx, tenant.UID, "")
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, list...)
	}
	return accounts, nil
}
