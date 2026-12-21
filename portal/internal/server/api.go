package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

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

func (s *Server) passkeysURL() string {
	return strings.TrimRight(s.cfg.OIDCIssuer, "/") + "/settings/two-factor-authentication"
}

func (s *Server) handleAPIMe(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPI(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":         sess.User,
		"csrf_token":   sess.CSRF,
		"passkeys_url": s.passkeysURL(),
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

func (s *Server) handleAPIGetService(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	svc, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "service introuvable")
		return
	}
	w.Header().Set("ETag", etag(svc.Version))
	writeJSON(w, http.StatusOK, struct {
		catalog.Service
		Protected bool `json:"protected"`
	}{Service: svc, Protected: protectedUnits[svc.Unit]})
}

func (s *Server) handleAPIStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	snap := s.status.snapshot(r.Context(), refresh)
	writeJSON(w, http.StatusOK, map[string]any{"checked_at": snap.CheckedAt, "items": snap.Items})
}

func (s *Server) handleAPISystem(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	if !s.agent.Enabled() {
		writeAPIError(w, http.StatusServiceUnavailable, "agent_disabled", "agent d'opérations non configuré")
		return
	}
	info, err := s.agent.System(r.Context())
	if err != nil {
		s.writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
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

func (s *Server) handleAPIArchitecture(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAPI(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.architectureData(r))
}

func (s *Server) handleAPIUnitAction(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAPIAdmin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Action string `json:"action"`
		Force  bool   `json:"force"`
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
	result, err := s.agent.Action(r.Context(), unit, action, body.Force)
	if err != nil {
		s.writeAgentError(w, err)
		return
	}
	s.audit("unit_action", sess.User.Username, map[string]any{"unit": unit, "action": action, "force": result.Force, "ok": result.OK})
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

func (s *Server) agentSystem(r *http.Request) (*agent.SystemInfo, error) {
	if !s.agent.Enabled() {
		return nil, agent.ErrDisabled
	}
	info, err := s.agent.System(r.Context())
	if err != nil {
		return nil, err
	}
	return &info, nil
}
