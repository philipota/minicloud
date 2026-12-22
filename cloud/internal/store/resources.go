package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

const resourceColumns = `uid,id,name,provider,type,api_version,tenant_uid,project_uid,group_uid,tenant_name,project_name,group_name,location,plan,tags,spec,generation,status,outputs,secret_refs,etag,created_at,updated_at,subscription_uid,subscription_name`

type rowScanner interface{ Scan(dest ...any) error }

func scanResource(row rowScanner) (domain.Resource, error) {
	var r domain.Resource
	var tags, spec, status, outputs, refs, created, updated string
	if err := row.Scan(&r.UID, &r.ID, &r.Name, &r.Provider, &r.Type, &r.APIVersion, &r.TenantUID, &r.ProjectUID, &r.GroupUID, &r.Tenant, &r.Project, &r.ResourceGroup, &r.Location, &r.Plan, &tags, &spec, &r.Generation, &status, &outputs, &refs, &r.ETag, &created, &updated, &r.SubscriptionUID, &r.Subscription); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Resource{}, ErrNotFound
		}
		return domain.Resource{}, err
	}
	_ = json.Unmarshal([]byte(tags), &r.Tags)
	r.Spec = json.RawMessage(spec)
	_ = json.Unmarshal([]byte(status), &r.Status)
	_ = json.Unmarshal([]byte(outputs), &r.Outputs)
	_ = json.Unmarshal([]byte(refs), &r.SecretRefs)
	r.CreatedAt = parseTS(created)
	r.UpdatedAt = parseTS(updated)
	return r, nil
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
	tags, _ := json.Marshal(r.Tags)
	status, _ := json.Marshal(r.Status)
	outputs, _ := json.Marshal(r.Outputs)
	refs, _ := json.Marshal(r.SecretRefs)
	spec := string(r.Spec)
	if spec == "" {
		spec = "{}"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO resources(`+resourceColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.UID, r.ID, r.Name, r.Provider, r.Type, r.APIVersion, r.TenantUID, r.ProjectUID, r.GroupUID, r.Tenant, r.Project, r.ResourceGroup,
		r.Location, r.Plan, string(tags), spec, r.Generation, string(status), string(outputs), string(refs), r.ETag, ts(r.CreatedAt), ts(r.UpdatedAt), r.SubscriptionUID, r.Subscription)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetResource(ctx context.Context, uid string) (domain.Resource, error) {
	return scanResource(s.db.QueryRowContext(ctx, `SELECT `+resourceColumns+` FROM resources WHERE uid=?`, uid))
}

func (s *Store) GetResourceByPath(ctx context.Context, tenant, project, group, provider, typ, name string) (domain.Resource, error) {
	return scanResource(s.db.QueryRowContext(ctx, `SELECT `+resourceColumns+` FROM resources WHERE tenant_name=? AND project_name=? AND group_name=? AND provider=? AND type=? AND name=?`,
		tenant, project, group, provider, typ, name))
}

func (s *Store) ListResources(ctx context.Context, tenantUID, projectUID, groupUID string) ([]domain.Resource, error) {
	q := `SELECT ` + resourceColumns + ` FROM resources WHERE 1=1`
	args := []any{}
	if tenantUID != "" {
		q += ` AND tenant_uid=?`
		args = append(args, tenantUID)
	}
	if projectUID != "" {
		q += ` AND project_uid=?`
		args = append(args, projectUID)
	}
	if groupUID != "" {
		q += ` AND group_uid=?`
		args = append(args, groupUID)
	}
	q += ` ORDER BY name`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Resource{}
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpdateResourceDesired(ctx context.Context, uid string, spec json.RawMessage, plan string, tags map[string]string, expectGeneration int64) (domain.Resource, error) {
	r, err := s.GetResource(ctx, uid)
	if err != nil {
		return domain.Resource{}, err
	}
	if expectGeneration != 0 && r.Generation != expectGeneration {
		return domain.Resource{}, ErrStaleGeneration
	}
	if len(spec) == 0 {
		spec = r.Spec
	}
	if plan == "" {
		plan = r.Plan
	}
	if tags == nil {
		tags = r.Tags
	}
	tagsRaw, _ := json.Marshal(tags)
	next := r.Generation + 1
	etag := strconv.FormatInt(next, 10)
	now := nowUTC()
	res, err := s.db.ExecContext(ctx, `UPDATE resources SET spec=?, plan=?, tags=?, generation=?, etag=?, updated_at=? WHERE uid=? AND generation=?`,
		string(spec), plan, string(tagsRaw), next, etag, ts(now), uid, r.Generation)
	if err != nil {
		return domain.Resource{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Resource{}, ErrStaleGeneration
	}
	return s.GetResource(ctx, uid)
}

func (s *Store) UpdateResourceObserved(ctx context.Context, uid string, generation int64, status domain.ResourceStatus, outputs map[string]any, secretRefs map[string]string) (domain.Resource, error) {
	r, err := s.GetResource(ctx, uid)
	if err != nil {
		return domain.Resource{}, err
	}
	if generation != r.Generation {
		return domain.Resource{}, ErrStaleGeneration
	}
	status.ObservedGeneration = generation
	statusRaw, _ := json.Marshal(status)
	outputsRaw, _ := json.Marshal(outputs)
	refsRaw, _ := json.Marshal(secretRefs)
	_, err = s.db.ExecContext(ctx, `UPDATE resources SET status=?, outputs=?, secret_refs=?, updated_at=? WHERE uid=? AND generation=?`,
		string(statusRaw), string(outputsRaw), string(refsRaw), ts(nowUTC()), uid, generation)
	if err != nil {
		return domain.Resource{}, err
	}
	return s.GetResource(ctx, uid)
}

func (s *Store) DeleteResource(ctx context.Context, uid string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM resources WHERE uid=?`, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

var _ = time.Now

func (s *Store) ListResourcesByProviderType(ctx context.Context, provider, typ string) ([]domain.Resource, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+resourceColumns+` FROM resources WHERE provider=? AND type=? ORDER BY name`, provider, typ)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Resource{}
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
