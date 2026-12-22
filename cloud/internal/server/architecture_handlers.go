package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
)

type architectureNode struct {
	ID            string            `json:"id"`
	Kind          string            `json:"kind"`
	UID           string            `json:"uid,omitempty"`
	Name          string            `json:"name"`
	Label         string            `json:"label,omitempty"`
	Subtitle      string            `json:"subtitle,omitempty"`
	Provider      string            `json:"provider,omitempty"`
	Type          string            `json:"type,omitempty"`
	Plan          string            `json:"plan,omitempty"`
	Location      string            `json:"location,omitempty"`
	Exposure      string            `json:"exposure,omitempty"`
	Provisioning  string            `json:"provisioningState,omitempty"`
	Health        string            `json:"health,omitempty"`
	Project       string            `json:"project,omitempty"`
	ResourceGroup string            `json:"resourceGroup,omitempty"`
	ProjectUID    string            `json:"projectUid,omitempty"`
	GroupUID      string            `json:"groupUid,omitempty"`
	Tags          map[string]string `json:"tags,omitempty"`
	Outputs       map[string]any    `json:"outputs,omitempty"`
}

type architectureEdge struct {
	ID    string `json:"id"`
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Label string `json:"label,omitempty"`
}

type architectureGraph struct {
	TenantUID string             `json:"tenantUid"`
	Tenant    string             `json:"tenant"`
	Nodes     []architectureNode `json:"nodes"`
	Edges     []architectureEdge `json:"edges"`
	Summary   map[string]int     `json:"summary"`
}

type containerAppSpecRef struct {
	Vault   string `json:"vault"`
	Secrets []struct {
		Name string `json:"name"`
	} `json:"secrets"`
}

func architectureNodeID(kind, uid string) string { return kind + ":" + uid }

// architectureDependencies derives known relationships between resources from
// their declared specs. It is intentionally conservative: only explicit
// references are turned into edges.
func architectureDependencies(resources []domain.Resource) []architectureEdge {
	byProject := map[string][]domain.Resource{}
	for _, r := range resources {
		byProject[r.ProjectUID] = append(byProject[r.ProjectUID], r)
	}
	edges := []architectureEdge{}
	seen := map[string]bool{}
	for _, app := range resources {
		if app.Provider != "compute" || app.Type != "container-app" {
			continue
		}
		var spec containerAppSpecRef
		if err := json.Unmarshal(app.Spec, &spec); err != nil || len(spec.Secrets) == 0 {
			continue
		}
		var vaults []domain.Resource
		for _, candidate := range byProject[app.ProjectUID] {
			if candidate.Provider == "security" && candidate.Type == "keyvault" {
				if spec.Vault == "" || candidate.Name == spec.Vault {
					vaults = append(vaults, candidate)
				}
			}
		}
		if len(vaults) != 1 {
			continue
		}
		vault := vaults[0]
		names := make([]string, 0, len(spec.Secrets))
		for _, s := range spec.Secrets {
			if strings.TrimSpace(s.Name) != "" {
				names = append(names, s.Name)
			}
		}
		sort.Strings(names)
		from := architectureNodeID("resource", app.UID)
		to := architectureNodeID("resource", vault.UID)
		key := from + "->" + to
		if seen[key] {
			continue
		}
		seen[key] = true
		label := "secret"
		if len(names) == 1 {
			label = "secret : " + names[0]
		} else if len(names) > 1 {
			label = fmt.Sprintf("%d secrets : %s", len(names), strings.Join(names, ", "))
		}
		edges = append(edges, architectureEdge{ID: "secret:" + app.UID + "->" + vault.UID, From: from, To: to, Kind: "secret", Label: label})
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges
}

func (s *Server) handleTenantArchitecture(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	projects, err := s.deps.Store.ListProjects(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	allResources, err := s.deps.Store.ListResources(r.Context(), ten.UID, "", "")
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	visibleResources := make([]domain.Resource, 0, len(allResources))
	visibleProject := map[string]bool{}
	visibleGroup := map[string]bool{}
	for _, res := range allResources {
		if !s.allowed(p, rbac.ActionResourcesRead, resourceRBACScope(res)) {
			continue
		}
		visibleResources = append(visibleResources, res)
		visibleProject[res.ProjectUID] = true
		visibleGroup[res.GroupUID] = true
	}

	nodes := []architectureNode{}
	edges := []architectureEdge{}
	summary := map[string]int{
		"resources": len(visibleResources),
		"projects":  0,
		"groups":    0,
		"healthy":   0,
		"attention": 0,
		"relations": 0,
	}
	tenantID := architectureNodeID("tenant", ten.UID)
	nodes = append(nodes, architectureNode{ID: tenantID, Kind: "tenant", UID: ten.UID, Name: ten.Name, Label: "Tenant", Subtitle: ten.Name})

	for _, proj := range projects {
		projScope := rbac.Scope{Type: domain.ScopeProject, TenantUID: ten.UID, ProjectUID: proj.UID}
		projectAllowed := s.allowed(p, rbac.ActionResourcesRead, projScope)
		groups, err := s.deps.Store.ListResourceGroups(r.Context(), proj.UID)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		projHasVisibleGroup := false
		for _, g := range groups {
			if visibleGroup[g.UID] {
				projHasVisibleGroup = true
				break
			}
		}
		if !projectAllowed && !visibleProject[proj.UID] && !projHasVisibleGroup {
			continue
		}
		summary["projects"]++
		projID := architectureNodeID("project", proj.UID)
		nodes = append(nodes, architectureNode{
			ID: projID, Kind: "project", UID: proj.UID, Name: proj.Name, Label: "Projet",
			Subtitle: proj.Name, Project: proj.Name, ProjectUID: proj.UID,
		})
		edges = append(edges, architectureEdge{ID: "contains:" + tenantID + "->" + projID, From: tenantID, To: projID, Kind: "contains", Label: "projet"})

		for _, g := range groups {
			groupScope := rbac.Scope{Type: domain.ScopeResourceGroup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: g.UID}
			groupAllowed := projectAllowed || s.allowed(p, rbac.ActionResourcesRead, groupScope)
			if !groupAllowed && !visibleGroup[g.UID] {
				continue
			}
			summary["groups"]++
			groupID := architectureNodeID("resource_group", g.UID)
			nodes = append(nodes, architectureNode{
				ID: groupID, Kind: "resource_group", UID: g.UID, Name: g.Name, Label: "Resource group",
				Subtitle: proj.Name + " / " + g.Name, Project: proj.Name, ResourceGroup: g.Name,
				ProjectUID: proj.UID, GroupUID: g.UID,
			})
			edges = append(edges, architectureEdge{ID: "contains:" + projID + "->" + groupID, From: projID, To: groupID, Kind: "contains", Label: "resource group"})
			for _, res := range visibleResources {
				if res.GroupUID != g.UID {
					continue
				}
				resID := architectureNodeID("resource", res.UID)
				typeLabel := res.Provider + "/" + res.Type
				if s.deps.Catalog != nil {
					if rt, err := s.deps.Catalog.Get(res.Provider, res.Type); err == nil {
						typeLabel = rt.Name
					}
				}
				exposure := ""
				var spec map[string]any
				if json.Unmarshal(res.Spec, &spec) == nil {
					if v, ok := spec["exposure"].(string); ok {
						exposure = v
					}
				}
				nodes = append(nodes, architectureNode{
					ID: resID, Kind: "resource", UID: res.UID, Name: res.Name, Label: typeLabel,
					Subtitle: res.Provider + "/" + res.Type, Provider: res.Provider, Type: res.Type,
					Plan: res.Plan, Location: res.Location, Exposure: exposure, Provisioning: res.Status.ProvisioningState, Health: res.Status.Health,
					Project: res.Project, ResourceGroup: res.ResourceGroup, ProjectUID: res.ProjectUID,
					GroupUID: res.GroupUID, Tags: res.Tags, Outputs: res.Outputs,
				})
				edges = append(edges, architectureEdge{ID: "contains:" + groupID + "->" + resID, From: groupID, To: resID, Kind: "contains", Label: typeLabel})
				if strings.EqualFold(res.Status.Health, "healthy") && strings.EqualFold(res.Status.ProvisioningState, "succeeded") {
					summary["healthy"]++
				} else {
					summary["attention"]++
				}
			}
		}
	}
	depEdges := architectureDependencies(visibleResources)
	edges = append(edges, depEdges...)
	summary["relations"] = len(depEdges)
	writeJSON(w, 200, architectureGraph{TenantUID: ten.UID, Tenant: ten.Name, Nodes: nodes, Edges: edges, Summary: summary})
}
