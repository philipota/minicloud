package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/rbac"
)

func (s *Server) createMFAChallenge(w http.ResponseWriter, r *http.Request, tenantUID, principalUID string) (string, error) {
	token, err := auth.NewRandomToken(32)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	flow := mfaFlow{TenantUID: tenantUID, PrincipalUID: principalUID, Expires: now.Add(5 * time.Minute)}
	if s.deps.Store != nil {
		payload, err := json.Marshal(flow)
		if err != nil {
			return "", err
		}
		if err := s.deps.Store.PutAuthFlow(r.Context(), "mfa-challenge", token, payload, flow.Expires); err != nil {
			return "", err
		}
	} else {
		s.mfaMu.Lock()
		if s.mfaFlows == nil {
			s.mfaFlows = map[string]mfaFlow{}
		}
		for key, f := range s.mfaFlows {
			if now.After(f.Expires) {
				delete(s.mfaFlows, key)
			}
		}
		s.mfaFlows[token] = flow
		s.mfaMu.Unlock()
	}
	s.setWebCookie(w, r, "minicloud_mfa_challenge", token, "/", 300, http.SameSiteLaxMode)
	return token, nil
}

func (s *Server) validateMFAChallenge(r *http.Request, token string) (mfaFlow, bool) {
	cookie, err := r.Cookie("minicloud_mfa_challenge")
	if err != nil || cookie.Value == "" || cookie.Value != token {
		return mfaFlow{}, false
	}
	if s.deps.Store != nil {
		rec, err := s.deps.Store.GetAuthFlow(r.Context(), "mfa-challenge", token)
		if err != nil {
			return mfaFlow{}, false
		}
		var flow mfaFlow
		if err := json.Unmarshal(rec.Payload, &flow); err != nil {
			return mfaFlow{}, false
		}
		flow.Attempts = rec.Attempts
		if time.Now().UTC().After(flow.Expires) {
			_ = s.deps.Store.DeleteAuthFlow(r.Context(), "mfa-challenge", token)
			return mfaFlow{}, false
		}
		return flow, true
	}
	s.mfaMu.Lock()
	defer s.mfaMu.Unlock()
	flow, ok := s.mfaFlows[token]
	if !ok || time.Now().UTC().After(flow.Expires) {
		delete(s.mfaFlows, token)
		return mfaFlow{}, false
	}
	return flow, true
}

func (s *Server) recordMFAFailure(token string) (int, bool) {
	if s.deps.Store != nil {
		rec, err := s.deps.Store.IncrementAuthFlowAttempts(context.Background(), "mfa-challenge", token)
		if err != nil {
			return 0, true
		}
		if rec.Attempts >= 5 {
			_ = s.deps.Store.DeleteAuthFlow(context.Background(), "mfa-challenge", token)
			return rec.Attempts, true
		}
		return rec.Attempts, false
	}
	s.mfaMu.Lock()
	defer s.mfaMu.Unlock()
	flow, ok := s.mfaFlows[token]
	if !ok {
		return 0, true
	}
	flow.Attempts++
	s.mfaFlows[token] = flow
	if flow.Attempts >= 5 {
		delete(s.mfaFlows, token)
		return flow.Attempts, true
	}
	return flow.Attempts, false
}

func (s *Server) clearMFAChallenge(w http.ResponseWriter, r *http.Request, token string) {
	if s.deps.Store != nil {
		_ = s.deps.Store.DeleteAuthFlow(r.Context(), "mfa-challenge", token)
	} else {
		s.mfaMu.Lock()
		delete(s.mfaFlows, token)
		s.mfaMu.Unlock()
	}
	s.setWebCookie(w, r, "minicloud_mfa_challenge", "", "/", -1, http.SameSiteLaxMode)
}

func (s *Server) currentLocalUser(w http.ResponseWriter, r *http.Request) (domain.Principal, bool) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 422, "validation_error", "compte utilisateur local requis", nil)
		return domain.Principal{}, false
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), p.UID)
	if err != nil || user.Disabled || user.Kind != "user" || user.SecretHash == "" {
		writeErr(w, 403, "forbidden", "compte local actif requis", nil)
		return domain.Principal{}, false
	}
	if s.deps.MFA == nil {
		writeErr(w, 503, "unavailable", "MFA indisponible", nil)
		return domain.Principal{}, false
	}
	return user, true
}

func writeMFAError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, mfa.ErrInvalidCode):
		writeErr(w, 422, "invalid_code", "code MFA invalide", nil)
	case errors.Is(err, mfa.ErrAlreadyEnabled):
		writeErr(w, 409, "mfa_already_enabled", "MFA déjà activée", nil)
	case errors.Is(err, mfa.ErrNotEnabled):
		writeErr(w, 404, "mfa_not_enabled", "MFA non activée", nil)
	case errors.Is(err, mfa.ErrRateLimited):
		writeErr(w, 429, "too_many_attempts", "trop de tentatives MFA, réessayez plus tard", nil)
	case errors.Is(err, mfa.ErrSetupExpired):
		writeErr(w, 410, "mfa_setup_expired", "configuration MFA expirée, recommencez", nil)
	default:
		writeErr(w, 500, "internal_error", "erreur interne MFA", nil)
	}
}

func (s *Server) handleMFAStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentLocalUser(w, r)
	if !ok {
		return
	}
	status, err := s.deps.MFA.Status(r.Context(), user.TenantUID, user.UID)
	if err != nil {
		writeMFAError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"principalUid": user.UID, "enabled": status.Confirmed,
		"pending":                status.TotpRef != "" && !status.Confirmed,
		"recoveryCodesRemaining": status.RecoveryCodesRemaining,
		"createdAt":              status.CreatedAt, "updatedAt": status.UpdatedAt,
	})
}

func (s *Server) handleMFASetup(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentLocalUser(w, r)
	if !ok {
		return
	}
	secret, uri, err := s.deps.MFA.SetupTOTP(r.Context(), user.TenantUID, user.UID, firstNonEmpty(user.Email, user.Subject, user.Name))
	if err != nil {
		writeMFAError(w, err)
		return
	}
	s.record(r, s.currentPrincipal(r), user.TenantUID, "", "mfa.setup", user.UID, "user", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{"secret": secret, "otpauthUri": uri})
}

func (s *Server) currentPrincipal(r *http.Request) auth.Principal {
	p, _ := s.principal(r)
	return p
}

func (s *Server) handleMFAConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentLocalUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	codes, err := s.deps.MFA.ConfirmTOTP(r.Context(), user.TenantUID, user.UID, strings.TrimSpace(body.Code), time.Now().UTC())
	if err != nil {
		writeMFAError(w, err)
		return
	}
	s.record(r, s.currentPrincipal(r), user.TenantUID, "", "mfa.confirm", user.UID, "user", "Succeeded", map[string]any{"recoveryCodes": len(codes)})
	writeJSON(w, 200, map[string]any{"enabled": true, "recoveryCodes": codes})
}

func (s *Server) verifyMFAOrPassword(r *http.Request, user domain.Principal, password, code string) bool {
	if strings.TrimSpace(password) != "" {
		return user.SecretHash != "" && auth.VerifySecret(user.SecretHash, password)
	}
	if strings.TrimSpace(code) == "" {
		return false
	}
	ok, err := s.deps.MFA.Verify(r.Context(), user.TenantUID, user.UID, strings.TrimSpace(code), time.Now().UTC())
	return err == nil && ok
}

func (s *Server) handleMFADisable(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentLocalUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	if !s.verifyMFAOrPassword(r, user, body.Password, body.Code) {
		writeErr(w, 403, "invalid_credentials", "mot de passe ou code MFA requis", nil)
		return
	}
	if err := s.deps.MFA.Disable(r.Context(), user.TenantUID, user.UID); err != nil {
		writeMFAError(w, err)
		return
	}
	s.record(r, s.currentPrincipal(r), user.TenantUID, "", "mfa.disable", user.UID, "user", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{"enabled": false})
}

func (s *Server) handleMFARegenerateRecovery(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentLocalUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	codes, err := s.deps.MFA.RegenerateRecoveryCodes(r.Context(), user.TenantUID, user.UID, strings.TrimSpace(body.Code), time.Now().UTC())
	if err != nil {
		writeMFAError(w, err)
		return
	}
	s.record(r, s.currentPrincipal(r), user.TenantUID, "", "mfa.recovery_codes.regenerate", user.UID, "user", "Succeeded", map[string]any{"recoveryCodes": len(codes)})
	writeJSON(w, 200, map[string]any{"recoveryCodes": codes})
}

func (s *Server) handleUserMFAReset(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || user.TenantUID != ten.UID || user.Kind != "user" {
		writeErr(w, 404, "not_found", "utilisateur introuvable", nil)
		return
	}
	if s.deps.MFA == nil {
		writeErr(w, 503, "unavailable", "MFA indisponible", nil)
		return
	}
	if err := s.deps.MFA.Disable(r.Context(), ten.UID, user.UID); err != nil {
		writeMFAError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "directory.users.mfa.reset", user.UID, "user", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{"uid": user.UID, "enabled": false})
}
