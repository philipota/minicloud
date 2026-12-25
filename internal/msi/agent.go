package msi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SidecarIdentityHeader is the non-secret X-IDENTITY-HEADER value shared by
// application containers and the pod-local MSI sidecar.
const SidecarIdentityHeader = "minicloud"

// IdentityConfig describes one managed identity exposed by the sidecar.
type IdentityConfig struct {
	Type          string `json:"type,omitempty"`
	ClientID      string `json:"clientId"`
	ObjectID      string `json:"objectId,omitempty"`
	ResourceID    string `json:"resourceId,omitempty"`
	TokenURL      string `json:"tokenUrl"`
	CertFile      string `json:"certFile,omitempty"`
	KeyFile       string `json:"keyFile,omitempty"`
	FullChainFile string `json:"fullChainFile,omitempty"`
	CAFile        string `json:"caFile,omitempty"`
}

// AgentConfig configures the pod-local MSI sidecar.
type AgentConfig struct {
	Identities     []IdentityConfig `json:"identities,omitempty"`
	ListenAddr     string
	TokenURL       string
	CertFile       string
	KeyFile        string
	FullChainFile  string
	CAFile         string
	ConfigFile     string
	ClientID       string
	ObjectID       string
	ResourceID     string
	Type           string `json:"type,omitempty"`
	IdentityHeader string
	HTTPClient     *http.Client
	Now            func() time.Time
}

// AgentConfigFromEnv reads the standardized sidecar environment. The
// application container never receives these variables or the certificate.
func AgentConfigFromEnv() AgentConfig {
	return AgentConfig{
		ListenAddr:     envOr("MINICLOUD_MSI_LISTEN_ADDR", SidecarListenAddr),
		TokenURL:       strings.TrimSpace(os.Getenv("MINICLOUD_MSI_TOKEN_URL")),
		CertFile:       envOr("MINICLOUD_MSI_CERT_FILE", CertFile),
		KeyFile:        envOr("MINICLOUD_MSI_KEY_FILE", KeyFile),
		FullChainFile:  envOr("MINICLOUD_MSI_FULLCHAIN_FILE", FullChainFile),
		CAFile:         envOr("MINICLOUD_MSI_CA_FILE", CAFile),
		ConfigFile:     envOr("MINICLOUD_MSI_CONFIG_FILE", CertMountDir+"/config.json"),
		ClientID:       strings.TrimSpace(os.Getenv("MINICLOUD_MSI_CLIENT_ID")),
		ObjectID:       strings.TrimSpace(os.Getenv("MINICLOUD_MSI_OBJECT_ID")),
		ResourceID:     strings.TrimSpace(os.Getenv("MINICLOUD_MSI_RESOURCE_ID")),
		IdentityHeader: strings.TrimSpace(os.Getenv("MINICLOUD_MSI_IDENTITY_HEADER")),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

type cachedToken struct {
	token     tokenResponse
	expiresAt time.Time
}

// Agent is the standardized sidecar HTTP backend. It talks to the MiniCloud
// token endpoint using a certificate assertion and serves the IMDS-compatible
// token API only inside the pod network namespace.
type Agent struct {
	cfg          AgentConfig
	customClient *http.Client
	now          func() time.Time
	mu           sync.Mutex
	cache        map[string]cachedToken
}

type tokenResponse struct {
	AccessToken  string
	TokenType    string
	Resource     string
	ClientID     string
	ExpiresIn    int64
	ExpiresOn    int64
	NotBefore    int64
	ExtExpiresIn int64
}

// NewAgent builds a sidecar agent.
func NewAgent(cfg AgentConfig) *Agent {
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		cfg.ListenAddr = SidecarListenAddr
	}
	if strings.TrimSpace(cfg.CertFile) == "" {
		cfg.CertFile = CertFile
	}
	if strings.TrimSpace(cfg.KeyFile) == "" {
		cfg.KeyFile = KeyFile
	}
	if strings.TrimSpace(cfg.FullChainFile) == "" {
		cfg.FullChainFile = FullChainFile
	}
	if strings.TrimSpace(cfg.CAFile) == "" {
		cfg.CAFile = CAFile
	}
	if strings.TrimSpace(cfg.ConfigFile) == "" {
		cfg.ConfigFile = CertMountDir + "/config.json"
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Agent{cfg: cfg, customClient: cfg.HTTPClient, now: now, cache: map[string]cachedToken{}}
}

func newTokenHTTPClient(caFile string) *http.Client {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(caFile) != "" {
		if raw, err := os.ReadFile(caFile); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(raw) {
				tlsCfg.RootCAs = pool
			}
		}
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsCfg}}
}

func writeAgentError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": description})
}

func (a *Agent) handleToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeAgentError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET ou POST requis")
		return
	}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			writeAgentError(w, http.StatusBadRequest, "invalid_request", "formulaire invalide")
			return
		}
	}
	if r.URL.Path == "/metadata/identity/oauth2/token" && !strings.EqualFold(strings.TrimSpace(r.Header.Get("Metadata")), "true") {
		writeAgentError(w, http.StatusBadRequest, "invalid_request", "Required metadata header not specified")
		return
	}
	if a.cfg.IdentityHeader != "" && r.URL.Path == "/msi/token" {
		if r.Header.Get("X-IDENTITY-HEADER") != a.cfg.IdentityHeader {
			writeAgentError(w, http.StatusUnauthorized, "invalid_request", "Invalid identity header")
			return
		}
	}
	cfg, err := a.effectiveConfig()
	if err != nil {
		writeAgentError(w, http.StatusServiceUnavailable, "server_error", "Sidecar identity configuration incomplete")
		return
	}
	resource := strings.TrimSpace(firstNonEmpty(r.FormValue("resource"), r.URL.Query().Get("resource")))
	if resource == "" {
		if scope := strings.TrimSpace(firstNonEmpty(r.FormValue("scope"), r.URL.Query().Get("scope"))); scope != "" {
			resource = strings.TrimSuffix(strings.Fields(scope)[0], "/.default")
		}
	}
	if resource == "" {
		writeAgentError(w, http.StatusBadRequest, "invalid_request", "Required query parameter 'resource' is missing")
		return
	}
	if strings.ContainsAny(resource, "\r\n\x00 ") || len(resource) > 512 {
		writeAgentError(w, http.StatusBadRequest, "invalid_request", "Invalid resource")
		return
	}
	selectors := 0
	clientSel := strings.TrimSpace(firstNonEmpty(
		r.FormValue("client_id"), r.URL.Query().Get("client_id"),
		r.FormValue("clientid"), r.URL.Query().Get("clientid"),
	))
	objectSel := strings.TrimSpace(firstNonEmpty(r.FormValue("object_id"), r.URL.Query().Get("object_id")))
	resourceSel := strings.TrimSpace(firstNonEmpty(
		r.FormValue("msi_res_id"), r.URL.Query().Get("msi_res_id"),
		r.FormValue("mi_res_id"), r.URL.Query().Get("mi_res_id"),
	))
	if clientSel != "" {
		selectors++
	}
	if objectSel != "" {
		selectors++
	}
	if resourceSel != "" {
		selectors++
	}
	if selectors > 1 {
		writeAgentError(w, http.StatusBadRequest, "invalid_request", "client_id, object_id and msi_res_id/mi_res_id are mutually exclusive")
		return
	}
	identities := effectiveIdentities(cfg)
	if len(identities) == 0 {
		writeAgentError(w, http.StatusServiceUnavailable, "server_error", "Sidecar identity configuration incomplete")
		return
	}
	var selected *IdentityConfig
	if selectors == 0 {
		if len(identities) == 1 {
			selected = &identities[0]
		} else {
			// Azure compatibility: when a resource has both its system-assigned
			// identity and user-assigned identities, a request without a
			// selector uses the system-assigned identity. Several user-assigned
			// identities without a system identity still require a selector.
			for i := range identities {
				if identities[i].Type == "SystemAssigned" {
					selected = &identities[i]
					break
				}
			}
			if selected == nil {
				writeAgentError(w, http.StatusBadRequest, "invalid_request", "Multiple user assigned identities exist, please specify client_id, object_id or msi_res_id in the token request")
				return
			}
		}
	} else {
		for i := range identities {
			id := &identities[i]
			if clientSel != "" && id.ClientID != clientSel {
				continue
			}
			if objectSel != "" && id.ObjectID != objectSel {
				continue
			}
			if resourceSel != "" && id.ResourceID != resourceSel {
				continue
			}
			selected = id
			break
		}
		if selected == nil {
			writeAgentError(w, http.StatusBadRequest, "invalid_request", "Identity not found")
			return
		}
	}
	cfg = configForIdentity(cfg, *selected)
	tok, err := a.token(r.Context(), cfg, resource)
	if err != nil {
		writeAgentError(w, http.StatusBadGateway, "server_error", "identity token exchange failed")
		return
	}
	now := a.now().UTC()
	expiresIn := tok.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = tok.ExpiresOn - now.Unix()
	}
	if expiresIn <= 0 {
		expiresIn = int64((TokenTTLSeconds))
	}
	expiresOn := tok.ExpiresOn
	if expiresOn <= 0 {
		expiresOn = now.Add(time.Duration(expiresIn) * time.Second).Unix()
	}
	notBefore := tok.NotBefore
	if notBefore <= 0 {
		notBefore = now.Unix()
	}
	resourceOut := tok.Resource
	if resourceOut == "" {
		resourceOut = resource
	}
	tokenType := tok.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"access_token":   tok.AccessToken,
		"client_id":      firstNonEmpty(tok.ClientID, selected.ClientID),
		"expires_in":     strconv.FormatInt(expiresIn, 10),
		"expires_on":     strconv.FormatInt(expiresOn, 10),
		"ext_expires_in": strconv.FormatInt(firstPositive(tok.ExtExpiresIn, expiresIn), 10),
		"not_before":     strconv.FormatInt(notBefore, 10),
		"resource":       resourceOut,
		"token_type":     tokenType,
	})
}

func identityCertStamp(cfg AgentConfig) string {
	stat := func(path string) string {
		info, err := os.Stat(path)
		if err != nil {
			return "missing"
		}
		return strconv.FormatInt(info.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(info.Size(), 10)
	}
	return stat(cfg.FullChainFile) + "|" + stat(cfg.KeyFile)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func firstPositive(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func resolveConfigPath(baseDir, value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "/") || baseDir == "" {
		return value
	}
	return baseDir + "/" + value
}

func effectiveIdentities(cfg AgentConfig) []IdentityConfig {
	if len(cfg.Identities) > 0 {
		return cfg.Identities
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil
	}
	return []IdentityConfig{{
		Type: cfg.Type, ClientID: cfg.ClientID, ObjectID: cfg.ObjectID, ResourceID: cfg.ResourceID, TokenURL: cfg.TokenURL,
		CertFile: cfg.CertFile, KeyFile: cfg.KeyFile, FullChainFile: cfg.FullChainFile, CAFile: cfg.CAFile,
	}}
}

func configForIdentity(base AgentConfig, id IdentityConfig) AgentConfig {
	cfg := base
	cfg.ClientID, cfg.ObjectID, cfg.ResourceID, cfg.TokenURL = id.ClientID, id.ObjectID, id.ResourceID, id.TokenURL
	if strings.TrimSpace(id.Type) != "" {
		cfg.Type = id.Type
	}
	if strings.TrimSpace(id.CertFile) != "" {
		cfg.CertFile = id.CertFile
	}
	if strings.TrimSpace(id.KeyFile) != "" {
		cfg.KeyFile = id.KeyFile
	}
	if strings.TrimSpace(id.FullChainFile) != "" {
		cfg.FullChainFile = id.FullChainFile
	}
	if strings.TrimSpace(id.CAFile) != "" {
		cfg.CAFile = id.CAFile
	}
	return cfg
}

func (a *Agent) effectiveConfig() (AgentConfig, error) {
	cfg := a.cfg
	if strings.TrimSpace(cfg.ConfigFile) != "" {
		if raw, err := os.ReadFile(cfg.ConfigFile); err == nil {
			var fileCfg AgentConfig
			if jerr := json.Unmarshal(raw, &fileCfg); jerr != nil {
				return cfg, jerr
			}
			baseDir := filepath.Dir(cfg.ConfigFile)
			if strings.TrimSpace(fileCfg.TokenURL) != "" {
				cfg.TokenURL = strings.TrimSpace(fileCfg.TokenURL)
			}
			if strings.TrimSpace(fileCfg.ClientID) != "" {
				cfg.ClientID = strings.TrimSpace(fileCfg.ClientID)
			}
			if strings.TrimSpace(fileCfg.ObjectID) != "" {
				cfg.ObjectID = strings.TrimSpace(fileCfg.ObjectID)
			}
			if strings.TrimSpace(fileCfg.ResourceID) != "" {
				cfg.ResourceID = strings.TrimSpace(fileCfg.ResourceID)
			}
			if strings.TrimSpace(fileCfg.Type) != "" {
				cfg.Type = strings.TrimSpace(fileCfg.Type)
			}
			for _, id := range fileCfg.Identities {
				id.TokenURL = firstNonEmpty(id.TokenURL, fileCfg.TokenURL, cfg.TokenURL)
				id.CertFile = resolveConfigPath(baseDir, firstNonEmpty(id.CertFile, cfg.CertFile))
				id.KeyFile = resolveConfigPath(baseDir, firstNonEmpty(id.KeyFile, cfg.KeyFile))
				id.FullChainFile = resolveConfigPath(baseDir, firstNonEmpty(id.FullChainFile, cfg.FullChainFile))
				id.CAFile = resolveConfigPath(baseDir, firstNonEmpty(id.CAFile, cfg.CAFile))
				cfg.Identities = append(cfg.Identities, id)
			}
			if len(cfg.Identities) == 0 && cfg.ClientID != "" {
				cfg.CertFile = resolveConfigPath(baseDir, cfg.CertFile)
				cfg.KeyFile = resolveConfigPath(baseDir, cfg.KeyFile)
				cfg.FullChainFile = resolveConfigPath(baseDir, cfg.FullChainFile)
				cfg.CAFile = resolveConfigPath(baseDir, cfg.CAFile)
			}
		} else if !os.IsNotExist(err) {
			return cfg, err
		}
	}
	if len(effectiveIdentities(cfg)) == 0 || strings.TrimSpace(cfg.TokenURL) == "" {
		return cfg, errors.New("configuration d'identité absente")
	}
	return cfg, nil
}

func (a *Agent) token(ctx context.Context, cfg AgentConfig, resource string) (tokenResponse, error) {
	if _, err := os.Stat(cfg.FullChainFile); err != nil {
		return tokenResponse{}, fmt.Errorf("certificat d'identité absent: %w", err)
	}
	if _, err := os.Stat(cfg.KeyFile); err != nil {
		return tokenResponse{}, fmt.Errorf("clé d'identité absente: %w", err)
	}
	cacheKey := cfg.ClientID + "|" + resource + "|" + identityCertStamp(cfg)
	a.mu.Lock()
	if cached, ok := a.cache[cacheKey]; ok && a.now().UTC().Add(time.Minute).Before(cached.expiresAt) {
		a.mu.Unlock()
		return cached.token, nil
	}
	a.mu.Unlock()

	chainPEM, err := os.ReadFile(cfg.FullChainFile)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("lecture chaîne d'identité: %w", err)
	}
	keyPEM, err := os.ReadFile(cfg.KeyFile)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("lecture clé d'identité: %w", err)
	}
	assertion, err := BuildAssertion(cfg.ClientID, cfg.TokenURL, chainPEM, keyPEM, a.now(), 5*time.Minute)
	if err != nil {
		return tokenResponse{}, err
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", cfg.ClientID)
	form.Set("client_assertion_type", ClientAssertionType)
	form.Set("client_assertion", assertion)
	form.Set("resource", resource)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := a.customClient
	if client == nil {
		client = newTokenHTTPClient(cfg.CAFile)
	}
	resp, err := client.Do(req)
	if err != nil {
		return tokenResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return tokenResponse{}, fmt.Errorf("endpoint de jeton a retourné HTTP %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return tokenResponse{}, errors.New("réponse de jeton invalide")
	}
	accessToken, _ := body["access_token"].(string)
	if strings.TrimSpace(accessToken) == "" {
		return tokenResponse{}, errors.New("access_token absent")
	}
	out := tokenResponse{
		AccessToken:  accessToken,
		TokenType:    stringValue(body["token_type"]),
		Resource:     stringValue(body["resource"]),
		ClientID:     stringValue(body["client_id"]),
		ExpiresIn:    intValue(body["expires_in"]),
		ExpiresOn:    intValue(body["expires_on"]),
		NotBefore:    intValue(body["not_before"]),
		ExtExpiresIn: intValue(body["ext_expires_in"]),
	}
	now := a.now().UTC()
	if out.ExpiresOn <= 0 {
		ttl := out.ExpiresIn
		if ttl <= 0 {
			ttl = int64(TokenTTLSeconds)
		}
		out.ExpiresOn = now.Add(time.Duration(ttl) * time.Second).Unix()
	}
	a.mu.Lock()
	a.cache[cacheKey] = cachedToken{token: out, expiresAt: time.Unix(out.ExpiresOn, 0).UTC()}
	a.mu.Unlock()
	return out, nil
}

func stringValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

func intValue(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

// Handler exposes the IMDS-compatible token API.
func (a *Agent) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/msi/token", a.handleToken)
	mux.HandleFunc("/metadata/identity/oauth2/token", a.handleToken)
	return mux
}

// Run starts the sidecar HTTP server until ctx is cancelled.
func (a *Agent) Run(ctx context.Context) error {
	srv := &http.Server{Addr: a.cfg.ListenAddr, Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// RunFromEnv runs the sidecar from MSI_* environment variables.
func RunFromEnv(ctx context.Context) error {
	return NewAgent(AgentConfigFromEnv()).Run(ctx)
}
