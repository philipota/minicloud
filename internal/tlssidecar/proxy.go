// Package tlssidecar implements the pod-local TLS terminator sidecar. It
// terminates TLS with the internal CA leaf for every published pod port and
// forwards plaintext only over the pod loopback to the twin application
// container, which never sees the private key.
package tlssidecar

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	ConfigPath       = "/run/minicloud/tls/config.json"
	CertDir          = "/run/minicloud/tls/certs"
	CertFile         = CertDir + "/fullchain.pem"
	KeyFile          = CertDir + "/key.pem"
	BinaryPath       = "/usr/local/bin/minicloud-sidecar"
	DefaultFirstPort = 41000
)

// Listener maps a TLS listen address to a plaintext loopback target.
type Listener struct {
	Listen string `json:"listen"`
	Target string `json:"target"`
}

// Config is the sidecar JSON configuration written by the local runtime.
type Config struct {
	Listeners []Listener `json:"listeners"`
	CertFile  string     `json:"certFile,omitempty"`
	KeyFile   string     `json:"keyFile,omitempty"`
}

type certLoader struct {
	certFile string
	keyFile  string
	mu       sync.Mutex
	cert     *tls.Certificate
	certMod  time.Time
	keyMod   time.Time
	certSize int64
	keySize  int64
}

func (l *certLoader) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	certInfo, err := os.Stat(l.certFile)
	if err != nil {
		return nil, err
	}
	keyInfo, err := os.Stat(l.keyFile)
	if err != nil {
		return nil, err
	}
	if l.cert == nil || !certInfo.ModTime().Equal(l.certMod) || !keyInfo.ModTime().Equal(l.keyMod) || certInfo.Size() != l.certSize || keyInfo.Size() != l.keySize {
		cert, err := tls.LoadX509KeyPair(l.certFile, l.keyFile)
		if err != nil {
			return nil, err
		}
		l.cert = &cert
		l.certMod = certInfo.ModTime()
		l.keyMod = keyInfo.ModTime()
		l.certSize = certInfo.Size()
		l.keySize = keyInfo.Size()
	}
	return l.cert, nil
}

// Proxy runs one TLS listener per configured mapping.
type Proxy struct {
	cfg    Config
	loader *certLoader
}

func New(cfg Config) (*Proxy, error) {
	if len(cfg.Listeners) == 0 {
		return nil, errors.New("aucun listener TLS configuré")
	}
	if strings.TrimSpace(cfg.CertFile) == "" {
		cfg.CertFile = CertFile
	}
	if strings.TrimSpace(cfg.KeyFile) == "" {
		cfg.KeyFile = KeyFile
	}
	for _, l := range cfg.Listeners {
		if strings.TrimSpace(l.Listen) == "" || strings.TrimSpace(l.Target) == "" {
			return nil, errors.New("listener TLS incomplet")
		}
	}
	return &Proxy{cfg: cfg, loader: &certLoader{certFile: cfg.CertFile, keyFile: cfg.KeyFile}}, nil
}

func LoadConfigFile(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		path = ConfigPath
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("configuration sidecar TLS invalide: %w", err)
	}
	return cfg, nil
}

// Run starts all listeners until ctx is cancelled.
func (p *Proxy) Run(ctx context.Context) error {
	tlsCfg := &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: p.loader.GetCertificate,
		NextProtos:     []string{"http/1.1"},
	}
	var listeners []net.Listener
	for _, mapping := range p.cfg.Listeners {
		ln, err := net.Listen("tcp", mapping.Listen)
		if err != nil {
			for _, prev := range listeners {
				_ = prev.Close()
			}
			return fmt.Errorf("écoute TLS %s: %w", mapping.Listen, err)
		}
		listeners = append(listeners, ln)
		go p.acceptLoop(ctx, ln, mapping, tlsCfg)
	}
	<-ctx.Done()
	for _, ln := range listeners {
		_ = ln.Close()
	}
	return nil
}

func (p *Proxy) acceptLoop(ctx context.Context, ln net.Listener, mapping Listener, tlsCfg *tls.Config) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return
		}
		go p.handle(ctx, conn, mapping.Target, tlsCfg)
	}
}

func (p *Proxy) handle(ctx context.Context, raw net.Conn, targetAddr string, tlsCfg *tls.Config) {
	defer raw.Close()
	tlsConn := tls.Server(raw, tlsCfg)
	_ = tlsConn.SetDeadline(time.Now().Add(15 * time.Second))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return
	}
	_ = tlsConn.SetDeadline(time.Time{})
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	target, err := dialer.DialContext(ctx, "tcp", targetAddr)
	if err != nil {
		return
	}
	defer target.Close()
	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(target, tlsConn)
		if tc, ok := target.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	_, _ = io.Copy(tlsConn, target)
	_ = tlsConn.CloseWrite()
	<-done
}

// RunFromEnv loads the JSON file from MINICLOUD_TLS_PROXY_CONFIG (or ConfigPath) and
// runs the proxy until ctx cancellation.
func RunFromEnv(ctx context.Context) error {
	path := strings.TrimSpace(os.Getenv("MINICLOUD_TLS_PROXY_CONFIG"))
	if path == "" {
		path = ConfigPath
	}
	cfg, err := LoadConfigFile(path)
	if err != nil {
		return err
	}
	proxy, err := New(cfg)
	if err != nil {
		return err
	}
	return proxy.Run(ctx)
}
