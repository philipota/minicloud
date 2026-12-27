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

func (s *Store) ListSharedServiceAccounts(ctx context.Context, tenantUID, serviceID string) ([]domain.SharedServiceAccount, error) {
	q := s.client.SharedServiceAccount.Query().Where(sharedserviceaccount.TenantUIDEQ(tenantUID))
	if strings.TrimSpace(serviceID) != "" {
		q = q.Where(sharedserviceaccount.ServiceIDEQ(strings.TrimSpace(serviceID)))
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
