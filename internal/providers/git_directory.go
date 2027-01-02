package providers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/directorysync"
	"github.com/philipota/minicloud/internal/domain"
)

type forgejoDirectoryClient struct {
	baseURL string
	user    string
	pass    string
	client  *http.Client
}

func newForgejoDirectoryClient(baseURL, user, pass string, client *http.Client) (*forgejoDirectoryClient, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("forgejo directory: URL API requise")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &forgejoDirectoryClient{baseURL: baseURL, user: user, pass: pass, client: client}, nil
}

func (c *forgejoDirectoryClient) do(ctx context.Context, method, path string, body any) (int, error) {
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, err
	}
	req.SetBasicAuth(c.user, c.pass)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

func (c *forgejoDirectoryClient) ensureUser(ctx context.Context, username, email, fullName string) error {
	pw, err := password()
	if err != nil {
		return err
	}
	status, err := c.do(ctx, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"username": username, "email": email, "full_name": fullName, "password": pw, "must_change_password": false,
	})
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 {
		return nil
	}
	if status != http.StatusConflict && status != http.StatusUnprocessableEntity {
		return fmt.Errorf("forgejo directory: create user %s: HTTP %d", username, status)
	}
	status, err = c.do(ctx, http.MethodPatch, "/api/v1/admin/users/"+url.PathEscape(username), map[string]any{
		"email": email, "full_name": fullName, "active": true, "prohibit_login": false,
	})
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 || status == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("forgejo directory: update user %s: HTTP %d", username, status)
}

func (c *forgejoDirectoryClient) disableUser(ctx context.Context, username string) error {
	status, err := c.do(ctx, http.MethodPatch, "/api/v1/admin/users/"+url.PathEscape(username), map[string]any{
		"active": false, "prohibit_login": true,
	})
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 || status == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("forgejo directory: disable user %s: HTTP %d", username, status)
}

func (c *forgejoDirectoryClient) deleteUser(ctx context.Context, username string) error {
	status, err := c.do(ctx, http.MethodDelete, "/api/v1/admin/users/"+url.PathEscape(username), nil)
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 || status == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("forgejo directory: delete user %s: HTTP %d", username, status)
}

func (c *forgejoDirectoryClient) ensureOrg(ctx context.Context, org string) error {
	status, err := c.do(ctx, http.MethodPost, "/api/v1/orgs", map[string]any{
		"username": org, "full_name": org, "visibility": "private",
	})
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return nil
	}
	return fmt.Errorf("forgejo directory: create org %s: HTTP %d", org, status)
}

func (c *forgejoDirectoryClient) ensureTeam(ctx context.Context, org, team, permission string) (int64, error) {
	status, err := c.do(ctx, http.MethodPost, "/api/v1/orgs/"+url.PathEscape(org)+"/teams", map[string]any{
		"name": team, "permission": permission,
		"units": []string{"repo.code", "repo.issues", "repo.pulls", "repo.releases", "repo.wiki"},
	})
	if err != nil {
		return 0, err
	}
	if status >= 200 && status < 300 {
		var created struct {
			ID int64 `json:"id"`
		}
		// The response body is not needed for mocked servers; look it up below.
		_ = created
	} else if status != http.StatusConflict && status != http.StatusUnprocessableEntity {
		return 0, fmt.Errorf("forgejo directory: create team %s/%s: HTTP %d", org, team, status)
	}
	status, body, err := c.doRead(ctx, http.MethodGet, "/api/v1/orgs/"+url.PathEscape(org)+"/teams", nil)
	if err != nil {
		return 0, err
	}
	if status >= 400 {
		return 0, fmt.Errorf("forgejo directory: list teams %s: HTTP %d", org, status)
	}
	var teams []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &teams); err != nil {
		return 0, fmt.Errorf("forgejo directory: decode teams: %w", err)
	}
	for _, t := range teams {
		if t.Name == team {
			return t.ID, nil
		}
	}
	return 0, fmt.Errorf("forgejo directory: team %s/%s introuvable", org, team)
}

func (c *forgejoDirectoryClient) doRead(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(io.LimitReader(resp.Body, 2<<20))
	return resp.StatusCode, buf.Bytes(), nil
}

func (c *forgejoDirectoryClient) setTeamMember(ctx context.Context, teamID int64, username string, member bool) error {
	method := http.MethodPut
	if !member {
		method = http.MethodDelete
	}
	status, err := c.do(ctx, method, fmt.Sprintf("/api/v1/teams/%d/members/%s", teamID, url.PathEscape(username)), nil)
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 || status == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("forgejo directory: membership team %d/%s: HTTP %d", teamID, username, status)
}

func gitDirectoryOrg(tenantUID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(tenantUID)))
	return "t-" + hex.EncodeToString(sum[:8])
}

func gitDirectoryUsername(account directorysync.Account) string {
	id := strings.TrimSpace(account.UID)
	if id == "" {
		id = strings.TrimSpace(account.ExternalID)
	}
	sum := sha256.Sum256([]byte(id))
	return "mc-" + hex.EncodeToString(sum[:8])
}

func gitDirectoryRole(account directorysync.Account) string {
	role := "read"
	for _, candidate := range []string{"admin", "write", "read"} {
		for _, r := range account.Roles {
			if strings.EqualFold(strings.TrimSpace(r), candidate) {
				role = candidate
				return role
			}
		}
	}
	return role
}

// SyncDirectory reconciles the desired MiniCloud directory accounts into the
// dedicated Forgejo resource using its admin API. It implements
// resources.DirectorySyncProvider.
func (p *gitProvider) SyncDirectory(ctx context.Context, r domain.Resource, desired directorysync.DesiredState) (directorysync.ApplyResult, error) {
	spec, err := parseGitSpec(r.Spec)
	if err != nil {
		return directorysync.ApplyResult{}, err
	}
	if spec.Admin == nil {
		return directorysync.ApplyResult{}, errors.New("forgejo directory: spec.admin requis")
	}
	vault, err := p.findVaultResource(ctx, r, spec.Vault)
	if err != nil {
		return directorysync.ApplyResult{}, err
	}
	adminPass, err := revealVaultNamedSecret(ctx, p.sec, r, vault, spec.Admin.PasswordSecret)
	if err != nil {
		return directorysync.ApplyResult{}, err
	}
	base := gitAPIBaseFor(p.stateDir, r, r.Outputs)
	if p.apiBase != nil {
		base = p.apiBase(r, r.Outputs)
	}
	client, err := newForgejoDirectoryClient(base, spec.Admin.Username, adminPass, providerForgejoHTTPClient(p.stateDir, r.Outputs, 15*time.Second))
	if err != nil {
		return directorysync.ApplyResult{}, err
	}
	org := gitDirectoryOrg(desired.TenantUID)
	if err := client.ensureOrg(ctx, org); err != nil {
		return directorysync.ApplyResult{}, err
	}
	teams := map[string]int64{}
	for _, role := range []string{"read", "write", "admin"} {
		id, err := client.ensureTeam(ctx, org, "role-"+role, role)
		if err != nil {
			return directorysync.ApplyResult{}, err
		}
		teams[role] = id
	}
	result := directorysync.ApplyResult{Processed: len(desired.Accounts)}
	for _, account := range desired.Accounts {
		username := gitDirectoryUsername(account)
		if strings.EqualFold(account.Status, "deleted") {
			if err := client.deleteUser(ctx, username); err != nil {
				result.Failed++
				return result, err
			}
			result.Succeeded++
			continue
		}
		if err := client.ensureUser(ctx, username, account.Email, account.Name); err != nil {
			result.Failed++
			return result, err
		}
		activeRole := gitDirectoryRole(account)
		if account.Disabled || strings.EqualFold(account.Status, "disabled") {
			if err := client.disableUser(ctx, username); err != nil {
				result.Failed++
				return result, err
			}
			result.Succeeded++
			continue
		}
		for role, teamID := range teams {
			if err := client.setTeamMember(ctx, teamID, username, role == activeRole); err != nil {
				result.Failed++
				return result, err
			}
		}
		result.Succeeded++
	}
	return result, nil
}
