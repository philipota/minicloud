package store

import (
	"context"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/passkeycredential"
)

func passkeyFromEnt(e *ent.PasskeyCredential) domain.PasskeyCredential {
	return domain.PasskeyCredential{
		CredentialID: e.CredentialID, PrincipalUID: e.PrincipalUID, Name: e.Name,
		CredentialJSON: e.CredentialJSON, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func (s *Store) CreatePasskey(ctx context.Context, p domain.PasskeyCredential) (domain.PasskeyCredential, error) {
	now := nowUTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	e, err := s.client.PasskeyCredential.Create().
		SetCredentialID(p.CredentialID).SetPrincipalUID(p.PrincipalUID).SetName(p.Name).
		SetCredentialJSON(p.CredentialJSON).SetCreatedAt(p.CreatedAt).SetUpdatedAt(p.UpdatedAt).Save(ctx)
	if err != nil {
		return domain.PasskeyCredential{}, mapConstraint(err)
	}
	return passkeyFromEnt(e), nil
}

func (s *Store) ListPasskeysByPrincipal(ctx context.Context, principalUID string) ([]domain.PasskeyCredential, error) {
	rows, err := s.client.PasskeyCredential.Query().
		Where(passkeycredential.PrincipalUIDEQ(principalUID)).
		Order(ent.Asc(passkeycredential.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.PasskeyCredential, 0, len(rows))
	for _, row := range rows {
		out = append(out, passkeyFromEnt(row))
	}
	return out, nil
}

func (s *Store) GetPasskeyByCredentialID(ctx context.Context, credentialID string) (domain.PasskeyCredential, error) {
	e, err := s.client.PasskeyCredential.Query().Where(passkeycredential.CredentialIDEQ(credentialID)).Only(ctx)
	if err != nil {
		return domain.PasskeyCredential{}, mapNotFound(err)
	}
	return passkeyFromEnt(e), nil
}

func (s *Store) UpdatePasskeyCredential(ctx context.Context, credentialID, credentialJSON string) error {
	n, err := s.client.PasskeyCredential.Update().
		Where(passkeycredential.CredentialIDEQ(credentialID)).
		SetCredentialJSON(credentialJSON).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeletePasskey(ctx context.Context, principalUID, credentialID string) error {
	n, err := s.client.PasskeyCredential.Delete().
		Where(passkeycredential.PrincipalUIDEQ(principalUID), passkeycredential.CredentialIDEQ(credentialID)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
