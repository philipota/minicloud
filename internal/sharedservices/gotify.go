package sharedservices

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const defaultGotifyAdminUser = "minicloud"

// GotifyConfig configures the Gotify shared service adapter. AdminUser and
// AdminPassword authenticate against Gotify's admin REST API; AdminPassword
// must already be resolved from the deployment environment or KeyVault by the
// caller and is never rendered in errors.
type GotifyConfig struct {
	HTTP                HTTPOptions
	AdminUser           string
	AdminPassword       string
	AdminPasswordSecret string
	PublicURL           string
}

// GotifyAdapter provisions Gotify user accounts and exposes authenticated
// per-user application token management.
//
// Admin contract:
//
//	GET    /user                    list users
//	POST   /user                    create user (name, pass, admin)
//	POST   /user/{id}               update user role/password (never the admin user)
//	DELETE /user/{id}               delete user (404 is idempotent)
//	GET    /health                  reconcile/health probe
//
// User contract (HTTP Basic with the per-user local password):
//
//	POST   /application             create an application token
//	PUT    /application/{id}/security regenerate an application token
//	DELETE /application/{id}        revoke an application token (404 idempotent)
type GotifyAdapter struct {
	http          *notifyHTTP
	adminUser     string
	adminPassword string
	publicURL     string
}

func NewGotifyAdapter(cfg GotifyConfig) (*GotifyAdapter, error) {
	backend, err := newNotifyHTTP(ServiceGotify, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	adminUser := strings.TrimSpace(cfg.AdminUser)
	if adminUser == "" {
		adminUser = defaultGotifyAdminUser
	}
	if !safeLine(adminUser, 180) {
		return nil, errors.New("gotify: utilisateur admin invalide")
	}
	password := strings.TrimSpace(cfg.AdminPassword)
	if password == "" {
		return nil, errors.New("gotify: mot de passe admin requis")
	}
	publicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if publicURL != "" && !validPublicNotifierURL(publicURL) {
		return nil, errors.New("gotify: URL publique invalide")
	}
	return &GotifyAdapter{
		http:          backend,
		adminUser:     adminUser,
		adminPassword: password,
		publicURL:     publicURL,
	}, nil
}

func (a *GotifyAdapter) ServiceID() string { return ServiceGotify }

// PublicURL returns the configured public Gotify base URL, if any.
func (a *GotifyAdapter) PublicURL() string { return a.publicURL }

type gotifyUser struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Admin bool   `json:"admin"`
}

func gotifyUsername(account Account) string {
	return strings.TrimSpace(account.PrincipalUID)
}

func gotifyAccountIsAdmin(account Account) bool {
	for _, role := range account.Roles {
		if strings.EqualFold(strings.TrimSpace(role), "admin") || strings.EqualFold(strings.TrimSpace(role), "administrator") {
			return true
		}
	}
	for _, group := range account.Groups {
		switch strings.ToLower(strings.TrimSpace(group)) {
		case "admins", "admin", "administrators":
			return true
		}
	}
	return false
}

func (a *GotifyAdapter) protectedUsername(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "", "admin", "administrator", "minicloud", "homelab":
		return true
	}
	return lower == strings.ToLower(strings.TrimSpace(a.adminUser))
}

func validateGotifyTarget(account Account) error {
	if err := validateAccount(ServiceGotify, account); err != nil {
		return err
	}
	if !safeLine(gotifyUsername(account), 180) {
		return errors.New("gotify: nom d'utilisateur invalide")
	}
	return nil
}

func randomNotifierPassword() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("génération du mot de passe impossible")
	}
	return hex.EncodeToString(buf), nil
}

func (a *GotifyAdapter) adminDo(ctx context.Context, method, path string, payload, out any) error {
	return a.http.do(ctx, method, path, a.adminUser, a.adminPassword, nil, payload, out)
}

func (a *GotifyAdapter) listUsers(ctx context.Context) ([]gotifyUser, error) {
	var users []gotifyUser
	if err := a.adminDo(ctx, http.MethodGet, "/user", nil, &users); err != nil {
		return nil, err
	}
	return users, nil
}

func (a *GotifyAdapter) findUser(ctx context.Context, name string) (*gotifyUser, error) {
	users, err := a.listUsers(ctx)
	if err != nil {
		return nil, err
	}
	for i := range users {
		if users[i].Name == name {
			return &users[i], nil
		}
	}
	return nil, nil
}

func (a *GotifyAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateGotifyTarget(account); err != nil {
		return err
	}
	username := gotifyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("gotify: compte administrateur protégé")
	}
	desiredAdmin := gotifyAccountIsAdmin(account)
	user, err := a.findUser(ctx, username)
	if err != nil {
		return err
	}
	if user == nil {
		password, err := randomNotifierPassword()
		if err != nil {
			return err
		}
		err = a.adminDo(ctx, http.MethodPost, "/user", map[string]any{
			"name": username, "pass": password, "admin": desiredAdmin,
		}, nil)
		if err == nil {
			return nil
		}
		if !isHTTPStatus(err, http.StatusConflict) {
			return err
		}
		// Concurrent provisioning: re-read and converge below.
		user, err = a.findUser(ctx, username)
		if err != nil {
			return err
		}
		if user == nil {
			return errors.New("gotify: provisionnement du compte impossible")
		}
	}
	if user.Admin == desiredAdmin && user.Name == username {
		return nil
	}
	if user.Admin && a.protectedUsername(user.Name) {
		return errors.New("gotify: compte administrateur protégé")
	}
	return a.adminDo(ctx, http.MethodPost, "/user/"+strconv.FormatUint(uint64(user.ID), 10), map[string]any{
		"name": username, "admin": desiredAdmin,
	}, nil)
}

func (a *GotifyAdapter) Update(ctx context.Context, account Account) error {
	return a.Ensure(ctx, account)
}

func (a *GotifyAdapter) Disable(ctx context.Context, account Account) error {
	return a.Delete(ctx, account)
}

func (a *GotifyAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateGotifyTarget(account); err != nil {
		return err
	}
	username := gotifyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("gotify: compte administrateur protégé")
	}
	user, err := a.findUser(ctx, username)
	if err != nil {
		return err
	}
	if user == nil {
		return nil
	}
	if a.protectedUsername(user.Name) {
		return errors.New("gotify: compte administrateur protégé")
	}
	err = a.adminDo(ctx, http.MethodDelete, "/user/"+strconv.FormatUint(uint64(user.ID), 10), nil, nil)
	if isHTTPStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func (a *GotifyAdapter) Reconcile(ctx context.Context) error {
	return a.http.do(ctx, http.MethodGet, "/health", "", "", nil, nil, nil)
}

// ResetLocalPassword updates the managed user's local password so MiniCloud
// can call Gotify's user-authenticated application token endpoints. The
// password is generated and stored encrypted by the caller.
func (a *GotifyAdapter) ResetLocalPassword(ctx context.Context, account Account, password string) error {
	if err := validateGotifyTarget(account); err != nil {
		return err
	}
	if strings.TrimSpace(password) == "" || len([]byte(password)) > 72 {
		return errors.New("gotify: mot de passe local invalide")
	}
	username := gotifyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("gotify: compte administrateur protégé")
	}
	user, err := a.findUser(ctx, username)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrNotFound
	}
	if a.protectedUsername(user.Name) {
		return errors.New("gotify: compte administrateur protégé")
	}
	return a.adminDo(ctx, http.MethodPost, "/user/"+strconv.FormatUint(uint64(user.ID), 10), map[string]any{
		"name": username, "admin": user.Admin, "pass": password,
	}, nil)
}

func validateTokenLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "MiniCloud"
	}
	if !safeLine(label, 128) {
		return "", errors.New("libellé de jeton invalide")
	}
	return label, nil
}

func (a *GotifyAdapter) CreatePersonalToken(ctx context.Context, account Account, password, label string) (string, string, error) {
	if err := validateGotifyTarget(account); err != nil {
		return "", "", err
	}
	username := gotifyUsername(account)
	if a.protectedUsername(username) {
		return "", "", errors.New("gotify: compte administrateur protégé")
	}
	label, err := validateTokenLabel(label)
	if err != nil {
		return "", "", err
	}
	var resp struct {
		ID    uint   `json:"id"`
		Token string `json:"token"`
	}
	if err := a.http.do(ctx, http.MethodPost, "/application", username, password, nil, map[string]any{
		"name": label, "description": "MiniCloud personal notification token",
	}, &resp); err != nil {
		return "", "", err
	}
	token := strings.TrimSpace(resp.Token)
	if resp.ID == 0 || token == "" {
		return "", "", errors.New("gotify: jeton d'application vide")
	}
	return strconv.FormatUint(uint64(resp.ID), 10), token, nil
}

func (a *GotifyAdapter) RotatePersonalToken(ctx context.Context, account Account, id, password, label string) (string, string, error) {
	if err := validateGotifyTarget(account); err != nil {
		return "", "", err
	}
	username := gotifyUsername(account)
	if a.protectedUsername(username) {
		return "", "", errors.New("gotify: compte administrateur protégé")
	}
	appID, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
	if err != nil || appID == 0 {
		return "", "", ErrNotFound
	}
	if _, err := validateTokenLabel(label); err != nil {
		return "", "", err
	}
	var resp struct {
		RegenerateToken struct {
			Token string `json:"token"`
		} `json:"regenerateToken"`
	}
	if err := a.http.do(ctx, http.MethodPut, "/application/"+strconv.FormatUint(appID, 10)+"/security", username, password, nil, map[string]any{
		"regenerateToken": true,
	}, &resp); err != nil {
		if isHTTPStatus(err, http.StatusNotFound) {
			return "", "", ErrNotFound
		}
		return "", "", err
	}
	token := strings.TrimSpace(resp.RegenerateToken.Token)
	if token == "" {
		return "", "", errors.New("gotify: jeton d'application vide")
	}
	return strconv.FormatUint(appID, 10), token, nil
}

func (a *GotifyAdapter) RevokePersonalToken(ctx context.Context, account Account, id, password string) error {
	if err := validateGotifyTarget(account); err != nil {
		return err
	}
	username := gotifyUsername(account)
	if a.protectedUsername(username) {
		return errors.New("gotify: compte administrateur protégé")
	}
	appID, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
	if err != nil || appID == 0 {
		return nil
	}
	err = a.http.do(ctx, http.MethodDelete, "/application/"+strconv.FormatUint(appID, 10), username, password, nil, nil, nil)
	if isHTTPStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func validPublicNotifierURL(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
}
