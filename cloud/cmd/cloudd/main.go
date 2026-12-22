package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/bootstrap"
	"github.com/philipota/arp-homelab/cloud/internal/database"
	"github.com/philipota/arp-homelab/cloud/internal/dnsserver"
	"github.com/philipota/arp-homelab/cloud/internal/ingress"
	"github.com/philipota/arp-homelab/cloud/internal/store"
	"github.com/philipota/arp-homelab/cloud/internal/version"
)

func main() {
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
	srv, err := bootstrap.OpenServer(ctx, *state)
	if err != nil {
		log.Fatal(err)
	}
	engine, err := bootstrap.OpenController(ctx, *state)
	if err != nil {
		log.Fatal(err)
	}
	go engine.Run(ctx)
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
	if dnsAddr != "" {
		go func() {
			if err := dnsserver.NewWithOptions(sharedStore, dnsserver.Options{PublicIP: cfg.PublicIP}).Run(ctx, dnsAddr); err != nil {
				log.Printf("dns server: %v", err)
			}
		}()
		log.Printf("MiniCloud DNS listening (%s)", dnsAddr)
	}
	if useIngress {
		ing := ingress.New()
		acmeEnabled := cfg.IngressHTTPSListen != "" && cfg.ACMEEmail != "" && !(cfg.TLSCertFile != "" && cfg.TLSKeyFile != "")
		go func() {
			if err := ing.Run(ctx, ingress.Config{
				HTTPAddr: cfg.IngressHTTPListen, HTTPSAddr: cfg.IngressHTTPSListen, StateDir: *state,
				ACMEEmail: cfg.ACMEEmail, ACMEEnabled: acmeEnabled,
				CertFile: cfg.TLSCertFile, KeyFile: cfg.TLSKeyFile,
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
