package store

import (
	"context"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/project"
	"github.com/philipota/minicloud/internal/store/ent/resource"
	"github.com/philipota/minicloud/internal/store/ent/resourcegroup"
	"github.com/philipota/minicloud/internal/store/ent/resourcelock"
	"github.com/philipota/minicloud/internal/store/ent/tenant"
)

func tenantFromEnt(e *ent.Tenant) domain.Tenant {
	return domain.Tenant{UID: e.UID, Name: e.Name, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

func projectFromEnt(e *ent.Project) domain.Project {
	return domain.Project{UID: e.UID, TenantUID: e.TenantUID, SubscriptionUID: e.SubscriptionUID, Subscription: e.SubscriptionName, Name: e.Name, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

func resourceGroupFromEnt(e *ent.ResourceGroup) domain.ResourceGroup {
	return domain.ResourceGroup{UID: e.UID, ProjectUID: e.ProjectUID, Name: e.Name, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

func (s *Store) CreateTenant(ctx context.Context, t domain.Tenant) error {
	now := nowUTC()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = now
	}
	_, err := s.client.Tenant.Create().
		SetUID(t.UID).SetName(t.Name).SetCreatedAt(t.CreatedAt).SetUpdatedAt(t.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetTenant(ctx context.Context, ref string) (domain.Tenant, error) {
	t, err := s.client.Tenant.Query().Where(tenant.Or(tenant.UIDEQ(ref), tenant.NameEQ(ref))).Only(ctx)
	if err != nil {
		return domain.Tenant{}, mapNotFound(err)
	}
	return tenantFromEnt(t), nil
}

// RenameTenant updates only the mutable display name of a tenant. Its
// immutable UID, canonical URLs, OAuth issuers and resource IDs stay stable.
func (s *Store) RenameTenant(ctx context.Context, uid, name string) (domain.Tenant, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return domain.Tenant{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := nowUTC()
	n, err := tx.Tenant.Update().Where(tenant.UIDEQ(uid)).SetName(name).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return domain.Tenant{}, mapConstraint(err)
	}
	if n == 0 {
		return domain.Tenant{}, ErrNotFound
	}
	if _, err := tx.Resource.Update().Where(resource.TenantUIDEQ(uid)).SetTenantName(name).SetUpdatedAt(now).Save(ctx); err != nil {
		return domain.Tenant{}, mapConstraint(err)
	}
	updated, err := tx.Tenant.Query().Where(tenant.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.Tenant{}, mapNotFound(err)
	}
	if err := tx.Commit(); err != nil {
		return domain.Tenant{}, err
	}
	return tenantFromEnt(updated), nil
}

func (s *Store) ListTenants(ctx context.Context) ([]domain.Tenant, error) {
	rows, err := s.client.Tenant.Query().Order(tenant.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Tenant, 0, len(rows))
	for _, row := range rows {
		out = append(out, tenantFromEnt(row))
	}
	return out, nil
}

func (s *Store) CreateProject(ctx context.Context, p domain.Project) error {
	now := nowUTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	if _, err := s.client.Tenant.Query().Where(tenant.UIDEQ(p.TenantUID)).Only(ctx); err != nil {
		return mapNotFound(err)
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
	_, err := s.client.Project.Create().
		SetUID(p.UID).SetTenantUID(p.TenantUID).SetSubscriptionUID(p.SubscriptionUID).
		SetSubscriptionName(p.Subscription).SetName(p.Name).
		SetCreatedAt(p.CreatedAt).SetUpdatedAt(p.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetProject(ctx context.Context, tenantUID, ref string) (domain.Project, error) {
	p, err := s.client.Project.Query().Where(project.TenantUIDEQ(tenantUID), project.Or(project.UIDEQ(ref), project.NameEQ(ref))).Only(ctx)
	if err != nil {
		return domain.Project{}, mapNotFound(err)
	}
	return projectFromEnt(p), nil
}

func (s *Store) ListProjects(ctx context.Context, tenantUID string) ([]domain.Project, error) {
	rows, err := s.client.Project.Query().Where(project.TenantUIDEQ(tenantUID)).Order(project.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Project, 0, len(rows))
	for _, row := range rows {
		out = append(out, projectFromEnt(row))
	}
	return out, nil
}

func (s *Store) ListProjectsBySubscription(ctx context.Context, tenantUID, subscriptionUID string) ([]domain.Project, error) {
	rows, err := s.client.Project.Query().Where(project.TenantUIDEQ(tenantUID), project.SubscriptionUIDEQ(subscriptionUID)).Order(project.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Project, 0, len(rows))
	for _, row := range rows {
		out = append(out, projectFromEnt(row))
	}
	return out, nil
}

func (s *Store) CreateResourceGroup(ctx context.Context, g domain.ResourceGroup) error {
	now := nowUTC()
	if g.CreatedAt.IsZero() {
		g.CreatedAt = now
	}
	if g.UpdatedAt.IsZero() {
		g.UpdatedAt = now
	}
	if _, err := s.client.Project.Query().Where(project.UIDEQ(g.ProjectUID)).Only(ctx); err != nil {
		return mapNotFound(err)
	}
	_, err := s.client.ResourceGroup.Create().
		SetUID(g.UID).SetProjectUID(g.ProjectUID).SetName(g.Name).
		SetCreatedAt(g.CreatedAt).SetUpdatedAt(g.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetResourceGroup(ctx context.Context, projectUID, ref string) (domain.ResourceGroup, error) {
	g, err := s.client.ResourceGroup.Query().Where(resourcegroup.ProjectUIDEQ(projectUID), resourcegroup.Or(resourcegroup.UIDEQ(ref), resourcegroup.NameEQ(ref))).Only(ctx)
	if err != nil {
		return domain.ResourceGroup{}, mapNotFound(err)
	}
	return resourceGroupFromEnt(g), nil
}

func (s *Store) ListResourceGroups(ctx context.Context, projectUID string) ([]domain.ResourceGroup, error) {
	rows, err := s.client.ResourceGroup.Query().Where(resourcegroup.ProjectUIDEQ(projectUID)).Order(resourcegroup.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ResourceGroup, 0, len(rows))
	for _, row := range rows {
		out = append(out, resourceGroupFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteProject(ctx context.Context, uid string) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if exists, err := tx.Resource.Query().Where(resource.ProjectUIDEQ(uid)).Exist(ctx); err != nil {
		return err
	} else if exists {
		return ErrConflict
	}
	groups, err := tx.ResourceGroup.Query().Where(resourcegroup.ProjectUIDEQ(uid)).All(ctx)
	if err != nil {
		return err
	}
	scopeUIDs := []string{uid}
	for _, group := range groups {
		scopeUIDs = append(scopeUIDs, group.UID)
	}
	projectLock, err := tx.ResourceLock.Query().Where(
		resourcelock.ScopeTypeEQ(string(domain.ScopeProject)), resourcelock.ScopeUIDEQ(uid),
	).Exist(ctx)
	if err != nil {
		return err
	}
	groupLock := false
	if !projectLock && len(groups) > 0 {
		groupLock, err = tx.ResourceLock.Query().Where(
			resourcelock.ScopeTypeEQ(string(domain.ScopeResourceGroup)), resourcelock.ScopeUIDIn(scopeUIDs[1:]...),
		).Exist(ctx)
		if err != nil {
			return err
		}
	}
	if projectLock || groupLock {
		return ErrConflict
	}
	if _, err := tx.ResourceGroup.Delete().Where(resourcegroup.ProjectUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	n, err := tx.Project.Delete().Where(project.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) DeleteResourceGroup(ctx context.Context, uid string) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if exists, err := tx.Resource.Query().Where(resource.GroupUIDEQ(uid)).Exist(ctx); err != nil {
		return err
	} else if exists {
		return ErrConflict
	}
	if exists, err := tx.ResourceLock.Query().Where(
		resourcelock.ScopeTypeEQ(string(domain.ScopeResourceGroup)), resourcelock.ScopeUIDEQ(uid),
	).Exist(ctx); err != nil {
		return err
	} else if exists {
		return ErrConflict
	}
	n, err := tx.ResourceGroup.Delete().Where(resourcegroup.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
