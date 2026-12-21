package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/bootstrap"
	"github.com/philipota/arp-homelab/cloud/internal/dnsserver"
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
	srv, err := bootstrap.OpenServer(ctx, *state)
	if err != nil {
		log.Fatal(err)
	}
	engine, err := bootstrap.OpenController(ctx, *state)
	if err != nil {
		log.Fatal(err)
	}
	go engine.Run(ctx)
	httpSrv := &http.Server{Addr: "127.0.0.1:8443", Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	if dnsAddr := os.Getenv("MINICLOUD_DNS_ADDR"); dnsAddr != "" {
		dnsStore, err := store.Open("file:" + filepath.Join(*state, "state.db"))
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			if err := dnsserver.New(dnsStore).Run(ctx, dnsAddr); err != nil {
				log.Printf("dns server: %v", err)
			}
		}()
		log.Printf("MiniCloud DNS listening (%s)", dnsAddr)
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(sctx)
	}()
	log.Printf("cloudd listening (%s)", "127.0.0.1:8443")
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
