package terraform

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type Scope struct {
	Tenant       domain.Tenant
	Project      string
	Group        string
	Provider     string
	Type         string
	ResourceName string
	IncludeRBAC  bool
}

func hclString(v string) string {
	v = strings.ReplaceAll(v, "${", "$${")
	v = strings.ReplaceAll(v, "%{", "%%{")
	return strconv.Quote(v)
}

func label(base string, used map[string]int) string {
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" || (out[0] >= '0' && out[0] <= '9') {
		out = "r_" + out
	}
	used[out]++
	if used[out] > 1 {
		out = fmt.Sprintf("%s_%d", out, used[out])
	}
	return out
}

// Export generates reusable OpenTofu/Terraform HCL for a tenant, project,
// resource group or single resource. Secrets are never included.
func Export(ctx context.Context, st *store.Store, scope Scope) (string, error) {
	tenant := scope.Tenant
	projects, err := st.ListProjects(ctx, tenant.UID)
	if err != nil {
		return "", err
	}
	if scope.Project != "" {
		found := false
		for _, p := range projects {
			if p.Name == scope.Project || p.UID == scope.Project {
				projects = []domain.Project{p}
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("projet introuvable: %s", scope.Project)
		}
	}
	type groupData struct {
		group     domain.ResourceGroup
		project   domain.Project
		resources []domain.Resource
	}
	var selectedGroups []groupData
	var allProjects []domain.Project
	var resourceByUID = map[string]domain.Resource{}
	var projectByUID = map[string]domain.Project{}
	var groupByUID = map[string]domain.ResourceGroup{}
	for _, p := range projects {
		groups, err := st.ListResourceGroups(ctx, p.UID)
		if err != nil {
			return "", err
		}
		if scope.Group != "" {
			var filtered []domain.ResourceGroup
			for _, g := range groups {
				if g.Name == scope.Group || g.UID == scope.Group {
					filtered = append(filtered, g)
				}
			}
			if len(filtered) == 0 {
				return "", fmt.Errorf("resource group introuvable: %s", scope.Group)
			}
			groups = filtered
		}
		projectUsed := false
		for _, g := range groups {
			rs, err := st.ListResources(ctx, tenant.UID, p.UID, g.UID)
			if err != nil {
				return "", err
			}
			if scope.ResourceName != "" {
				var filtered []domain.Resource
				for _, r := range rs {
					if r.Name == scope.ResourceName && (scope.Provider == "" || r.Provider == scope.Provider) && (scope.Type == "" || r.Type == scope.Type) {
						filtered = append(filtered, r)
					}
				}
				if len(filtered) == 0 {
					continue
				}
				rs = filtered
			}
			if len(rs) == 0 && scope.ResourceName != "" {
				continue
			}
			projectUsed = true
			projectByUID[p.UID] = p
			groupByUID[g.UID] = g
			for _, r := range rs {
				resourceByUID[r.UID] = r
			}
			selectedGroups = append(selectedGroups, groupData{group: g, project: p, resources: rs})
		}
		if scope.Group == "" && scope.ResourceName == "" {
			projectUsed = true
		}
		if projectUsed {
			allProjects = append(allProjects, p)
		}
	}
	if scope.ResourceName != "" && len(resourceByUID) == 0 {
		return "", fmt.Errorf("ressource introuvable: %s", scope.ResourceName)
	}
	used := map[string]int{}
	projectLabels := map[string]string{}
	groupLabels := map[string]string{}
	resourceLabels := map[string]string{}
	for _, p := range allProjects {
		projectLabels[p.UID] = label("project_"+p.Name, used)
	}
	for _, gd := range selectedGroups {
		groupLabels[gd.group.UID] = label("rg_"+gd.project.Name+"_"+gd.group.Name, used)
	}
	for _, r := range resourceByUID {
		resourceLabels[r.UID] = label("res_"+r.Name, used)
	}

	includedAssignments := []domain.RoleAssignment{}
	selectedUIDs := map[string]bool{tenant.UID: true}
	for uid := range projectLabels {
		selectedUIDs[uid] = true
	}
	for uid := range groupLabels {
		selectedUIDs[uid] = true
	}
	for uid := range resourceLabels {
		selectedUIDs[uid] = true
	}
	var assignments []domain.RoleAssignment
	var groups []domain.Principal
	var roles []domain.RoleDefinition
	var sps []domain.Principal
	referenced := map[string]bool{}
	if scope.IncludeRBAC {
		assignments, _ = st.ListRoleAssignments(ctx, tenant.UID)
		for _, a := range assignments {
			if a.ScopeType == string(domain.ScopeTenant) && scope.Project == "" && scope.Group == "" && scope.ResourceName == "" {
				includedAssignments = append(includedAssignments, a)
				referenced[a.PrincipalUID] = true
			} else if selectedUIDs[a.ScopeUID] && !(a.ScopeType == string(domain.ScopeTenant) && (scope.Project != "" || scope.Group != "" || scope.ResourceName != "")) {
				includedAssignments = append(includedAssignments, a)
				referenced[a.PrincipalUID] = true
			}
		}
		groups, _ = st.ListGroups(ctx, tenant.UID)
		allPrincipals, _ := st.ListPrincipals(ctx, tenant.UID)
		for _, pr := range allPrincipals {
			if pr.Kind == "service_principal" {
				sps = append(sps, pr)
			}
		}
		roleDefs, _ := st.ListRoleDefinitionsForTenant(ctx, tenant.UID)
		roles = append(roles, roleDefs...)
	}
	groupLabel := map[string]string{}
	spLabel := map[string]string{}
	roleLabel := map[string]string{}
	for _, g := range groups {
		groupLabel[g.UID] = label("group_"+g.Name, used)
	}
	for _, sp := range sps {
		spLabel[sp.UID] = label("sp_"+sp.Name, used)
	}
	for _, r := range roles {
		roleLabel[r.Name] = label("role_"+r.Name, used)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Generated by MiniCloud Terraform exporter\n")
	fmt.Fprintf(&b, "terraform {\n  required_providers {\n    minicloud = {\n      source = \"minicloud/minicloud\"\n    }\n  }\n}\n\n")
	fmt.Fprintf(&b, "variable \"minicloud_endpoint\" {\n  type = string\n}\n\nvariable \"minicloud_token\" {\n  type      = string\n  sensitive = true\n}\n\n")
	fmt.Fprintf(&b, "provider \"minicloud\" {\n  endpoint = var.minicloud_endpoint\n"+"  tok"+"en    = var.minicloud_"+"token\n  tenant   = %s\n}\n\n", hclString(tenant.Name))
	for _, p := range allProjects {
		fmt.Fprintf(&b, "resource \"minicloud_project\" %s {\n  name = %s\n}\n\n", hclString(projectLabels[p.UID]), hclString(p.Name))
	}
	for _, gd := range selectedGroups {
		fmt.Fprintf(&b, "resource \"minicloud_resource_group\" %s {\n  project = minicloud_project.%s.name\n  name    = %s\n}\n\n", hclString(groupLabels[gd.group.UID]), projectLabels[gd.project.UID], hclString(gd.group.Name))
	}
	// deterministic resource order
	resUIDs := make([]string, 0, len(resourceByUID))
	for uid := range resourceByUID {
		resUIDs = append(resUIDs, uid)
	}
	sort.Strings(resUIDs)
	for _, uid := range resUIDs {
		r := resourceByUID[uid]
		fmt.Fprintf(&b, "resource \"minicloud_resource\" %s {\n", hclString(resourceLabels[r.UID]))
		fmt.Fprintf(&b, "  project        = minicloud_project.%s.name\n", projectLabels[r.ProjectUID])
		fmt.Fprintf(&b, "  resource_group = minicloud_resource_group.%s.name\n", groupLabels[r.GroupUID])
		fmt.Fprintf(&b, "  provider_type  = %s\n  type           = %s\n  name           = %s\n  plan           = %s\n", hclString(r.Provider), hclString(r.Type), hclString(r.Name), hclString(r.Plan))
		spec := string(r.Spec)
		if spec == "" {
			spec = "{}"
		}
		fmt.Fprintf(&b, "  spec           = %s\n", hclString(spec))
		if r.Location != "" {
			fmt.Fprintf(&b, "  location       = %s\n", hclString(r.Location))
		}
		if len(r.Tags) > 0 {
			fmt.Fprintf(&b, "  tags = {\n")
			keys := make([]string, 0, len(r.Tags))
			for k := range r.Tags {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "    %s = %s\n", hclString(k), hclString(r.Tags[k]))
			}
			fmt.Fprintf(&b, "  }\n")
		}
		fmt.Fprintf(&b, "}\n\n")
	}
	for _, def := range roles {
		fmt.Fprintf(&b, "resource \"minicloud_role\" %s {\n  name = %s\n  permissions = [", hclString(roleLabel[def.Name]), hclString(def.Name))
		for i, perm := range def.Permissions {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(hclString(perm))
		}
		fmt.Fprintf(&b, "]\n}\n\n")
	}
	for _, g := range groups {
		if label := groupLabel[g.UID]; label != "" {
			fmt.Fprintf(&b, "resource \"minicloud_group\" %s {\n  name = %s\n}\n\n", hclString(label), hclString(g.Name))
		}
	}
	for _, sp := range sps {
		if label := spLabel[sp.UID]; label != "" {
			fmt.Fprintf(&b, "resource \"minicloud_service_principal\" %s {\n  name = %s\n}\n\n", hclString(label), hclString(sp.Name))
		}
	}
	scopeRef := func(scopeType, scopeUID string) string {
		switch domain.ScopeType(scopeType) {
		case domain.ScopeProject:
			if l := projectLabels[scopeUID]; l != "" {
				return "minicloud_project." + l + ".uid"
			}
		case domain.ScopeResourceGroup:
			if l := groupLabels[scopeUID]; l != "" {
				return "minicloud_resource_group." + l + ".uid"
			}
		case domain.ScopeResource:
			if l := resourceLabels[scopeUID]; l != "" {
				return "minicloud_resource." + l + ".uid"
			}
		}
		return hclString(scopeUID)
	}
	principalRef := func(uid string) string {
		if l := spLabel[uid]; l != "" {
			return "minicloud_service_principal." + l + ".uid"
		}
		if l := groupLabel[uid]; l != "" {
			return "minicloud_group." + l + ".uid"
		}
		return hclString(uid)
	}
	for i, a := range includedAssignments {
		lbl := label(fmt.Sprintf("assignment_%s_%d", a.Role, i+1), used)
		fmt.Fprintf(&b, "resource \"minicloud_role_assignment\" %s {\n  principal_uid = %s\n  role          = %s\n  scope_type    = %s\n  scope_uid     = %s\n}\n\n", hclString(lbl), principalRef(a.PrincipalUID), hclString(a.Role), hclString(a.ScopeType), scopeRef(a.ScopeType, a.ScopeUID))
	}
	return b.String(), nil
}

func isBuiltin(role string) bool {
	switch role {
	case "owner", "contributor", "operator", "reader":
		return true
	}
	return false
}
