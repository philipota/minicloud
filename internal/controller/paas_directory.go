package controller

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/directorysync"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/store"
)

const paasDirectoryJobName = "directory-sync-paas"

// PaasDirectoryHandler reconciles MiniCloud directory accounts into dedicated
// PaaS resources implementing resources.DirectorySyncProvider (dev/git today).
type PaasDirectoryHandler struct {
	Store     *store.Store
	Resources *resources.Service
}

var _ jobs.Handler = (*PaasDirectoryHandler)(nil)

func NewPaasDirectoryHandler(st *store.Store, res *resources.Service) *PaasDirectoryHandler {
	return &PaasDirectoryHandler{Store: st, Resources: res}
}

func (h *PaasDirectoryHandler) Name() string                   { return paasDirectoryJobName }
func (h *PaasDirectoryHandler) DefaultInterval() time.Duration { return 30 * time.Second }
func (h *PaasDirectoryHandler) DefaultBatchSize() int          { return 100 }

func (h *PaasDirectoryHandler) Scopes(ctx context.Context) ([]jobs.Scope, error) {
	if h == nil || h.Store == nil {
		return nil, errors.New("paas directory: store required")
	}
	tenants, err := h.Store.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]jobs.Scope, 0, len(tenants))
	for _, t := range tenants {
		out = append(out, jobs.Scope{Key: "tenant:" + t.UID, TenantUID: t.UID})
	}
	return out, nil
}

func (h *PaasDirectoryHandler) Run(ctx context.Context, scope jobs.Scope, _ string) (jobs.Result, error) {
	result := jobs.Result{}
	if h == nil || h.Store == nil || h.Resources == nil {
		return result, errors.New("paas directory: store and resources required")
	}
	tenantUID := strings.TrimSpace(scope.TenantUID)
	if tenantUID == "" {
		return result, errors.New("paas directory: tenant scope required")
	}
	principals, err := h.Store.ListPrincipals(ctx, tenantUID)
	if err != nil {
		return result, err
	}
	type userProfile struct {
		principal domain.Principal
		groups    []string
	}
	users := make([]userProfile, 0)
	for _, p := range principals {
		if p.Kind == "user" && !p.Disabled {
			groups, gerr := h.Store.EffectiveGroups(ctx, tenantUID, p.UID)
			if gerr != nil {
				return result, gerr
			}
			users = append(users, userProfile{principal: p, groups: groups})
		}
	}
	allResources, err := h.Store.ListResources(ctx, tenantUID, "", "")
	if err != nil {
		return result, err
	}
	sort.Slice(allResources, func(i, j int) bool { return allResources[i].UID < allResources[j].UID })
	var failures []string
	for _, r := range allResources {
		if r.Provider != "dev" || r.Type != "git" || !h.Resources.SupportsDirectorySync(r.Provider, r.Type) {
			continue
		}
		clientID := gitDirectoryOIDCClientID(r)
		desired := make([]directorysync.Account, 0, len(users))
		for _, u := range users {
			roles := []string{}
			if clientID != "" && len(u.groups) > 0 {
				if resolved, rerr := h.Store.AppRolesForGroups(ctx, tenantUID, clientID, u.groups); rerr == nil {
					roles = resolved
				}
			}
			desired = append(desired, directorysync.Account{
				UID: u.principal.UID, TenantUID: tenantUID, PrincipalUID: u.principal.UID,
				ServiceID: "git", ExternalID: tenantUID + ":" + firstNonEmpty(u.principal.Subject, u.principal.UID) + "@git.minicloud",
				Status: "active", Name: u.principal.Name, Email: u.principal.Email,
				Groups: u.groups, Roles: roles,
			})
		}
		desiredState := directorysync.DesiredState{
			ServiceID: "git", InstanceID: r.UID, TenantUID: tenantUID, Kind: "paas", ClientID: clientID, Accounts: desired,
		}
		applied, serr := h.Resources.SyncDirectory(ctx, r, desiredState)
		result.Processed++
		if serr != nil {
			result.Failed++
			failures = append(failures, jobs.SanitizeError(serr))
			continue
		}
		result.Succeeded++
		result.Succeeded += applied.Succeeded
	}
	if len(failures) > 0 {
		return result, errors.New(strings.Join(failures, "; "))
	}
	return result, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func gitDirectoryOIDCClientID(r domain.Resource) string {
	var spec struct {
		OIDC *struct {
			ClientID string `json:"clientId"`
		} `json:"oidc"`
	}
	if len(r.Spec) > 0 && json.Unmarshal(r.Spec, &spec) == nil && spec.OIDC != nil {
		return strings.TrimSpace(spec.OIDC.ClientID)
	}
	return ""
}
