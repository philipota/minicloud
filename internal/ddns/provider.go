package ddns

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Record mirrors the lexicon-style DNS record model.
type Record struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl,omitempty"`
}

// RecordProvider is the provider-agnostic DNS zone API (inspired by Lexicon
// and the certbot/nginx-proxy-manager DNS plugins).
type RecordProvider interface {
	ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error)
	CreateRecord(ctx context.Context, zone string, rec Record) error
	UpdateRecord(ctx context.Context, zone, id string, rec Record) error
	DeleteRecord(ctx context.Context, zone, id string) error
}

// ProviderConfig describes one DNS/DDNS provider instance. Non-secret values
// live in Options; credentials are referenced through SecretFiles or SecretEnv
// and resolved at runtime so bootstrap.json never contains secrets.
type ProviderConfig struct {
	Name        string            `json:"name"`
	Provider    string            `json:"provider"`
	Zone        string            `json:"zone,omitempty"`
	Hostname    string            `json:"hostname,omitempty"`
	Endpoint    string            `json:"endpoint,omitempty"`
	TTL         int               `json:"ttl,omitempty"`
	Options     map[string]string `json:"options,omitempty"`
	SecretFiles map[string]string `json:"secretFiles,omitempty"`
	SecretEnv   map[string]string `json:"secretEnv,omitempty"`
	UpdateIP    bool              `json:"updateIp,omitempty"`
	DNS01       bool              `json:"dns01,omitempty"`
	Secrets     map[string]string `json:"-"`
}

func (c ProviderConfig) Option(key string) string {
	if v, ok := c.Options[key]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if v, ok := c.Secrets[key]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return ""
}

func readCredential(stateDir, filePath, envName string) (string, error) {
	return readCredentialWithResolver(stateDir, filePath, envName, nil)
}

// readCredentialWithResolver reads a credential from its environment variable
// or secret file, then resolves an explicit secret:// KeyVault reference
// through resolve when present. A missing resolve with a secret:// value fails
// closed. Secret values are never embedded in errors.
func readCredentialWithResolver(stateDir, filePath, envName string, resolve func(string) (string, error)) (string, error) {
	value := ""
	if strings.TrimSpace(envName) != "" {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			value = v
		}
	}
	if value == "" && strings.TrimSpace(filePath) != "" {
		path := strings.TrimSpace(filePath)
		if !filepath.IsAbs(path) {
			path = filepath.Join(stateDir, path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		value = strings.TrimSpace(string(raw))
	}
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, "secret://") {
		return value, nil
	}
	if resolve == nil {
		return "", errors.New("résolution KeyVault indisponible")
	}
	resolved, err := resolve(value)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(resolved), nil
}

// ResolveSecrets loads credential files/environment variables into Secrets.
func (c ProviderConfig) ResolveSecrets(stateDir string) (ProviderConfig, error) {
	return c.ResolveSecretsWithResolver(stateDir, nil)
}

// ResolveSecretsWithResolver loads credential files/environment variables into
// Secrets, resolving explicit secret:// KeyVault references through resolve.
func (c ProviderConfig) ResolveSecretsWithResolver(stateDir string, resolve func(string) (string, error)) (ProviderConfig, error) {
	out := c
	out.Secrets = map[string]string{}
	keys := map[string]bool{}
	for k := range c.SecretFiles {
		keys[k] = true
	}
	for k := range c.SecretEnv {
		keys[k] = true
	}
	for k := range keys {
		val, err := readCredentialWithResolver(stateDir, c.SecretFiles[k], c.SecretEnv[k], resolve)
		if err != nil {
			return out, fmt.Errorf("provider %s secret %s: %w", c.Name, k, err)
		}
		if strings.TrimSpace(val) != "" {
			out.Secrets[k] = strings.TrimSpace(val)
		}
	}
	return out, nil
}

// LoadProviderConfigs reads a JSON array of provider configs from a file.
func LoadProviderConfigs(path string) ([]ProviderConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list []ProviderConfig
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("configuration providers DNS invalide: %w", err)
	}
	return list, nil
}

func fqdn(name string) string {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	return name
}

func subdomainForZone(zone, name string) (string, error) {
	zone = fqdn(zone)
	name = fqdn(name)
	if zone == "" {
		return "", errors.New("zone DNS requise")
	}
	if name == zone {
		return "", nil
	}
	if !strings.HasSuffix(name, "."+zone) {
		return "", fmt.Errorf("nom %q hors de la zone %q", name, zone)
	}
	return strings.TrimSuffix(name, "."+zone), nil
}

func absoluteName(zone, sub string) string {
	zone = fqdn(zone)
	sub = fqdn(sub)
	if sub == "" || sub == "@" {
		return zone
	}
	if sub == zone || strings.HasSuffix(sub, "."+zone) {
		return sub
	}
	return sub + "." + zone
}

// UpsertRecord creates or updates a record using the provider API. For A/AAAA
// it keeps a single target; for TXT it preserves concurrent records with a
// different content (needed for simultaneous ACME DNS-01 challenges).
func UpsertRecord(ctx context.Context, p RecordProvider, zone string, rec Record, ttl int) error {
	rec.Name = fqdn(rec.Name)
	rec.Type = strings.ToUpper(strings.TrimSpace(rec.Type))
	if rec.TTL <= 0 {
		rec.TTL = ttl
	}
	if rec.TTL <= 0 {
		rec.TTL = 60
	}
	existing, err := p.ListRecords(ctx, zone, rec.Type, rec.Name)
	if err != nil {
		return err
	}
	match := func(r Record) bool {
		if rec.Type == "TXT" {
			return normalizeTXT(r.Content) == normalizeTXT(rec.Content)
		}
		return fqdn(r.Content) == fqdn(rec.Content)
	}
	var matching []Record
	for _, r := range existing {
		if fqdn(r.Name) != rec.Name {
			continue
		}
		if match(r) {
			matching = append(matching, r)
		}
	}
	if len(matching) > 0 {
		for _, r := range matching {
			if r.TTL == rec.TTL || rec.TTL == 0 {
				continue
			}
			update := rec
			update.ID = r.ID
			if err := p.UpdateRecord(ctx, zone, r.ID, update); err != nil {
				return err
			}
		}
		if rec.Type == "TXT" {
			return nil
		}
		// A/AAAA: remove stale records with other targets.
		for _, r := range existing {
			if fqdn(r.Name) == rec.Name && !match(r) && r.ID != "" {
				if err := p.DeleteRecord(ctx, zone, r.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if rec.Type != "TXT" && len(existing) > 0 {
		first := existing[0]
		update := rec
		update.ID = first.ID
		if err := p.UpdateRecord(ctx, zone, first.ID, update); err != nil {
			return err
		}
		for _, r := range existing[1:] {
			if r.ID != "" {
				if err := p.DeleteRecord(ctx, zone, r.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return p.CreateRecord(ctx, zone, rec)
}

// UpdateAddress updates an A or AAAA record through any RecordProvider.
func UpdateAddress(ctx context.Context, p RecordProvider, zone, hostname string, ip net.IP) error {
	if ip == nil || !validPublicIP(ip) {
		return errors.New("IP publique invalide")
	}
	rtype := "AAAA"
	if ip.To4() != nil {
		rtype = "A"
	}
	return UpsertRecord(ctx, p, zone, Record{Type: rtype, Name: fqdn(hostname), Content: ip.String()}, 60)
}

// RecordUpdater adapts a RecordProvider to the Updater interface.
type RecordUpdater struct {
	Provider RecordProvider
	Zone     string
}

func (u *RecordUpdater) Update(ctx context.Context, hostname string, ip net.IP) error {
	return UpdateAddress(ctx, u.Provider, u.Zone, hostname, ip)
}

// DNS01Adapter adapts any RecordProvider to the ingress DNS01Provider API.
type DNS01Adapter struct {
	Provider RecordProvider
	Zone     string
}

func (a *DNS01Adapter) PresentDNS01(ctx context.Context, name, value string) error {
	if a == nil || a.Provider == nil {
		return errors.New("provider DNS-01 absent")
	}
	return UpsertRecord(ctx, a.Provider, a.Zone, Record{Type: "TXT", Name: fqdn(name), Content: value}, 60)
}

func (a *DNS01Adapter) CleanUpDNS01(ctx context.Context, name, value string) error {
	if a == nil || a.Provider == nil {
		return nil
	}
	records, err := a.Provider.ListRecords(ctx, a.Zone, "TXT", fqdn(name))
	if err != nil {
		return err
	}
	for _, rec := range records {
		if fqdn(rec.Name) == fqdn(name) && normalizeTXT(rec.Content) == normalizeTXT(value) {
			if err := a.Provider.DeleteRecord(ctx, a.Zone, rec.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// BuildRecordProvider instantiates a native DNS provider from configuration.
func BuildRecordProvider(cfg ProviderConfig) (RecordProvider, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	endpoint := strings.TrimSpace(cfg.Endpoint)
	client := &http.Client{Timeout: 15 * time.Second}
	switch provider {
	case "ovh", "ovh-api":
		api := &OVHAPI{
			Endpoint: endpoint, ApplicationKey: cfg.Option("applicationKey"),
			ApplicationSecret: cfg.Option("applicationSecret"), ConsumerKey: cfg.Option("consumerKey"),
			Zone: cfg.Zone, SubDomain: cfg.Option("subDomain"), FieldType: cfg.Option("fieldType"),
			Client: client,
		}
		if cfg.TTL > 0 {
			api.TTL = cfg.TTL
		}
		return api, nil
	case "cloudflare":
		return newCloudflareProvider(cfg, client)
	case "hetzner":
		return newHetznerProvider(cfg, client)
	case "desec":
		return newDeSECProvider(cfg, client)
	case "digitalocean", "digital-ocean":
		return newDigitalOceanProvider(cfg, client)
	case "rfc2136", "ddns", "nsupdate":
		return newRFC2136Provider(cfg)
	default:
		return nil, fmt.Errorf("provider DNS non supporté: %q", cfg.Provider)
	}
}

// BuildUpdater instantiates an Updater for an IP-publishing target config.
func BuildUpdater(cfg ProviderConfig) (Updater, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "ovh-dynhost" || provider == "dyndns2" || isDynDNSPreset(provider) {
		return buildDynDNS2Provider(cfg)
	}
	rec, err := BuildRecordProvider(cfg)
	if err != nil {
		return nil, err
	}
	return &RecordUpdater{Provider: rec, Zone: cfg.Zone}, nil
}

// BuildDNS01Provider instantiates an ingress DNS-01 provider adapter.
func BuildDNS01Provider(cfg ProviderConfig) (*DNS01Adapter, error) {
	rec, err := BuildRecordProvider(cfg)
	if err != nil {
		return nil, err
	}
	return &DNS01Adapter{Provider: rec, Zone: cfg.Zone}, nil
}

func decodeB64(value string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimSpace(value))
}
