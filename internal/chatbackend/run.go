package chatbackend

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

	"github.com/philipota/minicloud/internal/chatjid"
)

// ConfigFromEnv builds the backend configuration from CHAT_* environment
// variables. Secrets are only read from the environment or a 0600 file.
func ConfigFromEnv() (Config, error) {
	dataDir := strings.TrimSpace(os.Getenv("CHAT_DATA_DIR"))
	if dataDir == "" {
		dataDir = "/data"
	}
	bearer, err := resolveEnvToken("CHAT_BACKEND_TOKEN", "CHAT_BACKEND_TOKEN_FILE")
	if err != nil {
		return Config{}, err
	}
	adminPassword, err := resolveEnvToken("CHAT_ADMIN_PASSWORD", "CHAT_ADMIN_PASSWORD_FILE")
	if err != nil {
		return Config{}, err
	}
	listenAddr := strings.TrimSpace(os.Getenv("CHAT_BACKEND_LISTEN"))
	if listenAddr == "" {
		listenAddr = defaultListenAddr
	}
	stateFile := strings.TrimSpace(os.Getenv("CHAT_STATE_FILE"))
	if stateFile == "" {
		stateFile = filepath.Join(dataDir, defaultStateFile)
	}
	domain := strings.TrimSpace(os.Getenv("CHAT_DOMAIN"))
	if domain == "" {
		domain = chatjid.DefaultDomain
	}
	clientPort := DefaultClientPort
	if raw := strings.TrimSpace(os.Getenv("CHAT_CLIENT_PORT")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 65535 {
			return Config{}, errors.New("chatbackend: CHAT_CLIENT_PORT invalide")
		}
		clientPort = parsed
	}
	return Config{
		ListenAddr:     listenAddr,
		Token:          bearer,
		SSOToken:       strings.TrimSpace(os.Getenv("CHAT_SSO_TOKEN")),
		ProsodyURL:     strings.TrimSpace(os.Getenv("CHAT_PROSODY_URL")),
		AdminUsername:  strings.TrimSpace(os.Getenv("CHAT_ADMIN_USERNAME")),
		AdminPassword:  adminPassword,
		ProsodyctlPath: strings.TrimSpace(os.Getenv("CHAT_PROSODYCTL")),
		DataDir:        dataDir,
		StateFile:      stateFile,
		Domain:         domain,
		PublicURL:      strings.TrimSpace(os.Getenv("CHAT_PUBLIC_URL")),
		PortalURL:      strings.TrimSpace(os.Getenv("CHAT_PORTAL_URL")),
		WebSocketURL:   strings.TrimSpace(os.Getenv("CHAT_WEBSOCKET_URL")),
		BOSHURL:        strings.TrimSpace(os.Getenv("CHAT_BOSH_URL")),
		ClientPort:     clientPort,
	}, nil
}

func resolveEnvToken(envKey, fileKey string) (string, error) {
	value := strings.TrimSpace(os.Getenv(envKey))
	if value == "" {
		if path := strings.TrimSpace(os.Getenv(fileKey)); path != "" {
			raw, err := os.ReadFile(path)
			if err != nil {
				return "", fmt.Errorf("chatbackend: lecture %s: %w", fileKey, err)
			}
			value = strings.TrimSpace(string(raw))
		}
	}
	if value == "" {
		return "", fmt.Errorf("chatbackend: %s ou %s requis", envKey, fileKey)
	}
	return value, nil
}

// RunFromEnv starts the Chat backend HTTP service and blocks until ctx is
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
	log.Printf("MiniCloud Chat backend listening on %s (domain=%s, prosody=%s)", cfg.ListenAddr, cfg.Domain, cfg.ProsodyURL)
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           backend.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
