package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
)

func sharedInternalDomain() string {
	if d := strings.TrimSpace(os.Getenv("MINICLOUD_INTERNAL_DOMAIN")); d != "" {
		return d
	}
	return "home.lab"
}

func meetJoinBaseURL(tenantUID string) string {
	return "https://meet." + strings.ToLower(strings.TrimSpace(tenantUID)) + "." + sharedInternalDomain()
}

func meetJoinURL(tenantUID, room string) string {
	return meetJoinBaseURL(tenantUID) + "/" + room
}

// SharedMeetConfig injects the Meet adapter and optional join-link base URL
// into one Server. JoinBaseURL may contain {tenant} and {domain} placeholders.
// When JoinBaseURL is empty the adapter's own configured PublicURL is used.
type SharedMeetConfig struct {
	Adapter     *sharedservices.MeetAdapter
	JoinBaseURL string
}

type sharedMeetMetadata struct {
	Title           string    `json:"title"`
	Lobby           bool      `json:"lobby"`
	ExpiresAt       time.Time `json:"expiresAt"`
	HasPassword     bool      `json:"hasPassword"`
	PasswordHash    string    `json:"passwordHash,omitempty"`
	MaxParticipants int       `json:"maxParticipants,omitempty"`
}

type meetServerState struct {
	mu               sync.Mutex
	adapter          *sharedservices.MeetAdapter
	joinBaseURL      string
	cachedJoinBy     map[string]string
	revokedBy        map[string]bool
	overrides        map[string]sharedMeetMetadata
	routesRegistered bool
}

var meetServerStates sync.Map // map[*Server]*meetServerState

func (s *Server) sharedMeetState() *meetServerState {
	if existing, ok := meetServerStates.Load(s); ok {
		return existing.(*meetServerState)
	}
	state := &meetServerState{cachedJoinBy: map[string]string{}, revokedBy: map[string]bool{}, overrides: map[string]sharedMeetMetadata{}}
	actual, _ := meetServerStates.LoadOrStore(s, state)
	return actual.(*meetServerState)
}

// RegisterSharedMeetRoutes mounts the Meet detail and revocation API on the
// server mux. It is idempotent and also invoked lazily by the Meet handlers.
func (s *Server) RegisterSharedMeetRoutes() {
	s.registerSharedMeetRoutes()
}

func (s *Server) registerSharedMeetRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.sharedMeetState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}", s.auth(s.handleSharedMeetDetail))
	s.mux.HandleFunc("PATCH /api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}", s.auth(s.handleSharedMeetPatch))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}", s.auth(s.handleSharedMeetRevoke))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}/revoke", s.auth(s.handleSharedMeetRevoke))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}/lobby", s.auth(s.handleSharedMeetLobbyList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}/lobby/{requestId}/approve", s.auth(s.handleSharedMeetLobbyApprove))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}/lobby/{requestId}/deny", s.auth(s.handleSharedMeetLobbyDeny))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/meet/meetings/cleanup", s.auth(s.handleSharedMeetCleanup))
	state.routesRegistered = true
}

// ConfigureSharedMeet injects the Meet adapter configuration for this server.
// Passing a nil adapter clears the injection and falls back to environment
// configuration or the controlled legacy behaviour.
func (s *Server) ConfigureSharedMeet(cfg SharedMeetConfig) {
	state := s.sharedMeetState()
	state.mu.Lock()
	state.adapter = cfg.Adapter
	state.joinBaseURL = strings.TrimSpace(cfg.JoinBaseURL)
	state.mu.Unlock()
}

// SetSharedMeetAdapter is a convenience wrapper around ConfigureSharedMeet.
func (s *Server) SetSharedMeetAdapter(adapter *sharedservices.MeetAdapter) {
	s.ConfigureSharedMeet(SharedMeetConfig{Adapter: adapter})
}

func expandMeetBaseURL(template, tenantUID string) string {
	if strings.TrimSpace(template) == "" {
		return ""
	}
	value := strings.ReplaceAll(template, "{tenant}", strings.ToLower(strings.TrimSpace(tenantUID)))
	value = strings.ReplaceAll(value, "{domain}", sharedInternalDomain())
	return strings.TrimRight(value, "/")
}

func envInt(name string) (int, bool, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, false, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, true, errors.New("valeur numérique invalide pour " + name)
	}
	return value, true, nil
}

// meetMaxParticipantsLimit returns the enforceable participant cap of the
// active Meet adapter. Without a configured adapter it falls back to the
// documented default deployment cap (100).
func (s *Server) meetMaxParticipantsLimit() int {
	adapter, _, configured, err := s.resolveMeetAdapter()
	if err == nil && configured && adapter != nil {
		if limit := adapter.MaxParticipantsLimit(); limit >= 2 {
			return limit
		}
	}
	return sharedservices.MaxHomelabParticipants
}

func sharedConfigInt(cfg map[string]any, key string) (int, bool) {
	raw, ok := cfg[key]
	if !ok || raw == nil {
		return 0, false
	}
	switch value := raw.(type) {
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) || value != math.Trunc(value) {
			return 0, false
		}
		return int(value), true
	case int:
		return value, true
	case int64:
		return int(value), true
	default:
		return 0, false
	}
}

// validateMeetConfigParticipants enforces the persisted Meet participant
// quota against the currently configured adapter limit.
func (s *Server) validateMeetConfigParticipants(cfg map[string]any) error {
	if cfg == nil {
		return nil
	}
	raw, present := cfg["maxParticipants"]
	if !present || raw == nil {
		return nil
	}
	value, ok := sharedConfigInt(cfg, "maxParticipants")
	if !ok {
		return errors.New("maxParticipants doit être un entier positif")
	}
	if value <= 0 {
		return nil
	}
	limit := s.meetMaxParticipantsLimit()
	if value > limit {
		return fmt.Errorf("maxParticipants (%d) dépasse la limite maximale de l'adaptateur Meet (%d)", value, limit)
	}
	return nil
}

// meetTenantConfig returns the persisted shared-services settings applicable
// to Meet: the maximum participants quota and the default lobby policy. The
// second return value is nil when no explicit lobby setting is persisted.
func (s *Server) meetTenantConfig(ctx context.Context, tenantUID string) (int, *bool) {
	cfg := s.sharedServiceConfigFor(ctx, tenantUID, sharedservices.ServiceMeet)
	if cfg == nil {
		return 0, nil
	}
	maxParticipants := 0
	if value, ok := sharedConfigInt(cfg, "maxParticipants"); ok && value > 0 {
		maxParticipants = value
	}
	var lobby *bool
	if value, ok := cfg["lobby"].(bool); ok {
		copied := value
		lobby = &copied
	}
	return maxParticipants, lobby
}

// resolveMeetAdapter returns the injected adapter, or an adapter built from
// MINICLOUD_MEET_* environment variables when configured. When neither is
// present it reports configured=false so the handler keeps its controlled
// legacy fallback for existing callers.
func (s *Server) resolveMeetAdapter() (*sharedservices.MeetAdapter, string, bool, error) {
	state := s.sharedMeetState()
	state.mu.Lock()
	injected := state.adapter
	joinBase := state.joinBaseURL
	state.mu.Unlock()
	if injected != nil {
		return injected, joinBase, true, nil
	}
	backendURL := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_BACKEND_URL"))
	jwtSecret := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_JWT_SECRET"))
	domainName := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_DOMAIN"))
	publicURL := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_PUBLIC_URL"))
	joinTemplate := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_JOIN_BASE_URL"))
	if backendURL == "" && jwtSecret == "" && domainName == "" && publicURL == "" && joinTemplate == "" {
		return nil, "", false, nil
	}
	if backendURL == "" || jwtSecret == "" {
		return nil, "", true, errors.New("configuration Meet incomplète (MINICLOUD_MEET_BACKEND_URL et MINICLOUD_MEET_JWT_SECRET requis)")
	}
	if domainName == "" {
		domainName = "meet." + sharedInternalDomain()
	}
	cfg := sharedservices.MeetConfig{
		HTTP: sharedservices.HTTPOptions{
			BaseURL:     backendURL,
			BearerToken: strings.TrimSpace(os.Getenv("MINICLOUD_MEET_BEARER_TOKEN")),
			CAPEM:       []byte(strings.TrimSpace(os.Getenv("MINICLOUD_MEET_CA_PEM"))),
			CAFile:      strings.TrimSpace(os.Getenv("MINICLOUD_MEET_CA_FILE")),
		},
		Audience:  strings.TrimSpace(os.Getenv("MINICLOUD_MEET_AUDIENCE")),
		Issuer:    strings.TrimSpace(os.Getenv("MINICLOUD_MEET_ISSUER")),
		Domain:    domainName,
		JWTSecret: jwtSecret,
		PublicURL: publicURL,
	}
	limit, hasLimit, err := envInt("MINICLOUD_MEET_MAX_PARTICIPANTS")
	if err != nil {
		return nil, "", true, err
	}
	configuredDefault, hasDefault, err := envInt("MINICLOUD_MEET_DEFAULT_MAX_PARTICIPANTS")
	if err != nil {
		return nil, "", true, err
	}
	if hasLimit {
		cfg.MaxParticipantsLimit = limit
	}
	if hasDefault {
		cfg.DefaultMaxParticipants = configuredDefault
	} else if hasLimit && limit > 0 && limit < sharedservices.DefaultMaxParticipants {
		cfg.DefaultMaxParticipants = limit
	}
	adapter, err := sharedservices.NewMeetAdapter(cfg)
	if err != nil {
		return nil, "", true, err
	}
	if publicURL == "" && joinTemplate == "" {
		// Keep tenant-scoped public links when the backend URL comes from env.
		joinTemplate = "https://meet.{tenant}.{domain}"
	}
	return adapter, joinTemplate, true, nil
}

func meetAccessErrorStatus(err error) (int, string, string) {
	var upstream *sharedservices.UpstreamError
	switch {
	case errors.Is(err, sharedservices.ErrQuotaExceeded):
		return http.StatusTooManyRequests, "quota_exceeded", "quota de réunion dépassé"
	case errors.As(err, &upstream):
		return http.StatusBadGateway, "upstream_error", "service Meet momentanément indisponible"
	default:
		return http.StatusUnprocessableEntity, "validation_error", sanitizePublicError(err)
	}
}

type sharedMeetCreateResponse struct {
	domain.SharedMeeting
	Moderator       bool   `json:"moderator,omitempty"`
	ModeratorJWT    string `json:"moderatorJwt,omitempty"`
	ModeratorURL    string `json:"moderatorUrl,omitempty"`
	MaxParticipants int    `json:"maxParticipants,omitempty"`
}

func sharedMeetingMetadataRef(uid string) string {
	return "secret://shared-services/meet/meetings/" + uid + "/metadata"
}

func sharedMeetingPasswordRef(uid string) string {
	return "secret://shared-services/meet/meetings/" + uid + "/password"
}

func (s *Server) loadSharedMeetingMetadata(ctx context.Context, tenantUID, uid string) (sharedMeetMetadata, bool) {
	key := sharedMeetingRevokedKey(tenantUID, uid)
	state := s.sharedMeetState()
	state.mu.Lock()
	meta, ok := state.overrides[key]
	state.mu.Unlock()
	if ok {
		return meta, true
	}
	if s.deps.Secrets == nil {
		return sharedMeetMetadata{}, false
	}
	raw, err := s.deps.Secrets.Reveal(ctx, tenantUID, sharedMeetingMetadataRef(uid))
	if err != nil {
		return sharedMeetMetadata{}, false
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return sharedMeetMetadata{}, false
	}
	state.mu.Lock()
	if state.overrides == nil {
		state.overrides = map[string]sharedMeetMetadata{}
	}
	state.overrides[key] = meta
	state.mu.Unlock()
	return meta, true
}

func (s *Server) applySharedMeetingMetadata(ctx context.Context, tenantUID string, meeting domain.SharedMeeting) domain.SharedMeeting {
	meta, ok := s.loadSharedMeetingMetadata(ctx, tenantUID, meeting.UID)
	if !ok {
		return meeting
	}
	meeting.Title = meta.Title
	meeting.Lobby = meta.Lobby
	meeting.ExpiresAt = meta.ExpiresAt
	meeting.HasPassword = meta.HasPassword
	meeting.PasswordHash = meta.PasswordHash
	return meeting
}

func (s *Server) saveSharedMeetingMetadata(ctx context.Context, tenantUID, uid string, meta sharedMeetMetadata) error {
	key := sharedMeetingRevokedKey(tenantUID, uid)
	state := s.sharedMeetState()
	state.mu.Lock()
	if state.overrides == nil {
		state.overrides = map[string]sharedMeetMetadata{}
	}
	state.overrides[key] = meta
	state.mu.Unlock()
	if s.deps.Secrets == nil {
		return nil
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	ref := sharedMeetingMetadataRef(uid)
	if _, err := s.deps.Secrets.Put(ctx, tenantUID, uid, ref, raw); err != nil {
		if _, rotateErr := s.deps.Secrets.Rotate(ctx, tenantUID, ref, raw); rotateErr != nil {
			return rotateErr
		}
	}
	return nil
}

func (s *Server) storeSharedMeetingPassword(ctx context.Context, tenantUID, uid, password string) {
	if s.deps.Secrets == nil {
		return
	}
	ref := sharedMeetingPasswordRef(uid)
	if strings.TrimSpace(password) == "" {
		_ = s.deps.Secrets.Delete(ctx, tenantUID, ref)
		return
	}
	if _, err := s.deps.Secrets.Put(ctx, tenantUID, uid, ref, []byte(password)); err != nil {
		_, _ = s.deps.Secrets.Rotate(ctx, tenantUID, ref, []byte(password))
	}
}

func (s *Server) revealSharedMeetingPassword(ctx context.Context, tenantUID, uid string) (string, bool) {
	if s.deps.Secrets == nil {
		return "", false
	}
	raw, err := s.deps.Secrets.Reveal(ctx, tenantUID, sharedMeetingPasswordRef(uid))
	if err != nil {
		return "", false
	}
	return string(raw), true
}

func (s *Server) handleSharedMeetCreate(w http.ResponseWriter, r *http.Request) {
	s.registerSharedMeetRoutes()
	s.registerSharedVPNRoutes()
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 403, "forbidden", "seuls les utilisateurs actifs peuvent créer une réunion", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSharedMeetCreate, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Title            string `json:"title"`
		Lobby            *bool  `json:"lobby"`
		Password         string `json:"password"`
		ExpiresInMinutes int    `json:"expiresInMinutes"`
		MaxParticipants  int    `json:"maxParticipants"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 255 {
		writeErr(w, 422, "validation_error", "titre de réunion requis", nil)
		return
	}
	if req.ExpiresInMinutes == 0 {
		req.ExpiresInMinutes = 60
	}
	if req.ExpiresInMinutes < 5 || req.ExpiresInMinutes > 480 {
		writeErr(w, 422, "validation_error", "durée de réunion entre 5 et 480 minutes", nil)
		return
	}
	configuredMax, configuredLobby := s.meetTenantConfig(r.Context(), ten.UID)
	lobby := true
	if configuredLobby != nil {
		lobby = *configuredLobby
	}
	if req.Lobby != nil {
		lobby = *req.Lobby
	}
	if req.MaxParticipants < 0 {
		writeErr(w, 422, "validation_error", "nombre de participants invalide", nil)
		return
	}
	if req.MaxParticipants == 0 {
		if configuredMax > 0 {
			req.MaxParticipants = configuredMax
		} else {
			req.MaxParticipants = sharedservices.DefaultMaxParticipants
		}
	}
	if configuredMax > 0 && req.MaxParticipants > configuredMax {
		writeErr(w, 422, "validation_error", "quota de participants dépassé", nil)
		return
	}
	passwordHash := ""
	if strings.TrimSpace(req.Password) != "" {
		hash, err := auth.HashSecret(req.Password)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		passwordHash = hash
	}
	adapter, joinTemplate, configured, cfgErr := s.resolveMeetAdapter()
	if cfgErr != nil {
		writeErr(w, 503, "shared_service_unavailable", cfgErr.Error(), nil)
		return
	}
	maxLimit := sharedservices.MaxHomelabParticipants
	if adapter != nil {
		maxLimit = adapter.MaxParticipantsLimit()
	}
	if configuredMax > maxLimit {
		writeErr(w, 422, "validation_error", fmt.Sprintf("configuration Meet invalide: maxParticipants (%d) dépasse la limite de l'adaptateur (%d)", configuredMax, maxLimit), nil)
		return
	}
	if req.MaxParticipants > maxLimit {
		writeErr(w, 422, "validation_error", fmt.Sprintf("quota de participants dépassé (maximum %d)", maxLimit), nil)
		return
	}
	uid, err := domain.NewUID()
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	random, err := auth.NewRandomToken(12)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	room := "mc-" + strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(random))
	now := time.Now().UTC()
	meeting := domain.SharedMeeting{
		UID: uid, TenantUID: ten.UID, OwnerPrincipalUID: p.UID,
		Room: room, Title: req.Title, Lobby: lobby, PasswordHash: passwordHash,
		ExpiresAt: now.Add(time.Duration(req.ExpiresInMinutes) * time.Minute), CreatedAt: now,
	}
	if !configured {
		saved, err := s.deps.Store.CreateSharedMeeting(r.Context(), meeting)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		if base := s.sharedMeetingBaseURL(r.Context(), ten, joinTemplate); base != "" {
			saved.JoinURL = base + "/" + saved.Room
		} else {
			saved.JoinURL = meetJoinURL(ten.UID, saved.Room)
		}
		s.storeSharedMeetingPassword(r.Context(), ten.UID, saved.UID, req.Password)
		_ = s.saveSharedMeetingMetadata(r.Context(), ten.UID, saved.UID, sharedMeetMetadata{
			Title: saved.Title, Lobby: saved.Lobby, ExpiresAt: saved.ExpiresAt,
			HasPassword: saved.HasPassword, PasswordHash: saved.PasswordHash, MaxParticipants: req.MaxParticipants,
		})
		s.record(r, p, ten.UID, "", "shared.meet.meeting.create", saved.UID, "meeting", "Succeeded", map[string]any{
			"room": saved.Room, "lobby": saved.Lobby, "hasPassword": saved.HasPassword,
		})
		writeJSON(w, 201, saved)
		return
	}

	ownerDisabled := false
	ownerName, ownerEmail := p.Name, p.Email
	if stored, err := s.deps.Store.GetPrincipal(r.Context(), p.UID); err == nil {
		ownerDisabled = stored.Disabled
		if strings.TrimSpace(ownerName) == "" {
			ownerName = stored.Name
		}
		if strings.TrimSpace(ownerEmail) == "" {
			ownerEmail = stored.Email
		}
	}
	joinBase := s.sharedMeetingBaseURL(r.Context(), ten, joinTemplate)
	access, err := adapter.CreateMeeting(r.Context(), sharedservices.MeetingRequest{
		UID:               meeting.UID,
		TenantUID:         meeting.TenantUID,
		OwnerPrincipalUID: meeting.OwnerPrincipalUID,
		OwnerName:         ownerName,
		OwnerEmail:        ownerEmail,
		OwnerDisabled:     ownerDisabled,
		Title:             meeting.Title,
		Room:              meeting.Room,
		Lobby:             &lobby,
		Password:          req.Password,
		ExpiresInMinutes:  req.ExpiresInMinutes,
		ExpiresAt:         meeting.ExpiresAt,
		MaxParticipants:   req.MaxParticipants,
		JoinBaseURL:       joinBase,
	})
	if err != nil {
		status, code, msg := meetAccessErrorStatus(err)
		writeErr(w, status, code, msg, nil)
		return
	}
	meeting.Room = access.Room
	meeting.JoinURL = access.JoinURL
	meeting.Lobby = access.Lobby
	meeting.ExpiresAt = access.ExpiresAt
	meeting.HasPassword = access.HasPassword
	saved, err := s.deps.Store.CreateSharedMeeting(r.Context(), meeting)
	if err != nil {
		_ = adapter.RevokeMeeting(r.Context(), meeting.Room)
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	saved.JoinURL = access.JoinURL
	s.storeSharedMeetingPassword(r.Context(), ten.UID, saved.UID, req.Password)
	_ = s.saveSharedMeetingMetadata(r.Context(), ten.UID, saved.UID, sharedMeetMetadata{
		Title: saved.Title, Lobby: saved.Lobby, ExpiresAt: saved.ExpiresAt,
		HasPassword: saved.HasPassword, PasswordHash: saved.PasswordHash, MaxParticipants: access.MaxParticipants,
	})
	state := s.sharedMeetState()
	state.mu.Lock()
	state.cachedJoinBy[saved.Room] = access.JoinURL
	state.mu.Unlock()
	s.record(r, p, ten.UID, "", "shared.meet.meeting.create", saved.UID, "meeting", "Succeeded", map[string]any{
		"room": saved.Room, "lobby": saved.Lobby, "hasPassword": saved.HasPassword,
		"moderator": access.Moderator, "maxParticipants": access.MaxParticipants,
	})
	writeJSON(w, 201, sharedMeetCreateResponse{
		SharedMeeting:   saved,
		Moderator:       access.Moderator,
		ModeratorJWT:    access.ModeratorJWT,
		ModeratorURL:    access.ModeratorURL,
		MaxParticipants: access.MaxParticipants,
	})
}

func (s *Server) handleSharedMeetList(w http.ResponseWriter, r *http.Request) {
	s.registerSharedMeetRoutes()
	s.registerSharedVPNRoutes()
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	includeExpired := false
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("includeExpired"))) {
	case "1", "true", "yes":
		includeExpired = true
	}
	canManage := s.allowed(p, rbac.ActionSettingsManage, scope)
	canReadAll := s.allowed(p, rbac.ActionSettingsRead, scope) || canManage
	canCreate := s.allowed(p, rbac.ActionSharedMeetCreate, scope)
	if includeExpired && !canManage {
		writeErr(w, 403, "forbidden", "permission refusée", nil)
		return
	}
	if !canReadAll && !canCreate {
		writeErr(w, 403, "forbidden", "permission refusée", nil)
		return
	}
	// Users allowed only shared/meet/create keep access to their own meetings
	// after reload, but never see other owners' meetings.
	ownerScoped := !canReadAll
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	items, err := s.deps.Store.ListSharedMeetings(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	_, joinTemplate, configured, _ := s.resolveMeetAdapter()
	now := time.Now().UTC()
	all := make([]domain.SharedMeeting, 0, len(items))
	for _, item := range items {
		if ownerScoped && item.OwnerPrincipalUID != p.UID {
			continue
		}
		if s.sharedMeetingRevoked(r.Context(), ten.UID, item.UID) {
			continue
		}
		item = s.applySharedMeetingMetadata(r.Context(), ten.UID, item)
		if !includeExpired && !item.ExpiresAt.IsZero() && !item.ExpiresAt.After(now) {
			continue
		}
		item.JoinURL = s.sharedMeetingJoinURL(r.Context(), ten, item.Room, joinTemplate, configured)
		all = append(all, item)
	}
	out, total := pageSlice(all, page)
	resp := map[string]any{"items": out}
	applyPageMeta(resp, page, len(out), total)
	writeJSON(w, 200, resp)
}

func (s *Server) sharedMeetingBaseURL(ctx context.Context, ten domain.Tenant, joinTemplate string) string {
	if base := s.sharedServiceBaseURL(ctx, ten.UID, "meet"); base != "" {
		return base
	}
	return expandMeetBaseURL(joinTemplate, ten.UID)
}

func (s *Server) sharedMeetingJoinURL(ctx context.Context, ten domain.Tenant, room, joinTemplate string, configured bool) string {
	if base := s.sharedMeetingBaseURL(ctx, ten, joinTemplate); base != "" {
		return base + "/" + room
	}
	if configured {
		if expanded := expandMeetBaseURL(joinTemplate, ten.UID); expanded != "" {
			return expanded + "/" + room
		}
	}
	state := s.sharedMeetState()
	state.mu.Lock()
	cached := state.cachedJoinBy[room]
	state.mu.Unlock()
	if cached != "" {
		return cached
	}
	return meetJoinURL(ten.UID, room)
}

func sharedMeetingRevokedKey(tenantUID, uid string) string {
	return tenantUID + "\x00" + uid
}

func sharedMeetingRevokedRef(uid string) string {
	return "secret://shared-services/meet/meetings/" + uid + "/revoked"
}

// markSharedMeetingRevoked keeps an in-memory tombstone and persists it in the
// encrypted secret store so deleted meetings stay hidden after a restart
// without touching the shared meeting registry schema.
func (s *Server) markSharedMeetingRevoked(ctx context.Context, tenantUID, uid string) {
	state := s.sharedMeetState()
	state.mu.Lock()
	if state.revokedBy == nil {
		state.revokedBy = map[string]bool{}
	}
	state.revokedBy[sharedMeetingRevokedKey(tenantUID, uid)] = true
	state.mu.Unlock()
	if s.deps.Secrets == nil {
		return
	}
	ref := sharedMeetingRevokedRef(uid)
	if _, err := s.deps.Secrets.Put(ctx, tenantUID, uid, ref, []byte("revoked")); err != nil {
		_, _ = s.deps.Secrets.Rotate(ctx, tenantUID, ref, []byte("revoked"))
	}
}

func (s *Server) sharedMeetingRevoked(ctx context.Context, tenantUID, uid string) bool {
	state := s.sharedMeetState()
	state.mu.Lock()
	revoked := state.revokedBy[sharedMeetingRevokedKey(tenantUID, uid)]
	state.mu.Unlock()
	if revoked {
		return true
	}
	if s.deps.Secrets == nil {
		return false
	}
	if _, err := s.deps.Secrets.Reveal(ctx, tenantUID, sharedMeetingRevokedRef(uid)); err != nil {
		return false
	}
	state.mu.Lock()
	if state.revokedBy == nil {
		state.revokedBy = map[string]bool{}
	}
	state.revokedBy[sharedMeetingRevokedKey(tenantUID, uid)] = true
	state.mu.Unlock()
	return true
}

func (s *Server) findSharedMeeting(ctx context.Context, tenantUID, uid string) (domain.SharedMeeting, bool, error) {
	items, err := s.deps.Store.ListSharedMeetings(ctx, tenantUID)
	if err != nil {
		return domain.SharedMeeting{}, false, err
	}
	for _, item := range items {
		if item.UID != uid {
			continue
		}
		if s.sharedMeetingRevoked(ctx, tenantUID, item.UID) {
			return domain.SharedMeeting{}, false, nil
		}
		item = s.applySharedMeetingMetadata(ctx, tenantUID, item)
		return item, true, nil
	}
	return domain.SharedMeeting{}, false, nil
}

func (s *Server) handleSharedMeetDetail(w http.ResponseWriter, r *http.Request) {
	s.registerSharedMeetRoutes()
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 403, "forbidden", "seuls les utilisateurs actifs peuvent consulter une réunion", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeErr(w, 404, "not_found", "réunion introuvable", nil)
		return
	}
	meeting, found, err := s.findSharedMeeting(r.Context(), ten.UID, uid)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la réunion impossible", nil)
		return
	}
	if !found {
		writeErr(w, 404, "not_found", "réunion introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	if p.UID != meeting.OwnerPrincipalUID && s.forbid(w, p, rbac.ActionSettingsRead, scope) {
		return
	}
	_, joinTemplate, configured, _ := s.resolveMeetAdapter()
	meeting.JoinURL = s.sharedMeetingJoinURL(r.Context(), ten, meeting.Room, joinTemplate, configured)
	writeJSON(w, 200, meeting)
}

func (s *Server) handleSharedMeetPatch(w http.ResponseWriter, r *http.Request) {
	s.registerSharedMeetRoutes()
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 403, "forbidden", "seuls les utilisateurs actifs peuvent modifier une réunion", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeErr(w, 404, "not_found", "réunion introuvable", nil)
		return
	}
	meeting, found, err := s.findSharedMeeting(r.Context(), ten.UID, uid)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la réunion impossible", nil)
		return
	}
	if !found {
		writeErr(w, 404, "not_found", "réunion introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	if p.UID != meeting.OwnerPrincipalUID && s.forbid(w, p, rbac.ActionSettingsManage, scope) {
		return
	}
	var req struct {
		Title            *string    `json:"title"`
		Lobby            *bool      `json:"lobby"`
		Password         *string    `json:"password"`
		ExpiresInMinutes *int       `json:"expiresInMinutes"`
		ExpiresAt        *time.Time `json:"expiresAt"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	if req.Title == nil && req.Lobby == nil && req.Password == nil && req.ExpiresInMinutes == nil && req.ExpiresAt == nil {
		writeErr(w, 422, "validation_error", "aucune modification demandée", nil)
		return
	}
	fields := make([]string, 0, 4)
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" || len(title) > 255 {
			writeErr(w, 422, "validation_error", "titre de réunion requis", nil)
			return
		}
		meeting.Title = title
		fields = append(fields, "title")
	}
	if req.Lobby != nil {
		meeting.Lobby = *req.Lobby
		fields = append(fields, "lobby")
	}
	if req.ExpiresInMinutes != nil && req.ExpiresAt != nil {
		writeErr(w, 422, "validation_error", "durée de réunion ambiguë", nil)
		return
	}
	now := time.Now().UTC()
	if req.ExpiresInMinutes != nil {
		minutes := *req.ExpiresInMinutes
		if minutes < 5 || minutes > 480 {
			writeErr(w, 422, "validation_error", "durée de réunion entre 5 et 480 minutes", nil)
			return
		}
		meeting.ExpiresAt = now.Add(time.Duration(minutes) * time.Minute)
		fields = append(fields, "expiration")
	}
	if req.ExpiresAt != nil {
		expires := req.ExpiresAt.UTC()
		delta := expires.Sub(now)
		if delta < 5*time.Minute || delta > 480*time.Minute {
			writeErr(w, 422, "validation_error", "durée de réunion entre 5 et 480 minutes", nil)
			return
		}
		meeting.ExpiresAt = expires
		fields = append(fields, "expiration")
	}
	passwordChanged := false
	newPassword := ""
	if req.Password != nil {
		passwordChanged = true
		newPassword = *req.Password
		if len(newPassword) > 256 {
			writeErr(w, 422, "validation_error", "mot de passe de réunion invalide", nil)
			return
		}
		if strings.TrimSpace(newPassword) == "" {
			newPassword = ""
			meeting.PasswordHash = ""
			meeting.HasPassword = false
		} else {
			hash, err := auth.HashSecret(newPassword)
			if err != nil {
				writeErr(w, 500, "internal_error", err.Error(), nil)
				return
			}
			meeting.PasswordHash = hash
			meeting.HasPassword = true
		}
		fields = append(fields, "password")
	}
	currentMeta, _ := s.loadSharedMeetingMetadata(r.Context(), ten.UID, meeting.UID)
	adapter, joinTemplate, configured, cfgErr := s.resolveMeetAdapter()
	if cfgErr != nil {
		writeErr(w, 503, "shared_service_unavailable", cfgErr.Error(), nil)
		return
	}
	if configured && adapter != nil {
		passwordForBackend := newPassword
		if !passwordChanged && meeting.HasPassword {
			revealed, ok := s.revealSharedMeetingPassword(r.Context(), ten.UID, meeting.UID)
			if !ok {
				writeErr(w, 409, "conflict", "mot de passe de réunion indisponible pour la mise à jour", nil)
				return
			}
			passwordForBackend = revealed
		}
		ownerDisabled := false
		ownerName, ownerEmail := "", ""
		if stored, err := s.deps.Store.GetPrincipal(r.Context(), meeting.OwnerPrincipalUID); err == nil {
			ownerDisabled = stored.Disabled
			ownerName = stored.Name
			ownerEmail = stored.Email
		}
		lobby := meeting.Lobby
		configuredMax, _ := s.meetTenantConfig(r.Context(), ten.UID)
		maxLimit := sharedservices.MaxHomelabParticipants
		if adapter != nil {
			maxLimit = adapter.MaxParticipantsLimit()
		}
		if configuredMax > maxLimit {
			writeErr(w, 422, "validation_error", fmt.Sprintf("configuration Meet invalide: maxParticipants (%d) dépasse la limite de l'adaptateur (%d)", configuredMax, maxLimit), nil)
			return
		}
		maxParticipants := currentMeta.MaxParticipants
		if maxParticipants == 0 {
			if configuredMax > 0 {
				maxParticipants = configuredMax
			} else {
				maxParticipants = sharedservices.DefaultMaxParticipants
			}
		}
		if configuredMax > 0 && maxParticipants > configuredMax {
			writeErr(w, 422, "validation_error", "quota de participants dépassé", nil)
			return
		}
		if maxParticipants > maxLimit {
			writeErr(w, 422, "validation_error", fmt.Sprintf("configuration Meet invalide: maxParticipants (%d) dépasse la limite de l'adaptateur (%d)", maxParticipants, maxLimit), nil)
			return
		}
		access, err := adapter.CreateMeeting(r.Context(), sharedservices.MeetingRequest{
			UID:               meeting.UID,
			TenantUID:         meeting.TenantUID,
			OwnerPrincipalUID: meeting.OwnerPrincipalUID,
			OwnerName:         ownerName,
			OwnerEmail:        ownerEmail,
			OwnerDisabled:     ownerDisabled,
			Title:             meeting.Title,
			Room:              meeting.Room,
			Lobby:             &lobby,
			Password:          passwordForBackend,
			ExpiresAt:         meeting.ExpiresAt,
			MaxParticipants:   maxParticipants,
			JoinBaseURL:       expandMeetBaseURL(joinTemplate, ten.UID),
		})
		if err != nil {
			status, code, msg := meetAccessErrorStatus(err)
			s.record(r, p, ten.UID, "", "shared.meet.meeting.update", meeting.UID, "meeting", "Failed", map[string]any{
				"room": meeting.Room, "fields": fields,
			})
			writeErr(w, status, code, msg, nil)
			return
		}
		meeting.Room = access.Room
		meeting.Lobby = access.Lobby
		meeting.ExpiresAt = access.ExpiresAt
		meeting.HasPassword = access.HasPassword
		meeting.JoinURL = access.JoinURL
		if passwordChanged {
			s.storeSharedMeetingPassword(r.Context(), ten.UID, meeting.UID, newPassword)
		}
		state := s.sharedMeetState()
		state.mu.Lock()
		state.cachedJoinBy[meeting.Room] = access.JoinURL
		state.mu.Unlock()
	} else if passwordChanged {
		s.storeSharedMeetingPassword(r.Context(), ten.UID, meeting.UID, newPassword)
	}
	metaMax := currentMeta.MaxParticipants
	if metaMax == 0 {
		if configuredMax, _ := s.meetTenantConfig(r.Context(), ten.UID); configuredMax > 0 {
			metaMax = configuredMax
		} else {
			metaMax = sharedservices.DefaultMaxParticipants
		}
	}
	meta := sharedMeetMetadata{
		Title:           meeting.Title,
		Lobby:           meeting.Lobby,
		ExpiresAt:       meeting.ExpiresAt,
		HasPassword:     meeting.HasPassword,
		PasswordHash:    meeting.PasswordHash,
		MaxParticipants: metaMax,
	}
	if err := s.saveSharedMeetingMetadata(r.Context(), ten.UID, meeting.UID, meta); err != nil {
		s.record(r, p, ten.UID, "", "shared.meet.meeting.update", meeting.UID, "meeting", "Failed", map[string]any{
			"room": meeting.Room, "fields": fields,
		})
		writeErr(w, 500, "internal_error", "enregistrement de la réunion impossible", nil)
		return
	}
	if meeting.JoinURL == "" {
		meeting.JoinURL = s.sharedMeetingJoinURL(r.Context(), ten, meeting.Room, joinTemplate, configured)
	}
	s.record(r, p, ten.UID, "", "shared.meet.meeting.update", meeting.UID, "meeting", "Succeeded", map[string]any{
		"room": meeting.Room, "fields": fields, "lobby": meeting.Lobby, "hasPassword": meeting.HasPassword,
	})
	writeJSON(w, 200, meeting)
}

func (s *Server) handleSharedMeetRevoke(w http.ResponseWriter, r *http.Request) {
	s.registerSharedMeetRoutes()
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 403, "forbidden", "seuls les utilisateurs actifs peuvent révoquer une réunion", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeErr(w, 404, "not_found", "réunion introuvable", nil)
		return
	}
	meeting, found, err := s.findSharedMeeting(r.Context(), ten.UID, uid)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la réunion impossible", nil)
		return
	}
	if !found {
		writeErr(w, 404, "not_found", "réunion introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	if p.UID != meeting.OwnerPrincipalUID && s.forbid(w, p, rbac.ActionSettingsManage, scope) {
		return
	}
	adapter, _, configured, cfgErr := s.resolveMeetAdapter()
	if cfgErr != nil {
		writeErr(w, 503, "shared_service_unavailable", "configuration Meet indisponible", nil)
		return
	}
	if configured && adapter != nil {
		if err := adapter.RevokeMeeting(r.Context(), meeting.Room); err != nil {
			status, code, msg := meetAccessErrorStatus(err)
			s.record(r, p, ten.UID, "", "shared.meet.meeting.revoke", meeting.UID, "meeting", "Failed", map[string]any{
				"room": meeting.Room,
			})
			writeErr(w, status, code, msg, nil)
			return
		}
	}
	s.markSharedMeetingRevoked(r.Context(), ten.UID, meeting.UID)
	s.storeSharedMeetingPassword(r.Context(), ten.UID, meeting.UID, "")
	if s.deps.Secrets != nil {
		_ = s.deps.Secrets.Delete(r.Context(), ten.UID, sharedMeetingMetadataRef(meeting.UID))
	}
	s.record(r, p, ten.UID, "", "shared.meet.meeting.revoke", meeting.UID, "meeting", "Succeeded", map[string]any{
		"room": meeting.Room, "lobby": meeting.Lobby, "hasPassword": meeting.HasPassword,
		"configured": configured,
	})
	w.WriteHeader(http.StatusNoContent)
}

type sharedMeetLobbyResponse struct {
	Available       bool                                 `json:"available"`
	LobbyModeration bool                                 `json:"lobbyModeration"`
	Capability      string                               `json:"capability"`
	Room            string                               `json:"room,omitempty"`
	Requests        []sharedservices.MeetingLobbyRequest `json:"requests"`
	Reason          string                               `json:"reason,omitempty"`
}

// authorizeSharedMeetLobby resolves the active meeting and restricts lobby
// moderation to its owner (or an explicitly authorized tenant admin).
func (s *Server) authorizeSharedMeetLobby(w http.ResponseWriter, r *http.Request) (auth.Principal, domain.Tenant, domain.SharedMeeting, bool) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 403, "forbidden", "seuls les utilisateurs actifs peuvent modérer le lobby", nil)
		return auth.Principal{}, domain.Tenant{}, domain.SharedMeeting{}, false
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return auth.Principal{}, domain.Tenant{}, domain.SharedMeeting{}, false
	}
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeErr(w, 404, "not_found", "réunion introuvable", nil)
		return auth.Principal{}, domain.Tenant{}, domain.SharedMeeting{}, false
	}
	meeting, found, err := s.findSharedMeeting(r.Context(), ten.UID, uid)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la réunion impossible", nil)
		return auth.Principal{}, domain.Tenant{}, domain.SharedMeeting{}, false
	}
	if !found || (!meeting.ExpiresAt.IsZero() && !meeting.ExpiresAt.After(time.Now().UTC())) {
		writeErr(w, 404, "not_found", "réunion introuvable ou expirée", nil)
		return auth.Principal{}, domain.Tenant{}, domain.SharedMeeting{}, false
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	if p.UID != meeting.OwnerPrincipalUID && s.forbid(w, p, rbac.ActionSettingsManage, scope) {
		return auth.Principal{}, domain.Tenant{}, domain.SharedMeeting{}, false
	}
	return p, ten, meeting, true
}

func (s *Server) resolveMeetingLobbyAdapter() (sharedservices.MeetingLobbyAdapter, *sharedservices.MeetAdapter, bool, error) {
	adapter, _, configured, err := s.resolveMeetAdapter()
	if err != nil {
		return nil, nil, configured, err
	}
	if !configured || adapter == nil {
		return nil, adapter, configured, nil
	}
	lobby, ok := any(adapter).(sharedservices.MeetingLobbyAdapter)
	if !ok {
		return nil, adapter, configured, nil
	}
	return lobby, adapter, configured, nil
}

func (s *Server) handleSharedMeetLobbyList(w http.ResponseWriter, r *http.Request) {
	s.registerSharedMeetRoutes()
	_, _, meeting, ok := s.authorizeSharedMeetLobby(w, r)
	if !ok {
		return
	}
	lobby, _, _, cfgErr := s.resolveMeetingLobbyAdapter()
	if cfgErr != nil {
		writeErr(w, 503, "shared_service_unavailable", "configuration Meet indisponible", nil)
		return
	}
	resp := sharedMeetLobbyResponse{
		Available:       false,
		LobbyModeration: false,
		Capability:      sharedservices.MeetingCapabilityLobbyModeration,
		Room:            meeting.Room,
		Requests:        []sharedservices.MeetingLobbyRequest{},
	}
	if lobby == nil {
		resp.Reason = "lobby_moderation_unavailable"
		writeJSON(w, 200, resp)
		return
	}
	requests, err := lobby.ListLobby(r.Context(), meeting.Room)
	if err != nil {
		if errors.Is(err, sharedservices.ErrLobbyModerationUnavailable) {
			resp.Reason = "lobby_moderation_unavailable"
			writeJSON(w, 200, resp)
			return
		}
		status, code, msg := meetAccessErrorStatus(err)
		writeErr(w, status, code, msg, nil)
		return
	}
	resp.Available = true
	resp.LobbyModeration = true
	for i := range requests {
		if requests[i].ID == "" {
			requests[i].ID = requests[i].RequestID
		}
		if requests[i].RequestID == "" {
			requests[i].RequestID = requests[i].ID
		}
	}
	if requests != nil {
		resp.Requests = requests
	}
	writeJSON(w, 200, resp)
}

func (s *Server) handleSharedMeetLobbyApprove(w http.ResponseWriter, r *http.Request) {
	s.handleSharedMeetLobbyAction(w, r, "approve")
}

func (s *Server) handleSharedMeetLobbyDeny(w http.ResponseWriter, r *http.Request) {
	s.handleSharedMeetLobbyAction(w, r, "deny")
}

func (s *Server) handleSharedMeetLobbyAction(w http.ResponseWriter, r *http.Request, action string) {
	s.registerSharedMeetRoutes()
	p, ten, meeting, ok := s.authorizeSharedMeetLobby(w, r)
	if !ok {
		return
	}
	requestID := strings.TrimSpace(r.PathValue("requestId"))
	if requestID == "" || len(requestID) > 128 {
		writeErr(w, 404, "not_found", "demande de lobby introuvable", nil)
		return
	}
	lobby, _, _, cfgErr := s.resolveMeetingLobbyAdapter()
	if cfgErr != nil {
		writeErr(w, 503, "shared_service_unavailable", "configuration Meet indisponible", nil)
		return
	}
	auditAction := "shared.meet.lobby." + action
	if lobby == nil {
		s.record(r, p, ten.UID, "", auditAction, meeting.UID, "meeting", "Failed", map[string]any{
			"room": meeting.Room, "requestId": requestID, "reason": "lobby_moderation_unavailable",
		})
		writeErr(w, 503, "lobby_moderation_unavailable", "modération native du lobby indisponible", nil)
		return
	}
	var err error
	if action == "approve" {
		err = lobby.ApproveLobby(r.Context(), meeting.Room, requestID)
	} else {
		err = lobby.DenyLobby(r.Context(), meeting.Room, requestID)
	}
	if err != nil {
		s.record(r, p, ten.UID, "", auditAction, meeting.UID, "meeting", "Failed", map[string]any{
			"room": meeting.Room, "requestId": requestID,
		})
		var upstream *sharedservices.UpstreamError
		switch {
		case errors.Is(err, sharedservices.ErrLobbyModerationUnavailable):
			writeErr(w, 503, "lobby_moderation_unavailable", "modération native du lobby indisponible", nil)
		case errors.As(err, &upstream) && upstream.StatusCode == http.StatusNotFound:
			writeErr(w, 404, "not_found", "demande de lobby introuvable", nil)
		case errors.As(err, &upstream) && (upstream.StatusCode == http.StatusMethodNotAllowed || upstream.StatusCode == http.StatusNotImplemented):
			writeErr(w, 503, "lobby_moderation_unavailable", "modération native du lobby indisponible", nil)
		case errors.As(err, &upstream):
			writeErr(w, 502, "upstream_error", "service Meet momentanément indisponible", nil)
		default:
			writeErr(w, 422, "validation_error", "demande de lobby invalide", nil)
		}
		return
	}
	s.record(r, p, ten.UID, "", auditAction, meeting.UID, "meeting", "Succeeded", map[string]any{
		"room": meeting.Room, "requestId": requestID, "action": action,
	})
	writeJSON(w, 200, map[string]any{
		"status": "Succeeded", "action": action, "requestId": requestID, "room": meeting.Room,
	})
}

// CleanupExpiredSharedMeetings purges expired meeting rows and their encrypted
// metadata for one tenant, or for all tenants when tenantUID is empty. It is
// idempotent and returns the number of meeting rows actually deleted.
func (s *Server) CleanupExpiredSharedMeetings(ctx context.Context, tenantUID string, now time.Time) (int, error) {
	if s.deps.Store == nil {
		return 0, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var tenantUIDs []string
	if tenantUID != "" {
		tenantUIDs = []string{tenantUID}
	} else {
		tenants, err := s.deps.Store.ListTenants(ctx)
		if err != nil {
			return 0, err
		}
		for _, ten := range tenants {
			tenantUIDs = append(tenantUIDs, ten.UID)
		}
	}
	cleaned := 0
	for _, tu := range tenantUIDs {
		items, err := s.deps.Store.ListSharedMeetings(ctx, tu)
		if err != nil {
			return cleaned, err
		}
		for _, item := range items {
			item = s.applySharedMeetingMetadata(ctx, tu, item)
			if item.ExpiresAt.IsZero() || item.ExpiresAt.After(now.UTC()) {
				continue
			}
			deleted, err := s.deps.Store.DeleteSharedMeeting(ctx, tu, item.UID)
			if err != nil {
				return cleaned, err
			}
			if !deleted {
				continue
			}
			if s.deps.Secrets != nil {
				_ = s.deps.Secrets.Delete(ctx, tu, sharedMeetingMetadataRef(item.UID))
				_ = s.deps.Secrets.Delete(ctx, tu, sharedMeetingPasswordRef(item.UID))
				_ = s.deps.Secrets.Delete(ctx, tu, sharedMeetingRevokedRef(item.UID))
			}
			state := s.sharedMeetState()
			state.mu.Lock()
			delete(state.overrides, sharedMeetingRevokedKey(tu, item.UID))
			delete(state.cachedJoinBy, item.Room)
			delete(state.revokedBy, sharedMeetingRevokedKey(tu, item.UID))
			state.mu.Unlock()
			cleaned++
		}
	}
	return cleaned, nil
}

func (s *Server) handleSharedMeetCleanup(w http.ResponseWriter, r *http.Request) {
	s.registerSharedMeetRoutes()
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 403, "forbidden", "seuls les utilisateurs actifs peuvent nettoyer les réunions", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	if s.forbid(w, p, rbac.ActionSettingsManage, scope) {
		return
	}
	cleaned, err := s.CleanupExpiredSharedMeetings(r.Context(), ten.UID, time.Now().UTC())
	if err != nil {
		s.record(r, p, ten.UID, "", "shared.meet.meeting.cleanup", "", "meeting", "Failed", map[string]any{"cleaned": cleaned})
		writeErr(w, 500, "internal_error", "nettoyage des réunions impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "shared.meet.meeting.cleanup", "", "meeting", "Succeeded", map[string]any{"cleaned": cleaned})
	writeJSON(w, 200, map[string]any{"cleaned": cleaned, "status": "Succeeded"})
}
