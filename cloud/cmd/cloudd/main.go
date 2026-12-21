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
	"github.com/philipota/arp-homelab/cloud/internal/version"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version.Version)
		return
	}
	fs := flag.NewFlagSet("cloudd", flag.ExitOnError)
	state := fs.String("state-dir", os.Getenv("MINIAZURE_STATE_DIR"), "state directory")
	_ = fs.Parse(os.Args[1:])
	if *state == "" {
		*state = "/var/lib/miniazure"
	}
	srv, err := bootstrap.OpenServer(context.Background(), *state)
	if err != nil {
		log.Fatal(err)
	}
	httpSrv := &http.Server{Addr: "127.0.0.1:8443", Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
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
