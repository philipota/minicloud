package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestEnsureDBStudioClientAndDefaultRole(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tu, _ := domain.NewUID()
	ten := domain.Tenant{UID: tu, Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	hash := "test-hash-not-secret"
	redirect := "https://db.acme.home.lab/api/auth/oidc/callback"
	client, err := st.EnsureDBStudioClient(ctx, ten.UID, hash, redirect)
	if err != nil {
		t.Fatal(err)
	}
	if client.ClientID != "minicloud-dbstudio" || client.Public || len(client.RedirectURIs) != 1 || client.RedirectURIs[0] != redirect {
		t.Fatalf("client=%+v", client)
	}
	again, err := st.EnsureDBStudioClient(ctx, ten.UID, "", redirect)
	if err != nil || again.ClientID != client.ClientID {
		t.Fatalf("idempotent client=%+v err=%v", again, err)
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
	raw, _ := json.Marshal(client)
	if string(raw) == "" || containsSecret(raw) {
		t.Fatalf("client JSON leaked secret: %s", raw)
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
