package store

import (
	"context"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/credentiallease"
)

func credentialLeaseFromEnt(e *ent.CredentialLease) domain.CredentialLease {
	return domain.CredentialLease{
		UID: e.UID, TenantUID: e.TenantUID, ResourceUID: e.ResourceUID, Username: e.Username,
		ExpiresAt: e.ExpiresAt, SecretRef: e.SecretRef, Status: e.Status,
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func (s *Store) CreateCredentialLease(ctx context.Context, lease domain.CredentialLease) error {
	now := nowUTC()
	if lease.CreatedAt.IsZero() {
		lease.CreatedAt = now
	}
	if lease.UpdatedAt.IsZero() {
		lease.UpdatedAt = lease.CreatedAt
	}
	if lease.Status == "" {
		lease.Status = domain.CredentialLeaseStatusActive
	}
	_, err := s.client.CredentialLease.Create().
		SetUID(lease.UID).SetTenantUID(lease.TenantUID).SetResourceUID(lease.ResourceUID).
		SetUsername(lease.Username).SetExpiresAt(lease.ExpiresAt).SetSecretRef(lease.SecretRef).
		SetStatus(lease.Status).SetCreatedAt(lease.CreatedAt).SetUpdatedAt(lease.UpdatedAt).
		Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetCredentialLease(ctx context.Context, uid string) (domain.CredentialLease, error) {
	e, err := s.client.CredentialLease.Query().Where(credentiallease.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.CredentialLease{}, mapNotFound(err)
	}
	return credentialLeaseFromEnt(e), nil
}

func (s *Store) ListCredentialLeases(ctx context.Context, resourceUID string) ([]domain.CredentialLease, error) {
	rows, err := s.client.CredentialLease.Query().
		Where(credentiallease.ResourceUIDEQ(resourceUID)).
		Order(ent.Desc(credentiallease.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.CredentialLease, 0, len(rows))
	for _, row := range rows {
		out = append(out, credentialLeaseFromEnt(row))
	}
	return out, nil
}

// RevokeCredentialLease marks a lease as revoked. Revoking an already revoked
// lease is idempotent.
func (s *Store) RevokeCredentialLease(ctx context.Context, uid string) error {
	lease, err := s.GetCredentialLease(ctx, uid)
	if err != nil {
		return err
	}
	now := nowUTC()
	update := func() (int, error) {
		return s.client.CredentialLease.Update().
			Where(credentiallease.UIDEQ(uid)).
			SetStatus(domain.CredentialLeaseStatusRevoked).
			SetUpdatedAt(now).
			Save(ctx)
	}
	n, err := update()
	if err != nil && entIsConstraint(err) {
		// The unique (resource_uid, username, status) index only allows one
		// revoked lease per user. Drop older revoked history rows so a later
		// rotation/revocation cycle can complete, then retry the update.
		if _, delErr := s.client.CredentialLease.Delete().Where(
			credentiallease.ResourceUIDEQ(lease.ResourceUID),
			credentiallease.UsernameEQ(lease.Username),
			credentiallease.StatusEQ(domain.CredentialLeaseStatusRevoked),
			credentiallease.UIDNEQ(uid),
		).Exec(ctx); delErr != nil {
			return delErr
		}
		n, err = update()
	}
	if err != nil {
		return mapConstraint(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListExpiredCredentialLeases returns active leases whose expiry is at or
// before now, oldest expiry first.
func (s *Store) ListExpiredCredentialLeases(ctx context.Context, now time.Time) ([]domain.CredentialLease, error) {
	if now.IsZero() {
		now = nowUTC()
	}
	rows, err := s.client.CredentialLease.Query().
		Where(
			credentiallease.StatusEQ(domain.CredentialLeaseStatusActive),
			credentiallease.ExpiresAtLTE(now),
		).
		Order(ent.Asc(credentiallease.FieldExpiresAt)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.CredentialLease, 0, len(rows))
	for _, row := range rows {
		out = append(out, credentialLeaseFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteCredentialLease(ctx context.Context, uid string) error {
	n, err := s.client.CredentialLease.Delete().Where(credentiallease.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
