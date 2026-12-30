package meetbackend

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func randRead(buf []byte) (int, error) { return rand.Read(buf) }

// ConfigFromEnv builds the Meet backend configuration from MEET_* environment
// variables. Secrets are only read from the environment or a 0600 file.
func ConfigFromEnv() (Config, error) {
	dataDir := strings.TrimSpace(os.Getenv("MEET_DATA_DIR"))
	if dataDir == "" {
		dataDir = defaultDataDir
	}
	bearer, err := resolveSecret("MEET_BACKEND_TOKEN")
	if err != nil {
		return Config{}, err
	}
	internal, err := resolveSecret("MEET_INTERNAL_TOKEN")
	if err != nil {
		return Config{}, err
	}
	if internal == "" {
		return Config{}, errors.New("meetbackend: MEET_INTERNAL_TOKEN ou MEET_INTERNAL_TOKEN_FILE requis")
	}
	if bearer != "" && internal == bearer {
		return Config{}, errors.New("meetbackend: MEET_INTERNAL_TOKEN doit être distinct de MEET_BACKEND_TOKEN")
	}
	listenAddr := strings.TrimSpace(os.Getenv("MEET_BACKEND_LISTEN"))
	if listenAddr == "" {
		listenAddr = defaultListenAddr
	}
	stateFile := strings.TrimSpace(os.Getenv("MEET_STATE_FILE"))
	if stateFile == "" {
		stateFile = filepath.Join(dataDir, defaultStateFile)
	}
	return Config{
		ListenAddr:    listenAddr,
		Token:         bearer,
		InternalToken: internal,
		DataDir:       dataDir,
		StateFile:     stateFile,
	}, nil
}

func resolveSecret(envKey string) (string, error) {
	value := strings.TrimSpace(os.Getenv(envKey))
	if value != "" {
		return value, nil
	}
	if path := strings.TrimSpace(os.Getenv(envKey + "_FILE")); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("meetbackend: lecture %s: %w", envKey+"_FILE", err)
		}
		value = strings.TrimSpace(string(raw))
	}
	return value, nil
}

// RunFromEnv starts the backend HTTP service and blocks until ctx is cancelled
// or the HTTP server fails.
func RunFromEnv(ctx context.Context) error {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return err
	}
	if cfg.Token == "" {
		return errors.New("meetbackend: MEET_BACKEND_TOKEN ou MEET_BACKEND_TOKEN_FILE requis")
	}
	if cfg.InternalToken == "" {
		return errors.New("meetbackend: MEET_INTERNAL_TOKEN ou MEET_INTERNAL_TOKEN_FILE requis")
	}
	if cfg.InternalToken == cfg.Token {
		return errors.New("meetbackend: MEET_INTERNAL_TOKEN doit être distinct de MEET_BACKEND_TOKEN")
	}
	backend, err := New(cfg)
	if err != nil {
		return err
	}
	log.Printf("MiniCloud Meet backend listening on %s", cfg.ListenAddr)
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
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
