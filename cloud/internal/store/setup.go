package store

import (
	"context"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/setuptoken"
)

type CompleteSetupInput struct {
	Token            string
	Tenant           domain.Tenant
	Admin            domain.Principal
	ServicePrincipal domain.Principal
	Now              time.Time
}

// CompleteSetup consomme atomiquement le jeton de setup et crée le tenant, la
// souscription, les clients OAuth intégrés, l'administrateur et le service
// principal dans une seule transaction.
func (s *Store) CompleteSetup(ctx context.Context, in CompleteSetupInput) (domain.Subscription, error) {
	now := in.Now
	if now.IsZero() {
		now = nowUTC()
	}
	if in.Token == "" {
		return domain.Subscription{}, ErrNotFound
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return domain.Subscription{}, err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := tx.SetupToken.Update().Where(
		setuptoken.SlotEQ("primary"),
		setuptoken.TokenHashEQ(hashSetupToken(in.Token)),
		setuptoken.ConsumedAtIsNil(),
	).SetConsumedAt(now).Save(ctx)
	if err != nil {
		return domain.Subscription{}, err
	}
	if n == 0 {
		return domain.Subscription{}, ErrNotFound
	}
	tenants, err := tx.Tenant.Query().Count(ctx)
	if err != nil {
		return domain.Subscription{}, err
	}
	if tenants > 0 {
		return domain.Subscription{}, ErrConflict
	}
	tu := in.Tenant.UID
	if tu == "" {
		tu, err = domain.NewUID()
		if err != nil {
			return domain.Subscription{}, err
		}
	}
	created := in.Tenant.CreatedAt
	if created.IsZero() {
		created = now
	}
	updated := in.Tenant.UpdatedAt
	if updated.IsZero() {
		updated = now
	}
	if _, err := tx.Tenant.Create().SetUID(tu).SetName(in.Tenant.Name).SetCreatedAt(created).SetUpdatedAt(updated).Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	subUID, err := domain.NewUID()
	if err != nil {
		return domain.Subscription{}, err
	}
	sub := domain.Subscription{UID: subUID, TenantUID: tu, Name: "default", Plan: "standard", State: "Active", CreatedAt: now, UpdatedAt: now}
	if _, err := tx.Subscription.Create().
		SetUID(sub.UID).SetTenantUID(sub.TenantUID).SetName(sub.Name).SetPlan(sub.Plan).SetState(sub.State).
		SetCreatedAt(sub.CreatedAt).SetUpdatedAt(sub.UpdatedAt).Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	// Admin principal.
	adminUID := in.Admin.UID
	if adminUID == "" {
		adminUID, err = domain.NewUID()
		if err != nil {
			return domain.Subscription{}, err
		}
	}
	groups := in.Admin.Groups
	if groups == nil {
		groups = []string{}
	}
	ac := tx.Principal.Create().SetUID(adminUID).SetKind("user").SetTenantUID(tu).
		SetSubject(in.Admin.Subject).SetEmail(in.Admin.Email).SetName(in.Admin.Name).SetGroups(groups).
		SetSecretHash("").SetSecurityStamp("").SetDisabled(false).SetCreatedAt(now).SetUpdatedAt(now)
	if _, err := ac.Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	ra1, _ := domain.NewUID()
	if _, err := tx.RoleAssignment.Create().SetUID(ra1).SetPrincipalUID(adminUID).SetRole("owner").
		SetScopeType("tenant").SetScopeUID(tu).SetTenantUID(tu).Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	// Integrated portal and CLI OAuth clients.
	scopes := []string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/all", "api://minicloud/.default"}
	if _, err := tx.OAuthClient.Create().
		SetTenantUID(tu).SetClientID("minicloud-portal").SetName("MiniCloud Portal").
		SetPublic(true).SetSecretHash("").SetRedirectUris([]string{"/auth/callback"}).SetScopes(scopes).
		SetTrusted(true).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	if _, err := tx.OAuthClient.Create().
		SetTenantUID(tu).SetClientID("minicloud-cli").SetName("MiniCloud CLI").
		SetPublic(true).SetSecretHash("").SetRedirectUris([]string{"http://127.0.0.1:53682/callback"}).SetScopes(scopes).
		SetTrusted(true).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	// Bootstrap service principal.
	spUID := in.ServicePrincipal.UID
	if spUID == "" {
		spUID, err = domain.NewUID()
		if err != nil {
			return domain.Subscription{}, err
		}
	}
	if _, err := tx.Principal.Create().
		SetUID(spUID).SetKind("service_principal").SetTenantUID(tu).SetSubject(in.ServicePrincipal.Subject).
		SetEmail("").SetName(in.ServicePrincipal.Name).SetGroups([]string{}).
		SetSecretHash(in.ServicePrincipal.SecretHash).SetSecurityStamp("").SetDisabled(false).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	ra2, _ := domain.NewUID()
	if _, err := tx.RoleAssignment.Create().SetUID(ra2).SetPrincipalUID(spUID).SetRole("owner").
		SetScopeType("tenant").SetScopeUID(tu).SetTenantUID(tu).Save(ctx); err != nil {
		return domain.Subscription{}, mapConstraint(err)
	}
	if err := tx.Commit(); err != nil {
		return domain.Subscription{}, err
	}
	return sub, nil
}
