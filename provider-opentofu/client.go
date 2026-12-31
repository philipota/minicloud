package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("API %d %s: %s", e.Status, e.Code, e.Message) }

// Is lets callers use errors.Is(err, ErrConflict) for HTTP 409 conflicts while
// retaining the typed APIError for status/code inspection.
func (e *APIError) Is(target error) bool {
	return target == ErrConflict && e.Status == http.StatusConflict
}

type Client struct {
	endpoint, token, clientID, clientSecret string
	http                                    *http.Client
	mu                                      sync.Mutex
	cached                                  string
	expires                                 time.Time
}

func NewClient(endpoint, token, clientID, clientSecret string) (*Client, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		return nil, errors.New("endpoint requis")
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("endpoint invalide")
	}
	if token == "" && (clientID == "" || clientSecret == "") {
		return nil, errors.New("token ou client_id/client_secret requis")
	}
	return &Client{endpoint: endpoint, token: token, clientID: clientID, clientSecret: clientSecret, http: &http.Client{Timeout: 5 * time.Minute}}, nil
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	if c.token != "" {
		return c.token, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cached != "" && time.Now().Before(c.expires) {
		return c.cached, nil
	}
	body, _ := json.Marshal(map[string]string{"clientId": c.clientID, "clientSecret": c.clientSecret})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/api/v1/auth/token", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", errors.New("échange token échoué")
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return "", errors.New("réponse token invalide")
	}
	if out.ExpiresIn <= 0 {
		out.ExpiresIn = 3600
	}
	c.cached = out.AccessToken
	c.expires = time.Now().Add(time.Duration(out.ExpiresIn-30) * time.Second)
	return c.cached, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, headers map[string]string, out any) (int, http.Header, error) {
	tok, err := c.accessToken(ctx)
	if err != nil {
		return 0, nil, err
	}
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		var env struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal(raw, &env)
		msg := env.Error.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		if resp.StatusCode == 404 {
			return resp.StatusCode, resp.Header, ErrNotFound
		}
		return resp.StatusCode, resp.Header, &APIError{Status: resp.StatusCode, Code: env.Error.Code, Message: msg}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, resp.Header, err
		}
	}
	return resp.StatusCode, resp.Header, nil
}

type Project struct {
	UID             string `json:"uid"`
	Name            string `json:"name"`
	TenantUID       string `json:"tenantUid,omitempty"`
	SubscriptionUID string `json:"subscriptionUid,omitempty"`
	Subscription    string `json:"subscription,omitempty"`
}
type ResourceGroup struct {
	UID        string `json:"uid"`
	Name       string `json:"name"`
	ProjectUID string `json:"projectUid,omitempty"`
}
type Operation struct {
	UID    string `json:"uid"`
	Status string `json:"status"`
	Error  string `json:"error"`
}
type Resource struct {
	UID           string            `json:"uid"`
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Project       string            `json:"project,omitempty"`
	ResourceGroup string            `json:"resourceGroup,omitempty"`
	Provider      string            `json:"provider"`
	Type          string            `json:"type"`
	Plan          string            `json:"plan"`
	Location      string            `json:"location"`
	Tags          map[string]string `json:"tags"`
	ETag          string            `json:"etag"`
	Spec          json.RawMessage   `json:"spec"`
	Outputs       map[string]any    `json:"outputs"`
	SecretRefs    map[string]string `json:"secretRefs"`
	Status        struct {
		ProvisioningState string `json:"provisioningState"`
		Health            string `json:"health"`
	} `json:"status"`
}
type RoleAssignment struct {
	UID          string `json:"uid"`
	PrincipalUID string `json:"principalUid"`
	Role         string `json:"role"`
	ScopeType    string `json:"scopeType"`
	ScopeUID     string `json:"scopeUid"`
	TenantUID    string `json:"tenantUid,omitempty"`
}
type ServicePrincipal struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}
type ServicePrincipalCreated struct {
	UID          string `json:"uid"`
	Name         string `json:"name"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

func (c *Client) CreateProject(ctx context.Context, tenant, name string) (Project, error) {
	var out Project
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/projects", map[string]string{"name": name}, nil, &out)
	return out, err
}
func (c *Client) ListProjects(ctx context.Context, tenant string) ([]Project, error) {
	var out struct {
		Items []Project `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/projects", nil, nil, &out)
	return out.Items, err
}
func (c *Client) DeleteProject(ctx context.Context, tenant, ref string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/projects/"+url.PathEscape(ref), nil, nil, nil)
	return err
}
func (c *Client) CreateResourceGroup(ctx context.Context, tenant, project, name string) (ResourceGroup, error) {
	var out ResourceGroup
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/projects/"+url.PathEscape(project)+"/resourceGroups", map[string]string{"name": name}, nil, &out)
	return out, err
}
func (c *Client) ListResourceGroups(ctx context.Context, tenant, project string) ([]ResourceGroup, error) {
	var out struct {
		Items []ResourceGroup `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/projects/"+url.PathEscape(project)+"/resourceGroups", nil, nil, &out)
	return out.Items, err
}
func (c *Client) DeleteResourceGroup(ctx context.Context, tenant, project, ref string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/projects/"+url.PathEscape(project)+"/resourceGroups/"+url.PathEscape(ref), nil, nil, nil)
	return err
}

func resourcePath(tenant, project, group, provider, typ, name string) string {
	return "/api/v1/tenants/" + url.PathEscape(tenant) + "/projects/" + url.PathEscape(project) + "/resourceGroups/" + url.PathEscape(group) + "/providers/" + url.PathEscape(provider) + "/" + url.PathEscape(typ) + "/" + url.PathEscape(name)
}
func (c *Client) PutResource(ctx context.Context, tenant, project, group, provider, typ, name string, payload map[string]any, etag string, replace bool) (Resource, Operation, error) {
	path := resourcePath(tenant, project, group, provider, typ, name)
	if replace {
		path += "?replace=true"
	}
	headers := map[string]string{}
	if etag != "" {
		headers["If-Match"] = `"` + strings.Trim(etag, `"`) + `"`
	}
	var out struct {
		Resource  Resource  `json:"resource"`
		Operation Operation `json:"operation"`
	}
	_, _, err := c.do(ctx, http.MethodPut, path, payload, headers, &out)
	return out.Resource, out.Operation, err
}
func (c *Client) GetResource(ctx context.Context, tenant, project, group, provider, typ, name string) (Resource, error) {
	var out Resource
	_, _, err := c.do(ctx, http.MethodGet, resourcePath(tenant, project, group, provider, typ, name), nil, nil, &out)
	return out, err
}
func (c *Client) DeleteResource(ctx context.Context, tenant, project, group, provider, typ, name, etag string) (Operation, error) {
	headers := map[string]string{}
	if etag != "" {
		headers["If-Match"] = `"` + strings.Trim(etag, `"`) + `"`
	}
	var out Operation
	_, _, err := c.do(ctx, http.MethodDelete, resourcePath(tenant, project, group, provider, typ, name), nil, headers, &out)
	return out, err
}

const (
	operationPollTimeout      = 30 * time.Minute
	operationPollInitialDelay = 200 * time.Millisecond
	operationPollMaxDelay     = 2 * time.Second
)

func isTerminalOperationStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "failed", "canceled", "cancelled":
		return true
	default:
		return false
	}
}

// RunOperation triggers an operation. When the server accepts it
// asynchronously (202), it polls the operation until a terminal status is
// reached; a synchronous 200 response is returned as-is for compatibility.
func (c *Client) RunOperation(ctx context.Context, uid string) (Operation, error) {
	var out Operation
	status, _, err := c.do(ctx, http.MethodPost, "/api/v1/operations/"+url.PathEscape(uid)+"/run", nil, nil, &out)
	if err != nil {
		return out, err
	}
	if status != http.StatusAccepted {
		return out, nil
	}
	if out.UID == "" {
		out.UID = uid
	}
	return c.waitOperationResult(ctx, out)
}

func (c *Client) waitOperationResult(ctx context.Context, op Operation) (Operation, error) {
	pollCtx, cancel := context.WithTimeout(ctx, operationPollTimeout)
	defer cancel()
	delay := operationPollInitialDelay
	for {
		if err := operationFailure(op); err != nil {
			return op, err
		}
		if isTerminalOperationStatus(op.Status) {
			return op, nil
		}
		if op.UID == "" {
			return op, fmt.Errorf("opération sans UID (statut %s)", op.Status)
		}
		if err := pollCtx.Err(); err != nil {
			return op, fmt.Errorf("attente de l'opération %s interrompue: %w", op.UID, err)
		}
		next, err := c.GetOperation(pollCtx, op.UID)
		if err != nil {
			return op, err
		}
		if next.UID == "" {
			next.UID = op.UID
		}
		op = next
		if err := operationFailure(op); err != nil {
			return op, err
		}
		if isTerminalOperationStatus(op.Status) {
			return op, nil
		}
		timer := time.NewTimer(delay)
		select {
		case <-pollCtx.Done():
			timer.Stop()
			return op, fmt.Errorf("attente de l'opération %s interrompue: %w", op.UID, pollCtx.Err())
		case <-timer.C:
		}
		delay *= 2
		if delay > operationPollMaxDelay {
			delay = operationPollMaxDelay
		}
	}
}
func (c *Client) CreateRoleAssignment(ctx context.Context, tenant, principalUID, role, scopeType, scopeUID string) (RoleAssignment, error) {
	var out RoleAssignment
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/roleAssignments", map[string]string{"principalUid": principalUID, "role": role, "scopeType": scopeType, "scopeUid": scopeUID}, nil, &out)
	return out, err
}
func (c *Client) ListRoleAssignments(ctx context.Context, tenant string) ([]RoleAssignment, error) {
	var out struct {
		Items []RoleAssignment `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/roleAssignments", nil, nil, &out)
	return out.Items, err
}
func (c *Client) DeleteRoleAssignment(ctx context.Context, tenant, uid string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/roleAssignments/"+url.PathEscape(uid), nil, nil, nil)
	return err
}
func (c *Client) CreateServicePrincipal(ctx context.Context, tenant, name string) (ServicePrincipalCreated, error) {
	var out ServicePrincipalCreated
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/servicePrincipals", map[string]string{"name": name}, nil, &out)
	if err == nil && out.UID == "" {
		out.UID = out.ClientID
	}
	return out, err
}
func (c *Client) ListServicePrincipals(ctx context.Context, tenant string) ([]ServicePrincipal, error) {
	var out struct {
		Items []ServicePrincipal `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/servicePrincipals", nil, nil, &out)
	return out.Items, err
}
func (c *Client) DeleteServicePrincipal(ctx context.Context, tenant, uid string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/servicePrincipals/"+url.PathEscape(uid), nil, nil, nil)
	return err
}

type Group struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}
type RoleDef struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	BuiltIn     bool     `json:"builtIn"`
}

func (c *Client) CreateGroup(ctx context.Context, tenant, name string) (Group, error) {
	var out Group
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/groups", map[string]string{"name": name}, nil, &out)
	return out, err
}
func (c *Client) ListGroups(ctx context.Context, tenant string) ([]Group, error) {
	var out struct {
		Items []Group `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/groups", nil, nil, &out)
	return out.Items, err
}
func (c *Client) DeleteGroup(ctx context.Context, tenant, uid string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/groups/"+url.PathEscape(uid), nil, nil, nil)
	return err
}
func (c *Client) CreateRole(ctx context.Context, name string, permissions []string) (RoleDef, error) {
	var out RoleDef
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/roles", map[string]any{"name": name, "permissions": permissions}, nil, &out)
	return out, err
}

func (c *Client) UpdateRole(ctx context.Context, name string, permissions []string) (RoleDef, error) {
	var out RoleDef
	_, _, err := c.do(ctx, http.MethodPut, "/api/v1/roles/"+url.PathEscape(name), map[string]any{"permissions": permissions}, nil, &out)
	return out, err
}
func (c *Client) ListRoles(ctx context.Context) ([]RoleDef, error) {
	var out struct {
		Items []RoleDef `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/roles", nil, nil, &out)
	return out.Items, err
}
func (c *Client) DeleteRole(ctx context.Context, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/roles/"+url.PathEscape(name), nil, nil, nil)
	return err
}

type Application struct {
	ClientID           string   `json:"clientId"`
	Name               string   `json:"name"`
	Public             bool     `json:"public"`
	Trusted            bool     `json:"trusted,omitempty"`
	ServicePrincipalID string   `json:"servicePrincipalId,omitempty"`
	RedirectURIs       []string `json:"redirectUris"`
	Scopes             []string `json:"scopes"`
	ClientCertificate  string   `json:"clientCertificate,omitempty"`
	RequiredPermission string   `json:"requiredPermission,omitempty"`
}

type ApplicationCreated struct {
	Application  Application `json:"application"`
	ClientSecret string      `json:"clientSecret"`
}

type ApplicationRole struct {
	Role        string `json:"role"`
	Description string `json:"description,omitempty"`
}

type ApplicationRoleMapping struct {
	Group string `json:"group"`
	Role  string `json:"role"`
}

func (c *Client) CreateApplication(ctx context.Context, tenant string, app Application) (ApplicationCreated, error) {
	var out ApplicationCreated
	body := map[string]any{"name": app.Name, "public": app.Public, "trusted": app.Trusted, "redirectUris": app.RedirectURIs, "scopes": app.Scopes}
	if strings.TrimSpace(app.ClientCertificate) != "" {
		body["clientCertificate"] = app.ClientCertificate
	}
	if strings.TrimSpace(app.RequiredPermission) != "" {
		body["requiredPermission"] = app.RequiredPermission
	}
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications", body, nil, &out)
	return out, err
}

func (c *Client) GetApplication(ctx context.Context, tenant, clientID string) (Application, error) {
	var out Application
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID), nil, nil, &out)
	return out, err
}

func (c *Client) ListApplications(ctx context.Context, tenant string) ([]Application, error) {
	var out struct {
		Items []Application `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications", nil, nil, &out)
	return out.Items, err
}

func (c *Client) DeleteApplication(ctx context.Context, tenant, clientID string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID), nil, nil, nil)
	return err
}

func (c *Client) CreateApplicationRole(ctx context.Context, tenant, clientID, role, description string) (ApplicationRole, error) {
	var out ApplicationRole
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID)+"/roles", map[string]any{"role": role, "description": description}, nil, &out)
	return out, err
}

func (c *Client) ListApplicationRoles(ctx context.Context, tenant, clientID string) ([]ApplicationRole, error) {
	var out struct {
		Items []ApplicationRole `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID)+"/roles", nil, nil, &out)
	return out.Items, err
}

func (c *Client) DeleteApplicationRole(ctx context.Context, tenant, clientID, role string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID)+"/roles/"+url.PathEscape(role), nil, nil, nil)
	return err
}

func (c *Client) CreateApplicationRoleMapping(ctx context.Context, tenant, clientID, group, role string) (ApplicationRoleMapping, error) {
	var out ApplicationRoleMapping
	_, _, err := c.do(ctx, http.MethodPost, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID)+"/roleMappings", map[string]any{"group": group, "role": role}, nil, &out)
	return out, err
}

func (c *Client) ListApplicationRoleMappings(ctx context.Context, tenant, clientID string) ([]ApplicationRoleMapping, error) {
	var out struct {
		Items []ApplicationRoleMapping `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID)+"/roleMappings", nil, nil, &out)
	return out.Items, err
}

func (c *Client) DeleteApplicationRoleMapping(ctx context.Context, tenant, clientID, group, role string) error {
	_, _, err := c.do(ctx, http.MethodDelete, "/api/v1/tenants/"+url.PathEscape(tenant)+"/applications/"+url.PathEscape(clientID)+"/roleMappings/"+url.PathEscape(group)+"/"+url.PathEscape(role), nil, nil, nil)
	return err
}

func (c *Client) ResourceAction(ctx context.Context, tenant, project, group, provider, typ, name, action string, params map[string]any) error {
	var op Operation
	_, _, err := c.do(ctx, http.MethodPost, resourcePath(tenant, project, group, provider, typ, name)+"/actions/"+url.PathEscape(action), params, nil, &op)
	if err != nil {
		return err
	}
	if op.Status == "Failed" {
		return fmt.Errorf("action %s échouée: %s", action, op.Error)
	}
	return nil
}

func (c *Client) PutVaultSecret(ctx context.Context, tenant, project, resourceGroup, vault, name, value string, rotate bool) error {
	action := "put-secret"
	if rotate {
		action = "rotate-secret"
	}
	return c.ResourceAction(ctx, tenant, project, resourceGroup, "security", "keyvault", vault, action, map[string]any{"name": name, "value": value})
}

func (c *Client) DeleteVaultSecret(ctx context.Context, tenant, project, resourceGroup, vault, name string) error {
	return c.ResourceAction(ctx, tenant, project, resourceGroup, "security", "keyvault", vault, "delete-secret", map[string]any{"name": name})
}

type Tenant struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

func (c *Client) ListTenants(ctx context.Context) ([]Tenant, error) {
	var out struct {
		Items []Tenant `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, "/api/v1/tenants", nil, nil, &out)
	return out.Items, err
}
