package server

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

type builtinFlow struct {
	TenantName string
	TenantUID  string
	Nonce      string
	Verifier   string
	Expires    time.Time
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
	return s.publicBaseURL(r) + "/identity/" + url.PathEscape(tenantRef) + "/v1"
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

func (s *Server) handleIdentityDiscovery(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	_ = ten
	issuer := s.identityIssuer(r, r.PathValue("tenant"))
	base := issuer
	writeJSON(w, 200, map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                base + "/authorize",
		"token_endpoint":                        base + "/token",
		"userinfo_endpoint":                     base + "/userinfo",
		"jwks_uri":                              base + "/jwks",
		"end_session_endpoint":                  base + "/logout",
		"response_types_supported":              []string{"code"},
		"response_modes_supported":              []string{"query"},
		"grant_types_supported":                 []string{"authorization_code", "client_credentials"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "profile", "email", "groups"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post", "none"},
		"code_challenge_methods_supported":      []string{"S256"},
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
				return sess, true
			}
		}
	}
	return nil, false
}

type identityLoginData struct {
	TenantName    string
	TenantUID     string
	ClientID      string
	RedirectURI   string
	State         string
	Nonce         string
	Scope         string
	CodeChallenge string
	Prompt        string
	Error         string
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
body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: radial-gradient(circle at top, #12334a, #08101f 60%); color: #eef4ff; padding: 1.5rem; }
.card { width: min(430px, 100%); background: #101c33; border: 1px solid #243859; border-radius: 18px; padding: 2rem; box-shadow: 0 24px 80px rgb(0 0 0 / .35); display: grid; gap: 1rem; }
.brand { display: flex; align-items: center; gap: .7rem; font-weight: 700; font-size: 1.12rem; }
.logo { width: 34px; height: 34px; border-radius: 10px; background: linear-gradient(135deg, #5eead4, #38bdf8); display: grid; place-items: center; color: #062b28; font-weight: 900; }
.eyebrow { margin: 0; text-transform: uppercase; letter-spacing: .12em; font-size: .7rem; color: #5eead4; font-weight: 700; }
h1 { margin: .2rem 0 .35rem; font-size: 1.45rem; letter-spacing: -.02em; }
.muted { color: #94a6c5; font-size: .84rem; margin: 0; }
.field { display: grid; gap: .3rem; }
label { font-size: .78rem; color: #94a6c5; }
input { width: 100%; background: #0a1426; border: 1px solid #243859; color: #eef4ff; border-radius: 9px; padding: .62rem .7rem; font: inherit; }
input:focus-visible, button:focus-visible { outline: 2px solid #5eead4; outline-offset: 2px; }
button { background: #5eead4; color: #062b28; border: 0; border-radius: 9px; padding: .65rem .85rem; font: inherit; font-weight: 800; cursor: pointer; }
button:hover { background: #2dd4bf; }
.alert { border: 1px solid #7f2d3d; background: #3a1722; color: #ffd0d7; border-radius: 10px; padding: .65rem .75rem; font-size: .84rem; }
.tenant { border: 1px solid #243859; background: #0a1426; border-radius: 10px; padding: .6rem .7rem; font-size: .82rem; }
.tenant strong { color: #5eead4; }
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
    <input type="hidden" name="prompt" value="{{.Prompt}}">
    <input type="hidden" name="response_type" value="code">
    <div class="field"><label for="identifier">Adresse e-mail ou identifiant</label><input id="identifier" name="identifier" type="text" autocomplete="username" required autofocus placeholder="alice@exemple.test"></div>
    <div class="field"><label for="password">Mot de passe</label><input id="password" name="password" type="password" autocomplete="current-password" required></div>
    <button type="submit">Se connecter</button>
  </form>
  <footer>MiniCloud Identity · service d'identité partagé de la plateforme MiniCloud</footer>
</main>
</body>
</html>`))

func renderIdentityLogin(w http.ResponseWriter, status int, data identityLoginData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = identityLoginTemplate.Execute(w, data)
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

func (s *Server) handleIdentityAuthorize(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.identityTenant(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
	} else {
		_ = r.ParseForm()
	}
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
	if !s.identityRedirectAllowed(r, redirectURI) {
		errorPage(400, "redirect_uri non autorisée pour ce service.")
		return
	}
	if !auth.ScopeAllowed(scope) {
		errorPage(400, "scope OIDC non supporté.")
		return
	}
	confidential := false
	if sp, err := s.deps.Store.GetServicePrincipalByName(r.Context(), ten.UID, clientID); err == nil && sp.Kind == "service_principal" {
		confidential = true
	}
	if !confidential {
		if codeChallenge == "" || codeChallengeMethod != "S256" {
			errorPage(400, "PKCE S256 requis pour un client public.")
			return
		}
	}
	issue := func(principal auth.Principal) {
		code, err := s.idp.IssueCode(ten.UID, ten.Name, clientID, redirectURI, codeChallenge, principal, nonce, scope, confidential, 5*time.Minute)
		if err != nil {
			http.Error(w, "émission du code impossible", http.StatusInternalServerError)
			return
		}
		loc, err := redirectWithCode(redirectURI, code, state)
		if err != nil {
			http.Error(w, "redirect_uri invalide", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, loc, http.StatusFound)
	}
	if r.Method == http.MethodGet && prompt != "login" {
		if sess, ok := s.identitySessionFromRequest(r); ok && sess.Principal.TenantUID == ten.UID && sess.Principal.Kind == "user" {
			issue(sess.Principal)
			return
		}
	}
	if r.Method == http.MethodGet {
		renderIdentityLogin(w, 200, data)
		return
	}
	identifier := r.FormValue("identifier")
	password := r.FormValue("password")
	user, err := s.deps.Store.FindLocalUserByIdentifier(r.Context(), ten.UID, identifier)
	if err != nil || user.SecretHash == "" || !auth.VerifySecret(user.SecretHash, password) {
		errorPage(401, "Identifiants invalides.")
		return
	}
	principal := auth.Principal{UID: user.UID, TenantUID: user.TenantUID, Kind: user.Kind, Subject: user.Subject, Email: user.Email, Name: user.Name, Groups: user.Groups}
	rawSession, _, err := s.webSessions.Create(principal)
	if err != nil {
		http.Error(w, "session impossible", http.StatusInternalServerError)
		return
	}
	s.setWebCookie(w, r, "minicloud_identity_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteLaxMode)
	s.setWebCookie(w, r, "minicloud_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteStrictMode)
	s.record(r, principal, ten.UID, "", "identity.login", principal.UID, "user", "Succeeded", map[string]any{"clientId": clientID, "provider": "minicloud-identity"})
	issue(principal)
}

func formClientCredentials(r *http.Request) (string, string) {
	clientID := strings.TrimSpace(r.FormValue("client_id"))
	clientSecret := r.FormValue("client_secret")
	if user, pass, ok := r.BasicAuth(); ok {
		if clientID == "" {
			clientID = strings.TrimSpace(user)
		}
		if clientSecret == "" {
			clientSecret = pass
		}
	}
	return clientID, clientSecret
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
	issuer := s.identityIssuer(r, r.PathValue("tenant"))
	switch grantType {
	case "authorization_code":
		code := strings.TrimSpace(r.FormValue("code"))
		redirectURI := strings.TrimSpace(r.FormValue("redirect_uri"))
		verifier := strings.TrimSpace(r.FormValue("code_verifier"))
		item, err := s.idp.ConsumeCode(code, ten.UID, clientID, redirectURI, verifier)
		if err != nil {
			writeErr(w, 400, "invalid_grant", err.Error(), nil)
			return
		}
		if item.Confidential {
			p, err := auth.AuthenticateServicePrincipal(r.Context(), s.deps.Store, clientID, clientSecret)
			if err != nil || p.TenantUID != ten.UID {
				writeErr(w, 401, "invalid_client", "authentification client requise", nil)
				return
			}
		}
		accessToken, _, err := s.deps.Tokens.Generate(r.Context(), item.Principal.UID, time.Hour)
		if err != nil {
			writeErr(w, 500, "server_error", "jeton indisponible", nil)
			return
		}
		idToken, err := s.idp.SignIDToken(issuer, clientID, item.Principal, item.Nonce, time.Hour)
		if err != nil {
			writeErr(w, 500, "server_error", "id_token indisponible", nil)
			return
		}
		writeJSON(w, 200, map[string]any{
			"access_token": accessToken, "token_type": "Bearer", "expires_in": 3600,
			"id_token": idToken, "scope": item.Scope,
		})
	case "client_credentials":
		p, err := auth.AuthenticateServicePrincipal(r.Context(), s.deps.Store, clientID, clientSecret)
		if err != nil || p.TenantUID != ten.UID {
			writeErr(w, 401, "invalid_client", "identifiants client invalides", nil)
			return
		}
		accessToken, _, err := s.deps.Tokens.Generate(r.Context(), p.UID, time.Hour)
		if err != nil {
			writeErr(w, 500, "server_error", "jeton indisponible", nil)
			return
		}
		writeJSON(w, 200, map[string]any{
			"access_token": accessToken, "token_type": "Bearer", "expires_in": 3600,
			"scope": firstNonEmpty(r.FormValue("scope"), "api"),
		})
	default:
		writeErr(w, 400, "unsupported_grant_type", "grant_type non supporté", nil)
	}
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
	writeJSON(w, 200, map[string]any{
		"sub": sub, "uid": p.UID, "tid": p.TenantUID, "name": p.Name,
		"preferred_username": firstNonEmpty(p.Name, p.Email, p.Subject),
		"email":              p.Email, "groups": p.Groups,
	})
}

func (s *Server) handleIdentityLogout(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.identityTenant(w, r); !ok {
		return
	}
	s.setWebCookie(w, r, "minicloud_identity_session", "", "/", -1, http.SameSiteLaxMode)
	s.setWebCookie(w, r, "minicloud_session", "", "/", -1, http.SameSiteStrictMode)
	target := firstNonEmpty(r.URL.Query().Get("post_logout_redirect_uri"), "/")
	if target != "/" && !s.identityRedirectAllowed(r, target) {
		target = "/"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) startBuiltinPortalFlow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenants, err := s.deps.Store.ListTenants(ctx)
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
	s.builtinMu.Lock()
	if s.builtinFlows == nil {
		s.builtinFlows = map[string]builtinFlow{}
	}
	now := time.Now().UTC()
	for key, flow := range s.builtinFlows {
		if now.After(flow.Expires) {
			delete(s.builtinFlows, key)
		}
	}
	s.builtinFlows[state] = builtinFlow{TenantName: ten.Name, TenantUID: ten.UID, Nonce: nonce, Verifier: verifier, Expires: now.Add(10 * time.Minute)}
	s.builtinMu.Unlock()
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
	http.Redirect(w, r, s.identityIssuer(r, ten.Name)+"/authorize?"+q.Encode(), http.StatusFound)
}

func (s *Server) consumeBuiltinPortalFlow(r *http.Request, state, code string) (auth.Principal, error) {
	s.builtinMu.Lock()
	flow, ok := s.builtinFlows[state]
	if ok {
		delete(s.builtinFlows, state)
	}
	s.builtinMu.Unlock()
	if !ok || time.Now().UTC().After(flow.Expires) {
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
