package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent/sharedserviceaccount"
)

func TestSharedServiceAccountProfileUsesEffectiveGroups(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	devs, err := st.CreateGroup(ctx, ten.UID, "devs")
	if err != nil {
		t.Fatal(err)
	}
	plateforme, err := st.CreateGroup(ctx, ten.UID, "plateforme")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-profile", "alice@example.test", "Alice Profile", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, devs.UID, user.UID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, plateforme.UID, devs.UID); err != nil {
		t.Fatal(err)
	}
	effective, err := st.EffectiveGroups(ctx, ten.UID, user.UID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(effective, ",") != "admins,devs,plateforme" {
		t.Fatalf("effective groups=%v", effective)
	}
	accounts, err := st.ListSharedServiceAccounts(ctx, ten.UID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 {
		t.Fatalf("accounts=%+v", accounts)
	}
	account := accounts[0]
	if account.Name != "Alice Profile" || account.Email != "alice@example.test" {
		t.Fatalf("profile not populated: %+v", account)
	}
	if strings.Join(account.Groups, ",") != "admins,devs,plateforme" {
		t.Fatalf("account groups=%v", account.Groups)
	}
	if len(account.Roles) != 1 || account.Roles[0] != "prosody:registered" {
		t.Fatalf("group named admins without RBAC admin assignment must stay registered: %v", account.Roles)
	}
	raw, err := json.Marshal(account)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"name", "email", "groups", "roles"} {
		if _, ok := decoded[key]; ok {
			t.Fatalf("transient field %q leaked in account JSON: %s", key, raw)
		}
	}
	for _, key := range []string{"uid", "tenantUid", "principalUid", "serviceId", "externalId", "status"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("account JSON missing %q: %s", key, raw)
		}
	}
}

func TestSharedServiceChatRolesDeriveFromEffectiveRBACAdmin(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)

	// A generic tenant owner without any "admins" group must get prosody:admin.
	directOwner, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-owner", "owner@example.test", "Direct Owner", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: mustUID(t, "owner-ra"), PrincipalUID: directOwner.UID, Role: "owner",
		ScopeType: "tenant", ScopeUID: ten.UID, TenantUID: ten.UID,
	}); err != nil {
		t.Fatal(err)
	}

	// Membership in a group literally named "admins" without an admin RBAC
	// assignment must not grant XMPP admin.
	adminsGroup, err := st.CreateGroup(ctx, ten.UID, "admins")
	if err != nil {
		t.Fatal(err)
	}
	groupOnly, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-group-only", "group-only@example.test", "Group Only", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, adminsGroup.UID, groupOnly.UID); err != nil {
		t.Fatal(err)
	}

	// Group RBAC assignment named something other than admins (homelab flow:
	// group -> owner) must grant chat admin to its members.
	operators, err := st.CreateGroup(ctx, ten.UID, "homelab-owners")
	if err != nil {
		t.Fatal(err)
	}
	groupAdmin, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-group-admin", "group-admin@example.test", "Group Admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, operators.UID, groupAdmin.UID); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: mustUID(t, "group-owner-ra"), PrincipalUID: operators.UID, Role: "owner",
		ScopeType: "tenant", ScopeUID: ten.UID, TenantUID: ten.UID,
	}); err != nil {
		t.Fatal(err)
	}

	// Custom role carrying an administrative permission is also admin.
	if err := st.CreateRoleDefinitionForTenant(ctx, ten.UID, domain.RoleDefinition{
		Name: "chat-admin", Permissions: []string{"settings/manage"},
	}); err != nil {
		t.Fatal(err)
	}
	customAdmin, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-custom-admin", "custom-admin@example.test", "Custom Admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: mustUID(t, "custom-admin-ra"), PrincipalUID: customAdmin.UID, Role: "chat-admin",
		ScopeType: "tenant", ScopeUID: ten.UID, TenantUID: ten.UID,
	}); err != nil {
		t.Fatal(err)
	}

	accounts, err := st.ListSharedServiceAccounts(ctx, ten.UID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	rolesByPrincipal := map[string][]string{}
	for _, account := range accounts {
		rolesByPrincipal[account.PrincipalUID] = account.Roles
	}
	want := map[string]string{
		directOwner.UID: "prosody:admin",
		groupOnly.UID:   "prosody:registered",
		groupAdmin.UID:  "prosody:admin",
		customAdmin.UID: "prosody:admin",
	}
	for uid, role := range want {
		got := rolesByPrincipal[uid]
		if len(got) != 1 || got[0] != role {
			t.Fatalf("principal %s chat roles=%v want [%s]", uid, got, role)
		}
	}
}

func TestBackfillSharedServiceAccountsIsIdempotent(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-backfill", "backfill@example.test", "Backfill User", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.ListSharedServiceAccounts(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("initial accounts=%+v", before)
	}
	keptUID := ""
	for _, account := range before {
		if account.ServiceID == "chat" {
			keptUID = account.UID
		}
	}
	if _, err := st.client.SharedServiceAccount.Delete().Where(
		sharedserviceaccount.TenantUIDEQ(ten.UID),
		sharedserviceaccount.PrincipalUIDEQ(user.UID),
		sharedserviceaccount.ServiceIDEQ("drive"),
	).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	created, err := st.BackfillSharedServiceAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if created != 1 {
		t.Fatalf("backfill created=%d, want 1", created)
	}
	after, err := st.ListSharedServiceAccounts(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("accounts after backfill=%+v", after)
	}
	foundDrive := false
	for _, account := range after {
		if account.ServiceID == "chat" && account.UID != keptUID {
			t.Fatalf("existing chat account was recreated: %+v", account)
		}
		if account.ServiceID == "drive" {
			foundDrive = true
		}
	}
	if !foundDrive {
		t.Fatalf("missing drive account not recreated: %+v", after)
	}
	created, err = st.BackfillSharedServiceAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if created != 0 {
		t.Fatalf("second backfill created=%d, want 0", created)
	}
}

func TestSharedServiceAccountTombstonesAreHiddenFromListButEnrichedInAll(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	devs, err := st.CreateGroup(ctx, ten.UID, "devs")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-tombstone", "alice@example.test", "Alice Tombstone", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, devs.UID, user.UID); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkSharedServiceAccountsDeleted(ctx, ten.UID, user.UID); err != nil {
		t.Fatal(err)
	}
	visible, err := st.ListSharedServiceAccounts(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 0 {
		t.Fatalf("ListSharedServiceAccounts leaked tombstones: %+v", visible)
	}
	all, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("ListSharedServiceAccountsAll=%+v", all)
	}
	for _, account := range all {
		if account.Status != "Deleted" || account.PrincipalUID != user.UID {
			t.Fatalf("unexpected tombstone=%+v", account)
		}
		if account.Name != "Alice Tombstone" || account.Email != "alice@example.test" {
			t.Fatalf("tombstone profile not enriched: %+v", account)
		}
		if strings.Join(account.Groups, ",") != "admins,devs" {
			t.Fatalf("tombstone groups=%v", account.Groups)
		}
	}

	// A profile update must not resurrect tombstoned rows.
	if err := st.UpdateUserProfile(ctx, user.UID, "Alice Renamed", "alice2@example.test", false); err != nil {
		t.Fatal(err)
	}
	all, err = st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("accounts after profile update=%+v", all)
	}
	for _, account := range all {
		if account.Status != "Deleted" {
			t.Fatalf("profile update resurrected tombstone: %+v", account)
		}
	}

	// Marking is tenant-scoped and purge removes only the targeted row.
	otherTenUID, _ := domain.NewUID()
	otherTen := domain.Tenant{UID: otherTenUID, Name: "globex"}
	if err := st.CreateTenant(ctx, otherTen); err != nil {
		t.Fatal(err)
	}
	otherUser, err := st.UpsertUserBySubject(ctx, otherTen.UID, "sub-other", "other@example.test", "Other", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkSharedServiceAccountsDeleted(ctx, ten.UID, otherUser.UID); err != nil {
		t.Fatal(err)
	}
	otherAll, err := st.ListSharedServiceAccountsAll(ctx, otherTen.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(otherAll) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("other tenant accounts=%+v", otherAll)
	}
	for _, account := range otherAll {
		if account.Status != "Active" {
			t.Fatalf("cross-tenant mark altered account=%+v", account)
		}
	}
	purgeUID := all[0].UID
	if err := st.PurgeSharedServiceAccount(ctx, purgeUID); err != nil {
		t.Fatal(err)
	}
	if err := st.PurgeSharedServiceAccount(ctx, purgeUID); err != nil {
		t.Fatalf("purge is not idempotent: %v", err)
	}
	all, err = st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs)-1 {
		t.Fatalf("accounts after purge=%+v", all)
	}
}

func TestDeletePrincipalTombstonesSharedServiceAccounts(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-delete-tombstone", "delete@example.test", "Delete Tombstone", nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.ListSharedServiceAccounts(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("accounts before delete=%+v", before)
	}
	createdAt := map[string]time.Time{}
	for _, account := range before {
		createdAt[account.UID] = account.CreatedAt
	}
	if err := st.DeletePrincipal(ctx, user.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPrincipal(ctx, user.UID); err == nil {
		t.Fatal("principal still exists")
	}
	visible, err := st.ListSharedServiceAccounts(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 0 {
		t.Fatalf("API list leaked deleted principal accounts: %+v", visible)
	}
	all, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("tombstones missing after DeletePrincipal: %+v", all)
	}
	for _, account := range all {
		if account.Status != "Deleted" || account.PrincipalUID != user.UID {
			t.Fatalf("unexpected tombstone=%+v", account)
		}
		if !account.CreatedAt.Equal(createdAt[account.UID]) {
			t.Fatalf("tombstone changed createdAt: %+v", account)
		}
		if account.UpdatedAt.Before(account.CreatedAt) {
			t.Fatalf("tombstone updatedAt invalid: %+v", account)
		}
	}
	created, err := st.BackfillSharedServiceAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if created != 0 {
		t.Fatalf("backfill recreated accounts for deleted principal: %d", created)
	}
	all, err = st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("backfill altered tombstones: %+v", all)
	}
	for _, account := range all {
		if err := st.PurgeSharedServiceAccount(ctx, account.UID); err != nil {
			t.Fatal(err)
		}
	}
	all, err = st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 0 {
		t.Fatalf("tombstones not purged: %+v", all)
	}
}

func TestBackfillSkipsServicePrincipalsAndRecreatedUserPurgesStaleTombstone(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	if err := st.CreateServicePrincipal(ctx, domain.Principal{UID: "sp-backfill", Kind: "service_principal", TenantUID: ten.UID, Name: "bot"}); err != nil {
		t.Fatal(err)
	}
	created, err := st.BackfillSharedServiceAccounts(ctx)
	if err != nil || created != 0 {
		t.Fatalf("service principal backfill created=%d err=%v", created, err)
	}
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "recreate-subject", "recreate@example.test", "Recreated", nil)
	if err != nil {
		t.Fatal(err)
	}
	firstAccounts, err := st.ListSharedServiceAccounts(ctx, ten.UID, "")
	if err != nil || len(firstAccounts) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("first accounts=%d err=%v", len(firstAccounts), err)
	}
	if err := st.DeletePrincipal(ctx, user.UID); err != nil {
		t.Fatal(err)
	}
	recreated, err := st.UpsertUserBySubject(ctx, ten.UID, "recreate-subject", "recreate@example.test", "Recreated", nil)
	if err != nil {
		t.Fatal(err)
	}
	all, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("stale tombstones not replaced: %+v", all)
	}
	for _, account := range all {
		if account.PrincipalUID != recreated.UID || account.Status != "Active" {
			t.Fatalf("unexpected recreated account=%+v", account)
		}
		if account.Groups == nil {
			t.Fatalf("groups nil on account=%+v", account)
		}
	}
}

func TestConcurrentSharedServiceBackfillCreatesSingleAccount(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "shared.db")
	dsn := "file:" + path
	stA, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()
	if err := stA.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	stB, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()
	ten, _, _ := seedOrg(t, stA)
	for i := 0; i < 50; i++ {
		user, err := stA.UpsertUserBySubject(ctx, ten.UID, fmt.Sprintf("sub-race-%d", i), fmt.Sprintf("race%d@example.test", i), "Race User", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stA.client.SharedServiceAccount.Delete().Where(
			sharedserviceaccount.TenantUIDEQ(ten.UID),
			sharedserviceaccount.PrincipalUIDEQ(user.UID),
			sharedserviceaccount.ServiceIDEQ("ntfy"),
		).Exec(ctx); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		errs := make(chan error, 2)
		for _, st := range []*Store{stA, stB} {
			go func(st *Store) {
				<-start
				_, err := st.BackfillSharedServiceAccountsFor(ctx, ten.UID, "ntfy")
				errs <- err
			}(st)
		}
		close(start)
		for j := 0; j < 2; j++ {
			if err := <-errs; err != nil {
				t.Fatalf("iteration %d concurrent backfill error: %v", i, err)
			}
		}
	}
}
