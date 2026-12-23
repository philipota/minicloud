package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/philipota/minicloud/internal/tlssidecar"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := tlssidecar.RunFromEnv(ctx); err != nil {
		log.Printf("tls-proxy: %v", err)
		os.Exit(1)
	}
}
