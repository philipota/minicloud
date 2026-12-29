package vpnbackend

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ConfigFromEnv builds the backend configuration from VPN_* environment
// variables. Secrets are only read from the environment or a 0600 file.
func ConfigFromEnv() (Config, error) {
	dataDir := strings.TrimSpace(os.Getenv("VPN_DATA_DIR"))
	if dataDir == "" {
		dataDir = "/data"
	}
	bearer, err := resolveBackendBearer()
	if err != nil {
		return Config{}, err
	}
	listenAddr := strings.TrimSpace(os.Getenv("VPN_BACKEND_LISTEN"))
	if listenAddr == "" {
		listenAddr = defaultListenAddr
	}
	stateFile := strings.TrimSpace(os.Getenv("VPN_STATE_FILE"))
	if stateFile == "" {
		stateFile = filepath.Join(dataDir, defaultStateFile)
	}
	privateKeyFile := strings.TrimSpace(os.Getenv("VPN_WG_PRIVATE_KEY_FILE"))
	if privateKeyFile == "" {
		privateKeyFile = filepath.Join(dataDir, defaultPrivateKey)
	}
	listenPort := defaultListenPort
	if raw := strings.TrimSpace(os.Getenv("VPN_WG_LISTEN_PORT")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return Config{}, errors.New("vpnbackend: VPN_WG_LISTEN_PORT invalide")
		}
		listenPort = parsed
	}
	mtu := defaultMTU
	if raw := strings.TrimSpace(os.Getenv("VPN_WG_MTU")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return Config{}, errors.New("vpnbackend: VPN_WG_MTU invalide")
		}
		mtu = parsed
	}
	nat := true
	if raw := strings.TrimSpace(os.Getenv("VPN_WG_NAT")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, errors.New("vpnbackend: VPN_WG_NAT invalide")
		}
		nat = parsed
	}
	return Config{
		IPTables:       firstNonEmpty(strings.TrimSpace(os.Getenv("VPN_WG_IPTABLES")), "iptables"),
		ListenAddr:     listenAddr,
		Token:          bearer,
		DataDir:        dataDir,
		StateFile:      stateFile,
		PrivateKeyFile: privateKeyFile,
		PrivateKey:     strings.TrimSpace(os.Getenv("VPN_WG_PRIVATE_KEY")),
		Interface:      firstNonEmpty(strings.TrimSpace(os.Getenv("VPN_WG_INTERFACE")), defaultInterface),
		ListenPort:     listenPort,
		AddressCIDR:    firstNonEmpty(strings.TrimSpace(os.Getenv("VPN_WG_ADDRESS")), defaultAddressCIDR),
		MTU:            mtu,
		NAT:            nat,
	}, nil
}

func resolveBackendBearer() (string, error) {
	bearer := strings.TrimSpace(os.Getenv("VPN_BACKEND_TOKEN"))
	if bearer == "" {
		if path := strings.TrimSpace(os.Getenv("VPN_BACKEND_TOKEN_FILE")); path != "" {
			raw, err := os.ReadFile(path)
			if err != nil {
				return "", fmt.Errorf("vpnbackend: lecture identifiant bearer: %w", err)
			}
			bearer = strings.TrimSpace(string(raw))
		}
	}
	if bearer == "" {
		return "", errors.New("vpnbackend: VPN_BACKEND_TOKEN ou VPN_BACKEND_TOKEN_FILE requis")
	}
	return bearer, nil
}

func firstNonEmpty(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// Cleanup removes expired peers. It is safe to call periodically.
func (b *Backend) Cleanup(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.purgeExpiredLocked(ctx)
}

// RunFromEnv starts the backend HTTP service and blocks until ctx is
// cancelled or the HTTP server fails.
func RunFromEnv(ctx context.Context) error {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return err
	}
	backend, err := New(cfg)
	if err != nil {
		return err
	}
	if err := backend.Start(ctx); err != nil {
		return err
	}
	log.Printf("MiniCloud VPN backend listening on %s (interface=%s port=%d publicKey=%s)",
		cfg.ListenAddr, cfg.Interface, cfg.ListenPort, backend.ServerPublicKey())
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           backend.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	ticker := time.NewTicker(defaultCleanupPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdownCtx); err != nil {
				return err
			}
			return nil
		case err := <-errCh:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		case <-ticker.C:
			if err := backend.Cleanup(ctx); err != nil {
				log.Printf("MiniCloud VPN backend cleanup: %v", err)
			}
		}
	}
}
