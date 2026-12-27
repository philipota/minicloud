package store

import (
	"context"
	"testing"
)

func TestEnsureGitClientAndSharedServiceRoles(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	client, err := st.EnsureGitClient(ctx, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if client.ClientID != GitManagedClientID || client.Public {
		t.Fatalf("unexpected git client=%+v", client)
	}
	roles, err := st.ListAppRoles(ctx, ten.UID, GitManagedClientID)
	if err != nil || len(roles) != 3 {
		t.Fatalf("default roles=%+v err=%v", roles, err)
	}
	if err := st.CreateAppRoleMapping(ctx, ten.UID, GitManagedClientID, "admins", "admin"); err != nil {
		t.Fatal(err)
	}
	group, err := st.CreateGroup(ctx, ten.UID, "admins")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "git-user", "git-user@example.test", "Git User", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, group.UID, user.UID); err != nil {
		t.Fatal(err)
	}
	accounts, err := st.ListSharedServiceAccounts(ctx, ten.UID, "git")
	if err != nil || len(accounts) != 1 {
		t.Fatalf("accounts=%+v err=%v", accounts, err)
	}
	if len(accounts[0].Roles) != 1 || accounts[0].Roles[0] != "admin" {
		t.Fatalf("git roles=%v", accounts[0].Roles)
	}
}
