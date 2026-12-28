package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

const (
	syncInInternalAdminLogin = "minicloud-internal"
	syncInInternalAdminEmail = "minicloud-internal@minicloud.local"
	syncInAdminReadyTimeout  = 150 * time.Second
)

type syncInHTTPError struct {
	Method string
	Path   string
	Status int
	Body   string
}

func (e *syncInHTTPError) Error() string {
	msg := strings.TrimSpace(e.Body)
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		return fmt.Sprintf("sync-in API %s %s: HTTP %d", e.Method, e.Path, e.Status)
	}
	return fmt.Sprintf("sync-in API %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, msg)
}

type syncInAdminClient struct {
	baseURL  string
	username string
	pass     string
	http     *http.Client

	mu       sync.Mutex
	loggedIn bool
	userID   int
}

func newSyncInAdminClient(baseURL, username, password string, base *http.Client) *syncInAdminClient {
	client := &http.Client{Timeout: 15 * time.Second}
	if base != nil {
		client.Transport = base.Transport
		client.CheckRedirect = base.CheckRedirect
		if base.Timeout > 0 {
			client.Timeout = base.Timeout
		}
	}
	jar, _ := cookiejar.New(nil)
	client.Jar = jar
	return &syncInAdminClient{
		baseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		username: username,
		pass:     password,
		http:     client,
	}
}

func (c *syncInAdminClient) ensureLogin(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loggedIn {
		return nil
	}
	deadline := time.Now().Add(syncInAdminReadyTimeout)
	var lastErr error
	for {
		userID, err := c.login(ctx)
		if err == nil {
			c.loggedIn = true
			c.userID = userID
			return nil
		}
		var httpErr *syncInHTTPError
		if errors.As(err, &httpErr) && httpErr.Status >= 400 && httpErr.Status < 500 {
			return fmt.Errorf("sync-in: authentification administrateur interne: %w", err)
		}
		lastErr = err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("sync-in: API indisponible: %w", lastErr)
		}
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *syncInAdminClient) login(ctx context.Context) (int, error) {
	payload, err := json.Marshal(map[string]string{"login": c.username, "password": c.pass})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/auth/login", bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, &syncInHTTPError{Method: http.MethodPost, Path: "/api/auth/login", Status: resp.StatusCode, Body: string(raw)}
	}
	var decoded struct {
		User struct {
			ID int `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return 0, fmt.Errorf("sync-in: réponse de connexion invalide: %w", err)
	}
	if decoded.User.ID <= 0 {
		return 0, errors.New("sync-in: identifiant utilisateur administrateur interne absent")
	}
	return decoded.User.ID, nil
}

func (c *syncInAdminClient) csrfCookie() string {
	for _, cookie := range c.http.Jar.Cookies(mustParseURL(c.baseURL)) {
		if cookie.Name == "sync-in-csrf" {
			return cookie.Value
		}
	}
	return ""
}

func mustParseURL(raw string) *url.URL {
	u, _ := url.Parse(raw)
	return u
}

func (c *syncInAdminClient) doJSON(ctx context.Context, method, path string, body, out any, extraHeaders map[string]string) error {
	if err := c.ensureLogin(ctx); err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		csrf := c.csrfCookie()
		if csrf == "" {
			return errors.New("sync-in: cookie CSRF absent après authentification")
		}
		req.Header.Set("sync-in-csrf", csrf)
	}
	for key, value := range extraHeaders {
		req.Header.Set(key, value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &syncInHTTPError{Method: method, Path: path, Status: resp.StatusCode, Body: string(raw)}
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("sync-in: réponse JSON invalide pour %s %s: %w", method, path, err)
		}
	}
	return nil
}

type syncInUser struct {
	ID          int    `json:"id"`
	Login       string `json:"login"`
	Email       string `json:"email"`
	Role        int    `json:"role"`
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Permissions string `json:"permissions,omitempty"`
}

func (c *syncInAdminClient) listUsers(ctx context.Context) ([]syncInUser, error) {
	var users []syncInUser
	if err := c.doJSON(ctx, http.MethodGet, "/api/admin/users/list", nil, &users, nil); err != nil {
		return nil, err
	}
	return users, nil
}

func (c *syncInAdminClient) findUser(ctx context.Context, login string) (*syncInUser, error) {
	users, err := c.listUsers(ctx)
	if err != nil {
		return nil, err
	}
	for i := range users {
		if users[i].Login == login {
			return &users[i], nil
		}
	}
	return nil, nil
}

func (c *syncInAdminClient) ensureAdmin(ctx context.Context, admin gitAdminSpec, password string) error {
	login := strings.TrimSpace(admin.Username)
	if login == syncInInternalAdminLogin {
		return fmt.Errorf("le compte administrateur %q est réservé au contrôle interne Sync-in", login)
	}
	existing, err := c.findUser(ctx, login)
	if err != nil {
		return err
	}
	firstName := login
	lastName := "Administrator"
	body := map[string]any{
		"email":       admin.Email,
		"password":    password,
		"firstName":   firstName,
		"lastName":    lastName,
		"role":        0,
		"isActive":    true,
		"permissions": "all",
	}
	if existing == nil {
		body["login"] = login
		return c.doJSON(ctx, http.MethodPost, "/api/admin/users", body, nil, nil)
	}
	if strings.TrimSpace(existing.FirstName) != "" {
		body["firstName"] = existing.FirstName
	}
	if strings.TrimSpace(existing.LastName) != "" {
		body["lastName"] = existing.LastName
	}
	return c.doJSON(ctx, http.MethodPut, "/api/admin/users/"+strconv.Itoa(existing.ID), body, nil, nil)
}

func (c *syncInAdminClient) deleteAdmin(ctx context.Context, username string) error {
	if username == syncInInternalAdminLogin {
		return fmt.Errorf("le compte administrateur %q est réservé au contrôle interne Sync-in", username)
	}
	existing, err := c.findUser(ctx, username)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}
	headers := map[string]string{"sync-in-two-fa-password": c.pass}
	if err := c.doJSON(ctx, http.MethodDelete, "/api/admin/users/"+strconv.Itoa(existing.ID), map[string]any{"deleteSpace": true}, nil, headers); err != nil {
		return err
	}
	return nil
}

func (c *syncInAdminClient) listAdminLogins(ctx context.Context) ([]string, error) {
	users, err := c.listUsers(ctx)
	if err != nil {
		return nil, err
	}
	var logins []string
	for _, user := range users {
		if user.Role == 0 && user.Login != syncInInternalAdminLogin {
			logins = append(logins, user.Login)
		}
	}
	return logins, nil
}

type syncInSpaceMember struct {
	ID          int    `json:"id"`
	Type        string `json:"type"`
	SpaceRole   int    `json:"spaceRole"`
	Permissions string `json:"permissions"`
	LinkID      *int   `json:"linkId,omitempty"`
}

type syncInSpace struct {
	ID              int                 `json:"id"`
	Alias           string              `json:"alias"`
	Name            string              `json:"name"`
	Description     *string             `json:"description"`
	Enabled         bool                `json:"enabled"`
	StorageQuota    *int64              `json:"storageQuota"`
	StorageIndexing *bool               `json:"storageIndexing"`
	Members         []syncInSpaceMember `json:"members"`
	Roots           []map[string]any    `json:"roots"`
}

func (c *syncInAdminClient) listSpaces(ctx context.Context) ([]syncInSpace, error) {
	var spaces []syncInSpace
	if err := c.doJSON(ctx, http.MethodGet, "/api/app/spaces/admin/list", nil, &spaces, nil); err != nil {
		return nil, err
	}
	return spaces, nil
}

func syncInQuotaMatches(existing *int64, desired int64) bool {
	if existing == nil {
		return desired == 0
	}
	return *existing == desired
}

func syncInQuotaBytes(quotaGB int) int64 {
	if quotaGB <= 0 {
		return 0
	}
	return int64(quotaGB) * 1024 * 1024 * 1024
}

func (c *syncInAdminClient) ensureDrive(ctx context.Context, name string, quotaGB int, managedAdminLogin string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("nom de drive vide")
	}
	desiredQuota := syncInQuotaBytes(quotaGB)
	spaces, err := c.listSpaces(ctx)
	if err != nil {
		return err
	}
	var existing *syncInSpace
	for i := range spaces {
		if spaces[i].Name == name || spaces[i].Alias == name {
			existing = &spaces[i]
			break
		}
	}
	var managedAdminID int
	if strings.TrimSpace(managedAdminLogin) != "" {
		user, err := c.findUser(ctx, managedAdminLogin)
		if err != nil {
			return err
		}
		if user != nil {
			managedAdminID = user.ID
		}
	}
	managerEntry := func(id int) map[string]any {
		return map[string]any{"id": id, "type": "user", "permissions": ""}
	}
	if existing == nil {
		managers := []any{managerEntry(c.userID)}
		if managedAdminID > 0 && managedAdminID != c.userID {
			managers = append(managers, managerEntry(managedAdminID))
		}
		body := map[string]any{
			"name":            name,
			"enabled":         true,
			"storageQuota":    desiredQuota,
			"storageIndexing": true,
			"managers":        managers,
			"members":         []any{},
			"links":           []any{},
			"roots":           []any{},
		}
		return c.doJSON(ctx, http.MethodPost, "/api/app/spaces", body, nil, nil)
	}
	managers := []any{}
	managerSeen := map[int]bool{}
	existingManagerCount := 0
	members := []any{}
	existingMemberCount := 0
	for _, member := range existing.Members {
		if member.Type == "link" {
			continue
		}
		entry := map[string]any{"id": member.ID, "type": member.Type, "permissions": member.Permissions}
		if member.SpaceRole == 1 {
			managers = append(managers, entry)
			managerSeen[member.ID] = true
			existingManagerCount++
		} else {
			members = append(members, entry)
			existingMemberCount++
		}
	}
	if !managerSeen[c.userID] {
		managers = append(managers, managerEntry(c.userID))
		managerSeen[c.userID] = true
	}
	if managedAdminID > 0 && !managerSeen[managedAdminID] {
		managers = append(managers, managerEntry(managedAdminID))
		managerSeen[managedAdminID] = true
	}
	roots := make([]any, 0, len(existing.Roots))
	for _, raw := range existing.Roots {
		root := map[string]any{}
		for _, key := range []string{"id", "alias", "name", "permissions", "externalPath", "owner", "file"} {
			if value, ok := raw[key]; ok {
				root[key] = value
			}
		}
		if _, ok := root["permissions"]; !ok {
			root["permissions"] = ""
		}
		if _, hasID := root["id"]; hasID {
			roots = append(roots, root)
		}
	}
	if syncInQuotaMatches(existing.StorageQuota, desiredQuota) && len(managers) == existingManagerCount && len(members) == existingMemberCount {
		return nil
	}
	body := map[string]any{
		"name":            existing.Name,
		"description":     existing.Description,
		"enabled":         true,
		"storageQuota":    desiredQuota,
		"storageIndexing": true,
		"managers":        managers,
		"members":         members,
		"links":           []any{},
		"roots":           roots,
	}
	if existing.StorageIndexing != nil {
		body["storageIndexing"] = *existing.StorageIndexing
	}
	return c.doJSON(ctx, http.MethodPut, "/api/app/spaces/"+strconv.Itoa(existing.ID), body, nil, nil)
}

func (c *syncInAdminClient) listDriveNames(ctx context.Context) ([]string, error) {
	spaces, err := c.listSpaces(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var names []string
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		names = append(names, value)
	}
	for _, space := range spaces {
		add(space.Name)
		add(space.Alias)
	}
	return names, nil
}

type syncInDriveAdmin struct {
	client            *syncInAdminClient
	managedAdminLogin string
	oidcName          string
}

func openDriveAdmin(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (driveAdmin, error) {
	if p == nil || p.sec == nil {
		return nil, errors.New("drive: secrets indisponibles")
	}
	ref := strings.TrimSpace(r.SecretRefs["internalAdminPassword"])
	if ref == "" {
		return nil, errors.New("drive: secret administrateur interne introuvable")
	}
	rawPassword, err := p.sec.Reveal(ctx, r.TenantUID, ref)
	if err != nil {
		return nil, fmt.Errorf("drive: secret administrateur interne: %w", err)
	}
	port := sqlPort(outputs["port"])
	if port <= 0 {
		port = sqlPort(outputs["internalPort"])
	}
	if port <= 0 {
		return nil, errors.New("drive: port HTTP interne absent des sorties")
	}
	host := "127.0.0.1"
	if value, ok := outputs["host"].(string); ok && strings.TrimSpace(value) != "" {
		host = strings.TrimSpace(value)
	}
	scheme := "https"
	if strings.TrimSpace(p.stateDir) == "" {
		scheme = "http"
	}
	baseURL := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
	client := newSyncInAdminClient(baseURL, syncInInternalAdminLogin, string(rawPassword), providerHTTPClient(p.stateDir, 15*time.Second))
	spec, err := parseDriveSpec(r.Spec)
	if err != nil {
		return nil, err
	}
	admin := &syncInDriveAdmin{client: client}
	if spec.Admin != nil {
		admin.managedAdminLogin = spec.Admin.Username
	}
	if spec.OIDC != nil {
		admin.oidcName = spec.OIDC.Name
	}
	return admin, nil
}

func (a *syncInDriveAdmin) EnsureDrive(ctx context.Context, name string, quotaGB int) error {
	return a.client.ensureDrive(ctx, name, quotaGB, a.managedAdminLogin)
}

func (a *syncInDriveAdmin) EnsureAdmin(ctx context.Context, admin gitAdminSpec, password string) error {
	return a.client.ensureAdmin(ctx, admin, password)
}

func (a *syncInDriveAdmin) DeleteAdmin(ctx context.Context, username string) error {
	return a.client.deleteAdmin(ctx, username)
}

func (a *syncInDriveAdmin) EnsureOIDC(ctx context.Context, oidc gitOIDCSpec, secret string) error {
	// OIDC is rendered into the Sync-in environment by configureSyncInRuntime
	// and applied when the pod starts; there is no runtime admin endpoint for it.
	return nil
}

func (a *syncInDriveAdmin) DeleteOIDC(ctx context.Context, name string) error {
	return nil
}

func (a *syncInDriveAdmin) ListDrives(ctx context.Context) ([]string, error) {
	return a.client.listDriveNames(ctx)
}

func (a *syncInDriveAdmin) ListAdmins(ctx context.Context) ([]string, error) {
	return a.client.listAdminLogins(ctx)
}

func (a *syncInDriveAdmin) ListOIDC(ctx context.Context) ([]string, error) {
	if strings.TrimSpace(a.oidcName) == "" {
		return nil, nil
	}
	return []string{a.oidcName}, nil
}
