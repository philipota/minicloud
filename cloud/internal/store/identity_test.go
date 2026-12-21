package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestIdentityTokensSettingsSecrets(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	u1, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-1", "a@example.test", "Alice", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-1", "b@example.test", "Alice B", []string{"users"})
	if err != nil {
		t.Fatal(err)
	}
	if u1.UID != u2.UID || u2.Email != "b@example.test" {
		t.Fatalf("upsert=%+v %+v", u1, u2)
	}
	if _, err := st.GetPrincipalBySubject(ctx, ten.UID, "sub-1"); err != nil {
		t.Fatal(err)
	}
	spUid := mustUID(t, "sp")
	sp := domain.Principal{UID: spUid, Kind: "service_principal", TenantUID: ten.UID, Name: "ci", SecretHash: "hash"}
	if err := st.CreateServicePrincipal(ctx, sp); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateServicePrincipal(ctx, domain.Principal{UID: mustUID(t, "sp"), Kind: "service_principal", TenantUID: ten.UID, Name: "ci"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("sp dup err=%v", err)
	}
	if err := st.UpdatePrincipalSecretHash(ctx, spUid, "hash2"); err != nil {
		t.Fatal(err)
	}
	raUid := mustUID(t, "ra")
	ra := domain.RoleAssignment{UID: raUid, PrincipalUID: u1.UID, Role: "reader", ScopeType: "tenant", ScopeUID: ten.UID, TenantUID: ten.UID}
	if err := st.CreateRoleAssignment(ctx, ra); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: mustUID(t, "ra"), PrincipalUID: u1.UID, Role: "reader", ScopeType: "tenant", ScopeUID: ten.UID, TenantUID: ten.UID}); !errors.Is(err, ErrConflict) {
		t.Fatalf("ra dup err=%v", err)
	}
	ras, err := st.ListRoleAssignmentsFor(ctx, u1.UID)
	if err != nil || len(ras) != 1 {
		t.Fatalf("ras=%+v err=%v", ras, err)
	}
	if err := st.DeleteRoleAssignment(ctx, raUid); err != nil {
		t.Fatal(err)
	}
	tokUid := mustUID(t, "tok")
	tok := domain.Token{UID: tokUid, PrincipalUID: spUid, TokenHash: "h1", ExpiresAt: nowUTC().Add(3600 * 1e9)}
	if err := st.CreateToken(ctx, tok); err != nil {
		t.Fatal(err)
	}
	gotTok, err := st.GetTokenByHash(ctx, "h1")
	if err != nil || gotTok.UID != tokUid {
		t.Fatalf("tok=%+v err=%v", gotTok, err)
	}
	if err := st.TouchToken(ctx, tokUid); err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeToken(ctx, tokUid); err != nil {
		t.Fatal(err)
	}
	gotTok, _ = st.GetTokenByHash(ctx, "h1")
	if gotTok.RevokedAt == nil {
		t.Fatalf("not revoked: %+v", gotTok)
	}
	sec := domain.Setting{Section: "identity", Value: json.RawMessage(`{"issuer":"https://auth.example"}`), UpdatedBy: "u1"}
	if err := st.SaveSetting(ctx, sec); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSetting(ctx, domain.Setting{Section: "identity", Value: json.RawMessage(`{"issuer":"https://auth2.example"}`), UpdatedBy: "u2"}); err != nil {
		t.Fatal(err)
	}
	set, err := st.GetSetting(ctx, "identity")
	if err != nil || set.Version != 2 {
		t.Fatalf("setting=%+v err=%v", set, err)
	}
	secUid := mustUID(t, "sec")
	secret := domain.Secret{UID: secUid, TenantUID: ten.UID, ScopeUID: "orders", Ref: "secret://orders/password", Ciphertext: []byte("c1"), Nonce: []byte("n1")}
	if err := st.CreateSecret(ctx, secret); err != nil {
		t.Fatal(err)
	}
	gotSec, err := st.GetSecret(ctx, "secret://orders/password")
	if err != nil || gotSec.Version != 1 {
		t.Fatalf("secret=%+v err=%v", gotSec, err)
	}
	rot, err := st.RotateSecret(ctx, "secret://orders/password", []byte("c2"), []byte("n2"))
	if err != nil || rot.Version != 2 {
		t.Fatalf("rot=%+v err=%v", rot, err)
	}
}
