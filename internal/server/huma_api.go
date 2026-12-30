package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/philipota/minicloud/internal/version"
)

func (s *Server) initHumaAPI() {
	cfg := huma.DefaultConfig("MiniCloud API", version.Version)
	cfg.Info.Description = "API de contrôle MiniCloud. OpenAPI généré depuis les types et opérations Huma."
	// The legacy JSON/YAML handlers are kept during the incremental migration so
	// both migrated Huma operations and remaining net/http routes stay visible.
	cfg.OpenAPIPath = ""
	cfg.DocsPath = ""
	cfg.SchemasPath = "/api/v1/schemas"
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearerAuth": {Type: "http", Scheme: "bearer", BearerFormat: "JWT", Description: "Jeton porteur MiniCloud Identity"},
		"cookieAuth": {Type: "apiKey", In: "cookie", Name: "minicloud_session", Description: "Session portail ; les mutations exigent X-CSRF-Token"},
	}
	cfg.Transformers = []huma.Transformer{s.transformHumaError}
	s.humaV1 = huma.NewAPI(cfg, humago.NewAdapter(s.mux.ServeMux, ""))
}

func registerHumaOperation[I, O any](s *Server, op huma.Operation, handler func(context.Context, *I) (*O, error)) {
	if s == nil || s.humaV1 == nil {
		panic("huma API not initialized")
	}
	if op.OperationID == "" {
		op.OperationID = humaOperationID(op.Method, op.Path)
	}
	if len(op.Security) == 0 {
		op.Security = humaSecurityForPath(op.Path)
	}
	if len(op.Responses) == 0 {
		op.Responses = map[string]*huma.Response{"200": {Description: "OK"}}
	}
	huma.Register(s.humaV1, op, handler)
	s.markHumaSeen(op.Path, op.Method)
}

func humaOperationID(method, path string) string {
	clean := strings.Trim(strings.ReplaceAll(path, "/", "_"), "_")
	clean = strings.NewReplacer("{", "", "}", "", "...", "rest", ".", "_").Replace(clean)
	return strings.ToLower(method) + "_" + clean
}

func humaSecurityForPath(path string) []map[string][]string {
	if !strings.HasPrefix(path, "/api/v1") {
		return nil
	}
	switch path {
	case "/api/v1/auth/token", "/api/v1/setup", "/api/v1/auth/passkey/begin", "/api/v1/auth/passkey/finish", "/api/v1/openapi.json", "/api/v1/openapi.yaml":
		return nil
	}
	return []map[string][]string{{"bearerAuth": {}}, {"cookieAuth": {}}}
}

func (s *Server) markHumaSeen(path, method string) {
	if s == nil {
		return
	}
	key := strings.ToUpper(method) + " " + path
	s.humaMu.Lock()
	if s.humaSeen == nil {
		s.humaSeen = map[string]bool{}
	}
	s.humaSeen[key] = true
	s.humaMu.Unlock()
}

func (s *Server) syncLegacyOpenAPI() {
	if s == nil || s.humaV1 == nil {
		return
	}
	paths := s.mux.openAPIRouteMethods()
	s.humaMu.Lock()
	defer s.humaMu.Unlock()
	if s.humaSeen == nil {
		s.humaSeen = map[string]bool{}
	}
	orderedPaths := make([]string, 0, len(paths))
	for path := range paths {
		orderedPaths = append(orderedPaths, path)
	}
	sort.Strings(orderedPaths)
	for _, path := range orderedPaths {
		if path == "/" || path == "/api/v1/openapi.json" || path == "/api/v1/openapi.yaml" {
			continue
		}
		methods := make([]string, 0, len(paths[path]))
		for method := range paths[path] {
			methods = append(methods, method)
		}
		sort.Strings(methods)
		for _, method := range methods {
			s.addLegacyHumaOperationLocked(path, method)
		}
	}
	for path, methods := range openAPIExtraPaths() {
		for _, method := range methods {
			s.addLegacyHumaOperationLocked(path, method)
		}
	}
}

func (s *Server) addLegacyHumaOperationLocked(path, method string) {
	method = strings.ToUpper(method)
	key := method + " " + path
	if s.humaSeen[key] {
		return
	}
	s.humaSeen[key] = true
	op := &huma.Operation{
		Method:      method,
		Path:        path,
		OperationID: humaOperationID(method, path),
		Tags:        humaTagsForPath(path),
		Security:    humaSecurityForPath(path),
		Parameters:  humaPathParams(path),
		Responses:   humaGenericResponses(method),
	}
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		op.RequestBody = &huma.RequestBody{
			Description: "Corps JSON (schéma générique dérivé de la route ; les types Go seront affinés progressivement).",
			Required:    false,
			Content: map[string]*huma.MediaType{
				"application/json": {Schema: &huma.Schema{Type: "object", AdditionalProperties: true}},
			},
		}
	}
	s.humaV1.OpenAPI().AddOperation(op)
}

func humaGenericResponses(method string) map[string]*huma.Response {
	if method == http.MethodDelete {
		return map[string]*huma.Response{
			"204": {Description: "Supprimé"},
			"200": {Description: "OK", Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object", AdditionalProperties: true}}}},
		}
	}
	if method == http.MethodHead {
		return map[string]*huma.Response{"200": {Description: "OK"}}
	}
	return map[string]*huma.Response{
		"200": {Description: "OK", Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object", AdditionalProperties: true}}}},
	}
}

func humaTagsForPath(path string) []string {
	trimmed := strings.TrimPrefix(path, "/api/v1/")
	if trimmed == path {
		return []string{"public"}
	}
	parts := strings.Split(trimmed, "/")
	// Regrouper les routes tenant par domaine lisible plutôt que par le seul
	// préfixe "tenants". Ce tag est dérivé du chemin, pas d'une annotation.
	if len(parts) > 2 && parts[0] == "tenants" {
		for _, segment := range parts[2:] {
			if segment == "shared-services" {
				return []string{"shared-services"}
			}
			if segment == "directory" || segment == "applications" || segment == "groups" || segment == "roleAssignments" || segment == "servicePrincipals" || segment == "managedIdentities" || segment == "userAssignedIdentities" {
				return []string{"identity"}
			}
			if segment == "projects" || segment == "resources" || segment == "architecture" || segment == "terraform" {
				return []string{"resources"}
			}
			if segment == "vault" || segment == "transit" {
				return []string{"vault"}
			}
			if segment == "dbstudio" {
				return []string{"dbstudio"}
			}
		}
	}
	for _, part := range parts {
		if part != "" && !strings.HasPrefix(part, "{") {
			return []string{part}
		}
	}
	return []string{"api"}
}

func humaPathParams(path string) []*huma.Param {
	var params []*huma.Param
	for {
		start := strings.IndexByte(path, '{')
		if start < 0 {
			break
		}
		end := strings.IndexByte(path[start:], '}')
		if end < 0 {
			break
		}
		name := strings.TrimSuffix(path[start+1:start+end], "...")
		if name != "" {
			params = append(params, &huma.Param{Name: name, In: "path", Required: true, Schema: &huma.Schema{Type: "string"}})
		}
		path = path[start+end+1:]
	}
	return params
}

func (s *Server) handleOpenAPIYAML(w http.ResponseWriter, r *http.Request) {
	s.syncLegacyOpenAPI()
	s.humaMu.Lock()
	raw, err := s.humaV1.OpenAPI().YAML()
	s.humaMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "OpenAPI indisponible", nil)
		return
	}
	w.Header().Set("Content-Type", "application/openapi+yaml")
	_, _ = w.Write(raw)
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	s.syncLegacyOpenAPI()
	s.humaMu.Lock()
	raw, err := json.Marshal(s.humaV1.OpenAPI())
	s.humaMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "OpenAPI indisponible", nil)
		return
	}
	w.Header().Set("Content-Type", "application/openapi+json")
	_, _ = w.Write(raw)
}
