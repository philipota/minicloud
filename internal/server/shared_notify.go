package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

const sharedNotifyMaxTokens = 20

type sharedNotifyStateLock struct {
	mu   sync.Mutex
	refs int
}

// lockSharedNotifyState serializes all read-modify-write token mutations for
// one service/tenant/principal state ref. Callers must always unlock via the
// returned closure; no nested acquisition on the same ref is performed.
func (s *Server) lockSharedNotifyState(ref string) func() {
	s.sharedNotifyLocksMu.Lock()
	if s.sharedNotifyLocks == nil {
		s.sharedNotifyLocks = make(map[string]*sharedNotifyStateLock)
	}
	entry := s.sharedNotifyLocks[ref]
	if entry == nil {
		entry = &sharedNotifyStateLock{}
		s.sharedNotifyLocks[ref] = entry
	}
	entry.refs++
	s.sharedNotifyLocksMu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		s.sharedNotifyLocksMu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(s.sharedNotifyLocks, ref)
		}
		s.sharedNotifyLocksMu.Unlock()
	}
}

func (s *Server) deleteSharedNotifyState(ctx context.Context, tenantUID, principalUID string) error {
	return sharedservices.DeleteNotifyAccountState(ctx, s.deps.Secrets, tenantUID, principalUID)
}

type sharedNotifyTokenRecord struct {
	ID         string    `json:"id"`
	Label      string    `json:"label"`
	ExternalID string    `json:"externalId,omitempty"`
	Token      string    `json:"token,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type sharedNotifyAccountState struct {
	Version            int                       `json:"version"`
	Service            string                    `json:"service"`
	Username           string                    `json:"username"`
	Password           string                    `json:"password,omitempty"`
	WebToken           string                    `json:"webToken,omitempty"`
	WebTokenExternalID string                    `json:"webTokenExternalId,omitempty"`
	Tokens             []sharedNotifyTokenRecord `json:"tokens,omitempty"`
	UpdatedAt          time.Time                 `json:"updatedAt"`
}

func sharedNotifyStateRef(service, tenantUID, principalUID string) string {
	return sharedservices.NotifyAccountStateRef(service, tenantUID, principalUID)
}

func sharedNotifyTokenSummary(record sharedNotifyTokenRecord) map[string]any {
	return map[string]any{
		"id":        record.ID,
		"label":     record.Label,
		"createdAt": record.CreatedAt,
		"updatedAt": record.UpdatedAt,
	}
}

func (s *Server) loadSharedNotifyState(ctx context.Context, service, tenantUID, principalUID string) (sharedNotifyAccountState, error) {
	state := sharedNotifyAccountState{Version: 1, Service: service, Username: principalUID}
	if s.deps.Secrets == nil {
		return state, errors.New("coffre de secrets indisponible")
	}
	plain, err := s.deps.Secrets.Reveal(ctx, tenantUID, sharedNotifyStateRef(service, tenantUID, principalUID))
	if errors.Is(err, store.ErrNotFound) {
		return state, nil
	}
	if err != nil {
		return state, errors.New("état du compte de notification illisible")
	}
	if err := json.Unmarshal(plain, &state); err != nil {
		return sharedNotifyAccountState{}, errors.New("état du compte de notification invalide")
	}
	if state.Username == "" {
		state.Username = principalUID
	}
	if state.Service == "" {
		state.Service = service
	}
	if state.Tokens == nil {
		state.Tokens = []sharedNotifyTokenRecord{}
	}
	return state, nil
}

func (s *Server) saveSharedNotifyState(ctx context.Context, service, tenantUID, principalUID string, state sharedNotifyAccountState) error {
	if s.deps.Secrets == nil {
		return errors.New("coffre de secrets indisponible")
	}
	state.Version = 1
	state.Service = service
	if state.Username == "" {
		state.Username = principalUID
	}
	state.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(state)
	if err != nil {
		return errors.New("sérialisation de l'état de notification impossible")
	}
	ref := sharedNotifyStateRef(service, tenantUID, principalUID)
	scope := service + "/" + tenantUID
	if _, err := s.deps.Secrets.Reveal(ctx, tenantUID, ref); err == nil {
		if _, err := s.deps.Secrets.Rotate(ctx, tenantUID, ref, raw); err != nil {
			return errors.New("enregistrement de l'état de notification impossible")
		}
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return errors.New("lecture de l'état de notification impossible")
	}
	if _, err := s.deps.Secrets.Put(ctx, tenantUID, scope, ref, raw); err != nil {
		if errors.Is(err, store.ErrConflict) {
			if _, rerr := s.deps.Secrets.Rotate(ctx, tenantUID, ref, raw); rerr == nil {
				return nil
			}
		}
		return errors.New("création de l'état de notification impossible")
	}
	return nil
}

func randomSharedNotifyPassword() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("génération du mot de passe impossible")
	}
	return hex.EncodeToString(buf), nil
}

func sharedNotifyUpstreamStatus(err error) int {
	var upstream *sharedservices.UpstreamError
	if errors.As(err, &upstream) {
		return upstream.StatusCode
	}
	return 0
}

type sharedNotifyRequest struct {
	Principal auth.Principal
	Tenant    domain.Tenant
	Service   string
	Account   domain.SharedServiceAccount
	Adapter   sharedservices.Adapter
	Personal  sharedservices.PersonalTokenManager
}

type sharedNotifyPublicURL interface {
	PublicURL() string
}

func (s *Server) sharedNotifyRequestContext(w http.ResponseWriter, r *http.Request) (sharedNotifyRequest, bool) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs peuvent gérer leurs accès de notification", nil)
		return sharedNotifyRequest{}, false
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return sharedNotifyRequest{}, false
	}
	serviceID := strings.TrimSpace(r.PathValue("service"))
	if serviceID != sharedservices.ServiceGotify && serviceID != sharedservices.ServiceNtfy {
		writeErr(w, http.StatusNotFound, "not_found", "service de notification introuvable", nil)
		return sharedNotifyRequest{}, false
	}
	if s.forbid(w, p, rbac.ActionSharedNotifyUse, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return sharedNotifyRequest{}, false
	}
	rt := s.SharedServicesRuntime()
	if rt == nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "service de notifications non configuré", nil)
		return sharedNotifyRequest{}, false
	}
	adapter, ok := rt.Adapter(serviceID)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "service de notifications non configuré", nil)
		return sharedNotifyRequest{}, false
	}
	personal, ok := adapter.(sharedservices.PersonalTokenManager)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "gestion des jetons personnels non prise en charge", nil)
		return sharedNotifyRequest{}, false
	}
	if _, err := s.deps.Store.BackfillSharedServiceAccountsFor(r.Context(), ten.UID, serviceID); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "préparation du compte de notification impossible", nil)
		return sharedNotifyRequest{}, false
	}
	accounts, err := s.deps.Store.ListSharedServiceAccounts(r.Context(), ten.UID, serviceID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte de notification impossible", nil)
		return sharedNotifyRequest{}, false
	}
	var account *domain.SharedServiceAccount
	for i := range accounts {
		if accounts[i].PrincipalUID == p.UID {
			copied := accounts[i]
			account = &copied
			break
		}
	}
	if account == nil {
		writeErr(w, http.StatusNotFound, "not_found", "compte de notification introuvable", nil)
		return sharedNotifyRequest{}, false
	}
	if strings.EqualFold(strings.TrimSpace(account.Status), "deleted") || strings.EqualFold(strings.TrimSpace(account.Status), "disabled") {
		writeErr(w, http.StatusForbidden, "forbidden", "compte de notification inactif", nil)
		return sharedNotifyRequest{}, false
	}
	if err := adapter.Ensure(r.Context(), sharedservices.AccountFromDomain(*account)); err != nil {
		writeSharedNotifyError(w, err)
		return sharedNotifyRequest{}, false
	}
	return sharedNotifyRequest{
		Principal: p, Tenant: ten, Service: serviceID, Account: *account, Adapter: adapter, Personal: personal,
	}, true
}

func writeSharedNotifyError(w http.ResponseWriter, err error) {
	var upstream *sharedservices.UpstreamError
	switch {
	case errors.Is(err, sharedservices.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "ressource de notification introuvable", nil)
	case errors.Is(err, sharedservices.ErrQuotaExceeded):
		writeErr(w, http.StatusTooManyRequests, "quota_exceeded", "quota de notification dépassé", nil)
	case errors.As(err, &upstream):
		writeErr(w, http.StatusBadGateway, "upstream_error", "service de notifications momentanément indisponible", nil)
	default:
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", sanitizePublicError(err), nil)
	}
}

func (s *Server) sharedNotifyEndpoint(ctx context.Context, req sharedNotifyRequest) string {
	base := strings.TrimRight(strings.TrimSpace(s.sharedServiceBaseURL(ctx, req.Tenant.UID, req.Service)), "/")
	if base != "" {
		return base
	}
	if public, ok := req.Adapter.(sharedNotifyPublicURL); ok {
		return strings.TrimRight(strings.TrimSpace(public.PublicURL()), "/")
	}
	return ""
}

func decodeSharedNotifyTokenBody(r *http.Request) (string, error) {
	var body struct {
		Label string `json:"label"`
	}
	if r.Body == nil {
		return "", nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil {
		return "", errors.New("JSON invalide")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return "", errors.New("JSON invalide")
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return "", errors.New("données excédentaires")
	}
	label := strings.TrimSpace(body.Label)
	if label == "" {
		label = "MiniCloud"
	}
	if len(label) > 128 || strings.ContainsAny(label, "\r\n\x00") {
		return "", errors.New("libellé de jeton invalide")
	}
	return label, nil
}

func (s *Server) ensureSharedNotifyPassword(ctx context.Context, req sharedNotifyRequest, state *sharedNotifyAccountState, forceReset bool) error {
	if state.Password != "" && !forceReset {
		return nil
	}
	password, err := randomSharedNotifyPassword()
	if err != nil {
		return err
	}
	if err := req.Personal.ResetLocalPassword(ctx, sharedservices.AccountFromDomain(req.Account), password); err != nil {
		return err
	}
	state.Password = password
	if err := s.saveSharedNotifyState(ctx, req.Service, req.Tenant.UID, req.Principal.UID, *state); err != nil {
		return err
	}
	return nil
}

func (s *Server) handleSharedNotifyMe(w http.ResponseWriter, r *http.Request) {
	req, ok := s.sharedNotifyRequestContext(w, r)
	if !ok {
		return
	}
	unlock := s.lockSharedNotifyState(sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID))
	defer unlock()
	state, err := s.loadSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte de notification impossible", nil)
		return
	}
	items := make([]map[string]any, 0, len(state.Tokens))
	for _, record := range state.Tokens {
		items = append(items, sharedNotifyTokenSummary(record))
	}
	base := s.sharedNotifyEndpoint(r.Context(), req)
	resp := map[string]any{
		"service":      req.Service,
		"serviceId":    req.Service,
		"tenantUid":    req.Tenant.UID,
		"principalUid": req.Principal.UID,
		"username":     req.Principal.UID,
		"status":       req.Account.Status,
		"endpoint":     base,
		"tokenCount":   len(items),
		"tokens":       items,
	}
	if req.Service == sharedservices.ServiceGotify {
		ssoURL := ""
		if base != "" {
			// Gotify v3 rejects /auth/oidc/login without a client name.
			ssoURL = base + "/auth/oidc/login?" + url.Values{"name": {"MiniCloud"}}.Encode()
		}
		resp["ssoSupported"] = true
		resp["ssoUrl"] = ssoURL
	} else {
		topic := sharedservices.NtfyPersonalTopic(req.Tenant.UID, req.Principal.UID)
		resp["ssoSupported"] = true
		ssoURL := "/api/v1/tenants/" + url.PathEscape(req.Tenant.Name) + "/shared-services/ntfy/sso"
		if origin := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/"); origin != "" {
			ssoURL = origin + ssoURL
		}
		resp["ssoUrl"] = ssoURL
		resp["personalTopic"] = topic
		resp["acl"] = []map[string]any{{"topic": topic, "permission": "rw"}}
		resp["endpoint"] = strings.TrimRight(base, "/")
	}
	writeJSON(w, http.StatusOK, resp)
}

const (
	sharedNotifyTicketKind = "ntfy-sso-ticket"
	sharedNotifyTicketTTL  = 60 * time.Second
)

// sharedNotifyTicketPayload is the DB-backed single-use SSO ticket payload. It
// never carries the web token itself, only a reference to the encrypted notify
// state where the token lives, so nothing secret is stored in plaintext.
type sharedNotifyTicketPayload struct {
	TenantUID    string `json:"tenantUid"`
	PrincipalUID string `json:"principalUid"`
	NtfyTokenRef string `json:"ntfyTokenRef"`
}

func (s *Server) handleSharedNotifyNtfySSO(w http.ResponseWriter, r *http.Request) {
	req, ok := s.sharedNotifyRequestContext(w, r)
	if !ok {
		return
	}
	if req.Service != sharedservices.ServiceNtfy {
		writeErr(w, http.StatusNotFound, "not_found", "service de notification introuvable", nil)
		return
	}
	unlock := s.lockSharedNotifyState(sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID))
	defer unlock()
	state, err := s.loadSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte de notification impossible", nil)
		return
	}
	account := sharedservices.AccountFromDomain(req.Account)
	// Revoke any previously issued web token so a legacy `#token=` link stops
	// working as soon as the user signs in again, then mint a fresh one.
	if strings.TrimSpace(state.WebToken) != "" {
		if err := s.ensureSharedNotifyPassword(r.Context(), req, &state, false); err == nil {
			externalID := strings.TrimSpace(state.WebTokenExternalID)
			if externalID == "" {
				externalID = state.WebToken
			}
			_ = req.Personal.RevokePersonalToken(r.Context(), account, externalID, state.Password)
		}
		state.WebToken = ""
		state.WebTokenExternalID = ""
	}
	if err := s.ensureSharedNotifyPassword(r.Context(), req, &state, false); err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	externalID, secret, err := req.Personal.CreatePersonalToken(r.Context(), account, state.Password, "MiniCloud Web SSO")
	if err != nil && sharedNotifyUpstreamStatus(err) == http.StatusUnauthorized {
		if resetErr := s.ensureSharedNotifyPassword(r.Context(), req, &state, true); resetErr != nil {
			writeSharedNotifyError(w, resetErr)
			return
		}
		externalID, secret, err = req.Personal.CreatePersonalToken(r.Context(), account, state.Password, "MiniCloud Web SSO")
	}
	if err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	state.WebToken = secret
	state.WebTokenExternalID = externalID
	if err := s.saveSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID, state); err != nil {
		_ = req.Personal.RevokePersonalToken(r.Context(), account, externalID, state.Password)
		writeErr(w, http.StatusInternalServerError, "internal_error", "enregistrement du jeton web impossible", nil)
		return
	}
	base := strings.TrimRight(s.sharedNotifyEndpoint(r.Context(), req), "/")
	if base == "" {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "endpoint ntfy indisponible", nil)
		return
	}
	ticketID, err := auth.NewRandomToken(32)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "génération du ticket SSO impossible", nil)
		return
	}
	payload, err := json.Marshal(sharedNotifyTicketPayload{
		TenantUID:    req.Tenant.UID,
		PrincipalUID: req.Principal.UID,
		NtfyTokenRef: sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "génération du ticket SSO impossible", nil)
		return
	}
	if err := s.deps.Store.PutAuthFlow(r.Context(), sharedNotifyTicketKind, ticketID, payload, time.Now().UTC().Add(sharedNotifyTicketTTL)); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "enregistrement du ticket SSO impossible", nil)
		return
	}
	topic := sharedservices.NtfyPersonalTopic(req.Tenant.UID, req.Principal.UID)
	fragment := url.Values{
		"user":   {req.Principal.UID},
		"ticket": {ticketID},
		"topic":  {topic},
	}.Encode()
	s.record(r, req.Principal, req.Tenant.UID, "", "shared.notify.ntfy.sso", ticketID, "notify_sso_ticket", "Succeeded", map[string]any{
		"service": req.Service, "ticketId": ticketID,
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	http.Redirect(w, r, base+"/sso#"+fragment, http.StatusFound)
}

// handleSharedNotifyNtfyTicket redeems a single-use SSO ticket. It is the
// credential itself (opaque, short-lived, one-shot), so the endpoint is
// unauthenticated: the ticket is consumed atomically and reveals the hidden
// web token exactly once to the MiniCloud-controlled ntfy bootstrap page.
func (s *Server) handleSharedNotifyNtfyTicketPreflight(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSharedNotifyNtfyTicket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	var body struct {
		Ticket string `json:"ticket"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", "JSON invalide", nil)
		return
	}
	ticketID := strings.TrimSpace(body.Ticket)
	if ticketID == "" || len(ticketID) > 256 {
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", "ticket invalide", nil)
		return
	}
	rec, err := s.deps.Store.ConsumeAuthFlow(r.Context(), sharedNotifyTicketKind, ticketID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "ticket SSO expiré ou déjà utilisé", nil)
		return
	}
	var payload sharedNotifyTicketPayload
	if err := json.Unmarshal(rec.Payload, &payload); err != nil || payload.TenantUID == "" || payload.PrincipalUID == "" || payload.NtfyTokenRef == "" {
		writeErr(w, http.StatusNotFound, "not_found", "ticket SSO invalide", nil)
		return
	}
	if s.deps.Secrets == nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "coffre de secrets indisponible", nil)
		return
	}
	plain, err := s.deps.Secrets.Reveal(r.Context(), payload.TenantUID, payload.NtfyTokenRef)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "jeton web révoqué ou indisponible", nil)
		return
	}
	var state sharedNotifyAccountState
	if err := json.Unmarshal(plain, &state); err != nil || strings.TrimSpace(state.WebToken) == "" {
		writeErr(w, http.StatusNotFound, "not_found", "jeton web révoqué ou indisponible", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":  payload.PrincipalUID,
		"topic": sharedservices.NtfyPersonalTopic(payload.TenantUID, payload.PrincipalUID),
		"token": state.WebToken,
	})
}

func (s *Server) handleSharedApplicationPassword(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimSpace(r.PathValue("service")) {
	case "chat":
		s.handleSharedChatCredential(w, r)
	case "gotify", "ntfy":
		s.handleSharedNotifyApplicationPassword(w, r)
	case "broker":
		s.handleSharedBrokerApplicationPassword(w, r)
	default:
		writeErr(w, http.StatusNotFound, "not_found", "service sans mot de passe applicatif", nil)
	}
}

func (s *Server) handleSharedNotifyApplicationPassword(w http.ResponseWriter, r *http.Request) {
	req, ok := s.sharedNotifyRequestContext(w, r)
	if !ok {
		return
	}
	unlock := s.lockSharedNotifyState(sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID))
	defer unlock()
	state, err := s.loadSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte de notification impossible", nil)
		return
	}
	password, err := randomSharedNotifyPassword()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "génération du mot de passe impossible", nil)
		return
	}
	account := sharedservices.AccountFromDomain(req.Account)
	if err := req.Personal.ResetLocalPassword(r.Context(), account, password); err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	state.Password = password
	if err := s.saveSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID, state); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "enregistrement du mot de passe applicatif impossible", nil)
		return
	}
	s.record(r, req.Principal, req.Tenant.UID, "", "shared.notify.application_password.create", req.Account.UID, "notify_application_password", "Succeeded", map[string]any{
		"service": req.Service, "accountUid": req.Account.UID, "principalUid": req.Principal.UID,
	})
	now := time.Now().UTC()
	out := map[string]any{
		"serviceId": req.Service,
		"instance":  s.sharedNotifyEndpoint(r.Context(), req),
		"username":  req.Principal.UID,
		"password":  password,
		"issuedAt":  now.Format(time.RFC3339),
	}
	if req.Service == sharedservices.ServiceNtfy {
		out["personalTopic"] = sharedservices.NtfyPersonalTopic(req.Tenant.UID, req.Principal.UID)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSharedNotifyTokensList(w http.ResponseWriter, r *http.Request) {
	req, ok := s.sharedNotifyRequestContext(w, r)
	if !ok {
		return
	}
	unlock := s.lockSharedNotifyState(sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID))
	defer unlock()
	state, err := s.loadSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture des jetons impossible", nil)
		return
	}
	items := make([]map[string]any, 0, len(state.Tokens))
	for _, record := range state.Tokens {
		items = append(items, sharedNotifyTokenSummary(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"service": req.Service, "items": items})
}

func (s *Server) handleSharedNotifyTokenCreate(w http.ResponseWriter, r *http.Request) {
	req, ok := s.sharedNotifyRequestContext(w, r)
	if !ok {
		return
	}
	label, err := decodeSharedNotifyTokenBody(r)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", err.Error(), nil)
		return
	}
	unlock := s.lockSharedNotifyState(sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID))
	defer unlock()
	state, err := s.loadSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte de notification impossible", nil)
		return
	}
	if len(state.Tokens) >= sharedNotifyMaxTokens {
		writeErr(w, http.StatusConflict, "token_limit", "limite de jetons personnels atteinte", nil)
		return
	}
	account := sharedservices.AccountFromDomain(req.Account)
	if err := s.ensureSharedNotifyPassword(r.Context(), req, &state, false); err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	externalID, secret, err := req.Personal.CreatePersonalToken(r.Context(), account, state.Password, label)
	if err != nil && sharedNotifyUpstreamStatus(err) == http.StatusUnauthorized {
		if resetErr := s.ensureSharedNotifyPassword(r.Context(), req, &state, true); resetErr != nil {
			writeSharedNotifyError(w, resetErr)
			return
		}
		externalID, secret, err = req.Personal.CreatePersonalToken(r.Context(), account, state.Password, label)
	}
	if err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	id, err := domain.NewUID()
	if err != nil {
		_ = req.Personal.RevokePersonalToken(r.Context(), account, externalID, state.Password)
		writeErr(w, http.StatusInternalServerError, "internal_error", "génération du jeton impossible", nil)
		return
	}
	now := time.Now().UTC()
	record := sharedNotifyTokenRecord{ID: id, Label: label, ExternalID: externalID, Token: secret, CreatedAt: now, UpdatedAt: now}
	state.Tokens = append(state.Tokens, record)
	if err := s.saveSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID, state); err != nil {
		_ = req.Personal.RevokePersonalToken(r.Context(), account, externalID, state.Password)
		writeErr(w, http.StatusInternalServerError, "internal_error", "enregistrement du jeton impossible", nil)
		return
	}
	p := req.Principal
	s.record(r, p, req.Tenant.UID, "", "shared.notify.token.create", record.ID, "notify_token", "Succeeded", map[string]any{
		"service": req.Service, "tokenId": record.ID, "label": record.Label,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": record.ID, "service": req.Service, "label": record.Label,
		"createdAt": record.CreatedAt, "updatedAt": record.UpdatedAt, "token": secret,
	})
}

func findSharedNotifyToken(state *sharedNotifyAccountState, id string) (int, bool) {
	for i := range state.Tokens {
		if state.Tokens[i].ID == id {
			return i, true
		}
	}
	return -1, false
}

func (s *Server) handleSharedNotifyTokenDelete(w http.ResponseWriter, r *http.Request) {
	req, ok := s.sharedNotifyRequestContext(w, r)
	if !ok {
		return
	}
	tokenID := strings.TrimSpace(r.PathValue("id"))
	unlock := s.lockSharedNotifyState(sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID))
	defer unlock()
	state, err := s.loadSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte de notification impossible", nil)
		return
	}
	idx, found := findSharedNotifyToken(&state, tokenID)
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "jeton personnel introuvable", nil)
		return
	}
	record := state.Tokens[idx]
	account := sharedservices.AccountFromDomain(req.Account)
	if err := s.ensureSharedNotifyPassword(r.Context(), req, &state, false); err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	externalID := record.ExternalID
	if externalID == "" {
		externalID = record.Token
	}
	err = req.Personal.RevokePersonalToken(r.Context(), account, externalID, state.Password)
	if sharedNotifyUpstreamStatus(err) == http.StatusUnauthorized {
		if resetErr := s.ensureSharedNotifyPassword(r.Context(), req, &state, true); resetErr == nil {
			err = req.Personal.RevokePersonalToken(r.Context(), account, externalID, state.Password)
		}
	}
	if err != nil && !errors.Is(err, sharedservices.ErrNotFound) {
		writeSharedNotifyError(w, err)
		return
	}
	state.Tokens = append(state.Tokens[:idx], state.Tokens[idx+1:]...)
	if err := s.saveSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID, state); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "enregistrement de l'état de notification impossible", nil)
		return
	}
	p := req.Principal
	s.record(r, p, req.Tenant.UID, "", "shared.notify.token.revoke", record.ID, "notify_token", "Succeeded", map[string]any{
		"service": req.Service, "tokenId": record.ID, "label": record.Label,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSharedNotifyTokenRotate(w http.ResponseWriter, r *http.Request) {
	req, ok := s.sharedNotifyRequestContext(w, r)
	if !ok {
		return
	}
	tokenID := strings.TrimSpace(r.PathValue("id"))
	unlock := s.lockSharedNotifyState(sharedNotifyStateRef(req.Service, req.Tenant.UID, req.Principal.UID))
	defer unlock()
	state, err := s.loadSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte de notification impossible", nil)
		return
	}
	idx, found := findSharedNotifyToken(&state, tokenID)
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "jeton personnel introuvable", nil)
		return
	}
	record := state.Tokens[idx]
	account := sharedservices.AccountFromDomain(req.Account)
	if err := s.ensureSharedNotifyPassword(r.Context(), req, &state, false); err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	externalID := record.ExternalID
	if externalID == "" {
		externalID = record.Token
	}
	newExternalID, secret, err := req.Personal.RotatePersonalToken(r.Context(), account, externalID, state.Password, record.Label)
	if sharedNotifyUpstreamStatus(err) == http.StatusUnauthorized {
		if resetErr := s.ensureSharedNotifyPassword(r.Context(), req, &state, true); resetErr == nil {
			newExternalID, secret, err = req.Personal.RotatePersonalToken(r.Context(), account, externalID, state.Password, record.Label)
		}
	}
	if err != nil {
		writeSharedNotifyError(w, err)
		return
	}
	now := time.Now().UTC()
	state.Tokens[idx].ExternalID = newExternalID
	state.Tokens[idx].Token = secret
	state.Tokens[idx].UpdatedAt = now
	if err := s.saveSharedNotifyState(r.Context(), req.Service, req.Tenant.UID, req.Principal.UID, state); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "enregistrement du jeton impossible", nil)
		return
	}
	p := req.Principal
	s.record(r, p, req.Tenant.UID, "", "shared.notify.token.rotate", record.ID, "notify_token", "Succeeded", map[string]any{
		"service": req.Service, "tokenId": record.ID, "label": record.Label,
	})
	updated := state.Tokens[idx]
	writeJSON(w, http.StatusOK, map[string]any{
		"id": updated.ID, "service": req.Service, "label": updated.Label,
		"createdAt": updated.CreatedAt, "updatedAt": updated.UpdatedAt, "token": secret,
	})
}
