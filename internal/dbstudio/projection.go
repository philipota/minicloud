package dbstudio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

// EffectiveSubject returns the MiniCloud Identity subject used as the OIDC
// sub and therefore as the LibreDB grant key.
func EffectiveSubject(p domain.Principal) string {
	if subject := strings.TrimSpace(p.Subject); subject != "" {
		return subject
	}
	return strings.TrimSpace(p.UID)
}

// SupportedSQLEngine maps a MiniCloud SQL provider/type pair to the LibreDB
// engine name. Only explicitly supported SQL types are accepted.
func SupportedSQLEngine(provider, typ string) (string, bool) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	typ = strings.ToLower(strings.TrimSpace(typ))
	switch provider {
	case "sql":
		switch typ {
		case "postgresql", "postgres":
			return "postgres", true
		case "mariadb", "mysql":
			return "mysql", true
		}
	case "db":
		switch typ {
		case "postgresql", "postgres":
			return "postgres", true
		}
	}
	return "", false
}

// ConnectionID returns the deterministic LibreDB connection ID for a resource
// and database. The result is lowercase and always shorter than 64 chars.
func ConnectionID(resourceUID, database string) string {
	sum := sha256.Sum256([]byte(resourceUID + "\x00" + database))
	return "mc-" + hex.EncodeToString(sum[:8])
}

// BuildProjection computes the secret-free LibreDB connections and RBAC grants
// for a tenant.
func BuildProjection(ctx context.Context, st *store.Store, tenant domain.Tenant, opts ProjectionOptions) (Projection, error) {
	opts = projNormalizeOptions(opts)

	projects, err := st.ListProjects(ctx, tenant.UID)
	if err != nil {
		return Projection{}, err
	}
	projectsByUID := make(map[string]domain.Project, len(projects))
	for _, project := range projects {
		projectsByUID[project.UID] = project
	}
	groupsByUID := make(map[string]domain.ResourceGroup)
	for _, project := range projects {
		groups, err := st.ListResourceGroups(ctx, project.UID)
		if err != nil {
			return Projection{}, err
		}
		for _, group := range groups {
			groupsByUID[group.UID] = group
		}
	}

	resources, err := st.ListResources(ctx, tenant.UID, "", "")
	if err != nil {
		return Projection{}, err
	}
	// Governance PostgreSQL resources backing a deployed Database Studio are
	// control-plane infrastructure and must never be exposed as user databases.
	governanceDBs := map[string]bool{}
	for _, r := range resources {
		if r.Provider != "dbstudio" || r.Type != "studio" {
			continue
		}
		if uid, ok := r.Outputs["governanceDatabaseUid"].(string); ok && strings.TrimSpace(uid) != "" {
			governanceDBs[strings.TrimSpace(uid)] = true
		}
	}
	resourceKey := func(r domain.Resource) string {
		return projResourceProjectName(r, projectsByUID) + "\x00" +
			projResourceGroupName(r, groupsByUID) + "\x00" + r.Name + "\x00" + r.UID
	}
	sort.SliceStable(resources, func(i, j int) bool {
		return resourceKey(resources[i]) < resourceKey(resources[j])
	})

	connections := make([]ConnectionSpec, 0)
	connsByResource := make(map[string][]ConnectionSpec)
	skipped := make([]ProjectionSkip, 0)
	for _, r := range resources {
		if governanceDBs[r.UID] {
			skipped = append(skipped, ProjectionSkip{
				ResourceUID:    r.UID,
				ConnectionName: r.Name,
				Reason:         "base de gouvernance DB Studio (non exposée)",
			})
			continue
		}
		engine, ok := SupportedSQLEngine(r.Provider, r.Type)
		if !ok {
			if projIsSQLProvider(r.Provider) {
				skipped = append(skipped, ProjectionSkip{
					ResourceUID:    r.UID,
					ConnectionName: r.Name,
					Reason:         "type SQL non supporté",
				})
			}
			continue
		}
		projectName := projResourceProjectName(r, projectsByUID)
		groupName := projResourceGroupName(r, groupsByUID)
		resourceLabel := strings.Join([]string{projectName, groupName, r.Name}, "/")

		databases := projExtractDatabases(r)
		if len(databases) == 0 {
			skipped = append(skipped, ProjectionSkip{
				ResourceUID:    r.UID,
				ConnectionName: resourceLabel,
				Reason:         "aucune base de données déclarée",
			})
			continue
		}

		host, port, reason := projResolveEndpoint(r, opts)
		if reason != "" {
			skipped = append(skipped, ProjectionSkip{
				ResourceUID:    r.UID,
				ConnectionName: resourceLabel,
				Reason:         reason,
			})
			continue
		}

		environment := projEnvironment(r.Tags, opts.DefaultEnvironment)
		groupLabel := projectName + " / " + groupName
		for _, database := range databases {
			sslMode := "verify-full"
			if opts.HostLoopback != "" && projIsLoopback(projNormalizeHost(projStringFromAny(r.Outputs["host"]))) {
				// The pod-local bridge terminates TLS to the SQL server.
				sslMode = "disable"
			}
			definition := map[string]any{
				"host":     host,
				"port":     port,
				"database": database,
				"ssl":      map[string]any{"mode": sslMode},
			}
			conn := ConnectionSpec{
				ID:            ConnectionID(r.UID, database),
				Name:          projConnectionName(projectName, groupName, r.Name, database, engine),
				Engine:        engine,
				Group:         groupLabel,
				Environment:   environment,
				Definition:    definition,
				ResourceUID:   r.UID,
				ResourceName:  r.Name,
				Project:       projectName,
				ResourceGroup: groupName,
				Database:      database,
			}
			connections = append(connections, conn)
			connsByResource[r.UID] = append(connsByResource[r.UID], conn)
		}
	}
	sort.SliceStable(connections, func(i, j int) bool {
		a, b := connections[i], connections[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.ResourceGroup != b.ResourceGroup {
			return a.ResourceGroup < b.ResourceGroup
		}
		if a.ResourceName != b.ResourceName {
			return a.ResourceName < b.ResourceName
		}
		if a.Database != b.Database {
			return a.Database < b.Database
		}
		return a.ID < b.ID
	})
	sort.SliceStable(skipped, func(i, j int) bool {
		a, b := skipped[i], skipped[j]
		if a.ResourceUID != b.ResourceUID {
			return a.ResourceUID < b.ResourceUID
		}
		if a.ConnectionName != b.ConnectionName {
			return a.ConnectionName < b.ConnectionName
		}
		return a.Reason < b.Reason
	})

	principals, err := st.ListPrincipals(ctx, tenant.UID)
	if err != nil {
		return Projection{}, err
	}
	allAssignments, err := st.ListRoleAssignments(ctx, tenant.UID)
	if err != nil {
		return Projection{}, err
	}
	customRoles := map[string][]rbac.Action{}
	roleDefs, err := st.ListRoleDefinitionsForTenant(ctx, tenant.UID)
	if err != nil {
		return Projection{}, err
	}
	for _, def := range roleDefs {
		perms := make([]rbac.Action, 0, len(def.Permissions))
		for _, perm := range def.Permissions {
			perms = append(perms, rbac.Action(perm))
		}
		customRoles[def.Name] = perms
	}

	now := opts.Now()
	grants := make([]GrantSpec, 0)
	grantSeen := make(map[string]bool)
	tenantScope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: tenant.UID}
	for _, p := range principals {
		if p.Kind != "user" || p.Disabled {
			continue
		}
		subject := EffectiveSubject(p)
		if subject == "" {
			continue
		}
		groups, gerr := st.EffectiveGroups(ctx, tenant.UID, p.UID)
		if gerr != nil {
			groups = append([]string(nil), p.Groups...)
		}

		assignments, err := st.ListRoleAssignmentsFor(ctx, p.UID)
		if err != nil {
			return Projection{}, err
		}
		seen := make(map[string]bool, len(assignments))
		for _, a := range assignments {
			seen[a.UID] = true
		}
		addAssignments := func(uid string) error {
			list, err := st.ListRoleAssignmentsFor(ctx, uid)
			if err != nil {
				return err
			}
			for _, a := range list {
				if !seen[a.UID] {
					assignments = append(assignments, a)
					seen[a.UID] = true
				}
			}
			return nil
		}
		for _, g := range groups {
			if local, err := st.GetGroupByName(ctx, tenant.UID, g); err == nil {
				if err := addAssignments(local.UID); err != nil {
					return Projection{}, err
				}
			}
			// Compatibilité avec les assignments historiques stockés par nom de groupe.
			for _, a := range allAssignments {
				if a.PrincipalUID == g && !seen[a.UID] {
					assignments = append(assignments, a)
					seen[a.UID] = true
				}
			}
		}

		if !rbac.AuthorizeWithRoles(assignments, groups, rbac.ActionSharedDBStudioUse, tenantScope, customRoles) {
			continue
		}
		for _, r := range resources {
			resourceConns := connsByResource[r.UID]
			if len(resourceConns) == 0 {
				continue
			}
			scope := rbac.Scope{
				Type:             domain.ScopeResource,
				TenantUID:        tenant.UID,
				ProjectUID:       r.ProjectUID,
				ResourceGroupUID: r.GroupUID,
				ResourceUID:      r.UID,
			}
			if !rbac.AuthorizeWithRoles(assignments, groups, rbac.ActionDatabasesRead, scope, customRoles) {
				continue
			}
			for _, conn := range resourceConns {
				key := subject + "\x00" + conn.ID
				if grantSeen[key] {
					continue
				}
				grantSeen[key] = true
				grants = append(grants, GrantSpec{
					Subject:      subject,
					ConnectionID: conn.ID,
					Level:        "read",
					GrantedAt:    now,
					ExpiresAt:    nil,
				})
			}
		}
	}
	sort.SliceStable(grants, func(i, j int) bool {
		if grants[i].Subject != grants[j].Subject {
			return grants[i].Subject < grants[j].Subject
		}
		return grants[i].ConnectionID < grants[j].ConnectionID
	})

	return Projection{Connections: connections, Grants: grants, Skipped: skipped}, nil
}

func projNormalizeOptions(opts ProjectionOptions) ProjectionOptions {
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	opts.InternalDomain = strings.TrimSpace(opts.InternalDomain)
	env := strings.ToLower(strings.TrimSpace(opts.DefaultEnvironment))
	if !projAllowedEnvironment(env) {
		env = "other"
	}
	opts.DefaultEnvironment = env
	return opts
}

func projIsSQLProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "sql", "db":
		return true
	default:
		return false
	}
}

func projResourceProjectName(r domain.Resource, projects map[string]domain.Project) string {
	if project, ok := projects[r.ProjectUID]; ok && strings.TrimSpace(project.Name) != "" {
		return project.Name
	}
	return r.Project
}

func projResourceGroupName(r domain.Resource, groups map[string]domain.ResourceGroup) string {
	if group, ok := groups[r.GroupUID]; ok && strings.TrimSpace(group.Name) != "" {
		return group.Name
	}
	return r.ResourceGroup
}

var projectionDBNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)

func projExtractDatabases(r domain.Resource) []string {
	set := make(map[string]bool)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if projectionDBNameRE.MatchString(name) {
			set[name] = true
		}
	}
	for _, name := range projExtractSpecDatabases(r.Spec) {
		add(name)
	}
	for _, name := range projStringsFromAny(r.Outputs["sqlManagedDatabases"]) {
		add(name)
	}
	if len(set) == 0 {
		add(projStringFromAny(r.Outputs["database"]))
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func projExtractSpecDatabases(raw json.RawMessage) []string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil
	}
	dbRaw, ok := top["databases"]
	if !ok || len(bytes.TrimSpace(dbRaw)) == 0 || bytes.Equal(bytes.TrimSpace(dbRaw), []byte("null")) {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(dbRaw, &items); err != nil {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		var single string
		if err := json.Unmarshal(item, &single); err == nil {
			out = append(out, single)
			continue
		}
		var obj struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(item, &obj); err == nil && strings.TrimSpace(obj.Name) != "" {
			out = append(out, obj.Name)
		}
	}
	return out
}

func projStringsFromAny(value any) []string {
	switch v := value.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return []string{v}
	default:
		return nil
	}
}

func projStringFromAny(value any) string {
	if s, ok := value.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func projResolveEndpoint(r domain.Resource, opts ProjectionOptions) (string, int, string) {
	if loopback := projNormalizeHost(opts.HostLoopback); loopback != "" {
		publishedHost := projNormalizeHost(projStringFromAny(r.Outputs["host"]))
		if projIsLoopback(publishedHost) {
			if !projValidHost(loopback) {
				return "", 0, "adresse interne invalide"
			}
			port, ok := projParsePort(r.Outputs["port"])
			if !ok || port <= 0 {
				port, ok = projParsePort(r.Outputs["internalPort"])
			}
			if !ok || port <= 0 || port > 65535 {
				return "", 0, "port interne manquant"
			}
			return loopback, port, ""
		}
	}
	host := projStringFromAny(r.Outputs["internalHost"])
	if host == "" {
		host = projStringFromAny(r.Outputs["host"])
	}
	host = projNormalizeHost(host)
	if host == "" {
		return "", 0, "hôte interne manquant"
	}
	if projIsLoopback(host) && !projAllowLoopback(opts) {
		return "", 0, "adresse interne manquante (loopback)"
	}
	if !projValidHost(host) {
		return "", 0, "hôte interne invalide"
	}

	port, ok := projParsePort(r.Outputs["internalPort"])
	if !ok || port <= 0 {
		port, ok = projParsePort(r.Outputs["port"])
	}
	if !ok || port <= 0 {
		if projHasOutputValue(r.Outputs, "internalPort") || projHasOutputValue(r.Outputs, "port") {
			return "", 0, "port interne invalide"
		}
		return "", 0, "port interne manquant"
	}
	if port > 65535 {
		return "", 0, "port interne invalide"
	}
	return host, port, ""
}

func projNormalizeHost(host string) string {
	host = strings.TrimSpace(host)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	return host
}

func projIsLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}

func projAllowLoopback(opts ProjectionOptions) bool {
	domainName := strings.ToLower(strings.TrimSpace(opts.InternalDomain))
	return domainName == "localhost" || domainName == "127.0.0.1" || domainName == "::1"
}

func projValidHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if strings.ContainsAny(host, " \t\r\n/\\@?#") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return true
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

func projParsePort(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int8:
		return int(v), true
	case int16:
		return int(v), true
	case int32:
		return int(v), true
	case int64:
		return int(v), true
	case uint:
		if uint64(v) > uint64(math.MaxInt) {
			return 0, false
		}
		return int(v), true
	case uint8:
		return int(v), true
	case uint16:
		return int(v), true
	case uint32:
		if uint64(v) > uint64(math.MaxInt) {
			return 0, false
		}
		return int(v), true
	case uint64:
		if v > uint64(math.MaxInt) {
			return 0, false
		}
		return int(v), true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
			return 0, false
		}
		return int(f), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) {
			return 0, false
		}
		if v > float64(math.MaxInt) || v < float64(math.MinInt) {
			return 0, false
		}
		return int(v), true
	case json.Number:
		n, err := strconv.Atoi(v.String())
		if err != nil {
			return 0, false
		}
		return n, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

func projHasOutputValue(outputs map[string]any, key string) bool {
	value, ok := outputs[key]
	if !ok || value == nil {
		return false
	}
	if s, isString := value.(string); isString && strings.TrimSpace(s) == "" {
		return false
	}
	return true
}

func projAllowedEnvironment(env string) bool {
	switch env {
	case "production", "staging", "development", "local", "other":
		return true
	default:
		return false
	}
}

func projEnvironment(tags map[string]string, fallback string) string {
	if tags != nil {
		if raw, ok := tags["environment"]; ok {
			env := strings.ToLower(strings.TrimSpace(raw))
			if projAllowedEnvironment(env) {
				return env
			}
		}
	}
	fallback = strings.ToLower(strings.TrimSpace(fallback))
	if projAllowedEnvironment(fallback) {
		return fallback
	}
	return "other"
}

func projConnectionName(project, group, resource, database, engine string) string {
	name := fmt.Sprintf("%s/%s/%s/%s (%s)", project, group, resource, database, engine)
	if utf8.RuneCountInString(name) <= 128 {
		return name
	}
	runes := []rune(name)
	return string(runes[:128])
}
