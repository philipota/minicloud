package store

import (
	"context"
	"testing"
)

func TestEnsureMeetClientUpdatesRedirectAndIsProtected(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	first, err := st.EnsureMeetClient(ctx, ten.UID, "https://minicloud.example.test/auth/meet/callback")
	if err != nil {
		t.Fatal(err)
	}
	if first.ClientID != MeetManagedClientID || !first.Public || !first.Trusted || len(first.RedirectURIs) != 1 ||
		first.RedirectURIs[0] != "https://minicloud.example.test/auth/meet/callback" {
		t.Fatalf("meet client=%+v", first)
	}
	second, err := st.EnsureMeetClient(ctx, ten.UID, "https://other.example.test/auth/meet/callback")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.RedirectURIs) != 1 || second.RedirectURIs[0] != "https://other.example.test/auth/meet/callback" {
		t.Fatalf("updated redirect=%v", second.RedirectURIs)
	}
	if err := st.DeleteOAuthClient(ctx, ten.UID, MeetManagedClientID); err != ErrConflict {
		t.Fatalf("managed meet client delete=%v want conflict", err)
	}
}
