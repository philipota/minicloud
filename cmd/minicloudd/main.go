package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mholt/acmez/v3"

	"github.com/philipota/minicloud/internal/bootstrap"
	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/ddns"
	"github.com/philipota/minicloud/internal/dnsserver"
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/ingress"
	"github.com/philipota/minicloud/internal/meetbackend"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/registry"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/version"
)

func splitInternalDomains(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func loadDNSProviderConfigs(cfg bootstrap.Config, stateDir string) ([]ddns.ProviderConfig, error) {
	configs := append([]ddns.ProviderConfig{}, cfg.DNSProviders...)
	file := strings.TrimSpace(cfg.DNSProvidersFile)
	if file != "" {
		path := file
		if !filepath.IsAbs(path) {
			path = filepath.Join(stateDir, path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("lecture %s: %w", path, err)
		}
		var list []ddns.ProviderConfig
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("configuration DNS providers invalide: %w", err)
		}
		configs = append(configs, list...)
	}
	// Legacy OVH fields remain supported and map to the generic provider model.
	if strings.TrimSpace(cfg.OVHDynHostHostname) != "" {
		pc := ddns.ProviderConfig{
			Name: "ovh-dynhost-legacy", Provider: "ovh-dynhost", Hostname: cfg.OVHDynHostHostname,
			Endpoint: cfg.OVHDynHostEndpoint, UpdateIP: true,
			Options: map[string]string{"username": cfg.OVHDynHostLogin},
		}
		if strings.TrimSpace(cfg.OVHDynHostPasswordFile) != "" {
			pc.SecretFiles = map[string]string{"password": cfg.OVHDynHostPasswordFile}
		}
		pc.SecretEnv = map[string]string{"password": "MINICLOUD_OVH_DYNHOST_PASSWORD"}
		configs = append(configs, pc)
	}
	if strings.TrimSpace(cfg.OVHAPIZone) != "" {
		hostname := strings.TrimSpace(cfg.OVHAPISubDomain)
		zone := strings.TrimSpace(cfg.OVHAPIZone)
		if hostname == "" {
			hostname = zone
		} else if !strings.HasSuffix(hostname, "."+zone) {
			hostname = hostname + "." + zone
		}
		pc := ddns.ProviderConfig{
			Name: "ovh-api-legacy", Provider: "ovh", Zone: zone, Hostname: hostname,
			Endpoint: cfg.OVHAPIEndpoint, UpdateIP: true, DNS01: true,
			Options: map[string]string{
				"applicationKey": cfg.OVHAPIApplicationKey,
				"subDomain":      cfg.OVHAPISubDomain,
			},
			SecretFiles: map[string]string{
				"applicationSecret": cfg.OVHAPIApplicationSecretFile,
				"consumerKey":       cfg.OVHAPIConsumerKeyFile,
			},
			SecretEnv: map[string]string{
				"applicationSecret": "MINICLOUD_OVH_API_APP_SECRET",
				"consumerKey":       "MINICLOUD_OVH_API_CONSUMER_KEY",
			},
		}
		configs = append(configs, pc)
	}
	resolved := make([]ddns.ProviderConfig, 0, len(configs))
	for _, pc := range configs {
		if strings.TrimSpace(pc.Provider) == "" {
			return nil, fmt.Errorf("provider DNS sans champ provider")
		}
		if strings.TrimSpace(pc.Name) == "" {
			pc.Name = pc.Provider
		}
		r, err := pc.ResolveSecrets(stateDir)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, r)
	}
	return resolved, nil
}

func buildDNSProviders(cfg bootstrap.Config, stateDir string) ([]ddns.Target, *ingress.DNS01Router, error) {
	configs, err := loadDNSProviderConfigs(cfg, stateDir)
	if err != nil {
		return nil, nil, err
	}
	var targets []ddns.Target
	router := &ingress.DNS01Router{}
	for _, pc := range configs {
		hostname := strings.TrimSpace(pc.Hostname)
		if hostname == "" {
			hostname = strings.TrimSpace(pc.Options["hostname"])
		}
		shouldUpdate := pc.UpdateIP || (hostname != "" && !pc.DNS01)
		if shouldUpdate {
			if hostname == "" {
				return nil, nil, fmt.Errorf("provider %s: hostname requis pour la mise à jour d'IP", pc.Name)
			}
			updater, err := ddns.BuildUpdater(pc)
			if err != nil {
				return nil, nil, fmt.Errorf("provider %s: %w", pc.Name, err)
			}
			targets = append(targets, ddns.Target{Hostname: hostname, Updater: updater})
		}
		if pc.DNS01 {
			adapter, err := ddns.BuildDNS01Provider(pc)
			if err != nil {
				return nil, nil, fmt.Errorf("provider %s (DNS-01): %w", pc.Name, err)
			}
			router.Routes = append(router.Routes, ingress.DNS01Route{Zone: pc.Zone, Provider: adapter})
		}
	}
	var dns01 *ingress.DNS01Router
	if len(router.Routes) > 0 {
		dns01 = router
	}
	return targets, dns01, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version.Version)
		return
	}
	fs := flag.NewFlagSet("minicloudd", flag.ExitOnError)
	state := fs.String("state-dir", os.Getenv("MINICLOUD_STATE_DIR"), "state directory")
	_ = fs.Parse(os.Args[1:])
	if *state == "" {
		*state = "/var/lib/minicloud"
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	cfg, err := bootstrap.LoadConfig(*state)
	if err != nil {
		log.Fatal(err)
	}
	pkiMgr, err := pki.NewManager(*state)
	if err != nil {
		log.Fatal(err)
	}
	if err := pkiMgr.Ensure(); err != nil {
		log.Fatalf("pki interne: %v", err)
	}
	srv, err := bootstrap.OpenServerWithPKI(ctx, *state, pkiMgr)
	if err != nil {
		log.Fatal(err)
	}
	engine, err := bootstrap.OpenController(ctx, *state)
	if err != nil {
		log.Fatal(err)
	}
	go engine.Run(ctx)
	go srv.RunMaintenance(ctx, time.Hour)
	httpSrv := &http.Server{Addr: cfg.ListenAddr, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	dnsAddr := cfg.DNSListen
	if envAddr := os.Getenv("MINICLOUD_DNS_ADDR"); envAddr != "" {
		dnsAddr = envAddr
	}
	useIngress := cfg.IngressHTTPListen != "" || cfg.IngressHTTPSListen != ""
	var sharedStore *store.Store
	if dnsAddr != "" || useIngress {
		st, _, err := database.OpenStateStore(ctx, *state)
		if err != nil {
			log.Fatal(err)
		}
		sharedStore = st
	}
	var dnsHandler *dnsserver.Handler
	if dnsAddr != "" {
		dnsHandler = dnsserver.NewWithOptions(sharedStore, dnsserver.Options{PublicIP: cfg.PublicIP})
		go func() {
			if err := dnsHandler.Run(ctx, dnsAddr); err != nil {
				log.Printf("dns server: %v", err)
			}
		}()
		log.Printf("MiniCloud DNS listening (%s)", dnsAddr)
	}
	ddnsTargets, dns01Provider, err := buildDNSProviders(cfg, *state)
	if err != nil {
		log.Fatalf("dns providers: %v", err)
	}
	if cfg.PublicIP != "" || len(cfg.PublicIPResolvers) > 0 || len(ddnsTargets) > 0 {
		svc := &ddns.Service{
			Resolver: &ddns.Resolver{Static: net.ParseIP(strings.TrimSpace(cfg.PublicIP)), URLs: cfg.PublicIPResolvers},
			Targets:  ddnsTargets,
			OnIP: func(ip net.IP) {
				if dnsHandler != nil {
					dnsHandler.SetPublicIP(ip)
				}
			},
			Interval: time.Duration(cfg.DDNSIntervalSeconds) * time.Second,
			StateDir: *state,
			Logf:     log.Printf,
		}
		go svc.Run(ctx)
	}
	if useIngress {
		ing := ingress.New()
		if cfg.EdgeEnabled {
			if err := ing.ConfigureTrustedProxies([]string{"127.0.0.1/32", "::1/128"}); err != nil {
				log.Printf("ingress: trusted proxies edge: %v", err)
			}
			if host := publicHostname(cfg.PublicURL); host != "" {
				staticRoutes := platformStaticRouteConfigs(host, cfg.ListenAddr, meetbackend.PlatformEmbeddedEnabled(), srv.SharedChatWebTarget())
				if dep, derr := registry.LoadDeployment(*state); derr == nil && dep.EndpointHost() != "" && dep.BaseURL != "" {
					staticRoutes[dep.EndpointHost()] = ingress.RouteConfig{Target: dep.BaseURL, Profile: "registry"}
				}
				if err := ing.SetStaticRouteConfigs(staticRoutes); err != nil {
					log.Printf("ingress: route plateforme: %v", err)
				}
			}
		}
		internalDomains := splitInternalDomains(cfg.InternalDomain)
		if pkiMgr != nil {
			ing.ConfigureInternalCA(pkiMgr, internalDomains)
		}
		acmeEnabled := cfg.TLSTermination == edge.TLSTerminationMinicloud && cfg.IngressHTTPSListen != "" && cfg.ACMEEmail != "" && !(cfg.TLSCertFile != "" && cfg.TLSKeyFile != "")
		go func() {
			var dns01Solver acmez.Solver
			if dns01Provider != nil {
				dns01Solver = &ingress.DNS01Solver{Provider: dns01Provider}
			}
			if err := ing.Run(ctx, ingress.Config{
				HTTPAddr: cfg.IngressHTTPListen, HTTPSAddr: cfg.IngressHTTPSListen, StateDir: *state,
				ACMEEmail: cfg.ACMEEmail, ACMEEnabled: acmeEnabled,
				CertFile: cfg.TLSCertFile, KeyFile: cfg.TLSKeyFile,
				PKI: pkiMgr, InternalDomains: internalDomains,
				InternalIngressHost: edge.InternalIngressHost(cfg.InternalDomain),
				DNS01Solver:         dns01Solver,
			}); err != nil {
				log.Printf("ingress: %v", err)
			}
		}()
		go ingress.SyncLoop(ctx, sharedStore, ing, 10*time.Second)
		if cfg.EdgeEnabled {
			log.Printf("MiniCloud ingress listening behind Corvus edge (termination=%s http=%s https=%s)", cfg.TLSTermination, cfg.IngressHTTPListen, cfg.IngressHTTPSListen)
		} else {
			log.Printf("MiniCloud ingress listening (http=%s https=%s)", cfg.IngressHTTPListen, cfg.IngressHTTPSListen)
		}
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(sctx)
		if sharedStore != nil {
			_ = sharedStore.Close()
		}
	}()
	log.Printf("minicloudd listening (%s)", cfg.ListenAddr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func publicHostname(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || net.ParseIP(host) != nil {
		return ""
	}
	return host
}

// platformStaticRoutes returns the static host routes served by the internal
// ingress. When the embedded Meet backend is configured, the public Meet host
// is routed to the Jitsi web port instead of the control-plane portal.
func platformStaticRoutes(host, listen string, meetEmbedded bool) map[string]string {
	configs := platformStaticRouteConfigs(host, listen, meetEmbedded, "")
	routes := make(map[string]string, len(configs))
	for routeHost, config := range configs {
		routes[routeHost] = config.Target
	}
	return routes
}

// platformStaticRouteConfigs returns the static host routes with their ingress
// profiles. Embedded Meet routes meet.<host> to Jitsi web; when Chat exposes a
// pod web target, chat/groups.chat/share.chat.<host> use the streaming profile.
func platformStaticRouteConfigs(host, listen string, meetEmbedded bool, chatWebTarget string) map[string]ingress.RouteConfig {
	target := internalControlPlaneTarget(listen)
	routes := map[string]ingress.RouteConfig{
		host: {Target: target, Profile: "browser"},
	}
	for _, sharedHost := range edge.PlatformSharedHosts(host) {
		route := ingress.RouteConfig{Target: target, Profile: "browser"}
		if sharedHost == "registry."+host {
			route.Profile = "registry"
		}
		if meetEmbedded && sharedHost == "meet."+host {
			route.Target = meetbackend.PlatformWebTarget()
		}
		if chatWebTarget != "" && sharedHost == "chat."+host {
			route = ingress.RouteConfig{Target: chatWebTarget, Profile: "streaming"}
		}
		routes[sharedHost] = route
	}
	if chatWebTarget != "" {
		for _, chatHost := range []string{"groups.chat." + host, "share.chat." + host} {
			routes[chatHost] = ingress.RouteConfig{Target: chatWebTarget, Profile: "streaming"}
		}
	}
	return routes
}

func internalControlPlaneTarget(listen string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil || port == "" {
		return "http://" + strings.TrimSpace(listen)
	}
	ip := net.ParseIP(host)
	if host == "" || (ip != nil && ip.IsUnspecified()) || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
