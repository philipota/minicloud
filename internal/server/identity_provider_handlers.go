package server

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/mfa"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

type builtinFlow struct {
	TenantName string
	TenantUID  string
	Nonce      string
	Verifier   string
	Expires    time.Time
}

type mfaFlow struct {
	TenantUID    string
	PrincipalUID string
	Expires      time.Time
	Attempts     int
}

func (s *Server) publicBaseURL(r *http.Request) string {
	if u := strings.TrimSpace(s.cfg.PublicURL); u != "" && !strings.Contains(u, "localhost") && !strings.Contains(u, "127.0.0.1") {
		return strings.TrimRight(u, "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) identityIssuer(r *http.Request, tenantRef string) string {
	version := "v1"
	if strings.Contains(r.URL.Path, "/v2.0/") {
		version = "v2.0"
	}
	return s.publicBaseURL(r) + "/identity/" + url.PathEscape(tenantRef) + "/" + version
}

func (s *Server) identityTenant(w http.ResponseWriter, r *http.Request) (domain.Tenant, bool) {
	ref := strings.TrimSpace(r.PathValue("tenant"))
	ten, err := s.deps.Store.GetTenant(r.Context(), ref)
	if err != nil {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Tenant{}, false
	}
	return ten, true
}

func (s *Server) identityRedirectAllowed(r *http.Request, raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" || u.Fragment != "" || u.User != nil {
		return false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme == "http" && !loopback {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if pub, err := url.Parse(s.publicBaseURL(r)); err == nil && strings.EqualFold(u.Host, pub.Host) && strings.EqualFold(u.Scheme, pub.Scheme) {
		return true
	}
	return loopback
}

// safeRedirectTarget validates a post-authentication redirect target for a
// browser navigation and returns a canonical target plus whether it is safe.
// It accepts internal relative paths ("/...") and absolute http(s) URLs whose
// origin is allowlisted by identityRedirectAllowed (the request host, the
// configured public base URL, or loopback). Absolute external targets,
// protocol-relative URLs and control characters are rejected to prevent open
// redirects. Callers that also support native app deep links (custom schemes)
// must validate those against a registered allowlist separately.
func (s *Server) safeRedirectTarget(r *http.Request, target string) (string, bool) {
	target = strings.TrimSpace(target)
	if target == "" || strings.ContainsAny(target, "\\\r\n") {
		return "", false
	}
	if strings.HasPrefix(target, "//") {
		return "", false
	}
	if strings.HasPrefix(target, "/") {
		return target, true
	}
	if s.identityRedirectAllowed(r, target) {
		return target, true
	}
	return "", false
}

func validRegisteredRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u.Host != ""
	case "http":
		host := strings.ToLower(u.Hostname())
		return u.Host != "" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
	default:
		return validNativeRedirectURI(raw)
	}
}

func (s *Server) clientAllowsRedirect(client domain.OAuthClient, r *http.Request, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for _, allowed := range client.RedirectURIs {
		allowed = strings.TrimSpace(allowed)
		if allowed == "" {
			continue
		}
		if strings.HasPrefix(allowed, "/") {
			if u.Path == allowed && u.Fragment == "" && s.identityRedirectAllowed(r, raw) {
				return true
			}
			continue
		}
		if allowed == raw && validRegisteredRedirect(raw) {
			return true
		}
	}
	return false
}

func (s *Server) lookupOAuthClient(r *http.Request, ten domain.Tenant, clientID string) (domain.OAuthClient, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return domain.OAuthClient{}, errors.New("client_id requis")
	}
	if clientID == "minicloud-portal" {
		return s.deps.Store.EnsurePortalClient(r.Context(), ten.UID)
	}
	if clientID == "minicloud-cli" {
		return s.deps.Store.EnsureCLIClient(r.Context(), ten.UID)
	}
	return s.deps.Store.GetOAuthClient(r.Context(), ten.UID, clientID)
}

func (s *Server) handleIdentityDiscovery(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	issuer := s.identityIssuer(r, ten.UID)
	base := issuer
	writeJSON(w, 200, map[string]any{
		"issuer":                                           issuer,
		"authorization_endpoint":                           base + "/authorize",
		"token_endpoint":                                   base + "/token",
		"userinfo_endpoint":                                base + "/userinfo",
		"jwks_uri":                                         base + "/jwks",
		"end_session_endpoint":                             base + "/logout",
		"revocation_endpoint":                              base + "/revoke",
		"introspection_endpoint":                           base + "/introspect",
		"response_types_supported":                         []string{"code"},
		"response_modes_supported":                         []string{"query"},
		"grant_types_supported":                            []string{"authorization_code", "client_credentials", "refresh_token"},
		"subject_types_supported":                          []string{"public"},
		"id_token_signing_alg_values_supported":            []string{"RS256"},
		"scopes_supported":                                 []string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/all", "api://minicloud/.default"},
		"token_endpoint_auth_methods_supported":            []string{"client_secret_basic", "client_secret_post", "private_key_jwt", "none"},
		"token_endpoint_auth_signing_alg_values_supported": []string{"ES256", "RS256", "PS256", "EdDSA"},
		"code_challenge_methods_supported":                 []string{"S256"},
	})
}

func (s *Server) handleIdentityJWKS(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.identityTenant(w, r); !ok {
		return
	}
	writeJSON(w, 200, s.idp.JWKS())
}

func (s *Server) identitySessionFromRequest(r *http.Request) (*auth.WebSession, bool) {
	for _, name := range []string{"minicloud_identity_session", "minicloud_session"} {
		if c, err := r.Cookie(name); err == nil {
			if sess, ok := s.webSessions.Get(c.Value); ok {
				principal, perr := s.deps.Store.GetPrincipal(r.Context(), sess.Principal.UID)
				if perr != nil || principal.Disabled || sess.SecurityStamp != principal.SecurityStamp {
					s.webSessions.Delete(c.Value)
					continue
				}
				sess.Principal = auth.Principal{UID: principal.UID, TenantUID: principal.TenantUID, Kind: principal.Kind, Subject: principal.Subject, Email: principal.Email, Name: principal.Name, Groups: principal.Groups, SecurityStamp: principal.SecurityStamp}
				return sess, true
			}
		}
	}
	return nil, false
}

type identityLoginData struct {
	TenantName, TenantUID, ClientID, RedirectURI, State, Nonce, Scope, CodeChallenge, Prompt, Error string
	MFARequired                                                                                     bool
	MFAChallenge                                                                                    string
}

var identityLoginTemplate = template.Must(template.New("mini-cloud-identity-login").Parse(`<!doctype html>
<html lang="fr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>MiniCloud Identity — {{.TenantName}}</title>
<link rel="icon" href="/favicon.svg">
<style>
:root { color-scheme: dark; font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif; }
* { box-sizing: border-box; }
body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #0b1220; color: #e8eef8; padding: 16px; }
.card { width: min(430px, 100%); background: #111a2b; border: 1px solid #26344d; border-radius: 12px; padding: 24px; display: grid; gap: 16px; }
.brand { display: flex; align-items: center; gap: .7rem; font-weight: 700; font-size: 1.12rem; }
.logo { width: 32px; height: 32px; border-radius: 8px; background: #2dd4bf; display: grid; place-items: center; color: #042f2a; font-weight: 900; }
.eyebrow { margin: 0; text-transform: uppercase; letter-spacing: .12em; font-size: .7rem; color: #2dd4bf; font-weight: 700; }
h1 { margin: .2rem 0 .35rem; font-size: 1.45rem; letter-spacing: -.02em; }
.muted { color: #93a4bd; font-size: .84rem; margin: 0; }
.field { display: grid; gap: .3rem; }
label { font-size: .78rem; color: #93a4bd; }
input { width: 100%; background: #162238; border: 1px solid #26344d; color: #e8eef8; border-radius: 8px; padding: 10px 12px; font: inherit; }
input:focus-visible, button:focus-visible { outline: 2px solid #2dd4bf; outline-offset: 2px; }
button { background: #2dd4bf; color: #042f2a; border: 0; border-radius: 8px; padding: .65rem .85rem; font: inherit; font-weight: 800; cursor: pointer; }
button:hover { background: #2dd4bf; }
button.secondary { background: #162645; color: #e8eef8; border: 1px solid #26344d; }
.alert { border: 1px solid #7f2d3d; background: #3a1722; color: #ffd0d7; border-radius: 10px; padding: .65rem .75rem; font-size: .84rem; }
.tenant { border: 1px solid #26344d; background: #162238; border-radius: 10px; padding: .6rem .7rem; font-size: .82rem; }
.tenant strong { color: #2dd4bf; }
footer { color: #6f84a4; font-size: .72rem; text-align: center; }
</style>
</head>
<body>
<main class="card">
  <div class="brand"><span class="logo">MC</span><span>MiniCloud Identity</span></div>
  <div>
    <p class="eyebrow">Connexion centralisée</p>
    <h1>Se connecter</h1>
    <p class="muted">Utilisez votre compte local du tenant pour accéder au portail et aux applications MiniCloud.</p>
  </div>
  <div class="tenant">Tenant <strong>{{.TenantName}}</strong> · application <strong>{{.ClientID}}</strong></div>
  {{if .Error}}<div class="alert" role="alert">{{.Error}}</div>{{end}}
  <form method="post" action="" style="display:grid;gap:.85rem">
    <input type="hidden" name="client_id" value="{{.ClientID}}">
    <input type="hidden" name="redirect_uri" value="{{.RedirectURI}}">
    <input type="hidden" name="state" value="{{.State}}">
    <input type="hidden" name="nonce" value="{{.Nonce}}">
    <input type="hidden" name="scope" value="{{.Scope}}">
    <input type="hidden" name="code_challenge" value="{{.CodeChallenge}}">
    <input type="hidden" name="code_challenge_method" value="S256">
    <input type="hidden" name="prompt" value="{{.Prompt}}">
    <input type="hidden" name="response_type" value="code">
    {{if .MFARequired}}
    <input type="hidden" name="mfa_challenge" value="{{.MFAChallenge}}">
    <p class="muted">Saisissez le code à 6 chiffres de votre application d'authentification ou un code de récupération.</p>
    <div class="field"><label for="totp">Code d'authentification</label><input id="totp" name="totp" type="text" inputmode="numeric" autocomplete="one-time-code" required autofocus placeholder="123456"></div>
    <button type="submit">Valider le code</button>
    {{else}}
    <div class="field"><label for="identifier">Adresse e-mail ou identifiant</label><input id="identifier" name="identifier" type="text" autocomplete="username" required autofocus placeholder="alice@exemple.test"></div>
    <div class="field"><label for="password">Mot de passe</label><input id="password" name="password" type="password" autocomplete="current-password" required></div>
    <button type="submit">Se connecter</button>
    {{end}}
  </form>
  {{if not .MFARequired}}
  <button type="button" id="passkey-login" class="secondary">Se connecter avec une passkey</button>
  <div id="passkey-error" class="alert" role="alert" hidden></div>
  {{end}}
  <footer>MiniCloud Identity · service d'identité partagé de la plateforme MiniCloud</footer>
</main>
<script src="/identity/assets/identity-auth.js" defer></script>
</body>
</html>`))

func renderIdentityLogin(w http.ResponseWriter, status int, data identityLoginData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = identityLoginTemplate.Execute(w, data)
}

type templateField struct{ Name, Value string }

type identityConsentData struct {
	TenantName string
	ClientID   string
	ClientName string
	Scopes     []consentScopeView
	Fields     []templateField
}

var identityConsentTemplate = template.Must(template.New("mini-cloud-identity-consent").Parse(`<!doctype html>
<html lang="fr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>MiniCloud Identity — Autorisation</title>
<link rel="icon" href="/favicon.svg">
<style>
:root { color-scheme: dark; font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif; }
* { box-sizing: border-box; }
body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #0b1220; color: #e8eef8; padding: 16px; }
.card { width: min(480px, 100%); background: #111a2b; border: 1px solid #26344d; border-radius: 12px; padding: 24px; display: grid; gap: 16px; }
.brand { display: flex; align-items: center; gap: .7rem; font-weight: 700; font-size: 1.12rem; }
.logo { width: 32px; height: 32px; border-radius: 8px; background: #2dd4bf; display: grid; place-items: center; color: #042f2a; font-weight: 900; }
.eyebrow { margin: 0; text-transform: uppercase; letter-spacing: .12em; font-size: .7rem; color: #2dd4bf; font-weight: 700; }
h1 { margin: .2rem 0 .35rem; font-size: 1.4rem; letter-spacing: -.02em; }
.muted { color: #93a4bd; font-size: .84rem; margin: 0; }
.scopes { list-style: none; margin: 0; padding: 0; display: grid; gap: .45rem; }
.scopes li { border: 1px solid #26344d; background: #162238; border-radius: 8px; padding: .55rem .65rem; font-size: .83rem; display: grid; gap: .15rem; }
code { color: #2dd4bf; font-size: .72rem; }
.actions { display: flex; gap: .6rem; flex-wrap: wrap; }
button { flex: 1; background: #2dd4bf; color: #042f2a; border: 0; border-radius: 8px; padding: .65rem .85rem; font: inherit; font-weight: 800; cursor: pointer; }
button:hover { background: #2dd4bf; }
button.secondary { background: #162645; color: #e8eef8; border: 1px solid #26344d; }
button:focus-visible { outline: 2px solid #2dd4bf; outline-offset: 2px; }
</style>
</head>
<body>
<main class="card">
  <div class="brand"><span class="logo">MC</span><span>MiniCloud Identity</span></div>
  <div>
    <p class="eyebrow">Consentement · {{.TenantName}}</p>
    <h1>Autoriser {{.ClientName}}</h1>
    <p class="muted">Cette application demande l'accès à votre identité et aux ressources MiniCloud selon les permissions suivantes. Les droits effectifs restent limités par votre RBAC MiniCloud.</p>
  </div>
  <ul class="scopes">
    {{range .Scopes}}<li><strong>{{.Label}}</strong><code>{{.Scope}}</code></li>{{end}}
  </ul>
  <form method="post" action="" class="actions">
    {{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
    <button type="submit" name="consent_action" value="allow">Autoriser</button>
    <button type="submit" name="consent_action" value="deny" class="secondary">Refuser</button>
  </form>
</body>
</html>`))

type consentScopeView struct{ Label, Scope string }

func (s *Server) renderConsent(w http.ResponseWriter, status int, ten domain.Tenant, client domain.OAuthClient, r *http.Request, scopes []string) {
	fields := []templateField{}
	for _, name := range []string{"client_id", "redirect_uri", "state", "nonce", "scope", "code_challenge", "code_challenge_method", "prompt", "response_type"} {
		if v := r.FormValue(name); v != "" {
			fields = append(fields, templateField{Name: name, Value: v})
		}
	}
	data := identityConsentData{TenantName: ten.Name, ClientID: client.ClientID, ClientName: client.Name, Fields: fields}
	for _, scope := range scopes {
		data.Scopes = append(data.Scopes, consentScopeView{Label: auth.ScopeLabel(scope), Scope: scope})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	wTemplate := identityConsentTemplate
	_ = wTemplate.Execute(w, map[string]any{
		"TenantName": data.TenantName, "ClientID": data.ClientID, "ClientName": data.ClientName,
		"Scopes": data.Scopes, "Fields": data.Fields,
	})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func redirectWithCode(redirectURI, code, state string) (string, error) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("code", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func redirectWithOAuthError(redirectURI, code, state string) (string, error) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("error", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// oidcRequiredPermissionAllowed evaluates an application's requiredPermission
// against the user's current effective RBAC grants (direct, group and custom
// role assignments). Applications without a requirement and non-user
// principals keep their existing behavior.
func (s *Server) oidcRequiredPermissionAllowed(ctx context.Context, ten domain.Tenant, client domain.OAuthClient, principal auth.Principal) bool {
	required := strings.TrimSpace(client.RequiredPermission)
	if required == "" || principal.Kind != "user" {
		return true
	}
	if principal.TenantUID != "" && principal.TenantUID != ten.UID {
		return false
	}
	principal.TenantUID = ten.UID
	return s.loadAuthz(ctx, principal).can(rbac.Action(required), rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID})
}

func (s *Server) handleIdentityAuthorize(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	clientID := firstNonEmpty(r.FormValue("client_id"))
	redirectURI := firstNonEmpty(r.FormValue("redirect_uri"))
	state := r.FormValue("state")
	nonce := r.FormValue("nonce")
	scope := firstNonEmpty(r.FormValue("scope"), "openid profile email groups")
	codeChallenge := firstNonEmpty(r.FormValue("code_challenge"))
	codeChallengeMethod := firstNonEmpty(r.FormValue("code_challenge_method"))
	prompt := firstNonEmpty(r.FormValue("prompt"))
	responseType := firstNonEmpty(r.FormValue("response_type"), "code")
	data := identityLoginData{
		TenantName: ten.Name, TenantUID: ten.UID, ClientID: clientID, RedirectURI: redirectURI, State: state,
		Nonce: nonce, Scope: scope, CodeChallenge: codeChallenge, Prompt: prompt,
	}
	errorPage := func(status int, msg string) {
		data.Error = msg
		renderIdentityLogin(w, status, data)
	}
	if responseType != "code" || clientID == "" || redirectURI == "" {
		errorPage(400, "Demande d'autorisation invalide : client_id, redirect_uri et response_type=code requis.")
		return
	}
	client, err := s.lookupOAuthClient(r, ten, clientID)
	if err != nil {
		errorPage(400, "Application cliente inconnue ou non enregistrée.")
		return
	}
	// redirect_uri is validated against the client's registered allowlist via
	// clientAllowsRedirect, not safeRedirectTarget: OAuth redirect URIs may
	// legitimately target a registered internal-domain callback (for example
	// *.home.lab) that a strict same-origin check would reject. safeRedirectTarget
	// remains the guard for same-origin redirects (logout/portal/meet entry).
	if !s.clientAllowsRedirect(client, r, redirectURI) {
		errorPage(400, "redirect_uri non autorisée pour cette application.")
		return
	}
	if !auth.ScopeAllowed(scope) {
		errorPage(400, "scope OIDC non supporté.")
		return
	}
	scopes := auth.NormalizeScopes(scope)
	if !auth.HasAllScopes(client.Scopes, scopes) {
		errorPage(400, "scope demandé non autorisé pour cette application.")
		return
	}
	if client.Public {
		if codeChallenge == "" || codeChallengeMethod != "S256" {
			errorPage(400, "PKCE S256 requis pour un client public.")
			return
		}
	} else if codeChallenge != "" && codeChallengeMethod != "S256" {
		errorPage(400, "code_challenge_method doit être S256.")
		return
	}
	confidential := !client.Public
	promptHas := func(want string) bool {
		for _, item := range strings.Fields(strings.ToLower(prompt)) {
			if item == want {
				return true
			}
		}
		return false
	}
	issueOrConsent := func(principal auth.Principal) {
		if !s.oidcRequiredPermissionAllowed(r.Context(), ten, client, principal) {
			loc, err := redirectWithOAuthError(redirectURI, "access_denied", state)
			if err != nil {
				http.Error(w, "redirect_uri invalide", http.StatusBadRequest)
				return
			}
			// loc est construit par redirectWithOAuthError sur le redirect_uri validé du client.
			// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
			http.Redirect(w, r, loc, http.StatusFound)
			return
		}
		consentAction := ""
		if r.Method == http.MethodPost {
			consentAction = strings.TrimSpace(r.PostFormValue("consent_action"))
		}
		if consentAction == "deny" {
			loc, err := redirectWithOAuthError(redirectURI, "access_denied", state)
			if err != nil {
				http.Error(w, "redirect_uri invalide", http.StatusBadRequest)
				return
			}
			// loc est construit par redirectWithOAuthError sur le redirect_uri validé du client.
			// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
			http.Redirect(w, r, loc, http.StatusFound)
			return
		}
		if !client.Trusted && consentAction != "allow" {
			granted, _ := s.deps.Store.GetOAuthConsent(r.Context(), ten.UID, principal.UID, client.ClientID)
			if !auth.HasAllScopes(granted, scopes) {
				if promptHas("none") {
					loc, err := redirectWithOAuthError(redirectURI, "consent_required", state)
					if err != nil {
						http.Error(w, "redirect_uri invalide", http.StatusBadRequest)
						return
					}
					// loc est construit par redirectWithOAuthError sur le redirect_uri validé du client.
					// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
					http.Redirect(w, r, loc, http.StatusFound)
					return
				}
				s.renderConsent(w, 200, ten, client, r, scopes)
				return
			}
		}
		if consentAction == "allow" {
			_ = s.deps.Store.SaveOAuthConsent(r.Context(), ten.UID, principal.UID, client.ClientID, scopes)
		}
		code, err := s.idp.IssueCode(ten.UID, ten.Name, client.ClientID, redirectURI, codeChallenge, principal, nonce, scope, confidential, 5*time.Minute)
		if err != nil {
			http.Error(w, "émission du code impossible", http.StatusInternalServerError)
			return
		}
		loc, err := redirectWithCode(redirectURI, code, state)
		if err != nil {
			http.Error(w, "redirect_uri invalide", http.StatusBadRequest)
			return
		}
		// loc est construit par redirectWithCode sur le redirect_uri validé du client.
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, loc, http.StatusFound)
	}
	if r.Method == http.MethodGet {
		// Reuse the central MiniCloud session for external OIDC applications even
		// when a client sends prompt=login (Gotify v3 defaults to it). The user
		// should never re-authenticate just because an application opened SSO.
		if sess, ok := s.identitySessionFromRequest(r); ok && sess.Principal.TenantUID == ten.UID && sess.Principal.Kind == "user" {
			issueOrConsent(sess.Principal)
			return
		}
		if promptHas("none") {
			loc, err := redirectWithOAuthError(redirectURI, "login_required", state)
			if err != nil {
				errorPage(400, "redirect_uri invalide.")
				return
			}
			// loc est construit par redirectWithOAuthError sur le redirect_uri validé du client.
			// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
			http.Redirect(w, r, loc, http.StatusFound)
			return
		}
	}
	if r.Method == http.MethodGet {
		renderIdentityLogin(w, 200, data)
		return
	}
	if challenge := strings.TrimSpace(r.FormValue("mfa_challenge")); challenge != "" {
		flow, ok := s.validateMFAChallenge(r, challenge)
		if !ok || flow.TenantUID != ten.UID {
			errorPage(401, "Défi MFA expiré, reconnectez-vous.")
			return
		}
		code := strings.TrimSpace(r.FormValue("totp"))
		verified := false
		totpErr := errors.New("MFA indisponible")
		if s.deps.MFA != nil {
			verified, totpErr = s.deps.MFA.Verify(r.Context(), ten.UID, flow.PrincipalUID, code, time.Now().UTC())
		}
		if totpErr != nil || !verified {
			attempts, locked := s.recordMFAFailure(challenge)
			data.MFARequired = true
			data.MFAChallenge = challenge
			if locked || attempts >= 5 || errors.Is(totpErr, mfa.ErrRateLimited) {
				s.clearMFAChallenge(w, r, challenge)
				errorPage(429, "Trop de tentatives MFA. Recommencez la connexion.")
				return
			}
			errorPage(401, "Code MFA invalide.")
			return
		}
		s.clearMFAChallenge(w, r, challenge)
		user, err := s.deps.Store.GetPrincipal(r.Context(), flow.PrincipalUID)
		if err != nil || user.Disabled || user.TenantUID != ten.UID {
			errorPage(401, "Compte indisponible.")
			return
		}
		principal := auth.Principal{UID: user.UID, TenantUID: user.TenantUID, Kind: user.Kind, Subject: user.Subject, Email: user.Email, Name: user.Name, Groups: user.Groups, SecurityStamp: user.SecurityStamp}
		rawSession, _, err := s.webSessions.Create(principal)
		if err != nil {
			http.Error(w, "session impossible", http.StatusInternalServerError)
			return
		}
		s.setWebCookie(w, r, "minicloud_identity_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteLaxMode)
		s.setWebCookie(w, r, "minicloud_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteStrictMode)
		s.record(r, principal, ten.UID, "", "identity.login", principal.UID, "user", "Succeeded", map[string]any{"clientId": client.ClientID, "provider": "minicloud-identity-mfa"})
		issueOrConsent(principal)
		return
	}
	if r.Method == http.MethodPost && strings.TrimSpace(r.PostFormValue("consent_action")) != "" {
		sess, ok := s.identitySessionFromRequest(r)
		if !ok || sess.Principal.TenantUID != ten.UID || sess.Principal.Kind != "user" {
			errorPage(401, "Session expirée, reconnectez-vous.")
			return
		}
		issueOrConsent(sess.Principal)
		return
	}
	identifier := r.FormValue("identifier")
	password := r.FormValue("password")
	loginKey := s.loginAttemptKey(ten.UID, identifier)
	if s.loginLocked(loginKey) {
		errorPage(429, "Trop de tentatives de connexion. Réessayez plus tard.")
		return
	}
	user, err := s.deps.Store.FindLocalUserByIdentifier(r.Context(), ten.UID, identifier)
	if err != nil || user.SecretHash == "" || !auth.VerifySecret(user.SecretHash, password) {
		s.recordLoginFailure(loginKey)
		errorPage(401, "Identifiants invalides.")
		return
	}
	s.resetLoginAttempts(loginKey)
	rec, mfaErr := s.deps.Store.GetPrincipalMFA(r.Context(), user.UID)
	if mfaErr != nil && !errors.Is(mfaErr, store.ErrNotFound) {
		errorPage(500, "État MFA indisponible.")
		return
	}
	if mfaErr == nil && rec.Confirmed {
		if s.deps.MFA == nil {
			errorPage(503, "MFA indisponible.")
			return
		}
		challenge, cErr := s.createMFAChallenge(w, r, ten.UID, user.UID)
		if cErr != nil {
			http.Error(w, "défi MFA impossible", http.StatusInternalServerError)
			return
		}
		data.MFARequired = true
		data.MFAChallenge = challenge
		renderIdentityLogin(w, 200, data)
		return
	}
	principal := auth.Principal{UID: user.UID, TenantUID: user.TenantUID, Kind: user.Kind, Subject: user.Subject, Email: user.Email, Name: user.Name, Groups: user.Groups, SecurityStamp: user.SecurityStamp}
	rawSession, _, err := s.webSessions.Create(principal)
	if err != nil {
		http.Error(w, "session impossible", http.StatusInternalServerError)
		return
	}
	s.setWebCookie(w, r, "minicloud_identity_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteLaxMode)
	s.setWebCookie(w, r, "minicloud_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteStrictMode)
	s.record(r, principal, ten.UID, "", "identity.login", principal.UID, "user", "Succeeded", map[string]any{"clientId": client.ClientID, "provider": "minicloud-identity"})
	issueOrConsent(principal)
}

func decodeBasicCredential(value string) string {
	// RFC 6749 section 2.3.1: client credentials in HTTP Basic auth use
	// application/x-www-form-urlencoded encoding. Clients such as
	// openid-client encode hyphens as %2D; decode before lookup/verification.
	if decoded, err := url.QueryUnescape(value); err == nil {
		return decoded
	}
	return value
}

func formClientCredentials(r *http.Request) (string, string) {
	clientID := strings.TrimSpace(r.FormValue("client_id"))
	clientSecret := r.FormValue("client_secret")
	if user, pass, ok := r.BasicAuth(); ok {
		if clientID == "" {
			clientID = strings.TrimSpace(decodeBasicCredential(user))
		}
		if clientSecret == "" {
			clientSecret = decodeBasicCredential(pass)
		}
	}
	return clientID, clientSecret
}

func (s *Server) authenticateOAuthClient(r *http.Request, client domain.OAuthClient, clientSecret, issuer string) error {
	assertion := strings.TrimSpace(r.FormValue("client_assertion"))
	if assertion != "" {
		if strings.TrimSpace(r.FormValue("client_assertion_type")) != msipkg.ClientAssertionType {
			return errors.New("client_assertion_type non supporté")
		}
		if strings.TrimSpace(client.ClientCertificate) == "" {
			return errors.New("certificat client non enregistré")
		}
		cert, _, err := auth.ParseClientCertificate(client.ClientCertificate)
		if err != nil {
			return err
		}
		expected := strings.TrimRight(issuer, "/") + "/token"
		claims, err := auth.VerifyClientAssertion(assertion, cert, client.ClientID, expected, time.Now().UTC())
		if err != nil {
			// Some clients set aud to the issuer authority itself.
			claims, err = auth.VerifyClientAssertion(assertion, cert, client.ClientID, issuer, time.Now().UTC())
			if err != nil {
				return err
			}
		}
		jti, _ := claims["jti"].(string)
		if !s.consumeAssertionJTI(jti, jwtClaimTime(claims["exp"])) {
			return errors.New("assertion rejouée")
		}
		return nil
	}
	if client.Public {
		return nil
	}
	if client.SecretHash != "" && clientSecret != "" && auth.VerifySecret(client.SecretHash, clientSecret) {
		return nil
	}
	return errors.New("authentification client requise")
}

func (s *Server) handleIdentityToken(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeErr(w, 400, "invalid_request", "formulaire invalide", nil)
		return
	}
	clientID, clientSecret := formClientCredentials(r)
	grantType := strings.TrimSpace(r.FormValue("grant_type"))
	issuer := s.identityIssuer(r, ten.UID)
	switch grantType {
	case "authorization_code":
		client, err := s.lookupOAuthClient(r, ten, clientID)
		if err != nil {
			writeErr(w, 401, "invalid_client", "application cliente inconnue", nil)
			return
		}
		if !client.Public {
			if aerr := s.authenticateOAuthClient(r, client, clientSecret, issuer); aerr != nil {
				writeErr(w, 401, "invalid_client", "authentification client requise", nil)
				return
			}
		}
		code := strings.TrimSpace(r.FormValue("code"))
		redirectURI := strings.TrimSpace(r.FormValue("redirect_uri"))
		verifier := strings.TrimSpace(r.FormValue("code_verifier"))
		item, err := s.idp.ConsumeCode(code, ten.UID, clientID, redirectURI, verifier)
		if err != nil {
			writeErr(w, 400, "invalid_grant", err.Error(), nil)
			return
		}
		if !s.oidcRequiredPermissionAllowed(r.Context(), ten, client, item.Principal) {
			writeErr(w, 400, "invalid_grant", "permission requise absente pour cette application", nil)
			return
		}
		scopes := auth.NormalizeScopes(item.Scope)
		if groups, gerr := s.deps.Store.EffectiveGroups(r.Context(), ten.UID, item.Principal.UID); gerr == nil {
			item.Principal.Groups = groups
		}
		roles, _ := s.effectiveApplicationRoles(r.Context(), ten.UID, clientID, item.Principal)
		accessToken, accessTok, err := s.deps.Tokens.GenerateScoped(r.Context(), item.Principal.UID, clientID, scopes, time.Hour)
		if err != nil {
			writeErr(w, 500, "server_error", "jeton indisponible", nil)
			return
		}
		idToken, err := s.idp.SignIDToken(issuer, clientID, item.Principal, item.Nonce, roles, time.Hour)
		if err != nil {
			writeErr(w, 500, "server_error", "id_token indisponible", nil)
			return
		}
		resp := map[string]any{
			"access_token": accessToken, "token_type": "Bearer", "expires_in": 3600,
			"id_token": idToken, "scope": item.Scope,
		}
		if containsScope(scopes, "offline_access") {
			rawRefresh, err := auth.NewRandomToken(32)
			if err != nil {
				writeErr(w, 500, "server_error", "refresh token indisponible", nil)
				return
			}
			rt := domain.OAuthRefreshToken{
				TokenHash: auth.HashOpaqueToken(rawRefresh), TenantUID: ten.UID, PrincipalUID: item.Principal.UID,
				ClientID: clientID, Scopes: scopes, ExpiresAt: time.Now().UTC().Add(30 * 24 * time.Hour), CreatedAt: time.Now().UTC(),
			}
			if err := s.deps.Store.CreateOAuthRefreshToken(r.Context(), rt); err != nil {
				writeErr(w, 500, "server_error", "refresh token indisponible", nil)
				return
			}
			resp["refresh_token"] = rawRefresh
		}
		s.recordTokenIssuance(r, ten, item.Principal.UID, clientID, "authorization_code", accessTok.UID, "Succeeded")
		writeJSON(w, 200, resp)
	case "refresh_token":
		client, err := s.lookupOAuthClient(r, ten, clientID)
		if err != nil {
			writeErr(w, 401, "invalid_client", "application cliente inconnue", nil)
			return
		}
		if !client.Public {
			if aerr := s.authenticateOAuthClient(r, client, clientSecret, issuer); aerr != nil {
				writeErr(w, 401, "invalid_client", "authentification client requise", nil)
				return
			}
		}
		rawRefresh := strings.TrimSpace(r.FormValue("refresh_token"))
		hash := auth.HashOpaqueToken(rawRefresh)
		rt, err := s.deps.Store.GetOAuthRefreshToken(r.Context(), hash)
		if err != nil || rt.TenantUID != ten.UID || rt.ClientID != clientID || rt.RevokedAt != nil || !time.Now().UTC().Before(rt.ExpiresAt) {
			writeErr(w, 400, "invalid_grant", "refresh token invalide ou expiré", nil)
			return
		}
		if !auth.HasAllScopes(client.Scopes, rt.Scopes) {
			_ = s.deps.Store.RevokeOAuthRefreshToken(r.Context(), hash)
			writeErr(w, 400, "invalid_grant", "scopes du jeton révoqués pour cette application", nil)
			return
		}
		principal, err := s.deps.Store.GetPrincipal(r.Context(), rt.PrincipalUID)
		if err != nil || principal.Disabled {
			writeErr(w, 400, "invalid_grant", "principal désactivé", nil)
			return
		}
		authPrincipal := auth.Principal{
			UID: principal.UID, TenantUID: principal.TenantUID, Kind: principal.Kind, Subject: principal.Subject,
			Email: principal.Email, Name: principal.Name, Groups: principal.Groups, SecurityStamp: principal.SecurityStamp,
		}
		if !s.oidcRequiredPermissionAllowed(r.Context(), ten, client, authPrincipal) {
			_ = s.deps.Store.RevokeOAuthRefreshToken(r.Context(), hash)
			writeErr(w, 400, "invalid_grant", "permission requise absente pour cette application", nil)
			return
		}
		_ = s.deps.Store.RevokeOAuthRefreshToken(r.Context(), hash)
		rawNew, err := auth.NewRandomToken(32)
		if err != nil {
			writeErr(w, 500, "server_error", "refresh token indisponible", nil)
			return
		}
		newRT := domain.OAuthRefreshToken{
			TokenHash: auth.HashOpaqueToken(rawNew), TenantUID: ten.UID, PrincipalUID: rt.PrincipalUID,
			ClientID: clientID, Scopes: rt.Scopes, ExpiresAt: time.Now().UTC().Add(30 * 24 * time.Hour), CreatedAt: time.Now().UTC(),
		}
		if err := s.deps.Store.CreateOAuthRefreshToken(r.Context(), newRT); err != nil {
			writeErr(w, 500, "server_error", "refresh token indisponible", nil)
			return
		}
		accessToken, accessTok, err := s.deps.Tokens.GenerateScoped(r.Context(), rt.PrincipalUID, clientID, rt.Scopes, time.Hour)
		if err != nil {
			writeErr(w, 500, "server_error", "jeton indisponible", nil)
			return
		}
		resp := map[string]any{
			"access_token": accessToken, "token_type": "Bearer", "expires_in": 3600,
			"refresh_token": rawNew, "scope": strings.Join(rt.Scopes, " "),
		}
		if containsScope(rt.Scopes, "openid") {
			p := auth.Principal{UID: principal.UID, TenantUID: principal.TenantUID, Kind: principal.Kind, Subject: principal.Subject, Email: principal.Email, Name: principal.Name, Groups: principal.Groups, SecurityStamp: principal.SecurityStamp}
			if groups, gerr := s.deps.Store.EffectiveGroups(r.Context(), ten.UID, principal.UID); gerr == nil {
				p.Groups = groups
			}
			roles, _ := s.effectiveApplicationRoles(r.Context(), ten.UID, clientID, auth.Principal{UID: principal.UID, TenantUID: principal.TenantUID, Kind: principal.Kind, Groups: principal.Groups})
			if idToken, err := s.idp.SignIDToken(issuer, clientID, p, "", roles, time.Hour); err == nil {
				resp["id_token"] = idToken
			}
		}
		s.recordTokenIssuance(r, ten, rt.PrincipalUID, clientID, "refresh_token", accessTok.UID, "Succeeded")
		writeJSON(w, 200, resp)
	case "client_credentials":
		if client, cerr := s.lookupOAuthClient(r, ten, clientID); cerr == nil && !client.Public {
			if aerr := s.authenticateOAuthClient(r, client, clientSecret, issuer); aerr != nil {
				writeErr(w, 401, "invalid_client", "authentification client requise", nil)
				return
			}
			scopeRaw := firstNonEmpty(r.FormValue("scope"), "api://minicloud/.default")
			scopes := auth.NormalizeScopes(scopeRaw)
			if !auth.ScopeAllowed(strings.Join(scopes, " ")) || !auth.HasAllScopes(client.Scopes, scopes) {
				writeErr(w, 400, "invalid_scope", "scope non supporté ou non autorisé pour cette application", nil)
				return
			}
			principalUID, perr := s.deps.Store.EnsureOAuthClientServicePrincipal(r.Context(), ten.UID, client.ClientID)
			if perr != nil {
				writeErr(w, 401, "invalid_client", "service principal lié indisponible", nil)
				return
			}
			principal, perr := s.deps.Store.GetPrincipal(r.Context(), principalUID)
			if perr != nil || principal.Disabled || principal.TenantUID != ten.UID {
				writeErr(w, 401, "invalid_client", "service principal lié désactivé", nil)
				return
			}
			accessToken, accessTok, err := s.deps.Tokens.GenerateScoped(r.Context(), principalUID, client.ClientID, scopes, time.Hour)
			if err != nil {
				writeErr(w, 500, "server_error", "jeton indisponible", nil)
				return
			}
			s.recordTokenIssuance(r, ten, principalUID, client.ClientID, "client_credentials", accessTok.UID, "Succeeded")
			writeJSON(w, 200, map[string]any{
				"access_token": accessToken, "token_type": "Bearer", "expires_in": 3600, "scope": strings.Join(scopes, " "),
			})
			return
		}
		if assertion := strings.TrimSpace(r.FormValue("client_assertion")); assertion != "" {
			if strings.TrimSpace(r.FormValue("client_assertion_type")) != msipkg.ClientAssertionType {
				writeErr(w, 400, "invalid_request", "client_assertion_type non supporté", nil)
				return
			}
			mi, principal, aerr := s.authenticateManagedIdentityAssertion(r, ten, clientID, assertion, issuer)
			if aerr != nil {
				writeErr(w, 401, "invalid_client", "assertion d'identité invalide", nil)
				return
			}
			resource := strings.TrimSpace(r.FormValue("resource"))
			if resource == "" {
				scope := strings.TrimSpace(firstNonEmpty(r.FormValue("scope"), "api://minicloud/all"))
				resource = strings.TrimSuffix(strings.Fields(scope)[0], "/.default")
			}
			if resource == "" || strings.ContainsAny(resource, " \r\n\x00") || len(resource) > 512 {
				writeErr(w, 400, "invalid_request", "resource invalide", nil)
				return
			}
			accessToken, expires, terr := s.idp.SignManagedIdentityToken(issuer, resource, ten.UID, principal.UID, mi.ClientID, mi.ResourceUID, msiTokenTTL)
			if terr != nil {
				writeErr(w, 500, "server_error", "jeton indisponible", nil)
				return
			}
			if s.deps.Tokens != nil {
				if _, rerr := s.deps.Tokens.RegisterJWT(r.Context(), accessToken, principal.UID, mi.ClientID, []string{resource}, expires); rerr != nil {
					writeErr(w, 500, "server_error", "jeton indisponible", nil)
					return
				}
			}
			now := time.Now().UTC()
			writeJSON(w, 200, map[string]any{
				"access_token": accessToken, "token_type": "Bearer",
				"expires_in": int(expires.Sub(now).Seconds()), "expires_on": expires.Unix(),
				"not_before": now.Unix(), "ext_expires_in": int(expires.Sub(now).Seconds()),
				"resource": resource, "client_id": mi.ClientID, "scope": resource + "/.default",
			})
			return
		}
		p, err := auth.AuthenticateServicePrincipal(r.Context(), s.deps.Store, clientID, clientSecret)
		if err != nil || p.TenantUID != ten.UID {
			writeErr(w, 401, "invalid_client", "identifiants client invalides", nil)
			return
		}
		scopes := auth.NormalizeScopes(firstNonEmpty(r.FormValue("scope"), "api://minicloud/all"))
		if !auth.ScopeAllowed(strings.Join(scopes, " ")) {
			writeErr(w, 400, "invalid_scope", "scope non supporté", nil)
			return
		}
		accessToken, accessTok, err := s.deps.Tokens.GenerateScoped(r.Context(), p.UID, clientID, scopes, time.Hour)
		if err != nil {
			writeErr(w, 500, "server_error", "jeton indisponible", nil)
			return
		}
		s.recordTokenIssuance(r, ten, p.UID, clientID, "client_credentials", accessTok.UID, "Succeeded")
		writeJSON(w, 200, map[string]any{
			"access_token": accessToken, "token_type": "Bearer", "expires_in": 3600, "scope": strings.Join(scopes, " "),
		})
	default:
		writeErr(w, 400, "unsupported_grant_type", "grant_type non supporté", nil)
	}
}

func containsScope(scopes []string, wanted string) bool {
	for _, s := range scopes {
		if s == wanted {
			return true
		}
	}
	return false
}

// recordTokenIssuance writes an audit event for a token issuance/refresh with
// only non-secret metadata: client ID, grant type, token UID and result. It
// never records access, refresh or ID token values.
func (s *Server) recordTokenIssuance(r *http.Request, ten domain.Tenant, actorUID, clientID, grantType, tokenUID, result string) {
	s.record(r, auth.Principal{UID: actorUID, TenantUID: ten.UID}, ten.UID, "", "identity.token", clientID, "oauth_token", result, map[string]any{
		"clientId":  clientID,
		"grantType": grantType,
		"tokenUid":  tokenUID,
	})
}

func serverBearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) < 7 || !strings.EqualFold(h[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
}

func (s *Server) handleIdentityUserinfo(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	raw := serverBearerToken(r)
	if raw == "" {
		writeErr(w, 401, "unauthenticated", "jeton Bearer requis", nil)
		return
	}
	p, err := s.deps.Tokens.Authenticate(r.Context(), raw)
	if err != nil || p.TenantUID != ten.UID {
		writeErr(w, 401, "invalid_token", "jeton invalide", nil)
		return
	}
	sub := p.Subject
	if sub == "" {
		sub = p.UID
	}
	resp := map[string]any{
		"sub": sub, "uid": p.UID, "tid": p.TenantUID, "name": p.Name,
		"preferred_username": firstNonEmpty(p.Name, p.Email, p.Subject),
		"email":              p.Email, "email_verified": true, "groups": p.Groups,
	}
	if roles, err := s.effectiveApplicationRoles(r.Context(), ten.UID, p.ClientID, p); err == nil && len(roles) > 0 {
		resp["roles"] = roles
	}
	writeJSON(w, 200, resp)
}

func (s *Server) authorizeIdentityTokenManagement(w http.ResponseWriter, r *http.Request, ten domain.Tenant, issuer string) bool {
	if raw := serverBearerToken(r); raw != "" {
		scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
		if s.deps.Tokens != nil {
			if p, err := s.deps.Tokens.Authenticate(r.Context(), raw); err == nil && p.TenantUID == ten.UID && s.allowed(p, rbac.ActionSettingsManage, scope) {
				return true
			}
		}
		if p, ok := s.principalFromMSIToken(r.Context(), raw); ok && p.TenantUID == ten.UID && s.allowed(p, rbac.ActionSettingsManage, scope) {
			return true
		}
	}
	clientID, clientSecret := formClientCredentials(r)
	if clientID != "" {
		if client, err := s.lookupOAuthClient(r, ten, clientID); err == nil && !client.Public {
			if s.authenticateOAuthClient(r, client, clientSecret, issuer) == nil {
				return true
			}
		}
	}
	writeErr(w, 401, "invalid_client", "authentification client confidentielle requise", nil)
	return false
}

func (s *Server) handleIdentityRevoke(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	if !s.authorizeIdentityTokenManagement(w, r, ten, s.identityIssuer(r, ten.UID)) {
		return
	}
	raw := firstNonEmpty(r.FormValue("token"))
	revoked := false
	if raw != "" {
		if _, p, ok := s.deps.Tokens.Inspect(r.Context(), raw); ok && p.TenantUID == ten.UID {
			if err := s.deps.Tokens.RevokeRaw(r.Context(), raw); err == nil {
				revoked = true
			}
		}
		refreshHash := auth.HashOpaqueToken(raw)
		if rt, err := s.deps.Store.GetOAuthRefreshToken(r.Context(), refreshHash); err == nil && rt.TenantUID == ten.UID {
			if err := s.deps.Store.RevokeOAuthRefreshToken(r.Context(), refreshHash); err == nil {
				revoked = true
			}
		}
	}
	writeJSON(w, 200, map[string]any{"revoked": revoked})
}

func (s *Server) handleIdentityIntrospect(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	if !s.authorizeIdentityTokenManagement(w, r, ten, s.identityIssuer(r, ten.UID)) {
		return
	}
	raw := firstNonEmpty(r.FormValue("token"))
	if tok, p, ok := s.deps.Tokens.Inspect(r.Context(), raw); ok && p.TenantUID == ten.UID {
		sub := p.Subject
		if sub == "" {
			sub = p.UID
		}
		resp := map[string]any{
			"active": true, "token_type": "Bearer", "sub": sub, "uid": p.UID, "tid": p.TenantUID,
			"client_id": tok.ClientID, "scope": strings.Join(tok.Scopes, " "),
			"exp": tok.ExpiresAt.Unix(), "iat": tok.CreatedAt.Unix(),
		}
		if groups, err := s.deps.Store.EffectiveGroups(r.Context(), ten.UID, p.UID); err == nil && len(groups) > 0 {
			resp["groups"] = groups
		}
		if roles, err := s.effectiveApplicationRoles(r.Context(), ten.UID, tok.ClientID, auth.Principal{UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Subject: p.Subject, Email: p.Email, Name: p.Name, Groups: p.Groups}); err == nil && len(roles) > 0 {
			resp["roles"] = roles
		}
		writeJSON(w, 200, resp)
		return
	}
	if rt, err := s.deps.Store.GetOAuthRefreshToken(r.Context(), auth.HashOpaqueToken(raw)); err == nil && rt.TenantUID == ten.UID && rt.RevokedAt == nil && time.Now().UTC().Before(rt.ExpiresAt) {
		resp := map[string]any{
			"active": true, "token_type": "refresh_token", "uid": rt.PrincipalUID, "tid": rt.TenantUID,
			"client_id": rt.ClientID, "scope": strings.Join(rt.Scopes, " "), "exp": rt.ExpiresAt.Unix(), "iat": rt.CreatedAt.Unix(),
		}
		if groups, err := s.deps.Store.EffectiveGroups(r.Context(), ten.UID, rt.PrincipalUID); err == nil && len(groups) > 0 {
			resp["groups"] = groups
		}
		if roles, err := s.effectiveApplicationRoles(r.Context(), ten.UID, rt.ClientID, auth.Principal{UID: rt.PrincipalUID, TenantUID: ten.UID, Kind: "user"}); err == nil && len(roles) > 0 {
			resp["roles"] = roles
		}
		writeJSON(w, 200, resp)
		return
	}
	writeJSON(w, 200, map[string]any{"active": false})
}

func (s *Server) handleIdentityLogout(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.identityTenant(w, r); !ok {
		return
	}
	for _, name := range []string{"minicloud_identity_session", "minicloud_session"} {
		if cookie, err := r.Cookie(name); err == nil && cookie.Value != "" {
			s.webSessions.Delete(cookie.Value)
		}
	}
	s.setWebCookie(w, r, "minicloud_identity_session", "", "/", -1, http.SameSiteLaxMode)
	s.setWebCookie(w, r, "minicloud_session", "", "/", -1, http.SameSiteStrictMode)
	target := firstNonEmpty(r.URL.Query().Get("post_logout_redirect_uri"), "/")
	if safe, ok := s.safeRedirectTarget(r, target); ok {
		target = safe
	} else {
		target = "/"
	}
	// target a été validé par safeRedirectTarget (chemin relatif interne ou
	// origine allowlistée), replié sur "/" sinon.
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) startBuiltinPortalFlow(w http.ResponseWriter, r *http.Request) {
	tenants, err := s.deps.Store.ListTenants(r.Context())
	if err != nil || len(tenants) == 0 {
		http.Redirect(w, r, "/?auth=unconfigured", http.StatusFound)
		return
	}
	ten := tenants[0]
	if ref := strings.TrimSpace(r.URL.Query().Get("tenant")); ref != "" {
		for _, candidate := range tenants {
			if candidate.Name == ref || candidate.UID == ref {
				ten = candidate
				break
			}
		}
	}
	_, _ = s.deps.Store.EnsurePortalClient(r.Context(), ten.UID)
	state, err := auth.NewRandomToken(32)
	if err != nil {
		http.Error(w, "connexion impossible", http.StatusServiceUnavailable)
		return
	}
	nonce, err := auth.NewRandomToken(32)
	if err != nil {
		http.Error(w, "connexion impossible", http.StatusServiceUnavailable)
		return
	}
	verifier, err := auth.NewRandomToken(32)
	if err != nil {
		http.Error(w, "connexion impossible", http.StatusServiceUnavailable)
		return
	}
	now := time.Now().UTC()
	flow := builtinFlow{TenantName: ten.Name, TenantUID: ten.UID, Nonce: nonce, Verifier: verifier, Expires: now.Add(10 * time.Minute)}
	if s.deps.Store != nil {
		payload, err := json.Marshal(flow)
		if err != nil {
			http.Error(w, "connexion impossible", http.StatusServiceUnavailable)
			return
		}
		if err := s.deps.Store.PutAuthFlow(r.Context(), "builtin-flow", state, payload, flow.Expires); err != nil {
			http.Error(w, "connexion impossible", http.StatusServiceUnavailable)
			return
		}
	} else {
		s.builtinMu.Lock()
		if s.builtinFlows == nil {
			s.builtinFlows = map[string]builtinFlow{}
		}
		for key, f := range s.builtinFlows {
			if now.After(f.Expires) {
				delete(s.builtinFlows, key)
			}
		}
		s.builtinFlows[state] = flow
		s.builtinMu.Unlock()
	}
	s.setWebCookie(w, r, "minicloud_oidc_state", state, "/auth", 600, http.SameSiteLaxMode)
	q := url.Values{}
	q.Set("client_id", "minicloud-portal")
	q.Set("redirect_uri", s.redirectURI(r))
	q.Set("response_type", "code")
	q.Set("scope", "openid profile email groups")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", auth.PKCEChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	authorizeURL := s.identityIssuer(r, ten.UID) + "/authorize?" + q.Encode()
	// The authorize redirect stays on the MiniCloud Identity origin derived from
	// the request/configured public URL; safeRedirectTarget enforces same-origin.
	if _, ok := s.safeRedirectTarget(r, authorizeURL); !ok {
		http.Error(w, "connexion impossible", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

func (s *Server) consumeBuiltinPortalFlow(r *http.Request, state, code string) (auth.Principal, error) {
	var flow builtinFlow
	if s.deps.Store != nil {
		rec, err := s.deps.Store.ConsumeAuthFlow(r.Context(), "builtin-flow", state)
		if err != nil {
			return auth.Principal{}, errors.New("state MiniCloud Identity inconnu")
		}
		if err := json.Unmarshal(rec.Payload, &flow); err != nil {
			return auth.Principal{}, errors.New("state MiniCloud Identity inconnu")
		}
	} else {
		s.builtinMu.Lock()
		var ok bool
		flow, ok = s.builtinFlows[state]
		if ok {
			delete(s.builtinFlows, state)
		}
		s.builtinMu.Unlock()
		if !ok {
			return auth.Principal{}, errors.New("state MiniCloud Identity inconnu")
		}
	}
	if time.Now().UTC().After(flow.Expires) {
		return auth.Principal{}, errors.New("state MiniCloud Identity inconnu")
	}
	item, err := s.idp.ConsumeCode(code, flow.TenantUID, "minicloud-portal", s.redirectURI(r), flow.Verifier)
	if err != nil {
		return auth.Principal{}, err
	}
	if item.Nonce != flow.Nonce {
		return auth.Principal{}, errors.New("nonce MiniCloud Identity invalide")
	}
	return item.Principal, nil
}
