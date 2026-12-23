package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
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
	"github.com/philipota/minicloud/internal/ingress"
	"github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/tlssidecar"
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

func readSecretSource(stateDir, filePath, envName string) (string, error) {
	if strings.TrimSpace(envName) != "" {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v, nil
		}
	}
	if strings.TrimSpace(filePath) == "" {
		return "", nil
	}
	path := strings.TrimSpace(filePath)
	if !filepath.IsAbs(path) {
		path = filepath.Join(stateDir, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func buildOVHAPI(cfg bootstrap.Config, stateDir string) (*ddns.OVHAPI, error) {
	if strings.TrimSpace(cfg.OVHAPIZone) == "" {
		return nil, nil
	}
	if strings.TrimSpace(cfg.OVHAPIApplicationKey) == "" {
		return nil, fmt.Errorf("OVH API: application key requise")
	}
	secret, err := readSecretSource(stateDir, cfg.OVHAPIApplicationSecretFile, "MINICLOUD_OVH_API_APP_SECRET")
	if err != nil {
		return nil, fmt.Errorf("OVH API application secret: %w", err)
	}
	consumer, err := readSecretSource(stateDir, cfg.OVHAPIConsumerKeyFile, "MINICLOUD_OVH_API_CONSUMER_KEY")
	if err != nil {
		return nil, fmt.Errorf("OVH API consumer key: %w", err)
	}
	if secret == "" || consumer == "" {
		return nil, fmt.Errorf("OVH API: secrets requis")
	}
	return &ddns.OVHAPI{
		Endpoint: cfg.OVHAPIEndpoint, ApplicationKey: cfg.OVHAPIApplicationKey,
		ApplicationSecret: secret, ConsumerKey: consumer,
		Zone: cfg.OVHAPIZone, SubDomain: cfg.OVHAPISubDomain,
	}, nil
}

func buildDDNSTargets(cfg bootstrap.Config, stateDir string, ovhAPI *ddns.OVHAPI) ([]ddns.Target, error) {
	var targets []ddns.Target
	if strings.TrimSpace(cfg.OVHDynHostHostname) != "" {
		if strings.TrimSpace(cfg.OVHDynHostLogin) == "" {
			return nil, fmt.Errorf("OVH DynHost: login requis")
		}
		password, err := readSecretSource(stateDir, cfg.OVHDynHostPasswordFile, "MINICLOUD_OVH_DYNHOST_PASSWORD")
		if err != nil {
			return nil, fmt.Errorf("OVH DynHost mot de passe: %w", err)
		}
		if password == "" {
			return nil, fmt.Errorf("OVH DynHost: mot de passe requis (fichier 0600 ou variable)")
		}
		targets = append(targets, ddns.Target{
			Hostname: cfg.OVHDynHostHostname,
			Updater:  &ddns.OVHDynHost{Endpoint: cfg.OVHDynHostEndpoint, Login: cfg.OVHDynHostLogin, Password: password},
		})
	}
	if ovhAPI != nil {
		hostname := cfg.OVHAPISubDomain
		if hostname == "" {
			hostname = cfg.OVHAPIZone
		} else if !strings.HasSuffix(hostname, "."+cfg.OVHAPIZone) {
			hostname = hostname + "." + cfg.OVHAPIZone
		}
		targets = append(targets, ddns.Target{Hostname: hostname, Updater: ovhAPI})
	}
	return targets, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "msi-sidecar" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := msi.RunFromEnv(ctx); err != nil {
			log.Printf("msi-sidecar: %v", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "tls-proxy" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := tlssidecar.RunFromEnv(ctx); err != nil {
			log.Printf("tls-proxy: %v", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version.Version)
		return
	}
	fs := flag.NewFlagSet("cloudd", flag.ExitOnError)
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
	ovhAPI, err := buildOVHAPI(cfg, *state)
	if err != nil {
		log.Fatalf("ovh api: %v", err)
	}
	ddnsTargets, err := buildDDNSTargets(cfg, *state, ovhAPI)
	if err != nil {
		log.Fatalf("ddns: %v", err)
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
		internalDomains := splitInternalDomains(cfg.InternalDomain)
		if pkiMgr != nil {
			ing.ConfigureInternalCA(pkiMgr, internalDomains)
		}
		acmeEnabled := cfg.IngressHTTPSListen != "" && cfg.ACMEEmail != "" && !(cfg.TLSCertFile != "" && cfg.TLSKeyFile != "")
		go func() {
			var dns01Solver acmez.Solver
			if ovhAPI != nil {
				dns01Solver = &ingress.DNS01Solver{Provider: ovhAPI}
			}
			if err := ing.Run(ctx, ingress.Config{
				HTTPAddr: cfg.IngressHTTPListen, HTTPSAddr: cfg.IngressHTTPSListen, StateDir: *state,
				ACMEEmail: cfg.ACMEEmail, ACMEEnabled: acmeEnabled,
				CertFile: cfg.TLSCertFile, KeyFile: cfg.TLSKeyFile,
				PKI: pkiMgr, InternalDomains: internalDomains,
				DNS01Solver: dns01Solver,
			}); err != nil {
				log.Printf("ingress: %v", err)
			}
		}()
		go ingress.SyncLoop(ctx, sharedStore, ing, 10*time.Second)
		log.Printf("MiniCloud ingress listening (http=%s https=%s)", cfg.IngressHTTPListen, cfg.IngressHTTPSListen)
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
	log.Printf("cloudd listening (%s)", cfg.ListenAddr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
