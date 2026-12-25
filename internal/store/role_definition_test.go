package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestLegacyRoleDefinitionTableMigratesToTenantScopedSchema(t *testing.T) {
	ctx := context.Background()
	st, err := Open("file:" + filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := nowUTC().Format("2006-01-02 15:04:05.999999999-07:00")
	if _, err := st.sqlDB.ExecContext(ctx, "CREATE TABLE `role_definitions` (`id` integer PRIMARY KEY AUTOINCREMENT, `name` varchar(128) NOT NULL UNIQUE, `permissions` json NULL, `created_at` datetime NOT NULL, `updated_at` datetime NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.sqlDB.ExecContext(ctx, "INSERT INTO `role_definitions` (`name`, `permissions`, `created_at`, `updated_at`) VALUES ('legacy-role', '[\"resources/read\"]', ?, ?)", now, now); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate legacy schema: %v", err)
	}
	legacy, err := st.GetRoleDefinitionForTenant(ctx, "tenant-any", "legacy-role")
	if err != nil || !legacy.Legacy || legacy.TenantUID != "" {
		t.Fatalf("legacy after migration=%+v err=%v", legacy, err)
	}
	// The old UNIQUE(name) constraint must be replaced so another tenant can
	// own a same-named role.
	if err := st.CreateRoleDefinitionForTenant(ctx, "tenant-any", domain.RoleDefinition{Name: "legacy-role", Permissions: []string{"audit/read"}}); err != nil {
		t.Fatalf("create scoped role after migration: %v", err)
	}
	scoped, err := st.GetRoleDefinitionForTenant(ctx, "tenant-any", "legacy-role")
	if err != nil || scoped.TenantUID != "tenant-any" || scoped.Legacy {
		t.Fatalf("scoped after migration=%+v err=%v", scoped, err)
	}
}

func TestRoleDefinitionsAreTenantScopedWithLegacyFallback(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	tenA, _, _ := seedOrg(t, st)
	bUID, _ := domain.NewUID()
	tenB := domain.Tenant{UID: bUID, Name: "globex"}
	if err := st.CreateTenant(ctx, tenB); err != nil {
		t.Fatal(err)
	}

	// Same role name can exist independently in two tenants.
	if err := st.CreateRoleDefinitionForTenant(ctx, tenA.UID, domain.RoleDefinition{Name: "catalog-reader", Permissions: []string{"resources/read"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRoleDefinitionForTenant(ctx, tenA.UID, domain.RoleDefinition{Name: "catalog-reader", Permissions: []string{"audit/read"}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate in tenant err=%v", err)
	}
	if err := st.CreateRoleDefinitionForTenant(ctx, tenB.UID, domain.RoleDefinition{Name: "catalog-reader", Permissions: []string{"audit/read"}}); err != nil {
		t.Fatalf("same name in other tenant: %v", err)
	}

	defA, err := st.GetRoleDefinitionForTenant(ctx, tenA.UID, "catalog-reader")
	if err != nil || defA.TenantUID != tenA.UID || len(defA.Permissions) != 1 || defA.Permissions[0] != "resources/read" {
		t.Fatalf("defA=%+v err=%v", defA, err)
	}
	defB, err := st.GetRoleDefinitionForTenant(ctx, tenB.UID, "catalog-reader")
	if err != nil || defB.TenantUID != tenB.UID || len(defB.Permissions) != 1 || defB.Permissions[0] != "audit/read" {
		t.Fatalf("defB=%+v err=%v", defB, err)
	}

	listA, err := st.ListRoleDefinitionsForTenant(ctx, tenA.UID)
	if err != nil || len(listA) != 1 || listA[0].TenantUID != tenA.UID {
		t.Fatalf("listA=%+v err=%v", listA, err)
	}
	listB, err := st.ListRoleDefinitionsForTenant(ctx, tenB.UID)
	if err != nil || len(listB) != 1 || listB[0].TenantUID != tenB.UID {
		t.Fatalf("listB=%+v err=%v", listB, err)
	}

	// Deleting tenant A's role does not affect tenant B.
	if err := st.DeleteRoleDefinitionForTenant(ctx, tenA.UID, "catalog-reader"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetRoleDefinitionForTenant(ctx, tenA.UID, "catalog-reader"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tenant A role still present: %v", err)
	}
	if _, err := st.GetRoleDefinitionForTenant(ctx, tenB.UID, "catalog-reader"); err != nil {
		t.Fatalf("tenant B role deleted: %v", err)
	}

	// Legacy global roles (tenant_uid="") stay visible as read-only fallback
	// and are shadowed by a tenant-specific role with the same name.
	if err := st.CreateRoleDefinition(ctx, domain.RoleDefinition{Name: "legacy-role", Permissions: []string{"resources/read"}}); err != nil {
		t.Fatal(err)
	}
	legacy, err := st.GetRoleDefinition(ctx, "legacy-role")
	if err != nil || legacy.TenantUID != "" || !legacy.Legacy {
		t.Fatalf("legacy=%+v err=%v", legacy, err)
	}
	legacyA, err := st.GetRoleDefinitionForTenant(ctx, tenA.UID, "legacy-role")
	if err != nil || !legacyA.Legacy || legacyA.Permissions[0] != "resources/read" {
		t.Fatalf("legacyA=%+v err=%v", legacyA, err)
	}
	if err := st.DeleteRoleDefinitionForTenant(ctx, tenA.UID, "legacy-role"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy delete via tenant err=%v", err)
	}
	if err := st.CreateRoleDefinitionForTenant(ctx, tenA.UID, domain.RoleDefinition{Name: "legacy-role", Permissions: []string{"audit/read"}}); err != nil {
		t.Fatalf("shadow legacy role: %v", err)
	}
	shadowA, err := st.GetRoleDefinitionForTenant(ctx, tenA.UID, "legacy-role")
	if err != nil || shadowA.TenantUID != tenA.UID || shadowA.Legacy || shadowA.Permissions[0] != "audit/read" {
		t.Fatalf("shadowA=%+v err=%v", shadowA, err)
	}
	legacyB, err := st.GetRoleDefinitionForTenant(ctx, tenB.UID, "legacy-role")
	if err != nil || !legacyB.Legacy {
		t.Fatalf("legacyB=%+v err=%v", legacyB, err)
	}
	listA, err = st.ListRoleDefinitionsForTenant(ctx, tenA.UID)
	if err != nil {
		t.Fatal(err)
	}
	for _, def := range listA {
		if def.Name == "legacy-role" && (def.TenantUID != tenA.UID || def.Legacy) {
			t.Fatalf("tenant role did not shadow legacy: %+v", def)
		}
	}

	// Logical backup roundtrip preserves tenant scoping.
	backup, err := st.ExportLogical(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ImportLogical(ctx, backup); err != nil {
		t.Fatal(err)
	}
	restoredA, err := st.GetRoleDefinitionForTenant(ctx, tenA.UID, "legacy-role")
	if err != nil || restoredA.TenantUID != tenA.UID || restoredA.Legacy {
		t.Fatalf("restoredA=%+v err=%v", restoredA, err)
	}
	restoredLegacy, err := st.GetRoleDefinitionForTenant(ctx, tenB.UID, "legacy-role")
	if err != nil || !restoredLegacy.Legacy {
		t.Fatalf("restoredLegacy=%+v err=%v", restoredLegacy, err)
	}
}
