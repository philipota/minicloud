package mfa

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

var (
	ErrNotEnabled     = errors.New("MFA non activée")
	ErrAlreadyEnabled = errors.New("MFA déjà activée")
	ErrInvalidCode    = errors.New("code MFA invalide")
	ErrRateLimited    = errors.New("trop de tentatives MFA")
	ErrSetupExpired   = errors.New("configuration MFA expirée")
)

const (
	maxMFAAttempts   = 5
	mfaAttemptWindow = 5 * time.Minute
	pendingSetupTTL  = 10 * time.Minute
)

type Service struct {
	store *store.Store
	sec   *secrets.Service
	mu    sync.Mutex
}

func NewService(st *store.Store, sec *secrets.Service) *Service {
	return &Service{store: st, sec: sec}
}

func (s *Service) blocked(ctx context.Context, scope, principalUID string, now time.Time) (bool, error) {
	state, err := s.store.GetRateLimitState(ctx, "mfa:"+scope, principalUID, now, mfaAttemptWindow)
	if err != nil {
		return false, err
	}
	return state.Blocked(now), nil
}

func (s *Service) recordFailure(ctx context.Context, scope, principalUID string, now time.Time) error {
	_, err := s.store.RecordRateLimitFailure(ctx, "mfa:"+scope, principalUID, now, mfaAttemptWindow, maxMFAAttempts)
	return err
}

func (s *Service) resetAttempts(ctx context.Context, scope, principalUID string) error {
	return s.store.ResetRateLimit(ctx, "mfa:"+scope, principalUID)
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
	// Only the confirm counter is cleared when a fresh enrollment starts. The
	// verify counter guards the login/disable path and must never be reset by a
	// re-enrollment attempt, otherwise an attacker could defeat TOTP rate
	// limiting by re-invoking setup.
	_ = s.resetAttempts(ctx, "confirm", principalUID)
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
	rec := domain.PrincipalMFA{PrincipalUID: principalUID, TotpRef: ref, Confirmed: false, RecoveryHashes: []string{}, ExpiresAt: now.Add(pendingSetupTTL), CreatedAt: now, UpdatedAt: now}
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
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !rec.ExpiresAt.IsZero() && now.After(rec.ExpiresAt) {
		return nil, ErrSetupExpired
	}
	blocked, err := s.blocked(ctx, "confirm", principalUID, now)
	if err != nil {
		return nil, err
	}
	if blocked {
		return nil, ErrRateLimited
	}
	secret, err := s.sec.Reveal(ctx, tenantUID, rec.TotpRef)
	if err != nil {
		return nil, err
	}
	step, ok := auth.VerifyTOTP(string(secret), code, now, 30, 1, 0)
	if !ok {
		_ = s.recordFailure(ctx, "confirm", principalUID, now)
		return nil, ErrInvalidCode
	}
	_ = s.resetAttempts(ctx, "confirm", principalUID)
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
	rec.ExpiresAt = time.Time{}
	rec.UpdatedAt = now
	if rec.Revision > 0 {
		if err := s.store.UpdatePrincipalMFAIfRevision(ctx, rec, rec.Revision); err != nil {
			if errors.Is(err, store.ErrStaleGeneration) {
				return nil, ErrInvalidCode
			}
			return nil, err
		}
	} else if err := s.store.SavePrincipalMFA(ctx, rec); err != nil {
		return nil, err
	}
	return recovery, nil
}

func (s *Service) Verify(ctx context.Context, tenantUID, principalUID, code string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verifyLocked(ctx, tenantUID, principalUID, code, now)
}

// verifyLocked checks and consumes a TOTP step or recovery code. Local mutex
// serializes requests in-process and the DB revision CAS protects replay
// across multiple MiniCloud instances.
func (s *Service) verifyLocked(ctx context.Context, tenantUID, principalUID, code string, now time.Time) (bool, error) {
	rec, err := s.store.GetPrincipalMFA(ctx, principalUID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !rec.Confirmed) {
		return false, ErrNotEnabled
	}
	if err != nil {
		return false, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	blocked, err := s.blocked(ctx, "verify", principalUID, now)
	if err != nil {
		return false, err
	}
	if blocked {
		return false, ErrRateLimited
	}
	secret, err := s.sec.Reveal(ctx, tenantUID, rec.TotpRef)
	if err != nil {
		return false, err
	}
	if step, ok := auth.VerifyTOTP(string(secret), code, now, 30, 1, rec.LastUsedStep); ok {
		next := rec
		next.LastUsedStep = step
		next.UpdatedAt = now
		if err := s.store.UpdatePrincipalMFAIfRevision(ctx, next, rec.Revision); err != nil {
			if errors.Is(err, store.ErrStaleGeneration) {
				return false, ErrInvalidCode
			}
			return false, err
		}
		_ = s.resetAttempts(ctx, "verify", principalUID)
		return true, nil
	}
	if remaining, ok := auth.ConsumeRecoveryHash(rec.RecoveryHashes, code); ok {
		next := rec
		next.RecoveryHashes = remaining
		next.UpdatedAt = now
		if err := s.store.UpdatePrincipalMFAIfRevision(ctx, next, rec.Revision); err != nil {
			if errors.Is(err, store.ErrStaleGeneration) {
				return false, ErrInvalidCode
			}
			return false, err
		}
		_ = s.resetAttempts(ctx, "verify", principalUID)
		return true, nil
	}
	_ = s.recordFailure(ctx, "verify", principalUID, now)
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
	recovery, err := auth.GenerateRecoveryCodes(10)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(recovery))
	for _, c := range recovery {
		hashes = append(hashes, auth.HashRecoveryCode(c))
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	for attempt := 0; attempt < 3; attempt++ {
		rec, gerr := s.store.GetPrincipalMFA(ctx, principalUID)
		if gerr != nil {
			return nil, gerr
		}
		rec.RecoveryHashes = hashes
		rec.UpdatedAt = now
		uerr := s.store.UpdatePrincipalMFAIfRevision(ctx, rec, rec.Revision)
		if uerr == nil {
			return recovery, nil
		}
		if !errors.Is(uerr, store.ErrStaleGeneration) {
			return nil, uerr
		}
	}
	return nil, store.ErrConflict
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
	_ = s.resetAttempts(ctx, "confirm", principalUID)
	_ = s.resetAttempts(ctx, "verify", principalUID)
	if _, err := s.store.RotateSecurityStamp(ctx, principalUID); err != nil {
		return err
	}
	return nil
}
