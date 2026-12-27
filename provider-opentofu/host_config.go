package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/philipota/minicloud/internal/host"
)

const (
	defaultHostPrefix     = "/opt/minicloud"
	defaultHostStateDir   = "/var/lib/minicloud"
	defaultHostSystemdDir = "/etc/systemd/system"
)

const hostCredentialsFilename = "provider-credentials.json"

// hostSchema returns the nested `host` provider block. It configures the
// transport used to reach the target host for `minicloud_host_*` resources and
// for platform credentials discovery.
func hostSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeList,
		Optional: true,
		MaxItems: 1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"transport": {Type: schema.TypeString, Required: true, ValidateFunc: validation.StringInSlice([]string{"local", "ssh"}, false), Description: "Host transport: `local` or `ssh`"},
				"address":   {Type: schema.TypeString, Optional: true, Description: "SSH host address"},
				"port":      {Type: schema.TypeInt, Optional: true, Default: 22, Description: "SSH port"},
				"user":      {Type: schema.TypeString, Optional: true, Description: "SSH user"},
				"private_key_file": {
					Type:        schema.TypeString,
					Optional:    true,
					Description: "Path to the SSH private key file",
				},
				"private_key": {
					Type:        schema.TypeString,
					Optional:    true,
					Sensitive:   true,
					Description: "SSH private key material",
				},
				"known_hosts_file": {
					Type:        schema.TypeString,
					Optional:    true,
					Description: "Path to the SSH known_hosts file (required for ssh)",
				},
				"prefix":      {Type: schema.TypeString, Optional: true, Default: defaultHostPrefix, Description: "MiniCloud installation prefix on the host"},
				"state_dir":   {Type: schema.TypeString, Optional: true, Default: defaultHostStateDir, Description: "MiniCloud state directory on the host"},
				"systemd_dir": {Type: schema.TypeString, Optional: true, Default: defaultHostSystemdDir, Description: "systemd unit directory on the host"},
			},
		},
	}
}

// hostConfig is the resolved host block, with defaults applied.
type hostConfig struct {
	transport      string
	address        string
	port           int
	user           string
	privateKeyFile string
	privateKey     string
	knownHostsFile string
	prefix         string
	stateDir       string
	systemdDir     string
}

// hostCredentials is the on-host `provider-credentials.json` written by
// `minicloud_host_setup`. The format is internal to the product and mode 0600.
type hostCredentials struct {
	Endpoint          string `json:"endpoint"`
	Tenant            string `json:"tenant"`
	TenantUID         string `json:"tenantUid"`
	OwnerPrincipalUID string `json:"ownerPrincipalUid"`
	ClientID          string `json:"clientId"`
	ClientSecret      string `json:"clientSecret"`
}

func configureProvider(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
	endpoint := strings.TrimSpace(d.Get("endpoint").(string))
	token := d.Get("token").(string)
	clientID := d.Get("client_id").(string)
	clientSecret := d.Get("client_secret").(string)
	tenant := strings.TrimSpace(d.Get("tenant").(string))

	hostConfigured := hostBlockConfigured(d)

	var client *Client
	var transport host.Transport
	var hostPrefix, hostStateDir, hostSystemdDir string
	var hc *hostConfig

	if hostConfigured {
		var err error
		hc, err = hostConfigFromData(d)
		if err != nil {
			return nil, diag.FromErr(err)
		}
		// The host block's directory defaults apply to both host-only and
		// mixed endpoint+host configurations, so host resources resolve their
		// prefix/state_dir/systemd_dir consistently regardless of which
		// transport was selected.
		hostPrefix = hc.prefix
		hostStateDir = hc.stateDir
		hostSystemdDir = hc.systemdDir
	}

	switch {
	case endpoint != "":
		// Explicit API configuration: reach the endpoint directly. The host
		// transport is not created here, so endpoint-only resource usage never
		// depends on SSH reachability, even when a `host` block is also present.
		// `hc` is retained in the meta so host resources can construct the
		// transport lazily on demand.
		c, err := NewClient(endpoint, token, clientID, clientSecret)
		if err != nil {
			return nil, diag.FromErr(err)
		}
		client = c
	case hostConfigured:
		t, err := newHostTransport(hc)
		if err != nil {
			return nil, diag.FromErr(err)
		}
		transport = t

		// Discovery is best-effort: a missing credentials file means a
		// host-only (bootstrap) configuration; a present but invalid file is an
		// error, so a broken handoff fails clearly at configure.
		creds, found, err := discoverHostCredentials(ctx, transport, hostStateDir)
		if err != nil {
			return nil, diag.FromErr(err)
		}
		if found {
			c, err := newHostCredentialClient(creds, transport.Dial)
			if err != nil {
				return nil, diag.FromErr(err)
			}
			client = c
			if tenant == "" {
				// Prefer the immutable tenant UID from the host credentials so
				// renaming the tenant display name does not break API calls.
				tenant = strings.TrimSpace(creds.TenantUID)
				if tenant == "" {
					tenant = strings.TrimSpace(creds.Tenant)
				}
			}
		}
	default:
		return nil, diag.Errorf("no transport configured: set `endpoint` (with credentials) or the `host` block")
	}

	return &providerMeta{
		client:         client,
		tenant:         tenant,
		host:           transport,
		hostConfig:     hc,
		hostPrefix:     hostPrefix,
		hostStateDir:   hostStateDir,
		hostSystemdDir: hostSystemdDir,
	}, nil
}

func hostBlockConfigured(d *schema.ResourceData) bool {
	list, ok := d.Get("host").([]any)
	return ok && len(list) > 0
}

func hostConfigFromData(d *schema.ResourceData) (*hostConfig, error) {
	get := func(key, def string) string {
		v := strings.TrimSpace(d.Get("host.0." + key).(string))
		if v == "" {
			return def
		}
		return v
	}
	hc := &hostConfig{
		transport:      strings.TrimSpace(d.Get("host.0.transport").(string)),
		address:        get("address", ""),
		port:           d.Get("host.0.port").(int),
		user:           get("user", ""),
		privateKeyFile: get("private_key_file", ""),
		privateKey:     d.Get("host.0.private_key").(string),
		knownHostsFile: get("known_hosts_file", ""),
		prefix:         get("prefix", defaultHostPrefix),
		stateDir:       get("state_dir", defaultHostStateDir),
		systemdDir:     get("systemd_dir", defaultHostSystemdDir),
	}
	if hc.transport != "local" && hc.transport != "ssh" {
		return nil, fmt.Errorf("host transport must be \"local\" or \"ssh\", got %q", hc.transport)
	}
	return hc, nil
}

func newHostTransport(hc *hostConfig) (host.Transport, error) {
	switch hc.transport {
	case "local":
		return host.NewLocal(), nil
	case "ssh":
		return host.NewSSH(host.SSHConfig{
			Address:        hc.address,
			Port:           hc.port,
			User:           hc.user,
			PrivateKeyFile: hc.privateKeyFile,
			PrivateKey:     hc.privateKey,
			KnownHostsFile: hc.knownHostsFile,
		})
	default:
		return nil, fmt.Errorf("host transport %q non pris en charge", hc.transport)
	}
}

func discoverHostCredentials(ctx context.Context, t host.Transport, stateDir string) (*hostCredentials, bool, error) {
	path := filepath.Join(stateDir, hostCredentialsFilename)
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

func readHostCredentials(ctx context.Context, t host.Transport, path string) (*hostCredentials, error) {
	data, err := t.ReadFile(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("read host credentials %s: %w", path, err)
	}
	var creds hostCredentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("parse host credentials %s: %w", path, err)
	}
	if strings.TrimSpace(creds.Endpoint) == "" || strings.TrimSpace(creds.ClientID) == "" || strings.TrimSpace(creds.ClientSecret) == "" {
		return nil, fmt.Errorf("host credentials %s: endpoint, clientId and clientSecret are required", path)
	}
	return &creds, nil
}

// dialFunc matches host.Transport.Dial.
type dialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// newHostCredentialClient builds an API client that reaches the discovered
// endpoint by dialing through the host transport (loopback over SSH for remote
// hosts). Secrets from the credentials file never leave the provider memory.
func newHostCredentialClient(creds *hostCredentials, dial dialFunc) (*Client, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(creds.Endpoint), "/")
	if endpoint == "" {
		return nil, fmt.Errorf("host credentials: endpoint is required")
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("host credentials: invalid endpoint %q", creds.Endpoint)
	}
	if strings.TrimSpace(creds.ClientID) == "" || strings.TrimSpace(creds.ClientSecret) == "" {
		return nil, fmt.Errorf("host credentials: clientId and clientSecret are required")
	}
	dialHost := u.Host
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dial(ctx, network, dialHost)
		},
	}
	return &Client{
		endpoint:     endpoint,
		clientID:     strings.TrimSpace(creds.ClientID),
		clientSecret: creds.ClientSecret,
		http:         &http.Client{Transport: transport, Timeout: 30 * time.Second},
	}, nil
}
