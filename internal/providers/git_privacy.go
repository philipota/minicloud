package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

const (
	forgejoPrivacyPageLimit = 50
	forgejoPrivacyMaxPages  = 10000

	// MiniCloud Pipelines Tasks is the documented public read-only task
	// library required for cross-repository reusable workflows. It is the
	// only deliberate exception to the private-by-default Forgejo policy.
	tasksLibraryOrg        = "minicloud"
	tasksLibraryRepository = "minicloud/pipelines-tasks"
)

// Forgejo may still be starting or restarting right after
// simpleProvider.Apply ensures the unit. These bounds apply to each admin API
// call: ~20s total with 200ms→500ms backoff, aligned with retryTransient.
// They are package variables so tests can use fast retry schedules.
var (
	forgejoAPIRetryAttempts     = 45
	forgejoAPIRetryInitialDelay = 200 * time.Millisecond
	forgejoAPIRetryMaxDelay     = 500 * time.Millisecond
)

type forgejoAPIError struct {
	message   string
	retryable bool
}

func (e *forgejoAPIError) Error() string { return e.message }

func forgejoPermanentError(format string, args ...any) error {
	return &forgejoAPIError{message: fmt.Sprintf(format, args...), retryable: false}
}

func forgejoRetryableError(format string, args ...any) error {
	return &forgejoAPIError{message: fmt.Sprintf(format, args...), retryable: true}
}

// retryForgejoAdminAPI retries only transient admin API errors (transport
// errors, EOFs, 5xx). 4xx responses and local validation failures fail fast.
// Exhaustion returns the last sanitized error and never includes credentials
// or response bodies.
func retryForgejoAdminAPI(ctx context.Context, fn func() error) error {
	attempts := forgejoAPIRetryAttempts
	if attempts < 1 {
		attempts = 1
	}
	delay := forgejoAPIRetryInitialDelay
	if delay <= 0 {
		delay = time.Millisecond
	}
	maxDelay := forgejoAPIRetryMaxDelay
	if maxDelay < delay {
		maxDelay = delay
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err
		var apiErr *forgejoAPIError
		if !errors.As(err, &apiErr) || !apiErr.retryable {
			return err
		}
		if attempt == attempts || ctx.Err() != nil {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return lastErr
		case <-timer.C:
		}
		if delay < maxDelay {
			delay += 100 * time.Millisecond
			if delay > maxDelay {
				delay = maxDelay
			}
		}
	}
	return lastErr
}

type forgejoPrivacyReport struct {
	RepositoriesScanned  int
	RepositoriesUpdated  int
	OrganizationsScanned int
	OrganizationsUpdated int
	UsersScanned         int
	UsersUpdated         int
}

// sanitized returns only aggregate counts; entity names, emails and
// credentials never leave the provider through the migration report.
func (r forgejoPrivacyReport) sanitized() map[string]any {
	return map[string]any{
		"repositoriesScanned":  r.RepositoriesScanned,
		"repositoriesUpdated":  r.RepositoriesUpdated,
		"organizationsScanned": r.OrganizationsScanned,
		"organizationsUpdated": r.OrganizationsUpdated,
		"usersScanned":         r.UsersScanned,
		"usersUpdated":         r.UsersUpdated,
	}
}

type forgejoPrivacyClient struct {
	baseURL string
	user    string
	pass    string
	client  *http.Client
}

func newForgejoPrivacyClient(baseURL, username, password string, client *http.Client) (*forgejoPrivacyClient, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("URL API Forgejo indisponible")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &forgejoPrivacyClient{baseURL: baseURL, user: username, pass: password, client: client}, nil
}

func (c *forgejoPrivacyClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	return retryForgejoAdminAPI(ctx, func() error {
		return c.doJSONOnce(ctx, method, path, body, out)
	})
}

func (c *forgejoPrivacyClient) doJSONOnce(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return forgejoPermanentError("API Forgejo %s %s: corps invalide", method, path)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return forgejoPermanentError("API Forgejo %s %s: requête invalide", method, path)
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		// Never wrap the URL, request headers or underlying error here: they
		// may carry the admin username/password or connection details.
		if ctx.Err() != nil {
			return forgejoPermanentError("API Forgejo %s %s: requête échouée", method, path)
		}
		return forgejoRetryableError("API Forgejo %s %s: requête échouée", method, path)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		// Do not return the response body: a failing server may echo request
		// data or internal details. The status code is enough to diagnose.
		if resp.StatusCode >= 500 {
			return forgejoRetryableError("API Forgejo %s %s: HTTP %d", method, path, resp.StatusCode)
		}
		return forgejoPermanentError("API Forgejo %s %s: HTTP %d", method, path, resp.StatusCode)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		if ctx.Err() != nil {
			return forgejoPermanentError("API Forgejo %s %s: lecture réponse échouée", method, path)
		}
		return forgejoRetryableError("API Forgejo %s %s: lecture réponse échouée", method, path)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		if ctx.Err() != nil {
			return forgejoPermanentError("API Forgejo %s %s: réponse JSON invalide", method, path)
		}
		return forgejoRetryableError("API Forgejo %s %s: réponse JSON invalide", method, path)
	}
	return nil
}

type forgejoPrivacyRepo struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Private  bool   `json:"private"`
	Owner    struct {
		Login    string `json:"login"`
		Username string `json:"username"`
	} `json:"owner"`
}

type forgejoPrivacySearchResponse struct {
	OK   bool                 `json:"ok"`
	Data []forgejoPrivacyRepo `json:"data"`
}

type forgejoPrivacyOrg struct {
	Name                      string `json:"name"`
	Username                  string `json:"username"`
	FullName                  string `json:"full_name"`
	Description               string `json:"description"`
	Website                   string `json:"website"`
	Location                  string `json:"location"`
	Visibility                string `json:"visibility"`
	RepoAdminChangeTeamAccess bool   `json:"repo_admin_change_team_access"`
}

type forgejoPrivacyUser struct {
	Login      string `json:"login"`
	Email      string `json:"email"`
	Visibility string `json:"visibility"`
}

func (c *forgejoPrivacyClient) reconcile(ctx context.Context) (forgejoPrivacyReport, error) {
	var report forgejoPrivacyReport
	if err := c.reconcileRepositories(ctx, &report); err != nil {
		return report, err
	}
	if err := c.reconcileOrganizations(ctx, &report); err != nil {
		return report, err
	}
	if err := c.reconcileUsers(ctx, &report); err != nil {
		return report, err
	}
	return report, nil
}

func (c *forgejoPrivacyClient) reconcileRepositories(ctx context.Context, report *forgejoPrivacyReport) error {
	values := url.Values{}
	values.Set("private", "true")
	for page := 1; ; page++ {
		if page > forgejoPrivacyMaxPages {
			return errors.New("forgejo privacy: pagination des dépôts trop longue")
		}
		values.Set("limit", strconv.Itoa(forgejoPrivacyPageLimit))
		values.Set("page", strconv.Itoa(page))
		values.Set("sort", "id")
		values.Set("order", "asc")
		var response forgejoPrivacySearchResponse
		if err := c.doJSON(ctx, http.MethodGet, "/api/v1/repos/search?"+values.Encode(), nil, &response); err != nil {
			return fmt.Errorf("forgejo privacy: lister les dépôts: %w", err)
		}
		if len(response.Data) == 0 {
			return nil
		}
		for _, repo := range response.Data {
			report.RepositoriesScanned++
			owner := strings.TrimSpace(repo.Owner.Login)
			if owner == "" {
				owner = strings.TrimSpace(repo.Owner.Username)
			}
			name := strings.TrimSpace(repo.Name)
			if owner == "" || name == "" {
				parts := strings.SplitN(strings.TrimSpace(repo.FullName), "/", 2)
				if len(parts) == 2 {
					if owner == "" {
						owner = strings.TrimSpace(parts[0])
					}
					if name == "" {
						name = strings.TrimSpace(parts[1])
					}
				}
			}
			if owner == "" || name == "" {
				return errors.New("forgejo privacy: dépôt sans propriétaire ou nom")
			}
			fullName := strings.TrimSpace(repo.FullName)
			if fullName == "" {
				fullName = owner + "/" + name
			}
			if fullName == tasksLibraryRepository {
				if repo.Private {
					path := "/api/v1/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
					if err := c.doJSON(ctx, http.MethodPatch, path, map[string]any{"private": false}, nil); err != nil {
						return fmt.Errorf("forgejo privacy: publier la bibliothèque de tâches: %w", err)
					}
					report.RepositoriesUpdated++
				}
				continue
			}
			if repo.Private {
				continue
			}
			path := "/api/v1/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
			if err := c.doJSON(ctx, http.MethodPatch, path, map[string]any{"private": true}, nil); err != nil {
				return fmt.Errorf("forgejo privacy: privatiser un dépôt: %w", err)
			}
			report.RepositoriesUpdated++
		}
		if len(response.Data) < forgejoPrivacyPageLimit {
			return nil
		}
	}
}

func (c *forgejoPrivacyClient) reconcileOrganizations(ctx context.Context, report *forgejoPrivacyReport) error {
	values := url.Values{}
	for page := 1; ; page++ {
		if page > forgejoPrivacyMaxPages {
			return errors.New("forgejo privacy: pagination des organisations trop longue")
		}
		values.Set("limit", strconv.Itoa(forgejoPrivacyPageLimit))
		values.Set("page", strconv.Itoa(page))
		var orgs []forgejoPrivacyOrg
		if err := c.doJSON(ctx, http.MethodGet, "/api/v1/admin/orgs?"+values.Encode(), nil, &orgs); err != nil {
			return fmt.Errorf("forgejo privacy: lister les organisations: %w", err)
		}
		if len(orgs) == 0 {
			return nil
		}
		for _, org := range orgs {
			report.OrganizationsScanned++
			name := strings.TrimSpace(org.Name)
			if name == "" {
				name = strings.TrimSpace(org.Username)
			}
			if name == "" {
				return errors.New("forgejo privacy: organisation sans nom")
			}
			visibility := "private"
			if strings.EqualFold(name, tasksLibraryOrg) {
				visibility = "public"
			}
			if strings.EqualFold(strings.TrimSpace(org.Visibility), visibility) {
				continue
			}
			// PATCH /orgs/{org} replaces omitted string fields with empty
			// values, so echo the existing metadata while changing visibility.
			payload := map[string]any{
				"full_name":                     org.FullName,
				"description":                   org.Description,
				"website":                       org.Website,
				"location":                      org.Location,
				"visibility":                    visibility,
				"repo_admin_change_team_access": org.RepoAdminChangeTeamAccess,
			}
			path := "/api/v1/orgs/" + url.PathEscape(name)
			if err := c.doJSON(ctx, http.MethodPatch, path, payload, nil); err != nil {
				return fmt.Errorf("forgejo privacy: ajuster la visibilité d'une organisation: %w", err)
			}
			report.OrganizationsUpdated++
		}
		if len(orgs) < forgejoPrivacyPageLimit {
			return nil
		}
	}
}

func (c *forgejoPrivacyClient) reconcileUsers(ctx context.Context, report *forgejoPrivacyReport) error {
	values := url.Values{}
	for page := 1; ; page++ {
		if page > forgejoPrivacyMaxPages {
			return errors.New("forgejo privacy: pagination des utilisateurs trop longue")
		}
		values.Set("limit", strconv.Itoa(forgejoPrivacyPageLimit))
		values.Set("page", strconv.Itoa(page))
		var users []forgejoPrivacyUser
		if err := c.doJSON(ctx, http.MethodGet, "/api/v1/admin/users?"+values.Encode(), nil, &users); err != nil {
			return fmt.Errorf("forgejo privacy: lister les utilisateurs: %w", err)
		}
		if len(users) == 0 {
			return nil
		}
		for _, user := range users {
			report.UsersScanned++
			login := strings.TrimSpace(user.Login)
			if login == "" {
				return errors.New("forgejo privacy: utilisateur sans identifiant")
			}
			if strings.EqualFold(strings.TrimSpace(user.Visibility), "private") {
				continue
			}
			path := "/api/v1/admin/users/" + url.PathEscape(login)
			if err := c.doJSON(ctx, http.MethodPatch, path, map[string]any{"visibility": "private"}, nil); err != nil {
				return fmt.Errorf("forgejo privacy: privatiser un utilisateur: %w", err)
			}
			report.UsersUpdated++
		}
		if len(users) < forgejoPrivacyPageLimit {
			return nil
		}
	}
}

func (p *gitProvider) reconcileGitPrivacy(ctx context.Context, r domain.Resource, outputs map[string]any, username, password string) (map[string]any, error) {
	base := gitAPIBaseFor(p.stateDir, r, outputs)
	if p.apiBase != nil {
		base = p.apiBase(r, outputs)
	}
	client, err := newForgejoPrivacyClient(base, username, password, providerForgejoHTTPClient(p.stateDir, outputs, 15*time.Second))
	if err != nil {
		return nil, err
	}
	report, err := client.reconcile(ctx)
	if err != nil {
		return nil, err
	}
	return report.sanitized(), nil
}
