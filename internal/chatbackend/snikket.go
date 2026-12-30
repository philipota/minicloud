package chatbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// CommandRunner runs local commands (prosodyctl shell bootstrap). It is
// injectable so tests can exercise the account flow without a running Prosody.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

type snikketAPIError struct {
	Status  int
	Code    string
	Message string
}

func (e *snikketAPIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("chatbackend: Prosody/Snikket HTTP %d (%s): %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("chatbackend: Prosody/Snikket HTTP %d: %s", e.Status, e.Message)
}

func newSnikketAPIError(status int, raw []byte) *snikketAPIError {
	err := &snikketAPIError{Status: status, Message: http.StatusText(status)}
	var payload struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &payload) == nil {
		switch v := payload.Error.(type) {
		case string:
			err.Code = sanitizeErrorText(v)
		case map[string]any:
			if s, ok := v["condition"].(string); ok {
				err.Code = sanitizeErrorText(s)
			}
			if s, ok := v["text"].(string); ok && strings.TrimSpace(s) != "" {
				err.Message = sanitizeErrorText(s)
			}
		}
		if strings.TrimSpace(payload.Message) != "" {
			err.Message = sanitizeErrorText(payload.Message)
		}
	}
	return err
}

func sanitizeErrorText(value string) string {
	value = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' || r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, value)
	value = strings.TrimSpace(value)
	if len(value) > 200 {
		value = value[:200]
	}
	return value
}

type snikketUser struct {
	Username string `json:"username"`
	Enabled  bool   `json:"enabled"`
	Role     string `json:"role"`
}

type snikketGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type snikketClient struct {
	baseURL      string
	domain       string
	adminUser    string
	adminPass    string
	ssoToken     string
	runner       CommandRunner
	prosodyctl   string
	http         *http.Client
	mu           sync.Mutex
	token        string
	tokenExpiry  time.Time
	clientID     string
	clientSecret string
}

var inviteTokenRE = regexp.MustCompile(`/invite/([A-Za-z0-9_-]+)`)

func newSnikketClient(cfg Config) (*snikketClient, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.ProsodyURL), "/")
	if base == "" {
		base = "http://127.0.0.1:5280"
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("chatbackend: URL Prosody interne invalide")
	}
	adminUser := strings.TrimSpace(cfg.AdminUsername)
	if adminUser == "" {
		adminUser = defaultAdminUser
	}
	if !safeLine(adminUser, 128) || strings.ContainsAny(adminUser, "@/: \t") {
		return nil, errors.New("chatbackend: identifiant admin Snikket invalide")
	}
	if !safeLine(cfg.AdminPassword, 512) {
		return nil, errors.New("chatbackend: mot de passe admin Snikket requis")
	}
	prosodyctl := strings.TrimSpace(cfg.ProsodyctlPath)
	if prosodyctl == "" {
		prosodyctl = "prosodyctl"
	}
	runner := cfg.Runner
	if runner == nil {
		runner = execRunner{}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second}
	return &snikketClient{
		baseURL: base, domain: cfg.Domain, adminUser: adminUser, adminPass: cfg.AdminPassword,
		ssoToken: strings.TrimSpace(cfg.SSOToken), runner: runner, prosodyctl: prosodyctl, http: client,
	}, nil
}

func (c *snikketClient) portalLoginURL(ctx context.Context, jid, role string) (string, error) {
	if strings.TrimSpace(c.ssoToken) == "" {
		return "", errors.New("chatbackend: jeton SSO portail non configuré")
	}
	if !safeLine(jid, 512) || !strings.Contains(jid, "@") {
		return "", errors.New("chatbackend: JID SSO invalide")
	}
	if role != "prosody:admin" {
		role = "prosody:registered"
	}
	status, raw, err := c.do(ctx, http.MethodPost, "/minicloud_sso/login", map[string]string{"jid": jid, "role": role}, nil, c.ssoToken, "", "")
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", newSnikketAPIError(status, raw)
	}
	var out struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(raw, &out) != nil || strings.TrimSpace(out.URL) == "" {
		return "", errors.New("chatbackend: lien SSO portail invalide")
	}
	link := strings.TrimSpace(out.URL)
	parsed, perr := url.Parse(link)
	if perr != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, c.domain) ||
		parsed.Path != "/login_result" || parsed.User != nil || parsed.Fragment != "" ||
		strings.TrimSpace(parsed.Query().Get("code")) == "" {
		return "", errors.New("chatbackend: lien SSO portail incohérent")
	}
	return link, nil
}

func (c *snikketClient) do(ctx context.Context, method, path string, body any, headers map[string]string, bearer string, basicUser, basicPass string) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, errors.New("chatbackend: encodage requête Prosody impossible")
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, errors.New("chatbackend: requête Prosody invalide")
	}
	// Preserve the Snikket virtual host exactly like the official portal.
	req.Host = c.domain
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "minicloud-chat-backend/1")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if basicUser != "" || basicPass != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, errors.New("chatbackend: service Prosody/Snikket indisponible")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, errors.New("chatbackend: lecture réponse Prosody impossible")
	}
	return resp.StatusCode, raw, nil
}

func (c *snikketClient) ensurePortalClientLocked(ctx context.Context) error {
	if c.clientID != "" && c.clientSecret != "" {
		return nil
	}
	status, raw, err := c.do(ctx, http.MethodPost, "/portal_login/client", nil, nil, "", "", "")
	if err == nil && status == http.StatusOK {
		var out struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		}
		if json.Unmarshal(raw, &out) == nil && out.ClientID != "" && out.ClientSecret != "" {
			c.clientID, c.clientSecret = out.ClientID, out.ClientSecret
			return nil
		}
	}
	if err != nil {
		return err
	}
	if status != http.StatusNotFound {
		return newSnikketAPIError(status, raw)
	}
	// Compatibility with older Snikket servers that require dynamic OAuth
	// client registration.
	registration := map[string]any{
		"client_name":                "MiniCloud Chat backend",
		"client_uri":                 "https://" + c.domain,
		"redirect_uris":              []string{"https://" + c.domain + "/login_result"},
		"application_type":           "web",
		"grant_types":                []string{"password"},
		"response_types":             []string{},
		"token_endpoint_auth_method": "client_secret_basic",
		"scope":                      "prosody:restricted prosody:registered prosody:admin",
		"software_id":                "22aa246e-4373-51cb-bcaa-9f73bb235b84",
	}
	status, raw, err = c.do(ctx, http.MethodPost, "/oauth2/register", registration, nil, "", "", "")
	if err != nil {
		return err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return newSnikketAPIError(status, raw)
	}
	var out struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if json.Unmarshal(raw, &out) != nil || out.ClientID == "" || out.ClientSecret == "" {
		return errors.New("chatbackend: enregistrement client OAuth2 Snikket invalide")
	}
	c.clientID, c.clientSecret = out.ClientID, out.ClientSecret
	return nil
}

func (c *snikketClient) requestPasswordToken(ctx context.Context, username, password string) (string, time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensurePortalClientLocked(ctx); err != nil {
		return "", time.Time{}, err
	}
	form := url.Values{}
	form.Set("grant_type", "password")
	form.Set("username", username)
	form.Set("password", password)
	form.Set("scope", "prosody:restricted prosody:registered prosody:admin")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, errors.New("chatbackend: requête OAuth2 Snikket invalide")
	}
	req.Host = c.domain
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(c.clientID, c.clientSecret)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", time.Time{}, errors.New("chatbackend: service OAuth2 Snikket indisponible")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, newSnikketAPIError(resp.StatusCode, raw)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if json.Unmarshal(raw, &out) != nil || out.AccessToken == "" {
		return "", time.Time{}, errors.New("chatbackend: jeton OAuth2 Snikket invalide")
	}
	ttl := time.Duration(out.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = time.Hour
	}
	return out.AccessToken, time.Now().Add(ttl), nil
}

func (c *snikketClient) runInviteCommand(ctx context.Context, reset bool, username string) (string, error) {
	args := []string{"shell"}
	if reset {
		jid := username + "@" + c.domain
		args = append(args, "invite", "create_reset", jid)
	} else {
		args = append(args, "invite", "create_account", "--admin", c.domain)
	}
	out, err := c.runner.Run(ctx, c.prosodyctl, args...)
	if err != nil {
		return "", fmt.Errorf("chatbackend: création invitation admin Snikket: %w", err)
	}
	text := string(out)
	if match := inviteTokenRE.FindStringSubmatch(text); len(match) == 2 {
		return match[1], nil
	}
	// Some Prosody versions print only the bare token on the successful line.
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "|")
		line = strings.TrimSpace(line)
		if line != "" && safeLine(line, 256) && !strings.ContainsAny(line, " \t") {
			if match := inviteTokenRE.FindStringSubmatch(line); len(match) == 2 {
				return match[1], nil
			}
		}
	}
	return "", errors.New("chatbackend: invitation admin Snikket introuvable")
}

func (c *snikketClient) registerWithInvite(ctx context.Context, username, password, token string) error {
	status, raw, err := c.do(ctx, http.MethodPost, "/register_api/register", map[string]any{
		"username": username,
		"password": password,
		"token":    token,
	}, nil, "", "", "")
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return newSnikketAPIError(status, raw)
	}
	return nil
}

func (c *snikketClient) bootstrapAdmin(ctx context.Context) error {
	token, resetErr := c.runInviteCommand(ctx, true, c.adminUser)
	if resetErr != nil {
		var createErr error
		token, createErr = c.runInviteCommand(ctx, false, "admin")
		if createErr != nil {
			return createErr
		}
	}
	if err := c.registerWithInvite(ctx, c.adminUser, c.adminPass, token); err != nil {
		return err
	}
	// Ensure the service admin has the expected primary role even when an
	// existing account was repaired through a reset invite.
	code := fmt.Sprintf("user:set_role(%q, %q, %q)", c.adminUser+"@"+c.domain, c.domain, "prosody:admin")
	if out, err := c.runner.Run(ctx, c.prosodyctl, "shell", code); err != nil {
		// Best effort: the create_account invite already granted the role.
		_ = out
	}
	return nil
}

func (c *snikketClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.token != "" && time.Now().Before(c.tokenExpiry.Add(-30*time.Second)) {
		token := c.token
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()

	token, expiry, err := c.requestPasswordToken(ctx, c.adminUser, c.adminPass)
	if err == nil {
		c.mu.Lock()
		c.token, c.tokenExpiry = token, expiry
		c.mu.Unlock()
		return token, nil
	}
	// Bootstrap or repair the internal Snikket service admin via the official
	// local CLI invite flow, then retry the OAuth2 password grant.
	if bootErr := c.bootstrapAdmin(ctx); bootErr != nil {
		return "", bootErr
	}
	token, expiry, err = c.requestPasswordToken(ctx, c.adminUser, c.adminPass)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.token, c.tokenExpiry = token, expiry
	c.mu.Unlock()
	return token, nil
}

func (c *snikketClient) invalidateToken() {
	c.mu.Lock()
	c.token = ""
	c.tokenExpiry = time.Time{}
	c.mu.Unlock()
}

func (c *snikketClient) adminRequest(ctx context.Context, method, path string, body any, out any) (int, []byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return 0, nil, err
		}
		status, raw, err := c.do(ctx, method, path, body, nil, token, "", "")
		if err != nil {
			return 0, nil, err
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			c.invalidateToken()
			continue
		}
		if status >= 200 && status < 300 {
			if out != nil && len(bytes.TrimSpace(raw)) > 0 {
				if err := json.Unmarshal(raw, out); err != nil {
					return status, raw, errors.New("chatbackend: réponse Prosody invalide")
				}
			}
			return status, raw, nil
		}
		return status, raw, newSnikketAPIError(status, raw)
	}
	return 0, nil, errors.New("chatbackend: authentification admin Prosody impossible")
}

func isSnikketUserNotFound(status int, raw []byte) bool {
	bodyLower := strings.ToLower(string(raw))
	return status == http.StatusNotFound || (status >= 500 && (strings.Contains(bodyLower, "user not found") || strings.Contains(bodyLower, "user-not-found")))
}

func (c *snikketClient) getUser(ctx context.Context, localpart string) (snikketUser, bool, error) {
	status, raw, err := c.adminRequest(ctx, http.MethodGet, "/admin_api/users/"+url.PathEscape(localpart), nil, nil)
	if err != nil {
		// Snikket's admin API currently maps "user-not-found" to HTTP 500
		// with a human error page; treat both that and a clean 404 as absent.
		if isSnikketUserNotFound(status, raw) {
			return snikketUser{}, false, nil
		}
		return snikketUser{}, false, err
	}
	_ = status
	var user snikketUser
	if err := json.Unmarshal(raw, &user); err != nil {
		return snikketUser{}, false, errors.New("chatbackend: réponse utilisateur Prosody invalide")
	}
	if user.Username == "" {
		user.Username = localpart
	}
	return user, true, nil
}

func (c *snikketClient) createAccount(ctx context.Context, localpart, password string, roles, groupIDs []string) error {
	if roles == nil {
		roles = []string{}
	}
	if groupIDs == nil {
		groupIDs = []string{}
	}
	var invite struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	_, raw, err := c.adminRequest(ctx, http.MethodPost, "/admin_api/invites/account", map[string]any{
		"username": localpart,
		"roles":    roles,
		"groups":   groupIDs,
	}, &invite)
	if err != nil {
		return err
	}
	inviteID := strings.TrimSpace(invite.ID)
	if inviteID == "" {
		inviteID = strings.TrimSpace(invite.Token)
	}
	if inviteID == "" {
		// Some responses only expose the opaque invite id; re-read safely.
		var parsed map[string]any
		if json.Unmarshal(raw, &parsed) == nil {
			if v, ok := parsed["id"].(string); ok {
				inviteID = strings.TrimSpace(v)
			}
		}
	}
	if inviteID == "" {
		return errors.New("chatbackend: invitation compte Snikket sans jeton")
	}
	return c.registerWithInvite(ctx, localpart, password, inviteID)
}

func (c *snikketClient) updateUser(ctx context.Context, localpart, displayName, role string, enabled bool) error {
	payload := map[string]any{"username": localpart, "role": role}
	if strings.TrimSpace(displayName) != "" {
		payload["display_name"] = displayName
	}
	if _, _, err := c.adminRequest(ctx, http.MethodPut, "/admin_api/users/"+url.PathEscape(localpart), payload, nil); err != nil {
		return err
	}
	if _, _, err := c.adminRequest(ctx, http.MethodPatch, "/admin_api/users/"+url.PathEscape(localpart), map[string]any{"enabled": enabled}, nil); err != nil {
		return err
	}
	return nil
}

func (c *snikketClient) setEnabled(ctx context.Context, localpart string, enabled bool) error {
	status, raw, err := c.adminRequest(ctx, http.MethodPatch, "/admin_api/users/"+url.PathEscape(localpart), map[string]any{"enabled": enabled}, nil)
	if err != nil {
		if isSnikketUserNotFound(status, raw) {
			return nil
		}
		return err
	}
	return nil
}

func (c *snikketClient) deleteUser(ctx context.Context, localpart string) error {
	status, raw, err := c.adminRequest(ctx, http.MethodDelete, "/admin_api/users/"+url.PathEscape(localpart), nil, nil)
	if err != nil {
		if isSnikketUserNotFound(status, raw) {
			return nil
		}
		return err
	}
	return nil
}

func (c *snikketClient) resetPassword(ctx context.Context, localpart, password string) error {
	var invite struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	_, _, err := c.adminRequest(ctx, http.MethodPost, "/admin_api/invites/reset", map[string]any{"username": localpart}, &invite)
	if err != nil {
		return err
	}
	inviteID := strings.TrimSpace(invite.ID)
	if inviteID == "" {
		inviteID = strings.TrimSpace(invite.Token)
	}
	if inviteID == "" {
		return errors.New("chatbackend: invitation reset Snikket sans jeton")
	}
	return c.registerWithInvite(ctx, localpart, password, inviteID)
}

func (c *snikketClient) listGroups(ctx context.Context) ([]snikketGroup, error) {
	var groups []snikketGroup
	_, _, err := c.adminRequest(ctx, http.MethodGet, "/admin_api/groups", nil, &groups)
	if err != nil {
		return nil, err
	}
	return groups, nil
}

func (c *snikketClient) createGroup(ctx context.Context, name string) (snikketGroup, error) {
	var group snikketGroup
	_, _, err := c.adminRequest(ctx, http.MethodPost, "/admin_api/groups", map[string]any{"name": name, "create_muc": true}, &group)
	if err != nil {
		return snikketGroup{}, err
	}
	if group.ID == "" {
		return snikketGroup{}, errors.New("chatbackend: identifiant de groupe Snikket manquant")
	}
	return group, nil
}

func (c *snikketClient) addGroupMember(ctx context.Context, groupID, localpart string) error {
	_, _, err := c.adminRequest(ctx, http.MethodPut, "/admin_api/groups/"+url.PathEscape(groupID)+"/members/"+url.PathEscape(localpart), nil, nil)
	return err
}

func (c *snikketClient) removeGroupMember(ctx context.Context, groupID, localpart string) error {
	_, _, err := c.adminRequest(ctx, http.MethodDelete, "/admin_api/groups/"+url.PathEscape(groupID)+"/members/"+url.PathEscape(localpart), nil, nil)
	if err != nil {
		var apiErr *snikketAPIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			return nil
		}
		return err
	}
	return nil
}

func (c *snikketClient) healthCheck(ctx context.Context) bool {
	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	status, _, err := c.do(checkCtx, http.MethodGet, "/host_status_check", nil, nil, "", "", "")
	return err == nil && status == http.StatusOK
}
