package mfa

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
	"github.com/philipota/arp-homelab/cloud/internal/store"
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
