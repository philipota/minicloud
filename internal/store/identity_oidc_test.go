package store

import (
	"context"
	"errors"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestExternalOIDCIdentityIsScopedByTenantAndIssuer(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	t1, _ := domain.NewUID()
	t2, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: t1, Name: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: t2, Name: "two"}); err != nil {
		t.Fatal(err)
	}
	u1, err := st.CreateExternalUser(ctx, t1, "https://issuer-a.example", "sub-1", "u1@example.test", "U1", nil)
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.CreateExternalUser(ctx, t2, "https://issuer-a.example", "sub-1", "u2@example.test", "U2", nil)
	if err != nil {
		t.Fatal(err)
	}
	u3, err := st.CreateExternalUser(ctx, t1, "https://issuer-b.example", "sub-1", "u3@example.test", "U3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if u1.UID == u2.UID || u1.UID == u3.UID || u2.UID == u3.UID {
		t.Fatalf("external identities collided: %s %s %s", u1.UID, u2.UID, u3.UID)
	}
	got, err := st.FindUserByExternalIdentity(ctx, t1, "https://issuer-a.example", "sub-1")
	if err != nil || got.UID != u1.UID {
		t.Fatalf("lookup tenant/issuer mismatch: %+v err=%v", got, err)
	}
	if _, err := st.FindUserByExternalIdentity(ctx, t2, "https://issuer-b.example", "sub-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unexpected cross-tenant/issuer match: %v", err)
	}
	if _, err := st.CreateExternalUser(ctx, t1, "https://issuer-a.example", "sub-1", "dup@example.test", "Dup", nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate external identity accepted: %v", err)
	}
	if _, err := st.LinkExternalIdentity(ctx, t1, u1.UID, "https://issuer-b.example", "sub-1", nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("external identity rebound to another issuer: %v", err)
	}
}

func TestLegacyOIDCLookupIgnoresPasswordUsers(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: ten, Name: "one"}); err != nil {
		t.Fatal(err)
	}
	local, err := st.UpsertUserBySubject(ctx, ten, "same-sub", "local@example.test", "Local", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdatePrincipalSecretHash(ctx, local.UID, "password-hash"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.FindLegacyExternalUserBySubject(ctx, ten, "same-sub"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("local password user matched as legacy federated identity: %v", err)
	}
}
