package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/philipota/minicloud/internal/host"
	"github.com/philipota/minicloud/internal/lifecycle"
)

// resourceHostSetup bootstraps the first tenant on a freshly installed host by
// exchanging the one-time setup token for an owner service principal, then
// persisting the resulting platform credentials to `provider-credentials.json`
// (mode 0600) on the host. It never stores the client secret in non-sensitive
// state and never removes the tenant/credentials on destroy.
func resourceHostSetup() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceHostSetupCreate,
		ReadContext:   resourceHostSetupRead,
		DeleteContext: resourceHostSetupDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceHostSetupImport,
		},
		Schema: map[string]*schema.Schema{
			"prefix": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "Installation prefix on the host (default: provider host prefix)",
			},
			"state_dir": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "State directory on the host (default: read from install.json)",
			},
			"tenant": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Tenant name to bootstrap",
			},
			"admin_subject": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Administrator subject (e.g. login or email local part)",
			},
			"admin_email": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "Administrator email address",
			},
			"admin_groups": {
				Type:        schema.TypeList,
				Optional:    true,
				ForceNew:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Groups to assign the administrator to",
			},

			"tenant_uid":          {Type: schema.TypeString, Computed: true},
			"owner_principal_uid": {Type: schema.TypeString, Computed: true},
			"client_id":           {Type: schema.TypeString, Computed: true},
			"client_secret":       {Type: schema.TypeString, Computed: true, Sensitive: true},
			"endpoint":            {Type: schema.TypeString, Computed: true},
			"credentials_file":    {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceHostSetupCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	stateDir, listen, err := hostSetupResolve(ctx, t, d, m)
	if err != nil {
		return diag.FromErr(err)
	}
	credsPath := filepath.Join(stateDir, hostCredentialsFilename)

	// Idempotency / secret hygiene: if valid credentials already exist, adopt
	// them instead of re-running setup or overwriting a live clientSecret.
	if creds, ok, err := readHostCredentialsIfExists(ctx, t, credsPath); err != nil {
		return diag.FromErr(err)
	} else if ok {
		hostSetupApplyCreds(d, creds, credsPath)
		return nil
	}

	setupToken, err := hostSetupReadToken(ctx, t, stateDir)
	if err != nil {
		return diag.FromErr(err)
	}
	setupToken = strings.TrimSpace(setupToken)
	if setupToken == "" {
		return diag.Errorf("setup token missing at %s and no valid %s found; install the host and exchange the one-time setup token first",
			filepath.Join(stateDir, "setup.token"), credsPath)
	}

	if listen == "" {
		return diag.Errorf("cannot determine host listen address: %s has no `listen` value",
			filepath.Join(hostSetupPrefix(d, m), "install.json"))
	}
	endpoint, err := hostSetupEndpoint(listen)
	if err != nil {
		return diag.FromErr(err)
	}

	tenant := strings.TrimSpace(d.Get("tenant").(string))
	adminSubject := strings.TrimSpace(d.Get("admin_subject").(string))
	adminEmail := strings.TrimSpace(d.Get("admin_email").(string))
	adminGroups := hostSetupGroups(d)

	resp, err := hostSetupRequest(ctx, t, endpoint, setupToken, tenant, adminSubject, adminEmail, adminGroups)
	if err != nil {
		return diag.FromErr(err)
	}

	creds := &hostCredentials{
		Endpoint:          endpoint,
		Tenant:            tenant,
		TenantUID:         resp.Tenant.UID,
		OwnerPrincipalUID: resp.OwnerPrincipalUID,
		ClientID:          resp.ServicePrincipal.ClientID,
		ClientSecret:      resp.ServicePrincipal.ClientSecret,
	}
	raw, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return diag.FromErr(err)
	}
	if err := t.WriteFile(ctx, credsPath, raw, 0o600); err != nil {
		return diag.FromErr(fmt.Errorf("write host credentials %s: %w", credsPath, err))
	}

	hostSetupApplyCreds(d, creds, credsPath)
	return nil
}

func resourceHostSetupRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	stateDir, _, err := hostSetupResolve(ctx, t, d, m)
	if err != nil {
		return diag.FromErr(err)
	}
	credsPath := filepath.Join(stateDir, hostCredentialsFilename)

	creds, ok, err := readHostCredentialsIfExists(ctx, t, credsPath)
	if err != nil {
		return diag.FromErr(err)
	}
	if !ok {
		d.SetId("")
		return nil
	}
	hostSetupApplyCreds(d, creds, credsPath)

	// Verify the tenant still exists using the stored host credentials. The
	// verification client is always built from the on-host credentials and
	// dialed through the host transport, never from m.client: in a mixed
	// `endpoint` + `host` configuration m.client points at the explicit
	// endpoint, which is a different tenant identity than this resource.
	// A transient API failure must surface (keeping the ID) rather than clear
	// the resource.
	client, err := newHostCredentialClient(creds, t.Dial)
	if err != nil {
		return diag.FromErr(err)
	}
	tenants, err := client.ListTenants(ctx)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			d.SetId("")
			return nil
		}
		return diag.FromErr(err)
	}
	for _, tn := range tenants {
		if tn.UID == creds.TenantUID || tn.Name == creds.Tenant {
			return nil
		}
	}
	d.SetId("")
	return nil
}

func resourceHostSetupDelete(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
	// State-only removal: the tenant, its data, and the credentials file are
	// preserved. Full host cleanup belongs to minicloud_host_installation with
	// remove_state_on_destroy.
	d.SetId("")
	return nil
}

func resourceHostSetupImport(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return nil, err
	}
	stateDir, _, err := hostSetupResolve(ctx, t, d, m)
	if err != nil {
		return nil, err
	}
	credsPath := filepath.Join(stateDir, hostCredentialsFilename)
	creds, ok, err := readHostCredentialsIfExists(ctx, t, credsPath)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("credentials file %s not found", credsPath)
	}
	hostSetupApplyCreds(d, creds, credsPath)
	return []*schema.ResourceData{d}, nil
}

// hostSetupPrefix resolves the installation prefix: explicit resource value,
// then the provider host prefix, then the product default.
func hostSetupPrefix(d *schema.ResourceData, m *providerMeta) string {
	if v := strings.TrimSpace(d.Get("prefix").(string)); v != "" {
		return v
	}
	if m.hostPrefix != "" {
		return m.hostPrefix
	}
	return defaultHostPrefix
}

// hostSetupResolve returns the state directory and, when present, the listen
// address. The state directory comes from the explicit attribute, then
// install.json, then the provider host state dir, then the product default.
func hostSetupResolve(ctx context.Context, t host.Transport, d *schema.ResourceData, m *providerMeta) (stateDir, listen string, err error) {
	prefix := hostSetupPrefix(d, m)
	installCfg, found, err := hostSetupReadInstall(ctx, t, prefix)
	if err != nil {
		return "", "", err
	}

	stateDir = strings.TrimSpace(d.Get("state_dir").(string))
	if stateDir == "" && found {
		stateDir = strings.TrimSpace(installCfg.StateDir)
	}
	if stateDir == "" {
		if m.hostStateDir != "" {
			stateDir = m.hostStateDir
		} else {
			stateDir = defaultHostStateDir
		}
	}
	if found {
		listen = strings.TrimSpace(installCfg.Listen)
	}
	return stateDir, listen, nil
}

// hostSetupReadInstall reads `<prefix>/install.json` via the transport. A
// missing file is reported as found=false (not an error).
func hostSetupReadInstall(ctx context.Context, t host.Transport, prefix string) (lifecycle.InstallConfig, bool, error) {
	path := filepath.Join(prefix, "install.json")
	data, err := t.ReadFile(ctx, path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return lifecycle.InstallConfig{}, false, nil
		}
		return lifecycle.InstallConfig{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg lifecycle.InstallConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return lifecycle.InstallConfig{}, false, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, true, nil
}

// hostSetupReadToken returns the contents of `<stateDir>/setup.token`, or ""
// when the file is absent.
func hostSetupReadToken(ctx context.Context, t host.Transport, stateDir string) (string, error) {
	path := filepath.Join(stateDir, "setup.token")
	data, err := t.ReadFile(ctx, path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), nil
}

// readHostCredentialsIfExists returns the parsed credentials and whether they
// exist, reusing the shared strict reader.
func readHostCredentialsIfExists(ctx context.Context, t host.Transport, path string) (*hostCredentials, bool, error) {
	exists, err := t.Exists(ctx, path)
	if err != nil {
		return nil, false, fmt.Errorf("check host credentials %s: %w", path, err)
	}
	if !exists {
		return nil, false, nil
	}
	creds, err := readHostCredentials(ctx, t, path)
	if err != nil {
		return nil, false, err
	}
	return creds, true, nil
}

// hostSetupGroups flattens the admin_groups list attribute.
func hostSetupGroups(d *schema.ResourceData) []string {
	raw := d.Get("admin_groups").([]any)
	if len(raw) == 0 {
		return nil
	}
	groups := make([]string, 0, len(raw))
	for _, g := range raw {
		if s := strings.TrimSpace(g.(string)); s != "" {
			groups = append(groups, s)
		}
	}
	return groups
}

// hostSetupEndpoint normalizes the host listen address into a loopback HTTP
// base URL (mirroring lifecycle.HealthURL's 0.0.0.0/:: handling).
func hostSetupEndpoint(listen string) (string, error) {
	listen = strings.TrimSpace(listen)
	if listen == "" {
		return "", errors.New("host listen address is empty")
	}
	hostPort, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen, nil
	}
	if hostPort == "" || hostPort == "0.0.0.0" || hostPort == "::" {
		hostPort = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(hostPort, port), nil
}

// hostSetupResponse is the subset of the `POST /api/v1/setup` response that the
// provider persists to `provider-credentials.json`.
type hostSetupResponse struct {
	Tenant struct {
		UID  string `json:"uid"`
		Name string `json:"name"`
	} `json:"tenant"`
	OwnerPrincipalUID string `json:"ownerPrincipalUid"`
	ServicePrincipal  struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	} `json:"servicePrincipal"`
}

// hostSetupRequest POSTs the setup payload to the host's loopback API over the
// transport. The client secret is never logged or placed in process argv.
func hostSetupRequest(ctx context.Context, t host.Transport, endpoint, token, tenant, adminSubject, adminEmail string, adminGroups []string) (*hostSetupResponse, error) {
	body := map[string]any{
		"token":        token,
		"tenant":       tenant,
		"adminSubject": adminSubject,
	}
	if adminEmail != "" {
		body["adminEmail"] = adminEmail
	}
	if len(adminGroups) > 0 {
		body["adminGroups"] = adminGroups
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Transport: &http.Transport{DialContext: t.Dial},
		Timeout:   30 * time.Second,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1/setup", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("setup request to %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var env struct {
			Error struct {
				Code, Message string
			} `json:"error"`
		}
		_ = json.Unmarshal(respRaw, &env)
		msg := env.Error.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return nil, fmt.Errorf("setup failed (%d): %s", resp.StatusCode, msg)
	}

	var out hostSetupResponse
	if err := json.Unmarshal(respRaw, &out); err != nil {
		return nil, fmt.Errorf("parse setup response: %w", err)
	}
	return &out, nil
}

// hostSetupApplyCreds maps credentials onto the resource state. The secret is
// stored only in the sensitive client_secret attribute.
func hostSetupApplyCreds(d *schema.ResourceData, creds *hostCredentials, credsPath string) {
	d.SetId(creds.Tenant)
	_ = d.Set("tenant", creds.Tenant)
	_ = d.Set("tenant_uid", creds.TenantUID)
	_ = d.Set("owner_principal_uid", creds.OwnerPrincipalUID)
	_ = d.Set("client_id", creds.ClientID)
	_ = d.Set("client_secret", creds.ClientSecret)
	_ = d.Set("endpoint", creds.Endpoint)
	_ = d.Set("credentials_file", credsPath)
}
