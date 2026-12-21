package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/graphql-go/graphql"
	"github.com/graphql-go/graphql/language/ast"
	"github.com/graphql-go/graphql/language/parser"
	"github.com/philipota/arp-homelab/portal/internal/catalog"
)

type graphQLRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

const graphQLMaxDepth = 10

func writeGraphQLError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"errors": []map[string]any{{
			"message":    message,
			"extensions": map[string]any{"code": code},
		}},
	})
}

func graphQLOperationType(query, operationName string) (string, error) {
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		return "", err
	}
	hasMutation := false
	first := ""
	for _, def := range doc.Definitions {
		op, ok := def.(*ast.OperationDefinition)
		if !ok {
			continue
		}
		if operationName != "" {
			if op.Name != nil && op.Name.Value == operationName {
				return op.Operation, nil
			}
			continue
		}
		if first == "" {
			first = op.Operation
		}
		if op.Operation == ast.OperationTypeMutation {
			hasMutation = true
		}
	}
	if operationName != "" {
		return "", fmt.Errorf("opération GraphQL %q introuvable", operationName)
	}
	if hasMutation {
		return ast.OperationTypeMutation, nil
	}
	if first == "" {
		return "", errors.New("aucune opération GraphQL")
	}
	return first, nil
}

func graphQLSelectionDepth(set *ast.SelectionSet, fragments map[string]*ast.FragmentDefinition, active map[string]bool, depth int) int {
	if set == nil {
		return depth
	}
	max := depth
	for _, selection := range set.Selections {
		switch node := selection.(type) {
		case *ast.Field:
			d := depth + 1
			if node.SelectionSet != nil {
				d = graphQLSelectionDepth(node.SelectionSet, fragments, active, d)
			}
			if d > max {
				max = d
			}
		case *ast.InlineFragment:
			if node.SelectionSet != nil {
				if d := graphQLSelectionDepth(node.SelectionSet, fragments, active, depth); d > max {
					max = d
				}
			}
		case *ast.FragmentSpread:
			if node.Name == nil || active[node.Name.Value] {
				continue
			}
			fragment, ok := fragments[node.Name.Value]
			if !ok || fragment.SelectionSet == nil {
				continue
			}
			active[node.Name.Value] = true
			d := graphQLSelectionDepth(fragment.SelectionSet, fragments, active, depth)
			delete(active, node.Name.Value)
			if d > max {
				max = d
			}
		}
	}
	return max
}

func graphQLQueryDepth(query string) (int, error) {
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		return 0, err
	}
	fragments := make(map[string]*ast.FragmentDefinition)
	for _, def := range doc.Definitions {
		if fragment, ok := def.(*ast.FragmentDefinition); ok && fragment.Name != nil {
			fragments[fragment.Name.Value] = fragment
		}
	}
	max := 0
	for _, def := range doc.Definitions {
		op, ok := def.(*ast.OperationDefinition)
		if !ok || op.SelectionSet == nil {
			continue
		}
		if depth := graphQLSelectionDepth(op.SelectionSet, fragments, map[string]bool{}, 0); depth > max {
			max = depth
		}
	}
	return max, nil
}

func (s *Server) handleGraphQL(w http.ResponseWriter, r *http.Request) {
	if ct := strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]); ct != "" && !strings.EqualFold(ct, "application/json") {
		writeGraphQLError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type application/json requis")
		return
	}
	sess, ok := s.currentSession(r)
	if !ok {
		writeGraphQLError(w, http.StatusUnauthorized, "unauthorized", "authentification requise")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeGraphQLError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "corps de requête trop volumineux")
			return
		}
		writeGraphQLError(w, http.StatusBadRequest, "invalid_body", "corps de requête invalide")
		return
	}
	var req graphQLRequest
	if err := json.Unmarshal(raw, &req); err != nil || strings.TrimSpace(req.Query) == "" {
		writeGraphQLError(w, http.StatusBadRequest, "invalid_json", "requête GraphQL JSON invalide")
		return
	}
	opType, err := graphQLOperationType(req.Query, req.OperationName)
	if err != nil {
		writeGraphQLError(w, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	if opType == ast.OperationTypeMutation && !s.apiCSRFValid(r, sess) {
		writeGraphQLError(w, http.StatusForbidden, "csrf_failed", "jeton CSRF invalide")
		return
	}
	depth, err := graphQLQueryDepth(req.Query)
	if err != nil {
		writeGraphQLError(w, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	if depth > graphQLMaxDepth {
		writeGraphQLError(w, http.StatusBadRequest, "invalid_query", fmt.Sprintf("profondeur GraphQL maximale dépassée (%d)", graphQLMaxDepth))
		return
	}
	if s.graphqlSchema == nil {
		writeGraphQLError(w, http.StatusServiceUnavailable, "graphql_unavailable", "API GraphQL indisponible")
		return
	}
	ctx := context.WithValue(r.Context(), apiSessionContextKey, sess)
	ctx = context.WithValue(ctx, apiRequestContextKey, r)
	result := graphql.Do(graphql.Params{
		Schema:         *s.graphqlSchema,
		RequestString:  req.Query,
		VariableValues: req.Variables,
		OperationName:  req.OperationName,
		Context:        ctx,
	})
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) setupGraphQL() error {
	schema, err := s.buildGraphQLSchema()
	if err != nil {
		return fmt.Errorf("schéma GraphQL: %w", err)
	}
	s.graphqlSchema = &schema
	return nil
}

func gqlString(p graphql.ResolveParams, name string) string {
	value, _ := p.Args[name].(string)
	return value
}

func gqlInt(p graphql.ResolveParams, name string, fallback int) int {
	switch value := p.Args[name].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return fallback
	}
}

func gqlBool(p graphql.ResolveParams, name string, fallback bool) bool {
	if value, ok := p.Args[name].(bool); ok {
		return value
	}
	return fallback
}

func (s *Server) buildGraphQLSchema() (graphql.Schema, error) {
	str := graphql.NewNonNull(graphql.String)
	boolean := graphql.NewNonNull(graphql.Boolean)
	integer := graphql.NewNonNull(graphql.Int)
	float := graphql.NewNonNull(graphql.Float)

	userType := graphql.NewObject(graphql.ObjectConfig{Name: "User", Fields: graphql.Fields{
		"username": {Type: str},
		"name":     {Type: graphql.String},
		"email":    {Type: graphql.String},
		"groups":   {Type: graphql.NewNonNull(graphql.NewList(str))},
		"isAdmin":  {Type: boolean},
	}})
	providerType := graphql.NewObject(graphql.ObjectConfig{Name: "IdentityProvider", Fields: graphql.Fields{
		"name":        {Type: str},
		"issuer":      {Type: str},
		"adminGroup":  {Type: str},
		"passkeysUrl": {Type: str},
		"authMethods": {Type: graphql.NewNonNull(graphql.NewList(str))},
	}})
	directoryInfoType := graphql.NewObject(graphql.ObjectConfig{Name: "IdentityDirectory", Fields: graphql.Fields{
		"provider":   {Type: str},
		"configured": {Type: boolean},
		"url":        {Type: graphql.String},
	}})
	identityType := graphql.NewObject(graphql.ObjectConfig{Name: "Identity", Fields: graphql.Fields{
		"provider":  {Type: graphql.NewNonNull(providerType)},
		"user":      {Type: graphql.NewNonNull(userType)},
		"role":      {Type: str},
		"groups":    {Type: graphql.NewNonNull(graphql.NewList(str))},
		"directory": {Type: graphql.NewNonNull(directoryInfoType)},
	}})
	serviceType := graphql.NewObject(graphql.ObjectConfig{Name: "Service", Fields: graphql.Fields{
		"id":          {Type: str},
		"name":        {Type: str},
		"description": {Type: graphql.String},
		"category":    {Type: graphql.String},
		"urlPublic":   {Type: graphql.String},
		"urlInternal": {Type: graphql.String},
		"healthUrl":   {Type: graphql.String},
		"unit":        {Type: graphql.String},
		"protected":   {Type: boolean},
		"tags":        {Type: graphql.NewNonNull(graphql.NewList(str))},
		"version":     {Type: graphql.Int},
		"updatedAt":   {Type: graphql.String},
	}})
	serviceListType := graphql.NewObject(graphql.ObjectConfig{Name: "ServiceList", Fields: graphql.Fields{
		"items":  {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(serviceType)))},
		"total":  {Type: integer},
		"limit":  {Type: integer},
		"offset": {Type: integer},
	}})
	statusResultType := graphql.NewObject(graphql.ObjectConfig{Name: "StatusResult", Fields: graphql.Fields{
		"id":         {Type: str},
		"status":     {Type: str},
		"httpStatus": {Type: graphql.Int},
		"latencyMs":  {Type: graphql.Int},
		"checkedAt":  {Type: graphql.String},
		"error":      {Type: graphql.String},
	}})
	statusSnapshotType := graphql.NewObject(graphql.ObjectConfig{Name: "StatusSnapshot", Fields: graphql.Fields{
		"checkedAt": {Type: graphql.String},
		"items":     {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(statusResultType)))},
	}})
	cpuType := graphql.NewObject(graphql.ObjectConfig{Name: "CPUInfo", Fields: graphql.Fields{
		"percent": {Type: float}, "count": {Type: integer},
		"load1": {Type: float}, "load5": {Type: float}, "load15": {Type: float},
	}})
	memoryType := graphql.NewObject(graphql.ObjectConfig{Name: "MemoryInfo", Fields: graphql.Fields{
		"totalBytes": {Type: integer}, "usedBytes": {Type: integer}, "availableBytes": {Type: integer},
		"percent": {Type: float}, "swapTotalBytes": {Type: integer},
		"swapUsedBytes": {Type: integer}, "swapPercent": {Type: float},
	}})
	diskType := graphql.NewObject(graphql.ObjectConfig{Name: "DiskInfo", Fields: graphql.Fields{
		"label": {Type: str}, "path": {Type: str}, "mount": {Type: str}, "filesystem": {Type: str},
		"totalBytes": {Type: integer}, "usedBytes": {Type: integer}, "freeBytes": {Type: integer},
		"percent": {Type: float},
	}})
	systemType := graphql.NewObject(graphql.ObjectConfig{Name: "SystemInfo", Fields: graphql.Fields{
		"hostname": {Type: str}, "timestamp": {Type: graphql.String},
		"uptimeSeconds": {Type: float}, "cpu": {Type: graphql.NewNonNull(cpuType)},
		"memory": {Type: graphql.NewNonNull(memoryType)},
		"disks":  {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(diskType)))},
	}})
	unitType := graphql.NewObject(graphql.ObjectConfig{Name: "UnitStatus", Fields: graphql.Fields{
		"unit": {Type: str}, "loadState": {Type: str}, "activeState": {Type: str},
		"subState": {Type: str}, "unitFileState": {Type: str},
		"mainPid": {Type: integer}, "execMainCode": {Type: integer},
	}})
	logsType := graphql.NewObject(graphql.ObjectConfig{Name: "LogsResult", Fields: graphql.Fields{
		"unit":  {Type: str},
		"lines": {Type: graphql.NewNonNull(graphql.NewList(str))},
	}})
	actionResultType := graphql.NewObject(graphql.ObjectConfig{Name: "ActionResult", Fields: graphql.Fields{
		"unit": {Type: str}, "action": {Type: str}, "force": {Type: boolean},
		"result": {Type: str}, "ok": {Type: boolean},
	}})
	archLayerType := graphql.NewObject(graphql.ObjectConfig{Name: "ArchitectureLayer", Fields: graphql.Fields{
		"id": {Type: str}, "label": {Type: str}, "x": {Type: integer}, "y": {Type: integer},
		"w": {Type: integer}, "h": {Type: integer},
	}})
	archNodeType := graphql.NewObject(graphql.ObjectConfig{Name: "ArchitectureNode", Fields: graphql.Fields{
		"id": {Type: str}, "label": {Type: str}, "subtitle": {Type: str}, "layer": {Type: str}, "role": {Type: str},
		"urlPublic": {Type: graphql.String}, "urlInternal": {Type: graphql.String},
		"unit": {Type: graphql.String}, "serviceId": {Type: graphql.String}, "serviceExists": {Type: boolean},
		"healthId": {Type: graphql.String}, "healthLabel": {Type: graphql.String}, "healthClass": {Type: graphql.String},
		"unitLabel": {Type: graphql.String}, "unitClass": {Type: graphql.String}, "unitActive": {Type: boolean},
		"x": {Type: integer}, "y": {Type: integer}, "w": {Type: integer}, "h": {Type: integer},
	}})
	archEdgeType := graphql.NewObject(graphql.ObjectConfig{Name: "ArchitectureEdge", Fields: graphql.Fields{
		"from": {Type: str}, "to": {Type: str}, "label": {Type: str}, "kind": {Type: str},
		"path": {Type: str}, "midX": {Type: integer}, "midY": {Type: integer},
	}})
	architectureType := graphql.NewObject(graphql.ObjectConfig{Name: "Architecture", Fields: graphql.Fields{
		"width":  {Type: integer},
		"height": {Type: integer},
		"layers": {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(archLayerType)))},
		"nodes":  {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(archNodeType)))},
		"edges":  {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(archEdgeType)))},
	}})
	directoryGroupRefType := graphql.NewObject(graphql.ObjectConfig{Name: "DirectoryGroupRef", Fields: graphql.Fields{
		"id": {Type: integer}, "displayName": {Type: str},
	}})
	directoryUserType := graphql.NewObject(graphql.ObjectConfig{Name: "DirectoryUser", Fields: graphql.Fields{
		"id": {Type: str}, "email": {Type: graphql.String}, "displayName": {Type: str},
		"firstName": {Type: graphql.String}, "lastName": {Type: graphql.String},
		"groups":  {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(directoryGroupRefType)))},
		"isAdmin": {Type: boolean},
	}})
	directoryMemberType := graphql.NewObject(graphql.ObjectConfig{Name: "DirectoryMember", Fields: graphql.Fields{
		"id": {Type: str}, "email": {Type: graphql.String}, "displayName": {Type: str},
	}})
	directoryGroupType := graphql.NewObject(graphql.ObjectConfig{Name: "DirectoryGroup", Fields: graphql.Fields{
		"id": {Type: integer}, "displayName": {Type: str},
		"members":      {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(directoryMemberType)))},
		"isAdminGroup": {Type: boolean},
	}})
	actionType := graphql.NewEnum(graphql.EnumConfig{Name: "UnitAction", Values: graphql.EnumValueConfigMap{
		"START": {Value: "start"}, "STOP": {Value: "stop"},
		"RESTART": {Value: "restart"}, "RELOAD": {Value: "reload"},
	}})

	queryType := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"identity": {Type: graphql.NewNonNull(identityType), Resolve: s.resolveGraphQLIdentity},
		"services": {
			Type: graphql.NewNonNull(serviceListType),
			Args: graphql.FieldConfigArgument{
				"query": {Type: graphql.String}, "category": {Type: graphql.String}, "tag": {Type: graphql.String},
				"limit": {Type: graphql.Int, DefaultValue: 100}, "offset": {Type: graphql.Int, DefaultValue: 0},
			},
			Resolve: s.resolveGraphQLServices,
		},
		"service": {
			Type: serviceType, Args: graphql.FieldConfigArgument{"id": {Type: str}},
			Resolve: s.resolveGraphQLService,
		},
		"status": {
			Type:    graphql.NewNonNull(statusSnapshotType),
			Args:    graphql.FieldConfigArgument{"refresh": {Type: graphql.Boolean, DefaultValue: false}},
			Resolve: s.resolveGraphQLStatus,
		},
		"system": {Type: graphql.NewNonNull(systemType), Resolve: s.resolveGraphQLSystem},
		"units":  {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(unitType))), Resolve: s.resolveGraphQLUnits},
		"unitLogs": {
			Type: graphql.NewNonNull(logsType),
			Args: graphql.FieldConfigArgument{
				"unit": {Type: str}, "lines": {Type: graphql.Int, DefaultValue: 200},
			},
			Resolve: s.resolveGraphQLLogs,
		},
		"architecture":    {Type: graphql.NewNonNull(architectureType), Resolve: s.resolveGraphQLArchitecture},
		"directoryUsers":  {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(directoryUserType))), Resolve: s.resolveGraphQLDirectoryUsers},
		"directoryGroups": {Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(directoryGroupType))), Resolve: s.resolveGraphQLDirectoryGroups},
	}})
	mutationType := graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
		"unitAction": {
			Type: graphql.NewNonNull(actionResultType),
			Args: graphql.FieldConfigArgument{
				"unit": {Type: str}, "action": {Type: graphql.NewNonNull(actionType)},
				"force": {Type: graphql.Boolean, DefaultValue: false},
			},
			Resolve: s.resolveGraphQLUnitAction,
		},
	}})
	return graphql.NewSchema(graphql.SchemaConfig{Query: queryType, Mutation: mutationType})
}

func gqlUser(u User) map[string]any {
	groups := u.Groups
	if groups == nil {
		groups = []string{}
	}
	return map[string]any{
		"username": u.Username, "name": u.Name, "email": u.Email, "groups": groups, "isAdmin": u.IsAdmin,
	}
}

func gqlIdentity(s *Server, sess *Session) map[string]any {
	groups := append([]string{}, sess.User.Groups...)
	if groups == nil {
		groups = []string{}
	}
	role := "viewer"
	if sess.User.IsAdmin {
		role = "admin"
	}
	return map[string]any{
		"provider": map[string]any{
			"name": "Authelia", "issuer": s.cfg.OIDCIssuer, "adminGroup": s.cfg.AdminGroup,
			"passkeysUrl": s.passkeysURL(),
			"authMethods": []string{"OIDC PKCE", "Passkeys / WebAuthn", "TOTP / MFA"},
		},
		"user": gqlUser(sess.User), "role": role, "groups": groups,
		"directory": map[string]any{"provider": "LLDAP", "configured": s.directory != nil, "url": s.directoryServiceURL()},
	}
}

func (s *Server) resolveGraphQLIdentity(p graphql.ResolveParams) (any, error) {
	sess := apiSessionFromContext(p.Context)
	if sess == nil {
		return nil, errors.New("authentification requise")
	}
	return gqlIdentity(s, sess), nil
}

func gqlService(svc catalog.Service) map[string]any {
	tags := svc.Tags
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{
		"id": svc.ID, "name": svc.Name, "description": svc.Description, "category": svc.Category,
		"urlPublic": svc.URLPublic, "urlInternal": svc.URLInternal, "healthUrl": svc.HealthURL,
		"unit": svc.Unit, "protected": protectedUnits[svc.Unit], "tags": tags,
		"version": svc.Version, "updatedAt": svc.UpdatedAt.Format(time.RFC3339),
	}
}

func (s *Server) resolveGraphQLServices(p graphql.ResolveParams) (any, error) {
	limit := gqlInt(p, "limit", 100)
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := gqlInt(p, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	items, total := s.store.List(catalog.ListFilter{
		Query: gqlString(p, "query"), Category: gqlString(p, "category"), Tag: gqlString(p, "tag"),
		Limit: limit, Offset: offset,
	})
	out := make([]any, 0, len(items))
	for _, svc := range items {
		out = append(out, gqlService(svc))
	}
	return map[string]any{"items": out, "total": total, "limit": limit, "offset": offset}, nil
}

func (s *Server) resolveGraphQLService(p graphql.ResolveParams) (any, error) {
	svc, err := s.store.Get(gqlString(p, "id"))
	if err != nil {
		return nil, nil
	}
	return gqlService(svc), nil
}

func (s *Server) resolveGraphQLStatus(p graphql.ResolveParams) (any, error) {
	snap := s.status.snapshot(p.Context, gqlBool(p, "refresh", false))
	items := make([]any, 0, len(snap.Items))
	for _, item := range snap.Items {
		items = append(items, map[string]any{
			"id": item.ID, "status": item.Status, "httpStatus": item.HTTPStatus,
			"latencyMs": item.LatencyMS, "checkedAt": item.CheckedAt.Format(time.RFC3339), "error": item.Error,
		})
	}
	return map[string]any{"checkedAt": snap.CheckedAt.Format(time.RFC3339), "items": items}, nil
}

func (s *Server) resolveGraphQLSystem(p graphql.ResolveParams) (any, error) {
	if !s.agent.Enabled() {
		return nil, errors.New("agent d'opérations non configuré")
	}
	info, err := s.agent.System(p.Context)
	if err != nil {
		return nil, err
	}
	disks := make([]any, 0, len(info.Disks))
	for _, disk := range info.Disks {
		disks = append(disks, map[string]any{
			"label": disk.Label, "path": disk.Path, "mount": disk.Mount, "filesystem": disk.Filesystem,
			"totalBytes": disk.TotalBytes, "usedBytes": disk.UsedBytes, "freeBytes": disk.FreeBytes, "percent": disk.Percent,
		})
	}
	return map[string]any{
		"hostname": info.Hostname, "timestamp": info.Timestamp.Format(time.RFC3339), "uptimeSeconds": info.UptimeSeconds,
		"cpu": map[string]any{
			"percent": info.CPU.Percent, "count": info.CPU.Count,
			"load1": info.CPU.Load1, "load5": info.CPU.Load5, "load15": info.CPU.Load15,
		},
		"memory": map[string]any{
			"totalBytes": info.Memory.TotalBytes, "usedBytes": info.Memory.UsedBytes, "availableBytes": info.Memory.AvailableBytes,
			"percent": info.Memory.Percent, "swapTotalBytes": info.Memory.SwapTotalBytes,
			"swapUsedBytes": info.Memory.SwapUsedBytes, "swapPercent": info.Memory.SwapPercent,
		},
		"disks": disks,
	}, nil
}

func (s *Server) resolveGraphQLUnits(p graphql.ResolveParams) (any, error) {
	if !s.agent.Enabled() {
		return nil, errors.New("agent d'opérations non configuré")
	}
	units, err := s.agent.Status(p.Context)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(units))
	for _, u := range units {
		out = append(out, map[string]any{
			"unit": u.Unit, "loadState": u.LoadState, "activeState": u.ActiveState,
			"subState": u.SubState, "unitFileState": u.UnitFileState,
			"mainPid": u.MainPID, "execMainCode": u.ExecMainCode,
		})
	}
	return out, nil
}

func (s *Server) resolveGraphQLLogs(p graphql.ResolveParams) (any, error) {
	if _, _, err := requireAPIAdminContext(p.Context); err != nil {
		return nil, err
	}
	unit := gqlString(p, "unit")
	if unit == "" || strings.Contains(unit, "/") || strings.Contains(unit, "..") {
		return nil, errors.New("unité invalide")
	}
	lines := gqlInt(p, "lines", 200)
	if lines <= 0 {
		lines = 200
	}
	if lines > 500 {
		lines = 500
	}
	result, err := s.agent.Logs(p.Context, unit, lines)
	if err != nil {
		return nil, err
	}
	logLines := result.Lines
	if logLines == nil {
		logLines = []string{}
	}
	return map[string]any{"unit": result.Unit, "lines": logLines}, nil
}

func (s *Server) resolveGraphQLArchitecture(p graphql.ResolveParams) (any, error) {
	req := apiRequestFromContext(p.Context)
	if req == nil {
		return nil, errors.New("requête indisponible")
	}
	arch := s.architectureData(req)
	layers := make([]any, 0, len(arch.Layers))
	for _, l := range arch.Layers {
		layers = append(layers, map[string]any{"id": l.ID, "label": l.Label, "x": l.X, "y": l.Y, "w": l.W, "h": l.H})
	}
	nodes := make([]any, 0, len(arch.Nodes))
	for _, n := range arch.Nodes {
		nodes = append(nodes, map[string]any{
			"id": n.ID, "label": n.Label, "subtitle": n.Subtitle, "layer": n.Layer, "role": n.Role,
			"urlPublic": n.URLPublic, "urlInternal": n.URLInternal, "unit": n.Unit, "serviceId": n.ServiceID,
			"serviceExists": n.ServiceExists, "healthId": n.HealthID, "healthLabel": n.HealthLabel,
			"healthClass": n.HealthClass, "unitLabel": n.UnitLabel, "unitClass": n.UnitClass,
			"unitActive": n.UnitActive, "x": n.X, "y": n.Y, "w": n.W, "h": n.H,
		})
	}
	edges := make([]any, 0, len(arch.Edges))
	for _, e := range arch.Edges {
		edges = append(edges, map[string]any{
			"from": e.From, "to": e.To, "label": e.Label, "kind": e.Kind,
			"path": e.Path, "midX": e.MidX, "midY": e.MidY,
		})
	}
	return map[string]any{"width": arch.Width, "height": arch.Height, "layers": layers, "nodes": nodes, "edges": edges}, nil
}

func (s *Server) resolveGraphQLDirectoryUsers(p graphql.ResolveParams) (any, error) {
	if _, _, err := requireAPIAdminContext(p.Context); err != nil {
		return nil, err
	}
	if s.directory == nil {
		return nil, errors.New("annuaire LLDAP non configuré")
	}
	users, err := s.directory.listUsers(p.Context)
	if err != nil {
		return nil, errors.New("annuaire LLDAP indisponible")
	}
	out := make([]any, 0, len(users))
	for _, u := range users {
		isAdmin := false
		groups := make([]any, 0, len(u.Groups))
		for _, g := range u.Groups {
			if s.isAdminGroup(g.DisplayName) {
				isAdmin = true
			}
			groups = append(groups, map[string]any{"id": g.ID, "displayName": g.DisplayName})
		}
		out = append(out, map[string]any{
			"id": u.ID, "email": u.Email, "displayName": u.DisplayName,
			"firstName": u.FirstName, "lastName": u.LastName, "groups": groups, "isAdmin": isAdmin,
		})
	}
	return out, nil
}

func (s *Server) resolveGraphQLDirectoryGroups(p graphql.ResolveParams) (any, error) {
	if _, _, err := requireAPIAdminContext(p.Context); err != nil {
		return nil, err
	}
	if s.directory == nil {
		return nil, errors.New("annuaire LLDAP non configuré")
	}
	groups, err := s.directory.listGroups(p.Context)
	if err != nil {
		return nil, errors.New("annuaire LLDAP indisponible")
	}
	out := make([]any, 0, len(groups))
	for _, g := range groups {
		members := make([]any, 0, len(g.Members))
		for _, m := range g.Members {
			members = append(members, map[string]any{"id": m.ID, "email": m.Email, "displayName": m.DisplayName})
		}
		out = append(out, map[string]any{
			"id": g.ID, "displayName": g.DisplayName, "members": members,
			"isAdminGroup": s.isAdminGroup(g.DisplayName),
		})
	}
	return out, nil
}

func (s *Server) resolveGraphQLUnitAction(p graphql.ResolveParams) (any, error) {
	sess, req, err := requireAPIAdminContext(p.Context)
	if err != nil {
		return nil, err
	}
	if !s.apiCSRFValid(req, sess) {
		return nil, errors.New("jeton CSRF invalide")
	}
	unit := gqlString(p, "unit")
	if strings.Contains(unit, "/") || strings.Contains(unit, "..") {
		return nil, errors.New("unité invalide")
	}
	action, _ := p.Args["action"].(string)
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		return nil, errors.New("action invalide")
	}
	force := gqlBool(p, "force", false)
	result, err := s.agent.Action(p.Context, unit, action, force)
	if err != nil {
		s.audit("unit_action_failed", sess.User.Username, map[string]any{"unit": unit, "action": action, "force": force, "error": err.Error()})
		return nil, err
	}
	s.audit("unit_action", sess.User.Username, map[string]any{"unit": unit, "action": action, "force": result.Force, "ok": result.OK})
	return map[string]any{
		"unit": result.Unit, "action": result.Action, "force": result.Force,
		"result": result.Result, "ok": result.OK,
	}, nil
}
