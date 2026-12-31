package sharedservices

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	DefaultMeetAudience              = "jitsi"
	DefaultMeetIssuer                = "minicloud"
	DefaultMeetDomain                = "meet.minicloud"
	DefaultMeetDuration              = 60 * time.Minute
	MinMeetDuration                  = 5 * time.Minute
	MaxMeetDuration                  = 480 * time.Minute
	DefaultMaxParticipants           = 100
	MaxHomelabParticipants           = 100
	MeetingCapabilityLobbyModeration = "lobbyModeration"
)

var (
	meetingRoomRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{2,127}$`)
	lobbyRequestIDRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	// ErrLobbyModerationUnavailable is returned when an external Meet backend
	// does not expose the native lobby moderation API.
	ErrLobbyModerationUnavailable = errors.New("meet: modération lobby indisponible")
)

// MeetingLobbyRequest is one participant waiting in the native Jitsi lobby.
// It intentionally excludes JIDs and any secret material.
type MeetingLobbyRequest struct {
	ID          string    `json:"id"`
	RequestID   string    `json:"requestId,omitempty"`
	Name        string    `json:"name,omitempty"`
	Nick        string    `json:"nick,omitempty"`
	RequestedAt time.Time `json:"requestedAt"`
}

// MeetingLobbyAdapter is the optional capability implemented by Meet backends
// that support native lobby moderation.
type MeetingLobbyAdapter interface {
	ListLobby(ctx context.Context, room string) ([]MeetingLobbyRequest, error)
	ApproveLobby(ctx context.Context, room, requestID string) error
	DenyLobby(ctx context.Context, room, requestID string) error
}

// MeetConfig configures the MiniCloud Meet adapter (internal Jitsi Meet
// backend). JWTSecret is the Prosody/Jitsi HS256 application secret and must
// only come from Key Vault or an injected secret source.
type MeetConfig struct {
	HTTP HTTPOptions

	Audience  string // "aud" claim; default "jitsi"
	Issuer    string // "iss" claim; default "minicloud"
	Domain    string // "sub" claim and default public host
	JWTSecret string

	PublicURL              string
	DefaultMaxParticipants int
	MaxParticipantsLimit   int
	DefaultDuration        time.Duration
	MaxDuration            time.Duration
	Clock                  func() time.Time
}

// MeetAdapter implements account provisioning plus meeting room policy, JWT
// issuance, verification and revocation.
//
// Account endpoints:
//
//	PUT    /accounts/{externalID}
//	POST   /accounts/{externalID}/disable
//	DELETE /accounts/{externalID}
//	GET    /health
//
// Meeting endpoints:
//
//	PUT  /rooms/{room}/policy   configure lobby/password/quota/expiration
//	POST /rooms/{room}/revoke   revoke the room and its tokens
type MeetAdapter struct {
	svc        *httpService
	audience   string
	issuer     string
	domain     string
	jwtSecret  string
	publicURL  string
	defaultMP  int
	maxMP      int
	defaultTTL time.Duration
	maxTTL     time.Duration
	now        func() time.Time

	mu            sync.Mutex
	revokedRooms  map[string]struct{}
	revokedTokens map[string]struct{}
}

func NewMeetAdapter(cfg MeetConfig) (*MeetAdapter, error) {
	if strings.TrimSpace(cfg.JWTSecret) == "" {
		return nil, errors.New("meet: secret JWT Jitsi requis")
	}
	svc, err := newHTTPService(ServiceMeet, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	audience := strings.TrimSpace(cfg.Audience)
	if audience == "" {
		audience = DefaultMeetAudience
	}
	issuer := strings.TrimSpace(cfg.Issuer)
	if issuer == "" {
		issuer = DefaultMeetIssuer
	}
	domain := strings.ToLower(strings.TrimSpace(cfg.Domain))
	if domain == "" {
		domain = DefaultMeetDomain
	}
	if !safeLine(audience, 256) || !safeLine(issuer, 256) || !safeLine(domain, 253) {
		return nil, errors.New("meet: configuration JWT invalide")
	}
	publicURL := strings.TrimSpace(cfg.PublicURL)
	if publicURL == "" {
		publicURL = "https://" + domain
	}
	parsed, err := url.Parse(publicURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("meet: URL publique invalide")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	publicURL = strings.TrimRight(parsed.String(), "/")
	defaultMP := cfg.DefaultMaxParticipants
	if defaultMP == 0 {
		defaultMP = DefaultMaxParticipants
	}
	maxMP := cfg.MaxParticipantsLimit
	if maxMP == 0 {
		maxMP = MaxHomelabParticipants
	}
	if defaultMP < 2 || maxMP < 2 || defaultMP > maxMP || maxMP > 1000 {
		return nil, errors.New("meet: limite de participants invalide")
	}
	defaultTTL := cfg.DefaultDuration
	if defaultTTL == 0 {
		defaultTTL = DefaultMeetDuration
	}
	maxTTL := cfg.MaxDuration
	if maxTTL == 0 {
		maxTTL = MaxMeetDuration
	}
	if defaultTTL < MinMeetDuration || maxTTL < defaultTTL || maxTTL > MaxMeetDuration {
		return nil, errors.New("meet: durée de réunion invalide")
	}
	now := cfg.Clock
	if now == nil {
		now = time.Now
	}
	return &MeetAdapter{
		svc:           svc,
		audience:      audience,
		issuer:        issuer,
		domain:        domain,
		jwtSecret:     cfg.JWTSecret,
		publicURL:     publicURL,
		defaultMP:     defaultMP,
		maxMP:         maxMP,
		defaultTTL:    defaultTTL,
		maxTTL:        maxTTL,
		now:           func() time.Time { return now().UTC() },
		revokedRooms:  make(map[string]struct{}),
		revokedTokens: make(map[string]struct{}),
	}, nil
}

func (a *MeetAdapter) ServiceID() string { return ServiceMeet }

// PublicURL returns the configured public Meet base URL without trailing slash.
func (a *MeetAdapter) PublicURL() string {
	if a == nil {
		return ""
	}
	return a.publicURL
}

// MaxParticipantsLimit returns the enforceable per-room participant cap of
// this adapter (MINICLOUD_MEET_MAX_PARTICIPANTS, default 100).
func (a *MeetAdapter) MaxParticipantsLimit() int {
	if a == nil {
		return 0
	}
	return a.maxMP
}

// JitsiUser is the "context.user" JWT claim consumed by Jitsi Prosody.
type JitsiUser struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Email     string `json:"email,omitempty"`
	Moderator bool   `json:"moderator,omitempty"`
}

// JitsiContext is the JWT context claim.
type JitsiContext struct {
	User *JitsiUser `json:"user,omitempty"`
}

// JitsiClaims is the Jitsi Meet JWT payload.
type JitsiClaims struct {
	Audience string       `json:"aud"`
	Issuer   string       `json:"iss"`
	Subject  string       `json:"sub"`
	Room     string       `json:"room"`
	Exp      int64        `json:"exp"`
	Nbf      int64        `json:"nbf,omitempty"`
	Iat      int64        `json:"iat,omitempty"`
	JTI      string       `json:"jti,omitempty"`
	Context  JitsiContext `json:"context"`
}

// JitsiJWTConfig configures HS256 Jitsi token signing and verification.
type JitsiJWTConfig struct {
	Secret   string
	Audience string
	Issuer   string
	Subject  string
}

// JitsiTokenRequest describes a token to issue for one room and user.
type JitsiTokenRequest struct {
	Room         string
	ExpiresAt    time.Time
	PrincipalUID string
	Name         string
	Email        string
	Moderator    bool
}

type jitsiJWTHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

// SignJitsiJWT creates an HS256 JWT with aud/iss/sub/room/exp/context.user.
// Errors never include the signing secret or generated token.
func SignJitsiJWT(cfg JitsiJWTConfig, now time.Time, req JitsiTokenRequest) (string, JitsiClaims, error) {
	if strings.TrimSpace(cfg.Secret) == "" {
		return "", JitsiClaims{}, errors.New("secret JWT Jitsi requis")
	}
	room := strings.TrimSpace(req.Room)
	if room == "" || !safeLine(room, 128) {
		return "", JitsiClaims{}, errors.New("salle Jitsi invalide")
	}
	now = now.UTC()
	if req.ExpiresAt.IsZero() || !req.ExpiresAt.After(now) {
		return "", JitsiClaims{}, errors.New("expiration du jeton Jitsi invalide")
	}
	audience := strings.TrimSpace(cfg.Audience)
	if audience == "" {
		audience = DefaultMeetAudience
	}
	issuer := strings.TrimSpace(cfg.Issuer)
	if issuer == "" {
		issuer = DefaultMeetIssuer
	}
	subject := strings.ToLower(strings.TrimSpace(cfg.Subject))
	if subject == "" {
		return "", JitsiClaims{}, errors.New("domaine Jitsi requis")
	}
	jti, err := randomHex(16)
	if err != nil {
		return "", JitsiClaims{}, errors.New("génération du jeton Jitsi impossible")
	}
	claims := JitsiClaims{
		Audience: audience,
		Issuer:   issuer,
		Subject:  subject,
		Room:     room,
		Exp:      req.ExpiresAt.UTC().Unix(),
		Nbf:      now.Unix(),
		Iat:      now.Unix(),
		JTI:      jti,
		Context: JitsiContext{User: &JitsiUser{
			ID:        strings.TrimSpace(req.PrincipalUID),
			Name:      strings.TrimSpace(req.Name),
			Email:     strings.TrimSpace(req.Email),
			Moderator: req.Moderator,
		}},
	}
	headerRaw, err := json.Marshal(jitsiJWTHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", JitsiClaims{}, errors.New("génération du jeton Jitsi impossible")
	}
	payloadRaw, err := json.Marshal(claims)
	if err != nil {
		return "", JitsiClaims{}, errors.New("génération du jeton Jitsi impossible")
	}
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerRaw) + "." + enc.EncodeToString(payloadRaw)
	mac := hmac.New(sha256.New, []byte(cfg.Secret))
	_, _ = mac.Write([]byte(signingInput))
	signature := enc.EncodeToString(mac.Sum(nil))
	return signingInput + "." + signature, claims, nil
}

// VerifyJitsiJWT validates the HS256 signature, claims and expiration.
func VerifyJitsiJWT(cfg JitsiJWTConfig, now time.Time, raw string) (JitsiClaims, error) {
	if strings.TrimSpace(cfg.Secret) == "" {
		return JitsiClaims{}, errors.New("secret JWT Jitsi requis")
	}
	parts := strings.Split(strings.TrimSpace(raw), ".")
	if len(parts) != 3 {
		return JitsiClaims{}, fmt.Errorf("%w: format", ErrTokenInvalid)
	}
	enc := base64.RawURLEncoding
	headerRaw, err := enc.DecodeString(parts[0])
	if err != nil {
		return JitsiClaims{}, fmt.Errorf("%w: en-tête", ErrTokenInvalid)
	}
	var header jitsiJWTHeader
	if err := json.Unmarshal(headerRaw, &header); err != nil || header.Alg != "HS256" {
		return JitsiClaims{}, fmt.Errorf("%w: algorithme", ErrTokenInvalid)
	}
	sig, err := enc.DecodeString(parts[2])
	if err != nil {
		return JitsiClaims{}, fmt.Errorf("%w: signature", ErrTokenInvalid)
	}
	mac := hmac.New(sha256.New, []byte(cfg.Secret))
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return JitsiClaims{}, fmt.Errorf("%w: signature", ErrTokenInvalid)
	}
	payloadRaw, err := enc.DecodeString(parts[1])
	if err != nil {
		return JitsiClaims{}, fmt.Errorf("%w: charges", ErrTokenInvalid)
	}
	var claims JitsiClaims
	if err := json.Unmarshal(payloadRaw, &claims); err != nil {
		return JitsiClaims{}, fmt.Errorf("%w: charges", ErrTokenInvalid)
	}
	now = now.UTC()
	if claims.Exp == 0 || now.Unix() >= claims.Exp {
		return JitsiClaims{}, ErrTokenExpired
	}
	if claims.Nbf != 0 && now.Unix() < claims.Nbf {
		return JitsiClaims{}, fmt.Errorf("%w: pas encore valide", ErrTokenInvalid)
	}
	if audience := strings.TrimSpace(cfg.Audience); audience != "" && claims.Audience != audience {
		return JitsiClaims{}, fmt.Errorf("%w: audience", ErrTokenInvalid)
	}
	if issuer := strings.TrimSpace(cfg.Issuer); issuer != "" && claims.Issuer != issuer {
		return JitsiClaims{}, fmt.Errorf("%w: émetteur", ErrTokenInvalid)
	}
	if subject := strings.ToLower(strings.TrimSpace(cfg.Subject)); subject != "" && claims.Subject != subject {
		return JitsiClaims{}, fmt.Errorf("%w: sujet", ErrTokenInvalid)
	}
	return claims, nil
}

func (a *MeetAdapter) jwtConfig() JitsiJWTConfig {
	return JitsiJWTConfig{
		Secret:   a.jwtSecret,
		Audience: a.audience,
		Issuer:   a.issuer,
		Subject:  a.domain,
	}
}

// IssueMeetingJWT signs a moderator token for a room and user. A revoked room
// cannot receive new tokens.
func (a *MeetAdapter) IssueMeetingJWT(req JitsiTokenRequest) (string, JitsiClaims, error) {
	a.mu.Lock()
	_, roomRevoked := a.revokedRooms[strings.TrimSpace(req.Room)]
	a.mu.Unlock()
	if roomRevoked {
		return "", JitsiClaims{}, ErrTokenRevoked
	}
	token, claims, err := SignJitsiJWT(a.jwtConfig(), a.now(), req)
	if err != nil {
		return "", JitsiClaims{}, err
	}
	return token, claims, nil
}

// VerifyMeetingJWT checks signature, claims, expiration and local revocation.
func (a *MeetAdapter) VerifyMeetingJWT(raw string) (JitsiClaims, error) {
	claims, err := VerifyJitsiJWT(a.jwtConfig(), a.now(), raw)
	if err != nil {
		return JitsiClaims{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.revokedRooms[claims.Room]; ok {
		return JitsiClaims{}, ErrTokenRevoked
	}
	if claims.JTI != "" {
		if _, ok := a.revokedTokens[claims.JTI]; ok {
			return JitsiClaims{}, ErrTokenRevoked
		}
	}
	return claims, nil
}

// RevokeToken revokes one JWT identifier locally; the token then fails
// verification even if it has not reached its exp claim.
func (a *MeetAdapter) RevokeToken(jti string) error {
	jti = strings.TrimSpace(jti)
	if jti == "" || !safeLine(jti, 256) {
		return errors.New("identifiant de jeton invalide")
	}
	a.mu.Lock()
	a.revokedTokens[jti] = struct{}{}
	a.mu.Unlock()
	return nil
}

// MeetingRequest is the input for creating a Jitsi room.
type MeetingRequest struct {
	UID               string
	TenantUID         string
	OwnerPrincipalUID string
	OwnerName         string
	OwnerEmail        string
	OwnerDisabled     bool
	Title             string
	Room              string
	Lobby             *bool
	Password          string
	ExpiresInMinutes  int
	ExpiresAt         time.Time
	MaxParticipants   int
	JoinBaseURL       string
}

// MeetingAccess describes a created room. The moderator JWT is tagged json:"-"
// and redacted from fmt/slog output; JoinURL is the shareable guest link.
type MeetingAccess struct {
	Room            string    `json:"room"`
	JoinURL         string    `json:"joinUrl"`
	ExpiresAt       time.Time `json:"expiresAt"`
	Lobby           bool      `json:"lobby"`
	HasPassword     bool      `json:"hasPassword"`
	Moderator       bool      `json:"moderator"`
	MaxParticipants int       `json:"maxParticipants"`
	JTI             string    `json:"jti,omitempty"`
	ModeratorJWT    string    `json:"-"`
	ModeratorURL    string    `json:"-"`
}

func (m MeetingAccess) String() string {
	return fmt.Sprintf("MeetingAccess{Room:%s, JoinURL:%s, ExpiresAt:%s, Lobby:%t, HasPassword:%t, MaxParticipants:%d, ModeratorJWT:[redacted]}",
		m.Room, m.JoinURL, m.ExpiresAt.Format(time.RFC3339), m.Lobby, m.HasPassword, m.MaxParticipants)
}

func (m MeetingAccess) GoString() string { return m.String() }

func (m MeetingAccess) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("room", m.Room),
		slog.String("joinUrl", m.JoinURL),
		slog.Bool("lobby", m.Lobby),
		slog.Bool("hasPassword", m.HasPassword),
		slog.Int("maxParticipants", m.MaxParticipants),
		slog.String("moderatorJwt", "[redacted]"),
	)
}

type meetPolicyPayload struct {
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

// CreateMeeting configures room policy on the Jitsi backend and returns the
// shareable guest link plus a moderator JWT. Only authenticated active users
// should reach this method; OwnerDisabled is defensively rejected here too.
func (a *MeetAdapter) CreateMeeting(ctx context.Context, req MeetingRequest) (MeetingAccess, error) {
	if strings.TrimSpace(req.TenantUID) == "" || strings.TrimSpace(req.OwnerPrincipalUID) == "" {
		return MeetingAccess{}, errors.New("utilisateur authentifié requis pour créer une réunion")
	}
	if !safeLine(req.TenantUID, 256) || !safeLine(req.OwnerPrincipalUID, 256) {
		return MeetingAccess{}, errors.New("identité utilisateur invalide")
	}
	if req.OwnerDisabled {
		return MeetingAccess{}, errors.New("utilisateur désactivé")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || len(title) > 255 || !safeLine(title, 512) {
		return MeetingAccess{}, errors.New("titre de réunion requis")
	}
	room := strings.TrimSpace(req.Room)
	if room == "" {
		random, err := randomHex(6)
		if err != nil {
			return MeetingAccess{}, errors.New("génération de salle impossible")
		}
		room = "mc-" + random
	}
	if !meetingRoomRE.MatchString(room) {
		return MeetingAccess{}, errors.New("nom de salle invalide")
	}
	now := a.now()
	expiresAt := a.resolveExpiry(now, req)
	if !expiresAt.After(now) || expiresAt.Sub(now) < MinMeetDuration || expiresAt.Sub(now) > a.maxTTL {
		return MeetingAccess{}, fmt.Errorf("durée de réunion entre %d et %d minutes", int(MinMeetDuration.Minutes()), int(a.maxTTL.Minutes()))
	}
	lobby := true
	if req.Lobby != nil {
		lobby = *req.Lobby
	}
	password := req.Password
	if strings.TrimSpace(password) == "" {
		password = ""
	}
	if len(password) > 256 {
		return MeetingAccess{}, errors.New("mot de passe de réunion invalide")
	}
	maxParticipants := req.MaxParticipants
	if maxParticipants == 0 {
		maxParticipants = a.defaultMP
	}
	if maxParticipants < 2 {
		return MeetingAccess{}, errors.New("nombre de participants invalide")
	}
	if maxParticipants > a.maxMP {
		return MeetingAccess{}, fmt.Errorf("quota de participants dépassé (maximum %d)", a.maxMP)
	}
	policy := meetPolicyPayload{
		UID:               strings.TrimSpace(req.UID),
		Room:              room,
		TenantUID:         strings.TrimSpace(req.TenantUID),
		OwnerPrincipalUID: strings.TrimSpace(req.OwnerPrincipalUID),
		Title:             title,
		Lobby:             lobby,
		Password:          password,
		RequiresPassword:  password != "",
		Moderator:         true,
		MaxParticipants:   maxParticipants,
		ExpiresAt:         expiresAt,
	}
	if err := a.svc.doJSON(ctx, http.MethodPut, "/rooms/"+url.PathEscape(room)+"/policy", policy, nil); err != nil {
		return MeetingAccess{}, err
	}
	token, claims, err := a.IssueMeetingJWT(JitsiTokenRequest{
		Room:         room,
		ExpiresAt:    expiresAt,
		PrincipalUID: strings.TrimSpace(req.OwnerPrincipalUID),
		Name:         req.OwnerName,
		Email:        req.OwnerEmail,
		Moderator:    true,
	})
	if err != nil {
		return MeetingAccess{}, err
	}
	baseURL := a.publicURL
	if candidate := strings.TrimSpace(req.JoinBaseURL); candidate != "" {
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return MeetingAccess{}, errors.New("URL de réunion invalide")
		}
		parsed.Path = strings.TrimRight(parsed.Path, "/")
		baseURL = strings.TrimRight(parsed.String(), "/")
	}
	joinURL := baseURL + "/" + url.PathEscape(room)
	// The moderator JWT travels in the URL fragment so it is never sent to the
	// server, logged by intermediaries or captured in referer headers. Jitsi
	// reads it from the fragment; legacy `?jwt=` links remain accepted by the
	// Jitsi deployment until those tokens expire.
	moderatorURL := joinURL + "#jwt=" + url.QueryEscape(token)
	return MeetingAccess{
		Room:            room,
		JoinURL:         joinURL,
		ExpiresAt:       expiresAt,
		Lobby:           lobby,
		HasPassword:     password != "",
		Moderator:       true,
		MaxParticipants: maxParticipants,
		JTI:             claims.JTI,
		ModeratorJWT:    token,
		ModeratorURL:    moderatorURL,
	}, nil
}

func (a *MeetAdapter) resolveExpiry(now time.Time, req MeetingRequest) time.Time {
	if !req.ExpiresAt.IsZero() {
		return req.ExpiresAt.UTC()
	}
	minutes := req.ExpiresInMinutes
	if minutes == 0 {
		return now.Add(a.defaultTTL)
	}
	return now.Add(time.Duration(minutes) * time.Minute)
}

// ListLobby returns the pending native lobby requests for a room. External
// backends without the lobby moderation endpoints report
// ErrLobbyModerationUnavailable so callers can present an honest fallback.
func (a *MeetAdapter) ListLobby(ctx context.Context, room string) ([]MeetingLobbyRequest, error) {
	room = strings.TrimSpace(room)
	if !meetingRoomRE.MatchString(room) {
		return nil, errors.New("nom de salle invalide")
	}
	var out struct {
		Requests []MeetingLobbyRequest `json:"requests"`
	}
	err := a.svc.doJSON(ctx, http.MethodGet, "/rooms/"+url.PathEscape(room)+"/lobby", nil, &out)
	if err != nil {
		if isHTTPStatus(err, http.StatusNotFound) || isHTTPStatus(err, http.StatusMethodNotAllowed) || isHTTPStatus(err, http.StatusNotImplemented) {
			return nil, ErrLobbyModerationUnavailable
		}
		return nil, err
	}
	if out.Requests == nil {
		out.Requests = []MeetingLobbyRequest{}
	}
	return out.Requests, nil
}

func (a *MeetAdapter) lobbyAction(ctx context.Context, room, requestID, action string) error {
	room = strings.TrimSpace(room)
	requestID = strings.TrimSpace(requestID)
	if !meetingRoomRE.MatchString(room) {
		return errors.New("nom de salle invalide")
	}
	if !lobbyRequestIDRE.MatchString(requestID) {
		return errors.New("demande de lobby invalide")
	}
	err := a.svc.doJSON(ctx, http.MethodPost, "/rooms/"+url.PathEscape(room)+"/lobby/"+url.PathEscape(requestID)+"/"+action, nil, nil)
	if isHTTPStatus(err, http.StatusMethodNotAllowed) || isHTTPStatus(err, http.StatusNotImplemented) {
		return ErrLobbyModerationUnavailable
	}
	if isHTTPStatus(err, http.StatusNotFound) {
		// A 404 on the action route can mean either a disappeared request or an
		// external backend without the lobby API. Probe the collection route to
		// keep the honest unavailable fallback without hiding real 404s.
		if _, listErr := a.ListLobby(ctx, room); errors.Is(listErr, ErrLobbyModerationUnavailable) {
			return ErrLobbyModerationUnavailable
		}
	}
	return err
}

// ApproveLobby admits one waiting participant into the main room.
func (a *MeetAdapter) ApproveLobby(ctx context.Context, room, requestID string) error {
	return a.lobbyAction(ctx, room, requestID, "approve")
}

// DenyLobby rejects one waiting participant from the native lobby.
func (a *MeetAdapter) DenyLobby(ctx context.Context, room, requestID string) error {
	return a.lobbyAction(ctx, room, requestID, "deny")
}

// RevokeMeeting revokes the room locally and on the Jitsi backend. Local
// revocation happens first so already-issued tokens stop verifying even if the
// backend call fails.
func (a *MeetAdapter) RevokeMeeting(ctx context.Context, room string) error {
	room = strings.TrimSpace(room)
	if !meetingRoomRE.MatchString(room) {
		return errors.New("nom de salle invalide")
	}
	a.mu.Lock()
	a.revokedRooms[room] = struct{}{}
	a.mu.Unlock()
	return a.svc.doJSON(ctx, http.MethodPost, "/rooms/"+url.PathEscape(room)+"/revoke", nil, nil)
}

type meetAccountPayload struct {
	accountPayload
	JID string `json:"jid"`
}

func (a *MeetAdapter) payload(account Account, disabled bool) meetAccountPayload {
	ext := strings.TrimSpace(account.ExternalID)
	jid := ext
	if !strings.Contains(jid, "@") {
		jid = ext + "@" + a.domain
	}
	return meetAccountPayload{
		accountPayload: baseAccountPayload(ServiceMeet, account, disabled),
		JID:            jid,
	}
}

func (a *MeetAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceMeet, account); err != nil {
		return err
	}
	return a.svc.ensureAccount(ctx, strings.TrimSpace(account.ExternalID), a.payload(account, accountIsDisabled(account)))
}

func (a *MeetAdapter) Update(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceMeet, account); err != nil {
		return err
	}
	return a.svc.updateAccount(ctx, strings.TrimSpace(account.ExternalID), a.payload(account, accountIsDisabled(account)))
}

func (a *MeetAdapter) Disable(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceMeet, account); err != nil {
		return err
	}
	return a.svc.disableAccount(ctx, strings.TrimSpace(account.ExternalID))
}

func (a *MeetAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceMeet, account); err != nil {
		return err
	}
	return a.svc.deleteAccount(ctx, strings.TrimSpace(account.ExternalID))
}

func (a *MeetAdapter) Reconcile(ctx context.Context) error {
	return a.svc.reconcile(ctx)
}

func randomHex(chars int) (string, error) {
	if chars <= 0 {
		return "", errors.New("taille aléatoire invalide")
	}
	buf := make([]byte, chars/2+1)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf)[:chars], nil
}
