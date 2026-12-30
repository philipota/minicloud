package mfa

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func newMFATest(t *testing.T) (*Service, *store.Store, *secrets.Service, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	mfaSvc := NewService(st, sec)
	ten := domain.Tenant{UID: "t1", Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "alice", "alice@example.test", "Alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	return mfaSvc, st, sec, user.UID
}

func TestTOTPEnrollmentVerifyRecoveryRotateAndDisable(t *testing.T) {
	ctx := context.Background()
	svc, st, sec, uid := newMFATest(t)
	status, err := svc.Status(ctx, "t1", uid)
	if err != nil || status.Confirmed || status.RecoveryCodesRemaining != 0 {
		t.Fatalf("initial status=%+v err=%v", status, err)
	}
	secret, uri, err := svc.SetupTOTP(ctx, "t1", uid, "alice@example.test")
	if err != nil || secret == "" || uri == "" {
		t.Fatalf("setup secret=%q uri=%q err=%v", secret, uri, err)
	}
	status, _ = svc.Status(ctx, "t1", uid)
	if status.Confirmed {
		t.Fatalf("pending status confirmed: %+v", status)
	}
	if _, err := svc.ConfirmTOTP(ctx, "t1", uid, "000000", time.Unix(120, 0).UTC()); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("wrong code err=%v", err)
	}
	code, _, _ := totpCodeForTest(secret, time.Unix(120, 0).UTC())
	codes, err := svc.ConfirmTOTP(ctx, "t1", uid, code, time.Unix(120, 0).UTC())
	if err != nil || len(codes) != 10 {
		t.Fatalf("confirm codes=%d err=%v", len(codes), err)
	}
	status, _ = svc.Status(ctx, "t1", uid)
	if !status.Confirmed || status.RecoveryCodesRemaining != 10 {
		t.Fatalf("confirmed status=%+v", status)
	}
	// Replay of the same TOTP timestep is rejected.
	if ok, err := svc.Verify(ctx, "t1", uid, code, time.Unix(120, 0).UTC()); err == nil || ok {
		t.Fatalf("replayed totp accepted ok=%v err=%v", ok, err)
	}
	// Next timestep works.
	code2, _, _ := totpCodeForTest(secret, time.Unix(150, 0).UTC())
	if ok, err := svc.Verify(ctx, "t1", uid, code2, time.Unix(150, 0).UTC()); err != nil || !ok {
		t.Fatalf("next totp ok=%v err=%v", ok, err)
	}
	// Recovery code works once and does not expire.
	if ok, err := svc.Verify(ctx, "t1", uid, codes[0], time.Unix(150, 0).UTC()); err != nil || !ok {
		t.Fatalf("recovery ok=%v err=%v", ok, err)
	}
	if ok, _ := svc.Verify(ctx, "t1", uid, codes[0], time.Unix(150, 0).UTC()); ok {
		t.Fatal("recovery code reused")
	}
	status, _ = svc.Status(ctx, "t1", uid)
	if status.RecoveryCodesRemaining != 9 {
		t.Fatalf("remaining=%d", status.RecoveryCodesRemaining)
	}
	// Regenerate recovery codes after a valid TOTP.
	code3, _, _ := totpCodeForTest(secret, time.Unix(180, 0).UTC())
	newCodes, err := svc.RegenerateRecoveryCodes(ctx, "t1", uid, code3, time.Unix(180, 0).UTC())
	if err != nil || len(newCodes) != 10 {
		t.Fatalf("regen=%d err=%v", len(newCodes), err)
	}
	status, _ = svc.Status(ctx, "t1", uid)
	if status.RecoveryCodesRemaining != 10 {
		t.Fatalf("after regen remaining=%d", status.RecoveryCodesRemaining)
	}
	if err := svc.Disable(ctx, "t1", uid); err != nil {
		t.Fatal(err)
	}
	status, _ = svc.Status(ctx, "t1", uid)
	if status.Confirmed {
		t.Fatalf("disabled status=%+v", status)
	}
	if _, err := sec.Reveal(ctx, "t1", "mfa://"+uid+"/totp"); err == nil {
		t.Fatal("totp secret survived disable")
	}
	// Security stamp rotated on disable/reset.
	p, _ := st.GetPrincipal(ctx, uid)
	if p.SecurityStamp == "" {
		t.Fatal("security stamp not rotated")
	}
	pending := domain.PrincipalMFA{PrincipalUID: uid, TotpRef: "mfa://x/totp"}
	_ = pending
	_ = st
}

func totpCodeForTest(secret string, at time.Time) (string, int64, error) {
	return auth.TOTPCodeAt(secret, at, 6, 30, 1)
}

func TestPendingTOTPSetupExpiryRejectsConfirmation(t *testing.T) {
	ctx := context.Background()
	svc, st, _, _ := newMFATest(t)
	u, err := st.UpsertUserBySubject(ctx, "t1", "carol", "carol@example.test", "Carol", nil)
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := svc.SetupTOTP(ctx, "t1", u.UID, "carol@example.test")
	if err != nil {
		t.Fatal(err)
	}
	// A valid code is rejected once the pending setup window has elapsed.
	expired := time.Now().UTC().Add(pendingSetupTTL + time.Minute)
	code, _, _ := totpCodeForTest(secret, expired)
	if _, err := svc.ConfirmTOTP(ctx, "t1", u.UID, code, expired); !errors.Is(err, ErrSetupExpired) {
		t.Fatalf("expired setup confirm err=%v, want ErrSetupExpired", err)
	}
	// A fresh setup re-arms the window and confirms successfully.
	secret2, _, err := svc.SetupTOTP(ctx, "t1", u.UID, "carol@example.test")
	if err != nil {
		t.Fatal(err)
	}
	code2, _, _ := totpCodeForTest(secret2, time.Unix(120, 0).UTC())
	if _, err := svc.ConfirmTOTP(ctx, "t1", u.UID, code2, time.Unix(120, 0).UTC()); err != nil {
		t.Fatalf("fresh confirm err=%v", err)
	}
	status, _ := svc.Status(ctx, "t1", u.UID)
	if !status.Confirmed {
		t.Fatalf("fresh confirm did not enable MFA: %+v", status)
	}
}

func TestSetupTOTPDoesNotResetVerifyRateLimit(t *testing.T) {
	ctx := context.Background()
	svc, _, _, uid := newMFATest(t)
	secret, _, err := svc.SetupTOTP(ctx, "t1", uid, "alice@example.test")
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(600, 0).UTC()
	code, _, _ := totpCodeForTest(secret, base)
	if _, err := svc.ConfirmTOTP(ctx, "t1", uid, code, base); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxMFAAttempts; i++ {
		if ok, err := svc.Verify(ctx, "t1", uid, "000000", base); ok || !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("attempt %d ok=%v err=%v", i, ok, err)
		}
	}
	nextCode, _, _ := totpCodeForTest(secret, base.Add(30*time.Second))
	if ok, err := svc.Verify(ctx, "t1", uid, nextCode, base.Add(30*time.Second)); ok || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("locked valid code ok=%v err=%v", ok, err)
	}
	// Re-invoking setup must not clear the verify counter.
	if _, _, err := svc.SetupTOTP(ctx, "t1", uid, "alice@example.test"); !errors.Is(err, ErrAlreadyEnabled) {
		t.Fatalf("setup on confirmed user err=%v", err)
	}
	laterCode, _, _ := totpCodeForTest(secret, base.Add(60*time.Second))
	if ok, err := svc.Verify(ctx, "t1", uid, laterCode, base.Add(60*time.Second)); ok || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("verify rate limit reset by setup ok=%v err=%v", ok, err)
	}
}

func TestMFARateLimiterBlocksBruteForceAndResets(t *testing.T) {
	ctx := context.Background()
	svc, _, _, uid := newMFATest(t)
	secret, _, err := svc.SetupTOTP(ctx, "t1", uid, "alice@example.test")
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(600, 0).UTC()
	code, _, _ := totpCodeForTest(secret, base)
	if _, err := svc.ConfirmTOTP(ctx, "t1", uid, code, base); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxMFAAttempts; i++ {
		if ok, err := svc.Verify(ctx, "t1", uid, "000000", base); ok || !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("attempt %d ok=%v err=%v", i, ok, err)
		}
	}
	nextCode, _, _ := totpCodeForTest(secret, base.Add(30*time.Second))
	if ok, err := svc.Verify(ctx, "t1", uid, nextCode, base.Add(30*time.Second)); ok || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("locked valid code ok=%v err=%v", ok, err)
	}
	// After the window, a fresh valid code works again.
	later := base.Add(mfaAttemptWindow + 31*time.Second)
	laterCode, _, _ := totpCodeForTest(secret, later)
	if ok, err := svc.Verify(ctx, "t1", uid, laterCode, later); err != nil || !ok {
		t.Fatalf("after window ok=%v err=%v", ok, err)
	}
	// Confirm attempts are also rate limited independently.
	uid2, err := svc.store.UpsertUserBySubject(ctx, "t1", "bob", "bob@example.test", "Bob", nil)
	if err != nil {
		t.Fatal(err)
	}
	secret2, _, err := svc.SetupTOTP(ctx, "t1", uid2.UID, "bob@example.test")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxMFAAttempts; i++ {
		if _, err := svc.ConfirmTOTP(ctx, "t1", uid2.UID, "000000", base); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("confirm attempt %d err=%v", i, err)
		}
	}
	code2, _, _ := totpCodeForTest(secret2, base)
	if _, err := svc.ConfirmTOTP(ctx, "t1", uid2.UID, code2, base); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("confirm locked err=%v", err)
	}
}

func TestRegenerateRecoveryCodesInvalidatesOldCodes(t *testing.T) {
	ctx := context.Background()
	svc, _, _, uid := newMFATest(t)
	secret, _, err := svc.SetupTOTP(ctx, "t1", uid, "alice@example.test")
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(600, 0).UTC()
	code, _, _ := totpCodeForTest(secret, base)
	oldCodes, err := svc.ConfirmTOTP(ctx, "t1", uid, code, base)
	if err != nil || len(oldCodes) != 10 {
		t.Fatalf("confirm codes=%d err=%v", len(oldCodes), err)
	}
	// Regenerate with the next TOTP step; the active TOTP secret is untouched.
	code2, _, _ := totpCodeForTest(secret, base.Add(30*time.Second))
	newCodes, err := svc.RegenerateRecoveryCodes(ctx, "t1", uid, code2, base.Add(30*time.Second))
	if err != nil || len(newCodes) != 10 {
		t.Fatalf("regen codes=%d err=%v", len(newCodes), err)
	}
	// The old recovery codes are invalidated.
	if ok, err := svc.Verify(ctx, "t1", uid, oldCodes[0], base.Add(60*time.Second)); ok || !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("old recovery code accepted after regen ok=%v err=%v", ok, err)
	}
	// The new recovery codes still work and the TOTP secret is not expired.
	if ok, err := svc.Verify(ctx, "t1", uid, newCodes[0], base.Add(60*time.Second)); err != nil || !ok {
		t.Fatalf("new recovery code rejected ok=%v err=%v", ok, err)
	}
	code3, _, _ := totpCodeForTest(secret, base.Add(90*time.Second))
	if ok, err := svc.Verify(ctx, "t1", uid, code3, base.Add(90*time.Second)); err != nil || !ok {
		t.Fatalf("totp rejected after recovery regen ok=%v err=%v", ok, err)
	}
}
