package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/rbac"
)

type azureTokenGatewayState struct {
	mu       sync.Mutex
	verifier azurecompat.TokenVerifier
}

var azureTokenGatewayStates sync.Map // map[*Server]*azureTokenGatewayState

func (s *Server) azureTokenState() *azureTokenGatewayState {
	if existing, ok := azureTokenGatewayStates.Load(s); ok {
		return existing.(*azureTokenGatewayState)
	}
	state := &azureTokenGatewayState{}
	actual, _ := azureTokenGatewayStates.LoadOrStore(s, state)
	return actual.(*azureTokenGatewayState)
}

// SetAzureTokenVerifier injects the MSI/SPN token verifier used by the SQL
// and cache token gateway handlers. Passing nil restores the default
// MiniCloud Identity-backed verifier.
func (s *Server) SetAzureTokenVerifier(verifier azurecompat.TokenVerifier) {
	state := s.azureTokenState()
	state.mu.Lock()
	state.verifier = verifier
	state.mu.Unlock()
}

func (s *Server) azureTokenVerifier() azurecompat.TokenVerifier {
	state := s.azureTokenState()
	state.mu.Lock()
	verifier := state.verifier
	state.mu.Unlock()
	if verifier != nil {
		return verifier
	}
	return s.defaultAzureTokenVerifier()
}

// AzureSQLTokenHandler returns the SQL token gateway handler. It validates an
// MSI/SPN bearer token through azurecompat and returns a redacted SQL
// credential (never the token/password).
func (s *Server) AzureSQLTokenHandler() http.Handler {
	return http.HandlerFunc(s.handleAzureSQLToken)
}

// AzureCacheTokenHandler returns the cache token gateway handler. It
// validates an MSI/SPN bearer token through azurecompat and returns a
// redacted cache ACL credential (never the token/password).
func (s *Server) AzureCacheTokenHandler() http.Handler {
	return http.HandlerFunc(s.handleAzureCacheToken)
}

type azureSQLTokenRequest struct {
	Engine     azurecompat.SQLEngine `json:"engine"`
	Username   string                `json:"username"`
	Token      string                `json:"token"`
	Password   string                `json:"password"`
	Database   string                `json:"database"`
	Permission string                `json:"permission"`
}

type azureCacheTokenRequest struct {
	Engine     azurecompat.CacheEngine `json:"engine"`
	Username   string                  `json:"username"`
	Token      string                  `json:"token"`
	Password   string                  `json:"password"`
	Permission string                  `json:"permission"`
}

func (s *Server) handleAzureSQLToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	var req azureSQLTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	if strings.TrimSpace(req.Token) == "" && strings.TrimSpace(req.Password) == "" {
		req.Token = auth.BearerToken(r)
	}
	gateway, err := azurecompat.NewSQLTokenGateway(azurecompat.SQLTokenGatewayConfig{
		Verifier:           s.azureTokenVerifier(),
		RequiredPermission: string(rbac.ActionResourcesAction),
	})
	if err != nil {
		s.recordAzureToken(r, "sql", string(req.Engine), nil, "Failed", http.StatusServiceUnavailable)
		azurecompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured.")
		return
	}
	cred, err := gateway.Authenticate(r.Context(), azurecompat.SQLAuthRequest{
		Engine:     req.Engine,
		Username:   req.Username,
		Token:      req.Token,
		Password:   req.Password,
		Database:   req.Database,
		Permission: req.Permission,
	})
	if err != nil {
		status, code, message := azureTokenHTTPError(err)
		s.recordAzureToken(r, "sql", string(req.Engine), nil, "Failed", status)
		azurecompat.WriteErrorForRequest(w, r, status, code, message)
		return
	}
	s.recordAzureToken(r, "sql", string(cred.Engine), &cred.Principal, "Succeeded", http.StatusOK)
	azurecompat.SetAzureResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, cred)
}

func (s *Server) handleAzureCacheToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	var req azureCacheTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	if strings.TrimSpace(req.Token) == "" && strings.TrimSpace(req.Password) == "" {
		req.Token = auth.BearerToken(r)
	}
	gateway, err := azurecompat.NewCacheTokenGateway(azurecompat.CacheTokenGatewayConfig{
		Verifier:           s.azureTokenVerifier(),
		RequiredPermission: string(rbac.ActionResourcesRead),
	})
	if err != nil {
		s.recordAzureToken(r, "cache", string(req.Engine), nil, "Failed", http.StatusServiceUnavailable)
		azurecompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured.")
		return
	}
	cred, err := gateway.Authenticate(r.Context(), azurecompat.CacheAuthRequest{
		Engine:     req.Engine,
		Username:   req.Username,
		Password:   req.Password,
		Token:      req.Token,
		Permission: req.Permission,
	})
	if err != nil {
		status, code, message := azureTokenHTTPError(err)
		s.recordAzureToken(r, "cache", string(req.Engine), nil, "Failed", status)
		azurecompat.WriteErrorForRequest(w, r, status, code, message)
		return
	}
	s.recordAzureToken(r, "cache", string(cred.Engine), &cred.Principal, "Succeeded", http.StatusOK)
	azurecompat.SetAzureResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, cred)
}

func azureTokenHTTPError(err error) (int, string, string) {
	switch {
	case errors.Is(err, azurecompat.ErrTokenScope):
		return http.StatusForbidden, "AuthorizationFailed", "The access token is not authorized for this service."
	case errors.Is(err, azurecompat.ErrSQLUnsupportedEngine),
		errors.Is(err, azurecompat.ErrCacheEngineUnsupported):
		return http.StatusBadRequest, "InvalidRequest", "The requested engine is not supported."
	case errors.Is(err, azurecompat.ErrTokenVerifierMissing):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured."
	case errors.Is(err, azurecompat.ErrTokenMissing),
		errors.Is(err, azurecompat.ErrTokenInvalid),
		errors.Is(err, azurecompat.ErrTokenExpired),
		errors.Is(err, azurecompat.ErrTokenNotYetValid),
		errors.Is(err, azurecompat.ErrTokenAudience),
		errors.Is(err, azurecompat.ErrTokenKind),
		errors.Is(err, azurecompat.ErrTokenPrincipal):
		return http.StatusUnauthorized, "AuthenticationFailed", "The access token is missing or invalid."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) recordAzureToken(r *http.Request, service, engine string, identity *azurecompat.TokenIdentity, result string, status int) {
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
	s.record(r, p, tenantUID, "", "azure."+service+".token.authenticate", "", service+"_token", result, details)
}

func (s *Server) defaultAzureTokenVerifier() azurecompat.TokenVerifier {
	return azurecompat.TokenVerifierFunc(func(ctx context.Context, raw string) (azurecompat.TokenClaims, error) {
		if s.idp != nil {
			if claims, err := s.idp.VerifyAccessToken(raw); err == nil {
				return s.azureClaimsFromJWT(ctx, claims)
			}
		}
		if s.deps.Tokens != nil {
			tok, p, ok := s.deps.Tokens.Inspect(ctx, raw)
			if !ok {
				return azurecompat.TokenClaims{}, azurecompat.ErrTokenInvalid
			}
			return azurecompat.TokenClaims{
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
		return azurecompat.TokenClaims{}, azurecompat.ErrTokenInvalid
	})
}

func (s *Server) azureClaimsFromJWT(ctx context.Context, claims map[string]any) (azurecompat.TokenClaims, error) {
	idtyp := azureJWTString(claims["idtyp"])
	if idtyp != "app" {
		return azurecompat.TokenClaims{}, azurecompat.ErrTokenKind
	}
	clientID := firstNonEmpty(azureJWTString(claims["client_id"]), azureJWTString(claims["appid"]), azureJWTString(claims["azp"]))
	subject := azureJWTString(claims["sub"])
	principalID := firstNonEmpty(azureJWTString(claims["oid"]), subject)
	tenantID := azureJWTString(claims["tid"])
	if clientID == "" || principalID == "" || tenantID == "" {
		return azurecompat.TokenClaims{}, azurecompat.ErrTokenPrincipal
	}
	if s.deps.Store != nil {
		resourceUID := azureJWTString(claims["resource_uid"])
		if resourceUID == "" {
			mi, _, err := s.deps.Store.GetManagedIdentityByClientID(ctx, tenantID, clientID)
			if err != nil || mi.ClientID != clientID || mi.PrincipalUID != principalID || mi.TenantUID != tenantID {
				return azurecompat.TokenClaims{}, azurecompat.ErrTokenPrincipal
			}
		} else {
			mi, err := s.deps.Store.GetManagedIdentityByResource(ctx, resourceUID)
			if err != nil || mi.ClientID != clientID || mi.PrincipalUID != principalID || mi.TenantUID != tenantID {
				return azurecompat.TokenClaims{}, azurecompat.ErrTokenPrincipal
			}
		}
		principal, err := s.deps.Store.GetPrincipal(ctx, principalID)
		if err != nil || principal.Disabled {
			return azurecompat.TokenClaims{}, azurecompat.ErrTokenPrincipal
		}
	}
	scopes := azureJWTStrings(claims["scope"])
	scopes = append(scopes, azureJWTStrings(claims["scp"])...)
	scopes = append(scopes, azureJWTStrings(claims["scopes"])...)
	return azurecompat.TokenClaims{
		Subject:   subject,
		ClientID:  clientID,
		ObjectID:  principalID,
		TenantID:  tenantID,
		Kind:      azurecompat.TokenKindMSI,
		Audience:  azureJWTStrings(claims["aud"]),
		Scopes:    scopes,
		Roles:     azureJWTStrings(claims["roles"]),
		ExpiresAt: jwtClaimTime(claims["exp"]),
		NotBefore: jwtClaimTime(claims["nbf"]),
		IssuedAt:  jwtClaimTime(claims["iat"]),
		TokenID:   azureJWTString(claims["jti"]),
	}, nil
}

func azureJWTString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return ""
	}
}

func azureJWTStrings(value any) []string {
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
