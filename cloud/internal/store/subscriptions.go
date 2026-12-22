package store

import (
	"context"
	"errors"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/project"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/resource"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/subscription"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/tenant"
)

func subscriptionFromEnt(e *ent.Subscription) domain.Subscription {
	return domain.Subscription{UID: e.UID, TenantUID: e.TenantUID, Name: e.Name, Plan: e.Plan, State: e.State, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

func (s *Store) EnsureDefaultSubscription(ctx context.Context, tenantUID string) (domain.Subscription, error) {
	if sub, err := s.GetSubscription(ctx, tenantUID, "default"); err == nil {
		if err := s.backfillSubscription(ctx, tenantUID, sub); err != nil {
			return domain.Subscription{}, err
		}
		return sub, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.Subscription{}, err
	}
	existing, err := s.ListSubscriptions(ctx, tenantUID)
	if err != nil {
		return domain.Subscription{}, err
	}
	if len(existing) > 0 {
		if err := s.backfillSubscription(ctx, tenantUID, existing[0]); err != nil {
			return domain.Subscription{}, err
		}
		return existing[0], nil
	}
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Subscription{}, err
	}
	sub := domain.Subscription{UID: uid, TenantUID: tenantUID, Name: "default", Plan: "standard", State: "Active"}
	if err := s.CreateSubscription(ctx, sub); err != nil {
		if errors.Is(err, ErrConflict) {
			return s.GetSubscription(ctx, tenantUID, "default")
		}
		return domain.Subscription{}, err
	}
	if err := s.backfillSubscription(ctx, tenantUID, sub); err != nil {
		return domain.Subscription{}, err
	}
	return s.GetSubscription(ctx, tenantUID, sub.UID)
}

func (s *Store) backfillSubscription(ctx context.Context, tenantUID string, sub domain.Subscription) error {
	if _, err := s.client.Project.Update().Where(project.TenantUIDEQ(tenantUID), project.SubscriptionUIDEQ("")).
		SetSubscriptionUID(sub.UID).SetSubscriptionName(sub.Name).Save(ctx); err != nil {
		return err
	}
	if _, err := s.client.Resource.Update().Where(resource.TenantUIDEQ(tenantUID), resource.SubscriptionUIDEQ("")).
		SetSubscriptionUID(sub.UID).SetSubscriptionName(sub.Name).Save(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Store) CreateSubscription(ctx context.Context, sub domain.Subscription) error {
	if sub.Plan == "" {
		sub.Plan = "standard"
	}
	if sub.State == "" {
		sub.State = "Active"
	}
	now := nowUTC()
	if sub.CreatedAt.IsZero() {
		sub.CreatedAt = now
	}
	if sub.UpdatedAt.IsZero() {
		sub.UpdatedAt = now
	}
	if _, err := s.client.Tenant.Query().Where(tenant.UIDEQ(sub.TenantUID)).Only(ctx); err != nil {
		return mapNotFound(err)
	}
	_, err := s.client.Subscription.Create().
		SetUID(sub.UID).SetTenantUID(sub.TenantUID).SetName(sub.Name).SetPlan(sub.Plan).SetState(sub.State).
		SetCreatedAt(sub.CreatedAt).SetUpdatedAt(sub.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetSubscription(ctx context.Context, tenantUID, ref string) (domain.Subscription, error) {
	sub, err := s.client.Subscription.Query().Where(subscription.TenantUIDEQ(tenantUID), subscription.Or(subscription.UIDEQ(ref), subscription.NameEQ(ref))).Only(ctx)
	if err != nil {
		return domain.Subscription{}, mapNotFound(err)
	}
	return subscriptionFromEnt(sub), nil
}

func (s *Store) ListSubscriptions(ctx context.Context, tenantUID string) ([]domain.Subscription, error) {
	rows, err := s.client.Subscription.Query().Where(subscription.TenantUIDEQ(tenantUID)).Order(subscription.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Subscription, 0, len(rows))
	for _, row := range rows {
		out = append(out, subscriptionFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteSubscription(ctx context.Context, uid string) error {
	count, err := s.client.Project.Query().Where(project.SubscriptionUIDEQ(uid)).Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrConflict
	}
	n, err := s.client.Subscription.Delete().Where(subscription.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
