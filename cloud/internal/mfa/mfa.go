package mfa

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

var (
	ErrNotEnabled     = errors.New("MFA non activée")
	ErrAlreadyEnabled = errors.New("MFA déjà activée")
	ErrInvalidCode    = errors.New("code MFA invalide")
)

type Service struct {
	store *store.Store
	sec   *secrets.Service
	mu    sync.Mutex
}

func NewService(st *store.Store, sec *secrets.Service) *Service {
	return &Service{store: st, sec: sec}
}

func secretRef(uid string) string { return "mfa://" + uid + "/totp" }

func (s *Service) Status(ctx context.Context, tenantUID, principalUID string) (domain.PrincipalMFA, error) {
	rec, err := s.store.GetPrincipalMFA(ctx, principalUID)
	if errors.Is(err, store.ErrNotFound) {
		return domain.PrincipalMFA{PrincipalUID: principalUID, RecoveryHashes: []string{}}, nil
	}
	return rec, err
}

func (s *Service) SetupTOTP(ctx context.Context, tenantUID, principalUID, account string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.store.GetPrincipalMFA(ctx, principalUID)
	if err == nil && existing.Confirmed {
		return "", "", ErrAlreadyEnabled
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", "", err
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		return "", "", err
	}
	ref := secretRef(principalUID)
	if _, err := s.sec.Put(ctx, tenantUID, principalUID, ref, []byte(secret)); err != nil {
		if errors.Is(err, store.ErrConflict) {
			if _, err := s.sec.Rotate(ctx, tenantUID, ref, []byte(secret)); err != nil {
				return "", "", err
			}
		} else {
			return "", "", err
		}
	}
	now := time.Now().UTC()
	rec := domain.PrincipalMFA{PrincipalUID: principalUID, TotpRef: ref, Confirmed: false, RecoveryHashes: []string{}, CreatedAt: now, UpdatedAt: now}
	if err == nil && !existing.CreatedAt.IsZero() {
		rec.CreatedAt = existing.CreatedAt
	}
	if err := s.store.SavePrincipalMFA(ctx, rec); err != nil {
		return "", "", err
	}
	return secret, auth.TOTPURI("MiniCloud", account, secret), nil
}

func (s *Service) ConfirmTOTP(ctx context.Context, tenantUID, principalUID, code string, now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.store.GetPrincipalMFA(ctx, principalUID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && rec.Confirmed) {
		return nil, ErrNotEnabled
	}
	if err != nil {
		return nil, err
	}
	secret, err := s.sec.Reveal(ctx, tenantUID, rec.TotpRef)
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	step, ok := auth.VerifyTOTP(string(secret), code, now, 30, 1, 0)
	if !ok {
		return nil, ErrInvalidCode
	}
	recovery, err := auth.GenerateRecoveryCodes(10)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(recovery))
	for _, c := range recovery {
		hashes = append(hashes, auth.HashRecoveryCode(c))
	}
	rec.Confirmed = true
	rec.RecoveryHashes = hashes
	rec.LastUsedStep = step
	rec.UpdatedAt = now
	if err := s.store.SavePrincipalMFA(ctx, rec); err != nil {
		return nil, err
	}
	return recovery, nil
}

func (s *Service) Verify(ctx context.Context, tenantUID, principalUID, code string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verifyLocked(ctx, tenantUID, principalUID, code, now)
}

// verifyLocked checks and consumes a TOTP step or recovery code. Callers must
// hold s.mu so two concurrent requests cannot replay the same factor.
func (s *Service) verifyLocked(ctx context.Context, tenantUID, principalUID, code string, now time.Time) (bool, error) {
	rec, err := s.store.GetPrincipalMFA(ctx, principalUID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !rec.Confirmed) {
		return false, ErrNotEnabled
	}
	if err != nil {
		return false, err
	}
	secret, err := s.sec.Reveal(ctx, tenantUID, rec.TotpRef)
	if err != nil {
		return false, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if step, ok := auth.VerifyTOTP(string(secret), code, now, 30, 1, rec.LastUsedStep); ok {
		rec.LastUsedStep = step
		rec.UpdatedAt = now
		if err := s.store.SavePrincipalMFA(ctx, rec); err != nil {
			return false, err
		}
		return true, nil
	}
	if remaining, ok := auth.ConsumeRecoveryHash(rec.RecoveryHashes, code); ok {
		rec.RecoveryHashes = remaining
		rec.UpdatedAt = now
		if err := s.store.SavePrincipalMFA(ctx, rec); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, ErrInvalidCode
}

func (s *Service) RegenerateRecoveryCodes(ctx context.Context, tenantUID, principalUID, code string, now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok, err := s.verifyLocked(ctx, tenantUID, principalUID, code, now); err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return nil, ErrInvalidCode
	}
	rec, err := s.store.GetPrincipalMFA(ctx, principalUID)
	if err != nil {
		return nil, err
	}
	recovery, err := auth.GenerateRecoveryCodes(10)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(recovery))
	for _, c := range recovery {
		hashes = append(hashes, auth.HashRecoveryCode(c))
	}
	rec.RecoveryHashes = hashes
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rec.UpdatedAt = now
	if err := s.store.SavePrincipalMFA(ctx, rec); err != nil {
		return nil, err
	}
	return recovery, nil
}

func (s *Service) Disable(ctx context.Context, tenantUID, principalUID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := secretRef(principalUID)
	if err := s.sec.Delete(ctx, tenantUID, ref); err != nil {
		return fmt.Errorf("delete totp secret: %w", err)
	}
	if err := s.store.DeletePrincipalMFA(ctx, principalUID); err != nil {
		return err
	}
	_, _ = s.store.RotateSecurityStamp(ctx, principalUID)
	return nil
}
