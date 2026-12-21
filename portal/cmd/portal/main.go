package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/philipota/arp-homelab/portal/internal/config"
	"github.com/philipota/arp-homelab/portal/internal/hawtioproxy"
	"github.com/philipota/arp-homelab/portal/internal/lldapproxy"
	"github.com/philipota/arp-homelab/portal/internal/server"
)

func envMap() map[string]string {
	out := make(map[string]string)
	for _, entry := range os.Environ() {
		if k, v, ok := strings.Cut(entry, "="); ok {
			out[k] = v
		}
	}
	return out
}

func healthcheck() int {
	target := strings.TrimSpace(os.Getenv("PORTAL_HEALTHCHECK_URL"))
	if target == "" {
		target = "http://127.0.0.1:8080/healthz"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

func lldapProxyHealthcheck() int {
	target := strings.TrimSpace(os.Getenv("PORTAL_LLDAP_PROXY_HEALTHCHECK_URL"))
	if target == "" {
		target = "http://127.0.0.1:17171/healthz"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lldap-proxy-healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "lldap-proxy-healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

func artemisProxyHealthcheck() int {
	target := strings.TrimSpace(os.Getenv("PORTAL_ARTEMIS_PROXY_HEALTHCHECK_URL"))
	if target == "" {
		target = "http://127.0.0.1:17172/healthz"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "artemis-proxy-healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "artemis-proxy-healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

func runArtemisProxy(env map[string]string) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	cfg, err := hawtioproxy.LoadConfig(env)
	if err != nil {
		slog.Error("configuration proxy Artemis invalide", "error", err)
		return 1
	}
	proxySrv, err := hawtioproxy.New(cfg, slog.Default())
	if err != nil {
		slog.Error("initialisation proxy Artemis", "error", err)
		return 1
	}
	if err := proxySrv.Run(ctx); err != nil {
		slog.Error("serveur proxy Artemis", "error", err)
		return 1
	}
	return 0
}

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "healthcheck" || os.Args[1] == "--healthcheck") {
		os.Exit(healthcheck())
	}
	if len(os.Args) > 1 && os.Args[1] == "lldap-proxy-healthcheck" {
		os.Exit(lldapProxyHealthcheck())
	}
	if len(os.Args) > 1 && os.Args[1] == "artemis-proxy-healthcheck" {
		os.Exit(artemisProxyHealthcheck())
	}
	env := envMap()
	if len(os.Args) > 1 && os.Args[1] == "lldap-proxy" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		lcfg, err := lldapproxy.LoadConfig(env)
		if err != nil {
			slog.Error("configuration proxy LLDAP invalide", "error", err)
			os.Exit(1)
		}
		proxySrv, err := lldapproxy.New(lcfg, slog.Default())
		if err != nil {
			slog.Error("initialisation proxy LLDAP", "error", err)
			os.Exit(1)
		}
		if err := proxySrv.Run(ctx); err != nil {
			slog.Error("serveur proxy LLDAP", "error", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "artemis-proxy" {
		os.Exit(runArtemisProxy(env))
	}
	cfg, err := config.Load(env)
	if err != nil {
		slog.Error("configuration invalide", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv, err := server.New(ctx, cfg)
	if err != nil {
		slog.Error("initialisation portail", "error", err)
		os.Exit(1)
	}
	var lldapSrv *lldapproxy.Server
	if strings.TrimSpace(env["PORTAL_LLDAP_PROXY_LISTEN_ADDR"]) != "" {
		lcfg, err := lldapproxy.LoadConfig(env)
		if err != nil {
			slog.Error("configuration proxy LLDAP invalide", "error", err)
			os.Exit(1)
		}
		lldapSrv, err = lldapproxy.New(lcfg, slog.Default())
		if err != nil {
			slog.Error("initialisation proxy LLDAP", "error", err)
			os.Exit(1)
		}
		go func() {
			if err := lldapSrv.Run(ctx); err != nil {
				slog.Error("serveur proxy LLDAP", "error", err)
				stop()
			}
		}()
	}
	var artemisSrv *hawtioproxy.Server
	if strings.TrimSpace(env["PORTAL_ARTEMIS_PROXY_LISTEN_ADDR"]) != "" {
		acfg, err := hawtioproxy.LoadConfig(env)
		if err != nil {
			slog.Error("configuration proxy Artemis invalide", "error", err)
			os.Exit(1)
		}
		artemisSrv, err = hawtioproxy.New(acfg, slog.Default())
		if err != nil {
			slog.Error("initialisation proxy Artemis", "error", err)
			os.Exit(1)
		}
		go func() {
			if err := artemisSrv.Run(ctx); err != nil {
				slog.Error("serveur proxy Artemis", "error", err)
				stop()
			}
		}()
	}
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()
	slog.Info("portail démarré", "addr", cfg.ListenAddr, "public_url", cfg.PublicURL)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("serveur HTTP", "error", err)
		os.Exit(1)
	}
}
