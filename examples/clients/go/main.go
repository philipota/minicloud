// MiniCloud API client example (Go standard library only).
//
// Required environment variables:
//
//	MINICLOUD_CLIENT_ID, MINICLOUD_CLIENT_SECRET
//
// Optional:
//
//	MINICLOUD_URL (default http://127.0.0.1:8443), MINICLOUD_TENANT (default acme)
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

type meResponse struct {
	UID       string `json:"uid"`
	Kind      string `json:"kind"`
	TenantUID string `json:"tenantUid"`
	Name      string `json:"name"`
}

type project struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

type listResponse[T any] struct {
	Items []T `json:"items"`
}

type summary struct {
	Principal struct {
		UID       string `json:"uid"`
		Kind      string `json:"kind"`
		TenantUID string `json:"tenantUid"`
		Name      string `json:"name"`
	} `json:"principal"`
	Projects     []string `json:"projects"`
	CatalogCount int      `json:"catalogCount"`
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func requestJSON(client *http.Client, method, target, bearer string, body any, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, target, payload)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func main() {
	baseURL := strings.TrimRight(env("MINICLOUD_URL", "http://127.0.0.1:8443"), "/")
	tenant := env("MINICLOUD_TENANT", "acme")
	clientID := strings.TrimSpace(os.Getenv("MINICLOUD_CLIENT_ID"))
	clientSecret := strings.TrimSpace(os.Getenv("MINICLOUD_CLIENT_SECRET"))
	if clientID == "" || clientSecret == "" {
		fmt.Fprintln(os.Stderr, "MINICLOUD_CLIENT_ID et MINICLOUD_CLIENT_SECRET sont requis")
		os.Exit(2)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	var token tokenResponse
	if err := requestJSON(client, http.MethodPost, baseURL+"/api/v1/auth/token", "", map[string]string{
		"clientId": clientID, "clientSecret": clientSecret,
	}, &token); err != nil {
		fmt.Fprintln(os.Stderr, "authentification:", err)
		os.Exit(1)
	}
	if token.AccessToken == "" {
		fmt.Fprintln(os.Stderr, "réponse d'authentification sans access_token")
		os.Exit(1)
	}

	var me meResponse
	if err := requestJSON(client, http.MethodGet, baseURL+"/api/v1/me", token.AccessToken, nil, &me); err != nil {
		fmt.Fprintln(os.Stderr, "GET /api/v1/me:", err)
		os.Exit(1)
	}
	var projects listResponse[project]
	if err := requestJSON(client, http.MethodGet, baseURL+"/api/v1/tenants/"+url.PathEscape(tenant)+"/projects", token.AccessToken, nil, &projects); err != nil {
		fmt.Fprintln(os.Stderr, "GET projects:", err)
		os.Exit(1)
	}
	var catalog listResponse[json.RawMessage]
	if err := requestJSON(client, http.MethodGet, baseURL+"/api/v1/catalog", token.AccessToken, nil, &catalog); err != nil {
		fmt.Fprintln(os.Stderr, "GET catalog:", err)
		os.Exit(1)
	}

	var out summary
	out.Principal.UID = me.UID
	out.Principal.Kind = me.Kind
	out.Principal.TenantUID = me.TenantUID
	out.Principal.Name = me.Name
	out.Projects = make([]string, 0, len(projects.Items))
	for _, item := range projects.Items {
		out.Projects = append(out.Projects, item.Name)
	}
	out.CatalogCount = len(catalog.Items)
	raw, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(raw))
}
