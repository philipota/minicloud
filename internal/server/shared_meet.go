package server

import (
	"errors"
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

func meetJoinBaseURL(tenantName string) string {
	return "https://meet." + strings.ToLower(tenantName) + "." + sharedInternalDomain()
}

func meetJoinURL(tenantName, room string) string {
	return meetJoinBaseURL(tenantName) + "/" + room
}

// SharedMeetConfig injects the Meet adapter and optional join-link base URL
// into one Server. JoinBaseURL may contain {tenant} and {domain} placeholders.
// When JoinBaseURL is empty the adapter's own configured PublicURL is used.
type SharedMeetConfig struct {
	Adapter     *sharedservices.MeetAdapter
	JoinBaseURL string
}

type meetServerState struct {
	mu           sync.Mutex
	adapter      *sharedservices.MeetAdapter
	joinBaseURL  string
	cachedJoinBy map[string]string
}

var meetServerStates sync.Map // map[*Server]*meetServerState

func (s *Server) sharedMeetState() *meetServerState {
	if existing, ok := meetServerStates.Load(s); ok {
		return existing.(*meetServerState)
	}
	state := &meetServerState{cachedJoinBy: map[string]string{}}
	actual, _ := meetServerStates.LoadOrStore(s, state)
	return actual.(*meetServerState)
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

func expandMeetBaseURL(template, tenantName string) string {
	if strings.TrimSpace(template) == "" {
		return ""
	}
	value := strings.ReplaceAll(template, "{tenant}", strings.ToLower(tenantName))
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
		return http.StatusUnprocessableEntity, "validation_error", err.Error()
	}
}

type sharedMeetCreateResponse struct {
	domain.SharedMeeting
	Moderator       bool   `json:"moderator,omitempty"`
	ModeratorJWT    string `json:"moderatorJwt,omitempty"`
	ModeratorURL    string `json:"moderatorUrl,omitempty"`
	MaxParticipants int    `json:"maxParticipants,omitempty"`
}

func (s *Server) handleSharedMeetCreate(w http.ResponseWriter, r *http.Request) {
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
	lobby := true
	if req.Lobby != nil {
		lobby = *req.Lobby
	}
	if req.MaxParticipants < 0 {
		writeErr(w, 422, "validation_error", "nombre de participants invalide", nil)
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
		saved.JoinURL = meetJoinURL(ten.Name, saved.Room)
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
	joinBase := expandMeetBaseURL(joinTemplate, ten.Name)
	access, err := adapter.CreateMeeting(r.Context(), sharedservices.MeetingRequest{
		UID:               meeting.UID,
		TenantUID:         meeting.TenantUID,
		OwnerPrincipalUID: meeting.OwnerPrincipalUID,
		OwnerName:         ownerName,
		OwnerEmail:        ownerEmail,
		OwnerDisabled:     ownerDisabled,
		Title:             meeting.Title,
		Room:              meeting.Room,
		Lobby:             req.Lobby,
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
	s.registerSharedVPNRoutes()
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	items, err := s.deps.Store.ListSharedMeetings(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	_, joinTemplate, configured, _ := s.resolveMeetAdapter()
	state := s.sharedMeetState()
	for i := range items {
		if configured {
			if expanded := expandMeetBaseURL(joinTemplate, ten.Name); expanded != "" {
				items[i].JoinURL = expanded + "/" + items[i].Room
				continue
			}
		}
		state.mu.Lock()
		cached := state.cachedJoinBy[items[i].Room]
		state.mu.Unlock()
		if cached != "" {
			items[i].JoinURL = cached
		} else {
			items[i].JoinURL = meetJoinURL(ten.Name, items[i].Room)
		}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
