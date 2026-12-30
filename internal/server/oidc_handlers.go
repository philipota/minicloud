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
	if tenantRef := strings.TrimSpace(r.URL.Query().Get("tenant")); tenantRef != "" {
		ten, terr := s.deps.Store.GetTenant(r.Context(), tenantRef)
		if terr != nil {
			http.Error(w, "tenant introuvable", http.StatusNotFound)
			return
		}
		s.setWebCookie(w, r, "minicloud_oidc_tenant", ten.UID, "/auth", 600, http.SameSiteLaxMode)
	} else {
		s.setWebCookie(w, r, "minicloud_oidc_tenant", "", "/auth", -1, http.SameSiteLaxMode)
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
	tenantCookie, tenantCookieErr := r.Cookie("minicloud_oidc_tenant")
	s.setWebCookie(w, r, "minicloud_oidc_tenant", "", "/auth", -1, http.SameSiteLaxMode)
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
		// The authorization code is persisted (and shared across instances)
		// without the SecurityStamp field, which is deliberately excluded from
		// JSON. Reload the principal before creating the web session so local
		// portal sessions pass the stamp check in the auth middleware.
		stored, perr := s.deps.Store.GetPrincipal(ctx, p.UID)
		if perr != nil || stored.Disabled {
			http.Error(w, "authentification échouée", http.StatusUnauthorized)
			return
		}
		principal = auth.Principal{
			UID: stored.UID, TenantUID: stored.TenantUID, Kind: stored.Kind, Subject: stored.Subject,
			Email: stored.Email, Name: stored.Name, Groups: stored.Groups, SecurityStamp: stored.SecurityStamp,
		}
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
		tenants, terr := s.deps.Store.ListTenants(ctx)
		if terr != nil || len(tenants) == 0 {
			http.Error(w, "aucun tenant configuré", http.StatusServiceUnavailable)
			return
		}
		tenUID := ""
		if tenantCookieErr == nil && strings.TrimSpace(tenantCookie.Value) != "" {
			if ten, gerr := s.deps.Store.GetTenant(ctx, strings.TrimSpace(tenantCookie.Value)); gerr == nil {
				tenUID = ten.UID
			} else {
				http.Error(w, "tenant introuvable", http.StatusNotFound)
				return
			}
		} else if len(tenants) == 1 {
			tenUID = tenants[0].UID
		} else {
			http.Error(w, "tenant requis pour la connexion OIDC", http.StatusBadRequest)
			return
		}
		issuer := mgr.Issuer()
		p, err := s.deps.Store.FindUserByExternalIdentity(ctx, tenUID, issuer, ident.Subject)
		if errors.Is(err, store.ErrNotFound) {
			if legacy, lerr := s.deps.Store.FindLegacyExternalUserBySubject(ctx, tenUID, ident.Subject); lerr == nil {
				p, err = s.deps.Store.LinkExternalIdentity(ctx, tenUID, legacy.UID, issuer, ident.Subject, ident.Groups)
			} else if !errors.Is(lerr, store.ErrNotFound) {
				err = lerr
			}
		}
		if errors.Is(err, store.ErrNotFound) {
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
					if existing.ExternalIssuer != "" || existing.ExternalSubject != "" || existing.ExternalIdentityKey != "" {
						http.Error(w, "compte déjà lié à une autre identité", http.StatusConflict)
						return
					}
					p, err = s.deps.Store.LinkExternalIdentity(ctx, tenUID, existing.UID, issuer, ident.Subject, ident.Groups)
					if err != nil {
						if errors.Is(err, store.ErrConflict) {
							http.Error(w, "compte déjà lié à une autre identité", http.StatusConflict)
						} else {
							http.Error(w, "provisionnement utilisateur impossible", http.StatusInternalServerError)
						}
						return
					}
					linked = true
				} else if ferr != nil && !errors.Is(ferr, store.ErrNotFound) {
					http.Error(w, "provisionnement utilisateur impossible", http.StatusInternalServerError)
					return
				}
			}
			if !linked {
				p, err = s.deps.Store.CreateExternalUser(ctx, tenUID, issuer, ident.Subject, ident.Email, ident.Name, ident.Groups)
				if errors.Is(err, store.ErrConflict) {
					if existing, ferr := s.deps.Store.FindUserByExternalIdentity(ctx, tenUID, issuer, ident.Subject); ferr == nil {
						p, err = existing, nil
					}
				}
			}
		} else if err == nil {
			if blocked, _ := s.deps.Store.IsUserBlocked(ctx, p.TenantUID, ident.Subject, ident.Email); blocked || p.Disabled {
				http.Error(w, "accès refusé", http.StatusForbidden)
				return
			}
			p, err = s.deps.Store.SyncUserGroupsByUID(ctx, p.TenantUID, p.UID, ident.Groups)
		}
		if errors.Is(err, store.ErrConflict) {
			http.Error(w, "identité déjà liée à un autre compte", http.StatusConflict)
			return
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
	s.setWebCookie(w, r, "minicloud_identity_session", raw, "/", int((12 * time.Hour).Seconds()), http.SameSiteLaxMode)
	s.record(r, principal, principal.TenantUID, "", "auth.login", principal.UID, "user", "Succeeded", map[string]any{"kind": principal.Kind})
	_ = sess
	// Fixed same-origin target after a successful login; no user input, so a
	// safeRedirectTarget check is unnecessary here.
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
	if identityCookie, ierr := r.Cookie("minicloud_identity_session"); ierr == nil && identityCookie.Value != "" {
		s.webSessions.Delete(identityCookie.Value)
	}
	s.setWebCookie(w, r, "minicloud_session", "", "/", -1, http.SameSiteStrictMode)
	s.setWebCookie(w, r, "minicloud_identity_session", "", "/", -1, http.SameSiteLaxMode)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

var _ = domain.ScopeTenant
