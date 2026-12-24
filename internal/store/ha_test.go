package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func TestLogicalBackupRoundTripSQLite(t *testing.T) {
	ctx := context.Background()
	src := openTest(t)
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	if err := src.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := src.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := src.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	ru, _ := domain.NewUID()
	if err := src.CreateResource(ctx, domain.Resource{UID: ru, ID: "acme/prod/data/db/postgresql/orders", Name: "orders", Provider: "db", Type: "postgresql", APIVersion: "v1", Tenant: "acme", TenantUID: tu, Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`)}); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveSetting(ctx, domain.Setting{Section: "test", Value: []byte(`{"a":1}`), UpdatedBy: "u"}); err != nil {
		t.Fatal(err)
	}
	if err := src.PutAuthFlow(ctx, "k", "raw", []byte(`{"x":1}`), time.Now().UTC().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "logical.json")
	if err := src.ExportLogicalFile(ctx, dest); err != nil {
		t.Fatal(err)
	}
	dst := openTest(t)
	if err := dst.ImportLogicalFile(ctx, dest); err != nil {
		t.Fatal(err)
	}
	got, err := dst.GetResource(ctx, ru)
	if err != nil || got.Name != "orders" || !strings.Contains(string(got.Spec), "storageGb") {
		t.Fatalf("resource=%+v err=%v", got, err)
	}
	st, err := dst.GetSetting(ctx, "test")
	if err != nil || !strings.Contains(string(st.Value), `"a"`) {
		t.Fatalf("setting=%+v err=%v", st, err)
	}
	ten, err := dst.GetTenant(ctx, tu)
	if err != nil || ten.Name != "acme" {
		t.Fatalf("tenant=%+v err=%v", ten, err)
	}
	if _, err := dst.ConsumeAuthFlow(ctx, "k", "raw"); err != nil {
		t.Fatal(err)
	}
}

func TestOperationClaimAtomicAcrossProcesses(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	a, _ := Open("file:" + path)
	defer a.Close()
	b, _ := Open("file:" + path)
	defer b.Close()
	_ = a.Migrate(ctx)
	_ = b.Migrate(ctx)
	uid, _ := domain.NewUID()
	op := domain.Operation{UID: uid, Kind: "Create", Status: domain.OpPending, Actor: "u", CreatedAt: time.Now().UTC()}
	if err := a.CreateOperation(ctx, op); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	okA, errA := a.ClaimOperation(ctx, uid, "node-a", time.Minute, now)
	okB, errB := b.ClaimOperation(ctx, uid, "node-b", time.Minute, now)
	if errA != nil || errB != nil || !okA || okB {
		t.Fatalf("claim a=%v/%v b=%v/%v", okA, errA, okB, errB)
	}
	okB, err := b.ClaimOperation(ctx, uid, "node-b", time.Minute, now.Add(2*time.Minute))
	if err != nil || !okB {
		t.Fatalf("stale claim=%v err=%v", okB, err)
	}
}

func TestSetupTokenSingleUseAcrossProcesses(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	a, _ := Open("file:" + path)
	defer a.Close()
	b, _ := Open("file:" + path)
	defer b.Close()
	_ = a.Migrate(ctx)
	_ = b.Migrate(ctx)
	if err := a.EnsureSetupToken(ctx, "secret-token", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	okA, errA := a.ConsumeSetupToken(ctx, "secret-token", time.Now().UTC())
	okB, errB := b.ConsumeSetupToken(ctx, "secret-token", time.Now().UTC())
	if errA != nil || errB != nil || !okA || okB {
		t.Fatalf("setup a=%v/%v b=%v/%v", okA, errA, okB, errB)
	}
}

func TestSetupTokenSingletonAndAtomicCompleteSetup(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	a, _ := Open("file:" + path)
	defer a.Close()
	b, _ := Open("file:" + path)
	defer b.Close()
	_ = a.Migrate(ctx)
	_ = b.Migrate(ctx)
	if err := a.EnsureSetupToken(ctx, "token-a", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := b.EnsureSetupToken(ctx, "token-b", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	exists, active, matchesA, err := b.SetupTokenStatus(ctx, "token-a")
	if err != nil || !exists || !active || !matchesA {
		t.Fatalf("status A=%v/%v/%v err=%v", exists, active, matchesA, err)
	}
	if _, _, matchesB, _ := b.SetupTokenStatus(ctx, "token-b"); matchesB {
		t.Fatal("second token must not exist")
	}
	now := time.Now().UTC()
	tenantUID, _ := domain.NewUID()
	adminUID, _ := domain.NewUID()
	spUID, _ := domain.NewUID()
	in := CompleteSetupInput{
		Token:            "token-a",
		Tenant:           domain.Tenant{UID: tenantUID, Name: "acme"},
		Admin:            domain.Principal{UID: adminUID, Kind: "user", TenantUID: tenantUID, Subject: "admin", Email: "admin@example.test", Name: "admin"},
		ServicePrincipal: domain.Principal{UID: spUID, Kind: "service_principal", TenantUID: tenantUID, Name: "bootstrap-admin", SecretHash: "hash"},
		Now:              now,
	}
	bad := in
	bad.Token = "wrong"
	if _, err := a.CompleteSetup(ctx, bad); err != ErrNotFound {
		t.Fatalf("bad token err=%v", err)
	}
	if active, _ := a.HasActiveSetupToken(ctx); !active {
		t.Fatal("bad token must not consume token")
	}
	sub, err := b.CompleteSetup(ctx, in)
	if err != nil || sub.Name != "default" {
		t.Fatalf("complete setup sub=%+v err=%v", sub, err)
	}
	if active, _ := a.HasActiveSetupToken(ctx); active {
		t.Fatal("token still active after setup")
	}
	if _, err := a.CompleteSetup(ctx, in); err != ErrNotFound {
		t.Fatalf("replay err=%v", err)
	}
	if _, err := a.GetPrincipal(ctx, adminUID); err != nil {
		t.Fatalf("admin missing: %v", err)
	}
	if _, err := a.GetOAuthClient(ctx, tenantUID, "minicloud-portal"); err != nil {
		t.Fatalf("portal client missing: %v", err)
	}
}

func TestOperationOwnedTransitionsAndRecovery(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC()
	uid, _ := domain.NewUID()
	if err := st.CreateOperation(ctx, domain.Operation{UID: uid, Kind: "Action:test", Status: domain.OpRunning, Actor: "u", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	claimable, err := st.ListClaimableOperations(ctx, now)
	if err != nil || len(claimable) != 1 {
		t.Fatalf("claimable=%d err=%v", len(claimable), err)
	}
	ok, err := st.ClaimOperation(ctx, uid, "worker-a", time.Minute, now)
	if err != nil || !ok {
		t.Fatalf("claim nil-lease ok=%v err=%v", ok, err)
	}
	if err := st.UpdateOperationStatusForOwner(ctx, uid, "worker-b", domain.OpRunning, 20, "", now); err != ErrConflict {
		t.Fatalf("foreign owner transition err=%v", err)
	}
	if err := st.UpdateOperationStatusForOwner(ctx, uid, "worker-a", domain.OpSucceeded, 100, "", now); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateOperationStatusForOwner(ctx, uid, "worker-a", domain.OpFailed, 100, "late", now); err != ErrConflict {
		t.Fatalf("terminal overwrite err=%v", err)
	}
}

func TestUpdateSettingIfVersionConflict(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	if err := st.UpdateSettingIfVersion(ctx, domain.Setting{Section: "s", Value: []byte(`{"v":1}`), UpdatedBy: "a"}, 0); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettingIfVersion(ctx, domain.Setting{Section: "s", Value: []byte(`{"v":2}`), UpdatedBy: "a"}, 0); err != ErrStaleGeneration {
		t.Fatalf("duplicate create err=%v", err)
	}
	if err := st.UpdateSettingIfVersion(ctx, domain.Setting{Section: "s", Value: []byte(`{"v":2}`), UpdatedBy: "a"}, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettingIfVersion(ctx, domain.Setting{Section: "s", Value: []byte(`{"v":3}`), UpdatedBy: "b"}, 1); err != ErrStaleGeneration {
		t.Fatalf("stale update err=%v", err)
	}
	got, _ := st.GetSetting(ctx, "s")
	if got.Version != 2 || !strings.Contains(string(got.Value), `"v":2`) {
		t.Fatalf("setting=%+v", got)
	}
}

func TestPruneEphemeralPurgesExpiredTokensAndRefreshTokens(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC()
	tu, _ := domain.NewUID()
	old := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	if err := st.CreateToken(ctx, domain.Token{UID: "tok-old", PrincipalUID: "p", TokenHash: "h-old", ExpiresAt: old, CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateToken(ctx, domain.Token{UID: "tok-new", PrincipalUID: "p", TokenHash: "h-new", ExpiresAt: future, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOAuthRefreshToken(ctx, domain.OAuthRefreshToken{TokenHash: "rt-old", TenantUID: tu, PrincipalUID: "p", ClientID: "c", Scopes: []string{"openid"}, ExpiresAt: old, CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOAuthRefreshToken(ctx, domain.OAuthRefreshToken{TokenHash: "rt-new", TenantUID: tu, PrincipalUID: "p", ClientID: "c", Scopes: []string{"openid"}, ExpiresAt: future, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.PruneEphemeral(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetTokenByHash(ctx, "h-old"); err == nil {
		t.Fatal("expired token not purged")
	}
	if _, err := st.GetTokenByHash(ctx, "h-new"); err != nil {
		t.Fatalf("valid token purged: %v", err)
	}
	if _, err := st.GetOAuthRefreshToken(ctx, "rt-old"); err == nil {
		t.Fatal("expired refresh token not purged")
	}
	if _, err := st.GetOAuthRefreshToken(ctx, "rt-new"); err != nil {
		t.Fatalf("valid refresh token purged: %v", err)
	}
}
