package sharedservices

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const defaultNtfyAdminUser = "minicloud-admin"

var ntfyUsernameRE = regexp.MustCompile(`^[-_.+@a-zA-Z0-9]{1,64}$`)

// NtfyConfig configures the ntfy shared service adapter. ntfy 2.14 has no
// native OIDC; admin REST calls use HTTP Basic with AdminUser/AdminPassword.
// AdminPassword must be resolved before constructing the adapter and is never
// rendered in errors.
type NtfyConfig struct {
	HTTP                HTTPOptions
	AdminUser           string
	AdminPassword       string
	AdminPasswordSecret string
	PublicURL           string
}

// NtfyAdapter provisions ntfy user accounts and personal-topic ACL entries,
// and manages per-user access tokens.
//
// Admin contract:
//
//	GET    /v1/users          list users and grants
//	POST   /v1/users          create regular user
//	PUT    /v1/users          update regular user password
//	DELETE /v1/users          delete regular user
//	PUT    /v1/users/access   upsert topic ACL
//	DELETE /v1/users/access   remove topic ACL
//	GET    /v1/health         reconcile/health probe
//
// User contract (HTTP Basic with the per-user local password):
//
//	POST   /v1/account/token  create personal token
//	DELETE /v1/account/token  revoke personal token (X-Token header)
//	GET    /v1/account        list account metadata/tokens (revocation probe)
type NtfyAdapter struct {
	http          *notifyHTTP
	adminUser     string
	adminPassword string
	publicURL     string
}

func NewNtfyAdapter(cfg NtfyConfig) (*NtfyAdapter, error) {
	backend, err := newNotifyHTTP(ServiceNtfy, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	adminUser := strings.TrimSpace(cfg.AdminUser)
	if adminUser == "" {
		adminUser = defaultNtfyAdminUser
	}
	if !ntfyUsernameRE.MatchString(adminUser) {
		return nil, errors.New("ntfy: utilisateur admin invalide")
	}
	password := strings.TrimSpace(cfg.AdminPassword)
	if password == "" {
		return nil, errors.New("ntfy: mot de passe admin requis")
	}
	publicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if publicURL != "" && !validPublicNotifierURL(publicURL) {
		return nil, errors.New("ntfy: URL publique invalide")
	}
	return &NtfyAdapter{
		http:          backend,
		adminUser:     adminUser,
		adminPassword: password,
		publicURL:     publicURL,
	}, nil
}

func (a *NtfyAdapter) ServiceID() string { return ServiceNtfy }

// PublicURL returns the configured public ntfy base URL, if any.
func (a *NtfyAdapter) PublicURL() string { return a.publicURL }

// NtfyPersonalTopic returns the deterministic per-user topic granted to a
// federated ntfy account. The topic is valid for ntfy (<=64 chars, [A-Za-z0-9_-])
// and isolated by both tenant UID and principal UID.
func NtfyPersonalTopic(tenantUID, principalUID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(tenantUID) + "\x00" + strings.TrimSpace(principalUID)))
	return "mc-" + hex.EncodeToString(sum[:16])
}

type ntfyGrant struct {
	Topic      string `json:"topic"`
	Permission string `json:"permission"`
}

type ntfyUser struct {
	Username string      `json:"username"`
	Role     string      `json:"role"`
	Tier     string      `json:"tier,omitempty"`
	Grants   []ntfyGrant `json:"grants,omitempty"`
}

func ntfyUsername(account Account) string {
	return strings.TrimSpace(account.PrincipalUID)
}

func (a *NtfyAdapter) protectedUsername(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "", "*", "admin", "administrator", "minicloud-admin", "homelab":
		return true
	}
	return lower == strings.ToLower(strings.TrimSpace(a.adminUser))
}

func validateNtfyTarget(account Account) error {
	if err := validateAccount(ServiceNtfy, account); err != nil {
		return err
	}
	username := ntfyUsername(account)
	if !ntfyUsernameRE.MatchString(username) || !safeLine(username, 64) {
		return errors.New("ntfy: nom d'utilisateur invalide")
	}
	return nil
}

func (a *NtfyAdapter) adminDo(ctx context.Context, method, path string, payload, out any) error {
	return a.http.do(ctx, method, path, a.adminUser, a.adminPassword, nil, payload, out)
}

func (a *NtfyAdapter) listUsers(ctx context.Context) ([]ntfyUser, error) {
	var users []ntfyUser
	if err := a.adminDo(ctx, http.MethodGet, "/v1/users", nil, &users); err != nil {
		return nil, err
	}
	return users, nil
}

func (a *NtfyAdapter) findUser(ctx context.Context, username string) (*ntfyUser, error) {
	users, err := a.listUsers(ctx)
	if err != nil {
		return nil, err
	}
	for i := range users {
		if users[i].Username == username {
			return &users[i], nil
		}
	}
	return nil, nil
}

func (a *NtfyAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateNtfyTarget(account); err != nil {
		return err
	}
	username := ntfyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	user, err := a.findUser(ctx, username)
	if err != nil {
		return err
	}
	if user != nil && strings.EqualFold(strings.TrimSpace(user.Role), "admin") {
		return errors.New("ntfy: compte administrateur protégé")
	}
	if user == nil {
		password, err := randomNotifierPassword()
		if err != nil {
			return err
		}
		createErr := a.adminDo(ctx, http.MethodPost, "/v1/users", map[string]any{
			"username": username, "password": password,
		}, nil)
		if createErr != nil && !isHTTPStatus(createErr, http.StatusConflict) && upstreamStatus(createErr) < http.StatusInternalServerError {
			return createErr
		}
		// ntfy 2.14 reports a concurrent UNIQUE constraint failure as HTTP
		// 500 instead of 409. Re-read the account so a racing provisioner
		// converges instead of failing the portal request.
		user, err = a.findUser(ctx, username)
		if err != nil {
			return err
		}
		if user == nil {
			if createErr != nil {
				return createErr
			}
			return errors.New("ntfy: provisionnement du compte impossible")
		}
		if strings.EqualFold(strings.TrimSpace(user.Role), "admin") {
			return errors.New("ntfy: compte administrateur protégé")
		}
	}
	topic := NtfyPersonalTopic(account.TenantUID, account.PrincipalUID)
	for _, grant := range user.Grants {
		if grant.Topic == topic {
			continue
		}
		if err := a.adminDo(ctx, http.MethodDelete, "/v1/users/access", map[string]any{
			"username": username, "topic": grant.Topic,
		}, nil); err != nil && !isHTTPStatus(err, http.StatusBadRequest) && !isHTTPStatus(err, http.StatusNotFound) {
			return err
		}
	}
	return a.adminDo(ctx, http.MethodPut, "/v1/users/access", map[string]any{
		"username": username, "topic": topic, "permission": "rw",
	}, nil)
}

func (a *NtfyAdapter) Update(ctx context.Context, account Account) error {
	return a.Ensure(ctx, account)
}

func (a *NtfyAdapter) Disable(ctx context.Context, account Account) error {
	return a.Delete(ctx, account)
}

func (a *NtfyAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateNtfyTarget(account); err != nil {
		return err
	}
	username := ntfyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	user, err := a.findUser(ctx, username)
	if err != nil {
		return err
	}
	if user == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(user.Role), "admin") || a.protectedUsername(user.Username) {
		return errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	err = a.adminDo(ctx, http.MethodDelete, "/v1/users", map[string]any{"username": username}, nil)
	if isHTTPStatus(err, http.StatusBadRequest) || isHTTPStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func (a *NtfyAdapter) Reconcile(ctx context.Context) error {
	return a.http.do(ctx, http.MethodGet, "/v1/health", "", "", nil, nil, nil)
}

// ResetLocalPassword updates the managed regular user's local password so
// MiniCloud can call ntfy's user-authenticated token endpoints.
func (a *NtfyAdapter) ResetLocalPassword(ctx context.Context, account Account, password string) error {
	if err := validateNtfyTarget(account); err != nil {
		return err
	}
	if strings.TrimSpace(password) == "" || len([]byte(password)) > 72 {
		return errors.New("ntfy: mot de passe local invalide")
	}
	username := ntfyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	user, err := a.findUser(ctx, username)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrNotFound
	}
	if strings.EqualFold(strings.TrimSpace(user.Role), "admin") || a.protectedUsername(user.Username) {
		return errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	return a.adminDo(ctx, http.MethodPut, "/v1/users", map[string]any{
		"username": username, "password": password,
	}, nil)
}

func (a *NtfyAdapter) CreatePersonalToken(ctx context.Context, account Account, password, label string) (string, string, error) {
	if err := validateNtfyTarget(account); err != nil {
		return "", "", err
	}
	username := ntfyUsername(account)
	if a.protectedUsername(username) {
		return "", "", errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	label, err := validateTokenLabel(label)
	if err != nil {
		return "", "", err
	}
	// ntfy defaults API tokens to a 72h expiry; request a long-lived token for
	// the personal federated access contract.
	expires := time.Now().AddDate(10, 0, 0).Unix()
	var resp struct {
		Token string `json:"token"`
	}
	if err := a.http.do(ctx, http.MethodPost, "/v1/account/token", username, password, nil, map[string]any{
		"label": label, "expires": expires,
	}, &resp); err != nil {
		return "", "", err
	}
	token := strings.TrimSpace(resp.Token)
	if token == "" {
		return "", "", errors.New("ntfy: jeton personnel vide")
	}
	return token, token, nil
}

func (a *NtfyAdapter) RotatePersonalToken(ctx context.Context, account Account, id, password, label string) (string, string, error) {
	if err := validateNtfyTarget(account); err != nil {
		return "", "", err
	}
	username := ntfyUsername(account)
	if a.protectedUsername(username) {
		return "", "", errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	oldToken := strings.TrimSpace(id)
	if oldToken == "" {
		return "", "", ErrNotFound
	}
	newID, newToken, err := a.CreatePersonalToken(ctx, account, password, label)
	if err != nil {
		return "", "", err
	}
	if err := a.revokeTokenWithPassword(ctx, username, password, oldToken); err != nil {
		// Avoid leaving an orphaned valid token when rotation fails halfway.
		_ = a.revokeTokenWithPassword(ctx, username, password, newID)
		return "", "", err
	}
	return newID, newToken, nil
}

func (a *NtfyAdapter) RevokePersonalToken(ctx context.Context, account Account, id, password string) error {
	if err := validateNtfyTarget(account); err != nil {
		return err
	}
	username := ntfyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("ntfy: compte administrateur ou utilisateur protégé")
	}
	token := strings.TrimSpace(id)
	if token == "" {
		return nil
	}
	return a.revokeTokenWithPassword(ctx, username, password, token)
}

func (a *NtfyAdapter) revokeTokenWithPassword(ctx context.Context, username, password, token string) error {
	headers := make(http.Header)
	headers.Set("X-Token", token)
	err := a.http.do(ctx, http.MethodDelete, "/v1/account/token", username, password, headers, nil, nil)
	if err == nil || isHTTPStatus(err, http.StatusBadRequest) || isHTTPStatus(err, http.StatusNotFound) {
		return nil
	}
	// ntfy 2.14 returns HTTP 500 when deleting an unknown token
	// (ErrTokenNotFound is not mapped to an errHTTP status). Treat a 5xx as
	// ambiguous only when the account token list confirms the token is gone.
	if upstreamStatus(err) >= http.StatusInternalServerError && upstreamStatus(err) < 600 {
		present, probeErr := a.accountHasToken(ctx, username, password, token)
		if probeErr != nil {
			return err
		}
		if !present {
			return nil
		}
	}
	return err
}

func upstreamStatus(err error) int {
	var upstream *UpstreamError
	if errors.As(err, &upstream) {
		return upstream.StatusCode
	}
	return 0
}

// accountHasToken probes the authenticated ntfy account token list so a
// missing token can be distinguished from a genuine upstream failure.
func (a *NtfyAdapter) accountHasToken(ctx context.Context, username, password, token string) (bool, error) {
	var resp struct {
		Tokens []struct {
			Token string `json:"token"`
		} `json:"tokens"`
	}
	if err := a.http.do(ctx, http.MethodGet, "/v1/account", username, password, nil, nil, &resp); err != nil {
		return false, err
	}
	for _, item := range resp.Tokens {
		if item.Token == token {
			return true, nil
		}
	}
	return false, nil
}
