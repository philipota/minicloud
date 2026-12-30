package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type passkeyFlow struct {
	PrincipalUID string               `json:"principalUid,omitempty"`
	Name         string               `json:"name,omitempty"`
	ReturnTo     string               `json:"returnTo,omitempty"`
	Session      webauthn.SessionData `json:"session"`
	Expires      time.Time            `json:"expires"`
}

func safePasskeyReturnTo(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "/"
	}
	if raw != "/" && !strings.HasPrefix(raw, "/identity/") {
		return "/"
	}
	if strings.HasPrefix(raw, "//") || strings.Contains(raw, "\\") || strings.ContainsAny(raw, "\r\n") {
		return "/"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return raw
}

func (s *Server) putPasskeyFlow(r *http.Request, kind, token string, flow passkeyFlow) error {
	payload, err := json.Marshal(flow)
	if err != nil {
		return err
	}
	if s.deps.Store != nil {
		return s.deps.Store.PutAuthFlow(r.Context(), kind, token, payload, flow.Expires)
	}
	s.passkeyMu.Lock()
	defer s.passkeyMu.Unlock()
	if s.passkeyFlows == nil {
		s.passkeyFlows = map[string]passkeyFlow{}
	}
	s.passkeyFlows[kind+":"+token] = flow
	return nil
}

func (s *Server) consumePasskeyFlow(r *http.Request, kind, token string) (passkeyFlow, error) {
	if s.deps.Store != nil {
		rec, err := s.deps.Store.ConsumeAuthFlow(r.Context(), kind, token)
		if err != nil {
			return passkeyFlow{}, err
		}
		var flow passkeyFlow
		if err := json.Unmarshal(rec.Payload, &flow); err != nil {
			return passkeyFlow{}, err
		}
		return flow, nil
	}
	s.passkeyMu.Lock()
	defer s.passkeyMu.Unlock()
	key := kind + ":" + token
	flow, ok := s.passkeyFlows[key]
	if ok {
		delete(s.passkeyFlows, key)
	}
	if !ok || time.Now().UTC().After(flow.Expires) {
		return passkeyFlow{}, store.ErrNotFound
	}
	return flow, nil
}

func (s *Server) handlePasswordChange(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 422, "validation_error", "compte utilisateur requis", nil)
		return
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), p.UID)
	if err != nil || user.Disabled || user.Kind != "user" {
		writeErr(w, 403, "forbidden", "compte utilisateur actif requis", nil)
		return
	}
	if user.SecretHash == "" {
		writeErr(w, 422, "validation_error", "compte fédéré sans mot de passe local", nil)
		return
	}
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", "JSON invalide", nil)
		return
	}
	if len(body.NewPassword) < 8 {
		writeErr(w, 422, "validation_error", "mot de passe de 8 caractères minimum requis", nil)
		return
	}
	if !auth.VerifySecret(user.SecretHash, body.CurrentPassword) {
		writeErr(w, 403, "invalid_credentials", "mot de passe actuel invalide", nil)
		return
	}
	hash, err := auth.HashSecret(body.NewPassword)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.UpdatePrincipalSecretHash(r.Context(), user.UID, hash); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if _, err := s.deps.Store.RotateSecurityStamp(r.Context(), user.UID); err != nil {
		writeErr(w, 500, "internal_error", "rotation de la session impossible", nil)
		return
	}
	s.record(r, p, user.TenantUID, "", "account.password.change", user.UID, "user", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{"updated": true, "reloginRequired": true})
}

func normalizePasskeyHost(hostname string) string {
	switch strings.Trim(strings.ToLower(hostname), "[]") {
	case "127.0.0.1", "::1":
		return "localhost"
	default:
		return hostname
	}
}

func (s *Server) passkeyRelyingParty(r *http.Request) (string, string) {
	raw := strings.TrimSpace(s.cfg.PublicURL)
	if raw != "" {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			scheme := u.Scheme
			if scheme == "" {
				scheme = "https"
			}
			hostname := normalizePasskeyHost(u.Hostname())
			host := hostname
			if u.Port() != "" {
				host = hostname + ":" + u.Port()
			}
			return hostname, scheme + "://" + host
		}
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	hostname := host
	port := ""
	if splitHost, splitPort, err := net.SplitHostPort(host); err == nil {
		hostname, port = splitHost, splitPort
	} else if idx := strings.LastIndex(hostname, ":"); idx > 0 {
		hostname = hostname[:idx]
	}
	hostname = normalizePasskeyHost(hostname)
	if port != "" {
		host = hostname + ":" + port
	} else {
		host = hostname
	}
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	return hostname, scheme + "://" + host
}

func (s *Server) webAuthn(r *http.Request) (*webauthn.WebAuthn, error) {
	rpID, origin := s.passkeyRelyingParty(r)
	return webauthn.New(&webauthn.Config{
		RPID:                  rpID,
		RPDisplayName:         "MiniCloud",
		RPOrigins:             []string{origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: boolPtr(true),
			UserVerification:   protocol.VerificationRequired,
		},
	})
}

func boolPtr(v bool) *bool { return &v }

type passkeyUser struct {
	principal domain.Principal
	creds     []webauthn.Credential
}

func (u *passkeyUser) WebAuthnID() []byte { return []byte(u.principal.UID) }
func (u *passkeyUser) WebAuthnName() string {
	for _, value := range []string{u.principal.Email, u.principal.Subject, u.principal.Name, u.principal.UID} {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return u.principal.UID
}
func (u *passkeyUser) WebAuthnDisplayName() string {
	for _, value := range []string{u.principal.Name, u.principal.Email, u.principal.Subject, u.principal.UID} {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return u.principal.UID
}
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (s *Server) loadPasskeyUser(r *http.Request, principal domain.Principal) (*passkeyUser, []domain.PasskeyCredential, error) {
	records, err := s.deps.Store.ListPasskeysByPrincipal(r.Context(), principal.UID)
	if err != nil {
		return nil, nil, err
	}
	user := &passkeyUser{principal: principal}
	for _, rec := range records {
		var cred webauthn.Credential
		if err := json.Unmarshal([]byte(rec.CredentialJSON), &cred); err != nil {
			continue
		}
		user.creds = append(user.creds, cred)
	}
	return user, records, nil
}

func passkeyView(rec domain.PasskeyCredential) map[string]any {
	return map[string]any{
		"id": rec.CredentialID, "name": rec.Name, "createdAt": rec.CreatedAt, "updatedAt": rec.UpdatedAt,
	}
}

func (s *Server) currentAccountUser(w http.ResponseWriter, r *http.Request) (domain.Principal, bool) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 422, "validation_error", "compte utilisateur requis", nil)
		return domain.Principal{}, false
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), p.UID)
	if err != nil || user.Disabled || user.Kind != "user" {
		writeErr(w, 403, "forbidden", "compte utilisateur actif requis", nil)
		return domain.Principal{}, false
	}
	return user, true
}

func (s *Server) handlePasskeyList(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentAccountUser(w, r)
	if !ok {
		return
	}
	records, err := s.deps.Store.ListPasskeysByPrincipal(r.Context(), user.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		items = append(items, passkeyView(rec))
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) handlePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentAccountUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	_ = decodeJSON(r, &body)
	name := strings.TrimSpace(body.Name)
	if len(name) > 120 {
		writeErr(w, 422, "validation_error", "nom de passkey trop long", nil)
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeErr(w, 500, "internal_error", "WebAuthn indisponible: "+err.Error(), nil)
		return
	}
	waUser, _, err := s.loadPasskeyUser(r, user)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	opts := []webauthn.RegistrationOption{
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(webauthn.Credentials(waUser.creds).CredentialDescriptors()),
		webauthn.WithExtensions(webauthn.WithExtensionCredProps()),
	}
	creation, session, err := wa.BeginRegistration(waUser, opts...)
	if err != nil {
		writeErr(w, 500, "internal_error", "création WebAuthn impossible: "+err.Error(), nil)
		return
	}
	token, err := auth.NewRandomToken(32)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	flow := passkeyFlow{PrincipalUID: user.UID, Name: name, Session: *session, Expires: time.Now().UTC().Add(5 * time.Minute)}
	if err := s.putPasskeyFlow(r, "passkey-register", token, flow); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"flowToken": token, "publicKey": creation.Response})
}

func (s *Server) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentAccountUser(w, r)
	if !ok {
		return
	}
	var body struct {
		FlowToken  string          `json:"flowToken"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.FlowToken) == "" || len(body.Credential) == 0 {
		writeErr(w, 422, "validation_error", "flowToken et credential requis", nil)
		return
	}
	flow, err := s.consumePasskeyFlow(r, "passkey-register", body.FlowToken)
	if err != nil || flow.PrincipalUID != user.UID || time.Now().UTC().After(flow.Expires) {
		writeErr(w, 400, "invalid_flow", "défi WebAuthn invalide ou expiré", nil)
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(body.Credential)
	if err != nil {
		writeErr(w, 422, "validation_error", "réponse WebAuthn invalide", nil)
		return
	}
	waUser, _, err := s.loadPasskeyUser(r, user)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	cred, err := wa.CreateCredential(waUser, flow.Session, parsed)
	if err != nil {
		writeErr(w, 422, "validation_error", "vérification WebAuthn échouée: "+err.Error(), nil)
		return
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = strings.TrimSpace(flow.Name)
	}
	if name == "" {
		name = "Passkey"
	}
	if len(name) > 120 {
		name = name[:120]
	}
	rec, err := s.deps.Store.CreatePasskey(r.Context(), domain.PasskeyCredential{
		CredentialID: base64.RawURLEncoding.EncodeToString(cred.ID), PrincipalUID: user.UID,
		Name: name, CredentialJSON: string(raw),
	})
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "passkey déjà enregistrée", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, s.currentPrincipal(r), user.TenantUID, "", "account.passkey.register", rec.CredentialID, "user", "Succeeded", map[string]any{"name": rec.Name})
	writeJSON(w, 201, passkeyView(rec))
}

func (s *Server) handlePasskeyDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentAccountUser(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, 422, "validation_error", "identifiant de passkey requis", nil)
		return
	}
	if err := s.deps.Store.DeletePasskey(r.Context(), user.UID, id); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "passkey introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, s.currentPrincipal(r), user.TenantUID, "", "account.passkey.delete", id, "user", "Succeeded", nil)
	writeJSON(w, 204, nil)
}

func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ReturnTo string `json:"returnTo"`
	}
	if r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<10))
		if err != nil {
			writeErr(w, 400, "invalid_request", "corps de requête invalide", nil)
			return
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				writeErr(w, 400, "invalid_json", "JSON invalide", nil)
				return
			}
		}
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeErr(w, 500, "internal_error", "WebAuthn indisponible: "+err.Error(), nil)
		return
	}
	assertion, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		writeErr(w, 500, "internal_error", "défi WebAuthn impossible: "+err.Error(), nil)
		return
	}
	token, err := auth.NewRandomToken(32)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	flow := passkeyFlow{ReturnTo: safePasskeyReturnTo(body.ReturnTo), Session: *session, Expires: time.Now().UTC().Add(5 * time.Minute)}
	if err := s.putPasskeyFlow(r, "passkey-login", token, flow); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"flowToken": token, "publicKey": assertion.Response})
}

func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FlowToken  string          `json:"flowToken"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.FlowToken) == "" || len(body.Credential) == 0 {
		writeErr(w, 422, "validation_error", "flowToken et credential requis", nil)
		return
	}
	flow, err := s.consumePasskeyFlow(r, "passkey-login", body.FlowToken)
	if err != nil || time.Now().UTC().After(flow.Expires) {
		writeErr(w, 401, "invalid_flow", "défi WebAuthn invalide ou expiré", nil)
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeErr(w, 500, "internal_error", "WebAuthn indisponible: "+err.Error(), nil)
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(body.Credential)
	if err != nil {
		writeErr(w, 422, "validation_error", "réponse WebAuthn invalide", nil)
		return
	}
	ctx := r.Context()
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		credID := base64.RawURLEncoding.EncodeToString(rawID)
		rec, err := s.deps.Store.GetPasskeyByCredentialID(ctx, credID)
		if err != nil {
			return nil, errors.New("passkey inconnue")
		}
		principal, err := s.deps.Store.GetPrincipal(ctx, rec.PrincipalUID)
		if err != nil || principal.Disabled || principal.Kind != "user" {
			return nil, errors.New("compte indisponible")
		}
		if len(userHandle) > 0 && string(userHandle) != principal.UID {
			return nil, errors.New("identité passkey incohérente")
		}
		waUser, _, err := s.loadPasskeyUser(r, principal)
		if err != nil {
			return nil, err
		}
		return waUser, nil
	}
	validatedUser, cred, err := wa.ValidatePasskeyLogin(handler, flow.Session, parsed)
	if err != nil {
		writeErr(w, 401, "invalid_credentials", "authentification par passkey refusée", nil)
		return
	}
	waUser, ok := validatedUser.(*passkeyUser)
	if !ok {
		writeErr(w, 401, "invalid_credentials", "authentification par passkey refusée", nil)
		return
	}
	principal, err := s.deps.Store.GetPrincipal(ctx, waUser.principal.UID)
	if err != nil || principal.Disabled || principal.Kind != "user" {
		writeErr(w, 403, "forbidden", "compte indisponible", nil)
		return
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	credID := base64.RawURLEncoding.EncodeToString(cred.ID)
	if err := s.deps.Store.UpdatePasskeyCredential(ctx, credID, string(raw)); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	authPrincipal := auth.Principal{
		UID: principal.UID, TenantUID: principal.TenantUID, Kind: principal.Kind, Subject: principal.Subject,
		Email: principal.Email, Name: principal.Name, Groups: principal.Groups, SecurityStamp: principal.SecurityStamp,
	}
	rawSession, _, err := s.webSessions.Create(authPrincipal)
	if err != nil {
		writeErr(w, 500, "internal_error", "session impossible", nil)
		return
	}
	s.setWebCookie(w, r, "minicloud_identity_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteLaxMode)
	s.setWebCookie(w, r, "minicloud_session", rawSession, "/", int((12 * time.Hour).Seconds()), http.SameSiteStrictMode)
	s.record(r, authPrincipal, principal.TenantUID, "", "auth.login", principal.UID, "user", "Succeeded", map[string]any{"provider": "passkey", "credentialId": credID})
	writeJSON(w, 200, map[string]any{"ok": true, "redirect": safePasskeyReturnTo(flow.ReturnTo)})
}

func (s *Server) handleMeSecurity(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	out := map[string]any{"kind": p.Kind, "hasPassword": false, "mfaEnabled": false, "passkeys": 0}
	if p.Kind == "user" {
		if user, err := s.deps.Store.GetPrincipal(r.Context(), p.UID); err == nil {
			out["hasPassword"] = user.SecretHash != ""
		}
		if s.deps.MFA != nil {
			if status, err := s.deps.MFA.Status(r.Context(), p.TenantUID, p.UID); err == nil {
				out["mfaEnabled"] = status.Confirmed
				out["mfaPending"] = status.TotpRef != "" && !status.Confirmed
				out["recoveryCodesRemaining"] = status.RecoveryCodesRemaining
			}
		}
		if records, err := s.deps.Store.ListPasskeysByPrincipal(r.Context(), p.UID); err == nil {
			out["passkeys"] = len(records)
		}
	}
	writeJSON(w, 200, out)
}
