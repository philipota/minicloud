package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
)

// sqlLeaseResource builds a PostgreSQL resource with a single lease-mode or
// static-mode user for the credential-mode reconcile tests.
func sqlLeaseResource(t *testing.T, rsvc *resources.Service, ten domain.Tenant, credentialMode string) (*sqlProvider, *fakeSQLAdmin, domain.Resource) {
	t.Helper()
	provRaw, ok := rsvc.Provider("sql", "postgresql")
	if !ok {
		t.Fatal("sql/postgresql provider missing")
	}
	sqlProv, ok := provRaw.(*sqlProvider)
	if !ok {
		t.Fatalf("sql/postgresql provider=%T", provRaw)
	}
	fake := newFakeSQLAdmin()
	sqlProv.adminFactory = func(_ context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		return fake, nil
	}
	uid, _ := domain.NewUID()
	users := []map[string]any{{"name": "lease_user", "databases": []string{"orders"}, "privileges": "SELECT"}}
	if credentialMode != "" {
		users[0]["credentialMode"] = credentialMode
	}
	spec := map[string]any{
		"storageGb": 10,
		"databases": []map[string]any{{"name": "orders"}},
		"users":     users,
	}
	raw, _ := json.Marshal(spec)
	r := domain.Resource{UID: uid, Name: "orders", Provider: "sql", Type: "postgresql", TenantUID: ten.UID, Plan: "small", Spec: raw}
	return sqlProv, fake, r
}

func TestSQLProviderCredentialModeLeaseIssuesShortTTLThroughBroker(t *testing.T) {
	ctx := context.Background()
	_, rsvc, sec, _, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	sqlProv, fake, r := sqlLeaseResource(t, rsvc, ten, "lease")
	status, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-lease-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("lease apply status=%+v err=%v", status, err)
	}

	// The lease-mode user must not get a static generated secret ref.
	if refs["user-lease_user"] != "" {
		t.Fatalf("lease mode created a static secret ref: %v", refs)
	}
	managed := stringMapFromAny(out["sqlManagedLeases"])
	leaseUID := managed["lease_user"]
	if leaseUID == "" {
		t.Fatalf("lease UID not tracked in outputs: %v", out["sqlManagedLeases"])
	}

	// A single active lease with a short TTL bounded by MaxTTL must exist.
	leases, err := st.ListCredentialLeases(ctx, r.UID)
	if err != nil || len(leases) != 1 {
		t.Fatalf("leases=%+v err=%v", leases, err)
	}
	lease := leases[0]
	if lease.UID != leaseUID || lease.Username != "lease_user" || lease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("lease=%+v", lease)
	}
	if !lease.ExpiresAt.After(lease.CreatedAt) || lease.ExpiresAt.Sub(lease.CreatedAt) > 24*time.Hour {
		t.Fatalf("lease TTL not short: created=%v expires=%v", lease.CreatedAt, lease.ExpiresAt)
	}

	// The password was applied to the engine and matches the broker-stored value.
	applied := fake.users["lease_user"]
	if applied == "" {
		t.Fatalf("lease password not applied: %v", fake.users)
	}
	revealed, err := sec.Reveal(ctx, ten.UID, lease.SecretRef)
	if err != nil || string(revealed) != applied {
		t.Fatalf("revealed=%q err=%v want=%q", revealed, err, applied)
	}

	// No password may leak into outputs.
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), applied) {
		t.Fatalf("lease password leaked in outputs: %s", rawOut)
	}

	// Re-apply reuses the same lease without rotating the password.
	r.Outputs, r.SecretRefs = out, refs
	if _, out2, _, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-lease-2"}, r); err != nil {
		t.Fatalf("repeat lease apply: %v", err)
	} else if got := stringMapFromAny(out2["sqlManagedLeases"])["lease_user"]; got != leaseUID {
		t.Fatalf("repeat apply issued a new lease: %q", got)
	}
	leases, _ = st.ListCredentialLeases(ctx, r.UID)
	if len(leases) != 1 || fake.users["lease_user"] != applied {
		t.Fatalf("repeat apply rotated lease/password: leases=%d", len(leases))
	}
}

func TestSQLProviderCredentialModeStaticRemainsUnchanged(t *testing.T) {
	ctx := context.Background()
	_, rsvc, sec, _, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	sqlProv, fake, r := sqlLeaseResource(t, rsvc, ten, "static")
	status, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-static-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("static apply status=%+v err=%v", status, err)
	}
	if refs["user-lease_user"] == "" {
		t.Fatalf("static mode missing generated secret ref: %v", refs)
	}
	if leases, _ := st.ListCredentialLeases(ctx, r.UID); len(leases) != 0 {
		t.Fatalf("static mode created a lease: %+v", leases)
	}
	applied := fake.users["lease_user"]
	genPlain, err := sec.Reveal(ctx, ten.UID, refs["user-lease_user"])
	if err != nil || string(genPlain) != applied {
		t.Fatalf("static secret reveal err=%v match=%v", err, string(genPlain) == applied)
	}

	// Repeat apply keeps the static password stable.
	r.Outputs, r.SecretRefs = out, refs
	if _, _, refs2, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-static-2"}, r); err != nil {
		t.Fatalf("repeat static apply: %v", err)
	} else if refs2["user-lease_user"] != refs["user-lease_user"] {
		t.Fatalf("static password ref rotated: %v -> %v", refs["user-lease_user"], refs2["user-lease_user"])
	}
}

func TestSQLProviderCredentialModeRevokeDeletesLeaseAndSecret(t *testing.T) {
	ctx := context.Background()
	_, rsvc, sec, _, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	sqlProv, fake, r := sqlLeaseResource(t, rsvc, ten, "lease")
	_, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-revoke-1"}, r)
	if err != nil {
		t.Fatal(err)
	}
	leaseUID := stringMapFromAny(out["sqlManagedLeases"])["lease_user"]
	lease, err := st.GetCredentialLease(ctx, leaseUID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.users["lease_user"]; !ok {
		t.Fatal("lease user not applied")
	}

	// Removing the user revokes the lease and deletes its secret material.
	r.Outputs, r.SecretRefs = out, refs
	spec := map[string]any{
		"storageGb": 10,
		"databases": []map[string]any{{"name": "orders"}},
		"users":     []map[string]any{},
	}
	r.Spec, _ = json.Marshal(spec)
	if _, _, _, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-revoke-2"}, r); err != nil {
		t.Fatalf("removal apply: %v", err)
	}
	if _, exists := fake.users["lease_user"]; exists {
		t.Fatal("removed lease user still present in engine")
	}
	got, err := st.GetCredentialLease(ctx, leaseUID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("lease=%+v err=%v", got, err)
	}
	if _, err := sec.Reveal(ctx, ten.UID, lease.SecretRef); err == nil {
		t.Fatal("lease secret still present after revocation")
	}
}

func TestSQLProviderCredentialModeLeaseRejectsPasswordSecret(t *testing.T) {
	_, rsvc, _, _, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	provRaw, _ := rsvc.Provider("sql", "postgresql")
	sqlProv := provRaw.(*sqlProvider)
	spec := map[string]any{
		"storageGb": 10,
		"users":     []map[string]any{{"name": "app", "credentialMode": "lease", "passwordSecret": "vault-secret"}},
	}
	raw, _ := json.Marshal(spec)
	r := domain.Resource{UID: "res-lease-bad", Name: "db", Provider: "sql", Type: "postgresql", TenantUID: ten.UID, Plan: "small", Spec: raw}
	if _, _, _, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-bad"}, r); err == nil {
		t.Fatal("lease + passwordSecret accepted")
	}
}

func TestMessagingAndStorageRejectLeaseCredentialMode(t *testing.T) {
	// Messaging and storage cannot reconcile a short-lived broker lease directly;
	// their lease path is the MSI token gateway. "lease" must be rejected rather
	// than silently generating a long-lived app password.
	if _, _, _, _, err := parseMessagingSpec(json.RawMessage(`{"users":[{"name":"app","credentialMode":"lease"}]}`)); err == nil {
		t.Fatal("messaging accepted credentialMode lease")
	}
	if _, err := parseS3Spec(json.RawMessage(`{"credentialMode":"lease"}`)); err == nil {
		t.Fatal("storage accepted credentialMode lease")
	}
	// Unknown policies are rejected everywhere.
	if _, err := parseS3Spec(json.RawMessage(`{"credentialMode":"bogus"}`)); err == nil {
		t.Fatal("storage accepted invalid credentialMode")
	}
	if _, err := parseSQLSpec(json.RawMessage(`{"users":[{"name":"app","credentialMode":"bogus"}]}`)); err == nil {
		t.Fatal("sql accepted invalid credentialMode")
	}
}

func TestSQLProviderCredentialModeRotateSecretForceRotatesLease(t *testing.T) {
	ctx := context.Background()
	_, rsvc, sec, _, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	sqlProv, fake, r := sqlLeaseResource(t, rsvc, ten, "lease")
	_, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-rot-1"}, r)
	if err != nil {
		t.Fatal(err)
	}
	oldLeaseUID := stringMapFromAny(out["sqlManagedLeases"])["lease_user"]
	oldLease, err := st.GetCredentialLease(ctx, oldLeaseUID)
	if err != nil {
		t.Fatal(err)
	}
	oldPassword := fake.users["lease_user"]

	r.Outputs, r.SecretRefs = out, refs
	_, out2, _, err := sqlProv.ActionWithParams(ctx, domain.Operation{UID: "op-rot-2"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret: %v", err)
	}
	newLeaseUID := stringMapFromAny(out2["sqlManagedLeases"])["lease_user"]
	if newLeaseUID == "" || newLeaseUID == oldLeaseUID {
		t.Fatalf("rotate-secret did not issue a fresh lease: old=%q new=%q", oldLeaseUID, newLeaseUID)
	}
	// Old lease is revoked and its secret material deleted.
	oldGot, err := st.GetCredentialLease(ctx, oldLeaseUID)
	if err != nil || oldGot.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("old lease=%+v err=%v", oldGot, err)
	}
	if _, err := sec.Reveal(ctx, ten.UID, oldLease.SecretRef); err == nil {
		t.Fatal("old lease secret still present after rotation")
	}
	// A fresh short-lived credential was applied.
	newPassword := fake.users["lease_user"]
	if newPassword == "" || newPassword == oldPassword {
		t.Fatalf("rotate-secret did not change password: old=%q new=%q", oldPassword, newPassword)
	}
	newLease, err := st.GetCredentialLease(ctx, newLeaseUID)
	if err != nil || newLease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("new lease=%+v err=%v", newLease, err)
	}
	if revealed, err := sec.Reveal(ctx, ten.UID, newLease.SecretRef); err != nil || string(revealed) != newPassword {
		t.Fatalf("new lease secret mismatch err=%v", err)
	}
	rawOut, _ := json.Marshal(out2)
	if strings.Contains(string(rawOut), newPassword) {
		t.Fatalf("password leaked in rotate-secret outputs: %s", rawOut)
	}
}

func TestSQLProviderCredentialModeSwitchStaticToLease(t *testing.T) {
	ctx := context.Background()
	_, rsvc, sec, _, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	sqlProv, fake, r := sqlLeaseResource(t, rsvc, ten, "static")
	_, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-switch-1"}, r)
	if err != nil {
		t.Fatal(err)
	}
	oldStaticRef := refs["user-lease_user"]
	if oldStaticRef == "" {
		t.Fatal("static mode did not generate a secret ref")
	}

	// Switch to lease mode: the old static secret is deleted and a lease is issued.
	r.Outputs, r.SecretRefs = out, refs
	spec := map[string]any{
		"storageGb": 10,
		"databases": []map[string]any{{"name": "orders"}},
		"users":     []map[string]any{{"name": "lease_user", "databases": []string{"orders"}, "privileges": "SELECT", "credentialMode": "lease"}},
	}
	r.Spec, _ = json.Marshal(spec)
	_, out2, refs2, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-switch-2"}, r)
	if err != nil {
		t.Fatalf("static->lease switch: %v", err)
	}
	if refs2["user-lease_user"] != "" {
		t.Fatalf("static ref not removed after switch: %v", refs2)
	}
	if _, err := sec.Reveal(ctx, ten.UID, oldStaticRef); err == nil {
		t.Fatal("old static secret still present after switch")
	}
	leaseUID := stringMapFromAny(out2["sqlManagedLeases"])["lease_user"]
	if leaseUID == "" {
		t.Fatal("lease not issued after static->lease switch")
	}
	leases, _ := st.ListCredentialLeases(ctx, r.UID)
	if len(leases) != 1 || leases[0].Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("leases=%+v", leases)
	}
	if fake.users["lease_user"] == "" {
		t.Fatal("lease password not applied")
	}
}

func TestSQLProviderCredentialModeSwitchLeaseToStatic(t *testing.T) {
	ctx := context.Background()
	_, rsvc, sec, _, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	sqlProv, fake, r := sqlLeaseResource(t, rsvc, ten, "lease")
	_, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-switch-1"}, r)
	if err != nil {
		t.Fatal(err)
	}
	oldLeaseUID := stringMapFromAny(out["sqlManagedLeases"])["lease_user"]
	oldLease, err := st.GetCredentialLease(ctx, oldLeaseUID)
	if err != nil {
		t.Fatal(err)
	}

	// Switch to static mode: the old lease is revoked/deleted and a static secret
	// ref is generated.
	r.Outputs, r.SecretRefs = out, refs
	spec := map[string]any{
		"storageGb": 10,
		"databases": []map[string]any{{"name": "orders"}},
		"users":     []map[string]any{{"name": "lease_user", "databases": []string{"orders"}, "privileges": "SELECT", "credentialMode": "static"}},
	}
	r.Spec, _ = json.Marshal(spec)
	_, out2, refs2, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-switch-2"}, r)
	if err != nil {
		t.Fatalf("lease->static switch: %v", err)
	}
	got, err := st.GetCredentialLease(ctx, oldLeaseUID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("old lease=%+v err=%v", got, err)
	}
	if _, err := sec.Reveal(ctx, ten.UID, oldLease.SecretRef); err == nil {
		t.Fatal("old lease secret still present after switch")
	}
	if refs2["user-lease_user"] == "" {
		t.Fatal("static ref not generated after lease->static switch")
	}
	if len(stringMapFromAny(out2["sqlManagedLeases"])) != 0 {
		t.Fatalf("managed leases not cleared: %v", out2["sqlManagedLeases"])
	}
	if _, ok := fake.users["lease_user"]; !ok {
		t.Fatal("static password not applied")
	}
}

func TestSQLProviderCredentialModeSpecSchema(t *testing.T) {
	cat, _, _, _, _ := setup(t)

	sqlRT, err := cat.Get("sql", "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"lease", "static"} {
		spec := json.RawMessage(`{"storageGb":10,"users":[{"name":"app","credentialMode":"` + mode + `"}]}`)
		if err := resources.ValidateSpec(sqlRT, spec); err != nil {
			t.Fatalf("sql credentialMode %q rejected at validation: %v", mode, err)
		}
	}
	// Unknown enum values are rejected at validation.
	if err := resources.ValidateSpec(sqlRT, json.RawMessage(`{"storageGb":10,"users":[{"name":"app","credentialMode":"bogus"}]}`)); err == nil {
		t.Fatal("sql credentialMode bogus accepted")
	}
	// credentialMode is not a top-level SQL field.
	if err := resources.ValidateSpec(sqlRT, json.RawMessage(`{"storageGb":10,"credentialMode":"lease"}`)); err == nil {
		t.Fatal("sql top-level credentialMode accepted")
	}

	// Storage top-level credentialMode passes the schema (valid enum) but the
	// provider rejects "lease" at apply time; invalid values are rejected at
	// validation.
	s3RT, err := cat.Get("storage", "object")
	if err != nil {
		t.Fatal(err)
	}
	if err := resources.ValidateSpec(s3RT, json.RawMessage(`{"credentialMode":"lease"}`)); err != nil {
		t.Fatalf("storage credentialMode lease rejected at validation: %v", err)
	}
	if err := resources.ValidateSpec(s3RT, json.RawMessage(`{"credentialMode":"bogus"}`)); err == nil {
		t.Fatal("storage credentialMode bogus accepted")
	}

	// Messaging user/client schemas accept the enum too.
	msgRT, err := cat.Get("messaging", "broker")
	if err != nil {
		t.Fatal(err)
	}
	if err := resources.ValidateSpec(msgRT, json.RawMessage(`{"users":[{"name":"app","credentialMode":"lease"}]}`)); err != nil {
		t.Fatalf("messaging user credentialMode lease rejected at validation: %v", err)
	}
	if err := resources.ValidateSpec(msgRT, json.RawMessage(`{"clients":[{"name":"c","credentialMode":"static"}]}`)); err != nil {
		t.Fatalf("messaging client credentialMode static rejected at validation: %v", err)
	}
}

func TestCacheMessagingTokenGatewayAcceptsMSIJWT(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	const rawToken = "synthetic.msi.jwt.token"

	verifier := cloudcompat.TokenVerifierFunc(func(_ context.Context, raw string) (cloudcompat.TokenClaims, error) {
		if raw != rawToken {
			return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenInvalid
		}
		return cloudcompat.TokenClaims{
			Subject:   "msi-subject",
			ObjectID:  "msi-object-42",
			TenantID:  "tenant-1",
			Kind:      cloudcompat.TokenKindMSI,
			Audience:  []string{cloudcompat.AudienceCache + "/.default", cloudcompat.AudienceMessaging},
			ExpiresAt: now.Add(time.Hour),
			NotBefore: now.Add(-time.Minute),
			IssuedAt:  now.Add(-time.Minute),
		}, nil
	})

	cacheGW, err := cloudcompat.NewCacheTokenGateway(cloudcompat.CacheTokenGatewayConfig{
		Verifier: verifier,
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	cacheCred, err := cacheGW.Authenticate(ctx, cloudcompat.CacheAuthRequest{Password: rawToken})
	if err != nil {
		t.Fatalf("cache authenticate: %v", err)
	}
	if cacheCred.Principal.Kind != cloudcompat.TokenKindMSI || cacheCred.Principal.PrincipalID != "msi-object-42" {
		t.Fatalf("cache credential=%+v", cacheCred)
	}
	if cacheCred.Username == "" {
		t.Fatal("cache username not derived from MSI identity")
	}
	if strings.Contains(cacheCred.String(), rawToken) {
		t.Fatal("cache credential string leaked raw token")
	}

	msgGW, err := cloudcompat.NewMessagingTokenGateway(cloudcompat.MessagingTokenGatewayConfig{
		Verifier: verifier,
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := msgGW.Authenticate(ctx, rawToken, cloudcompat.MessagingOperationSend)
	if err != nil {
		t.Fatalf("messaging authenticate: %v", err)
	}
	if identity.Kind != cloudcompat.TokenKindMSI || identity.PrincipalID != "msi-object-42" {
		t.Fatalf("messaging identity=%+v", identity)
	}
	if strings.Contains(identity.String(), rawToken) {
		t.Fatal("messaging identity string leaked raw token")
	}
}
