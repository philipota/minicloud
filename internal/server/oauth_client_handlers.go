package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

var defaultAppScopes = []string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/resources.read"}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *Server) appTenant(w http.ResponseWriter, r *http.Request) (domain.Tenant, bool) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Tenant{}, false
	}
	return ten, true
}

func (s *Server) handleApplicationsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	_, _ = s.deps.Store.EnsurePortalClient(r.Context(), ten.UID)
	_, _ = s.deps.Store.EnsureCLIClient(r.Context(), ten.UID)
	items, err := s.deps.Store.ListOAuthClients(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	window, total := pageSlice(items, page)
	resp := map[string]any{"items": window}
	applyPageMeta(resp, page, len(window), total)
	writeJSON(w, 200, resp)
}

func (s *Server) handleApplicationGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	if clientID == "minicloud-portal" {
		_, _ = s.deps.Store.EnsurePortalClient(r.Context(), ten.UID)
	}
	if clientID == "minicloud-cli" {
		_, _ = s.deps.Store.EnsureCLIClient(r.Context(), ten.UID)
	}
	client, err := s.deps.Store.GetOAuthClient(r.Context(), ten.UID, clientID)
	if err != nil {
		writeErr(w, 404, "not_found", "application introuvable", nil)
		return
	}
	writeJSON(w, 200, client)
}

func validateRedirectURI(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	if strings.HasPrefix(raw, "/") {
		u, err := url.Parse(raw)
		return err == nil && u.Fragment == "" && u.Host == ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "http":
		return u.Host != ""
	default:
		return validNativeRedirectURI(raw)
	}
}

// validNativeRedirectURI accepts exact custom-scheme callbacks used by mobile
// applications (for example gotify://oidc/callback), while rejecting dangerous
// or malformed schemes. The OAuth client must still register the exact URI.
func validNativeRedirectURI(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Fragment != "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "http" || scheme == "https" {
		return false
	}
	switch scheme {
	case "javascript", "data", "file", "vbscript", "blob", "about", "mailto", "tel", "sms":
		return false
	}
	for i, r := range scheme {
		if i == 0 {
			if r < 'a' || r > 'z' {
				return false
			}
			continue
		}
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '+' && r != '-' && r != '.' {
			return false
		}
	}
	return u.Host != "" || u.Path != ""
}

func validateAppScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		scopes = append([]string{}, defaultAppScopes...)
	}
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range scopes {
		scope := strings.TrimSpace(raw)
		if scope == "" || seen[scope] {
			continue
		}
		if !auth.IsKnownScope(scope) {
			return nil, errors.New("scope inconnu: " + scope)
		}
		seen[scope] = true
		out = append(out, scope)
	}
	if len(out) == 0 {
		return nil, errors.New("au moins un scope requis")
	}
	return out, nil
}

func normalizeRequiredPermission(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if len(value) > 128 || !rbac.PermissionForAction(rbac.Action(value)) {
		return "", errors.New("permission requise inconnue: " + value)
	}
	return value, nil
}

func (s *Server) handleApplicationCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name               string   `json:"name"`
		Public             bool     `json:"public"`
		RedirectURIs       []string `json:"redirectUris"`
		Scopes             []string `json:"scopes"`
		Trusted            bool     `json:"trusted"`
		ClientCertificate  string   `json:"clientCertificate"`
		RequiredPermission string   `json:"requiredPermission"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 80 {
		writeErr(w, 422, "validation_error", "nom d'application requis", nil)
		return
	}
	uris := []string{}
	for _, uri := range req.RedirectURIs {
		if !validateRedirectURI(uri) {
			writeErr(w, 422, "validation_error", "redirect URI invalide: "+uri, nil)
			return
		}
		uris = append(uris, strings.TrimSpace(uri))
	}
	if len(uris) == 0 {
		writeErr(w, 422, "validation_error", "au moins une redirect URI requise", nil)
		return
	}
	scopes, err := validateAppScopes(req.Scopes)
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	requiredPermission, err := normalizeRequiredPermission(req.RequiredPermission)
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	certPEM := ""
	if strings.TrimSpace(req.ClientCertificate) != "" {
		if _, normalized, cerr := auth.ParseClientCertificate(req.ClientCertificate); cerr != nil {
			writeErr(w, 422, "validation_error", cerr.Error(), nil)
			return
		} else {
			certPEM = normalized
		}
	}
	clientID, _ := domain.NewUID()
	client := domain.OAuthClient{TenantUID: ten.UID, ClientID: clientID, Name: req.Name, Public: req.Public, RedirectURIs: uris, Scopes: scopes, Trusted: req.Trusted, ClientCertificate: certPEM, RequiredPermission: requiredPermission}
	secret := ""
	if !client.Public && certPEM == "" {
		secret, err = auth.NewRandomToken(32)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		hash, err := auth.HashSecret(secret)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		client.SecretHash = hash
	}
	if err := s.deps.Store.CreateOAuthClient(r.Context(), client); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "application existante", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	stored, _ := s.deps.Store.GetOAuthClient(r.Context(), ten.UID, clientID)
	s.record(r, p, ten.UID, "", "applications.create", clientID, "application", "Succeeded", map[string]any{"name": client.Name, "public": client.Public, "scopes": client.Scopes})
	resp := map[string]any{"application": stored}
	if secret != "" {
		resp["clientSecret"] = secret
	}
	writeJSON(w, 201, resp)
}

func (s *Server) handleApplicationUpdate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	client, err := s.deps.Store.GetOAuthClient(r.Context(), ten.UID, clientID)
	if err != nil {
		writeErr(w, 404, "not_found", "application introuvable", nil)
		return
	}
	var req struct {
		Name               *string  `json:"name"`
		Public             *bool    `json:"public"`
		RedirectURIs       []string `json:"redirectUris"`
		Scopes             []string `json:"scopes"`
		Trusted            *bool    `json:"trusted"`
		ClientCertificate  *string  `json:"clientCertificate"`
		RequiredPermission *string  `json:"requiredPermission"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	name := client.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" || len(name) > 80 {
			writeErr(w, 422, "validation_error", "nom d'application requis", nil)
			return
		}
	}
	uris := client.RedirectURIs
	if req.RedirectURIs != nil {
		uris = nil
		for _, uri := range req.RedirectURIs {
			if !validateRedirectURI(uri) {
				writeErr(w, 422, "validation_error", "redirect URI invalide: "+uri, nil)
				return
			}
			uris = append(uris, strings.TrimSpace(uri))
		}
		if len(uris) == 0 {
			writeErr(w, 422, "validation_error", "au moins une redirect URI requise", nil)
			return
		}
	}
	scopes := client.Scopes
	if req.Scopes != nil {
		scopes, err = validateAppScopes(req.Scopes)
		if err != nil {
			writeErr(w, 422, "validation_error", err.Error(), nil)
			return
		}
	}
	public := client.Public
	if req.Public != nil {
		public = *req.Public
	}
	trusted := client.Trusted
	if req.Trusted != nil {
		trusted = *req.Trusted
	}
	certPEM := client.ClientCertificate
	if req.ClientCertificate != nil {
		if strings.TrimSpace(*req.ClientCertificate) == "" {
			certPEM = ""
		} else if _, normalized, cerr := auth.ParseClientCertificate(*req.ClientCertificate); cerr != nil {
			writeErr(w, 422, "validation_error", cerr.Error(), nil)
			return
		} else {
			certPEM = normalized
		}
	}
	requiredPermission := client.RequiredPermission
	if req.RequiredPermission != nil {
		requiredPermission, err = normalizeRequiredPermission(*req.RequiredPermission)
		if err != nil {
			writeErr(w, 422, "validation_error", err.Error(), nil)
			return
		}
	}
	secret := ""
	secretHash := client.SecretHash
	if !client.Public && public {
		// confidential → public: a public application has no client secret.
		secretHash = ""
		certPEM = ""
	} else if client.Public && !public {
		// public → confidential: generate a secret unless a certificate was provided.
		secretHash = ""
		if certPEM == "" {
			secret, err = auth.NewRandomToken(32)
			if err != nil {
				writeErr(w, 500, "internal_error", err.Error(), nil)
				return
			}
			hash, herr := auth.HashSecret(secret)
			if herr != nil {
				writeErr(w, 500, "internal_error", herr.Error(), nil)
				return
			}
			secretHash = hash
		}
	} else if certPEM != "" && req.ClientCertificate != nil {
		secretHash = ""
	}
	upd := domain.OAuthClient{TenantUID: ten.UID, ClientID: clientID, Name: name, Public: public, SecretHash: secretHash, ClientCertificate: certPEM, RedirectURIs: uris, Scopes: scopes, Trusted: trusted, RequiredPermission: requiredPermission}
	if err := s.deps.Store.UpdateOAuthClient(r.Context(), ten.UID, clientID, upd); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "application existante", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if !sameStringSlice(client.Scopes, scopes) || client.Public != public || client.Trusted != trusted || client.RequiredPermission != requiredPermission {
		_ = s.deps.Store.RevokeRefreshTokensForClient(r.Context(), ten.UID, clientID)
	}
	stored, _ := s.deps.Store.GetOAuthClient(r.Context(), ten.UID, clientID)
	s.record(r, p, ten.UID, "", "applications.update", clientID, "application", "Succeeded", map[string]any{"name": stored.Name, "public": stored.Public, "scopes": stored.Scopes})
	resp := map[string]any{"application": stored}
	if secret != "" {
		resp["clientSecret"] = secret
	}
	writeJSON(w, 200, resp)
}

func (s *Server) handleApplicationDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	if err := s.deps.Store.DeleteOAuthClient(r.Context(), ten.UID, clientID); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "cette application système ne peut pas être supprimée", nil)
		return
	} else if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "application introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "applications.delete", clientID, "application", "Succeeded", nil)
	writeJSON(w, 204, nil)
}

func (s *Server) handleApplicationRotateSecret(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	client, err := s.deps.Store.GetOAuthClient(r.Context(), ten.UID, clientID)
	if err != nil {
		writeErr(w, 404, "not_found", "application introuvable", nil)
		return
	}
	if client.Public {
		writeErr(w, 422, "validation_error", "une application publique n'a pas de secret client", nil)
		return
	}
	secret, err := auth.NewRandomToken(32)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	hash, err := auth.HashSecret(secret)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.UpdateOAuthClientSecret(r.Context(), ten.UID, clientID, hash); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "applications.secret.rotate", clientID, "application", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{"clientId": clientID, "clientSecret": secret})
}
