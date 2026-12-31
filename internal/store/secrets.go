package store

import (
	"context"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/secret"
)

func secretFromEnt(e *ent.Secret) domain.Secret {
	return domain.Secret{UID: e.UID, TenantUID: e.TenantUID, ScopeUID: e.ScopeUID, Ref: e.Ref, Version: e.Version, KeyID: e.KeyID, Ciphertext: e.Ciphertext, Nonce: e.Nonce, CreatedAt: e.CreatedAt}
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
		SetVersion(sec.Version).SetKeyID(sec.KeyID).SetCiphertext(sec.Ciphertext).SetNonce(sec.Nonce).SetCreatedAt(sec.CreatedAt).Save(ctx)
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

func (s *Store) RotateSecretForTenant(ctx context.Context, tenantUID, ref string, ciphertext, nonce []byte, keyID string, version int) (domain.Secret, error) {
	n, err := s.client.Secret.Update().Where(secret.TenantUIDEQ(tenantUID), secret.RefEQ(ref)).
		SetCiphertext(ciphertext).SetNonce(nonce).SetKeyID(keyID).SetVersion(version).SetCreatedAt(nowUTC()).Save(ctx)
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

// SecretRotator is the secret-row access surface needed by master-key rotation.
// It is implemented by *Store (autocommit) and by a transaction-bound handle
// used to serialise SQLite rotation.
type SecretRotator interface {
	ListSecrets(ctx context.Context) ([]domain.Secret, error)
	ListSecretsBatch(ctx context.Context, afterUID string, limit int) ([]domain.Secret, error)
	UpdateSecretCiphertext(ctx context.Context, uid string, ciphertext, nonce []byte, keyID string) error
	UpdateSecretCiphertextIfUnchanged(ctx context.Context, uid, expectedKeyID string, expectedVersion int, expectedCiphertext, ciphertext, nonce []byte, keyID string) (bool, error)
}

// secretRotator operates on a single ent Secret client, either the store's
// client or a transaction-bound client.
type secretRotator struct {
	client *ent.SecretClient
}

// ListSecrets returns every secret row for master-key rotation. Ciphertext and
// nonce are the encrypted bytes only; no plaintext is ever exposed here.
func (r *secretRotator) ListSecrets(ctx context.Context) ([]domain.Secret, error) {
	rows, err := r.client.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Secret, 0, len(rows))
	for _, row := range rows {
		out = append(out, secretFromEnt(row))
	}
	return out, nil
}

// UpdateSecretCiphertext overwrites the ciphertext, nonce and key id of a
// single secret row (identified by UID) without bumping its version. It is used
// by master-key rotation to re-encrypt rows in place.
func (r *secretRotator) UpdateSecretCiphertext(ctx context.Context, uid string, ciphertext, nonce []byte, keyID string) error {
	n, err := r.client.Update().Where(secret.UIDEQ(uid)).
		SetCiphertext(ciphertext).SetNonce(nonce).SetKeyID(keyID).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListSecretsBatch returns up to limit secret rows ordered by UID strictly after
// afterUID. It is used by the resumable crypto migration cursor.
func (r *secretRotator) ListSecretsBatch(ctx context.Context, afterUID string, limit int) ([]domain.Secret, error) {
	q := r.client.Query()
	if afterUID != "" {
		q = q.Where(secret.UIDGT(afterUID))
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows, err := q.Order(ent.Asc(secret.FieldUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Secret, 0, len(rows))
	for _, row := range rows {
		out = append(out, secretFromEnt(row))
	}
	return out, nil
}

// UpdateSecretCiphertextIfUnchanged performs a compare-and-swap update of a
// secret row. It returns false without modifying the row when another writer
// changed the expected key id, version or ciphertext first.
func (r *secretRotator) UpdateSecretCiphertextIfUnchanged(ctx context.Context, uid, expectedKeyID string, expectedVersion int, expectedCiphertext, ciphertext, nonce []byte, keyID string) (bool, error) {
	n, err := r.client.Update().Where(
		secret.UIDEQ(uid),
		secret.KeyIDEQ(expectedKeyID),
		secret.VersionEQ(expectedVersion),
		secret.CiphertextEQ(expectedCiphertext),
	).SetCiphertext(ciphertext).SetNonce(nonce).SetKeyID(keyID).Save(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) ListSecrets(ctx context.Context) ([]domain.Secret, error) {
	return (&secretRotator{client: s.client.Secret}).ListSecrets(ctx)
}

func (s *Store) ListSecretsBatch(ctx context.Context, afterUID string, limit int) ([]domain.Secret, error) {
	return (&secretRotator{client: s.client.Secret}).ListSecretsBatch(ctx, afterUID, limit)
}

func (s *Store) UpdateSecretCiphertext(ctx context.Context, uid string, ciphertext, nonce []byte, keyID string) error {
	return (&secretRotator{client: s.client.Secret}).UpdateSecretCiphertext(ctx, uid, ciphertext, nonce, keyID)
}

func (s *Store) UpdateSecretCiphertextIfUnchanged(ctx context.Context, uid, expectedKeyID string, expectedVersion int, expectedCiphertext, ciphertext, nonce []byte, keyID string) (bool, error) {
	return (&secretRotator{client: s.client.Secret}).UpdateSecretCiphertextIfUnchanged(ctx, uid, expectedKeyID, expectedVersion, expectedCiphertext, ciphertext, nonce, keyID)
}
