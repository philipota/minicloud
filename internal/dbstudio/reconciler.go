package dbstudio

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/store"
)

// Reconciler projects MiniCloud SQL resources and RBAC grants into an
// external governance PostgreSQL schema, provisioning dedicated read-only DB
// users for new or changed connections.
type Reconciler struct {
	store     *store.Store
	resources *resources.Service
	now       func() time.Time
}

func NewReconciler(st *store.Store, res *resources.Service) *Reconciler {
	return &Reconciler{store: st, resources: res, now: time.Now}
}

type readOnlyDatabaseProvider interface {
	ReadOnlyDatabaseAdmin(context.Context, domain.Resource) (providers.ReadOnlyDatabaseAdmin, error)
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

// SyncTenant reconciles one tenant. It is a no-op with a "not_configured"
// result when DB Studio is disabled or no governance DSN/key is configured.
func (r *Reconciler) SyncTenant(ctx context.Context, tenant domain.Tenant) (map[string]any, error) {
	if r == nil || r.store == nil || r.resources == nil {
		return map[string]any{"status": "not_configured"}, nil
	}
	cfg, _, err := LoadTenantConfig(ctx, r.store, tenant.UID)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled || strings.TrimSpace(GovernanceDSN()) == "" {
		return map[string]any{"status": "not_configured"}, nil
	}
	if strings.TrimSpace(cfg.SealerKID) == "" || strings.TrimSpace(cfg.SealerPublicKey) == "" {
		return nil, errors.New("dbstudio: clé publique de scellement non configurée")
	}
	pub, err := base64.RawURLEncoding.DecodeString(cfg.SealerPublicKey)
	if err != nil || len(pub) != 32 {
		return nil, errors.New("dbstudio: clé publique de scellement invalide")
	}
	pubObj, err := OpenPublisher(ctx, GovernanceConfig{DSN: GovernanceDSN(), Schema: cfg.GovernanceSchema, KID: cfg.SealerKID, PublicKey: pub})
	if err != nil {
		return nil, err
	}
	defer pubObj.Close()
	projection, err := BuildProjection(ctx, r.store, tenant, ProjectionOptions{Now: r.now, DefaultEnvironment: "other"})
	if err != nil {
		return nil, err
	}
	existing, err := pubObj.ExistingConnections(ctx)
	if err != nil {
		return nil, err
	}
	creds := map[string]ReadCredential{}
	for _, conn := range projection.Connections {
		desired, _ := json.Marshal(conn.Definition)
		if prev, ok := existing[conn.ID]; ok && prev.Engine == conn.Engine && prev.KID == cfg.SealerKID && string(prev.DefinitionJSON) == string(desired) {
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
		username := ReadOnlyUsernameForConnection(conn.ID)
		password, err := randomPassword()
		if err != nil {
			return nil, err
		}
		if err := admin.EnsureReadOnlyUser(ctx, res, username, password, []string{conn.Database}); err != nil {
			return nil, fmt.Errorf("provisionnement read-only pour %s: %w", conn.ID, err)
		}
		creds[conn.ID] = ReadCredential{User: username, Password: password}
	}
	previousSubjects, _ := pubObj.ExistingGrantSubjects(ctx)
	if err := pubObj.Apply(ctx, tenant.UID, projection, creds); err != nil {
		return nil, err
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
		} else if result != nil && result["status"] == "not_configured" {
			continue
		} else {
			synced++
		}
	}
	return synced, failed, errs
}
