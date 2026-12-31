package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/store"
)

func TestKeyVaultReadsAndInvalidOpsDoNotPersistVaultRows(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	repo, err := e.srv.ensureKeyVaultRepo()
	if err != nil {
		t.Fatal(err)
	}
	before, err := repo.ListVaults(ctx, e.ten.UID)
	if err != nil {
		t.Fatal(err)
	}

	// Authorized read/list against an unknown vault returns empty/404 but must
	// not create a registry row.
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, "/api/v1/keyvault/ghost/secrets?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), "valid-value") || strings.Contains(string(raw), "denied-value") {
		t.Fatalf("unknown list=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, "/api/v1/keyvault/ghost/secrets/foo?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("unknown get=%d body=%s", st, raw)
	}
	// Invalid write (missing value) and unsupported method must not create rows.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, "/api/v1/keyvault/ghost/secrets/foo?api-version=7.4", e.ownerToken, map[string]any{}, nil)
	if st != http.StatusBadRequest {
		t.Fatalf("invalid put=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, "/api/v1/keyvault/ghost/secrets/foo?api-version=7.4", e.ownerToken, map[string]any{"value": "nope"}, nil)
	if st < http.StatusBadRequest {
		t.Fatalf("unsupported post unexpectedly succeeded: %d body=%s", st, raw)
	}
	// Unauthorized write must not create rows either.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, "/api/v1/keyvault/ghost/secrets/foo?api-version=7.4", e.readerToken, map[string]any{"value": "denied-value"}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "denied-value") {
		t.Fatalf("reader put=%d body=%s", st, raw)
	}

	after, err := repo.ListVaults(ctx, e.ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("read/invalid operations persisted vault rows: before=%d after=%+v", len(before), after)
	}

	// A valid authorized write persists the vault row once.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, "/api/v1/keyvault/ghost/secrets/foo?api-version=7.4", e.ownerToken, map[string]any{"value": "valid-value"}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), "valid-value") == false {
		// PUT returns the written bundle value to the authorized caller; lists
		// are the paths that must never expose it.
		if st != http.StatusOK {
			t.Fatalf("valid put=%d body=%s", st, raw)
		}
	}
	after, err = repo.ListVaults(ctx, e.ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("valid write did not persist one vault row: before=%d after=%+v", len(before), after)
	}
	found := false
	for _, v := range after {
		if v.Name == "ghost" && v.Kind == keyvault.VaultKindInternal {
			found = true
		}
	}
	if !found {
		t.Fatalf("valid write vault missing from registry: %+v", after)
	}
}

func TestKeyVaultMigrationConflictsExposedAndAuditedSanitized(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.st.ReplaceKeyVaultMigrationConflicts(ctx, "vault-set", []store.KeyVaultMigrationConflict{
		{UID: "c1", TenantUID: e.ten.UID, Scope: "vault-set", Identifier: "set:legacy-1/db-pass", CreatedAt: time.Now().UTC()},
		{UID: "c2", TenantUID: "other-tenant", Scope: "secret-ref", Identifier: "secret://other/x", CreatedAt: time.Now().UTC()},
	}); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/tenants/acme/vault/migration/conflicts"
	if st, _, _ := e.do("GET", path, "", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("unauthenticated conflicts=%d", st)
	}
	st, body, _ := e.do("GET", path, e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("conflicts=%d %v", st, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("tenant conflict exposure=%v", body)
	}
	item := items[0].(map[string]any)
	if item["identifier"] != "set:legacy-1/db-pass" || item["scope"] != "vault-set" {
		t.Fatalf("conflict item=%v", item)
	}
	if strings.Contains(mustJSON(body), "other-tenant") {
		t.Fatalf("conflicts leaked another tenant: %v", body)
	}

	e.srv.auditKeyVaultMigrationConflicts(ctx)
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Action == "keyvault.migration.conflict" {
			found = true
			if strings.Contains(mustJSON(ev), "other-tenant") {
				t.Fatalf("audit leaked another tenant conflict: %+v", ev)
			}
			if !strings.Contains(mustJSON(ev), "set:legacy-1/db-pass") {
				t.Fatalf("audit missing sanitized conflict identifier: %+v", ev)
			}
		}
	}
	if !found {
		t.Fatal("migration conflict audit event missing")
	}
}
