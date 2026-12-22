package store

import (
	"context"
	"errors"
	"testing"
)

func TestAppRolesAndMappingsCRUD(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	client, err := st.EnsurePortalClient(ctx, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAppRole(ctx, ten.UID, client.ClientID, "admin", "Administrateur applicatif"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAppRole(ctx, ten.UID, client.ClientID, "admin", "doublon"); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate role err=%v", err)
	}
	roles, err := st.ListAppRoles(ctx, ten.UID, client.ClientID)
	if err != nil || len(roles) != 1 || roles[0].Role != "admin" || roles[0].Description != "Administrateur applicatif" {
		t.Fatalf("roles=%+v err=%v", roles, err)
	}
	if err := st.CreateAppRoleMapping(ctx, ten.UID, client.ClientID, "admins", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAppRoleMapping(ctx, ten.UID, client.ClientID, "admins", "admin"); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate mapping err=%v", err)
	}
	if err := st.CreateAppRoleMapping(ctx, ten.UID, client.ClientID, "admins", "ghost"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ghost role err=%v", err)
	}
	mappings, err := st.ListAppRoleMappings(ctx, ten.UID, client.ClientID)
	if err != nil || len(mappings) != 1 || mappings[0].Group != "admins" || mappings[0].Role != "admin" {
		t.Fatalf("mappings=%+v err=%v", mappings, err)
	}
	resolved, err := st.AppRolesForGroups(ctx, ten.UID, client.ClientID, []string{"devs", "admins"})
	if err != nil || len(resolved) != 1 || resolved[0] != "admin" {
		t.Fatalf("resolved=%v err=%v", resolved, err)
	}
	if empty, err := st.AppRolesForGroups(ctx, ten.UID, client.ClientID, nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty=%v err=%v", empty, err)
	}
	if err := st.DeleteAppRole(ctx, ten.UID, client.ClientID, "admin"); err != nil {
		t.Fatal(err)
	}
	mappings, err = st.ListAppRoleMappings(ctx, ten.UID, client.ClientID)
	if err != nil || len(mappings) != 0 {
		t.Fatalf("mappings after cascade=%+v err=%v", mappings, err)
	}
	if err := st.DeleteAppRoleMapping(ctx, ten.UID, client.ClientID, "admins", "admin"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing mapping err=%v", err)
	}
}
