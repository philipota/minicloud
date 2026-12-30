package store

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"strconv"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/project"
	"github.com/philipota/minicloud/internal/store/ent/resource"
	"github.com/philipota/minicloud/internal/store/ent/resourcegroup"
	"github.com/philipota/minicloud/internal/store/ent/tenant"
)

func resourceFromEnt(e *ent.Resource) domain.Resource {
	return domain.Resource{
		UID: e.UID, ID: e.ResourceID, Name: e.Name, Provider: e.Provider, Type: e.Type, APIVersion: e.APIVersion,
		Tenant: e.TenantName, TenantUID: e.TenantUID, Subscription: e.SubscriptionName, SubscriptionUID: e.SubscriptionUID,
		Project: e.ProjectName, ProjectUID: e.ProjectUID, ResourceGroup: e.GroupName, GroupUID: e.GroupUID,
		Location: e.Location, Plan: e.Plan, Tags: e.Tags, Spec: json.RawMessage(e.Spec),
		Generation: e.Generation, Status: e.Status, Outputs: e.Outputs, SecretRefs: e.SecretRefs,
		ETag: e.Etag, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func (s *Store) CreateResource(ctx context.Context, r domain.Resource) error {
	now := nowUTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	if r.UpdatedAt.IsZero() {
		r.UpdatedAt = now
	}
	if r.Generation == 0 {
		r.Generation = 1
	}
	if r.ETag == "" {
		r.ETag = strconv.FormatInt(r.Generation, 10)
	}
	if r.Status.ProvisioningState == "" {
		r.Status.ProvisioningState = domain.ProvisioningPending
	}
	if r.Tags == nil {
		r.Tags = map[string]string{}
	}
	if len(r.Spec) == 0 {
		r.Spec = json.RawMessage(`{}`)
	}
	if r.Outputs == nil {
		r.Outputs = map[string]any{}
	}
	if r.SecretRefs == nil {
		r.SecretRefs = map[string]string{}
	}
	// Preserve referential integrity without exposing SQL foreign keys.
	if _, err := s.client.Tenant.Query().Where(tenant.UIDEQ(r.TenantUID)).Only(ctx); err != nil {
		return mapNotFound(err)
	}
	if _, err := s.client.Project.Query().Where(project.UIDEQ(r.ProjectUID)).Only(ctx); err != nil {
		return mapNotFound(err)
	}
	if _, err := s.client.ResourceGroup.Query().Where(resourcegroup.UIDEQ(r.GroupUID)).Only(ctx); err != nil {
		return mapNotFound(err)
	}
	_, err := s.client.Resource.Create().
		SetUID(r.UID).SetResourceID(r.ID).SetName(r.Name).SetProvider(r.Provider).SetType(r.Type).
		SetAPIVersion(r.APIVersion).SetTenantUID(r.TenantUID).SetProjectUID(r.ProjectUID).SetGroupUID(r.GroupUID).
		SetTenantName(r.Tenant).SetProjectName(r.Project).SetGroupName(r.ResourceGroup).
		SetLocation(r.Location).SetPlan(r.Plan).SetTags(r.Tags).SetSpec(jsontext.Value(r.Spec)).
		SetGeneration(r.Generation).SetStatus(r.Status).SetOutputs(r.Outputs).SetSecretRefs(r.SecretRefs).
		SetEtag(r.ETag).SetSubscriptionUID(r.SubscriptionUID).SetSubscriptionName(r.Subscription).
		SetCreatedAt(r.CreatedAt).SetUpdatedAt(r.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetResource(ctx context.Context, uid string) (domain.Resource, error) {
	r, err := s.client.Resource.Query().Where(resource.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.Resource{}, mapNotFound(err)
	}
	return resourceFromEnt(r), nil
}

func (s *Store) GetResourceByPath(ctx context.Context, tenantName, projectName, groupName, provider, typ, name string) (domain.Resource, error) {
	r, err := s.client.Resource.Query().Where(
		resource.TenantNameEQ(tenantName), resource.ProjectNameEQ(projectName), resource.GroupNameEQ(groupName),
		resource.ProviderEQ(provider), resource.TypeEQ(typ), resource.NameEQ(name),
	).Only(ctx)
	if err != nil {
		return domain.Resource{}, mapNotFound(err)
	}
	return resourceFromEnt(r), nil
}

// GetResourceByPathByTenantUID resolves a resource using immutable tenant and
// project/group names; the tenant is identified by UID so renaming a tenant
// never breaks resource lookups.
func (s *Store) GetResourceByPathByTenantUID(ctx context.Context, tenantUID, projectName, groupName, provider, typ, name string) (domain.Resource, error) {
	r, err := s.client.Resource.Query().Where(
		resource.TenantUIDEQ(tenantUID), resource.ProjectNameEQ(projectName), resource.GroupNameEQ(groupName),
		resource.ProviderEQ(provider), resource.TypeEQ(typ), resource.NameEQ(name),
	).Only(ctx)
	if err != nil {
		return domain.Resource{}, mapNotFound(err)
	}
	return resourceFromEnt(r), nil
}

func (s *Store) ListResources(ctx context.Context, tenantUID, projectUID, groupUID string) ([]domain.Resource, error) {
	query := s.client.Resource.Query()
	if tenantUID != "" {
		query = query.Where(resource.TenantUIDEQ(tenantUID))
	}
	if projectUID != "" {
		query = query.Where(resource.ProjectUIDEQ(projectUID))
	}
	if groupUID != "" {
		query = query.Where(resource.GroupUIDEQ(groupUID))
	}
	rows, err := query.Order(resource.ByName(), resource.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Resource, 0, len(rows))
	for _, row := range rows {
		out = append(out, resourceFromEnt(row))
	}
	return out, nil
}

func (s *Store) UpdateResourceDesired(ctx context.Context, uid string, spec json.RawMessage, plan string, tags map[string]string, expectGeneration int64) (domain.Resource, error) {
	current, err := s.GetResource(ctx, uid)
	if err != nil {
		return domain.Resource{}, err
	}
	if expectGeneration != 0 && current.Generation != expectGeneration {
		return domain.Resource{}, ErrStaleGeneration
	}
	if len(spec) == 0 {
		spec = current.Spec
	}
	if plan == "" {
		plan = current.Plan
	}
	if tags == nil {
		tags = current.Tags
	}
	next := current.Generation + 1
	n, err := s.client.Resource.Update().
		Where(resource.UIDEQ(uid), resource.GenerationEQ(current.Generation)).
		SetSpec(jsontext.Value(spec)).SetPlan(plan).SetTags(tags).SetGeneration(next).
		SetEtag(strconv.FormatInt(next, 10)).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return domain.Resource{}, err
	}
	if n == 0 {
		return domain.Resource{}, ErrStaleGeneration
	}
	return s.GetResource(ctx, uid)
}

// UpdateResourceSpec atomically replaces a resource's spec without bumping its
// generation. It is used by the one-time legacy literal-secret migration scrub
// so an in-flight operation keeps its target generation. It fails with
// ErrStaleGeneration when the generation no longer matches.
func (s *Store) UpdateResourceSpec(ctx context.Context, uid string, spec json.RawMessage, expectGeneration int64) error {
	n, err := s.client.Resource.Update().
		Where(resource.UIDEQ(uid), resource.GenerationEQ(expectGeneration)).
		SetSpec(jsontext.Value(spec)).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleGeneration
	}
	return nil
}

func (s *Store) UpdateResourceObserved(ctx context.Context, uid string, generation int64, status domain.ResourceStatus, outputs map[string]any, secretRefs map[string]string) (domain.Resource, error) {
	current, err := s.GetResource(ctx, uid)
	if err != nil {
		return domain.Resource{}, err
	}
	if generation != current.Generation {
		return domain.Resource{}, ErrStaleGeneration
	}
	status.ObservedGeneration = generation
	if outputs == nil {
		outputs = map[string]any{}
	}
	if secretRefs == nil {
		secretRefs = map[string]string{}
	}
	n, err := s.client.Resource.Update().
		Where(resource.UIDEQ(uid), resource.GenerationEQ(generation)).
		SetStatus(status).SetOutputs(outputs).SetSecretRefs(secretRefs).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return domain.Resource{}, err
	}
	if n == 0 {
		return domain.Resource{}, ErrStaleGeneration
	}
	return s.GetResource(ctx, uid)
}

func (s *Store) DeleteResource(ctx context.Context, uid string) error {
	n, err := s.client.Resource.Delete().Where(resource.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListResourcesByProviderType(ctx context.Context, provider, typ string) ([]domain.Resource, error) {
	rows, err := s.client.Resource.Query().Where(resource.ProviderEQ(provider), resource.TypeEQ(typ)).Order(resource.ByName(), resource.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Resource, 0, len(rows))
	for _, row := range rows {
		out = append(out, resourceFromEnt(row))
	}
	return out, nil
}
