package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func newDBStudioTestStore(t *testing.T) (*Store, domain.Tenant) {
	t.Helper()
	ctx := context.Background()
	st, err := Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tenantUID, _ := domain.NewUID()
	ten := domain.Tenant{UID: tenantUID, Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	return st, ten
}

func TestEnsureDBStudioClientLinkedPrincipalSecretAndDelete(t *testing.T) {
	ctx := context.Background()
	st, ten := newDBStudioTestStore(t)
	hash := "test-hash-not-secret"
	redirect := "https://db.acme.home.lab/api/auth/oidc/callback"
	client, err := st.EnsureDBStudioClient(ctx, ten.UID, hash, redirect)
	if err != nil {
		t.Fatal(err)
	}
	if client.ClientID != "minicloud-dbstudio" || client.Public || !client.Trusted || len(client.RedirectURIs) != 1 || client.RedirectURIs[0] != redirect {
		t.Fatalf("client=%+v", client)
	}
	if client.SecretHash != "" {
		t.Fatalf("EnsureDBStudioClient returned secret hash: %+v", client)
	}
	if client.ServicePrincipalID == "" {
		t.Fatalf("confidential client has no linked service principal: %+v", client)
	}
	principal, err := st.GetPrincipal(ctx, client.ServicePrincipalID)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Kind != "service_principal" || principal.TenantUID != ten.UID || principal.Name != "app:minicloud-dbstudio" {
		t.Fatalf("linked principal=%+v", principal)
	}
	persisted, err := st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio")
	if err != nil {
		t.Fatal(err)
	}
	if persisted.SecretHash != hash || persisted.ServicePrincipalID != client.ServicePrincipalID {
		t.Fatalf("persisted client=%+v", persisted)
	}

	again, err := st.EnsureDBStudioClient(ctx, ten.UID, "different-hash-must-not-replace", redirect)
	if err != nil || again.ClientID != client.ClientID || again.ServicePrincipalID != client.ServicePrincipalID {
		t.Fatalf("idempotent client=%+v err=%v", again, err)
	}
	persisted, err = st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio")
	if err != nil || persisted.SecretHash != hash {
		t.Fatalf("idempotent call changed client=%+v err=%v", persisted, err)
	}

	redirect2 := "https://db2.acme.home.lab/api/auth/oidc/callback"
	updated, err := st.EnsureDBStudioClient(ctx, ten.UID, "another-hash-must-not-replace", redirect2)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ServicePrincipalID != client.ServicePrincipalID || len(updated.RedirectURIs) != 1 || updated.RedirectURIs[0] != redirect2 {
		t.Fatalf("redirect updated client=%+v", updated)
	}
	persisted, err = st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio")
	if err != nil {
		t.Fatal(err)
	}
	if persisted.SecretHash != hash || len(persisted.RedirectURIs) != 1 || persisted.RedirectURIs[0] != redirect2 {
		t.Fatalf("redirect update did not preserve secret hash: %+v", persisted)
	}

	rotatedHash := "rotated-hash-not-secret"
	if err := st.UpdateOAuthClientSecret(ctx, ten.UID, "minicloud-dbstudio", rotatedHash); err != nil {
		t.Fatal(err)
	}
	persisted, err = st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio")
	if err != nil || persisted.SecretHash != rotatedHash {
		t.Fatalf("rotated client=%+v err=%v", persisted, err)
	}
	if _, err := st.EnsureDBStudioClient(ctx, ten.UID, "", redirect2); err != nil {
		t.Fatal(err)
	}
	persisted, err = st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio")
	if err != nil || persisted.SecretHash != rotatedHash {
		t.Fatalf("ensure after rotation overwrote secret: %+v err=%v", persisted, err)
	}

	if err := st.DeleteOAuthClient(ctx, ten.UID, "minicloud-dbstudio"); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete managed client err=%v, want ErrConflict", err)
	}
	if _, err := st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio"); err != nil {
		t.Fatalf("managed client disappeared after rejected delete: %v", err)
	}
	raw, _ := json.Marshal(client)
	if string(raw) == "" || containsSecret(raw) {
		t.Fatalf("client JSON leaked secret: %s", raw)
	}
}

func TestEnsureDBStudioClientAndDefaultRole(t *testing.T) {
	ctx := context.Background()
	st, ten := newDBStudioTestStore(t)
	redirect := "https://db.acme.home.lab/api/auth/oidc/callback"
	if _, err := st.EnsureDBStudioClient(ctx, ten.UID, "test-hash-not-secret", redirect); err != nil {
		t.Fatal(err)
	}
	roles, err := st.AppRolesForGroups(ctx, ten.UID, "minicloud-dbstudio", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 1 || roles[0] != "user" {
		t.Fatalf("default roles=%v", roles)
	}
	if err := st.CreateAppRole(ctx, ten.UID, "minicloud-dbstudio", "admin", "Admin Studio"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAppRoleMapping(ctx, ten.UID, "minicloud-dbstudio", "admins", "admin"); err != nil {
		t.Fatal(err)
	}
	roles, err = st.AppRolesForGroups(ctx, ten.UID, "minicloud-dbstudio", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 2 || roles[0] != "admin" || roles[1] != "user" {
		t.Fatalf("mapped roles=%v", roles)
	}
	roles, err = st.AppRolesForGroups(ctx, ten.UID, "minicloud-dbstudio", []string{"unmapped"})
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 1 || roles[0] != "user" {
		t.Fatalf("unmapped roles=%v", roles)
	}
	if roles, err := st.AppRolesForGroups(ctx, ten.UID, "another-client", []string{"admins"}); err != nil || len(roles) != 0 {
		t.Fatalf("arbitrary client roles=%v err=%v", roles, err)
	}
}

func TestEnsureDBStudioClientConcurrent(t *testing.T) {
	ctx := context.Background()
	st, ten := newDBStudioTestStore(t)
	redirect := "https://db.acme.home.lab/api/auth/oidc/callback"
	const workers = 8
	type result struct {
		client domain.OAuthClient
		err    error
	}
	results := make(chan result, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			client, err := st.EnsureDBStudioClient(ctx, ten.UID, fmt.Sprintf("hash-%d", i), redirect)
			results <- result{client: client, err: err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	servicePrincipalID := ""
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent EnsureDBStudioClient: %v", res.err)
		}
		if res.client.ServicePrincipalID == "" {
			t.Fatalf("concurrent client missing service principal: %+v", res.client)
		}
		if servicePrincipalID == "" {
			servicePrincipalID = res.client.ServicePrincipalID
		} else if res.client.ServicePrincipalID != servicePrincipalID {
			t.Fatalf("concurrent callers got different service principals: %q vs %q", res.client.ServicePrincipalID, servicePrincipalID)
		}
	}
	principals, err := st.ListPrincipals(ctx, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	linked := 0
	for _, p := range principals {
		if p.Kind == "service_principal" && p.Name == "app:minicloud-dbstudio" {
			linked++
			if p.UID != servicePrincipalID {
				t.Fatalf("linked principal=%+v, want %q", p, servicePrincipalID)
			}
		}
	}
	if linked != 1 {
		t.Fatalf("expected 1 linked service principal, got %d", linked)
	}
	persisted, err := st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio")
	if err != nil {
		t.Fatal(err)
	}
	if persisted.ServicePrincipalID != servicePrincipalID || persisted.SecretHash == "" {
		t.Fatalf("persisted concurrent client=%+v", persisted)
	}
}

func containsSecret(raw []byte) bool {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	_, ok := m["secretHash"]
	if ok {
		return true
	}
	return false
}
