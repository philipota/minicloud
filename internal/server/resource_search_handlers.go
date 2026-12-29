package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func resourceRBACScope(r domain.Resource) rbac.Scope {
	return rbac.Scope{Type: domain.ScopeResource, TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ResourceGroupUID: r.GroupUID, ResourceUID: r.UID}
}

func matchesResourceQuery(r domain.Resource, q string) bool {
	if q == "" {
		return true
	}
	parts := []string{r.Name, r.UID, r.ID, r.Provider, r.Type, r.Plan, r.Project, r.ResourceGroup, r.Tenant}
	for k, v := range r.Tags {
		parts = append(parts, k, v)
	}
	return strings.Contains(strings.ToLower(strings.Join(parts, " ")), q)
}

// resourceSummary is the opt-in lightweight representation returned when
// ?summary=true is requested: no spec, outputs or secret references.
type resourceSummary struct {
	UID             string                `json:"uid"`
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Provider        string                `json:"provider"`
	Type            string                `json:"type"`
	APIVersion      string                `json:"apiVersion"`
	Tenant          string                `json:"tenant"`
	TenantUID       string                `json:"tenantUid,omitempty"`
	Subscription    string                `json:"subscription,omitempty"`
	SubscriptionUID string                `json:"subscriptionUid,omitempty"`
	Project         string                `json:"project"`
	ProjectUID      string                `json:"projectUid,omitempty"`
	ResourceGroup   string                `json:"resourceGroup"`
	GroupUID        string                `json:"groupUid,omitempty"`
	Location        string                `json:"location"`
	Plan            string                `json:"plan"`
	Tags            map[string]string     `json:"tags,omitempty"`
	Generation      int64                 `json:"generation"`
	Status          domain.ResourceStatus `json:"status"`
	ETag            string                `json:"etag,omitempty"`
	CreatedAt       time.Time             `json:"createdAt,omitempty"`
	UpdatedAt       time.Time             `json:"updatedAt,omitempty"`
}

func summarizeResource(r domain.Resource) resourceSummary {
	return resourceSummary{
		UID: r.UID, ID: r.ID, Name: r.Name, Provider: r.Provider, Type: r.Type,
		APIVersion: r.APIVersion, Tenant: r.Tenant, TenantUID: r.TenantUID,
		Subscription: r.Subscription, SubscriptionUID: r.SubscriptionUID,
		Project: r.Project, ProjectUID: r.ProjectUID, ResourceGroup: r.ResourceGroup,
		GroupUID: r.GroupUID, Location: r.Location, Plan: r.Plan, Tags: r.Tags,
		Generation: r.Generation, Status: r.Status, ETag: r.ETag,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func (s *Server) handleTenantResourcesList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	items, err := s.deps.Store.ListResources(r.Context(), ten.UID, "", "")
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	subRef := strings.TrimSpace(r.URL.Query().Get("subscription"))
	var sub *domain.Subscription
	projectSet := map[string]bool{}
	if subRef != "" {
		found, err := s.deps.Store.GetSubscription(r.Context(), ten.UID, subRef)
		if err != nil {
			writeErr(w, 404, "not_found", "souscription introuvable", nil)
			return
		}
		sub = &found
		projects, _ := s.deps.Store.ListProjectsBySubscription(r.Context(), ten.UID, found.UID)
		for _, proj := range projects {
			projectSet[proj.UID] = true
		}
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	typeFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	// Load the authorization snapshot once per request instead of querying
	// assignments/groups for every resource in the response.
	az := s.loadAuthz(r.Context(), p)
	filtered := make([]domain.Resource, 0, len(items))
	for _, res := range items {
		if sub != nil && !projectSet[res.ProjectUID] && res.SubscriptionUID != sub.UID {
			continue
		}
		if typeFilter != "" && strings.ToLower(res.Provider+"/"+res.Type) != typeFilter {
			continue
		}
		if !az.can(rbac.ActionResourcesRead, resourceRBACScope(res)) {
			continue
		}
		if !matchesResourceQuery(res, q) {
			continue
		}
		filtered = append(filtered, redactResourceForAPI(res))
	}
	window, total := pageSlice(filtered, page)
	summary := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("summary")), "true")
	var out any
	if summary {
		summaries := make([]resourceSummary, 0, len(window))
		for _, res := range window {
			summaries = append(summaries, summarizeResource(res))
		}
		out = summaries
	} else {
		out = window
	}
	resp := map[string]any{"items": out, "total": total}
	applyPageMeta(resp, page, len(window), total)
	if sub != nil {
		resp["subscription"] = sub
	}
	writeJSON(w, 200, resp)
}

func (s *Server) tenantResourceWithAuthz(w http.ResponseWriter, r *http.Request, az *authzContext) (domain.Resource, bool) {
	pr, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != pr.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Resource{}, false
	}
	res, err := s.deps.Store.GetResource(r.Context(), r.PathValue("uid"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && res.TenantUID != ten.UID) {
		writeErr(w, 404, "not_found", "ressource introuvable", nil)
		return domain.Resource{}, false
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return domain.Resource{}, false
	}
	if s.forbidWithAuthz(w, az, rbac.ActionResourcesRead, resourceRBACScope(res)) {
		return domain.Resource{}, false
	}
	return res, true
}

func (s *Server) tenantResource(w http.ResponseWriter, r *http.Request) (domain.Resource, bool) {
	pr, _ := s.principal(r)
	return s.tenantResourceWithAuthz(w, r, s.loadAuthz(r.Context(), pr))
}

func (s *Server) handleTenantResourceGet(w http.ResponseWriter, r *http.Request) {
	res, ok := s.tenantResource(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, redactResourceForAPI(res))
}

func activityPageMeta(resp map[string]any, prefix string, page pageRequest, count, total int) {
	if !page.Enabled {
		return
	}
	hasMore := page.Offset+count < total
	nextCursor := ""
	if hasMore {
		nextCursor = encodePageCursor(page.Offset + count)
		resp[prefix+"NextCursor"] = nextCursor
	}
	resp[prefix+"Total"] = total
	resp[prefix+"HasMore"] = hasMore
	resp[prefix+"Limit"] = page.Limit
	resp[prefix+"Offset"] = page.Offset
	pageMeta := map[string]any{
		"limit": page.Limit, "offset": page.Offset, "total": total, "count": count, "hasMore": hasMore,
	}
	if nextCursor != "" {
		pageMeta["nextCursor"] = nextCursor
	}
	resp[prefix+"Page"] = pageMeta
}

func (s *Server) handleTenantResourceActivity(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	az := s.loadAuthz(r.Context(), p)
	res, ok := s.tenantResourceWithAuthz(w, r, az)
	if !ok {
		return
	}
	opPage, err := parsePageRequestWith(r, "operationsLimit", "operationsOffset", "operationsCursor")
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	auditPage, err := parsePageRequestWith(r, "auditLimit", "auditOffset", "auditCursor")
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	opLimit, opOffset := 0, 0
	if opPage.Enabled {
		opLimit, opOffset = opPage.Limit, opPage.Offset
	}
	ops, opTotal, _ := s.deps.Store.ListOperationsFilteredPage(r.Context(), res.ProjectUID, res.UID, "", opLimit, opOffset)
	if ops == nil {
		ops = []domain.Operation{}
	}
	auditEvents := []domain.AuditEvent{}
	auditTotal := 0
	if az.can(rbac.ActionAuditRead, resourceRBACScope(res)) {
		auditLimit, auditOffset := 500, 0
		if auditPage.Enabled {
			auditLimit, auditOffset = auditPage.Limit, auditPage.Offset
		}
		auditEvents, auditTotal, _ = s.deps.Store.ListAuditFilteredPage(r.Context(), res.TenantUID, res.ProjectUID, res.UID, auditLimit, auditOffset)
		if auditEvents == nil {
			auditEvents = []domain.AuditEvent{}
		}
	}
	resp := map[string]any{"operations": ops, "audit": auditEvents}
	activityPageMeta(resp, "operations", opPage, len(ops), opTotal)
	activityPageMeta(resp, "audit", auditPage, len(auditEvents), auditTotal)
	writeJSON(w, 200, resp)
}
