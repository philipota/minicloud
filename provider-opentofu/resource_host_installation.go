package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/philipota/minicloud/internal/host"
	"github.com/philipota/minicloud/internal/lifecycle"
)

// hostStagingBaseDir is the absolute base directory on the target host where
// release archives and binaries are staged before install/update. It is a
// package variable (not the provider's os.TempDir()) so tests can point it at
// a hermetic temp dir and never pollute the host's real /tmp.
var hostStagingBaseDir = "/tmp"

// resourceHostInstallation manages a MiniCloud control-plane installation on
// the target host by delegating lifecycle operations to the official
// `minicloudctl` binary extracted from the resolved release archive. It never
// re-implements install/update logic; it stages the archive and binary on the
// host via the transport and executes `minicloudctl system install|update|status`
// with a controlled argv.
func resourceHostInstallation() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceHostInstallationCreate,
		ReadContext:   resourceHostInstallationRead,
		UpdateContext: resourceHostInstallationUpdate,
		DeleteContext: resourceHostInstallationDelete,
		Schema: map[string]*schema.Schema{
			"prefix":      {Type: schema.TypeString, Optional: true, ForceNew: true, Default: defaultHostPrefix, Description: "Installation prefix on the host"},
			"state_dir":   {Type: schema.TypeString, Optional: true, ForceNew: true, Default: defaultHostStateDir, Description: "State directory on the host"},
			"systemd_dir": {Type: schema.TypeString, Optional: true, Default: defaultHostSystemdDir, Description: "systemd unit directory on the host"},

			"version":     {Type: schema.TypeString, Optional: true, Default: "latest", Description: "Release version to install (or `latest`)"},
			"archive":     {Type: schema.TypeString, Optional: true, Description: "Release archive path or URL"},
			"sha256":      {Type: schema.TypeString, Optional: true, Description: "Expected archive SHA-256 (required for remote archives)"},
			"github_repo": {Type: schema.TypeString, Optional: true, Description: "GitHub repository `owner/repo` for release discovery"},

			"listen":       {Type: schema.TypeString, Optional: true, Default: "127.0.0.1:8443", Description: "HTTP listen address"},
			"public_url":   {Type: schema.TypeString, Optional: true, Default: "https://localhost", Description: "Public URL"},
			"systemd":      {Type: schema.TypeBool, Optional: true, Default: true, Description: "Install and control a systemd unit"},
			"dns_listen":   {Type: schema.TypeString, Optional: true, Description: "DNS listen address"},
			"ingress_http": {Type: schema.TypeString, Optional: true, Description: "Ingress HTTP listen address"},
			"ingress_https": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Ingress HTTPS listen address",
			},
			"acme_email":                      {Type: schema.TypeString, Optional: true, Description: "ACME account email"},
			"tls_cert_file":                   {Type: schema.TypeString, Optional: true, Description: "Static TLS certificate file"},
			"tls_key_file":                    {Type: schema.TypeString, Optional: true, Description: "Static TLS private key file"},
			"public_ip":                       {Type: schema.TypeString, Optional: true, Description: "Public IP for dynamic DNS answers"},
			"internal_domain":                 {Type: schema.TypeString, Optional: true, Description: "Internal DNS domain served by the internal CA"},
			"public_ip_resolvers":             {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}, Description: "HTTP endpoints used to discover the dynamic public IP"},
			"ddns_interval_seconds":           {Type: schema.TypeInt, Optional: true, Description: "Public IP/DDNS refresh interval in seconds"},
			"ovh_dynhost_endpoint":            {Type: schema.TypeString, Optional: true, Description: "OVH DynHost update endpoint"},
			"ovh_dynhost_hostname":            {Type: schema.TypeString, Optional: true, Description: "OVH DynHost hostname"},
			"ovh_dynhost_login":               {Type: schema.TypeString, Optional: true, Description: "OVH DynHost login"},
			"ovh_dynhost_password_file":       {Type: schema.TypeString, Optional: true, Description: "File containing the OVH DynHost password"},
			"ovh_api_endpoint":                {Type: schema.TypeString, Optional: true, Description: "OVH API endpoint"},
			"ovh_api_zone":                    {Type: schema.TypeString, Optional: true, Description: "OVH DNS zone"},
			"ovh_api_subdomain":               {Type: schema.TypeString, Optional: true, Description: "OVH DNS record subdomain"},
			"ovh_api_application_key":         {Type: schema.TypeString, Optional: true, Description: "OVH API application key"},
			"ovh_api_application_secret_file": {Type: schema.TypeString, Optional: true, Description: "File containing the OVH API application secret"},
			"ovh_api_consumer_key_file":       {Type: schema.TypeString, Optional: true, Description: "File containing the OVH API consumer key"},
			"dns_providers_file":              {Type: schema.TypeString, Optional: true, Description: "File containing the JSON list of DNS/DDNS provider configurations"},

			"database_mode":      {Type: schema.TypeString, Optional: true, Description: "Control-plane database mode (sqlite -> PostgreSQL/MariaDB migration is supported in place)"},
			"database_dsn_file":  {Type: schema.TypeString, Optional: true, Description: "File containing the external database DSN"},
			"app_user":           {Type: schema.TypeString, Optional: true, Description: "Unix account owning container-generated files"},
			"app_group":          {Type: schema.TypeString, Optional: true, Description: "Unix group owning container-generated files"},
			"rootless":           {Type: schema.TypeBool, Optional: true, Default: false, Description: "Install as a rootless user systemd service (requires a non-root account; enables linger)"},
			"edge_enabled":       {Type: schema.TypeBool, Optional: true, Default: true, Description: "Enable automatic Corvus public edge protecting all public services"},
			"edge_image":         {Type: schema.TypeString, Optional: true, Description: "Pinned Corvus gateway container image"},
			"edge_http_port":     {Type: schema.TypeInt, Optional: true, Description: "Published Corvus edge HTTP port (unprivileged, default 8080)"},
			"edge_https_port":    {Type: schema.TypeInt, Optional: true, Description: "Published Corvus edge HTTPS port (unprivileged, default 8443)"},
			"edge_mqtt_tls_port": {Type: schema.TypeInt, Optional: true, Description: "Published Corvus edge MQTT TLS port (unprivileged, default 8883)"},
			"tls_termination": {
				Type: schema.TypeString, Optional: true, Default: "corvus",
				ValidateFunc: validation.StringInSlice([]string{"corvus", "minicloud"}, false),
				Description:  "Public TLS termination point: corvus (default) or minicloud",
			},
			"allow_platform_domain_overlap": {
				Type: schema.TypeBool, Optional: true, Default: false,
				Description: "Allow a tenant DNS zone that overlaps the platform hostname (admin opt-in; platform host/subdomains stay reserved for public resources)",
			},
			"edge_trusted_proxies": {
				Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString},
				Description: "Trusted upstream proxy IP/CIDR forwarding real client IPs to Corvus",
			},
			"edge_admin_email": {Type: schema.TypeString, Optional: true, Description: "Corvus bootstrap admin email"},
			"service_state": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "running",
				ValidateFunc: validation.StringInSlice([]string{"running", "stopped"}, false),
				Description:  "Desired service state: `running` or `stopped`",
			},
			"remove_state_on_destroy": {Type: schema.TypeBool, Optional: true, Default: false, Description: "Remove the state directory on destroy"},

			"current_version":  {Type: schema.TypeString, Computed: true},
			"previous_version": {Type: schema.TypeString, Computed: true},
			"healthy":          {Type: schema.TypeBool, Computed: true},
			"api_endpoint":     {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceHostInstallationCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	if diags := hostInstallationValidate(d); diags.HasError() {
		return diags
	}
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	if diags := hostInstallationApply(ctx, d, t, "install"); diags.HasError() {
		return diags
	}
	if err := hostInstallationReconcileService(ctx, t, d.Get("systemd").(bool), d.Get("rootless").(bool), d.Get("service_state").(string)); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceHostInstallationUpdate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	if diags := hostInstallationValidate(d); diags.HasError() {
		return diags
	}
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	if diags := hostInstallationApply(ctx, d, t, "update"); diags.HasError() {
		return diags
	}
	if err := hostInstallationReconcileService(ctx, t, d.Get("systemd").(bool), d.Get("rootless").(bool), d.Get("service_state").(string)); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

// hostInstallationApply resolves the archive locally, stages the archive and
// extracted `bin/minicloudctl` on the host, then runs `minicloudctl system
// install|update` with a controlled argv. For `update`, a version change runs
// `system update`; a config-only change falls back to `system install`
// (reconfigure), which the lifecycle manager handles transactionally.
func hostInstallationApply(ctx context.Context, d *schema.ResourceData, t host.Transport, verb string) diag.Diagnostics {
	fetched, version, diags := hostInstallationResolve(ctx, d)
	if diags.HasError() {
		return diags
	}
	if fetched.Cleanup != nil {
		defer fetched.Cleanup()
	}

	staged, err := hostStageArchive(ctx, t, fetched, version)
	if err != nil {
		return diag.FromErr(err)
	}
	defer staged.cleanup()

	sub := verb
	if verb == "update" {
		// A version change uses the transactional update path; a config-only
		// change reconfigures via install (same archive, same version). A
		// database engine migration is also handled by install, which performs
		// the logical export/import transaction around the engine switch.
		current := strings.TrimSpace(d.Get("current_version").(string))
		if current != "" && current != staged.version {
			sub = "update"
			if d.HasChange("database_mode") || d.HasChange("database_dsn_file") {
				sub = "install"
			}
		} else {
			sub = "install"
		}
	}

	args := hostInstallationArgs(d, staged.archivePath, staged.version, fetched.Sum)
	out, err := t.Run(ctx, staged.binPath, append([]string{"system", sub}, args...)...)
	if err != nil {
		return diag.FromErr(fmt.Errorf("minicloud system %s: %w", sub, err))
	}
	return hostInstallationApplyStatus(d, out)
}

func resourceHostInstallationRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	prefix := hostInstallationAttr(d, "prefix", defaultHostPrefix)
	bin := filepath.Join(prefix, "current", "bin", "minicloudctl")

	// Distinguish "no installation" from transport/execution errors. Only a
	// genuinely absent installation (the status binary is missing) clears the
	// ID; a transient SSH failure, permission error, or broken status output
	// must surface as a diagnostic so Terraform does not destroy/recreate.
	installed, err := t.Exists(ctx, bin)
	if err != nil {
		return diag.FromErr(fmt.Errorf("check installation at %s: %w", prefix, err))
	}
	if !installed {
		d.SetId("")
		return nil
	}

	out, err := t.Run(ctx, bin, "system", "status", "--prefix", prefix, "--json")
	if err != nil {
		return diag.FromErr(fmt.Errorf("read system status: %w", err))
	}
	st, err := parseHostStatus(out)
	if err != nil {
		return diag.FromErr(err)
	}
	applyHostStatus(d, st)
	// Reflect the actual service state so drift (e.g. a manually stopped unit)
	// is detected and reconciled on the next apply. With systemd=false there is
	// no unit to observe, so the configured value is left untouched.
	if d.Get("systemd").(bool) {
		_ = d.Set("service_state", mapServiceState(st.ServiceState))
	}
	return nil
}

func resourceHostInstallationDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	removeState := d.Get("remove_state_on_destroy").(bool)
	systemd := d.Get("systemd").(bool)
	rootless := d.Get("rootless").(bool)
	if err := hostInstallationDelete(ctx, t,
		hostInstallationAttr(d, "prefix", defaultHostPrefix),
		hostInstallationAttr(d, "state_dir", defaultHostStateDir),
		hostInstallationAttr(d, "systemd_dir", defaultHostSystemdDir),
		systemd, rootless, removeState); err != nil {
		return diag.FromErr(err)
	}
	d.SetId("")
	return nil
}

// hostInstallationValidate enforces the systemd/service_state contract.
func hostInstallationValidate(d *schema.ResourceData) diag.Diagnostics {
	if !d.Get("systemd").(bool) && d.Get("service_state").(string) == "running" {
		return diag.Errorf(`service_state = "running" requires systemd = true`)
	}
	httpPort, _ := d.Get("edge_http_port").(int)
	httpsPort, _ := d.Get("edge_https_port").(int)
	mqttPort, _ := d.Get("edge_mqtt_tls_port").(int)
	for name, port := range map[string]int{"edge_http_port": httpPort, "edge_https_port": httpsPort, "edge_mqtt_tls_port": mqttPort} {
		if port != 0 && (port < 1024 || port > 65535) {
			return diag.Errorf("%s must be an unprivileged port between 1024 and 65535", name)
		}
	}
	seen := map[int]string{}
	for _, item := range []struct {
		name string
		port int
	}{{"edge_http_port", httpPort}, {"edge_https_port", httpsPort}, {"edge_mqtt_tls_port", mqttPort}} {
		if item.port <= 0 {
			continue
		}
		if other, dup := seen[item.port]; dup {
			return diag.Errorf("%s and %s must be distinct", other, item.name)
		}
		seen[item.port] = item.name
	}
	return nil
}

func hostInstallationAttr(d *schema.ResourceData, key, def string) string {
	if v := strings.TrimSpace(d.Get(key).(string)); v != "" {
		return v
	}
	return def
}

// hostInstallationResolve resolves the archive locally and peeks its concrete
// version. Checksum validation happens inside lifecycle.ResolveArchive.
func hostInstallationResolve(ctx context.Context, d *schema.ResourceData) (*lifecycle.FetchedArchive, string, diag.Diagnostics) {
	archive := strings.TrimSpace(d.Get("archive").(string))
	sha := strings.TrimSpace(d.Get("sha256").(string))
	repo := strings.TrimSpace(d.Get("github_repo").(string))
	version := strings.TrimSpace(d.Get("version").(string))

	fetched, err := lifecycle.ResolveArchive(ctx, nil, archive, sha, repo, version)
	if err != nil {
		return nil, "", diag.FromErr(err)
	}
	peeked, err := lifecycle.PeekArchiveVersion(fetched.Path)
	if err != nil {
		fetched.Cleanup()
		return nil, "", diag.FromErr(fmt.Errorf("peek archive version: %w", err))
	}
	return fetched, peeked, nil
}

// hostStage is the on-host staging result for a release archive.
type hostStage struct {
	binPath     string // extracted minicloudctl binary on the host
	archivePath string // release archive on the host
	version     string // concrete release version
	cleanup     func()
}

// hostStageArchive extracts `bin/minicloudctl` locally (validating the archive via
// lifecycle.ExtractArchive), uploads the binary and the archive to a host temp
// dir, and returns the staged paths plus a cleanup function. Local temp files
// and the host staging dir are removed on every path via the returned cleanup.
func hostStageArchive(ctx context.Context, t host.Transport, fetched *lifecycle.FetchedArchive, expectedVersion string) (*hostStage, error) {
	extractDir, err := os.MkdirTemp("", "minicloud-provider-extract-*")
	if err != nil {
		return nil, err
	}
	extractedVersion, err := lifecycle.ExtractArchive(fetched.Path, extractDir)
	if err != nil {
		_ = os.RemoveAll(extractDir)
		return nil, fmt.Errorf("extract release archive: %w", err)
	}
	if !strings.EqualFold(extractedVersion, expectedVersion) {
		_ = os.RemoveAll(extractDir)
		return nil, fmt.Errorf("archive version %q differs from expected %q", extractedVersion, expectedVersion)
	}

	binData, err := os.ReadFile(filepath.Join(extractDir, "bin", "minicloudctl"))
	if err != nil {
		_ = os.RemoveAll(extractDir)
		return nil, fmt.Errorf("read extracted minicloudctl: %w", err)
	}
	archiveData, err := os.ReadFile(fetched.Path)
	if err != nil {
		_ = os.RemoveAll(extractDir)
		return nil, fmt.Errorf("read release archive: %w", err)
	}

	hostTmp := filepath.Join(hostStagingBaseDir, "minicloud-provider-"+randHex(8))
	if err := t.MkdirAll(ctx, hostTmp, 0o755); err != nil {
		_ = os.RemoveAll(extractDir)
		return nil, err
	}
	cleanup := func() {
		_ = t.RemoveAll(context.Background(), hostTmp)
		_ = os.RemoveAll(extractDir)
	}

	binPath := filepath.Join(hostTmp, "minicloudctl")
	if err := t.WriteFile(ctx, binPath, binData, 0o755); err != nil {
		cleanup()
		return nil, fmt.Errorf("stage minicloudctl binary: %w", err)
	}
	archivePath := filepath.Join(hostTmp, filepath.Base(fetched.Path))
	if err := t.WriteFile(ctx, archivePath, archiveData, 0o644); err != nil {
		cleanup()
		return nil, fmt.Errorf("stage release archive: %w", err)
	}

	return &hostStage{binPath: binPath, archivePath: archivePath, version: extractedVersion, cleanup: cleanup}, nil
}

// hostInstallationArgs builds the controlled argv for `minicloudctl system
// install|update`, mapping resource attributes to lifecycle flags. Secrets are
// never placed in argv; only paths and non-sensitive values are passed.
func hostInstallationArgs(d *schema.ResourceData, archivePath, version, sha string) []string {
	args := []string{
		"--prefix", hostInstallationAttr(d, "prefix", defaultHostPrefix),
		"--state-dir", hostInstallationAttr(d, "state_dir", defaultHostStateDir),
		"--systemd-dir", hostInstallationAttr(d, "systemd_dir", defaultHostSystemdDir),
		"--listen", hostInstallationAttr(d, "listen", "127.0.0.1:8443"),
		"--public-url", hostInstallationAttr(d, "public_url", "https://localhost"),
	}
	add := func(flag string, v any) {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			args = append(args, flag, s)
		}
	}
	add("--dns-listen", d.Get("dns_listen"))
	add("--ingress-http", d.Get("ingress_http"))
	add("--ingress-https", d.Get("ingress_https"))
	add("--acme-email", d.Get("acme_email"))
	add("--tls-cert", d.Get("tls_cert_file"))
	add("--tls-key", d.Get("tls_key_file"))
	add("--public-ip", d.Get("public_ip"))
	add("--internal-domain", d.Get("internal_domain"))
	if list, ok := d.Get("public_ip_resolvers").([]any); ok {
		for _, item := range list {
			if v, ok := item.(string); ok && strings.TrimSpace(v) != "" {
				args = append(args, "--public-ip-resolver", strings.TrimSpace(v))
			}
		}
	}
	if v, ok := d.Get("ddns_interval_seconds").(int); ok && v > 0 {
		add("--ddns-interval", fmt.Sprintf("%d", v))
	}
	add("--ovh-dynhost-endpoint", d.Get("ovh_dynhost_endpoint"))
	add("--ovh-dynhost-hostname", d.Get("ovh_dynhost_hostname"))
	add("--ovh-dynhost-login", d.Get("ovh_dynhost_login"))
	add("--ovh-dynhost-password-file", d.Get("ovh_dynhost_password_file"))
	add("--ovh-api-endpoint", d.Get("ovh_api_endpoint"))
	add("--ovh-api-zone", d.Get("ovh_api_zone"))
	add("--ovh-api-subdomain", d.Get("ovh_api_subdomain"))
	add("--ovh-api-application-key", d.Get("ovh_api_application_key"))
	add("--ovh-api-application-secret-file", d.Get("ovh_api_application_secret_file"))
	add("--ovh-api-consumer-key-file", d.Get("ovh_api_consumer_key_file"))
	add("--dns-providers-file", d.Get("dns_providers_file"))
	add("--database", d.Get("database_mode"))
	add("--database-dsn-file", d.Get("database_dsn_file"))
	add("--app-user", d.Get("app_user"))
	add("--app-group", d.Get("app_group"))
	if rootless, ok := d.Get("rootless").(bool); ok && rootless {
		args = append(args, "--rootless")
	}
	if enabled, ok := d.Get("edge_enabled").(bool); ok && !enabled {
		args = append(args, "--no-edge")
	}
	add("--edge-image", d.Get("edge_image"))
	if port, ok := d.Get("edge_http_port").(int); ok && port > 0 {
		add("--edge-http-port", fmt.Sprintf("%d", port))
	}
	if port, ok := d.Get("edge_https_port").(int); ok && port > 0 {
		add("--edge-https-port", fmt.Sprintf("%d", port))
	}
	if port, ok := d.Get("edge_mqtt_tls_port").(int); ok && port > 0 {
		add("--edge-mqtt-tls-port", fmt.Sprintf("%d", port))
	}
	add("--tls-termination", d.Get("tls_termination"))
	if allow, ok := d.Get("allow_platform_domain_overlap").(bool); ok && allow {
		args = append(args, "--allow-platform-domain-overlap")
	}
	if list, ok := d.Get("edge_trusted_proxies").([]any); ok {
		for _, item := range list {
			if v, ok := item.(string); ok && strings.TrimSpace(v) != "" {
				args = append(args, "--edge-trusted-proxy", strings.TrimSpace(v))
			}
		}
	}
	add("--edge-admin-email", d.Get("edge_admin_email"))
	add("--archive", archivePath)
	add("--sha256", sha)
	add("--version", version)

	if !d.Get("systemd").(bool) {
		args = append(args, "--no-systemd")
	} else if d.Get("service_state").(string) == "stopped" {
		args = append(args, "--no-start")
	}
	args = append(args, "--json")
	return args
}

// hostInstallationApplyStatus parses `minicloudctl system ... --json` output and
// maps it onto the resource state.
func hostInstallationApplyStatus(d *schema.ResourceData, out []byte) diag.Diagnostics {
	st, err := parseHostStatus(out)
	if err != nil {
		return diag.FromErr(err)
	}
	applyHostStatus(d, st)
	return nil
}

// parseHostStatus decodes `minicloudctl system ... --json` output.
func parseHostStatus(out []byte) (lifecycle.Status, error) {
	var st lifecycle.Status
	if err := json.Unmarshal(out, &st); err != nil {
		return lifecycle.Status{}, fmt.Errorf("parse `minicloudctl system` status: %w", err)
	}
	return st, nil
}

// applyHostStatus maps a parsed status onto the resource state (excluding
// service_state, which only Read reflects from the live system).
func applyHostStatus(d *schema.ResourceData, st lifecycle.Status) {
	prefix := strings.TrimSpace(st.Prefix)
	if prefix == "" {
		prefix = hostInstallationAttr(d, "prefix", defaultHostPrefix)
	}
	d.SetId(prefix)

	current := strings.TrimSpace(st.Current)
	if current == "" {
		current = strings.TrimSpace(st.Config.Version)
	}
	_ = d.Set("current_version", current)
	_ = d.Set("previous_version", strings.TrimSpace(st.Previous))
	if st.Healthy != nil {
		_ = d.Set("healthy", *st.Healthy)
	} else {
		_ = d.Set("healthy", false)
	}
	_ = d.Set("api_endpoint", strings.TrimRight(strings.TrimSpace(st.Config.PublicURL), "/"))
}

// mapServiceState maps the reported systemd `is-active` state onto the
// resource's `service_state` (running|stopped). An empty or non-active state is
// treated as stopped, so a failed unit is reconciled back to running.
func mapServiceState(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "active") {
		return "running"
	}
	return "stopped"
}

// hostInstallationReconcileService brings the systemd unit into the desired
// service_state using controlled systemctl operations (argv only, no shell
// interpolation). With systemd=false there is no unit to control, so it is a
// no-op; service_state = "running" is already rejected without systemd.
func hostInstallationSystemctlArgs(rootless bool, args ...string) []string {
	if rootless {
		return append([]string{"--user"}, args...)
	}
	return args
}

func hostInstallationReconcileService(ctx context.Context, t host.Transport, systemd, rootless bool, serviceState string) error {
	if !systemd {
		return nil
	}
	switch serviceState {
	case "running":
		if _, err := t.Run(ctx, "systemctl", hostInstallationSystemctlArgs(rootless, "enable", "minicloudd.service")...); err != nil {
			return fmt.Errorf("systemctl enable minicloudd.service: %w", err)
		}
		if _, err := t.Run(ctx, "systemctl", hostInstallationSystemctlArgs(rootless, "start", "minicloudd.service")...); err != nil {
			return fmt.Errorf("systemctl start minicloudd.service: %w", err)
		}
	case "stopped":
		if _, err := t.Run(ctx, "systemctl", hostInstallationSystemctlArgs(rootless, "stop", "minicloudd.service")...); err != nil {
			return fmt.Errorf("systemctl stop minicloudd.service: %w", err)
		}
		if _, err := t.Run(ctx, "systemctl", hostInstallationSystemctlArgs(rootless, "disable", "minicloudd.service")...); err != nil {
			return fmt.Errorf("systemctl disable minicloudd.service: %w", err)
		}
	default:
		return fmt.Errorf("invalid service_state %q", serviceState)
	}
	return nil
}

// hostInstallationDelete stops/disables the service and removes the release
// links, unit, and prefix; the state directory is removed only when requested.
func hostInstallationDelete(ctx context.Context, t host.Transport, prefix, stateDir, systemdDir string, systemd, rootless, removeState bool) error {
	if systemd {
		_, _ = t.Run(ctx, "systemctl", hostInstallationSystemctlArgs(rootless, "stop", "minicloudd.service")...)
		_, _ = t.Run(ctx, "systemctl", hostInstallationSystemctlArgs(rootless, "disable", "minicloudd.service")...)
		if err := t.RemoveAll(ctx, filepath.Join(systemdDir, "minicloudd.service")); err != nil {
			return err
		}
	}
	_ = t.RemoveAll(ctx, filepath.Join(prefix, "current"))
	_ = t.RemoveAll(ctx, filepath.Join(prefix, "previous"))
	if err := t.RemoveAll(ctx, prefix); err != nil {
		return err
	}
	if removeState {
		if err := t.RemoveAll(ctx, stateDir); err != nil {
			return err
		}
	}
	return nil
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(fmt.Sprintf("%d", os.Getpid())))
	}
	return hex.EncodeToString(b)
}
