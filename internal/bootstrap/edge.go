package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/runtime/backends"
	"github.com/philipota/minicloud/internal/secrets"
)

// OpenEdgeManager opens the same edge manager configuration as minicloudd for
// guarded local operator commands such as backup restore.
func OpenEdgeManager(ctx context.Context, stateDir string) (*edge.Manager, func() error, error) {
	if strings.TrimSpace(stateDir) == "" {
		return nil, nil, errors.New("state dir requis")
	}
	cfg, err := LoadConfig(stateDir)
	if err != nil {
		return nil, nil, err
	}
	if !cfg.EdgeEnabled {
		return nil, nil, errors.New("edge public Corvus désactivé dans bootstrap.json")
	}
	key, err := loadOrCreateMasterKey(stateDir)
	if err != nil {
		return nil, nil, err
	}
	st, _, err := openControlStore(ctx, stateDir, cfg.DatabaseMode, "", cfg.DatabaseDSNFile)
	if err != nil {
		return nil, nil, err
	}
	closeStore := func() error { return st.Close() }
	secSvc, err := secrets.NewService(st, key)
	if err != nil {
		_ = closeStore()
		return nil, nil, fmt.Errorf("secrets: %w", err)
	}
	rtDriver, err := backends.Open(backends.Options{
		StateDir: stateDir, AppUser: cfg.AppUser, AppGroup: cfg.AppGroup,
		SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR"), InternalDomain: cfg.InternalDomain,
	})
	if err != nil {
		_ = closeStore()
		return nil, nil, fmt.Errorf("runtime local-systemd-podman: %w", err)
	}
	mgr, err := edge.NewManager(edge.ManagerConfig{
		Store: st, Secrets: secSvc, Runtime: rtDriver, Audit: audit.NewLogger(st),
		PublicURL: cfg.PublicURL, AdminEmail: cfg.EdgeAdminEmail, ACMEEmail: cfg.ACMEEmail,
		Image: cfg.EdgeImage, InternalDomain: cfg.InternalDomain,
		InternalIngressListen: cfg.IngressHTTPSListen, PublicIngressHTTPListen: cfg.IngressHTTPListen,
		PublicMQTTTLSListen: edge.DefaultPublicMQTTTLSListen,
		TLSProvider:         cfg.TLSTermination, HTTPPort: cfg.EdgeHTTPPort, HTTPSPort: cfg.EdgeHTTPSPort, MQTTTLSPort: cfg.EdgeMQTTTLSPort,
		TrustedProxies: cfg.EdgeTrustedProxies, StateDir: stateDir,
	})
	if err != nil {
		_ = closeStore()
		return nil, nil, fmt.Errorf("edge: %w", err)
	}
	return mgr, closeStore, nil
}
