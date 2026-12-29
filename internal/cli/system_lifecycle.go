package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/philipota/minicloud/internal/lifecycle"
)

type commandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

func (f commandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f(ctx, name, args...)
}

func cliLifecycleManager(env *Env) *lifecycle.Manager {
	m := lifecycle.NewManager()
	m.Out = env.Stdout
	if env.RunCommand != nil {
		m.Runner = commandRunner(env.RunCommand)
	}
	if env.HTTPClient != nil {
		m.HTTP = env.HTTPClient
	}
	return m
}

func defaultGitHubRepo(env *Env) string {
	if env.Getenv != nil {
		if v := strings.TrimSpace(env.Getenv("MINICLOUD_GITHUB_REPO")); v != "" {
			return v
		}
	}
	return "philipota/minicloud"
}

func printJSON(w interface{ Write([]byte) (int, error) }, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(raw))
	return err
}

func lifecycleFlags(env *Env, name string, args []string, opts *lifecycle.InstallOptions, repo *string, jsonOut *bool, tfrc *string) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.StringVar(&opts.Prefix, "prefix", "", "installation prefix (default /opt/minicloud; rootless ~/.local/opt/minicloud)")
	fs.StringVar(&opts.StateDir, "state-dir", "", "state directory (rootless default ~/.local/share/minicloud)")
	fs.StringVar(&opts.Listen, "listen", "", "HTTP listen address")
	fs.StringVar(&opts.PublicURL, "public-url", "", "public URL")
	fs.StringVar(&opts.AdminEmail, "admin-email", "", "admin email")
	fs.StringVar(&opts.SystemdDir, "systemd-dir", "", "systemd unit directory")
	fs.StringVar(&opts.DNSListen, "dns-listen", "", "DNS listen address")
	fs.StringVar(&opts.IngressHTTPListen, "ingress-http", "", "ingress HTTP listen address")
	fs.StringVar(&opts.IngressHTTPSListen, "ingress-https", "", "ingress HTTPS listen address")
	fs.StringVar(&opts.ACMEEmail, "acme-email", "", "ACME account email")
	fs.StringVar(&opts.TLSCertFile, "tls-cert", "", "static TLS certificate file")
	fs.StringVar(&opts.TLSKeyFile, "tls-key", "", "static TLS private key file")
	fs.StringVar(&opts.PublicIP, "public-ip", "", "public IP used by dynamic DNS answers (static override)")
	fs.StringVar(&opts.InternalDomain, "internal-domain", "", "internal DNS domain served with the internal CA (default home.lab)")
	fs.Func("public-ip-resolver", "HTTP endpoint used to discover the dynamic public IP (repeatable)", func(v string) error {
		if s := strings.TrimSpace(v); s != "" {
			opts.PublicIPResolvers = append(opts.PublicIPResolvers, s)
		}
		return nil
	})
	fs.IntVar(&opts.DDNSIntervalSeconds, "ddns-interval", 0, "DDNS/public IP refresh interval in seconds")
	fs.StringVar(&opts.OVHDynHostEndpoint, "ovh-dynhost-endpoint", "", "OVH DynHost update endpoint")
	fs.StringVar(&opts.OVHDynHostHostname, "ovh-dynhost-hostname", "", "OVH DynHost hostname to update")
	fs.StringVar(&opts.OVHDynHostLogin, "ovh-dynhost-login", "", "OVH DynHost login")
	fs.StringVar(&opts.OVHDynHostPasswordFile, "ovh-dynhost-password-file", "", "file containing the OVH DynHost password (0600)")
	fs.StringVar(&opts.OVHAPIEndpoint, "ovh-api-endpoint", "", "OVH API endpoint (default EU API)")
	fs.StringVar(&opts.OVHAPIZone, "ovh-api-zone", "", "OVH DNS zone managed through the OVH API")
	fs.StringVar(&opts.OVHAPISubDomain, "ovh-api-subdomain", "", "OVH DNS record subdomain to update (empty for apex)")
	fs.StringVar(&opts.OVHAPIApplicationKey, "ovh-api-application-key", "", "OVH API application key")
	fs.StringVar(&opts.OVHAPIApplicationSecretFile, "ovh-api-application-secret-file", "", "file containing the OVH API application secret (0600)")
	fs.StringVar(&opts.OVHAPIConsumerKeyFile, "ovh-api-consumer-key-file", "", "file containing the OVH API consumer key (0600)")
	fs.StringVar(&opts.DNSProvidersFile, "dns-providers-file", "", "JSON file listing DNS/DDNS provider configs (record providers, DynDNS2, RFC2136)")
	fs.StringVar(&opts.DatabaseMode, "database", "", "control-plane database: sqlite|mariadb|postgresql|mariadb-external|postgresql-external|tidb-external")
	fs.StringVar(&opts.DatabaseDSNFile, "database-dsn-file", "", "file containing external database DSN")
	fs.StringVar(&opts.AppUser, "app-user", "", "Unix account owning container-generated files (default app)")
	fs.StringVar(&opts.AppGroup, "app-group", "", "Unix group owning container-generated files (default primary group)")
	fs.BoolVar(&opts.NoEdge, "no-edge", false, "disable automatic Corvus public edge (not recommended)")
	fs.StringVar(&opts.EdgeImage, "edge-image", "", "pinned Corvus gateway image")
	fs.IntVar(&opts.EdgeHTTPPort, "edge-http-port", 0, "published edge HTTP port (unprivileged, default 8080)")
	fs.IntVar(&opts.EdgeHTTPSPort, "edge-https-port", 0, "published edge HTTPS port (unprivileged, default 8443)")
	fs.IntVar(&opts.EdgeMQTTTLSPort, "edge-mqtt-tls-port", 0, "published edge MQTT TLS port (unprivileged, default 8883)")
	fs.StringVar(&opts.TLSTermination, "tls-termination", "", "public TLS termination point: corvus (default) or minicloud")
	fs.BoolVar(&opts.AllowPlatformDomainOverlap, "allow-platform-domain-overlap", false, "allow an administrator-managed DNS zone overlapping the platform hostname")
	fs.Func("edge-trusted-proxy", "trusted upstream proxy IP/CIDR forwarding client IPs to Corvus (repeatable)", func(v string) error {
		if s := strings.TrimSpace(v); s != "" {
			opts.EdgeTrustedProxies = append(opts.EdgeTrustedProxies, s)
		}
		return nil
	})
	fs.StringVar(&opts.EdgeAdminEmail, "edge-admin-email", "", "Corvus bootstrap admin email")
	fs.StringVar(&opts.Archive, "archive", "", "release archive path or URL")
	fs.StringVar(&opts.SHA256, "sha256", "", "expected archive SHA-256")
	fs.StringVar(repo, "github-repo", "", "GitHub repository owner/repo")
	fs.StringVar(&opts.Version, "version", "latest", "release version or latest")
	fs.BoolVar(&opts.NoSystemd, "no-systemd", false, "do not install/control systemd unit")
	fs.BoolVar(&opts.Rootless, "rootless", false, "install as a rootless user systemd service (requires running without root)")
	fs.BoolVar(&opts.NoStart, "no-start", false, "do not start/restart service")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "print plan without modifying files")
	fs.BoolVar(&opts.RestoreState, "restore-state", false, "restore latest pre-update state snapshot on rollback")
	fs.BoolVar(&opts.Yes, "yes", false, "confirm destructive option")
	if jsonOut != nil {
		fs.BoolVar(jsonOut, "json", false, "JSON output")
	}
	if tfrc != nil {
		fs.StringVar(tfrc, "tfrc", "", "write OpenTofu CLI config file")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("arguments inattendus: %s", strings.Join(fs.Args(), " "))
	}
	if *repo == "" {
		*repo = defaultGitHubRepo(env)
	}
	return nil
}

func runSystemLifecycle(ctx context.Context, env Env, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, systemUsage)
		return 2
	}
	mgr := cliLifecycleManager(&env)
	var opts lifecycle.InstallOptions
	var repo, tfrc string
	var jsonOut bool
	sub := args[0]
	if sub == "provider" {
		if len(args) < 2 || args[1] != "install" {
			fmt.Fprintln(env.Stderr, "usage: minicloudctl system provider install [--prefix DIR] [--from-version VERSION] [--to DIR] [--tfrc FILE]")
			return 2
		}
		var to, fromVersion string
		fs := flag.NewFlagSet("system provider install", flag.ContinueOnError)
		fs.SetOutput(env.Stderr)
		fs.StringVar(&opts.Prefix, "prefix", "/opt/minicloud", "installation prefix")
		fs.StringVar(&fromVersion, "from-version", "", "release version to copy (default: current symlink)")
		fs.StringVar(&to, "to", "", "OpenTofu filesystem mirror directory")
		fs.StringVar(&tfrc, "tfrc", "", "write OpenTofu CLI config file")
		if err := fs.Parse(args[2:]); err != nil {
			return 2
		}
		path, err := mgr.ProviderInstall(ctx, opts.Prefix, fromVersion, to, tfrc)
		if err != nil {
			fmt.Fprintln(env.Stderr, err)
			return 1
		}
		fmt.Fprintln(env.Stdout, path)
		if tfrc != "" {
			fmt.Fprintf(env.Stdout, "export TF_CLI_CONFIG_FILE=%s\n", tfrc)
		}
		return 0
	}
	if err := lifecycleFlags(&env, "system "+sub, args[1:], &opts, &repo, &jsonOut, &tfrc); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	switch sub {
	case "install":
		st, err := mgr.Install(ctx, opts)
		if err != nil {
			fmt.Fprintln(env.Stderr, err)
			return 1
		}
		printStatus(env, st, jsonOut)
		return 0
	case "update":
		st, err := mgr.Update(ctx, opts)
		if err != nil {
			fmt.Fprintln(env.Stderr, err)
			return 1
		}
		printStatus(env, st, jsonOut)
		return 0
	case "rollback":
		st, err := mgr.Rollback(ctx, opts)
		if err != nil {
			fmt.Fprintln(env.Stderr, err)
			return 1
		}
		printStatus(env, st, jsonOut)
		return 0
	case "status":
		st, err := mgr.Status(ctx, opts.Prefix)
		if err != nil {
			fmt.Fprintln(env.Stderr, err)
			return 1
		}
		printStatus(env, st, jsonOut)
		return 0
	default:
		fmt.Fprintln(env.Stderr, systemUsage)
		return 2
	}
}

func printStatus(env Env, st lifecycle.Status, asJSON bool) {
	if asJSON {
		_ = printJSON(env.Stdout, st)
		return
	}
	fmt.Fprintf(env.Stdout, "prefix: %s\ncurrent: %s\nprevious: %s\nversion: %s\nstate: %s\nlisten: %s\nhealth: %s\n",
		st.Prefix, st.Current, st.Previous, st.Config.Version, st.Config.StateDir, st.Config.Listen, st.HealthURL)
	if st.Config.DatabaseMode != "" {
		fmt.Fprintf(env.Stdout, "database: %s\n", st.Config.DatabaseMode)
	}
	if st.ServiceState != "" {
		fmt.Fprintf(env.Stdout, "service: %s\n", st.ServiceState)
	}
	if st.DatabaseState != "" {
		fmt.Fprintf(env.Stdout, "databaseState: %s\n", st.DatabaseState)
	}
	if st.Healthy != nil {
		fmt.Fprintf(env.Stdout, "healthy: %v\n", *st.Healthy)
	}
	if st.SetupToken != "" {
		fmt.Fprintf(env.Stdout, "setupToken: %s\nsetupUrl: %s/api/v1/setup\n", st.SetupToken, strings.TrimRight(st.Config.PublicURL, "/"))
	}
}

var _ = os.Stdout
var _ = filepath.Base
