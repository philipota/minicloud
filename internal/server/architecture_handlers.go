package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

type architectureNode struct {
	ID              string                 `json:"id"`
	Kind            string                 `json:"kind"`
	UID             string                 `json:"uid,omitempty"`
	Name            string                 `json:"name"`
	Label           string                 `json:"label,omitempty"`
	Subtitle        string                 `json:"subtitle,omitempty"`
	Provider        string                 `json:"provider,omitempty"`
	Type            string                 `json:"type,omitempty"`
	Plan            string                 `json:"plan,omitempty"`
	Location        string                 `json:"location,omitempty"`
	Exposure        string                 `json:"exposure,omitempty"`
	Provisioning    string                 `json:"provisioningState,omitempty"`
	Health          string                 `json:"health,omitempty"`
	Subscription    string                 `json:"subscription,omitempty"`
	SubscriptionUID string                 `json:"subscriptionUid,omitempty"`
	Project         string                 `json:"project,omitempty"`
	ResourceGroup   string                 `json:"resourceGroup,omitempty"`
	ProjectUID      string                 `json:"projectUid,omitempty"`
	GroupUID        string                 `json:"groupUid,omitempty"`
	Tags            map[string]string      `json:"tags,omitempty"`
	Outputs         map[string]any         `json:"outputs,omitempty"`
	Endpoints       []architectureEndpoint `json:"endpoints,omitempty"`
}

type architectureEndpoint struct {
	Name       string `json:"name"`
	Address    string `json:"address"`
	Protocol   string `json:"protocol,omitempty"`
	Visibility string `json:"visibility"`
	TLS        bool   `json:"tls,omitempty"`
	Source     string `json:"source,omitempty"`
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

func architecturePort(value any) string {
	switch v := value.(type) {
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case string:
		return strings.TrimSpace(v)
	case nil:
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func architectureSpecMap(res domain.Resource) map[string]any {
	var spec map[string]any
	_ = json.Unmarshal(res.Spec, &spec)
	if spec == nil {
		spec = map[string]any{}
	}
	return spec
}

// architectureEffectiveExposure normalizes spec.exposure and keeps the same
// fallback classification used by the portal's cloud view.
func architectureEffectiveExposure(res domain.Resource) string {
	spec := architectureSpecMap(res)
	exposure := strings.ToLower(strings.TrimSpace(fmt.Sprint(spec["exposure"])))
	if exposure == "public" {
		return "public"
	}
	if exposure == "private" || exposure == "internal" {
		return "private"
	}
	switch res.Provider + "/" + res.Type {
	case "compute/container-app", "web/static", "network/dns-zone", "network/vpn":
		return "public"
	default:
		return "private"
	}
}

func architectureEndpointProtocol(provider, typ string) string {
	switch provider {
	case "sql", "db":
		return typ
	case "storage":
		if typ == "s3" {
			return "s3"
		}
		return "http"
	case "messaging":
		switch typ {
		case "broker", "artemis", "mqtt":
			return "mqtt"
		case "eventbroker":
			return "nats"
		}
		return typ
	case "network":
		switch typ {
		case "dns-zone":
			return "dns"
		case "vpn":
			return "wireguard"
		}
		return "tcp"
	case "security":
		return "https"
	case "compute", "web", "dev", "notify":
		return "http"
	}
	return "tcp"
}

func architectureRelativePath(outputs map[string]any) string {
	for _, key := range []string{"appUrl", "docsUrl", "webdavUrl", "gitUrl", "apiUrl", "consoleUrl"} {
		if value, ok := outputs[key].(string); ok {
			value = strings.TrimSpace(value)
			if strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//") {
				return value
			}
		}
	}
	return ""
}

// architectureEndpoints derives the public and private endpoints exposed by a
// resource from its actual outputs and spec.exposure. It never fabricates a
// hostname: missing outputs yield no endpoint.
func architectureEndpoints(res domain.Resource) []architectureEndpoint {
	spec := architectureSpecMap(res)
	outputs := res.Outputs
	if outputs == nil {
		outputs = map[string]any{}
	}
	exposure := architectureEffectiveExposure(res)
	endpoints := []architectureEndpoint{}
	seen := map[string]bool{}
	add := func(ep architectureEndpoint) {
		if ep.Address == "" || ep.Visibility == "" {
			return
		}
		key := ep.Visibility + "|" + ep.Name + "|" + ep.Protocol + "|" + ep.Address
		if seen[key] {
			return
		}
		seen[key] = true
		endpoints = append(endpoints, ep)
	}

	host, _ := outputs["host"].(string)
	host = strings.TrimSpace(host)
	port := architecturePort(outputs["port"])
	hasHostPort := host != "" && port != ""
	if hasHostPort {
		address := host + ":" + port
		proto := architectureEndpointProtocol(res.Provider, res.Type)
		specTLS, _ := spec["tls"].(bool)
		if proto == "http" {
			path := architectureRelativePath(outputs)
			privTLS := specTLS
			privScheme := "http"
			if privTLS {
				privScheme = "https"
			}
			add(architectureEndpoint{Name: "http", Address: privScheme + "://" + address + path, Protocol: privScheme, Visibility: "private", TLS: privTLS, Source: "outputs.host"})
			if exposure == "public" {
				publicAddress := "https://" + address + path
				if publicHost := strings.TrimSpace(fmt.Sprint(spec["host"])); publicHost != "" && publicHost != "<nil>" && !strings.Contains(publicHost, "://") && !strings.ContainsAny(publicHost, " /") {
					publicAddress = "https://" + publicHost + path
				}
				add(architectureEndpoint{Name: "https", Address: publicAddress, Protocol: "https", Visibility: "public", TLS: true, Source: "exposure"})
			}
		} else {
			add(architectureEndpoint{Name: proto, Address: address, Protocol: proto, Visibility: "private", TLS: specTLS, Source: "outputs.host"})
			if exposure == "public" {
				add(architectureEndpoint{Name: proto, Address: address, Protocol: proto, Visibility: "public", TLS: true, Source: "exposure"})
			}
		}
	}

	if vaultURI, ok := outputs["vaultUri"].(string); ok && strings.TrimSpace(vaultURI) != "" {
		add(architectureEndpoint{Name: "vault", Address: strings.TrimSpace(vaultURI), Protocol: "https", Visibility: exposure, TLS: true, Source: "outputs.vaultUri"})
	}
	if res.Provider == "network" && res.Type == "dns-zone" {
		if zone, ok := outputs["zone"].(string); ok && strings.TrimSpace(zone) != "" {
			add(architectureEndpoint{Name: "dns-zone", Address: strings.TrimSpace(zone), Protocol: "dns", Visibility: "public", Source: "outputs.zone"})
		}
	}
	if !hasHostPort {
		for _, key := range []string{"appUrl", "docsUrl", "webdavUrl", "gitUrl", "apiUrl", "consoleUrl"} {
			value, ok := outputs[key].(string)
			if !ok || !(strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")) {
				continue
			}
			proto := "http"
			tls := false
			if strings.HasPrefix(value, "https://") {
				proto = "https"
				tls = true
			}
			add(architectureEndpoint{Name: strings.TrimSuffix(key, "Url"), Address: value, Protocol: proto, Visibility: exposure, TLS: tls, Source: "outputs." + key})
		}
	}
	sort.SliceStable(endpoints, func(i, j int) bool {
		if endpoints[i].Visibility != endpoints[j].Visibility {
			return endpoints[i].Visibility == "public"
		}
		return endpoints[i].Name < endpoints[j].Name
	})
	return endpoints
}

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
	_, _ = s.deps.Store.EnsureDefaultSubscription(r.Context(), ten.UID)
	allSubs, err := s.deps.Store.ListSubscriptions(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	subByUID := map[string]domain.Subscription{}
	for _, sub := range allSubs {
		subByUID[sub.UID] = sub
	}
	var filterSub *domain.Subscription
	if ref := strings.TrimSpace(r.URL.Query().Get("subscription")); ref != "" {
		sub, err := s.deps.Store.GetSubscription(r.Context(), ten.UID, ref)
		if err != nil {
			writeErr(w, 404, "not_found", "souscription introuvable", nil)
			return
		}
		filterSub = &sub
		subByUID = map[string]domain.Subscription{sub.UID: sub}
	}
	projects, err := s.deps.Store.ListProjects(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if filterSub != nil {
		projects, err = s.deps.Store.ListProjectsBySubscription(r.Context(), ten.UID, filterSub.UID)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
	}
	allResources, err := s.deps.Store.ListResources(r.Context(), ten.UID, "", "")
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	projectSet := map[string]bool{}
	for _, proj := range projects {
		projectSet[proj.UID] = true
	}
	visibleResources := make([]domain.Resource, 0, len(allResources))
	visibleProject := map[string]bool{}
	visibleGroup := map[string]bool{}
	for _, res := range allResources {
		if filterSub != nil && !projectSet[res.ProjectUID] {
			continue
		}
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
		"resources": len(visibleResources), "projects": 0, "groups": 0, "subscriptions": 0,
		"healthy": 0, "attention": 0, "relations": 0, "publicEndpoints": 0, "privateEndpoints": 0,
	}
	tenantID := architectureNodeID("tenant", ten.UID)
	nodes = append(nodes, architectureNode{ID: tenantID, Kind: "tenant", UID: ten.UID, Name: ten.Name, Label: "Tenant", Subtitle: ten.Name})
	addedSubs := map[string]bool{}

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
		sub, hasSub := subByUID[proj.SubscriptionUID]
		if !hasSub {
			for _, candidate := range subByUID {
				sub = candidate
				hasSub = true
				break
			}
		}
		if hasSub && !addedSubs[sub.UID] {
			addedSubs[sub.UID] = true
			summary["subscriptions"]++
			subID := architectureNodeID("subscription", sub.UID)
			nodes = append(nodes, architectureNode{
				ID: subID, Kind: "subscription", UID: sub.UID, Name: sub.Name, Label: "Souscription",
				Subtitle: sub.Name, Subscription: sub.Name, SubscriptionUID: sub.UID,
			})
			edges = append(edges, architectureEdge{ID: "contains:" + tenantID + "->" + subID, From: tenantID, To: subID, Kind: "contains", Label: "souscription"})
		}
		summary["projects"]++
		projID := architectureNodeID("project", proj.UID)
		parentID := tenantID
		if hasSub {
			parentID = architectureNodeID("subscription", sub.UID)
		}
		nodes = append(nodes, architectureNode{
			ID: projID, Kind: "project", UID: proj.UID, Name: proj.Name, Label: "Projet",
			Subtitle: proj.Name, Subscription: sub.Name, SubscriptionUID: sub.UID,
			Project: proj.Name, ProjectUID: proj.UID,
		})
		edges = append(edges, architectureEdge{ID: "contains:" + parentID + "->" + projID, From: parentID, To: projID, Kind: "contains", Label: "projet"})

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
				Subtitle: proj.Name + " / " + g.Name, Subscription: sub.Name, SubscriptionUID: sub.UID,
				Project: proj.Name, ResourceGroup: g.Name, ProjectUID: proj.UID, GroupUID: g.UID,
			})
			edges = append(edges, architectureEdge{ID: "contains:" + projID + "->" + groupID, From: projID, To: groupID, Kind: "contains", Label: "resource group"})
			for _, res := range visibleResources {
				if res.GroupUID != g.UID {
					continue
				}
				resID := architectureNodeID("resource", res.UID)
				typeLabel := res.Provider + "/" + res.Type
				serviceSubtitle := res.Provider + "/" + res.Type
				if s.deps.Catalog != nil {
					if rt, err := s.deps.Catalog.Get(res.Provider, res.Type); err == nil {
						typeLabel = rt.Name
						if rt.Service != "" {
							serviceSubtitle = rt.Service
							if rt.ServiceVersion != "" {
								serviceSubtitle += " · " + rt.ServiceVersion
							}
						}
					}
				}
				exposure := architectureEffectiveExposure(res)
				endpoints := architectureEndpoints(res)
				for _, ep := range endpoints {
					if ep.Visibility == "public" {
						summary["publicEndpoints"]++
					} else {
						summary["privateEndpoints"]++
					}
				}
				nodes = append(nodes, architectureNode{
					ID: resID, Kind: "resource", UID: res.UID, Name: res.Name, Label: typeLabel,
					Subtitle: serviceSubtitle, Provider: res.Provider, Type: res.Type,
					Plan: res.Plan, Location: res.Location, Exposure: exposure, Provisioning: res.Status.ProvisioningState, Health: res.Status.Health,
					Subscription: sub.Name, SubscriptionUID: sub.UID, Project: res.Project, ResourceGroup: res.ResourceGroup,
					ProjectUID: res.ProjectUID, GroupUID: res.GroupUID, Tags: res.Tags, Outputs: redactResourceOutputsForAPI(res.Outputs), Endpoints: endpoints,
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
