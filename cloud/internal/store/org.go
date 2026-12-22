package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func (s *Store) CreateTenant(ctx context.Context, t domain.Tenant) error {
	now := nowUTC()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = now
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO tenants(uid,name,created_at,updated_at) VALUES (?,?,?,?)`, t.UID, t.Name, ts(t.CreatedAt), ts(t.UpdatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetTenant(ctx context.Context, ref string) (domain.Tenant, error) {
	row := s.db.QueryRowContext(ctx, `SELECT uid,name,created_at,updated_at FROM tenants WHERE uid=? OR name=?`, ref, ref)
	var t domain.Tenant
	var created, updated string
	err := row.Scan(&t.UID, &t.Name, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Tenant{}, ErrNotFound
	}
	if err != nil {
		return domain.Tenant{}, err
	}
	t.CreatedAt = parseTS(created)
	t.UpdatedAt = parseTS(updated)
	return t, nil
}

func (s *Store) ListTenants(ctx context.Context) ([]domain.Tenant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,name,created_at,updated_at FROM tenants ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Tenant{}
	for rows.Next() {
		var t domain.Tenant
		var created, updated string
		if err := rows.Scan(&t.UID, &t.Name, &created, &updated); err != nil {
			return nil, err
		}
		t.CreatedAt = parseTS(created)
		t.UpdatedAt = parseTS(updated)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) CreateProject(ctx context.Context, p domain.Project) error {
	now := nowUTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	if p.SubscriptionUID == "" {
		sub, err := s.EnsureDefaultSubscription(ctx, p.TenantUID)
		if err != nil {
			return err
		}
		p.SubscriptionUID = sub.UID
		p.Subscription = sub.Name
	} else if p.Subscription == "" {
		if sub, err := s.GetSubscription(ctx, p.TenantUID, p.SubscriptionUID); err == nil {
			p.Subscription = sub.Name
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO projects(uid,tenant_uid,subscription_uid,subscription_name,name,created_at,updated_at) VALUES (?,?,?,?,?,?,?)`,
		p.UID, p.TenantUID, p.SubscriptionUID, p.Subscription, p.Name, ts(p.CreatedAt), ts(p.UpdatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetProject(ctx context.Context, tenantUID, ref string) (domain.Project, error) {
	row := s.db.QueryRowContext(ctx, `SELECT uid,tenant_uid,subscription_uid,subscription_name,name,created_at,updated_at FROM projects WHERE tenant_uid=? AND (uid=? OR name=?)`, tenantUID, ref, ref)
	var p domain.Project
	var created, updated string
	err := row.Scan(&p.UID, &p.TenantUID, &p.SubscriptionUID, &p.Subscription, &p.Name, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Project{}, ErrNotFound
	}
	if err != nil {
		return domain.Project{}, err
	}
	p.CreatedAt = parseTS(created)
	p.UpdatedAt = parseTS(updated)
	return p, nil
}

func (s *Store) ListProjects(ctx context.Context, tenantUID string) ([]domain.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,tenant_uid,subscription_uid,subscription_name,name,created_at,updated_at FROM projects WHERE tenant_uid=? ORDER BY name`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Project{}
	for rows.Next() {
		var p domain.Project
		var created, updated string
		if err := rows.Scan(&p.UID, &p.TenantUID, &p.SubscriptionUID, &p.Subscription, &p.Name, &created, &updated); err != nil {
			return nil, err
		}
		p.CreatedAt = parseTS(created)
		p.UpdatedAt = parseTS(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ListProjectsBySubscription(ctx context.Context, tenantUID, subscriptionUID string) ([]domain.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,tenant_uid,subscription_uid,subscription_name,name,created_at,updated_at FROM projects WHERE tenant_uid=? AND subscription_uid=? ORDER BY name`, tenantUID, subscriptionUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Project{}
	for rows.Next() {
		var p domain.Project
		var created, updated string
		if err := rows.Scan(&p.UID, &p.TenantUID, &p.SubscriptionUID, &p.Subscription, &p.Name, &created, &updated); err != nil {
			return nil, err
		}
		p.CreatedAt = parseTS(created)
		p.UpdatedAt = parseTS(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CreateResourceGroup(ctx context.Context, g domain.ResourceGroup) error {
	now := nowUTC()
	if g.CreatedAt.IsZero() {
		g.CreatedAt = now
	}
	if g.UpdatedAt.IsZero() {
		g.UpdatedAt = now
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO resource_groups(uid,project_uid,name,created_at,updated_at) VALUES (?,?,?,?,?)`, g.UID, g.ProjectUID, g.Name, ts(g.CreatedAt), ts(g.UpdatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetResourceGroup(ctx context.Context, projectUID, ref string) (domain.ResourceGroup, error) {
	row := s.db.QueryRowContext(ctx, `SELECT uid,project_uid,name,created_at,updated_at FROM resource_groups WHERE project_uid=? AND (uid=? OR name=?)`, projectUID, ref, ref)
	var g domain.ResourceGroup
	var created, updated string
	err := row.Scan(&g.UID, &g.ProjectUID, &g.Name, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ResourceGroup{}, ErrNotFound
	}
	if err != nil {
		return domain.ResourceGroup{}, err
	}
	g.CreatedAt = parseTS(created)
	g.UpdatedAt = parseTS(updated)
	return g, nil
}

func (s *Store) ListResourceGroups(ctx context.Context, projectUID string) ([]domain.ResourceGroup, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,project_uid,name,created_at,updated_at FROM resource_groups WHERE project_uid=? ORDER BY name`, projectUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ResourceGroup{}
	for rows.Next() {
		var g domain.ResourceGroup
		var created, updated string
		if err := rows.Scan(&g.UID, &g.ProjectUID, &g.Name, &created, &updated); err != nil {
			return nil, err
		}
		g.CreatedAt = parseTS(created)
		g.UpdatedAt = parseTS(updated)
		out = append(out, g)
	}
	return out, rows.Err()
}

var _ = time.Now

func (s *Store) DeleteProject(ctx context.Context, uid string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE uid=?`, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteResourceGroup(ctx context.Context, uid string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM resource_groups WHERE uid=?`, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
