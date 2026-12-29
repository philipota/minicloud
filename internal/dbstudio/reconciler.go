package dbstudio

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// Reconciler projects MiniCloud SQL resources and RBAC grants into a
// governance PostgreSQL schema (either deployed as a dbstudio/studio resource
// or configured through MINICLOUD_DBSTUDIO_GOVERNANCE_DSN), provisioning
// dedicated read-only DB users for new or changed connections.
type Reconciler struct {
	store         *store.Store
	resources     *resources.Service
	secrets       *secrets.Service
	now           func() time.Time
	openPublisher func(context.Context, GovernanceConfig) (governancePublisher, error)
}

func NewReconciler(st *store.Store, res *resources.Service, secServices ...*secrets.Service) *Reconciler {
	var sec *secrets.Service
	if len(secServices) > 0 {
		sec = secServices[0]
	}
	return &Reconciler{store: st, resources: res, secrets: sec, now: time.Now, openPublisher: defaultOpenPublisher}
}

func (r *Reconciler) governanceDSN(ctx context.Context, tenantUID string) string {
	if r == nil {
		return ""
	}
	return ResolveGovernanceDSN(ctx, r.store, r.secrets, tenantUID)
}

type readOnlyDatabaseProvider interface {
	ReadOnlyDatabaseAdmin(context.Context, domain.Resource) (providers.ReadOnlyDatabaseAdmin, error)
}

type governancePublisher interface {
	ExistingConnections(context.Context) (map[string]ReadCredentialBinding, error)
	ExistingGrantSubjects(context.Context) ([]string, error)
	Apply(context.Context, string, Projection, map[string]ReadCredential) error
	PublishSettings(context.Context, map[string]any) error
	PublishCanary(context.Context) error
	RevokeSessions(context.Context, []string, time.Time) error
	Close()
}

func defaultOpenPublisher(ctx context.Context, cfg GovernanceConfig) (governancePublisher, error) {
	return OpenPublisher(ctx, cfg)
}

func (r *Reconciler) publisherForConfig(ctx context.Context, tenantUID string, cfg TenantConfig) (governancePublisher, error) {
	if strings.TrimSpace(cfg.SealerKID) == "" || strings.TrimSpace(cfg.SealerPublicKey) == "" {
		return nil, errors.New("dbstudio: clé publique de scellement non configurée")
	}
	pub, err := base64.RawURLEncoding.DecodeString(cfg.SealerPublicKey)
	if err != nil || len(pub) != 32 {
		return nil, errors.New("dbstudio: clé publique de scellement invalide")
	}
	opener := r.openPublisher
	if opener == nil {
		opener = defaultOpenPublisher
	}
	return opener(ctx, GovernanceConfig{DSN: r.governanceDSN(ctx, tenantUID), Schema: cfg.GovernanceSchema, KID: cfg.SealerKID, PublicKey: pub})
}

func randomPassword() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func ReadOnlyUsernameForConnection(connectionID string) string {
	clean := strings.TrimPrefix(connectionID, "mc-")
	if len(clean) > 16 {
		clean = clean[:16]
	}
	return "mc_ro_" + clean
}

// cleanupReadOnlyUsers revokes stale read-only users best-effort. Missing
// resources are treated as cleaned; any provider, admin or revocation failure
// keeps the state entry so the next reconciliation can retry it.
func (r *Reconciler) cleanupReadOnlyUsers(ctx context.Context, stale []staleReadOnlyUser) map[string]connectionLifecycleState {
	failed := map[string]connectionLifecycleState{}
	if len(stale) == 0 || r == nil || r.store == nil || r.resources == nil {
		for _, item := range stale {
			failed[item.StateKey] = item.Entry
		}
		return failed
	}
	type cachedResource struct {
		resource domain.Resource
		missing  bool
		err      error
	}
	type cachedAdmin struct {
		admin providers.ReadOnlyDatabaseAdmin
		err   error
	}
	resourceCache := map[string]cachedResource{}
	adminCache := map[string]cachedAdmin{}
	for _, item := range stale {
		entry := item.Entry
		entry.ResourceUID = strings.TrimSpace(entry.ResourceUID)
		entry.Database = strings.TrimSpace(entry.Database)
		entry.Username = strings.TrimSpace(entry.Username)
		if entry.ResourceUID == "" || entry.Username == "" {
			continue
		}
		cached, ok := resourceCache[entry.ResourceUID]
		if !ok {
			res, err := r.store.GetResource(ctx, entry.ResourceUID)
			switch {
			case errors.Is(err, store.ErrNotFound):
				cached = cachedResource{missing: true}
			case err != nil:
				cached = cachedResource{err: err}
			default:
				cached = cachedResource{resource: res}
			}
			resourceCache[entry.ResourceUID] = cached
		}
		if cached.missing {
			continue
		}
		if cached.err != nil {
			failed[item.StateKey] = entry
			continue
		}
		adminEntry, ok := adminCache[entry.ResourceUID]
		if !ok {
			rawProv, found := r.resources.Provider(cached.resource.Provider, cached.resource.Type)
			if !found {
				adminEntry.err = errors.New("provider unavailable")
			} else if prov, ok := rawProv.(readOnlyDatabaseProvider); !ok {
				adminEntry.err = errors.New("provider does not support read-only users")
			} else if admin, err := prov.ReadOnlyDatabaseAdmin(ctx, cached.resource); err != nil {
				adminEntry.err = err
			} else {
				adminEntry.admin = admin
			}
			adminCache[entry.ResourceUID] = adminEntry
		}
		if adminEntry.err != nil || adminEntry.admin == nil {
			failed[item.StateKey] = entry
			continue
		}
		if err := adminEntry.admin.RevokeReadOnlyUser(ctx, cached.resource, entry.Username); err != nil {
			failed[item.StateKey] = entry
			continue
		}
	}
	return failed
}

// cleanupPublisherForDisabled opens the governance publisher to apply an empty
// projection. Clearing grants does not seal any credential, so a missing or
// invalid sealer key must not prevent fail-closed cleanup of a disabled service.
func (r *Reconciler) cleanupPublisherForDisabled(ctx context.Context, tenantUID string, cfg TenantConfig) (governancePublisher, error) {
	dsn := strings.TrimSpace(r.governanceDSN(ctx, tenantUID))
	if dsn == "" {
		return nil, errors.New("dbstudio: governance DSN not configured")
	}
	schema := strings.TrimSpace(cfg.GovernanceSchema)
	if schema == "" {
		schema = "bridge"
	}
	pubKey := make([]byte, 32)
	kid := ""
	if strings.TrimSpace(cfg.SealerKID) != "" && strings.TrimSpace(cfg.SealerPublicKey) != "" {
		if decoded, err := base64.RawURLEncoding.DecodeString(cfg.SealerPublicKey); err == nil && len(decoded) == 32 {
			pubKey = decoded
			kid = strings.TrimSpace(cfg.SealerKID)
		}
	}
	opener := r.openPublisher
	if opener == nil {
		opener = defaultOpenPublisher
	}
	return opener(ctx, GovernanceConfig{DSN: dsn, Schema: schema, KID: kid, PublicKey: pubKey})
}

func (r *Reconciler) clearGovernanceForDisabled(ctx context.Context, tenant domain.Tenant, cfg TenantConfig) (bool, error) {
	pubObj, err := r.cleanupPublisherForDisabled(ctx, tenant.UID, cfg)
	if err != nil {
		return false, err
	}
	defer pubObj.Close()
	previousSubjects, err := pubObj.ExistingGrantSubjects(ctx)
	if err != nil {
		return false, err
	}
	if err := pubObj.Apply(ctx, tenant.UID, Projection{}, nil); err != nil {
		return false, err
	}
	if len(previousSubjects) > 0 {
		if err := pubObj.RevokeSessions(ctx, previousSubjects, r.now()); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (r *Reconciler) syncDisabled(ctx context.Context, tenant domain.Tenant, cfg TenantConfig, state map[string]connectionLifecycleState, stateVersion int64) (map[string]any, error) {
	stale := computeStaleReadOnlyUsers(state, nil)
	failed := r.cleanupReadOnlyUsers(ctx, stale)
	nextState := map[string]connectionLifecycleState{}
	for key, entry := range failed {
		nextState[key] = entry
	}
	status := "not_configured"
	var governanceErr error
	if strings.TrimSpace(r.governanceDSN(ctx, tenant.UID)) != "" {
		configured, err := r.clearGovernanceForDisabled(ctx, tenant, cfg)
		if err != nil {
			governanceErr = err
		} else if configured {
			status = "disabled"
		}
	}
	var stateErr error
	if !lifecycleStateEqual(state, nextState) {
		stateErr = saveReconcilerState(ctx, r.store, tenant.UID, nextState, stateVersion)
	}
	if governanceErr != nil {
		return nil, governanceErr
	}
	if stateErr != nil {
		return nil, stateErr
	}
	return map[string]any{"status": status}, nil
}

// SyncTenant reconciles one tenant. It is a no-op with a "not_configured"
// result when DB Studio is enabled but no governance DSN/key is configured.
// When disabled, governance grants are cleared when possible and recorded
// read-only users are revoked.
func (r *Reconciler) SyncTenant(ctx context.Context, tenant domain.Tenant) (map[string]any, error) {
	if r == nil || r.store == nil || r.resources == nil {
		return map[string]any{"status": "not_configured"}, nil
	}
	cfg, _, err := LoadTenantConfig(ctx, r.store, tenant.UID)
	if err != nil {
		return nil, err
	}
	state, stateVersion, err := loadReconcilerState(ctx, r.store, tenant.UID)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return r.syncDisabled(ctx, tenant, cfg, state, stateVersion)
	}
	if strings.TrimSpace(r.governanceDSN(ctx, tenant.UID)) == "" {
		return map[string]any{"status": "not_configured"}, nil
	}
	pubObj, err := r.publisherForConfig(ctx, tenant.UID, cfg)
	if err != nil {
		return nil, err
	}
	defer pubObj.Close()
	projection, err := BuildProjection(ctx, r.store, tenant, ProjectionOptions{
		Now:                r.now,
		DefaultEnvironment: "other",
		HostLoopback:       cloudruntime.RootlessHostLoopbackAddr,
	})
	if err != nil {
		return nil, err
	}
	existing, err := pubObj.ExistingConnections(ctx)
	if err != nil {
		return nil, err
	}
	currentState := connectionStateFromProjection(projection.Connections)
	stale := computeStaleReadOnlyUsers(state, currentState)
	creds := map[string]ReadCredential{}
	for _, conn := range projection.Connections {
		username := ReadOnlyUsernameForConnection(conn.ID)
		database := connectionSpecDatabase(conn)
		identityChanged := false
		if prevState, ok := state[conn.ID]; ok {
			if strings.TrimSpace(prevState.ResourceUID) != conn.ResourceUID ||
				strings.TrimSpace(prevState.Database) != database ||
				strings.TrimSpace(prevState.Username) != username {
				identityChanged = true
			}
		}
		if prev, ok := existing[conn.ID]; ok && !identityChanged && prev.Engine == conn.Engine && prev.KID == cfg.SealerKID && jsonDefinitionsEqual(prev.Definition, conn.Definition) {
			continue
		}
		res, err := r.store.GetResource(ctx, conn.ResourceUID)
		if err != nil {
			return nil, fmt.Errorf("ressource %s introuvable", conn.ResourceUID)
		}
		rawProv, ok := r.resources.Provider(res.Provider, res.Type)
		if !ok {
			return nil, fmt.Errorf("provider %s/%s introuvable", res.Provider, res.Type)
		}
		prov, ok := rawProv.(readOnlyDatabaseProvider)
		if !ok {
			return nil, fmt.Errorf("provider %s/%s ne supporte pas la lecture seule", res.Provider, res.Type)
		}
		admin, err := prov.ReadOnlyDatabaseAdmin(ctx, res)
		if err != nil {
			return nil, err
		}
		password, err := randomPassword()
		if err != nil {
			return nil, err
		}
		if err := admin.EnsureReadOnlyUser(ctx, res, username, password, []string{database}); err != nil {
			return nil, fmt.Errorf("provisionnement read-only pour %s: %w", conn.ID, err)
		}
		creds[conn.ID] = ReadCredential{User: username, Password: password}
	}
	// Persist the newly provisioned read-only users (and still-pending stale
	// entries) before publishing, so a failure between provisioning and Apply
	// cannot lose track of a DB user that may need revocation later.
	pendingStale := make(map[string]connectionLifecycleState, len(stale))
	for _, item := range stale {
		pendingStale[item.StateKey] = item.Entry
	}
	pendingState := mergeLifecycleState(currentState, pendingStale)
	if !lifecycleStateEqual(state, pendingState) {
		if err := saveReconcilerState(ctx, r.store, tenant.UID, pendingState, stateVersion); err != nil {
			return nil, err
		}
		stateVersion++
	}
	previousSubjects, _ := pubObj.ExistingGrantSubjects(ctx)
	if err := pubObj.Apply(ctx, tenant.UID, projection, creds); err != nil {
		return nil, err
	}
	failedStale := r.cleanupReadOnlyUsers(ctx, stale)
	nextState := mergeLifecycleState(currentState, failedStale)
	if !lifecycleStateEqual(pendingState, nextState) {
		if err := saveReconcilerState(ctx, r.store, tenant.UID, nextState, stateVersion); err != nil {
			return nil, err
		}
	}
	if err := pubObj.PublishSettings(ctx, map[string]any{
		"ai.enabled": false, "agent.enabled": false, "mcp.enabled": false,
		"query.timeoutMs": 60000, "provider.poolMaxPerUser": 3,
		"queryLog.statementCapture": "redacted", "queryLog.onSinkFailure": "refuse",
	}); err != nil {
		return nil, err
	}
	if err := pubObj.PublishCanary(ctx); err != nil {
		return nil, err
	}
	// Revoke Studio sessions of disabled users and of subjects that were
	// previously granted but no longer belong to an active tenant user (deleted
	// accounts). Active users who merely lost a DB permission keep their session
	// but lose the connection at the next snapshot.
	if principals, err := r.store.ListPrincipals(ctx, tenant.UID); err == nil {
		revokedSet := map[string]bool{}
		activeSubjects := map[string]bool{}
		for _, principal := range principals {
			if principal.Kind != "user" {
				continue
			}
			subject := EffectiveSubject(principal)
			if principal.Disabled {
				if subject != "" {
					revokedSet[subject] = true
				}
			} else if subject != "" {
				activeSubjects[subject] = true
			}
		}
		for _, subject := range previousSubjects {
			if subject != "" && !activeSubjects[subject] {
				revokedSet[subject] = true
			}
		}
		revoked := make([]string, 0, len(revokedSet))
		for subject := range revokedSet {
			revoked = append(revoked, subject)
		}
		if len(revoked) > 0 {
			if err := pubObj.RevokeSessions(ctx, revoked, r.now()); err != nil {
				return nil, err
			}
		}
	}
	return map[string]any{"status": "Succeeded", "connections": len(projection.Connections), "grants": len(projection.Grants), "synced": len(projection.Connections)}, nil
}

// ReconcileAll synchronizes every tenant for the controller loop.
func (r *Reconciler) ReconcileAll(ctx context.Context, now time.Time) (int, int, []string) {
	if r == nil || r.store == nil {
		return 0, 0, nil
	}
	tenants, err := r.store.ListTenants(ctx)
	if err != nil {
		return 0, 0, []string{"list tenants failed"}
	}
	synced, failed := 0, 0
	var errs []string
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			break
		}
		if result, err := r.SyncTenant(ctx, tenant); err != nil {
			failed++
			msg := strings.ToLower(strings.TrimSpace(err.Error()))
			if len(msg) > 200 {
				msg = msg[:200]
			}
			// Never include credential or DSN material in controller diagnostics.
			if strings.Contains(msg, "postgres://") || strings.Contains(msg, "postgresql://") || strings.Contains(msg, "password") {
				msg = "dbstudio sync failed"
			}
			errs = append(errs, msg)
		} else if result != nil && (result["status"] == "not_configured" || result["status"] == "disabled") {
			continue
		} else {
			synced++
		}
	}
	return synced, failed, errs
}
