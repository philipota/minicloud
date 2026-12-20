package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"slices"
	"time"

	"golang.org/x/oauth2"
)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	verifier, challenge, err := pkcePair()
	if err != nil {
		s.renderErrorPage(w, r, http.StatusInternalServerError, "Connexion impossible", "Impossible de préparer la session OIDC.")
		return
	}
	nonce, err := randomToken(32)
	if err != nil {
		s.renderErrorPage(w, r, http.StatusInternalServerError, "Connexion impossible", "Impossible de préparer la session OIDC.")
		return
	}
	state, err := s.flows.create(nonce, verifier)
	if err != nil {
		s.renderErrorPage(w, r, http.StatusServiceUnavailable, "Connexion indisponible", "Trop de connexions en attente, réessayez dans quelques instants.")
		return
	}
	s.setCookie(w, oidcStateCookie, state, "/auth", 600, http.SameSiteLaxMode, true)
	authURL := s.oidc.config.AuthCodeURL(
		state,
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.SetAuthURLParam("code_challenge", challenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	)
	s.redirect(w, r, http.StatusFound, authURL)
}

func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	stateCookie, cookieErr := r.Cookie(oidcStateCookie)
	s.clearCookie(w, oidcStateCookie, "/auth", http.SameSiteLaxMode)

	if errCode := query.Get("error"); errCode != "" {
		s.logger.Warn("oidc callback error", "error", errCode)
		s.renderErrorPage(w, r, http.StatusUnauthorized, "Connexion refusée", "Authelia a refusé l'authentification.")
		return
	}
	state := query.Get("state")
	code := query.Get("code")
	if cookieErr != nil || state == "" || code == "" ||
		subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(state)) != 1 {
		s.renderErrorPage(w, r, http.StatusBadRequest, "Réponse OIDC invalide", "Le state OIDC est absent ou invalide.")
		return
	}
	flow, ok := s.flows.pop(state)
	if !ok {
		s.renderErrorPage(w, r, http.StatusBadRequest, "Réponse OIDC expirée", "Le flux OIDC est expiré ou déjà utilisé.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	user, err := s.oidc.exchangeAndVerify(ctx, code, flow.Nonce, flow.Verifier)
	if err != nil {
		s.logger.Warn("oidc verification failed", "error", err.Error())
		s.renderErrorPage(w, r, http.StatusUnauthorized, "Authentification échouée", "Le jeton OIDC n'a pas pu être validé.")
		return
	}
	user.IsAdmin = slices.Contains(user.Groups, s.cfg.AdminGroup)
	_, token, err := s.sessions.create(user)
	if err != nil {
		s.renderErrorPage(w, r, http.StatusInternalServerError, "Session impossible", "Impossible de créer la session.")
		return
	}
	s.setCookie(w, sessionCookieName, token, "/", int(s.cfg.SessionTTL.Seconds()), http.SameSiteStrictMode, true)
	s.audit("login", user.Username, map[string]any{"is_admin": user.IsAdmin})
	s.redirect(w, r, http.StatusSeeOther, "/")
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.currentSession(r)
	if !ok {
		s.clearCookie(w, sessionCookieName, "/", http.SameSiteStrictMode)
		s.redirect(w, r, http.StatusSeeOther, "/")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := r.ParseForm(); err != nil || !s.formCSRFValid(r, sess) {
		s.renderErrorPage(w, r, http.StatusForbidden, "Requête refusée", "Le jeton CSRF de déconnexion est invalide.")
		return
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		s.sessions.delete(cookie.Value)
	}
	s.clearCookie(w, sessionCookieName, "/", http.SameSiteStrictMode)
	s.audit("logout", sess.User.Username, nil)
	s.redirect(w, r, http.StatusSeeOther, "/")
}
