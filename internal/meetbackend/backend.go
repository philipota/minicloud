// Package meetbackend implements the MiniCloud Meet (Jitsi) backend contract
// consumed by the shared Meet adapter plus the pod-local endpoints consumed by
// the Prosody reservations/verification module. It persists accounts, room
// policies and revocations in a 0600 state file and never logs room passwords
// or bearer tokens.
package meetbackend

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultListenAddr      = "127.0.0.1:18089"
	defaultDataDir         = "/data"
	defaultStateFile       = "meet-state.json"
	defaultAPIPrefix       = "/api/v1"
	defaultMaxParticipants = 100
	maxParticipantsLimit   = 1000
	maxPasswordLength      = 256
	// reservationDurationSeconds keeps Jitsi's mod_reservations from destroying
	// an active room before the authoritative policy expiresAt. Expiry,
	// extension, shortening and revocation are enforced live by
	// mod_minicloud_rooms.lua from the backend policy.
	reservationDurationSeconds = 10 * 365 * 24 * 60 * 60
)

var (
	meetingRoomRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{2,127}$`)
	lobbyRequestIDRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// Config configures the Meet backend HTTP service.
type Config struct {
	ListenAddr    string
	Token         string
	InternalToken string
	DataDir       string
	StateFile     string
	Clock         func() time.Time
}

// Account is the persisted non-sensitive Meet account metadata.
type Account struct {
	ExternalID   string    `json:"externalId"`
	TenantUID    string    `json:"tenantUid,omitempty"`
	PrincipalUID string    `json:"principalUid,omitempty"`
	ServiceID    string    `json:"serviceId,omitempty"`
	Name         string    `json:"name,omitempty"`
	Email        string    `json:"email,omitempty"`
	JID          string    `json:"jid,omitempty"`
	Groups       []string  `json:"groups,omitempty"`
	Roles        []string  `json:"roles,omitempty"`
	Disabled     bool      `json:"disabled"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// RoomPolicy is the persisted room policy. Password is kept only in the 0600
// state file and delivered to Prosody in the pod-local reservation response.
type RoomPolicy struct {
	Room              string    `json:"room"`
	UID               string    `json:"uid,omitempty"`
	TenantUID         string    `json:"tenantUid,omitempty"`
	OwnerPrincipalUID string    `json:"ownerPrincipalUid,omitempty"`
	Title             string    `json:"title,omitempty"`
	Lobby             bool      `json:"lobby"`
	Password          string    `json:"password,omitempty"`
	RequiresPassword  bool      `json:"requiresPassword"`
	Moderator         bool      `json:"moderator"`
	MaxParticipants   int       `json:"maxParticipants"`
	ExpiresAt         time.Time `json:"expiresAt"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type stateData struct {
	Accounts map[string]Account    `json:"accounts"`
	Rooms    map[string]RoomPolicy `json:"rooms"`
	Revoked  map[string]time.Time  `json:"revokedRooms"`
}

// LobbyRequest is one guest waiting in the Prosody persistent lobby of a room.
// It contains no credentials; ID is the opaque lobby occupant resource.
type LobbyRequest struct {
	ID          string    `json:"id"`
	RequestID   string    `json:"requestId"`
	Name        string    `json:"name,omitempty"`
	Nick        string    `json:"nick,omitempty"`
	RequestedAt time.Time `json:"requestedAt"`
}

// lobbyReport is the Prosody-synchronised view of one waiting guest.
type lobbyReport struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Nick string `json:"nick,omitempty"`
}

// lobbyReportList accepts a JSON array of reports. lua-cjson encodes an empty
// Lua table as {} by default, so an empty object is accepted as an empty list
// to keep older/third-party Prosody encoders safe and to let an explicitly
// reported empty lobby clear stale resolved state.
type lobbyReportList []lobbyReport

func (l *lobbyReportList) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = nil
		return nil
	}
	if trimmed[0] == '{' {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &object); err != nil {
			return errors.New("liste de lobby invalide")
		}
		if len(object) != 0 {
			return errors.New("liste de lobby invalide")
		}
		*l = lobbyReportList{}
		return nil
	}
	if trimmed[0] != '[' {
		return errors.New("liste de lobby invalide")
	}
	var reports []lobbyReport
	if err := json.Unmarshal(trimmed, &reports); err != nil {
		return err
	}
	*l = lobbyReportList(reports)
	return nil
}

type lobbySyncRequest struct {
	Rooms map[string]lobbyReportList `json:"rooms"`
}

type lobbyAction struct {
	RequestID string `json:"requestId"`
	Action    string `json:"action"`
}

type lobbySyncResponse struct {
	Actions map[string][]lobbyAction `json:"actions"`
}

// Backend owns the persisted account/room state. All mutations are serialised
// by mu. Lobby moderation state is ephemeral and synchronised by Prosody.
type Backend struct {
	cfg   Config
	mu    sync.Mutex
	state stateData
	now   func() time.Time

	lobbyRequests map[string]map[string]LobbyRequest
	lobbyResolved map[string]map[string]bool
	lobbyActions  map[string]map[string]string
}

// New validates cfg, creates the data directory and loads (or initialises) the
// 0600 state file.
func New(cfg Config) (*Backend, error) {
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, errors.New("meetbackend: jeton bearer requis")
	}
	internalToken := strings.TrimSpace(cfg.InternalToken)
	if internalToken == "" {
		return nil, errors.New("meetbackend: jeton interne Prosody requis (MEET_INTERNAL_TOKEN)")
	}
	if internalToken == token {
		return nil, errors.New("meetbackend: le jeton interne Prosody doit être distinct du jeton API backend")
	}
	cfg.Token = token
	cfg.InternalToken = internalToken
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = defaultListenAddr
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = defaultDataDir
	}
	if cfg.StateFile == "" {
		cfg.StateFile = filepath.Join(cfg.DataDir, defaultStateFile)
	}
	now := cfg.Clock
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("meetbackend: création du répertoire de données: %w", err)
	}
	if err := os.Chmod(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("meetbackend: permissions du répertoire de données: %w", err)
	}
	if dir := filepath.Dir(cfg.StateFile); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("meetbackend: répertoire état: %w", err)
		}
	}
	b := &Backend{
		cfg:           cfg,
		now:           func() time.Time { return now().UTC() },
		lobbyRequests: map[string]map[string]LobbyRequest{},
		lobbyResolved: map[string]map[string]bool{},
		lobbyActions:  map[string]map[string]string{},
	}
	if err := b.loadState(); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *Backend) loadState() error {
	b.state = stateData{
		Accounts: map[string]Account{},
		Rooms:    map[string]RoomPolicy{},
		Revoked:  map[string]time.Time{},
	}
	raw, err := os.ReadFile(b.cfg.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("meetbackend: lecture état: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var loaded stateData
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return errors.New("meetbackend: état persisté invalide")
	}
	if loaded.Accounts == nil {
		loaded.Accounts = map[string]Account{}
	}
	if loaded.Rooms == nil {
		loaded.Rooms = map[string]RoomPolicy{}
	}
	if loaded.Revoked == nil {
		loaded.Revoked = map[string]time.Time{}
	}
	for room := range loaded.Rooms {
		if !meetingRoomRE.MatchString(room) {
			return errors.New("meetbackend: salle persistée invalide")
		}
	}
	b.state = loaded
	return nil
}

func (b *Backend) saveStateLocked() error {
	raw, err := json.MarshalIndent(b.state, "", "  ")
	if err != nil {
		return errors.New("meetbackend: sérialisation état impossible")
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(b.cfg.StateFile), 0o700); err != nil {
		return fmt.Errorf("meetbackend: répertoire état: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(b.cfg.StateFile), ".meet-state-*")
	if err != nil {
		return fmt.Errorf("meetbackend: création état temporaire: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("meetbackend: permissions état: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return fmt.Errorf("meetbackend: écriture état: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("meetbackend: synchronisation état: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("meetbackend: fermeture état: %w", err)
	}
	if err := os.Rename(tmpName, b.cfg.StateFile); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("meetbackend: publication état: %w", err)
	}
	return nil
}

func safeLine(value string, max int) bool {
	if value == "" || len(value) > max {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f || r == '\r' || r == '\n' {
			return false
		}
	}
	return true
}

func validRoomPassword(value string) bool {
	if len(value) > maxPasswordLength {
		return false
	}
	for _, r := range value {
		if r == 0 || (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f {
			return false
		}
	}
	return true
}

func (b *Backend) revokeRoomsForOwnerLocked(tenantUID, principalUID string) {
	if tenantUID == "" || principalUID == "" {
		return
	}
	now := b.now()
	for room, policy := range b.state.Rooms {
		if policy.TenantUID == tenantUID && policy.OwnerPrincipalUID == principalUID {
			b.state.Revoked[room] = now
		}
	}
}

type accountRequest struct {
	ServiceID    string   `json:"serviceId"`
	ExternalID   string   `json:"externalId"`
	TenantUID    string   `json:"tenantUid"`
	PrincipalUID string   `json:"principalUid"`
	Name         string   `json:"name"`
	Email        string   `json:"email"`
	Groups       []string `json:"groups"`
	Roles        []string `json:"roles"`
	JID          string   `json:"jid"`
	Disabled     bool     `json:"disabled"`
}

func normalizeStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func (b *Backend) putAccount(externalID string, req accountRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !safeLine(externalID, 512) {
		return errInvalid("identifiant de compte invalide")
	}
	if req.ExternalID != "" && req.ExternalID != externalID {
		return errInvalid("identifiant externe incohérent")
	}
	if req.ServiceID != "" && req.ServiceID != "meet" {
		return errInvalid("service de compte incompatible")
	}
	if (req.TenantUID != "" && !safeLine(req.TenantUID, 256)) ||
		(req.PrincipalUID != "" && !safeLine(req.PrincipalUID, 256)) {
		return errInvalid("identité de compte invalide")
	}
	if req.JID != "" && !safeLine(req.JID, 512) {
		return errInvalid("identité XMPP invalide")
	}
	if req.Name != "" && !safeLine(req.Name, 256) {
		return errInvalid("nom de compte invalide")
	}
	if req.Email != "" && !safeLine(req.Email, 512) {
		return errInvalid("email de compte invalide")
	}
	account := Account{
		ExternalID:   externalID,
		TenantUID:    strings.TrimSpace(req.TenantUID),
		PrincipalUID: strings.TrimSpace(req.PrincipalUID),
		ServiceID:    strings.TrimSpace(req.ServiceID),
		Name:         strings.TrimSpace(req.Name),
		Email:        strings.TrimSpace(req.Email),
		JID:          strings.TrimSpace(req.JID),
		Groups:       normalizeStringSlice(req.Groups),
		Roles:        normalizeStringSlice(req.Roles),
		Disabled:     req.Disabled,
		UpdatedAt:    b.now(),
	}
	if account.Disabled {
		b.revokeRoomsForOwnerLocked(account.TenantUID, account.PrincipalUID)
	}
	b.state.Accounts[externalID] = account
	return b.saveStateLocked()
}

func (b *Backend) disableAccount(externalID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !safeLine(externalID, 512) {
		return errInvalid("identifiant de compte invalide")
	}
	account, ok := b.state.Accounts[externalID]
	if !ok {
		return nil
	}
	b.revokeRoomsForOwnerLocked(account.TenantUID, account.PrincipalUID)
	account.Disabled = true
	account.UpdatedAt = b.now()
	b.state.Accounts[externalID] = account
	return b.saveStateLocked()
}

func (b *Backend) deleteAccount(externalID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !safeLine(externalID, 512) {
		return errInvalid("identifiant de compte invalide")
	}
	account, ok := b.state.Accounts[externalID]
	if !ok {
		return nil
	}
	b.revokeRoomsForOwnerLocked(account.TenantUID, account.PrincipalUID)
	delete(b.state.Accounts, externalID)
	return b.saveStateLocked()
}

type policyRequest struct {
	UID               string    `json:"uid,omitempty"`
	Room              string    `json:"room"`
	TenantUID         string    `json:"tenantUid"`
	OwnerPrincipalUID string    `json:"ownerPrincipalUid"`
	Title             string    `json:"title"`
	Lobby             bool      `json:"lobby"`
	Password          string    `json:"password,omitempty"`
	RequiresPassword  bool      `json:"requiresPassword"`
	Moderator         bool      `json:"moderator"`
	MaxParticipants   int       `json:"maxParticipants"`
	ExpiresAt         time.Time `json:"expiresAt"`
}

func (b *Backend) putPolicy(room string, req policyRequest) (RoomPolicy, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !meetingRoomRE.MatchString(room) {
		return RoomPolicy{}, errInvalid("nom de salle invalide")
	}
	if req.Room != "" && req.Room != room {
		return RoomPolicy{}, errInvalid("salle incohérente")
	}
	if req.TenantUID != "" && !safeLine(req.TenantUID, 256) {
		return RoomPolicy{}, errInvalid("tenant de réunion invalide")
	}
	if req.OwnerPrincipalUID != "" && !safeLine(req.OwnerPrincipalUID, 256) {
		return RoomPolicy{}, errInvalid("propriétaire de réunion invalide")
	}
	if req.UID != "" && !safeLine(req.UID, 256) {
		return RoomPolicy{}, errInvalid("identifiant de réunion invalide")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || len(title) > 255 || !safeLine(title, 512) {
		return RoomPolicy{}, errInvalid("titre de réunion requis")
	}
	if !validRoomPassword(req.Password) {
		return RoomPolicy{}, errInvalid("mot de passe de réunion invalide")
	}
	maxParticipants := req.MaxParticipants
	if maxParticipants == 0 {
		maxParticipants = defaultMaxParticipants
	}
	if maxParticipants < 2 || maxParticipants > maxParticipantsLimit {
		return RoomPolicy{}, errInvalid("nombre de participants invalide")
	}
	now := b.now()
	if req.ExpiresAt.IsZero() || !req.ExpiresAt.After(now) {
		return RoomPolicy{}, errInvalid("expiration de réunion invalide")
	}
	if _, revoked := b.state.Revoked[room]; revoked {
		return RoomPolicy{}, errConflict("salle révoquée")
	}
	now = b.now()
	policy := RoomPolicy{
		Room:              room,
		UID:               strings.TrimSpace(req.UID),
		TenantUID:         strings.TrimSpace(req.TenantUID),
		OwnerPrincipalUID: strings.TrimSpace(req.OwnerPrincipalUID),
		Title:             title,
		Lobby:             req.Lobby,
		Password:          req.Password,
		RequiresPassword:  req.RequiresPassword || req.Password != "",
		Moderator:         req.Moderator,
		MaxParticipants:   maxParticipants,
		ExpiresAt:         req.ExpiresAt.UTC(),
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if existing, ok := b.state.Rooms[room]; ok {
		policy.CreatedAt = existing.CreatedAt
	}
	b.state.Rooms[room] = policy
	if err := b.saveStateLocked(); err != nil {
		return RoomPolicy{}, err
	}
	return policy, nil
}

func (b *Backend) clearLobbyRoomLocked(room string) {
	delete(b.lobbyRequests, room)
	delete(b.lobbyResolved, room)
	delete(b.lobbyActions, room)
}

func (b *Backend) revokeRoom(room string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !meetingRoomRE.MatchString(room) {
		return errInvalid("nom de salle invalide")
	}
	b.clearLobbyRoomLocked(room)
	if b.state.Revoked == nil {
		b.state.Revoked = map[string]time.Time{}
	}
	// Scrub the room password from the persisted policy while keeping the
	// revocation tombstone so an already-revoked room can never hand its
	// password back out to Prosody.
	if policy, ok := b.state.Rooms[room]; ok {
		policy.Password = ""
		policy.RequiresPassword = false
		b.state.Rooms[room] = policy
	}
	b.state.Revoked[room] = b.now()
	return b.saveStateLocked()
}

type roomState int

const (
	roomMissing roomState = iota
	roomActive
	roomExpired
	roomRevoked
)

func (b *Backend) roomStateLocked(room string) (RoomPolicy, roomState) {
	if _, revoked := b.state.Revoked[room]; revoked {
		return RoomPolicy{}, roomRevoked
	}
	policy, ok := b.state.Rooms[room]
	if !ok {
		return RoomPolicy{}, roomMissing
	}
	if !policy.ExpiresAt.After(b.now()) {
		return policy, roomExpired
	}
	return policy, roomActive
}

func formatJavaTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func parseRequestTime(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback.UTC()
	}
	for _, layout := range []string{"2006-01-02T15:04:05.000Z", time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC()
		}
	}
	return fallback.UTC()
}

type conferenceResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MailOwner    string `json:"mail_owner"`
	StartTime    string `json:"start_time"`
	Duration     int    `json:"duration"`
	MaxOccupants int    `json:"max_occupants,omitempty"`
	Lobby        bool   `json:"lobby"`
	Password     string `json:"password,omitempty"`
}

func (b *Backend) conferenceResponseLocked(policy RoomPolicy, startTime time.Time) conferenceResponse {
	now := b.now()
	if startTime.IsZero() || startTime.After(now) {
		startTime = now
	}
	return conferenceResponse{
		ID:           policy.Room,
		Name:         policy.Room,
		MailOwner:    "owner@" + policy.Room,
		StartTime:    formatJavaTime(startTime),
		Duration:     reservationDurationSeconds,
		MaxOccupants: policy.MaxParticipants,
		Lobby:        policy.Lobby,
		Password:     policy.Password,
	}
}

type checkPolicy struct {
	Password         string    `json:"password"`
	RequiresPassword bool      `json:"requiresPassword"`
	Lobby            bool      `json:"lobby"`
	MaxParticipants  int       `json:"maxParticipants"`
	ExpiresAt        time.Time `json:"expiresAt"`
	ExpiresAtEpoch   int64     `json:"expiresAtEpoch"`
}

type roomsCheckResponse struct {
	Revoked  []string               `json:"revoked"`
	Expired  []string               `json:"expired"`
	Missing  []string               `json:"missing"`
	Policies map[string]checkPolicy `json:"policies,omitempty"`
}

func (b *Backend) checkRooms(rooms []string) roomsCheckResponse {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := roomsCheckResponse{Revoked: []string{}, Expired: []string{}, Missing: []string{}, Policies: map[string]checkPolicy{}}
	seen := map[string]bool{}
	for _, raw := range rooms {
		room := strings.TrimSpace(raw)
		if room == "" || seen[room] {
			continue
		}
		seen[room] = true
		policy, status := b.roomStateLocked(room)
		switch status {
		case roomRevoked:
			out.Revoked = append(out.Revoked, room)
		case roomExpired:
			out.Expired = append(out.Expired, room)
		case roomMissing:
			out.Missing = append(out.Missing, room)
		case roomActive:
			out.Policies[room] = checkPolicy{
				Password:         policy.Password,
				RequiresPassword: policy.RequiresPassword,
				Lobby:            policy.Lobby,
				MaxParticipants:  policy.MaxParticipants,
				ExpiresAt:        policy.ExpiresAt,
				ExpiresAtEpoch:   policy.ExpiresAt.Unix(),
			}
		default:
			b.clearLobbyRoomLocked(room)
		}
	}
	sort.Strings(out.Revoked)
	sort.Strings(out.Expired)
	sort.Strings(out.Missing)
	return out
}

func sanitizeLobbyText(value string) string {
	value = strings.TrimSpace(value)
	if !safeLine(value, 255) {
		return ""
	}
	return value
}

// syncLobby replaces the authoritative waiting list with the latest Prosody
// observation and returns queued moderation actions to apply. Resolved
// requests stay hidden until the guest disappears from the reported lobby.
func (b *Backend) syncLobby(req lobbySyncRequest) lobbySyncResponse {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := lobbySyncResponse{Actions: map[string][]lobbyAction{}}
	newRequests := map[string]map[string]LobbyRequest{}
	newResolved := map[string]map[string]bool{}
	now := b.now()
	for rawRoom, reports := range req.Rooms {
		room := strings.TrimSpace(rawRoom)
		if !meetingRoomRE.MatchString(room) {
			continue
		}
		if _, status := b.roomStateLocked(room); status != roomActive {
			continue
		}
		reported := map[string]bool{}
		requests := map[string]LobbyRequest{}
		resolved := map[string]bool{}
		for _, report := range reports {
			id := strings.TrimSpace(report.ID)
			if !lobbyRequestIDRE.MatchString(id) || reported[id] {
				continue
			}
			reported[id] = true
			if b.lobbyResolved[room][id] {
				resolved[id] = true
				continue
			}
			existing, ok := b.lobbyRequests[room][id]
			if !ok {
				existing = LobbyRequest{ID: id, RequestID: id, RequestedAt: now}
			}
			existing.ID = id
			existing.RequestID = id
			existing.Name = sanitizeLobbyText(report.Name)
			existing.Nick = sanitizeLobbyText(report.Nick)
			if existing.Name == "" && existing.Nick == "" {
				existing.Nick = id
			}
			requests[id] = existing
		}
		if queued := b.lobbyActions[room]; len(queued) > 0 {
			ids := make([]string, 0, len(queued))
			for id := range queued {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				if !reported[id] {
					continue
				}
				if _, present := b.lobbyRequests[room][id]; !present && !b.lobbyResolved[room][id] {
					continue
				}
				out.Actions[room] = append(out.Actions[room], lobbyAction{RequestID: id, Action: queued[id]})
			}
		}
		if len(requests) > 0 {
			newRequests[room] = requests
		}
		if len(resolved) > 0 {
			newResolved[room] = resolved
		}
	}
	b.lobbyRequests = newRequests
	b.lobbyResolved = newResolved
	b.lobbyActions = map[string]map[string]string{}
	return out
}

func (b *Backend) activeRoomOrErrorLocked(room string) error {
	if !meetingRoomRE.MatchString(room) {
		return errNotFound("salle introuvable")
	}
	_, status := b.roomStateLocked(room)
	switch status {
	case roomRevoked:
		return errForbidden("salle révoquée")
	case roomExpired:
		return errForbidden("salle expirée")
	case roomMissing:
		return errNotFound("salle introuvable")
	default:
		return nil
	}
}

func (b *Backend) listLobby(room string) ([]LobbyRequest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.activeRoomOrErrorLocked(room); err != nil {
		return nil, err
	}
	requests := make([]LobbyRequest, 0, len(b.lobbyRequests[room]))
	for _, req := range b.lobbyRequests[room] {
		requests = append(requests, req)
	}
	sort.Slice(requests, func(i, j int) bool {
		if !requests[i].RequestedAt.Equal(requests[j].RequestedAt) {
			return requests[i].RequestedAt.Before(requests[j].RequestedAt)
		}
		return requests[i].ID < requests[j].ID
	})
	return requests, nil
}

func (b *Backend) queueLobbyAction(room, requestID, action string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.activeRoomOrErrorLocked(room); err != nil {
		return err
	}
	if !lobbyRequestIDRE.MatchString(requestID) {
		return errNotFound("demande de lobby introuvable")
	}
	if action != "approve" && action != "deny" {
		return errInvalid("action de lobby invalide")
	}
	if _, ok := b.lobbyRequests[room][requestID]; !ok {
		return errNotFound("demande de lobby introuvable")
	}
	if b.lobbyActions[room] == nil {
		b.lobbyActions[room] = map[string]string{}
	}
	if b.lobbyResolved[room] == nil {
		b.lobbyResolved[room] = map[string]bool{}
	}
	b.lobbyActions[room][requestID] = action
	b.lobbyResolved[room][requestID] = true
	delete(b.lobbyRequests[room], requestID)
	return nil
}

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

func errInvalid(msg string) error   { return apiError{status: http.StatusUnprocessableEntity, msg: msg} }
func errConflict(msg string) error  { return apiError{status: http.StatusConflict, msg: msg} }
func errForbidden(msg string) error { return apiError{status: http.StatusForbidden, msg: msg} }
func errNotFound(msg string) error  { return apiError{status: http.StatusNotFound, msg: msg} }

// Handler returns the authenticated HTTP API implementing the Meet backend
// contract under /api/v1 and the pod-local Prosody endpoints under /internal.
func (b *Backend) Handler() http.Handler {
	return http.HandlerFunc(b.serveHTTP)
}

func (b *Backend) authorized(r *http.Request, expected string) bool {
	if expected == "" {
		return false
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	token := strings.TrimSpace(header[len(prefix):])
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1
}

func decodeBody(r *http.Request, out any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return errors.New("corps vide")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}

func (b *Backend) serveHTTP(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.Trim(r.URL.EscapedPath(), "/")
	if rawPath == "" {
		writeError(w, http.StatusNotFound, "route introuvable")
		return
	}
	rawParts := strings.Split(rawPath, "/")
	parts := make([]string, len(rawParts))
	for i, part := range rawParts {
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded == "" {
			writeError(w, http.StatusNotFound, "route introuvable")
			return
		}
		parts[i] = decoded
	}
	if len(parts) >= 2 && parts[0] == "internal" && parts[1] == "jitsi" {
		if !b.authorized(r, b.cfg.InternalToken) {
			writeError(w, http.StatusUnauthorized, "authentification requise")
			return
		}
		b.serveInternal(w, r, parts[2:])
		return
	}
	if !b.authorized(r, b.cfg.Token) {
		writeError(w, http.StatusUnauthorized, "authentification requise")
		return
	}
	if len(parts) < 3 || parts[0] != "api" || parts[1] != "v1" {
		writeError(w, http.StatusNotFound, "route introuvable")
		return
	}
	path := parts[2:]
	switch {
	case len(path) == 1 && path[0] == "health":
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	case len(path) >= 2 && path[0] == "accounts":
		b.serveAccounts(w, r, path)
	case len(path) == 3 && path[0] == "rooms" && path[2] == "policy":
		if r.Method != http.MethodPut {
			methodNotAllowed(w)
			return
		}
		var req policyRequest
		if err := decodeBody(r, &req); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
			return
		}
		policy, err := b.putPolicy(path[1], req)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": policy.Room, "status": "ok"})
	case len(path) == 3 && path[0] == "rooms" && path[2] == "revoke":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		if err := b.revokeRoom(path[1]); err != nil {
			writeBackendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": path[1], "revoked": true})
	case len(path) == 3 && path[0] == "rooms" && path[2] == "lobby":
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		requests, err := b.listLobby(path[1])
		if err != nil {
			writeBackendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": path[1], "requests": requests})
	case len(path) == 5 && path[0] == "rooms" && path[2] == "lobby" && (path[4] == "approve" || path[4] == "deny"):
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		if err := b.queueLobbyAction(path[1], path[3], path[4]); err != nil {
			writeBackendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": path[1], "requestId": path[3], "action": path[4]})
	default:
		writeError(w, http.StatusNotFound, "route introuvable")
	}
}

func (b *Backend) serveAccounts(w http.ResponseWriter, r *http.Request, path []string) {
	if len(path) == 2 {
		switch r.Method {
		case http.MethodPut:
			var req accountRequest
			if err := decodeBody(r, &req); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
				return
			}
			if err := b.putAccount(path[1], req); err != nil {
				writeBackendError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			if err := b.deleteAccount(path[1]); err != nil {
				writeBackendError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			methodNotAllowed(w)
		}
		return
	}
	if len(path) == 3 && path[2] == "disable" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		if err := b.disableAccount(path[1]); err != nil {
			writeBackendError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, "route introuvable")
}

type conferenceRequest struct {
	Name      string `json:"name"`
	StartTime string `json:"start_time"`
	MailOwner string `json:"mail_owner"`
}

func parseConferenceRequest(r *http.Request) (conferenceRequest, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		return conferenceRequest{}, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var req conferenceRequest
		if err := json.Unmarshal(trimmed, &req); err != nil {
			return conferenceRequest{}, err
		}
		return req, nil
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		return conferenceRequest{}, err
	}
	return conferenceRequest{
		Name:      values.Get("name"),
		StartTime: values.Get("start_time"),
		MailOwner: values.Get("mail_owner"),
	}, nil
}

func (b *Backend) serveInternal(w http.ResponseWriter, r *http.Request, path []string) {
	switch {
	case len(path) == 1 && path[0] == "conference":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		req, err := parseConferenceRequest(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "requête conférence invalide")
			return
		}
		room := strings.TrimSpace(req.Name)
		if !meetingRoomRE.MatchString(room) {
			writeError(w, http.StatusNotFound, "salle introuvable")
			return
		}
		b.mu.Lock()
		policy, status := b.roomStateLocked(room)
		switch status {
		case roomRevoked:
			b.mu.Unlock()
			writeError(w, http.StatusForbidden, "salle révoquée")
			return
		case roomExpired:
			b.mu.Unlock()
			writeError(w, http.StatusForbidden, "salle expirée")
			return
		case roomMissing:
			b.mu.Unlock()
			writeError(w, http.StatusNotFound, "salle introuvable")
			return
		}
		start := parseRequestTime(req.StartTime, b.now())
		resp := b.conferenceResponseLocked(policy, start)
		b.mu.Unlock()
		if req.MailOwner != "" && safeLine(req.MailOwner, 512) {
			resp.MailOwner = req.MailOwner
		}
		writeJSON(w, http.StatusOK, resp)
	case len(path) == 2 && path[0] == "conference":
		room := path[1]
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		if !meetingRoomRE.MatchString(room) {
			writeError(w, http.StatusNotFound, "salle introuvable")
			return
		}
		b.mu.Lock()
		policy, status := b.roomStateLocked(room)
		switch status {
		case roomRevoked:
			b.mu.Unlock()
			writeError(w, http.StatusForbidden, "salle révoquée")
			return
		case roomExpired:
			b.mu.Unlock()
			writeError(w, http.StatusForbidden, "salle expirée")
			return
		case roomMissing:
			b.mu.Unlock()
			writeError(w, http.StatusNotFound, "salle introuvable")
			return
		}
		resp := b.conferenceResponseLocked(policy, b.now())
		b.mu.Unlock()
		writeJSON(w, http.StatusOK, resp)
	case len(path) == 2 && path[0] == "rooms" && path[1] == "check":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		var req struct {
			Rooms []string `json:"rooms"`
		}
		if err := decodeBody(r, &req); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
			return
		}
		if len(req.Rooms) > 1000 {
			writeError(w, http.StatusUnprocessableEntity, "trop de salles")
			return
		}
		writeJSON(w, http.StatusOK, b.checkRooms(req.Rooms))
	case len(path) == 2 && path[0] == "lobby" && path[1] == "sync":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		var req lobbySyncRequest
		if err := decodeBody(r, &req); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
			return
		}
		if len(req.Rooms) > 1000 {
			writeError(w, http.StatusUnprocessableEntity, "trop de salles")
			return
		}
		total := 0
		for _, reports := range req.Rooms {
			total += len(reports)
		}
		if total > 10000 {
			writeError(w, http.StatusUnprocessableEntity, "trop de demandes de lobby")
			return
		}
		writeJSON(w, http.StatusOK, b.syncLobby(req))
	default:
		writeError(w, http.StatusNotFound, "route introuvable")
	}
}

func writeBackendError(w http.ResponseWriter, err error) {
	var apiErr apiError
	if errors.As(err, &apiErr) {
		writeError(w, apiErr.status, apiErr.msg)
		return
	}
	writeError(w, http.StatusInternalServerError, "erreur interne du backend Meet")
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func methodNotAllowed(w http.ResponseWriter) {
	writeError(w, http.StatusMethodNotAllowed, "méthode non autorisée")
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("meetbackend: génération aléatoire impossible")
	}
	return fmt.Sprintf("%x", buf), nil
}

// Cleanup is a no-op hook kept for symmetry with the VPN backend: expired and
// revoked rooms are evaluated on each access and check request.
func (b *Backend) Cleanup(context.Context) error { return nil }
