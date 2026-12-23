package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

type armResourceResponse struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	Location   string            `json:"location,omitempty"`
	Tags       map[string]string `json:"tags,omitempty"`
	ETag       string            `json:"etag,omitempty"`
	Properties map[string]any    `json:"properties"`
}

type armProjectGroup struct {
	project domain.Project
	group   domain.ResourceGroup
}

type armOrgScope struct {
	tenant domain.Tenant
	groups []armProjectGroup
}

type armResourceMatch struct {
	project  domain.Project
	group    domain.ResourceGroup
	resource domain.Resource
}

// AzureARMHandler returns a minimal ARM-like read router wrapped in MiniCloud
// authentication. It accepts ARM resource and collection paths (optionally
// prefixed by /api/v1/resources), resolves them through the existing store and
// enforces MiniCloud RBAC.
func (s *Server) AzureARMHandler() http.Handler {
	return s.auth(s.handleAzureARM)
}

func azureARMPath(r *http.Request) string {
	path := r.URL.Path
	for _, prefix := range []string{"/api/v1/resources", "/api/v1/resources", "/api/v1/resources"} {
		if path == prefix {
			return "/"
		}
		if strings.HasPrefix(path, prefix+"/") {
			return strings.TrimPrefix(path, prefix)
		}
	}
	return path
}

func (s *Server) handleAzureARM(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		azurecompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	path := azureARMPath(r)
	if id, err := azurecompat.ParseResourceID(path); err == nil {
		if id.SubscriptionID == "" || id.ResourceGroup == "" || id.ProviderNamespace == "" {
			azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "The provided resource ID is not valid.")
			return
		}
		s.handleARMResourceGet(w, r, p, id)
		return
	}
	if collection, err := azurecompat.ParseCollectionPath(path); err == nil {
		if collection.SubscriptionID == "" || collection.ResourceGroup == "" || collection.ProviderNamespace == "" {
			azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "The provided resource ID is not valid.")
			return
		}
		s.handleARMCollectionList(w, r, p, collection)
		return
	}
	azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "The provided resource ID is not valid.")
}

func (s *Server) resolveARMOrgScope(ctx context.Context, p auth.Principal, subscriptionRef, groupRef string) (armOrgScope, int, string, string) {
	tenant, err := s.deps.Store.GetTenant(ctx, p.TenantUID)
	if err != nil {
		return armOrgScope{}, http.StatusNotFound, "SubscriptionNotFound", "The subscription could not be found."
	}
	subscription, err := s.deps.Store.GetSubscription(ctx, tenant.UID, subscriptionRef)
	if err != nil {
		return armOrgScope{}, http.StatusNotFound, "SubscriptionNotFound", "The subscription could not be found."
	}
	projects, err := s.deps.Store.ListProjectsBySubscription(ctx, tenant.UID, subscription.UID)
	if err != nil {
		return armOrgScope{}, http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
	groups := make([]armProjectGroup, 0)
	for _, project := range projects {
		group, gerr := s.deps.Store.GetResourceGroup(ctx, project.UID, groupRef)
		if gerr == nil {
			groups = append(groups, armProjectGroup{project: project, group: group})
		}
	}
	if len(groups) == 0 {
		return armOrgScope{}, http.StatusNotFound, "ResourceGroupNotFound", "The resource group could not be found."
	}
	return armOrgScope{tenant: tenant, groups: groups}, 0, "", ""
}

func (s *Server) handleARMResourceGet(w http.ResponseWriter, r *http.Request, p auth.Principal, id azurecompat.ResourceID) {
	org, status, code, message := s.resolveARMOrgScope(r.Context(), p, id.SubscriptionID, id.ResourceGroup)
	if status != 0 {
		azurecompat.WriteErrorForRequest(w, r, status, code, message)
		return
	}
	provider := id.ProviderNamespace
	resourceType := id.RelativeType()
	resourceName := id.NamePath()
	matches := make([]armResourceMatch, 0, len(org.groups))
	for _, candidate := range org.groups {
		resource, err := s.deps.Store.GetResourceByPath(r.Context(), org.tenant.Name, candidate.project.Name, candidate.group.Name, provider, resourceType, resourceName)
		if err == nil {
			matches = append(matches, armResourceMatch{project: candidate.project, group: candidate.group, resource: resource})
		}
	}
	if len(matches) == 0 {
		azurecompat.WriteErrorForRequest(w, r, http.StatusNotFound, "ResourceNotFound", "The resource could not be found.")
		return
	}
	if len(matches) > 1 {
		azurecompat.WriteErrorForRequest(w, r, http.StatusConflict, "AmbiguousResourceId", "The resource ID matches more than one resource.")
		return
	}
	match := matches[0]
	scope := rbac.Scope{
		Type:             domain.ScopeResource,
		TenantUID:        org.tenant.UID,
		ProjectUID:       match.project.UID,
		ResourceGroupUID: match.group.UID,
		ResourceUID:      match.resource.UID,
	}
	if !s.azureScopedAllowed(p, azurecompat.ServiceManagement, rbac.ActionResourcesRead, scope) {
		azurecompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}
	azurecompat.SetAzureResponseHeaders(w, r)
	if match.resource.ETag != "" {
		w.Header().Set(azurecompat.HeaderETag, `"`+match.resource.ETag+`"`)
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, armResourceProjection(id.String(), match.resource))
}

func (s *Server) handleARMCollectionList(w http.ResponseWriter, r *http.Request, p auth.Principal, collection azurecompat.ResourceCollection) {
	if len(collection.ParentSegments) > 0 {
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "Child resource collections are not supported.")
		return
	}
	org, status, code, message := s.resolveARMOrgScope(r.Context(), p, collection.SubscriptionID, collection.ResourceGroup)
	if status != 0 {
		azurecompat.WriteErrorForRequest(w, r, status, code, message)
		return
	}
	items := make([]armResourceResponse, 0)
	for _, candidate := range org.groups {
		resources, err := s.deps.Store.ListResources(r.Context(), org.tenant.UID, candidate.project.UID, candidate.group.UID)
		if err != nil {
			azurecompat.WriteErrorForRequest(w, r, http.StatusInternalServerError, "InternalError", "The server encountered an internal error.")
			return
		}
		for _, resource := range resources {
			if resource.Provider != collection.ProviderNamespace || resource.Type != collection.ResourceType {
				continue
			}
			scope := rbac.Scope{
				Type:             domain.ScopeResource,
				TenantUID:        org.tenant.UID,
				ProjectUID:       candidate.project.UID,
				ResourceGroupUID: candidate.group.UID,
				ResourceUID:      resource.UID,
			}
			if !s.azureScopedAllowed(p, azurecompat.ServiceManagement, rbac.ActionResourcesRead, scope) {
				continue
			}
			armID, err := azurecompat.NewResourceID(collection.SubscriptionID, candidate.group.Name, resource.Provider, resource.Type, resource.Name)
			id := ""
			if err == nil {
				id = armID.String()
			}
			items = append(items, armResourceProjection(id, resource))
		}
	}
	azurecompat.SetAzureResponseHeaders(w, r)
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"value": items})
}

func armResourceProjection(id string, resource domain.Resource) armResourceResponse {
	properties := map[string]any{
		"resourceUid":       resource.UID,
		"provisioningState": resource.Status.ProvisioningState,
		"plan":              resource.Plan,
		"generation":        resource.Generation,
		"spec":              resource.Spec,
		"status":            resource.Status,
		"outputs":           resource.Outputs,
	}
	if resource.Subscription != "" {
		properties["subscription"] = resource.Subscription
	}
	if resource.Project != "" {
		properties["project"] = resource.Project
	}
	if resource.ResourceGroup != "" {
		properties["resourceGroup"] = resource.ResourceGroup
	}
	etag := ""
	if resource.ETag != "" {
		etag = `"` + resource.ETag + `"`
	}
	return armResourceResponse{
		ID:         id,
		Name:       resource.Name,
		Type:       resource.Provider + "/" + resource.Type,
		Location:   resource.Location,
		Tags:       resource.Tags,
		ETag:       etag,
		Properties: properties,
	}
}
