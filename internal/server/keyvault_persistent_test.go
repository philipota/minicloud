package server

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
)

func restartedKeyVaultEnv(t *testing.T, e *testEnv) *testEnv {
	t.Helper()
	cfg := e.srv.cfg
	srv, err := New(cfg, e.srv.deps)
	if err != nil {
		t.Fatalf("recreate server: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.Close)
	return &testEnv{
		t:           t,
		st:          e.st,
		srv:         srv,
		ts:          ts,
		ten:         e.ten,
		ownerToken:  e.ownerToken,
		readerToken: e.readerToken,
		sec:         e.sec,
	}
}

func TestKeyVaultCloudSecretsPersistAcrossServerRecreation(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"
	const (
		secretV1 = "persisted-secret-value-v1-9f0c"
		secretV2 = "persisted-secret-value-v2-9f0c"
	)

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{
		"value":       secretV1,
		"contentType": "text/plain",
		"attributes":  map[string]any{"enabled": true},
		"tags":        map[string]string{"env": "homelab"},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT v1=%d body=%s", st, string(raw))
	}
	v1 := keyVaultDecode[keyvault.SecretBundle](t, raw).ID
	v1 = v1[strings.LastIndex(v1, "/")+1:]

	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{
		"value":       secretV2,
		"contentType": "application/json",
		"attributes":  map[string]any{"enabled": true},
		"tags":        map[string]string{"env": "prod"},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT v2=%d body=%s", st, string(raw))
	}
	v2 := keyVaultDecode[keyvault.SecretBundle](t, raw).ID
	v2 = v2[strings.LastIndex(v2, "/")+1:]

	snapshotPath := keyVaultSnapshotPath(e.srv.cfg.StateDir, e.ten.UID, "orders")
	if info, err := os.Stat(snapshotPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot stat=%v err=%v want 0600", info, err)
	}
	if rawSnapshot, err := os.ReadFile(snapshotPath); err != nil {
		t.Fatal(err)
	} else if bytes.Contains(rawSnapshot, []byte(secretV1)) || bytes.Contains(rawSnapshot, []byte(secretV2)) {
		t.Fatalf("encrypted snapshot leaked a secret value")
	}

	restarted := restartedKeyVaultEnv(t, e)

	st, raw, _ = keyVaultRawRequest(t, restarted, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", restarted.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("GET latest after restart=%d body=%s", st, string(raw))
	}
	latest := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if latest.Value != secretV2 || !strings.HasSuffix(latest.ID, "/"+v2) {
		t.Fatalf("bad latest after restart: %s", string(raw))
	}
	if latest.ContentType != "application/json" || latest.Tags["env"] != "prod" || !latest.Attributes.Enabled {
		t.Fatalf("lost metadata after restart: %s", string(raw))
	}

	st, raw, _ = keyVaultRawRequest(t, restarted, http.MethodGet, base+"/secrets/db-pass/"+v1+"?api-version=7.4", restarted.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("GET v1 after restart=%d body=%s", st, string(raw))
	}
	old := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if old.Value != secretV1 || !strings.HasSuffix(old.ID, "/"+v1) || old.Tags["env"] != "homelab" {
		t.Fatalf("bad v1 after restart: %s", string(raw))
	}

	st, raw, _ = keyVaultRawRequest(t, restarted, http.MethodGet, base+"/secrets?api-version=7.4", restarted.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("LIST after restart=%d body=%s", st, string(raw))
	}
	if strings.Contains(string(raw), secretV1) || strings.Contains(string(raw), secretV2) {
		t.Fatalf("list after restart leaked a secret value: %s", string(raw))
	}
	list := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(list.Value) != 1 || !strings.HasSuffix(list.Value[0].ID, "/"+v2) {
		t.Fatalf("bad list after restart: %s", string(raw))
	}

	st, raw, _ = keyVaultRawRequest(t, restarted, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", restarted.readerToken, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), secretV2) {
		t.Fatalf("reader reveal after restart=%d body=%s", st, string(raw))
	}
}

func TestKeyVaultCloudRejectsWrongTenantAndKeepsIsolation(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/shared"
	const (
		acmeSecret   = "acme-tenant-only-secret-value"
		globexSecret = "globex-tenant-only-secret-value"
	)

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{"value": acmeSecret}, nil)
	if st != http.StatusOK {
		t.Fatalf("acme PUT=%d body=%s", st, string(raw))
	}
	acmeBundle := keyVaultDecode[keyvault.SecretBundle](t, raw)
	acmeVersion := acmeBundle.ID[strings.LastIndex(acmeBundle.ID, "/")+1:]

	ctx := context.Background()
	tenantUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateTenant(ctx, domain.Tenant{UID: tenantUID, Name: "globex"}); err != nil {
		t.Fatal(err)
	}
	otherOwner, err := e.st.UpsertUserBySubject(ctx, tenantUID, "globex-owner", "owner@globex.test", "Globex Owner", nil)
	if err != nil {
		t.Fatal(err)
	}
	assignmentUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: assignmentUID, PrincipalUID: otherOwner.UID, Role: "owner",
		ScopeType: "tenant", ScopeUID: tenantUID, TenantUID: tenantUID,
	}); err != nil {
		t.Fatal(err)
	}
	otherToken, _, err := e.srv.deps.Tokens.Generate(ctx, otherOwner.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// The second tenant cannot read the first tenant's secret, even through a
	// known version ID, and its list is empty.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", otherToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), acmeSecret) {
		t.Fatalf("wrong tenant GET=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass/"+acmeVersion+"?api-version=7.4", otherToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), acmeSecret) {
		t.Fatalf("wrong tenant GET version=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets?api-version=7.4", otherToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("wrong tenant LIST=%d body=%s", st, string(raw))
	}
	if list := keyVaultDecode[keyvault.SecretListResult](t, raw); len(list.Value) != 0 || strings.Contains(string(raw), acmeSecret) {
		t.Fatalf("wrong tenant list saw another tenant: %s", string(raw))
	}

	// Same vault and secret name in another tenant remain isolated.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", otherToken, map[string]any{"value": globexSecret}, nil)
	if st != http.StatusOK {
		t.Fatalf("globex PUT=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", otherToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != globexSecret {
		t.Fatalf("globex GET=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != acmeSecret {
		t.Fatalf("acme GET after globex PUT=%d body=%s", st, string(raw))
	}

	// Isolation also holds after recreating the server on the same state dir.
	restarted := restartedKeyVaultEnv(t, e)
	st, raw, _ = keyVaultRawRequest(t, restarted, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", restarted.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != acmeSecret {
		t.Fatalf("acme GET after restart=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, restarted, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", otherToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != globexSecret || strings.Contains(string(raw), acmeSecret) {
		t.Fatalf("globex GET after restart=%d body=%s", st, string(raw))
	}
}

func TestKeyVaultCloudPersistenceDoesNotLeakSecrets(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"
	const marker = "persistence-no-leak-marker-7c21"

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/api-key?api-version=7.4", e.ownerToken, map[string]any{
		"value":       marker,
		"contentType": "text/plain",
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT=%d body=%s", st, string(raw))
	}

	// No file under the state dir may contain the plaintext secret.
	stateDir := e.srv.cfg.StateDir
	if err := filepath.WalkDir(stateDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if bytes.Contains(content, []byte(marker)) {
			t.Fatalf("state file %s leaked the plaintext secret", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	snapshotPath := keyVaultSnapshotPath(stateDir, e.ten.UID, "orders")
	if info, err := os.Stat(snapshotPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot stat=%v err=%v want 0600", info, err)
	}
	if info, err := os.Stat(filepath.Join(stateDir, "keyvault.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("keyvault key stat=%v err=%v want 0600", info, err)
	}

	// Audit records and list responses never expose the secret value.
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mustJSON(events), marker) {
		t.Fatalf("audit leaked the secret value")
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), marker) {
		t.Fatalf("list leaked the secret value: %d %s", st, string(raw))
	}
}
