package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/principal"
	"github.com/philipota/minicloud/internal/store/ent/principalmfa"
)

func principalMFAFromEnt(e *ent.PrincipalMFA) domain.PrincipalMFA {
	hashes := e.RecoveryHashes
	if hashes == nil {
		hashes = []string{}
	}
	return domain.PrincipalMFA{
		PrincipalUID: e.PrincipalUID, TotpRef: e.TotpRef, Confirmed: e.Confirmed,
		RecoveryHashes: hashes, RecoveryCodesRemaining: len(hashes),
		LastUsedStep: e.LastUsedStep, Revision: e.Revision, ExpiresAt: e.ExpiresAt, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func (s *Store) GetPrincipalMFA(ctx context.Context, principalUID string) (domain.PrincipalMFA, error) {
	m, err := s.client.PrincipalMFA.Query().Where(principalmfa.PrincipalUIDEQ(principalUID)).Only(ctx)
	if err != nil {
		return domain.PrincipalMFA{}, mapNotFound(err)
	}
	return principalMFAFromEnt(m), nil
}

// ListPrincipalMFAs returns every MFA record in one query so directory list
// handlers can enrich users without per-user lookups.
func (s *Store) ListPrincipalMFAs(ctx context.Context) ([]domain.PrincipalMFA, error) {
	rows, err := s.client.PrincipalMFA.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.PrincipalMFA, 0, len(rows))
	for _, row := range rows {
		out = append(out, principalMFAFromEnt(row))
	}
	return out, nil
}

func (s *Store) SavePrincipalMFA(ctx context.Context, m domain.PrincipalMFA) error {
	now := nowUTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = now
	}
	hashes := m.RecoveryHashes
	if hashes == nil {
		hashes = []string{}
	}
	existing, err := s.client.PrincipalMFA.Query().Where(principalmfa.PrincipalUIDEQ(m.PrincipalUID)).Only(ctx)
	if err != nil && !entIsNotFound(err) {
		return err
	}
	if existing == nil {
		_, err = s.client.PrincipalMFA.Create().
			SetPrincipalUID(m.PrincipalUID).SetTotpRef(m.TotpRef).SetConfirmed(m.Confirmed).
			SetRecoveryHashes(hashes).SetLastUsedStep(m.LastUsedStep).SetRevision(1).
			SetExpiresAt(m.ExpiresAt).
			SetCreatedAt(m.CreatedAt).SetUpdatedAt(m.UpdatedAt).Save(ctx)
		return mapConstraint(err)
	}
	_, err = existing.Update().
		SetTotpRef(m.TotpRef).SetConfirmed(m.Confirmed).SetRecoveryHashes(hashes).
		SetLastUsedStep(m.LastUsedStep).SetRevision(existing.Revision + 1).
		SetExpiresAt(m.ExpiresAt).
		SetUpdatedAt(m.UpdatedAt).Save(ctx)
	return err
}

// UpdatePrincipalMFAIfRevision met à jour MFA uniquement si la révision n'a
// pas changé (protection multi-instances contre le rejeu TOTP/recovery).
func (s *Store) UpdatePrincipalMFAIfRevision(ctx context.Context, m domain.PrincipalMFA, expectedRevision int64) error {
	hashes := m.RecoveryHashes
	if hashes == nil {
		hashes = []string{}
	}
	now := m.UpdatedAt
	if now.IsZero() {
		now = nowUTC()
	}
	n, err := s.client.PrincipalMFA.Update().Where(
		principalmfa.PrincipalUIDEQ(m.PrincipalUID), principalmfa.RevisionEQ(expectedRevision),
	).SetTotpRef(m.TotpRef).SetConfirmed(m.Confirmed).SetRecoveryHashes(hashes).
		SetLastUsedStep(m.LastUsedStep).SetRevision(expectedRevision + 1).
		SetExpiresAt(m.ExpiresAt).
		SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleGeneration
	}
	return nil
}

func (s *Store) DeletePrincipalMFA(ctx context.Context, principalUID string) error {
	_, err := s.client.PrincipalMFA.Delete().Where(principalmfa.PrincipalUIDEQ(principalUID)).Exec(ctx)
	return err
}

func (s *Store) RotateSecurityStamp(ctx context.Context, principalUID string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	stamp := hex.EncodeToString(buf)
	n, err := s.client.Principal.Update().Where(principal.UIDEQ(principalUID)).
		SetSecurityStamp(stamp).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", ErrNotFound
	}
	return stamp, nil
}
