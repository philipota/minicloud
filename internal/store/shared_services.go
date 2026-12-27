package store

import (
	"context"
	"errors"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/sharedserviceaccount"
)

func (s *Store) syncSharedServiceAccountsForPrincipal(ctx context.Context, p domain.Principal) error {
	_, err := s.syncSharedServiceAccountsForPrincipalCount(ctx, p)
	return err
}

func (s *Store) syncSharedServiceAccountsForPrincipalCount(ctx context.Context, p domain.Principal) (int, error) {
	if p.Kind != "user" {
		return 0, nil
	}
	created := 0
	status := "Active"
	if p.Disabled {
		status = "Disabled"
	}
	now := nowUTC()
	for _, serviceID := range domain.DefaultSharedServiceIDs {
		externalID := sharedServiceExternalID(p, serviceID)
		existing, err := s.client.SharedServiceAccount.Query().Where(
			sharedserviceaccount.TenantUIDEQ(p.TenantUID),
			sharedserviceaccount.PrincipalUIDEQ(p.UID),
			sharedserviceaccount.ServiceIDEQ(serviceID),
		).Only(ctx)
		if err == nil {
			// Tombstones are owned by deletion reconciliation until the backend
			// confirms removal; ordinary user updates must not resurrect them.
			if existing.Status == "Deleted" {
				continue
			}
			if _, err := existing.Update().
				SetExternalID(externalID).SetStatus(status).SetLastSyncedAt(now).
				SetUpdatedAt(now).Save(ctx); err != nil {
				return created, err
			}
			continue
		}
		if !entIsNotFound(err) {
			return created, err
		}
		uid, err := domain.NewUID()
		if err != nil {
			return created, err
		}
		if _, err := s.client.SharedServiceAccount.Create().
			SetUID(uid).SetTenantUID(p.TenantUID).SetPrincipalUID(p.UID).
			SetServiceID(serviceID).SetExternalID(externalID).SetStatus(status).
			SetLastSyncedAt(now).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
			return created, err
		}
		created++
	}
	return created, nil
}

func sharedServiceExternalID(p domain.Principal, serviceID string) string {
	local := strings.TrimSpace(p.Subject)
	if local == "" {
		local = p.UID
	}
	// Deterministic and tenant-isolated; external adapters map this ID to the
	// service-specific JID/account/room namespace.
	return p.TenantUID + ":" + local + "@" + serviceID + ".minicloud"
}

// ListSharedServiceAccounts returns active and disabled accounts for the API
// and status surfaces; deletion tombstones stay hidden until purged.
func (s *Store) ListSharedServiceAccounts(ctx context.Context, tenantUID, serviceID string) ([]domain.SharedServiceAccount, error) {
	return s.listSharedServiceAccounts(ctx, tenantUID, serviceID, false)
}

// ListSharedServiceAccountsAll includes deletion tombstones for asynchronous
// reconciliation while applying the same profile and effective-groups
// enrichment as ListSharedServiceAccounts.
func (s *Store) ListSharedServiceAccountsAll(ctx context.Context, tenantUID, serviceID string) ([]domain.SharedServiceAccount, error) {
	return s.listSharedServiceAccounts(ctx, tenantUID, serviceID, true)
}

func (s *Store) listSharedServiceAccounts(ctx context.Context, tenantUID, serviceID string, includeDeleted bool) ([]domain.SharedServiceAccount, error) {
	q := s.client.SharedServiceAccount.Query().Where(sharedserviceaccount.TenantUIDEQ(tenantUID))
	if strings.TrimSpace(serviceID) != "" {
		q = q.Where(sharedserviceaccount.ServiceIDEQ(strings.TrimSpace(serviceID)))
	}
	if !includeDeleted {
		q = q.Where(sharedserviceaccount.StatusNEQ("Deleted"))
	}
	rows, err := q.Order(sharedserviceaccount.ByPrincipalUID(), sharedserviceaccount.ByServiceID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.SharedServiceAccount, 0, len(rows))
	for _, row := range rows {
		account, err := s.enrichSharedServiceAccount(ctx, row)
		if err != nil {
			return nil, err
		}
		out = append(out, account)
	}
	return out, nil
}

// MarkSharedServiceAccountsDeleted turns a principal's shared-service registry
// rows into deletion tombstones. Rows remain until the backend confirms the
// delete through PurgeSharedServiceAccount.
func (s *Store) MarkSharedServiceAccountsDeleted(ctx context.Context, tenantUID, principalUID string) error {
	tenantUID = strings.TrimSpace(tenantUID)
	principalUID = strings.TrimSpace(principalUID)
	if tenantUID == "" || principalUID == "" {
		return errors.New("store: tenantUID et principalUID requis")
	}
	_, err := s.client.SharedServiceAccount.Update().Where(
		sharedserviceaccount.TenantUIDEQ(tenantUID),
		sharedserviceaccount.PrincipalUIDEQ(principalUID),
	).SetStatus("Deleted").SetUpdatedAt(nowUTC()).Save(ctx)
	return err
}

// PurgeSharedServiceAccount removes a single confirmed account or tombstone.
func (s *Store) PurgeSharedServiceAccount(ctx context.Context, uid string) error {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return errors.New("store: uid de compte partagé requis")
	}
	_, err := s.client.SharedServiceAccount.Delete().
		Where(sharedserviceaccount.UIDEQ(uid)).Exec(ctx)
	return err
}

func (s *Store) enrichSharedServiceAccount(ctx context.Context, row *ent.SharedServiceAccount) (domain.SharedServiceAccount, error) {
	account := domain.SharedServiceAccount{
		UID: row.UID, TenantUID: row.TenantUID, PrincipalUID: row.PrincipalUID,
		ServiceID: row.ServiceID, ExternalID: row.ExternalID, Status: row.Status,
		LastError: row.LastError, LastSyncedAt: row.LastSyncedAt,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		Roles: []string{},
	}
	p, err := s.GetPrincipal(ctx, row.PrincipalUID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return account, nil
		}
		return domain.SharedServiceAccount{}, err
	}
	groups, err := s.EffectiveGroups(ctx, row.TenantUID, row.PrincipalUID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return account, nil
		}
		return domain.SharedServiceAccount{}, err
	}
	account.Name = p.Name
	account.Email = p.Email
	account.Groups = groups
	return account, nil
}

func (s *Store) BackfillSharedServiceAccounts(ctx context.Context) (int, error) {
	tenants, err := s.ListTenants(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, tenant := range tenants {
		principals, err := s.ListPrincipals(ctx, tenant.UID)
		if err != nil {
			return total, err
		}
		for _, p := range principals {
			if p.Kind != "user" {
				continue
			}
			created, err := s.syncSharedServiceAccountsForPrincipalCount(ctx, p)
			total += created
			if err != nil {
				return total, err
			}
		}
	}
	return total, nil
}
