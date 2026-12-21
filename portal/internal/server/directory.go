package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	directoryUsersQuery  = `query DirectoryUsers { users { id email displayName firstName lastName groups { id displayName } } }`
	directoryGroupsQuery = `query DirectoryGroups { groups { id displayName users { id email displayName } } }`
)

type DirectoryGroupRef struct {
	ID          int    `json:"id"`
	DisplayName string `json:"display_name"`
}

type DirectoryMember struct {
	ID          string `json:"id"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"display_name"`
}

type DirectoryUser struct {
	ID          string              `json:"id"`
	Email       string              `json:"email,omitempty"`
	DisplayName string              `json:"display_name"`
	FirstName   string              `json:"first_name,omitempty"`
	LastName    string              `json:"last_name,omitempty"`
	Groups      []DirectoryGroupRef `json:"groups"`
	IsAdmin     bool                `json:"is_admin"`
}

type DirectoryGroup struct {
	ID           int               `json:"id"`
	DisplayName  string            `json:"display_name"`
	Members      []DirectoryMember `json:"members"`
	IsAdminGroup bool              `json:"is_admin_group"`
}

type directoryClient struct {
	upstream   string
	adminUser  string
	credential string
	client     *http.Client

	mu      sync.Mutex
	bearer  string
	expires time.Time
}

func newDirectoryClient(upstream, adminUser, adminPassword, caFile string) (*directoryClient, error) {
	upstream = strings.TrimRight(strings.TrimSpace(upstream), "/")
	parsed, err := url.Parse(upstream)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("URL LLDAP invalide: %q", upstream)
	}
	if strings.TrimSpace(adminUser) == "" {
		return nil, errors.New("utilisateur admin LLDAP requis")
	}
	if strings.TrimSpace(adminPassword) == "" {
		return nil, errors.New("mot de passe admin LLDAP requis")
	}
	httpClient, err := newHTTPClient(caFile, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return &directoryClient{
		upstream:   upstream,
		adminUser:  strings.TrimSpace(adminUser),
		credential: adminPassword,
		client:     httpClient,
	}, nil
}

func (c *directoryClient) invalidateToken(bearer string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.bearer == bearer {
		c.bearer = ""
		c.expires = time.Time{}
	}
}

func (c *directoryClient) tokenFor(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.bearer != "" && time.Now().Before(c.expires) {
		bearer := c.bearer
		c.mu.Unlock()
		return bearer, nil
	}
	c.mu.Unlock()

	loginBody := struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{Username: c.adminUser, Password: c.credential}
	payload, err := json.Marshal(loginBody)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.upstream+"/auth/simple/login", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("connexion LLDAP admin: %w", err)
	}
	defer resp.Body.Close()
	var loginResponse struct {
		JWT string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&loginResponse); err != nil {
		return "", fmt.Errorf("réponse login LLDAP invalide: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.TrimSpace(loginResponse.JWT) == "" {
		return "", fmt.Errorf("login LLDAP admin échoué (HTTP %d)", resp.StatusCode)
	}
	c.mu.Lock()
	c.bearer = loginResponse.JWT
	c.expires = time.Now().Add(15 * time.Minute)
	c.mu.Unlock()
	return loginResponse.JWT, nil
}

func (c *directoryClient) query(ctx context.Context, query string, dst any) error {
	payload, err := json.Marshal(map[string]any{"query": query})
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		bearer, err := c.tokenFor(ctx)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.upstream+"/api/graphql", bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+bearer)
		resp, err := c.client.Do(req)
		if err != nil {
			return fmt.Errorf("requête GraphQL LLDAP: %w", err)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_ = resp.Body.Close()
			c.invalidateToken(bearer)
			continue
		}
		var envelope struct {
			Data   json.RawMessage `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&envelope)
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("LLDAP GraphQL HTTP %d", resp.StatusCode)
		}
		if decodeErr != nil {
			return fmt.Errorf("réponse GraphQL LLDAP invalide: %w", decodeErr)
		}
		if len(envelope.Errors) > 0 {
			return fmt.Errorf("LLDAP GraphQL: %s", envelope.Errors[0].Message)
		}
		if len(envelope.Data) == 0 && string(envelope.Data) != "null" {
			return errors.New("réponse GraphQL LLDAP sans data")
		}
		if err := json.Unmarshal(envelope.Data, dst); err != nil {
			return fmt.Errorf("décodage GraphQL LLDAP: %w", err)
		}
		return nil
	}
	return errors.New("authentification LLDAP refusée")
}

type lldapGroupRef struct {
	ID          int    `json:"id"`
	DisplayName string `json:"displayName"`
}

type lldapUser struct {
	ID          string          `json:"id"`
	Email       string          `json:"email"`
	DisplayName string          `json:"displayName"`
	FirstName   string          `json:"firstName"`
	LastName    string          `json:"lastName"`
	Groups      []lldapGroupRef `json:"groups"`
}

type lldapGroupMember struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

type lldapGroup struct {
	ID          int                `json:"id"`
	DisplayName string             `json:"displayName"`
	Users       []lldapGroupMember `json:"users"`
}

func (c *directoryClient) listUsers(ctx context.Context) ([]DirectoryUser, error) {
	var data struct {
		Users []lldapUser `json:"users"`
	}
	if err := c.query(ctx, directoryUsersQuery, &data); err != nil {
		return nil, err
	}
	users := make([]DirectoryUser, 0, len(data.Users))
	for _, u := range data.Users {
		groups := make([]DirectoryGroupRef, 0, len(u.Groups))
		for _, g := range u.Groups {
			groups = append(groups, DirectoryGroupRef{ID: g.ID, DisplayName: g.DisplayName})
		}
		users = append(users, DirectoryUser{
			ID: u.ID, Email: u.Email, DisplayName: u.DisplayName,
			FirstName: u.FirstName, LastName: u.LastName, Groups: groups,
		})
	}
	sort.SliceStable(users, func(i, j int) bool {
		return strings.ToLower(users[i].ID) < strings.ToLower(users[j].ID)
	})
	return users, nil
}

func (c *directoryClient) listGroups(ctx context.Context) ([]DirectoryGroup, error) {
	var data struct {
		Groups []lldapGroup `json:"groups"`
	}
	if err := c.query(ctx, directoryGroupsQuery, &data); err != nil {
		return nil, err
	}
	groups := make([]DirectoryGroup, 0, len(data.Groups))
	for _, g := range data.Groups {
		members := make([]DirectoryMember, 0, len(g.Users))
		for _, m := range g.Users {
			members = append(members, DirectoryMember{ID: m.ID, Email: m.Email, DisplayName: m.DisplayName})
		}
		groups = append(groups, DirectoryGroup{ID: g.ID, DisplayName: g.DisplayName, Members: members})
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return strings.ToLower(groups[i].DisplayName) < strings.ToLower(groups[j].DisplayName)
	})
	return groups, nil
}
