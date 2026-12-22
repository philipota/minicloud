package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/principal"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/principalmfa"
)

func principalMFAFromEnt(e *ent.PrincipalMFA) domain.PrincipalMFA {
	hashes := e.RecoveryHashes
	if hashes == nil {
		hashes = []string{}
	}
	return domain.PrincipalMFA{
		PrincipalUID: e.PrincipalUID, TotpRef: e.TotpRef, Confirmed: e.Confirmed,
		RecoveryHashes: hashes, RecoveryCodesRemaining: len(hashes),
		LastUsedStep: e.LastUsedStep, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func (s *Store) GetPrincipalMFA(ctx context.Context, principalUID string) (domain.PrincipalMFA, error) {
	m, err := s.client.PrincipalMFA.Query().Where(principalmfa.PrincipalUIDEQ(principalUID)).Only(ctx)
	if err != nil {
		return domain.PrincipalMFA{}, mapNotFound(err)
	}
	return principalMFAFromEnt(m), nil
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
			SetRecoveryHashes(hashes).SetLastUsedStep(m.LastUsedStep).
			SetCreatedAt(m.CreatedAt).SetUpdatedAt(m.UpdatedAt).Save(ctx)
		return mapConstraint(err)
	}
	_, err = existing.Update().
		SetTotpRef(m.TotpRef).SetConfirmed(m.Confirmed).SetRecoveryHashes(hashes).
		SetLastUsedStep(m.LastUsedStep).SetUpdatedAt(m.UpdatedAt).Save(ctx)
	return err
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
