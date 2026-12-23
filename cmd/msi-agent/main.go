package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/philipota/minicloud/internal/msi"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := msi.RunFromEnv(ctx); err != nil {
		log.Printf("msi-agent: %v", err)
		os.Exit(1)
	}
}
