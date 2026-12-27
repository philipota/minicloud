package dbstudio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const configSectionPrefix = "dbstudio:"

var (
	schemaNameRE   = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
	instanceIDRE   = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	kidRE          = regexp.MustCompile(`^[0-9a-f]{16}$`)
	errInvalidConf = errors.New("configuration DB Studio invalide")
)

// TenantConfig holds non-secret metadata for an externally operated LibreDB
// Studio instance. Governance DSNs, Studio storage DSNs and OIDC secrets never
// live here.
type TenantConfig struct {
	Enabled          bool   `json:"enabled"`
	StudioURL        string `json:"studioUrl,omitempty"`
	GovernanceSchema string `json:"governanceSchema,omitempty"`
	InstanceID       string `json:"instanceId,omitempty"`
	SealerKID        string `json:"sealerKid,omitempty"`
	SealerPublicKey  string `json:"sealerPublicKey,omitempty"`
	OIDCClientID     string `json:"oidcClientId,omitempty"`
}

func configSection(tenantUID string) string {
	return configSectionPrefix + strings.TrimSpace(tenantUID)
}

// DefaultStudioURL returns the conventional Studio URL keyed by the immutable
// tenant UID so renaming a tenant never changes the URL.
func DefaultStudioURL(tenantUID, internalDomain string) string {
	tenant := strings.ToLower(strings.TrimSpace(tenantUID))
	domainName := strings.ToLower(strings.TrimSpace(internalDomain))
	if domainName == "" {
		domainName = "home.lab"
	}
	if tenant == "" {
		return "https://db." + domainName
	}
	return "https://db." + tenant + "." + domainName
}

func ValidateTenantConfig(cfg TenantConfig) error {
	if cfg.Enabled && strings.TrimSpace(cfg.StudioURL) == "" {
		return fmt.Errorf("%w: studioUrl requis lorsque le service est activé", errInvalidConf)
	}
	if raw := strings.TrimSpace(cfg.StudioURL); raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return fmt.Errorf("%w: studioUrl doit être une URL http(s) sans identifiants, requête ni fragment", errInvalidConf)
		}
	}
	if cfg.GovernanceSchema != "" && !schemaNameRE.MatchString(cfg.GovernanceSchema) {
		return fmt.Errorf("%w: governanceSchema doit matcher ^[a-z_][a-z0-9_]{0,62}$", errInvalidConf)
	}
	if cfg.InstanceID != "" && !instanceIDRE.MatchString(cfg.InstanceID) {
		return fmt.Errorf("%w: instanceId doit matcher ^[A-Za-z0-9._:-]{1,128}$", errInvalidConf)
	}
	if cfg.SealerKID != "" && !kidRE.MatchString(cfg.SealerKID) {
		return fmt.Errorf("%w: sealerKid doit être 16 caractères hexadécimaux minuscules", errInvalidConf)
	}
	if raw := strings.TrimSpace(cfg.SealerPublicKey); raw != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil || len(decoded) != 32 {
			return fmt.Errorf("%w: sealerPublicKey doit être une clé X25519 brute de 32 octets en base64url sans padding", errInvalidConf)
		}
	}
	return nil
}

func NormalizeTenantConfig(cfg TenantConfig) TenantConfig {
	cfg.StudioURL = strings.TrimRight(strings.TrimSpace(cfg.StudioURL), "/")
	cfg.GovernanceSchema = strings.TrimSpace(cfg.GovernanceSchema)
	cfg.InstanceID = strings.TrimSpace(cfg.InstanceID)
	cfg.SealerKID = strings.TrimSpace(cfg.SealerKID)
	cfg.SealerPublicKey = strings.TrimSpace(cfg.SealerPublicKey)
	cfg.OIDCClientID = strings.TrimSpace(cfg.OIDCClientID)
	if cfg.GovernanceSchema == "" {
		cfg.GovernanceSchema = "bridge"
	}
	// DB Studio always uses the managed OIDC client. Ignore any other value
	// supplied by clients so the stored configuration cannot drift from the
	// client actually created by MiniCloud Identity.
	cfg.OIDCClientID = "minicloud-dbstudio"
	return cfg
}

// LoadTenantConfig reads the tenant DB Studio settings. A missing row yields
// disabled defaults with schema "bridge".
func LoadTenantConfig(ctx context.Context, st *store.Store, tenantUID string) (TenantConfig, int64, error) {
	if st == nil || strings.TrimSpace(tenantUID) == "" {
		return TenantConfig{}, 0, errors.New("dbstudio: store et tenant requis")
	}
	cfg := NormalizeTenantConfig(TenantConfig{})
	raw, err := st.GetSetting(ctx, configSection(tenantUID))
	if errors.Is(err, store.ErrNotFound) {
		return cfg, 0, nil
	}
	if err != nil {
		return TenantConfig{}, 0, err
	}
	if len(raw.Value) > 0 {
		if err := json.Unmarshal(raw.Value, &cfg); err != nil {
			return TenantConfig{}, 0, fmt.Errorf("dbstudio: configuration illisible: %w", err)
		}
		cfg = NormalizeTenantConfig(cfg)
	}
	return cfg, raw.Version, nil
}

// SaveTenantConfig validates and writes non-secret tenant metadata using the
// settings table optimistic version check.
func SaveTenantConfig(ctx context.Context, st *store.Store, tenantUID string, cfg TenantConfig, expectVersion int64, actor string) (TenantConfig, int64, error) {
	if st == nil || strings.TrimSpace(tenantUID) == "" {
		return TenantConfig{}, 0, errors.New("dbstudio: store et tenant requis")
	}
	cfg = NormalizeTenantConfig(cfg)
	if err := ValidateTenantConfig(cfg); err != nil {
		return TenantConfig{}, 0, err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return TenantConfig{}, 0, err
	}
	if err := st.UpdateSettingIfVersion(ctx, domain.Setting{
		Section: configSection(tenantUID), Value: raw, UpdatedBy: actor,
	}, expectVersion); err != nil {
		return TenantConfig{}, 0, err
	}
	return LoadTenantConfig(ctx, st, tenantUID)
}
