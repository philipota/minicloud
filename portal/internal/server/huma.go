package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/philipota/arp-homelab/portal/internal/agent"
	"github.com/philipota/arp-homelab/portal/internal/catalog"
)

func init() {
	huma.NewError = newHumaError
}

// apiEnvelopeError keeps the portal's historical JSON error envelope while
// implementing Huma's StatusError and ContentTypeFilter interfaces.
type apiEnvelopeError struct {
	status   int
	Envelope apiErrorBody `json:"error"`
}

func (e *apiEnvelopeError) Error() string  { return e.Envelope.Message }
func (e *apiEnvelopeError) GetStatus() int { return e.status }
func (e *apiEnvelopeError) ContentType(string) string {
	return "application/json; charset=utf-8"
}

func newAPIError(status int, code, message string, fields map[string]string) error {
	return &apiEnvelopeError{
		status:   status,
		Envelope: apiErrorBody{Code: code, Message: message, Fields: fields},
	}
}

func apiCodeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "bad_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusMethodNotAllowed:
		return "method_not_allowed"
	case http.StatusNotAcceptable:
		return "not_acceptable"
	case http.StatusConflict:
		return "conflict"
	case http.StatusRequestEntityTooLarge:
		return "payload_too_large"
	case http.StatusUnsupportedMediaType:
		return "unsupported_media_type"
	case http.StatusUnprocessableEntity:
		return "validation_error"
	case http.StatusBadGateway:
		return "agent_unavailable"
	case http.StatusServiceUnavailable:
		return "service_unavailable"
	default:
		return "http_error"
	}
}

func newHumaError(status int, message string, errs ...error) huma.StatusError {
	fields := map[string]string{}
	for _, err := range errs {
		if err == nil {
			continue
		}
		var detail *huma.ErrorDetail
		if errors.As(err, &detail) {
			location := detail.Location
			for _, prefix := range []string{"body.", "query.", "path.", "header."} {
				location = strings.TrimPrefix(location, prefix)
			}
			if location == "" {
				location = "request"
			}
			if detail.Message != "" {
				if _, exists := fields[location]; !exists {
					fields[location] = detail.Message
				}
			}
		}
	}
	if len(fields) == 0 {
		fields = nil
	}
	return &apiEnvelopeError{
		status:   status,
		Envelope: apiErrorBody{Code: apiCodeForStatus(status), Message: message, Fields: fields},
	}
}

type apiContextKey string

const (
	apiSessionContextKey apiContextKey = "portal-session"
	apiRequestContextKey apiContextKey = "portal-request"
)

func (s *Server) apiAuthMiddleware(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	sess, ok := s.currentSession(r)
	if !ok {
		_ = huma.WriteErr(s.api, ctx, http.StatusUnauthorized, "authentification requise")
		return
	}
	ctx = huma.WithValue(ctx, apiSessionContextKey, sess)
	ctx = huma.WithValue(ctx, apiRequestContextKey, r)
	next(ctx)
}

func apiSessionFromContext(ctx context.Context) *Session {
	sess, _ := ctx.Value(apiSessionContextKey).(*Session)
	return sess
}

func apiRequestFromContext(ctx context.Context) *http.Request {
	req, _ := ctx.Value(apiRequestContextKey).(*http.Request)
	return req
}

func requireAPIAdminContext(ctx context.Context) (*Session, *http.Request, error) {
	sess := apiSessionFromContext(ctx)
	req := apiRequestFromContext(ctx)
	if sess == nil || req == nil {
		return nil, nil, newAPIError(http.StatusUnauthorized, "unauthorized", "authentification requise", nil)
	}
	if !sess.User.IsAdmin {
		return nil, nil, newAPIError(http.StatusForbidden, "forbidden", "privilèges administrateur requis", nil)
	}
	return sess, req, nil
}

func (s *Server) apiAgentError(err error) error {
	if errors.Is(err, agent.ErrDisabled) {
		return newAPIError(http.StatusServiceUnavailable, "agent_disabled", "agent d'opérations non configuré", nil)
	}
	var aerr *agent.AgentError
	if errors.As(err, &aerr) {
		status := aerr.Status
		if status < 400 || status >= 600 {
			status = http.StatusBadGateway
		}
		code := aerr.Code
		if code == "" {
			code = "agent_error"
		}
		return newAPIError(status, code, aerr.Message, nil)
	}
	s.logger.Error("agent error", "error", err)
	return newAPIError(http.StatusBadGateway, "agent_unavailable", "agent d'opérations indisponible", nil)
}

func (s *Server) setupHuma() {
	config := huma.DefaultConfig("ARP Cloud Portal API", "0.1.0")
	config.Info.Description = "API REST du portail mini-cloud ARP : lecture seule du catalogue, santé, métriques, opérations systemd admin, architecture et identité. Authentification par session OIDC Authelia ; mutations avec X-CSRF-Token."
	config.OpenAPIPath = "/api/v1/openapi"
	config.DocsPath = ""
	config.SchemasPath = ""
	// Keep the historical JSON contract without Huma's automatic $schema/Link transformer.
	config.CreateHooks = nil
	config.Transformers = nil
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"cookieAuth": {
			Type:        "apiKey",
			In:          "cookie",
			Name:        sessionCookieName,
			Description: "Session OIDC Authelia (cookie HttpOnly)",
		},
		"csrfToken": {
			Type:        "apiKey",
			In:          "header",
			Name:        "X-CSRF-Token",
			Description: "Jeton CSRF fourni par /api/v1/me, requis pour les mutations",
		},
	}

	api := humago.New(s.mux, config)
	s.api = api
	api.UseMiddleware(s.apiAuthMiddleware)
	s.registerHumaOperations(api)
}

func (s *Server) registerHumaOperations(api huma.API) {
	readSecurity := []map[string][]string{{"cookieAuth": {}}}
	mutateSecurity := []map[string][]string{{"cookieAuth": {}, "csrfToken": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        "/api/v1/me",
		Summary:     "Identité courante, jeton CSRF et URL Passkeys & MFA",
		Description: "Retourne l'utilisateur OIDC courant, son rôle admin, le jeton CSRF et le lien Authelia de gestion des passkeys/TOTP.",
		Tags:        []string{"Identité"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusInternalServerError},
	}, s.humaMe)

	huma.Register(api, huma.Operation{
		OperationID: "listServices",
		Method:      http.MethodGet,
		Path:        "/api/v1/services",
		Summary:     "Lister le catalogue des services (lecture seule)",
		Description: "Catalogue alimenté par la configuration, avec filtres texte, catégorie et tag.",
		Tags:        []string{"Catalogue"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusUnprocessableEntity, http.StatusInternalServerError},
	}, s.humaListServices)

	huma.Register(api, huma.Operation{
		OperationID: "getService",
		Method:      http.MethodGet,
		Path:        "/api/v1/services/{id}",
		Summary:     "Lire un service du catalogue",
		Description: "Retourne la fiche complète d'un service et le marqueur protected pour les unités critiques.",
		Tags:        []string{"Catalogue"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusInternalServerError},
	}, s.humaGetService)

	huma.Register(api, huma.Operation{
		OperationID: "getStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/status",
		Summary:     "Santé HTTP des services",
		Description: "Snapshot de santé HTTP ; refresh=1 ou true force un nouveau contrôle.",
		Tags:        []string{"Santé"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusInternalServerError},
	}, s.humaStatus)

	huma.Register(api, huma.Operation{
		OperationID: "getSystem",
		Method:      http.MethodGet,
		Path:        "/api/v1/system",
		Summary:     "Métriques système de l'hôte",
		Description: "CPU, RAM, swap et partitions clés via portal-agent.",
		Tags:        []string{"Santé"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusBadGateway, http.StatusServiceUnavailable},
	}, s.humaSystem)

	huma.Register(api, huma.Operation{
		OperationID: "listUnits",
		Method:      http.MethodGet,
		Path:        "/api/v1/units",
		Summary:     "État systemd des unités autorisées",
		Description: "État des unités allowlistées par portal-agent.",
		Tags:        []string{"Exploitation"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusBadGateway, http.StatusServiceUnavailable},
	}, s.humaUnits)

	huma.Register(api, huma.Operation{
		OperationID:  "unitAction",
		Method:       http.MethodPost,
		Path:         "/api/v1/units/{unit}/action",
		Summary:      "Exécuter une action systemd (admin)",
		Description:  "Démarre, arrête, redémarre ou recharge une unité autorisée. Les mutations exigent le cookie de session, le jeton CSRF et l'origine autorisée. force=true contourne la protection des unités critiques et est tracé dans l'audit.",
		Tags:         []string{"Exploitation"},
		Security:     mutateSecurity,
		MaxBodyBytes: maxBodyBytes,
		Errors:       []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity, http.StatusBadGateway, http.StatusServiceUnavailable},
	}, s.humaUnitAction)

	huma.Register(api, huma.Operation{
		OperationID: "unitLogs",
		Method:      http.MethodGet,
		Path:        "/api/v1/units/{unit}/logs",
		Summary:     "Lire les logs récents d'une unité (admin)",
		Description: "Retourne les dernières lignes journalctl --user d'une unité autorisée.",
		Tags:        []string{"Exploitation"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusBadGateway, http.StatusServiceUnavailable},
	}, s.humaUnitLogs)

	huma.Register(api, huma.Operation{
		OperationID: "getArchitecture",
		Method:      http.MethodGet,
		Path:        "/api/v1/architecture",
		Summary:     "Graphe d'architecture du mini-cloud",
		Description: "Couches, nœuds, arêtes et états santé/systemd décorés pour la page Architecture.",
		Tags:        []string{"Architecture"},
		Security:    readSecurity,
		Errors:      []int{http.StatusUnauthorized, http.StatusInternalServerError},
	}, s.humaArchitecture)
}

type emptyInput struct{}

type meOutput struct {
	Body struct {
		User        User   `json:"user"`
		CSRFToken   string `json:"csrf_token"`
		PasskeysURL string `json:"passkeys_url"`
	}
}

func (s *Server) humaMe(ctx context.Context, _ *emptyInput) (*meOutput, error) {
	sess := apiSessionFromContext(ctx)
	if sess == nil {
		return nil, newAPIError(http.StatusUnauthorized, "unauthorized", "authentification requise", nil)
	}
	out := &meOutput{}
	out.Body.User = sess.User
	out.Body.CSRFToken = sess.CSRF
	out.Body.PasskeysURL = s.passkeysURL()
	return out, nil
}

type listServicesInput struct {
	Query    string `query:"q" doc:"Recherche texte dans le nom, la description, la catégorie et les tags"`
	Category string `query:"category" doc:"Filtrer par catégorie"`
	Tag      string `query:"tag" doc:"Filtrer par tag"`
	Limit    int    `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Nombre maximum de services retournés"`
	Offset   int    `query:"offset" default:"0" minimum:"0" doc:"Décalage de pagination"`
}

type listServicesOutput struct {
	Body struct {
		Items  []catalog.Service `json:"items"`
		Total  int               `json:"total"`
		Limit  int               `json:"limit"`
		Offset int               `json:"offset"`
	}
}

func (s *Server) humaListServices(_ context.Context, input *listServicesInput) (*listServicesOutput, error) {
	limit := input.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := input.Offset
	if offset < 0 {
		offset = 0
	}
	items, total := s.store.List(catalog.ListFilter{
		Query: input.Query, Category: input.Category, Tag: input.Tag, Limit: limit, Offset: offset,
	})
	out := &listServicesOutput{}
	out.Body.Items = items
	out.Body.Total = total
	out.Body.Limit = limit
	out.Body.Offset = offset
	return out, nil
}

type getServiceInput struct {
	ID string `path:"id" doc:"Identifiant du service"`
}

type serviceDetailBody struct {
	catalog.Service
	Protected bool `json:"protected" doc:"Indique si l'unité associée est protégée (actions forcées requises)"`
}

type getServiceOutput struct {
	ETag string `header:"ETag"`
	Body serviceDetailBody
}

func (s *Server) humaGetService(_ context.Context, input *getServiceInput) (*getServiceOutput, error) {
	svc, err := s.store.Get(input.ID)
	if err != nil {
		return nil, newAPIError(http.StatusNotFound, "not_found", "service introuvable", nil)
	}
	out := &getServiceOutput{ETag: etag(svc.Version)}
	out.Body.Service = svc
	out.Body.Protected = protectedUnits[svc.Unit]
	return out, nil
}

type statusInput struct {
	Refresh string `query:"refresh" doc:"Force un nouveau contrôle (1 ou true)"`
}

type statusOutput struct {
	Body struct {
		CheckedAt time.Time      `json:"checked_at"`
		Items     []StatusResult `json:"items"`
	}
}

func (s *Server) humaStatus(ctx context.Context, input *statusInput) (*statusOutput, error) {
	refresh := input.Refresh == "1" || strings.EqualFold(input.Refresh, "true")
	snap := s.status.snapshot(ctx, refresh)
	out := &statusOutput{}
	out.Body.CheckedAt = snap.CheckedAt
	out.Body.Items = snap.Items
	return out, nil
}

type systemOutput struct {
	Body agent.SystemInfo
}

func (s *Server) humaSystem(ctx context.Context, _ *emptyInput) (*systemOutput, error) {
	if !s.agent.Enabled() {
		return nil, newAPIError(http.StatusServiceUnavailable, "agent_disabled", "agent d'opérations non configuré", nil)
	}
	info, err := s.agent.System(ctx)
	if err != nil {
		return nil, s.apiAgentError(err)
	}
	out := &systemOutput{}
	out.Body = info
	return out, nil
}

type listUnitsOutput struct {
	Body struct {
		Units []agent.UnitStatus `json:"units"`
	}
}

func (s *Server) humaUnits(ctx context.Context, _ *emptyInput) (*listUnitsOutput, error) {
	if !s.agent.Enabled() {
		return nil, newAPIError(http.StatusServiceUnavailable, "agent_disabled", "agent d'opérations non configuré", nil)
	}
	units, err := s.agent.Status(ctx)
	if err != nil {
		return nil, s.apiAgentError(err)
	}
	out := &listUnitsOutput{}
	out.Body.Units = units
	return out, nil
}

type unitActionInput struct {
	Unit string `path:"unit" doc:"Nom de l'unité systemd (ex. forgejo.service)"`
	CSRF string `header:"X-CSRF-Token" doc:"Jeton CSRF fourni par /api/v1/me (obligatoire pour les mutations)"`
	Body struct {
		Action string `json:"action" enum:"start,stop,restart,reload" doc:"Action systemd à exécuter"`
		Force  bool   `json:"force,omitempty" doc:"Contourne la protection des unités critiques (tracé dans l'audit)"`
	}
}

type unitActionOutput struct {
	Body agent.ActionResult
}

func (s *Server) humaUnitAction(ctx context.Context, input *unitActionInput) (*unitActionOutput, error) {
	sess, req, err := requireAPIAdminContext(ctx)
	if err != nil {
		return nil, err
	}
	if !s.apiCSRFValid(req, sess) {
		return nil, newAPIError(http.StatusForbidden, "csrf_failed", "jeton CSRF invalide", nil)
	}
	unit := input.Unit
	if strings.Contains(unit, "/") || strings.Contains(unit, "..") {
		return nil, newAPIError(http.StatusBadRequest, "invalid_unit", "unité invalide", nil)
	}
	action := strings.ToLower(strings.TrimSpace(input.Body.Action))
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		return nil, newAPIError(http.StatusUnprocessableEntity, "validation_error", "action invalide", map[string]string{"action": "start, stop, restart ou reload"})
	}
	result, err := s.agent.Action(ctx, unit, action, input.Body.Force)
	if err != nil {
		s.audit("unit_action_failed", sess.User.Username, map[string]any{"unit": unit, "action": action, "force": input.Body.Force, "error": err.Error()})
		return nil, s.apiAgentError(err)
	}
	s.audit("unit_action", sess.User.Username, map[string]any{"unit": unit, "action": action, "force": result.Force, "ok": result.OK})
	out := &unitActionOutput{}
	out.Body = result
	return out, nil
}

type unitLogsInput struct {
	Unit  string `path:"unit" doc:"Nom de l'unité systemd (ex. forgejo.service)"`
	Lines int    `query:"lines" default:"200" minimum:"1" maximum:"500" doc:"Nombre de lignes récentes"`
}

type unitLogsOutput struct {
	Body agent.LogsResult
}

func (s *Server) humaUnitLogs(ctx context.Context, input *unitLogsInput) (*unitLogsOutput, error) {
	if _, _, err := requireAPIAdminContext(ctx); err != nil {
		return nil, err
	}
	unit := input.Unit
	if strings.Contains(unit, "/") || strings.Contains(unit, "..") {
		return nil, newAPIError(http.StatusBadRequest, "invalid_unit", "unité invalide", nil)
	}
	lines := input.Lines
	if lines <= 0 {
		lines = 200
	}
	if lines > 500 {
		lines = 500
	}
	result, err := s.agent.Logs(ctx, unit, lines)
	if err != nil {
		return nil, s.apiAgentError(err)
	}
	out := &unitLogsOutput{}
	out.Body = result
	return out, nil
}

type architectureOutput struct {
	Body ArchitectureData
}

func (s *Server) humaArchitecture(ctx context.Context, _ *emptyInput) (*architectureOutput, error) {
	req := apiRequestFromContext(ctx)
	if req == nil {
		return nil, newAPIError(http.StatusInternalServerError, "internal_error", "requête indisponible", nil)
	}
	out := &architectureOutput{}
	out.Body = s.architectureData(req)
	return out, nil
}
