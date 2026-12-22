package store

import (
	"context"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/secret"
)

func secretFromEnt(e *ent.Secret) domain.Secret {
	return domain.Secret{UID: e.UID, TenantUID: e.TenantUID, ScopeUID: e.ScopeUID, Ref: e.Ref, Version: e.Version, Ciphertext: e.Ciphertext, Nonce: e.Nonce, CreatedAt: e.CreatedAt}
}

func (s *Store) CreateSecret(ctx context.Context, sec domain.Secret) error {
	if sec.CreatedAt.IsZero() {
		sec.CreatedAt = nowUTC()
	}
	if sec.Version == 0 {
		sec.Version = 1
	}
	_, err := s.client.Secret.Create().
		SetUID(sec.UID).SetTenantUID(sec.TenantUID).SetScopeUID(sec.ScopeUID).SetRef(sec.Ref).
		SetVersion(sec.Version).SetCiphertext(sec.Ciphertext).SetNonce(sec.Nonce).SetCreatedAt(sec.CreatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetSecret(ctx context.Context, ref string) (domain.Secret, error) {
	sec, err := s.client.Secret.Query().Where(secret.RefEQ(ref)).Only(ctx)
	if err != nil {
		return domain.Secret{}, mapNotFound(err)
	}
	return secretFromEnt(sec), nil
}

func (s *Store) GetSecretForTenant(ctx context.Context, tenantUID, ref string) (domain.Secret, error) {
	sec, err := s.client.Secret.Query().Where(secret.TenantUIDEQ(tenantUID), secret.RefEQ(ref)).Only(ctx)
	if err != nil {
		return domain.Secret{}, mapNotFound(err)
	}
	return secretFromEnt(sec), nil
}

func (s *Store) RotateSecret(ctx context.Context, ref string, ciphertext, nonce []byte) (domain.Secret, error) {
	n, err := s.client.Secret.Update().Where(secret.RefEQ(ref)).
		SetCiphertext(ciphertext).SetNonce(nonce).AddVersion(1).SetCreatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return domain.Secret{}, err
	}
	if n == 0 {
		return domain.Secret{}, ErrNotFound
	}
	return s.GetSecret(ctx, ref)
}

func (s *Store) RotateSecretForTenant(ctx context.Context, tenantUID, ref string, ciphertext, nonce []byte) (domain.Secret, error) {
	n, err := s.client.Secret.Update().Where(secret.TenantUIDEQ(tenantUID), secret.RefEQ(ref)).
		SetCiphertext(ciphertext).SetNonce(nonce).AddVersion(1).SetCreatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return domain.Secret{}, err
	}
	if n == 0 {
		return domain.Secret{}, ErrNotFound
	}
	return s.GetSecretForTenant(ctx, tenantUID, ref)
}

func (s *Store) DeleteSecretForTenant(ctx context.Context, tenantUID, ref string) error {
	n, err := s.client.Secret.Delete().Where(secret.TenantUIDEQ(tenantUID), secret.RefEQ(ref)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
