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
	"strconv"
	"strings"
	"sync"
	"time"
)

// AgentConfig configures the pod-local MSI sidecar.
type AgentConfig struct {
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
	IdentityHeader string
	HTTPClient     *http.Client
	Now            func() time.Time
}

// AgentConfigFromEnv reads the standardized sidecar environment. The
// application container never receives these variables or the certificate.
func AgentConfigFromEnv() AgentConfig {
	return AgentConfig{
		ListenAddr:     envOr("MSI_LISTEN_ADDR", SidecarListenAddr),
		TokenURL:       strings.TrimSpace(os.Getenv("MSI_TOKEN_URL")),
		CertFile:       envOr("MSI_CERT_FILE", CertFile),
		KeyFile:        envOr("MSI_KEY_FILE", KeyFile),
		FullChainFile:  envOr("MSI_FULLCHAIN_FILE", FullChainFile),
		CAFile:         envOr("MSI_CA_FILE", CAFile),
		ConfigFile:     envOr("MSI_CONFIG_FILE", CertMountDir+"/config.json"),
		ClientID:       strings.TrimSpace(os.Getenv("MSI_CLIENT_ID")),
		ObjectID:       strings.TrimSpace(os.Getenv("MSI_OBJECT_ID")),
		ResourceID:     strings.TrimSpace(os.Getenv("MSI_RESOURCE_ID")),
		IdentityHeader: strings.TrimSpace(os.Getenv("MSI_IDENTITY_HEADER")),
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
	cfg    AgentConfig
	client *http.Client
	now    func() time.Time
	mu     sync.Mutex
	cache  map[string]cachedToken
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
	client := cfg.HTTPClient
	if client == nil {
		client = newTokenHTTPClient(cfg.CAFile)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Agent{cfg: cfg, client: client, now: now, cache: map[string]cachedToken{}}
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
	if r.Method != http.MethodGet {
		writeAgentError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET requis")
		return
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
	resource := strings.TrimSpace(r.URL.Query().Get("resource"))
	if resource == "" {
		if scope := strings.TrimSpace(r.URL.Query().Get("scope")); scope != "" {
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
	if clientID := strings.TrimSpace(r.URL.Query().Get("client_id")); clientID != "" {
		selectors++
		if cfg.ClientID != "" && clientID != cfg.ClientID {
			writeAgentError(w, http.StatusBadRequest, "invalid_request", "Identity not found")
			return
		}
	}
	if objectID := strings.TrimSpace(r.URL.Query().Get("object_id")); objectID != "" {
		selectors++
		if cfg.ObjectID != "" && objectID != cfg.ObjectID {
			writeAgentError(w, http.StatusBadRequest, "invalid_request", "Identity not found")
			return
		}
	}
	if resID := strings.TrimSpace(r.URL.Query().Get("msi_res_id")); resID != "" {
		selectors++
		if cfg.ResourceID != "" && resID != cfg.ResourceID {
			writeAgentError(w, http.StatusBadRequest, "invalid_request", "Identity not found")
			return
		}
	}
	if selectors > 1 {
		writeAgentError(w, http.StatusBadRequest, "invalid_request", "client_id, object_id and msi_res_id are mutually exclusive")
		return
	}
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
		"client_id":      firstNonEmpty(tok.ClientID, cfg.ClientID),
		"expires_in":     strconv.FormatInt(expiresIn, 10),
		"expires_on":     strconv.FormatInt(expiresOn, 10),
		"ext_expires_in": strconv.FormatInt(firstPositive(tok.ExtExpiresIn, expiresIn), 10),
		"not_before":     strconv.FormatInt(notBefore, 10),
		"resource":       resourceOut,
		"token_type":     tokenType,
	})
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

func (a *Agent) effectiveConfig() (AgentConfig, error) {
	cfg := a.cfg
	if strings.TrimSpace(cfg.ConfigFile) != "" {
		if raw, err := os.ReadFile(cfg.ConfigFile); err == nil {
			var fileCfg struct {
				TokenURL   string `json:"tokenUrl"`
				ClientID   string `json:"clientId"`
				ObjectID   string `json:"objectId"`
				ResourceID string `json:"resourceId"`
			}
			if jerr := json.Unmarshal(raw, &fileCfg); jerr != nil {
				return cfg, jerr
			}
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
		} else if !os.IsNotExist(err) {
			return cfg, err
		}
	}
	if strings.TrimSpace(cfg.TokenURL) == "" || strings.TrimSpace(cfg.ClientID) == "" {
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
	cacheKey := cfg.ClientID + "|" + resource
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
	resp, err := a.client.Do(req)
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
