package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
	if len(account.Roles) != 0 {
		t.Fatalf("roles should be empty for now: %v", account.Roles)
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
	if len(before) != 4 {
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
	if len(after) != 4 {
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
