package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

const (
	meetAuthFlowKind = "meet-auth"
	meetAuthFlowTTL  = 10 * time.Minute
)

var meetAuthRoomRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{2,127}$`)

type meetTokenAuthState struct {
	Room     string `json:"room"`
	RoomSafe string `json:"roomSafe"`
	Tenant   string `json:"tenant"`
	IOS      bool   `json:"ios"`
	Android  bool   `json:"android"`
	Electron bool   `json:"electron"`
}

type meetAuthFlow struct {
	TenantUID   string    `json:"tenantUid"`
	RedirectURI string    `json:"redirectUri"`
	RawState    string    `json:"rawState"`
	Verifier    string    `json:"verifier"`
	Expires     time.Time `json:"expires"`
}

func decodeMeetTokenAuthState(raw string) (meetTokenAuthState, map[string]any, error) {
	if len(raw) == 0 || len(raw) > 8192 {
		return meetTokenAuthState{}, nil, errors.New("état Jitsi invalide")
	}
	var state meetTokenAuthState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return meetTokenAuthState{}, nil, errors.New("état Jitsi invalide")
	}
	state.Room = strings.TrimSpace(state.Room)
	state.RoomSafe = strings.TrimSpace(state.RoomSafe)
	if state.Room == "" && state.RoomSafe == "" {
		return meetTokenAuthState{}, nil, errors.New("salle Jitsi absente")
	}
	var fields map[string]any
	_ = json.Unmarshal([]byte(raw), &fields)
	return state, fields, nil
}

func (s *Server) meetAuthTenant(ctx context.Context, state meetTokenAuthState) (domain.Tenant, error) {
	tenants, err := s.deps.Store.ListTenants(ctx)
	if err != nil || len(tenants) == 0 {
		return domain.Tenant{}, errors.New("tenant introuvable")
	}
	if len(tenants) == 1 {
		return tenants[0], nil
	}
	ref := strings.TrimRight(strings.TrimSpace(state.Tenant), "/")
	if idx := strings.LastIndex(ref, "/"); idx >= 0 {
		ref = ref[idx+1:]
	}
	if decoded, err := url.PathUnescape(ref); err == nil {
		ref = decoded
	}
	ref = strings.TrimSpace(ref)
	if ref != "" {
		for _, ten := range tenants {
			if strings.EqualFold(ten.Name, ref) || strings.EqualFold(ten.UID, ref) {
				return ten, nil
			}
		}
	}
	return domain.Tenant{}, errors.New("tenant Jitsi introuvable")
}

func (s *Server) meetAuthRedirectURI(r *http.Request) string {
	return strings.TrimRight(s.publicBaseURL(r), "/") + "/auth/meet/callback"
}

func (s *Server) meetAuthBaseURL(ctx context.Context, ten domain.Tenant) string {
	adapter, joinTemplate, _, err := s.resolveMeetAdapter()
	if err == nil && adapter != nil && strings.TrimSpace(adapter.PublicURL()) != "" {
		return strings.TrimRight(adapter.PublicURL(), "/")
	}
	if base := s.sharedMeetingBaseURL(ctx, ten, joinTemplate); base != "" {
		return strings.TrimRight(base, "/")
	}
	return meetJoinBaseURL(ten.UID)
}

func meetAuthRoomFromState(state meetTokenAuthState) string {
	room := strings.TrimSpace(state.RoomSafe)
	if room == "" {
		room = strings.TrimSpace(state.Room)
	}
	room = strings.TrimPrefix(room, "/")
	if strings.ContainsAny(room, "/?#\\") || !meetAuthRoomRE.MatchString(room) {
		return ""
	}
	return room
}

func meetAuthHash(fields map[string]any) string {
	hash := "adapter=true"
	keys := make([]string, 0, len(fields))
	for key := range fields {
		if strings.HasPrefix(key, "config.") || strings.HasPrefix(key, "interfaceConfig.") || strings.HasPrefix(key, "iceServers.") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		raw, err := json.Marshal(fields[key])
		if err != nil {
			continue
		}
		hash += "&" + url.QueryEscape(key) + "=" + url.QueryEscape(string(raw))
	}
	return hash
}

func meetAuthMeetingURI(baseURL string, state meetTokenAuthState, fields map[string]any, jwt string) string {
	room := meetAuthRoomFromState(state)
	if room == "" {
		return ""
	}
	parsed, err := url.Parse(strings.TrimRight(baseURL, "/") + "/")
	if err != nil || parsed.Host == "" {
		return ""
	}
	if state.Tenant != "" {
		tenantPath := strings.Trim(strings.TrimSpace(state.Tenant), "/")
		if tenantPath != "" && !strings.ContainsAny(tenantPath, "?#\\") {
			parsed.Path = "/" + tenantPath + "/"
		}
	}
	parsed.Path += url.PathEscape(room)
	hash := meetAuthHash(fields)
	if strings.TrimSpace(jwt) != "" {
		hash += "&jwt=" + url.QueryEscape(`"`+jwt+`"`)
	}
	// Append the already-encoded fragment manually. Assigning it to
	// parsed.Fragment would make URL.String percent-escape the '%' again
	// (%22 -> %2522), leaving Jitsi with an invalid quoted JWT.
	return parsed.String() + "#" + hash
}

func (s *Server) findSharedMeetingByRoom(ctx context.Context, tenantUID, room string) (domain.SharedMeeting, bool, error) {
	items, err := s.deps.Store.ListSharedMeetings(ctx, tenantUID)
	if err != nil {
		return domain.SharedMeeting{}, false, err
	}
	for _, item := range items {
		if !strings.EqualFold(strings.TrimSpace(item.Room), strings.TrimSpace(room)) {
			continue
		}
		if s.sharedMeetingRevoked(ctx, tenantUID, item.UID) {
			return domain.SharedMeeting{}, false, nil
		}
		item = s.applySharedMeetingMetadata(ctx, tenantUID, item)
		if !item.ExpiresAt.IsZero() && !item.ExpiresAt.After(time.Now().UTC()) {
			return domain.SharedMeeting{}, false, nil
		}
		return item, true, nil
	}
	return domain.SharedMeeting{}, false, nil
}

func (s *Server) handleAuthMeet(w http.ResponseWriter, r *http.Request) {
	rawState := strings.TrimSpace(r.URL.Query().Get("state"))
	state, _, err := decodeMeetTokenAuthState(rawState)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ten, err := s.meetAuthTenant(r.Context(), state)
	if err != nil {
		http.Error(w, "tenant introuvable", http.StatusNotFound)
		return
	}
	room := meetAuthRoomFromState(state)
	if room == "" {
		http.Error(w, "salle Jitsi invalide", http.StatusBadRequest)
		return
	}
	// A room only exists after an authenticated portal API call created it.
	// Never start an OIDC flow (or guest fallback) for an arbitrary room name:
	// unauthenticated visitors must not be able to create Meet conferences.
	if _, found, lookupErr := s.findSharedMeetingByRoom(r.Context(), ten.UID, room); lookupErr != nil || !found {
		http.Error(w, "réunion introuvable ou expirée", http.StatusNotFound)
		return
	}
	redirectURI := s.meetAuthRedirectURI(r)
	if _, err := s.deps.Store.EnsureMeetClient(r.Context(), ten.UID, redirectURI); err != nil {
		http.Error(w, "application OIDC Meet indisponible", http.StatusInternalServerError)
		return
	}
	stateToken, err := auth.NewRandomToken(32)
	if err != nil {
		http.Error(w, "authentification Meet impossible", http.StatusServiceUnavailable)
		return
	}
	verifier, err := auth.NewRandomToken(32)
	if err != nil {
		http.Error(w, "authentification Meet impossible", http.StatusServiceUnavailable)
		return
	}
	now := time.Now().UTC()
	flow := meetAuthFlow{
		TenantUID: ten.UID, RedirectURI: redirectURI, RawState: rawState,
		Verifier: verifier, Expires: now.Add(meetAuthFlowTTL),
	}
	payload, err := json.Marshal(flow)
	if err != nil {
		http.Error(w, "authentification Meet impossible", http.StatusInternalServerError)
		return
	}
	if err := s.deps.Store.PutAuthFlow(r.Context(), meetAuthFlowKind, stateToken, payload, flow.Expires); err != nil {
		http.Error(w, "authentification Meet impossible", http.StatusServiceUnavailable)
		return
	}
	q := url.Values{}
	q.Set("client_id", store.MeetManagedClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "openid profile email groups")
	q.Set("state", stateToken)
	q.Set("code_challenge", auth.PKCEChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	q.Set("prompt", "none")
	authorizeURL := s.identityIssuer(r, ten.UID) + "/authorize?" + q.Encode()
	// The redirect target is the MiniCloud Identity authorize endpoint derived
	// from the request/configured public URL; safeRedirectTarget keeps it
	// same-origin and rejects any unexpected external location.
	if _, ok := s.safeRedirectTarget(r, authorizeURL); !ok {
		http.Error(w, "URL d'autorisation invalide", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// authorizeURL is the trusted identity issuer derived from the configured
	// public URL and validated same-origin by safeRedirectTarget above.
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

func (s *Server) handleAuthMeetCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	stateToken := strings.TrimSpace(r.URL.Query().Get("state"))
	if stateToken == "" {
		http.Error(w, "état OIDC Meet absent", http.StatusBadRequest)
		return
	}
	rec, err := s.deps.Store.ConsumeAuthFlow(r.Context(), meetAuthFlowKind, stateToken)
	if err != nil {
		http.Error(w, "état OIDC Meet expiré ou invalide", http.StatusBadRequest)
		return
	}
	var flow meetAuthFlow
	if err := json.Unmarshal(rec.Payload, &flow); err != nil || flow.TenantUID == "" || flow.RedirectURI == "" {
		http.Error(w, "état OIDC Meet invalide", http.StatusBadRequest)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), flow.TenantUID)
	if err != nil {
		http.Error(w, "tenant introuvable", http.StatusNotFound)
		return
	}
	state, fields, stateErr := decodeMeetTokenAuthState(flow.RawState)
	if stateErr != nil {
		http.Error(w, stateErr.Error(), http.StatusBadRequest)
		return
	}
	room := meetAuthRoomFromState(state)
	if room == "" {
		http.Error(w, "salle Jitsi invalide", http.StatusBadRequest)
		return
	}
	baseURL := s.meetAuthBaseURL(r.Context(), ten)
	redirectGuest := func(reason string) {
		meeting, found, lookupErr := s.findSharedMeetingByRoom(r.Context(), ten.UID, room)
		if lookupErr != nil || !found {
			http.Error(w, "réunion introuvable ou expirée", http.StatusNotFound)
			return
		}
		adapter, _, configured, cfgErr := s.resolveMeetAdapter()
		if cfgErr != nil || !configured || adapter == nil {
			http.Error(w, "service Meet indisponible", http.StatusServiceUnavailable)
			return
		}
		expiresAt := meeting.ExpiresAt
		if expiresAt.IsZero() || !expiresAt.After(time.Now().UTC()) {
			http.Error(w, "réunion expirée", http.StatusNotFound)
			return
		}
		// Existing-room guests receive a short-lived non-moderator JWT. The
		// Jitsi deployment has no anonymous guest domain, so a token is
		// required even for invited guests; unknown rooms never reach here.
		guestUID, uidErr := domain.NewUID()
		if uidErr != nil {
			http.Error(w, "jeton invité indisponible", http.StatusServiceUnavailable)
			return
		}
		jwt, _, jwtErr := adapter.IssueMeetingJWT(sharedservices.JitsiTokenRequest{
			Room:         meeting.Room,
			ExpiresAt:    expiresAt,
			PrincipalUID: "guest-" + guestUID,
			Name:         "Invité",
			Moderator:    false,
		})
		if jwtErr != nil {
			http.Error(w, "jeton invité indisponible", http.StatusServiceUnavailable)
			return
		}
		uri := meetAuthMeetingURI(baseURL, state, fields, jwt)
		if uri == "" {
			http.Error(w, reason, http.StatusUnauthorized)
			return
		}
		// uri is derived from the trusted, configured meet adapter/base URL and a
		// validated room name (never raw request input), so it is allowlisted by
		// construction rather than checked by safeRedirectTarget.
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, uri, http.StatusFound)
	}
	if errParam := strings.TrimSpace(r.URL.Query().Get("error")); errParam != "" {
		redirectGuest("authentification OIDC Meet requise")
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		http.Error(w, "code OIDC Meet absent", http.StatusBadRequest)
		return
	}
	item, err := s.idp.ConsumeCode(code, ten.UID, store.MeetManagedClientID, flow.RedirectURI, flow.Verifier)
	if err != nil {
		http.Error(w, "authentification OIDC Meet refusée", http.StatusUnauthorized)
		return
	}
	principal, err := s.deps.Store.GetPrincipal(r.Context(), item.Principal.UID)
	if err != nil || principal.Disabled || principal.Kind != "user" || principal.TenantUID != ten.UID {
		redirectGuest("compte indisponible")
		return
	}
	meeting, found, err := s.findSharedMeetingByRoom(r.Context(), ten.UID, room)
	if err != nil || !found {
		// Never mint a moderator JWT for an unknown room: this is the
		// authenticated-only meeting creation boundary.
		redirectGuest("réunion introuvable")
		return
	}
	adapter, _, configured, cfgErr := s.resolveMeetAdapter()
	if cfgErr != nil || !configured || adapter == nil {
		redirectGuest("service Meet indisponible")
		return
	}
	expiresAt := meeting.ExpiresAt
	if expiresAt.IsZero() || !expiresAt.After(time.Now().UTC()) {
		redirectGuest("réunion expirée")
		return
	}
	moderator := principal.UID == meeting.OwnerPrincipalUID
	jwt, _, err := adapter.IssueMeetingJWT(sharedservices.JitsiTokenRequest{
		Room:         meeting.Room,
		ExpiresAt:    expiresAt,
		PrincipalUID: principal.UID,
		Name:         principal.Name,
		Email:        principal.Email,
		Moderator:    moderator,
	})
	if err != nil {
		redirectGuest("jeton Meet indisponible")
		return
	}
	uri := meetAuthMeetingURI(baseURL, state, fields, jwt)
	if uri == "" {
		http.Error(w, "URL de réunion invalide", http.StatusBadRequest)
		return
	}
	// Same as the guest path: uri is derived from the trusted, configured meet
	// base URL and a validated room name, allowlisted by construction.
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, uri, http.StatusFound)
}
