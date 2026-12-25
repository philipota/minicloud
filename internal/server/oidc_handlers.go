package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) setWebCookie(w http.ResponseWriter, r *http.Request, name, value, path string, maxAge int, sameSite http.SameSite) {
	secure := strings.HasPrefix(s.cfg.PublicURL, "https://") || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	// Secure suit PublicURL/TLS/X-Forwarded-Proto ; false n'est autorisé que
	// pour un déploiement HTTP local explicite (tests/POC).
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: sameSite})
}

func (s *Server) redirectURI(r *http.Request) string {
	if strings.TrimSpace(s.cfg.PublicURL) != "" && !strings.Contains(s.cfg.PublicURL, "localhost") {
		return strings.TrimRight(s.cfg.PublicURL, "/") + "/auth/callback"
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/auth/callback"
}

func (s *Server) oidcFromSettings(r *http.Request) (*auth.OIDCManager, error) {
	ctx := r.Context()
	cfg, err := s.deps.Settings.Get(ctx, settings.SectionIdentity)
	if err != nil {
		return nil, err
	}
	var vals map[string]string
	if err := json.Unmarshal(cfg.Value, &vals); err != nil {
		vals = map[string]string{}
	}
	issuer, clientID := strings.TrimSpace(vals["issuer"]), strings.TrimSpace(vals["clientId"])
	clientSecret, err := s.deps.Settings.ResolveSecret(ctx, settings.SectionIdentity, "clientSecret")
	if err != nil {
		return nil, err
	}
	if issuer == "" || clientID == "" || clientSecret == "" {
		return nil, errors.New("OIDC non configuré")
	}
	if err := auth.ValidateExternalIssuerURL(issuer); err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(issuer + "|" + clientID + "|" + clientSecret + "|" + s.redirectURI(r)))
	key := hex.EncodeToString(sum[:])
	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()
	if s.oidcMgr != nil && s.oidcKey == key {
		return s.oidcMgr, nil
	}
	mgr, err := auth.NewOIDCManagerWithStore(ctx, issuer, clientID, clientSecret, s.redirectURI(r), s.cfg.CAFile, s.deps.Store)
	if err != nil {
		return nil, err
	}
	s.oidcMgr, s.oidcKey = mgr, key
	return mgr, nil
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	mgr, err := s.oidcFromSettings(r)
	if err != nil {
		s.startBuiltinPortalFlow(w, r)
		return
	}
	authURL, state, err := mgr.Start()
	if err != nil {
		http.Error(w, "connexion impossible", http.StatusServiceUnavailable)
		return
	}
	s.setWebCookie(w, r, "minicloud_oidc_state", state, "/auth", 600, http.SameSiteLaxMode)
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stateCookie, cookieErr := r.Cookie("minicloud_oidc_state")
	s.setWebCookie(w, r, "minicloud_oidc_state", "", "/auth", -1, http.SameSiteLaxMode)
	if q.Get("error") != "" {
		http.Error(w, "authentification refusée", http.StatusUnauthorized)
		return
	}
	state, code := q.Get("state"), q.Get("code")
	if cookieErr != nil || state == "" || code == "" || subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(state)) != 1 {
		http.Error(w, "réponse OIDC invalide", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var principal auth.Principal
	if p, err := s.consumeBuiltinPortalFlow(r, state, code); err == nil {
		principal = p
		s.record(r, principal, principal.TenantUID, "", "auth.login", principal.UID, "user", "Succeeded", map[string]any{"provider": "minicloud-identity"})
	} else {
		mgr, err := s.oidcFromSettings(r)
		if err != nil {
			http.Error(w, "OIDC indisponible", http.StatusBadGateway)
			return
		}
		ident, err := mgr.Exchange(r.Context(), state, code)
		if err != nil {
			http.Error(w, "authentification échouée", http.StatusUnauthorized)
			return
		}
		p, err := s.deps.Store.FindUserBySubject(ctx, ident.Subject)
		if errors.Is(err, store.ErrNotFound) {
			tenants, terr := s.deps.Store.ListTenants(ctx)
			if terr != nil || len(tenants) == 0 {
				http.Error(w, "aucun tenant configuré", http.StatusServiceUnavailable)
				return
			}
			tenUID := tenants[0].UID
			if blocked, _ := s.deps.Store.IsUserBlocked(ctx, tenUID, ident.Subject, ident.Email); blocked {
				http.Error(w, "accès refusé", http.StatusForbidden)
				return
			}
			linked := false
			if ident.EmailVerified {
				if existing, ferr := s.deps.Store.FindUserByEmail(ctx, tenUID, ident.Email); ferr == nil {
					if existing.Disabled {
						http.Error(w, "accès refusé", http.StatusForbidden)
						return
					}
					p, err = s.deps.Store.SyncFederatedUserGroups(ctx, existing.TenantUID, existing.Subject, ident.Groups)
					linked = true
				} else if ferr != nil && !errors.Is(ferr, store.ErrNotFound) {
					http.Error(w, "provisionnement utilisateur impossible", http.StatusInternalServerError)
					return
				}
			}
			if !linked {
				p, err = s.deps.Store.UpsertUserBySubject(ctx, tenUID, ident.Subject, ident.Email, ident.Name, ident.Groups)
			}
		} else if err == nil {
			if blocked, _ := s.deps.Store.IsUserBlocked(ctx, p.TenantUID, ident.Subject, ident.Email); blocked || p.Disabled {
				http.Error(w, "accès refusé", http.StatusForbidden)
				return
			}
			p, err = s.deps.Store.SyncFederatedUserGroups(ctx, p.TenantUID, p.Subject, ident.Groups)
		}
		if err != nil {
			http.Error(w, "provisionnement utilisateur impossible", http.StatusInternalServerError)
			return
		}
		if p.Disabled {
			http.Error(w, "accès refusé", http.StatusForbidden)
			return
		}
		principal = auth.Principal{UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Subject: p.Subject, Email: p.Email, Name: p.Name, Groups: p.Groups, SecurityStamp: p.SecurityStamp}
	}
	raw, sess, err := s.webSessions.Create(principal)
	if err != nil {
		http.Error(w, "session impossible", http.StatusInternalServerError)
		return
	}
	s.setWebCookie(w, r, "minicloud_session", raw, "/", int((12 * time.Hour).Seconds()), http.SameSiteStrictMode)
	s.record(r, principal, principal.TenantUID, "", "auth.login", principal.UID, "user", "Succeeded", map[string]any{"kind": principal.Kind})
	_ = sess
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("minicloud_session")
	if err == nil {
		if sess, ok := s.webSessions.Get(cookie.Value); ok {
			_ = r.ParseForm()
			provided := r.Header.Get("X-CSRF-Token")
			if provided == "" {
				provided = r.PostFormValue("csrf")
			}
			if sess.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(sess.CSRFToken), []byte(provided)) != 1 {
				writeErr(w, 403, "csrf_failed", "jeton CSRF invalide", nil)
				return
			}
			s.webSessions.Delete(cookie.Value)
		}
	}
	s.setWebCookie(w, r, "minicloud_session", "", "/", -1, http.SameSiteStrictMode)
	s.setWebCookie(w, r, "minicloud_identity_session", "", "/", -1, http.SameSiteLaxMode)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

var _ = domain.ScopeTenant
