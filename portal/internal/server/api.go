package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/portal/internal/agent"
	"github.com/philipota/arp-homelab/portal/internal/catalog"
)

func (s *Server) requireAPI(w http.ResponseWriter, r *http.Request) (*Session, bool) {
	sess, ok := s.currentSession(r)
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", "authentification requise")
		return nil, false
	}
	return sess, true
}

func (s *Server) requireAPIAdmin(w http.ResponseWriter, r *http.Request, csrf bool) (*Session, bool) {
	sess, ok := s.requireAPI(w, r)
	if !ok {
		return nil, false
	}
	if !sess.User.IsAdmin {
		writeAPIError(w, http.StatusForbidden, "forbidden", "privilèges administrateur requis")
		return nil, false
	}
	if csrf && !s.apiCSRFValid(r, sess) {
		writeAPIError(w, http.StatusForbidden, "csrf_failed", "jeton CSRF invalide")
		return nil, false
	}
	return sess, true
}

func (s *Server) writeStoreError(w http.ResponseWriter, err error) {
	var validation *catalog.ValidationError
	if errors.As(err, &validation) {
		writeAPIErrorFields(w, http.StatusUnprocessableEntity, "validation_error", "données invalides", validation.Fields)
		return
	}
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", "service introuvable")
	case errors.Is(err, catalog.ErrConflict):
		writeAPIError(w, http.StatusConflict, "conflict", "un service avec cet id existe déjà")
	case errors.Is(err, catalog.ErrVersionMismatch):
		writeAPIError(w, http.StatusPreconditionFailed, "version_mismatch", "la version du service a changé")
	default:
		s.logger.Error("store error", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "erreur interne")
	}
}

func (s *Server) writeAgentError(w http.ResponseWriter, err error) {
	if errors.Is(err, agent.ErrDisabled) {
		writeAPIError(w, http.StatusServiceUnavailable, "agent_disabled", "agent d'opérations non configuré")
		return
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
		writeAPIError(w, status, code, aerr.Message)
		return
	}
	s.logger.Error("agent error", "error", err)
	writeAPIError(w, http.StatusBadGateway, "agent_unavailable", "agent d'opérations indisponible")
}

func (s *Server) handleAPIMe(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPI(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":       sess.User,
		"csrf_token": sess.CSRF,
	})
}

func (s *Server) handleAPIListServices(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	q := r.URL.Query()
	limit := 100
	if raw := q.Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = min(n, 500)
		}
	}
	offset := 0
	if raw := q.Get("offset"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			offset = n
		}
	}
	items, total := s.store.List(catalog.ListFilter{
		Query: q.Get("q"), Category: q.Get("category"), Tag: q.Get("tag"), Limit: limit, Offset: offset,
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

func (s *Server) handleAPICreateService(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPIAdmin(w, r, true)
	if !ok {
		return
	}
	var in catalog.ServiceInput
	if status, code, msg, err := decodeJSONBody(w, r, &in); err != nil {
		writeAPIError(w, status, code, msg)
		return
	}
	svc, err := s.store.Create(in, 0)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.audit("service_create", sess.User.Username, map[string]any{"service": svc.ID})
	w.Header().Set("Location", "/api/v1/services/"+svc.ID)
	w.Header().Set("ETag", etag(svc.Version))
	writeJSON(w, http.StatusCreated, svc)
}

func (s *Server) handleAPIGetService(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	svc, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	w.Header().Set("ETag", etag(svc.Version))
	writeJSON(w, http.StatusOK, svc)
}

func (s *Server) handleAPIUpdateService(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPIAdmin(w, r, true)
	if !ok {
		return
	}
	ifMatch, _, err := parseIfMatch(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_if_match", "en-tête If-Match invalide")
		return
	}
	var in catalog.ServiceInput
	if status, code, msg, err := decodeJSONBody(w, r, &in); err != nil {
		writeAPIError(w, status, code, msg)
		return
	}
	svc, err := s.store.Update(r.PathValue("id"), in, ifMatch)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.audit("service_update", sess.User.Username, map[string]any{"service": svc.ID})
	w.Header().Set("ETag", etag(svc.Version))
	writeJSON(w, http.StatusOK, svc)
}

func (s *Server) handleAPIPatchService(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPIAdmin(w, r, true)
	if !ok {
		return
	}
	ifMatch, _, err := parseIfMatch(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_if_match", "en-tête If-Match invalide")
		return
	}
	var patch catalog.ServicePatch
	if status, code, msg, err := decodeJSONBody(w, r, &patch); err != nil {
		writeAPIError(w, status, code, msg)
		return
	}
	svc, err := s.store.Patch(r.PathValue("id"), patch, ifMatch)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.audit("service_patch", sess.User.Username, map[string]any{"service": svc.ID})
	w.Header().Set("ETag", etag(svc.Version))
	writeJSON(w, http.StatusOK, svc)
}

func (s *Server) handleAPIDeleteService(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPIAdmin(w, r, true)
	if !ok {
		return
	}
	ifMatch, _, err := parseIfMatch(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_if_match", "en-tête If-Match invalide")
		return
	}
	id := r.PathValue("id")
	if err := s.store.Delete(id, ifMatch); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.audit("service_delete", sess.User.Username, map[string]any{"service": id})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAPIStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	snap := s.status.snapshot(r.Context(), refresh)
	writeJSON(w, http.StatusOK, map[string]any{"checked_at": snap.CheckedAt, "items": snap.Items})
}

func (s *Server) handleAPIUnits(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	if !s.agent.Enabled() {
		writeAPIError(w, http.StatusServiceUnavailable, "agent_disabled", "agent d'opérations non configuré")
		return
	}
	units, err := s.agent.Status(r.Context())
	if err != nil {
		s.writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"units": units})
}

func (s *Server) handleAPIUnitAction(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPIAdmin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Action string `json:"action"`
	}
	if status, code, msg, err := decodeJSONBody(w, r, &body); err != nil {
		writeAPIError(w, status, code, msg)
		return
	}
	action := strings.ToLower(strings.TrimSpace(body.Action))
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		writeAPIErrorFields(w, http.StatusUnprocessableEntity, "validation_error", "action invalide", map[string]string{"action": "start, stop, restart ou reload"})
		return
	}
	unit := r.PathValue("unit")
	if strings.Contains(unit, "/") || strings.Contains(unit, "..") {
		writeAPIError(w, http.StatusBadRequest, "invalid_unit", "unité invalide")
		return
	}
	result, err := s.agent.Action(r.Context(), unit, action)
	if err != nil {
		s.writeAgentError(w, err)
		return
	}
	s.audit("unit_action", sess.User.Username, map[string]any{"unit": unit, "action": action, "ok": result.OK})
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAPIUnitLogs(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPIAdmin(w, r, false); !ok {
		return
	}
	lines := 200
	if raw := r.URL.Query().Get("lines"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			lines = min(n, 500)
		}
	}
	unit := r.PathValue("unit")
	if strings.Contains(unit, "/") || strings.Contains(unit, "..") {
		writeAPIError(w, http.StatusBadRequest, "invalid_unit", "unité invalide")
		return
	}
	result, err := s.agent.Logs(r.Context(), unit, lines)
	if err != nil {
		s.writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) agentStatuses(r *http.Request) (map[string]agent.UnitStatus, bool) {
	if !s.agent.Enabled() {
		return nil, false
	}
	units, err := s.agent.Status(r.Context())
	if err != nil {
		s.logger.Warn("agent status unavailable", "error", err.Error())
		return nil, false
	}
	out := make(map[string]agent.UnitStatus, len(units))
	for _, unit := range units {
		out[unit.Unit] = unit
	}
	return out, true
}

func (s *Server) agentLogs(r *http.Request, unit string, lines int) ([]string, error) {
	if unit == "" {
		return nil, errors.New("ce service n'a pas d'unité systemd associée")
	}
	result, err := s.agent.Logs(r.Context(), unit, lines)
	if err != nil {
		return nil, err
	}
	return result.Lines, nil
}

func nowUTC() time.Time { return time.Now().UTC() }
