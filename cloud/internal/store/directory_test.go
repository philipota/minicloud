package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestEffectiveGroupsNestedClaimsAndCycles(t *testing.T) {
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
	if _, err := st.CreateGroup(ctx, ten.UID, "admins"); err != nil {
		t.Fatal(err)
	}
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-1", "u@example.test", "User", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, devs.UID, user.UID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, plateforme.UID, devs.UID); err != nil {
		t.Fatal(err)
	}
	groups, err := st.EffectiveGroups(ctx, ten.UID, user.UID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(groups, ",") != "admins,devs,plateforme" {
		t.Fatalf("effective groups=%v", groups)
	}
	if err := st.AddGroupMember(ctx, devs.UID, plateforme.UID); !errors.Is(err, ErrCycle) {
		t.Fatalf("expected cycle, got %v", err)
	}
	if err := st.AddGroupMember(ctx, devs.UID, devs.UID); !errors.Is(err, ErrCycle) {
		t.Fatalf("expected self cycle, got %v", err)
	}
}

func TestUpdateUserProfileAndDeletePrincipalCleanup(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	user, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-del", "before@example.test", "Before", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserProfile(ctx, user.UID, "After", "after@example.test", true); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPrincipal(ctx, user.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "After" || got.Email != "after@example.test" || !got.Disabled || got.Subject != "sub-del" {
		t.Fatalf("updated principal=%+v", got)
	}
	byEmail, err := st.FindUserByEmail(ctx, ten.UID, "AFTER@example.test")
	if err != nil || byEmail.UID != user.UID {
		t.Fatalf("find by email=%+v err=%v", byEmail, err)
	}
	if _, err := st.FindUserByEmail(ctx, ten.UID, "missing@example.test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing email err=%v", err)
	}
	group, err := st.CreateGroup(ctx, ten.UID, "team")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, group.UID, user.UID); err != nil {
		t.Fatal(err)
	}
	raUID, _ := domain.NewUID()
	if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: raUID, PrincipalUID: user.UID, Role: "reader", ScopeType: "tenant", ScopeUID: ten.UID, TenantUID: ten.UID}); err != nil {
		t.Fatal(err)
	}
	tokUID, _ := domain.NewUID()
	if err := st.CreateToken(ctx, domain.Token{UID: tokUID, PrincipalUID: user.UID, TokenHash: "hash-del", ExpiresAt: time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOAuthRefreshToken(ctx, domain.OAuthRefreshToken{TokenHash: "refresh-del", TenantUID: ten.UID, PrincipalUID: user.UID, ClientID: "minicloud-portal", Scopes: []string{"openid"}, ExpiresAt: time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeletePrincipal(ctx, user.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPrincipal(ctx, user.UID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("principal still exists: %v", err)
	}
	if _, err := st.GetTokenByHash(ctx, "hash-del"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token still exists: %v", err)
	}
	if _, err := st.GetOAuthRefreshToken(ctx, "refresh-del"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refresh token still exists: %v", err)
	}
	if ras, _ := st.ListRoleAssignmentsFor(ctx, user.UID); len(ras) != 0 {
		t.Fatalf("role assignments remain: %+v", ras)
	}
	if members, _ := st.ListGroupMembers(ctx, group.UID); len(members) != 0 {
		t.Fatalf("group members remain: %+v", members)
	}
}

func TestBackfillLocalUserGroupsMigratesLegacyGroups(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	local, err := st.UpsertUserBySubject(ctx, ten.UID, "local@example.test", "local@example.test", "Local", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdatePrincipalSecretHash(ctx, local.UID, "hash"); err != nil {
		t.Fatal(err)
	}
	federated, err := st.UpsertUserBySubject(ctx, ten.UID, "sub-fed", "fed@example.test", "Fed", []string{"claims-group"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.backfillLocalUserGroups(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.backfillLocalUserGroups(ctx); err != nil {
		t.Fatalf("idempotent backfill: %v", err)
	}
	localAfter, _ := st.GetPrincipal(ctx, local.UID)
	if len(localAfter.Groups) != 0 {
		t.Fatalf("local claim groups not cleared: %v", localAfter.Groups)
	}
	groups, err := st.ListGroupsForPrincipal(ctx, local.UID)
	if err != nil || len(groups) != 1 || groups[0].Name != "admins" {
		t.Fatalf("local memberships=%+v err=%v", groups, err)
	}
	fedAfter, _ := st.GetPrincipal(ctx, federated.UID)
	if len(fedAfter.Groups) != 1 || fedAfter.Groups[0] != "claims-group" {
		t.Fatalf("federated groups changed: %v", fedAfter.Groups)
	}
}

func TestDirectoryBlocks(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	if err := st.BlockFederatedUser(ctx, ten.UID, "sub-blocked", "Blocked@Example.test"); err != nil {
		t.Fatal(err)
	}
	blocked, err := st.IsUserBlocked(ctx, ten.UID, "sub-blocked", "")
	if err != nil || !blocked {
		t.Fatalf("blocked by subject=%v err=%v", blocked, err)
	}
	blocked, err = st.IsUserBlocked(ctx, ten.UID, "other-sub", "blocked@example.test")
	if err != nil || !blocked {
		t.Fatalf("blocked by email=%v err=%v", blocked, err)
	}
	if err := st.UnblockUserByEmail(ctx, ten.UID, "BLOCKED@example.test"); err != nil {
		t.Fatal(err)
	}
	blocked, err = st.IsUserBlocked(ctx, ten.UID, "sub-blocked", "blocked@example.test")
	if err != nil || blocked {
		t.Fatalf("still blocked=%v err=%v", blocked, err)
	}
}
