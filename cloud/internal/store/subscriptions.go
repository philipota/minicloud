package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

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
	if _, err := s.db.ExecContext(ctx, `UPDATE projects SET subscription_uid=?, subscription_name=? WHERE tenant_uid=? AND subscription_uid=''`, sub.UID, sub.Name, tenantUID); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE resources SET subscription_uid=?, subscription_name=? WHERE tenant_uid=? AND subscription_uid=''`, sub.UID, sub.Name, tenantUID); err != nil {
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
	_, err := s.db.ExecContext(ctx, `INSERT INTO subscriptions(uid,tenant_uid,name,plan,state,created_at,updated_at) VALUES (?,?,?,?,?,?,?)`,
		sub.UID, sub.TenantUID, sub.Name, sub.Plan, sub.State, ts(sub.CreatedAt), ts(sub.UpdatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetSubscription(ctx context.Context, tenantUID, ref string) (domain.Subscription, error) {
	row := s.db.QueryRowContext(ctx, `SELECT uid,tenant_uid,name,plan,state,created_at,updated_at FROM subscriptions WHERE tenant_uid=? AND (uid=? OR name=?)`, tenantUID, ref, ref)
	var sub domain.Subscription
	var created, updated string
	err := row.Scan(&sub.UID, &sub.TenantUID, &sub.Name, &sub.Plan, &sub.State, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Subscription{}, ErrNotFound
	}
	if err != nil {
		return domain.Subscription{}, err
	}
	sub.CreatedAt = parseTS(created)
	sub.UpdatedAt = parseTS(updated)
	return sub, nil
}

func (s *Store) ListSubscriptions(ctx context.Context, tenantUID string) ([]domain.Subscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,tenant_uid,name,plan,state,created_at,updated_at FROM subscriptions WHERE tenant_uid=? ORDER BY name`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Subscription{}
	for rows.Next() {
		var sub domain.Subscription
		var created, updated string
		if err := rows.Scan(&sub.UID, &sub.TenantUID, &sub.Name, &sub.Plan, &sub.State, &created, &updated); err != nil {
			return nil, err
		}
		sub.CreatedAt = parseTS(created)
		sub.UpdatedAt = parseTS(updated)
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSubscription(ctx context.Context, uid string) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM projects WHERE subscription_uid=?`, uid).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return ErrConflict
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM subscriptions WHERE uid=?`, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
