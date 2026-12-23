package store

import (
	"context"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent/sharedserviceaccount"
)

func (s *Store) syncSharedServiceAccountsForPrincipal(ctx context.Context, p domain.Principal) error {
	if p.Kind != "user" {
		return nil
	}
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
				return err
			}
			continue
		}
		if !entIsNotFound(err) {
			return err
		}
		uid, err := domain.NewUID()
		if err != nil {
			return err
		}
		if _, err := s.client.SharedServiceAccount.Create().
			SetUID(uid).SetTenantUID(p.TenantUID).SetPrincipalUID(p.UID).
			SetServiceID(serviceID).SetExternalID(externalID).SetStatus(status).
			SetLastSyncedAt(now).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
			return err
		}
	}
	return nil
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
		out = append(out, domain.SharedServiceAccount{
			UID: row.UID, TenantUID: row.TenantUID, PrincipalUID: row.PrincipalUID,
			ServiceID: row.ServiceID, ExternalID: row.ExternalID, Status: row.Status,
			LastError: row.LastError, LastSyncedAt: row.LastSyncedAt,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return out, nil
}
