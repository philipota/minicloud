// Package tlsbridge implements the pod-local L4 bridge used by the rootless
// Corvus pod. Corvus accepts a public TLS stream, terminates it with the
// public ACME certificate, and forwards the plaintext stream only inside its
// own pod to this bridge. The bridge re-originates a TLS session authenticated
// by the MiniCloud internal CA before forwarding to the target pod's TLS
// sidecar.
package tlsbridge

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

const (
	EnvListen     = "MINICLOUD_TLS_BRIDGE_LISTEN"
	EnvTarget     = "MINICLOUD_TLS_BRIDGE_TARGET"
	EnvServerName = "MINICLOUD_TLS_BRIDGE_SERVER_NAME"
	EnvCAFile     = "MINICLOUD_TLS_BRIDGE_CA_FILE"
	EnvALPN       = "MINICLOUD_TLS_BRIDGE_ALPN"
)

// Config describes one plaintext-in / TLS-out L4 bridge.
type Config struct {
	Listen     string
	Target     string
	ServerName string
	CAFile     string
	ALPN       []string
}

func (c Config) validate() error {
	if strings.TrimSpace(c.Listen) == "" {
		return errors.New("adresse d'écoute du bridge TLS manquante")
	}
	if strings.TrimSpace(c.Target) == "" {
		return errors.New("cible du bridge TLS manquante")
	}
	if strings.TrimSpace(c.ServerName) == "" {
		return errors.New("nom serveur TLS du bridge manquant")
	}
	if strings.TrimSpace(c.CAFile) == "" {
		return errors.New("bundle CA du bridge TLS manquant")
	}
	return nil
}

// Bridge listens for plaintext connections and relays each one over a TLS
// session authenticated by the configured internal CA.
type Bridge struct {
	cfg     Config
	dialer  *net.Dialer
	listen  net.Listener
	ready   chan struct{}
	timeout time.Duration
}

func New(cfg Config) (*Bridge, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if _, err := loadRootPool(cfg.CAFile); err != nil {
		return nil, err
	}
	return &Bridge{
		cfg:     cfg,
		dialer:  &net.Dialer{Timeout: 5 * time.Second},
		ready:   make(chan struct{}),
		timeout: 15 * time.Second,
	}, nil
}

func loadRootPool(caFile string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("lecture CA interne: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("bundle CA interne invalide")
	}
	return pool, nil
}

func (b *Bridge) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", b.cfg.Listen)
	if err != nil {
		return fmt.Errorf("écoute bridge TLS %s: %w", b.cfg.Listen, err)
	}
	b.listen = ln
	close(b.ready)
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		go b.handle(ctx, conn)
	}
}

func (b *Bridge) handle(ctx context.Context, raw net.Conn) {
	defer raw.Close()
	dialCtx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	pool, err := loadRootPool(b.cfg.CAFile)
	if err != nil {
		return
	}
	tlsDialer := &tls.Dialer{NetDialer: b.dialer, Config: &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    pool,
		ServerName: strings.TrimSpace(b.cfg.ServerName),
		NextProtos: append([]string(nil), b.cfg.ALPN...),
	}}
	upstream, err := tlsDialer.DialContext(dialCtx, "tcp", b.cfg.Target)
	if err != nil {
		return
	}
	defer upstream.Close()
	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(upstream, raw)
		if cw, ok := upstream.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}()
	_, _ = io.Copy(raw, upstream)
	if cw, ok := raw.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// RunFromEnv starts the bridge from the sidecar environment.
func RunFromEnv(ctx context.Context) error {
	var alpn []string
	for _, raw := range strings.Split(os.Getenv(EnvALPN), ",") {
		if value := strings.TrimSpace(raw); value != "" {
			alpn = append(alpn, value)
		}
	}
	b, err := New(Config{
		Listen:     strings.TrimSpace(os.Getenv(EnvListen)),
		Target:     strings.TrimSpace(os.Getenv(EnvTarget)),
		ServerName: strings.TrimSpace(os.Getenv(EnvServerName)),
		CAFile:     strings.TrimSpace(os.Getenv(EnvCAFile)),
		ALPN:       alpn,
	})
	if err != nil {
		return err
	}
	return b.Run(ctx)
}
