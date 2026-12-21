package auth

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func setup(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestHashAndTokensAndServicePrincipal(t *testing.T) {
	ctx := context.Background()
	st := setup(t)
	hash, err := HashSecret("s3cret")
	if err != nil || !VerifySecret(hash, "s3cret") || VerifySecret(hash, "wrong") {
		t.Fatalf("hash=%q err=%v", hash, err)
	}
	tu, _ := domain.NewUID("tnt")
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	clientID, secret, spHash, err := NewServicePrincipalSecret()
	if err != nil || !VerifySecret(spHash, secret) {
		t.Fatal(err)
	}
	sp := domain.Principal{UID: clientID, Kind: "service_principal", TenantUID: tu, Name: "ci", SecretHash: spHash}
	if err := st.CreateServicePrincipal(ctx, sp); err != nil {
		t.Fatal(err)
	}
	tokSvc := NewTokenService(st)
	raw, tok, err := tokSvc.Generate(ctx, clientID, time.Hour)
	if err != nil || raw == "" || tok.UID == "" {
		t.Fatalf("gen=%q %+v err=%v", raw, tok, err)
	}
	p, err := tokSvc.Authenticate(ctx, raw)
	if err != nil || p.UID != clientID || p.Kind != "service_principal" {
		t.Fatalf("auth=%+v err=%v", p, err)
	}
	if err := tokSvc.Revoke(ctx, tok.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := tokSvc.Authenticate(ctx, raw); err == nil {
		t.Fatal("revoked token accepted")
	}
	req, _ := http.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	empty := &Chain{}
	if _, err := empty.Authenticate(ctx, req); err == nil {
		t.Fatal("chain accepted without authenticators")
	}
	if _, err := AuthenticateServicePrincipal(ctx, st, clientID, "wrong"); err == nil {
		t.Fatal("wrong sp secret accepted")
	}
	if _, err := AuthenticateServicePrincipal(ctx, st, clientID, secret); err != nil {
		t.Fatalf("sp auth err=%v", err)
	}
}
