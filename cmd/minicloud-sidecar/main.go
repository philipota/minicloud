package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/philipota/minicloud/internal/chatbackend"
	"github.com/philipota/minicloud/internal/meetbackend"
	"github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/secretsync"
	"github.com/philipota/minicloud/internal/tlsbridge"
	"github.com/philipota/minicloud/internal/tlssidecar"
	"github.com/philipota/minicloud/internal/vpnbackend"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: minicloud-sidecar msi|tls|tcp-tls|vpn-backend|meet-backend|chat-backend|secret-sync")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	switch os.Args[1] {
	case "msi":
		if err := msi.RunFromEnv(ctx); err != nil {
			log.Printf("minicloud-sidecar msi: %v", err)
			os.Exit(1)
		}
	case "tls":
		if err := tlssidecar.RunFromEnv(ctx); err != nil {
			log.Printf("minicloud-sidecar tls: %v", err)
			os.Exit(1)
		}
	case "tcp-tls":
		if err := tlsbridge.RunFromEnv(ctx); err != nil {
			log.Printf("minicloud-sidecar tcp-tls: %v", err)
			os.Exit(1)
		}
	case "vpn-backend":
		if err := vpnbackend.RunFromEnv(ctx); err != nil {
			log.Printf("minicloud-sidecar vpn-backend: %v", err)
			os.Exit(1)
		}
	case "meet-backend":
		if err := meetbackend.RunFromEnv(ctx); err != nil {
			log.Printf("minicloud-sidecar meet-backend: %v", err)
			os.Exit(1)
		}
	case "chat-backend":
		if err := chatbackend.RunFromEnv(ctx); err != nil {
			log.Printf("minicloud-sidecar chat-backend: %v", err)
			os.Exit(1)
		}
	case "secret-sync":
		if err := secretsync.RunCommand(ctx, os.Args[2:]); err != nil {
			log.Printf("minicloud-sidecar secret-sync: %v", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: minicloud-sidecar msi|tls|tcp-tls|vpn-backend|meet-backend|chat-backend|secret-sync")
		os.Exit(2)
	}
}
