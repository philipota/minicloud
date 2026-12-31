// Package chatbackend implements the MiniCloud Chat account backend backed by
// the official Snikket stack (Snikket Server/Prosody admin API + Snikket web
// portal). It maps opaque control-plane external identifiers to stable
// canonical XMPP JIDs and drives the official invitation/registration APIs for
// provisioning, disabling, deletion and application credential rotation.
package chatbackend

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/chatjid"
)

const (
	defaultListenAddr = "127.0.0.1:18094"
	defaultStateFile  = "state.json"
	defaultAdminUser  = "minicloud-admin"
	defaultProsodyURL = "http://127.0.0.1:5280"
	defaultProsodyctl = "prosodyctl"
	// DefaultClientPort is the public XMPP direct-TLS port (XEP-0368) exposed
	// by Corvus for Snikket Android and standard XMPP clients.
	DefaultClientPort = 5223
)

// Config configures the Chat backend HTTP service.
type Config struct {
	ListenAddr     string
	Token          string
	SSOToken       string
	ProsodyURL     string
	AdminUsername  string
	AdminPassword  string
	ProsodyctlPath string
	DataDir        string
	StateFile      string
	Domain         string
	PublicURL      string
	PortalURL      string
	WebSocketURL   string
	BOSHURL        string
	ClientPort     int
	Runner         CommandRunner
	Clock          func() time.Time
}

// Account is the non-sensitive persisted Chat account metadata. XMPP password
// hashes remain inside Snikket/Prosody storage; no user password is persisted
// by MiniCloud.
type Account struct {
	ExternalID      string    `json:"externalId"`
	JID             string    `json:"jid"`
	Localpart       string    `json:"localpart"`
	Domain          string    `json:"domain"`
	TenantUID       string    `json:"tenantUid,omitempty"`
	PrincipalUID    string    `json:"principalUid,omitempty"`
	Name            string    `json:"name,omitempty"`
	Email           string    `json:"email,omitempty"`
	Groups          []string  `json:"groups"`
	Roles           []string  `json:"roles"`
	SnikketGroupIDs []string  `json:"snikketGroupIds,omitempty"`
	IsAdmin         bool      `json:"isAdmin"`
	Disabled        bool      `json:"disabled"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
	CredentialAt    time.Time `json:"credentialUpdatedAt,omitempty"`
}

type stateData struct {
	Accounts map[string]Account `json:"accounts"`
}

// Credential is the one-time application credential response returned by the
// credential endpoint and the control-plane Chat credential route.
type Credential struct {
	JID          string    `json:"jid"`
	Username     string    `json:"username"`
	Localpart    string    `json:"localpart"`
	Domain       string    `json:"domain"`
	Server       string    `json:"server"`
	ClientPort   int       `json:"clientPort"`
	DirectTLS    bool      `json:"directTls"`
	Password     string    `json:"password"`
	PortalURL    string    `json:"portalUrl"`
	WebSocketURL string    `json:"websocketUrl"`
	BOSHURL      string    `json:"boshUrl"`
	WebURL       string    `json:"webUrl,omitempty"`
	IssuedAt     time.Time `json:"issuedAt"`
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
	Disabled     bool     `json:"disabled"`
	JID          string   `json:"jid"`
}

// Backend owns the persisted account metadata and drives Snikket through its
// loopback Prosody HTTP APIs.
type Backend struct {
	cfg     Config
	mu      sync.Mutex
	state   stateData
	now     func() time.Time
	snikket *snikketClient
}

// New validates cfg and loads (or initialises) the state file.
func New(cfg Config) (*Backend, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("chatbackend: token bearer requis")
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = defaultListenAddr
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = "/data"
	}
	if cfg.StateFile == "" {
		cfg.StateFile = filepath.Join(cfg.DataDir, defaultStateFile)
	}
	if strings.TrimSpace(cfg.Domain) == "" {
		cfg.Domain = chatjid.DefaultDomain
	}
	domain, err := chatjid.NormalizeDomain(cfg.Domain)
	if err != nil {
		return nil, err
	}
	cfg.Domain = domain
	publicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if publicURL == "" {
		publicURL = "https://" + domain
	}
	if !strings.HasPrefix(publicURL, "https://") && !strings.HasPrefix(publicURL, "http://") {
		return nil, errors.New("chatbackend: URL publique invalide")
	}
	if !safeLine(publicURL, 512) {
		return nil, errors.New("chatbackend: URL publique invalide")
	}
	cfg.PublicURL = publicURL
	portalURL := strings.TrimRight(strings.TrimSpace(cfg.PortalURL), "/")
	if portalURL == "" {
		portalURL = publicURL
	}
	if !strings.HasPrefix(portalURL, "https://") && !strings.HasPrefix(portalURL, "http://") {
		return nil, errors.New("chatbackend: URL portail invalide")
	}
	cfg.PortalURL = portalURL
	wsBase := publicURL
	switch {
	case strings.HasPrefix(wsBase, "https://"):
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	case strings.HasPrefix(wsBase, "http://"):
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}
	if strings.TrimSpace(cfg.WebSocketURL) == "" {
		cfg.WebSocketURL = wsBase + "/xmpp-websocket"
	}
	if strings.TrimSpace(cfg.BOSHURL) == "" {
		cfg.BOSHURL = publicURL + "/http-bind"
	}
	if cfg.ClientPort == 0 {
		cfg.ClientPort = DefaultClientPort
	}
	if cfg.ClientPort < 1 || cfg.ClientPort > 65535 {
		return nil, errors.New("chatbackend: port client XMPP invalide")
	}
	if strings.TrimSpace(cfg.AdminUsername) == "" {
		cfg.AdminUsername = defaultAdminUser
	}
	if strings.TrimSpace(cfg.ProsodyURL) == "" {
		cfg.ProsodyURL = defaultProsodyURL
	}
	if strings.TrimSpace(cfg.ProsodyctlPath) == "" {
		cfg.ProsodyctlPath = defaultProsodyctl
	}
	now := cfg.Clock
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("chatbackend: création du répertoire de données: %w", err)
	}
	if err := os.Chmod(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("chatbackend: permissions du répertoire de données: %w", err)
	}
	snikket, err := newSnikketClient(cfg)
	if err != nil {
		return nil, err
	}
	b := &Backend{cfg: cfg, now: func() time.Time { return now().UTC() }, state: stateData{Accounts: map[string]Account{}}, snikket: snikket}
	if err := b.loadState(); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *Backend) loadState() error {
	raw, err := os.ReadFile(b.cfg.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("chatbackend: lecture état: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var state stateData
	if err := json.Unmarshal(raw, &state); err != nil {
		return errors.New("chatbackend: état invalide")
	}
	if state.Accounts == nil {
		state.Accounts = map[string]Account{}
	}
	for key, account := range state.Accounts {
		if account.ExternalID == "" {
			account.ExternalID = key
		}
		if account.JID == "" || account.Localpart == "" || account.Domain == "" {
			jid, err := chatjid.CanonicalJID(account.ExternalID, b.cfg.Domain)
			if err != nil {
				return errors.New("chatbackend: compte persisté invalide")
			}
			account.JID = jid
			account.Domain = b.cfg.Domain
			account.Localpart, _, _ = strings.Cut(jid, "@")
		}
		if account.Groups == nil {
			account.Groups = []string{}
		}
		if account.Roles == nil {
			account.Roles = []string{}
		}
		state.Accounts[key] = account
	}
	b.state = state
	return nil
}

func (b *Backend) saveStateLocked() error {
	raw, err := json.MarshalIndent(b.state, "", "  ")
	if err != nil {
		return errors.New("chatbackend: sérialisation état impossible")
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(b.cfg.StateFile), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(b.cfg.StateFile), ".chat-state-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, b.cfg.StateFile); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func validateStringList(values []string, max int) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if !safeLine(value, max) {
			return nil, errInvalid("valeur de groupe ou rôle invalide")
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out, nil
}

// desiredRolesAndAdmin derives the Prosody role exclusively from the explicit
// RBAC-projected roles sent by the control plane. Free-form directory group
// names (including "admins") never grant XMPP administrator status.
func desiredRolesAndAdmin(roles []string) (bool, []string) {
	for _, value := range roles {
		if strings.EqualFold(strings.TrimSpace(value), "prosody:admin") {
			return true, []string{"prosody:admin"}
		}
	}
	return false, []string{"prosody:registered"}
}

func (b *Backend) resolveGroupIDs(ctx context.Context, names []string) ([]string, error) {
	if len(names) == 0 {
		return []string{}, nil
	}
	groups, err := b.snikket.listGroups(ctx)
	if err != nil {
		return nil, err
	}
	byName := map[string]string{}
	for _, group := range groups {
		byName[strings.ToLower(strings.TrimSpace(group.Name))] = group.ID
	}
	ids := make([]string, 0, len(names))
	for _, name := range names {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		id := byName[key]
		if id == "" {
			created, err := b.snikket.createGroup(ctx, name)
			if err != nil {
				return nil, err
			}
			id = created.ID
			byName[key] = id
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (b *Backend) syncAccountGroups(ctx context.Context, localpart string, oldIDs, newIDs []string) error {
	oldSet := map[string]bool{}
	for _, id := range oldIDs {
		oldSet[id] = true
	}
	newSet := map[string]bool{}
	for _, id := range newIDs {
		newSet[id] = true
		if !oldSet[id] {
			if err := b.snikket.addGroupMember(ctx, id, localpart); err != nil {
				return err
			}
		}
	}
	for _, id := range oldIDs {
		if !newSet[id] {
			if err := b.snikket.removeGroupMember(ctx, id, localpart); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *Backend) putAccount(ctx context.Context, externalID string, req accountRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !safeLine(externalID, 512) {
		return errInvalid("identifiant de compte invalide")
	}
	if req.ServiceID != "" && req.ServiceID != "chat" {
		return errInvalid("service du compte incompatible")
	}
	if req.ExternalID != "" && req.ExternalID != externalID {
		return errInvalid("identifiant externe incohérent")
	}
	if (req.TenantUID != "" && !safeLine(req.TenantUID, 256)) ||
		(req.PrincipalUID != "" && !safeLine(req.PrincipalUID, 256)) ||
		(req.Name != "" && !safeLine(req.Name, 256)) ||
		(req.Email != "" && !safeLine(req.Email, 254)) {
		return errInvalid("profil de compte invalide")
	}
	groups, err := validateStringList(req.Groups, 128)
	if err != nil {
		return err
	}
	roles, err := validateStringList(req.Roles, 128)
	if err != nil {
		return err
	}
	expectedJID, err := chatjid.CanonicalJID(externalID, b.cfg.Domain)
	if err != nil {
		return errInvalid("identifiant de compte invalide")
	}
	if strings.TrimSpace(req.JID) != "" && !strings.EqualFold(strings.TrimSpace(req.JID), expectedJID) {
		return errInvalid("JID incohérent avec le compte")
	}
	localpart, _, _ := strings.Cut(expectedJID, "@")
	now := b.now()
	existingState, known := b.state.Accounts[externalID]
	isAdmin, snikketRoles := desiredRolesAndAdmin(roles)
	groupIDs, err := b.resolveGroupIDs(ctx, groups)
	if err != nil {
		return err
	}

	user, exists, err := b.snikket.getUser(ctx, localpart)
	if err != nil {
		return err
	}
	if !exists {
		password, err := randomPassword()
		if err != nil {
			return err
		}
		if err := b.snikket.createAccount(ctx, localpart, password, snikketRoles, groupIDs); err != nil {
			return err
		}
		if req.Disabled {
			if err := b.snikket.setEnabled(ctx, localpart, false); err != nil {
				return err
			}
		}
		existingState = Account{
			ExternalID: externalID, JID: expectedJID, Localpart: localpart, Domain: b.cfg.Domain,
			CreatedAt: now,
		}
	} else {
		_ = user
		if err := b.snikket.updateUser(ctx, localpart, strings.TrimSpace(req.Name), snikketRoles[0], !req.Disabled); err != nil {
			return err
		}
	}
	if err := b.syncAccountGroups(ctx, localpart, existingState.SnikketGroupIDs, groupIDs); err != nil {
		return err
	}
	existingState.JID = expectedJID
	existingState.Localpart = localpart
	existingState.Domain = b.cfg.Domain
	existingState.TenantUID = strings.TrimSpace(req.TenantUID)
	existingState.PrincipalUID = strings.TrimSpace(req.PrincipalUID)
	existingState.Name = strings.TrimSpace(req.Name)
	existingState.Email = strings.TrimSpace(req.Email)
	existingState.Groups = groups
	existingState.Roles = roles
	existingState.SnikketGroupIDs = groupIDs
	existingState.IsAdmin = isAdmin
	existingState.Disabled = req.Disabled
	existingState.UpdatedAt = now
	if existingState.CreatedAt.IsZero() {
		existingState.CreatedAt = now
	}
	b.state.Accounts[externalID] = existingState
	_ = known
	return b.saveStateLocked()
}

func (b *Backend) issuePortalLoginLink(ctx context.Context, externalID string, admin bool) (string, error) {
	b.mu.Lock()
	if !safeLine(externalID, 512) {
		b.mu.Unlock()
		return "", errInvalid("identifiant de compte invalide")
	}
	jid, err := chatjid.CanonicalJID(externalID, b.cfg.Domain)
	if err != nil {
		b.mu.Unlock()
		return "", errInvalid("identifiant de compte invalide")
	}
	localpart, _, _ := strings.Cut(jid, "@")
	account, known := b.state.Accounts[externalID]
	b.mu.Unlock()
	user, exists, err := b.snikket.getUser(ctx, localpart)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", errNotFound("compte Chat introuvable")
	}
	if !user.Enabled || (known && account.Disabled) {
		return "", errForbidden("compte Chat désactivé")
	}
	role := "prosody:registered"
	if admin || user.Role == "prosody:admin" || account.IsAdmin {
		role = "prosody:admin"
	}
	link, err := b.snikket.portalLoginURL(ctx, jid, role)
	if err != nil {
		return "", err
	}
	if admin {
		parsed, perr := url.Parse(link)
		if perr != nil || parsed.Host == "" || parsed.Path != "/login_result" {
			return "", errInvalid("lien SSO portail invalide")
		}
		parsed.Path = PlatformAdminLoginPath
		return parsed.String(), nil
	}
	return link, nil
}

func (b *Backend) disableAccount(ctx context.Context, externalID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !safeLine(externalID, 512) {
		return errInvalid("identifiant de compte invalide")
	}
	jid, err := chatjid.CanonicalJID(externalID, b.cfg.Domain)
	if err != nil {
		return errInvalid("identifiant de compte invalide")
	}
	localpart, _, _ := strings.Cut(jid, "@")
	if err := b.snikket.setEnabled(ctx, localpart, false); err != nil {
		return err
	}
	if account, ok := b.state.Accounts[externalID]; ok && !account.Disabled {
		account.Disabled = true
		account.UpdatedAt = b.now()
		b.state.Accounts[externalID] = account
		return b.saveStateLocked()
	}
	return nil
}

func (b *Backend) deleteAccount(ctx context.Context, externalID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !safeLine(externalID, 512) {
		return errInvalid("identifiant de compte invalide")
	}
	jid, err := chatjid.CanonicalJID(externalID, b.cfg.Domain)
	if err != nil {
		return errInvalid("identifiant de compte invalide")
	}
	localpart, _, _ := strings.Cut(jid, "@")
	if err := b.snikket.deleteUser(ctx, localpart); err != nil {
		return err
	}
	if _, ok := b.state.Accounts[externalID]; !ok {
		return nil
	}
	delete(b.state.Accounts, externalID)
	return b.saveStateLocked()
}

func (b *Backend) issueCredential(ctx context.Context, externalID string) (Credential, error) {
	b.mu.Lock()
	if !safeLine(externalID, 512) {
		b.mu.Unlock()
		return Credential{}, errInvalid("identifiant de compte invalide")
	}
	jid, err := chatjid.CanonicalJID(externalID, b.cfg.Domain)
	if err != nil {
		b.mu.Unlock()
		return Credential{}, errInvalid("identifiant de compte invalide")
	}
	localpart, _, _ := strings.Cut(jid, "@")
	account, known := b.state.Accounts[externalID]
	b.mu.Unlock()

	user, exists, err := b.snikket.getUser(ctx, localpart)
	if err != nil {
		return Credential{}, err
	}
	if !exists {
		return Credential{}, errNotFound("compte Chat introuvable")
	}
	if !user.Enabled || (known && account.Disabled) {
		return Credential{}, errForbidden("compte Chat désactivé")
	}
	password, err := randomPassword()
	if err != nil {
		return Credential{}, err
	}
	if err := b.snikket.resetPassword(ctx, localpart, password); err != nil {
		return Credential{}, err
	}
	now := b.now()
	b.mu.Lock()
	if account, ok := b.state.Accounts[externalID]; ok {
		account.JID = jid
		account.Localpart = localpart
		account.Domain = b.cfg.Domain
		account.CredentialAt = now
		account.UpdatedAt = now
		b.state.Accounts[externalID] = account
		_ = b.saveStateLocked()
	}
	b.mu.Unlock()
	return Credential{
		JID: jid, Username: localpart, Localpart: localpart,
		Domain: b.cfg.Domain, Server: b.cfg.Domain,
		ClientPort: b.cfg.ClientPort, DirectTLS: true,
		Password: password, PortalURL: strings.TrimRight(b.cfg.PortalURL, "/") + "/",
		WebSocketURL: b.cfg.WebSocketURL, BOSHURL: b.cfg.BOSHURL,
		WebURL: strings.TrimRight(b.cfg.PortalURL, "/") + "/", IssuedAt: now,
	}, nil
}

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

func errInvalid(msg string) error   { return apiError{status: http.StatusUnprocessableEntity, msg: msg} }
func errForbidden(msg string) error { return apiError{status: http.StatusForbidden, msg: msg} }
func errNotFound(msg string) error  { return apiError{status: http.StatusNotFound, msg: msg} }

// Handler returns the authenticated HTTP handler implementing the Chat
// account contract.
func (b *Backend) Handler() http.Handler {
	return http.HandlerFunc(b.serveHTTP)
}

func (b *Backend) authorized(r *http.Request) bool {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	token := strings.TrimSpace(header[len(prefix):])
	return token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(b.cfg.Token)) == 1
}

func (b *Backend) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if !b.authorized(r) {
		writeError(w, http.StatusUnauthorized, "authentification requise")
		return
	}
	rawPath := strings.Trim(r.URL.EscapedPath(), "/")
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
		b.mu.Lock()
		total, disabled := len(b.state.Accounts), 0
		for _, account := range b.state.Accounts {
			if account.Disabled {
				disabled++
			}
		}
		b.mu.Unlock()
		prosodyStatus := "unavailable"
		if b.snikket.healthCheck(r.Context()) {
			prosodyStatus = "ok"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok", "accounts": total, "disabled": disabled,
			"domain": b.cfg.Domain, "snikket": prosodyStatus,
		})
	case len(path) >= 2 && path[0] == "accounts":
		b.serveAccounts(w, r, path[1:])
	default:
		writeError(w, http.StatusNotFound, "route introuvable")
	}
}

func (b *Backend) serveAccounts(w http.ResponseWriter, r *http.Request, path []string) {
	if len(path) == 1 {
		switch r.Method {
		case http.MethodPut:
			var req accountRequest
			if err := decodeBody(r, &req); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
				return
			}
			if err := b.putAccount(r.Context(), path[0], req); err != nil {
				writeBackendError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			if err := b.deleteAccount(r.Context(), path[0]); err != nil {
				writeBackendError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			methodNotAllowed(w)
		}
		return
	}
	if len(path) == 2 && path[1] == "disable" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		if r.ContentLength != 0 {
			var payload map[string]any
			if err := decodeBody(r, &payload); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
				return
			}
		}
		if err := b.disableAccount(r.Context(), path[0]); err != nil {
			writeBackendError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(path) == 2 && path[1] == "credential" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		if r.ContentLength != 0 {
			var payload map[string]any
			if err := decodeBody(r, &payload); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
				return
			}
		}
		credential, err := b.issueCredential(r.Context(), path[0])
		if err != nil {
			writeBackendError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, credential)
		return
	}
	if len(path) == 2 && path[1] == "portal-login" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		admin := false
		if r.ContentLength != 0 {
			var payload struct {
				Admin bool `json:"admin"`
			}
			if err := decodeBody(r, &payload); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "requête JSON invalide")
				return
			}
			admin = payload.Admin
		}
		link, err := b.issuePortalLoginLink(r.Context(), path[0], admin)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]string{"url": link})
		return
	}
	writeError(w, http.StatusNotFound, "route introuvable")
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

func writeBackendError(w http.ResponseWriter, err error) {
	var apiErr apiError
	if errors.As(err, &apiErr) {
		writeError(w, apiErr.status, apiErr.msg)
		return
	}
	var snikketErr *snikketAPIError
	if errors.As(err, &snikketErr) {
		switch snikketErr.Status {
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "compte Chat introuvable")
			return
		case http.StatusForbidden:
			writeError(w, http.StatusForbidden, "compte Chat désactivé")
			return
		}
	}
	writeError(w, http.StatusBadGateway, "service Chat momentanément indisponible")
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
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

func randomPassword() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.New("chatbackend: génération du mot de passe impossible")
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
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

// Cleanup is a no-op hook kept for parity with other embedded backends.
func (b *Backend) Cleanup(ctx context.Context) error { return ctx.Err() }
