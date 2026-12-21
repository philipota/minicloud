package server

import (
	"errors"
	"net/http"
	"strings"
)

func (s *Server) requirePageAdmin(w http.ResponseWriter, r *http.Request) (*Session, bool) {
	sess, ok := s.currentSession(r)
	if !ok {
		s.redirect(w, r, http.StatusSeeOther, "/auth/login")
		return nil, false
	}
	if !sess.User.IsAdmin {
		s.renderErrorPage(w, r, http.StatusForbidden, "Accès refusé", "Cette action requiert le groupe administrateur.")
		return nil, false
	}
	return sess, true
}

func (s *Server) parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := r.ParseForm(); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.renderErrorPage(w, r, http.StatusRequestEntityTooLarge, "Formulaire trop volumineux", "Le formulaire dépasse la taille autorisée.")
		} else {
			s.renderErrorPage(w, r, http.StatusBadRequest, "Formulaire invalide", "Impossible de lire les données du formulaire.")
		}
		return false
	}
	return true
}

// handleServiceActionForm keeps the historical form endpoint compatible while
// the SvelteKit UI uses POST /api/v1/units/{unit}/action with JSON + CSRF.
func (s *Server) handleServiceActionForm(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requirePageAdmin(w, r)
	if !ok {
		return
	}
	if !s.parseForm(w, r) {
		return
	}
	if !s.formCSRFValid(r, sess) {
		s.renderErrorPage(w, r, http.StatusForbidden, "Requête refusée", "Jeton CSRF invalide.")
		return
	}
	id := r.PathValue("id")
	svc, err := s.store.Get(id)
	if err != nil {
		s.renderErrorPage(w, r, http.StatusNotFound, "Service introuvable", "Ce service n'existe pas dans le catalogue.")
		return
	}
	if svc.Unit == "" {
		s.redirect(w, r, http.StatusSeeOther, "/services/"+id+"?flash=action_failed")
		return
	}
	action := strings.ToLower(strings.TrimSpace(r.PostFormValue("action")))
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		s.renderErrorPage(w, r, http.StatusUnprocessableEntity, "Action invalide", "Action inconnue.")
		return
	}
	force := r.PostFormValue("force") == "1"
	result, err := s.agent.Action(r.Context(), svc.Unit, action, force)
	if err != nil {
		s.audit("unit_action_failed", sess.User.Username, map[string]any{"unit": svc.Unit, "action": action, "force": force, "error": err.Error()})
		s.redirect(w, r, http.StatusSeeOther, "/services/"+id+"?flash=action_failed")
		return
	}
	s.audit("unit_action", sess.User.Username, map[string]any{"unit": svc.Unit, "action": action, "force": result.Force, "ok": result.OK})
	s.redirect(w, r, http.StatusSeeOther, "/services/"+id+"?flash=action_ok")
}
