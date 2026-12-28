package edge

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

const DefaultJetgatePOCListen = "127.0.0.1:18090"

// JetgatePOCConfig describes an isolated, loopback-only Jetgate proof of
// concept. It is deliberately not wired into EdgeChain or the production edge
// jobs; configuration is generated for local validation only.
type JetgatePOCConfig struct {
	Host         string
	Listen       string
	UpstreamHost string
	UpstreamPort int
	StateDir     string
}

func isPrivateOrLoopbackIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func validateJetgatePOCConfig(cfg JetgatePOCConfig) (JetgatePOCConfig, error) {
	host, err := normalizeEdgeHost(cfg.Host)
	if err != nil {
		return cfg, fmt.Errorf("jetgate poc: hôte invalide: %w", err)
	}
	cfg.Host = host
	listen := strings.TrimSpace(cfg.Listen)
	if listen == "" {
		listen = DefaultJetgatePOCListen
	}
	listenHost, listenPortText, err := net.SplitHostPort(listen)
	if err != nil {
		return cfg, fmt.Errorf("jetgate poc: listen invalide: %w", err)
	}
	listenIP := net.ParseIP(strings.TrimSpace(listenHost))
	if listenIP == nil || !listenIP.IsLoopback() {
		return cfg, fmt.Errorf("jetgate poc: listen doit rester sur loopback, reçu %q", listenHost)
	}
	listenPort := outputPort(listenPortText)
	if listenPort < 1024 || listenPort > 65535 {
		return cfg, fmt.Errorf("jetgate poc: port listen non privilégié requis, reçu %d", listenPort)
	}
	cfg.Listen = net.JoinHostPort(listenIP.String(), listenPortText)
	upstreamIP := net.ParseIP(strings.TrimSpace(cfg.UpstreamHost))
	if upstreamIP == nil || !isPrivateOrLoopbackIP(upstreamIP) {
		return cfg, fmt.Errorf("jetgate poc: upstream doit être loopback/privé, reçu %q", cfg.UpstreamHost)
	}
	if cfg.UpstreamPort < 1 || cfg.UpstreamPort > 65535 {
		return cfg, fmt.Errorf("jetgate poc: port upstream invalide: %d", cfg.UpstreamPort)
	}
	cfg.UpstreamHost = upstreamIP.String()
	return cfg, nil
}

func RenderJetgatePOCConfig(cfg JetgatePOCConfig) (string, error) {
	cfg, err := validateJetgatePOCConfig(cfg)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`# MiniCloud Jetgate isolated POC — loopback/private only, never production
# Do not wire this file into the production EdgeChain until Jetgate is validated.
messages json

%s {
    listen %s
    app %s:%d
}
`, cfg.Host, cfg.Listen, cfg.UpstreamHost, cfg.UpstreamPort), nil
}

func WriteJetgatePOCConfig(cfg JetgatePOCConfig) (string, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return "", errors.New("jetgate poc: state dir requis")
	}
	rendered, err := RenderJetgatePOCConfig(cfg)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cfg.StateDir, "jetgate-poc")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "jetgate.conf")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(rendered), 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return path, nil
}
