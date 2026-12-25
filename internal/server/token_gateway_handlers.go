package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

type tokenGatewayState struct {
	mu       sync.Mutex
	verifier cloudcompat.TokenVerifier
}

var tokenGatewayStates sync.Map // map[*Server]*tokenGatewayState

func (s *Server) tokenState() *tokenGatewayState {
	if existing, ok := tokenGatewayStates.Load(s); ok {
		return existing.(*tokenGatewayState)
	}
	state := &tokenGatewayState{}
	actual, _ := tokenGatewayStates.LoadOrStore(s, state)
	return actual.(*tokenGatewayState)
}

// SetCloudTokenVerifier injects the MSI/SPN token verifier used by the SQL
// and cache token gateway handlers. Passing nil restores the default
// MiniCloud Identity-backed verifier.
func (s *Server) SetCloudTokenVerifier(verifier cloudcompat.TokenVerifier) {
	state := s.tokenState()
	state.mu.Lock()
	state.verifier = verifier
	state.mu.Unlock()
}

func (s *Server) tokenVerifier() cloudcompat.TokenVerifier {
	state := s.tokenState()
	state.mu.Lock()
	verifier := state.verifier
	state.mu.Unlock()
	if verifier != nil {
		return verifier
	}
	return s.defaultCloudTokenVerifier()
}

// SQLTokenHandler returns the SQL token gateway handler. It validates an
// MSI/SPN bearer token through cloudcompat and returns a redacted SQL
// credential (never the token/password).
func (s *Server) SQLTokenHandler() http.Handler {
	return http.HandlerFunc(s.handleSQLToken)
}

// CacheTokenHandler returns the cache token gateway handler. It
// validates an MSI/SPN bearer token through cloudcompat and returns a
// redacted cache ACL credential (never the token/password).
func (s *Server) CacheTokenHandler() http.Handler {
	return http.HandlerFunc(s.handleCacheToken)
}

type sqlTokenRequest struct {
	Engine      cloudcompat.SQLEngine `json:"engine"`
	Username    string                `json:"username"`
	Token       string                `json:"token"`
	Password    string                `json:"password"`
	Database    string                `json:"database"`
	Permission  string                `json:"permission"`
	ResourceUID string                `json:"resourceUid"`
}

type cacheTokenRequest struct {
	Engine      cloudcompat.CacheEngine `json:"engine"`
	Username    string                  `json:"username"`
	Token       string                  `json:"token"`
	Password    string                  `json:"password"`
	Permission  string                  `json:"permission"`
	ResourceUID string                  `json:"resourceUid"`
}

func cloudTokenPrincipal(identity cloudcompat.TokenIdentity) (auth.Principal, bool) {
	uid := strings.TrimSpace(identity.PrincipalID)
	tenantUID := strings.TrimSpace(identity.TenantID)
	if uid == "" || tenantUID == "" {
		return auth.Principal{}, false
	}
	kind := strings.ToLower(strings.TrimSpace(identity.Kind))
	switch kind {
	case "msi", "managed_identity", "managedidentity", "system_assigned", "user_assigned", "systemassigned", "userassigned":
		kind = "managed_identity"
	case "service_principal", "serviceprincipal", "spn", "application", "app":
		kind = "service_principal"
	default:
		return auth.Principal{}, false
	}
	return auth.Principal{UID: uid, TenantUID: tenantUID, Kind: kind}, true
}

func (s *Server) authorizeCloudToken(ctx context.Context, identity cloudcompat.TokenIdentity, action rbac.Action, resourceUID string) bool {
	if s == nil || s.deps.Store == nil {
		return false
	}
	p, ok := cloudTokenPrincipal(identity)
	if !ok {
		return false
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if uid := strings.TrimSpace(resourceUID); uid != "" {
		res, err := s.deps.Store.GetResource(ctx, uid)
		if err == nil {
			if strings.TrimSpace(res.TenantUID) != p.TenantUID {
				return false
			}
			scope = rbac.Scope{
				Type: domain.ScopeResource, TenantUID: res.TenantUID,
				ProjectUID: res.ProjectUID, ResourceGroupUID: res.GroupUID, ResourceUID: res.UID,
			}
		} else if errors.Is(err, store.ErrNotFound) {
			if owner, ok := s.claimedGatewayTenant(uid); !ok || owner != p.TenantUID {
				return false
			}
		} else {
			return false
		}
	}
	return s.allowed(p, action, scope)
}

func (s *Server) handleSQLToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	var req sqlTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	if strings.TrimSpace(req.Token) == "" && strings.TrimSpace(req.Password) == "" {
		req.Token = auth.BearerToken(r)
	}
	gateway, err := cloudcompat.NewSQLTokenGateway(cloudcompat.SQLTokenGatewayConfig{
		Verifier:           s.tokenVerifier(),
		RequiredPermission: string(rbac.ActionResourcesAction),
	})
	if err != nil {
		s.recordCloudToken(r, "sql", string(req.Engine), nil, "Failed", http.StatusServiceUnavailable)
		cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured.")
		return
	}
	cred, err := gateway.Authenticate(r.Context(), cloudcompat.SQLAuthRequest{
		Engine:     req.Engine,
		Username:   req.Username,
		Token:      req.Token,
		Password:   req.Password,
		Database:   req.Database,
		Permission: req.Permission,
	})
	if err != nil {
		status, code, message := tokenHTTPError(err)
		s.recordCloudToken(r, "sql", string(req.Engine), nil, "Failed", status)
		cloudcompat.WriteErrorForRequest(w, r, status, code, message)
		return
	}
	if !s.authorizeCloudToken(r.Context(), cred.Principal, rbac.ActionResourcesAction, req.ResourceUID) {
		s.recordCloudToken(r, "sql", string(cred.Engine), &cred.Principal, "Denied", http.StatusForbidden)
		cloudcompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The access token is not authorized for this resource.")
		return
	}
	s.recordCloudToken(r, "sql", string(cred.Engine), &cred.Principal, "Succeeded", http.StatusOK)
	cloudcompat.SetResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, cred)
}

func (s *Server) handleCacheToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	var req cacheTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	if strings.TrimSpace(req.Token) == "" && strings.TrimSpace(req.Password) == "" {
		req.Token = auth.BearerToken(r)
	}
	gateway, err := cloudcompat.NewCacheTokenGateway(cloudcompat.CacheTokenGatewayConfig{
		Verifier:           s.tokenVerifier(),
		RequiredPermission: string(rbac.ActionResourcesRead),
	})
	if err != nil {
		s.recordCloudToken(r, "cache", string(req.Engine), nil, "Failed", http.StatusServiceUnavailable)
		cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured.")
		return
	}
	cred, err := gateway.Authenticate(r.Context(), cloudcompat.CacheAuthRequest{
		Engine:     req.Engine,
		Username:   req.Username,
		Password:   req.Password,
		Token:      req.Token,
		Permission: req.Permission,
	})
	if err != nil {
		status, code, message := tokenHTTPError(err)
		s.recordCloudToken(r, "cache", string(req.Engine), nil, "Failed", status)
		cloudcompat.WriteErrorForRequest(w, r, status, code, message)
		return
	}
	if !s.authorizeCloudToken(r.Context(), cred.Principal, rbac.ActionResourcesRead, req.ResourceUID) {
		s.recordCloudToken(r, "cache", string(cred.Engine), &cred.Principal, "Denied", http.StatusForbidden)
		cloudcompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The access token is not authorized for this resource.")
		return
	}
	s.recordCloudToken(r, "cache", string(cred.Engine), &cred.Principal, "Succeeded", http.StatusOK)
	cloudcompat.SetResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, cred)
}

func tokenHTTPError(err error) (int, string, string) {
	switch {
	case errors.Is(err, cloudcompat.ErrTokenScope):
		return http.StatusForbidden, "AuthorizationFailed", "The access token is not authorized for this service."
	case errors.Is(err, cloudcompat.ErrSQLUnsupportedEngine),
		errors.Is(err, cloudcompat.ErrCacheEngineUnsupported):
		return http.StatusBadRequest, "InvalidRequest", "The requested engine is not supported."
	case errors.Is(err, cloudcompat.ErrTokenVerifierMissing):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured."
	case errors.Is(err, cloudcompat.ErrTokenMissing),
		errors.Is(err, cloudcompat.ErrTokenInvalid),
		errors.Is(err, cloudcompat.ErrTokenExpired),
		errors.Is(err, cloudcompat.ErrTokenNotYetValid),
		errors.Is(err, cloudcompat.ErrTokenAudience),
		errors.Is(err, cloudcompat.ErrTokenKind),
		errors.Is(err, cloudcompat.ErrTokenPrincipal):
		return http.StatusUnauthorized, "AuthenticationFailed", "The access token is missing or invalid."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) recordCloudToken(r *http.Request, service, engine string, identity *cloudcompat.TokenIdentity, result string, status int) {
	p := auth.Principal{}
	tenantUID := ""
	details := map[string]any{
		"service": service,
		"status":  status,
	}
	if engine != "" {
		details["engine"] = engine
	}
	if identity != nil {
		p.UID = identity.PrincipalID
		p.TenantUID = identity.TenantID
		tenantUID = identity.TenantID
		details["principalKind"] = identity.Kind
	}
	s.record(r, p, tenantUID, "", service+".token.authenticate", "", service+"_token", result, details)
}

func (s *Server) defaultCloudTokenVerifier() cloudcompat.TokenVerifier {
	return cloudcompat.TokenVerifierFunc(func(ctx context.Context, raw string) (cloudcompat.TokenClaims, error) {
		if s.idp != nil {
			if claims, err := s.verifyManagedJWT(ctx, raw); err == nil {
				return s.claimsFromJWT(ctx, claims)
			}
		}
		if s.deps.Tokens != nil {
			tok, p, ok := s.deps.Tokens.Inspect(ctx, raw)
			if !ok {
				return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenInvalid
			}
			return cloudcompat.TokenClaims{
				Subject:   p.Subject,
				ClientID:  tok.ClientID,
				ObjectID:  p.UID,
				TenantID:  p.TenantUID,
				Kind:      p.Kind,
				Scopes:    append([]string(nil), tok.Scopes...),
				ExpiresAt: tok.ExpiresAt,
				IssuedAt:  tok.CreatedAt,
				TokenID:   tok.UID,
				Disabled:  p.Disabled,
			}, nil
		}
		return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenInvalid
	})
}

func (s *Server) claimsFromJWT(ctx context.Context, claims map[string]any) (cloudcompat.TokenClaims, error) {
	idtyp := jwtString(claims["idtyp"])
	if idtyp != "app" {
		return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenKind
	}
	clientID := firstNonEmpty(jwtString(claims["client_id"]), jwtString(claims["appid"]), jwtString(claims["azp"]))
	subject := jwtString(claims["sub"])
	principalID := firstNonEmpty(jwtString(claims["oid"]), subject)
	tenantID := jwtString(claims["tid"])
	if clientID == "" || principalID == "" || tenantID == "" {
		return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenPrincipal
	}
	if s.deps.Store != nil {
		resourceUID := jwtString(claims["resource_uid"])
		if resourceUID == "" {
			mi, _, err := s.deps.Store.GetManagedIdentityByClientID(ctx, tenantID, clientID)
			if err != nil || mi.ClientID != clientID || mi.PrincipalUID != principalID || mi.TenantUID != tenantID {
				return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenPrincipal
			}
		} else {
			mi, err := s.deps.Store.GetManagedIdentityByResource(ctx, resourceUID)
			if err != nil || mi.ClientID != clientID || mi.PrincipalUID != principalID || mi.TenantUID != tenantID {
				return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenPrincipal
			}
		}
		principal, err := s.deps.Store.GetPrincipal(ctx, principalID)
		if err != nil || principal.Disabled {
			return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenPrincipal
		}
	}
	scopes := jwtStrings(claims["scope"])
	scopes = append(scopes, jwtStrings(claims["scp"])...)
	scopes = append(scopes, jwtStrings(claims["scopes"])...)
	return cloudcompat.TokenClaims{
		Subject:   subject,
		ClientID:  clientID,
		ObjectID:  principalID,
		TenantID:  tenantID,
		Kind:      cloudcompat.TokenKindMSI,
		Audience:  jwtStrings(claims["aud"]),
		Scopes:    scopes,
		Roles:     jwtStrings(claims["roles"]),
		ExpiresAt: jwtClaimTime(claims["exp"]),
		NotBefore: jwtClaimTime(claims["nbf"]),
		IssuedAt:  jwtClaimTime(claims["iat"]),
		TokenID:   jwtString(claims["jti"]),
	}, nil
}

func jwtString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return ""
	}
}

func jwtStrings(value any) []string {
	switch typed := value.(type) {
	case string:
		return strings.Fields(typed)
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			out = append(out, strings.Fields(item)...)
		}
		return out
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				out = append(out, strings.Fields(text)...)
			}
		}
		return out
	default:
		return nil
	}
}
