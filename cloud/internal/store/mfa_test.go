package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestMFAStateAndSecurityStampRotation(t *testing.T) {
	ctx := context.Background()
	st, err := Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	ten := domain.Tenant{UID: "t1", Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "alice", "alice@example.test", "Alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPrincipalMFA(ctx, user.UID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing mfa err=%v", err)
	}
	rec := domain.PrincipalMFA{PrincipalUID: user.UID, TotpRef: "mfa://x/totp", Confirmed: false, RecoveryHashes: []string{"h1", "h2"}}
	if err := st.SavePrincipalMFA(ctx, rec); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPrincipalMFA(ctx, user.UID)
	if err != nil || got.TotpRef != rec.TotpRef || got.Confirmed || got.RecoveryCodesRemaining != 2 || len(got.RecoveryHashes) != 2 {
		t.Fatalf("mfa=%+v err=%v", got, err)
	}
	rec.Confirmed = true
	rec.RecoveryHashes = []string{"h2"}
	rec.LastUsedStep = 42
	if err := st.SavePrincipalMFA(ctx, rec); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetPrincipalMFA(ctx, user.UID)
	if !got.Confirmed || got.RecoveryCodesRemaining != 1 || got.LastUsedStep != 42 {
		t.Fatalf("updated mfa=%+v", got)
	}
	if err := st.DeletePrincipalMFA(ctx, user.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPrincipalMFA(ctx, user.UID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted mfa err=%v", err)
	}
	stamp1, err := st.RotateSecurityStamp(ctx, user.UID)
	if err != nil || stamp1 == "" {
		t.Fatalf("stamp1=%q err=%v", stamp1, err)
	}
	updated, _ := st.GetPrincipal(ctx, user.UID)
	if updated.SecurityStamp != stamp1 {
		t.Fatalf("principal stamp=%q want %q", updated.SecurityStamp, stamp1)
	}
	stamp2, err := st.RotateSecurityStamp(ctx, user.UID)
	if err != nil || stamp2 == "" || stamp2 == stamp1 {
		t.Fatalf("stamp2=%q err=%v", stamp2, err)
	}
}
