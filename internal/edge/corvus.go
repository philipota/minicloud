package edge

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const (
	SecretRefCorvusSetupToken    = "secret://edge/corvus/setup-token"
	SecretRefCorvusAdminPassword = "secret://edge/corvus/admin-password"
	SecretRefCorvusAPIToken      = "secret://edge/corvus/api-token"
	corvusManagedMarker          = "managed-by:minicloud"
	corvusExceptionOriginKind    = "minicloud"
)

// SecretStore is the encrypted KeyVault-like persistence needed by the edge.
// *secrets.Service satisfies it.
type SecretStore interface {
	Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
	Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error)
	Rotate(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error)
	Delete(ctx context.Context, tenantUID, ref string) error
}

type CorvusConfig struct {
	BaseURL     string
	AdminEmail  string
	SecretStore SecretStore
	HTTPClient  *http.Client
}

type CorvusAPIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *CorvusAPIError) Error() string {
	return fmt.Sprintf("corvus api %d %s: %s", e.StatusCode, e.Code, e.Message)
}

type CorvusAdapter struct {
	baseURL    string
	adminEmail string
	secrets    SecretStore
	client     *http.Client

	sessionMu     sync.Mutex
	sessionCookie string
}

func NewCorvusAdapter(cfg CorvusConfig) (*CorvusAdapter, error) {
	if cfg.SecretStore == nil {
		return nil, errors.New("corvus: secret store requis")
	}
	raw := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("corvus: URL admin invalide: %q", cfg.BaseURL)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("corvus: console admin doit rester sur loopback, reçu %q", host)
	}
	email := strings.TrimSpace(cfg.AdminEmail)
	if email == "" {
		email = "edge@minicloud.local"
	}
	if !strings.Contains(email, "@") || len(email) > 254 || strings.ContainsAny(email, "\r\n\x00") {
		return nil, errors.New("corvus: email admin invalide")
	}
	client := cfg.HTTPClient
	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true} //nolint:gosec // loopback-only self-signed Corvus console
		client = &http.Client{Transport: transport, Timeout: 30 * time.Second}
	}
	return &CorvusAdapter{baseURL: raw, adminEmail: email, secrets: cfg.SecretStore, client: client}, nil
}

func (a *CorvusAdapter) Provider() string { return AdapterCorvus }

type corvusAuth struct {
	Bearer string
	Cookie string
	CSRF   bool
}

func sanitizeCorvusMessage(msg string) string {
	msg = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' || r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, msg)
	msg = strings.TrimSpace(msg)
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

func (a *CorvusAdapter) doRaw(ctx context.Context, method, path string, body any, auth corvusAuth) (int, http.Header, []byte, error) {
	return a.doRawLimit(ctx, method, path, body, auth, 4<<20)
}

func (a *CorvusAdapter) doRawLimit(ctx context.Context, method, path string, body any, auth corvusAuth, limit int64) (int, http.Header, []byte, error) {
	var raw []byte
	contentType := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, nil, nil, errors.New("corvus: encodage requête invalide")
		}
		raw = encoded
		contentType = "application/json"
	}
	return a.doRawBytesLimit(ctx, method, path, raw, contentType, auth, limit)
}

func (a *CorvusAdapter) doRawBytesLimit(ctx context.Context, method, path string, body []byte, contentType string, auth corvusAuth, limit int64) (int, http.Header, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, reader)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if auth.Bearer != "" {
		req.Header.Set("Authorization", "Bearer "+auth.Bearer)
	}
	if auth.Cookie != "" {
		req.Header.Set("Cookie", auth.Cookie)
	}
	if auth.CSRF && method != http.MethodGet && method != http.MethodHead {
		// Corvus requires X-Corvus-Request on every non-bearer state-changing
		// API call, including public setup and login requests.
		req.Header.Set("X-Corvus-Request", "1")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("corvus: requête %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if limit <= 0 {
		limit = 4 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return resp.StatusCode, resp.Header, nil, fmt.Errorf("corvus: lecture réponse: %w", err)
	}
	if int64(len(raw)) > limit {
		return resp.StatusCode, resp.Header, nil, fmt.Errorf("corvus: réponse trop volumineuse (limite %d octets dépassée)", limit)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &apiErr)
		if apiErr.Error == "" {
			apiErr.Error = "http_error"
		}
		if apiErr.Message == "" {
			apiErr.Message = http.StatusText(resp.StatusCode)
		}
		return resp.StatusCode, resp.Header, raw, &CorvusAPIError{StatusCode: resp.StatusCode, Code: sanitizeCorvusMessage(apiErr.Error), Message: sanitizeCorvusMessage(apiErr.Message)}
	}
	return resp.StatusCode, resp.Header, raw, nil
}

func (a *CorvusAdapter) doJSON(ctx context.Context, method, path string, body any, auth corvusAuth, out any) (http.Header, error) {
	_, header, raw, err := a.doRaw(ctx, method, path, body, auth)
	if err != nil {
		return header, err
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return header, fmt.Errorf("corvus: réponse JSON invalide pour %s: %w", path, err)
		}
	}
	return header, nil
}

func sessionCookieFrom(header http.Header) string {
	for _, c := range (&http.Response{Header: header}).Cookies() {
		if c.Name == "corvus_session" && strings.TrimSpace(c.Value) != "" {
			return c.Name + "=" + c.Value
		}
	}
	return ""
}

func randomEdgeSecret(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func ensureEdgeSecret(ctx context.Context, secrets SecretStore, ref string, nBytes int) (string, error) {
	if secrets == nil {
		return "", errors.New("edge: secret store requis")
	}
	raw, err := secrets.Reveal(ctx, "", ref)
	if err == nil && len(raw) > 0 {
		return string(raw), nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	value, err := randomEdgeSecret(nBytes)
	if err != nil {
		return "", err
	}
	if _, err := secrets.Put(ctx, "", "edge/corvus", ref, []byte(value)); err != nil {
		if errors.Is(err, store.ErrConflict) {
			raw, rerr := secrets.Reveal(ctx, "", ref)
			if rerr != nil {
				return "", rerr
			}
			return string(raw), nil
		}
		return "", err
	}
	return value, nil
}

func (a *CorvusAdapter) ensureSecret(ctx context.Context, ref string, nBytes int) (string, error) {
	return ensureEdgeSecret(ctx, a.secrets, ref, nBytes)
}

func readEdgeSecret(ctx context.Context, secrets SecretStore, ref string) (string, bool, error) {
	if secrets == nil {
		return "", false, errors.New("edge: secret store requis")
	}
	raw, err := secrets.Reveal(ctx, "", ref)
	if errors.Is(err, store.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if len(raw) == 0 {
		return "", false, nil
	}
	return string(raw), true, nil
}

func (a *CorvusAdapter) secretOrNotFound(ctx context.Context, ref string) (string, bool, error) {
	return readEdgeSecret(ctx, a.secrets, ref)
}

func (a *CorvusAdapter) storeAPIToken(ctx context.Context, token string) error {
	if !strings.HasPrefix(token, "cvs_") || len(token) < 12 {
		return errors.New("corvus: token API invalide reçu")
	}
	if _, err := a.secrets.Put(ctx, "", "edge/corvus", SecretRefCorvusAPIToken, []byte(token)); err != nil {
		if errors.Is(err, store.ErrConflict) {
			if _, rerr := a.secrets.Rotate(ctx, "", SecretRefCorvusAPIToken, []byte(token)); rerr != nil {
				return fmt.Errorf("corvus: stockage token API: %w", rerr)
			}
			return nil
		}
		return fmt.Errorf("corvus: stockage token API: %w", err)
	}
	return nil
}

func (a *CorvusAdapter) setSessionCookie(cookie string) {
	a.sessionMu.Lock()
	a.sessionCookie = cookie
	a.sessionMu.Unlock()
}

func (a *CorvusAdapter) cachedSessionCookie() string {
	a.sessionMu.Lock()
	defer a.sessionMu.Unlock()
	return a.sessionCookie
}

// sessionRequestJSON performs a session-authenticated call, including for
// GET /api/settings/network which the security spec classifies as admin
// session-only even though some Corvus versions accept viewer tokens on GET.
func (a *CorvusAdapter) sessionRequestRawBytes(ctx context.Context, method, path string, body []byte, contentType string, limit int64) ([]byte, error) {
	cookie := a.cachedSessionCookie()
	if cookie == "" {
		var err error
		cookie, err = a.loginSession(ctx)
		if err != nil {
			return nil, err
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		_, _, raw, err := a.doRawBytesLimit(ctx, method, path, body, contentType, corvusAuth{Cookie: cookie, CSRF: method != http.MethodGet && method != http.MethodHead}, limit)
		if err == nil {
			return raw, nil
		}
		var apiErr *CorvusAPIError
		if attempt == 0 && errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.Code == "session_required" || apiErr.Code == "unauthorized") {
			a.setSessionCookie("")
			cookie, err = a.loginSession(ctx)
			if err != nil {
				return nil, err
			}
			continue
		}
		return nil, err
	}
	return nil, errors.New("corvus: session admin refusée")
}

func (a *CorvusAdapter) sessionRequestRaw(ctx context.Context, method, path string, body any, limit int64) ([]byte, error) {
	var raw []byte
	contentType := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, errors.New("corvus: encodage requête invalide")
		}
		raw = encoded
		contentType = "application/json"
	}
	return a.sessionRequestRawBytes(ctx, method, path, raw, contentType, limit)
}

func (a *CorvusAdapter) sessionRequestJSON(ctx context.Context, method, path string, body any, out any) error {
	raw, err := a.sessionRequestRaw(ctx, method, path, body, 4<<20)
	if err != nil {
		return err
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("corvus: réponse JSON invalide pour %s: %w", path, err)
		}
	}
	return nil
}

// Backup downloads the Corvus archive through the admin session endpoint.
func (a *CorvusAdapter) Backup(ctx context.Context) ([]byte, error) {
	raw, err := a.sessionRequestRaw(ctx, http.MethodGet, "/api/backup", nil, 256<<20)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, errors.New("corvus: sauvegarde vide")
	}
	return raw, nil
}

// Restore uploads a Corvus archive through the admin session endpoints and
// confirms it for application on the next gateway restart.
func (a *CorvusAdapter) Restore(ctx context.Context, archive []byte) error {
	if len(archive) == 0 {
		return errors.New("corvus: archive de restauration vide")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "corvus-backup.tar.gz")
	if err != nil {
		return err
	}
	if _, err := part.Write(archive); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	if _, err := a.sessionRequestRawBytes(ctx, http.MethodPost, "/api/backup/restore", body.Bytes(), writer.FormDataContentType(), 4<<20); err != nil {
		return err
	}
	if _, err := a.sessionRequestRawBytes(ctx, http.MethodPost, "/api/backup/restore/confirm", nil, "", 4<<20); err != nil {
		return err
	}
	return nil
}

func (a *CorvusAdapter) loginSession(ctx context.Context) (string, error) {
	password, err := a.ensureSecret(ctx, SecretRefCorvusAdminPassword, 32)
	if err != nil {
		return "", err
	}
	var user map[string]any
	header, err := a.doJSON(ctx, http.MethodPost, "/api/auth/login", map[string]any{
		"email": a.adminEmail, "password": password,
	}, corvusAuth{CSRF: true}, &user)
	if err != nil {
		return "", err
	}
	cookie := sessionCookieFrom(header)
	if cookie == "" {
		return "", errors.New("corvus: session admin absente après login")
	}
	a.setSessionCookie(cookie)
	return cookie, nil
}

func (a *CorvusAdapter) createAPIToken(ctx context.Context, cookie string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	_, err := a.doJSON(ctx, http.MethodPost, "/api/tokens", map[string]any{
		"name": "minicloud-edge", "role": "admin", "expires_days": 0,
	}, corvusAuth{Cookie: cookie, CSRF: true}, &out)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(out.Token, "cvs_") {
		return "", errors.New("corvus: réponse token API invalide")
	}
	return out.Token, nil
}

func (a *CorvusAdapter) verifyAPIToken(ctx context.Context, token string) (bool, error) {
	if strings.TrimSpace(token) == "" {
		return false, nil
	}
	_, err := a.doJSON(ctx, http.MethodGet, "/api/auth/me", nil, corvusAuth{Bearer: token}, nil)
	if err == nil {
		return true, nil
	}
	var apiErr *CorvusAPIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
		return false, nil
	}
	return false, err
}

func (a *CorvusAdapter) Bootstrap(ctx context.Context) (EdgeBootstrapResult, error) {
	result := EdgeBootstrapResult{Provider: AdapterCorvus}
	setupToken, err := a.ensureSecret(ctx, SecretRefCorvusSetupToken, 32)
	if err != nil {
		return result, err
	}
	adminPassword, err := a.ensureSecret(ctx, SecretRefCorvusAdminPassword, 32)
	if err != nil {
		return result, err
	}
	var status struct {
		SetupRequired bool   `json:"setup_required"`
		Version       string `json:"version"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/status", nil, corvusAuth{}, &status); err != nil {
		return result, err
	}
	existingToken, hasToken, err := a.secretOrNotFound(ctx, SecretRefCorvusAPIToken)
	if err != nil {
		return result, err
	}
	if !status.SetupRequired && hasToken {
		verified, verifyErr := a.verifyAPIToken(ctx, existingToken)
		if verifyErr != nil {
			return result, verifyErr
		}
		if verified {
			result.TokenVerified = true
			return result, nil
		}
	}

	var cookie string
	if status.SetupRequired {
		header, setupErr := a.doJSON(ctx, http.MethodPost, "/api/setup", map[string]any{
			"token": setupToken, "email": a.adminEmail, "name": "MiniCloud Edge", "password": adminPassword,
		}, corvusAuth{CSRF: true}, nil)
		if setupErr != nil {
			var apiErr *CorvusAPIError
			if !errors.As(setupErr, &apiErr) || apiErr.Code != "already_setup" {
				return result, setupErr
			}
			cookie, err = a.loginSession(ctx)
			if err != nil {
				return result, err
			}
		} else {
			cookie = sessionCookieFrom(header)
			if cookie == "" {
				cookie, err = a.loginSession(ctx)
				if err != nil {
					return result, err
				}
			}
			result.Created = true
		}
	} else {
		cookie, err = a.loginSession(ctx)
		if err != nil {
			return result, err
		}
	}
	if cookie != "" {
		a.setSessionCookie(cookie)
	}
	token, err := a.createAPIToken(ctx, cookie)
	if err != nil {
		return result, err
	}
	if err := a.storeAPIToken(ctx, token); err != nil {
		return result, err
	}
	result.APITokenStored = true
	verified, verifyErr := a.verifyAPIToken(ctx, token)
	if verifyErr != nil {
		return result, verifyErr
	}
	if !verified {
		return result, errors.New("corvus: token API créé non vérifié")
	}
	result.TokenVerified = true
	return result, nil
}

func (a *CorvusAdapter) bearer(ctx context.Context) (string, error) {
	token, ok, err := a.secretOrNotFound(ctx, SecretRefCorvusAPIToken)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotBootstrapped
	}
	return token, nil
}

type corvusVersion struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

func (a *CorvusAdapter) latestDeployment(ctx context.Context, token string) (int64, error) {
	const pageSize = 200
	for offset, pages := 0, 0; pages < 20; offset, pages = offset+pageSize, pages+1 {
		var out struct {
			Versions []corvusVersion `json:"versions"`
			Total    int             `json:"total"`
		}
		path := fmt.Sprintf("/api/deployments?limit=%d&offset=%d", pageSize, offset)
		if _, err := a.doJSON(ctx, http.MethodGet, path, nil, corvusAuth{Bearer: token}, &out); err != nil {
			return 0, err
		}
		for _, version := range out.Versions {
			if strings.EqualFold(strings.TrimSpace(version.Status), "active") {
				return version.ID, nil
			}
		}
		if len(out.Versions) < pageSize || (out.Total > 0 && offset+len(out.Versions) >= out.Total) {
			break
		}
	}
	return 0, nil
}

func (a *CorvusAdapter) rollbackTo(ctx context.Context, token string, versionID int64) error {
	var out struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}
	_, err := a.doJSON(ctx, http.MethodPost, "/api/deployments/"+strconv.FormatInt(versionID, 10)+"/rollback", nil, corvusAuth{Bearer: token}, &out)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(out.Status), "active") {
		return fmt.Errorf("corvus: rollback %d non actif (statut %q)", versionID, out.Status)
	}
	return nil
}

func (a *CorvusAdapter) Rollback(ctx context.Context, versionID int64) error {
	token, err := a.bearer(ctx)
	if err != nil {
		return err
	}
	if versionID <= 0 {
		return errors.New("corvus: version de rollback invalide")
	}
	return a.rollbackTo(ctx, token, versionID)
}

func (a *CorvusAdapter) rollbackBestEffort(ctx context.Context, token string, versionID int64) error {
	if versionID <= 0 {
		return nil
	}
	return a.rollbackTo(ctx, token, versionID)
}

func jsonNormalized(v any) string {
	raw, _ := json.Marshal(v)
	var parsed any
	_ = json.Unmarshal(raw, &parsed)
	norm, _ := json.Marshal(parsed)
	return string(norm)
}

func valuesEqual(a, b any) bool { return jsonNormalized(a) == jsonNormalized(b) }

func mapInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	default:
		return 0
	}
}

func mapStrings(v any) []string {
	switch list := v.(type) {
	case []string:
		return append([]string(nil), list...)
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func (a *CorvusAdapter) Sync(ctx context.Context, desired EdgeDesired) (EdgeSyncResult, error) {
	if desired.TLSProvider == TLSTerminationMinicloud {
		// Corvus is an L4 TLS passthrough in this mode: MiniCloud owns public
		// certificates and L7 policy. Remove obsolete managed L7 objects while
		// keeping the fixed passthrough streams below.
		desired.Routes = nil
		desired.Exceptions = nil
	}
	result := EdgeSyncResult{Provider: AdapterCorvus, Revision: desired.Revision, Routes: len(desired.Routes), Streams: len(desired.Streams), Exceptions: len(desired.Exceptions)}
	token, err := a.bearer(ctx)
	if err != nil {
		return result, err
	}
	bearerAuth := corvusAuth{Bearer: token}
	baseline, err := a.latestDeployment(ctx, token)
	if err != nil {
		return result, err
	}
	result.DeploymentID = baseline
	failWithRollback := func(step string, err error) (EdgeSyncResult, error) {
		if baseline > 0 {
			result.RollbackUsed = true
			result.RollbackTarget = baseline
			if rbErr := a.rollbackBestEffort(ctx, token, baseline); rbErr != nil {
				return result, fmt.Errorf("%s: %w (rollback échoué: %v)", step, err, rbErr)
			}
		}
		return result, fmt.Errorf("%s: %w", step, err)
	}

	var rateLimits []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/rate-limits", nil, bearerAuth, &rateLimits); err != nil {
		return result, err
	}
	var hosts []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/proxy-hosts", nil, bearerAuth, &hosts); err != nil {
		return result, err
	}
	var exceptions []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/security-exceptions", nil, bearerAuth, &exceptions); err != nil {
		return result, err
	}
	var network map[string]any
	if err := a.sessionRequestJSON(ctx, http.MethodGet, "/api/settings/network", nil, &network); err != nil {
		return result, err
	}
	var autoban map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/settings/autoban", nil, bearerAuth, &autoban); err != nil {
		return result, err
	}

	changed := false
	// 1) Rate limits (one isolated bucket per host/tenant).
	rateByName := map[string]map[string]any{}
	for _, rl := range rateLimits {
		if name, ok := rl["name"].(string); ok {
			rateByName[name] = rl
		}
	}
	rateIDs := map[string]int64{}
	desiredRates := map[string]bool{}
	for _, route := range desired.Routes {
		rl := route.RateLimit
		if rl.Name == "" || rl.RequestsPerMinute <= 0 {
			continue
		}
		desiredRates[rl.Name] = true
		burst := rl.Burst
		if burst < 0 {
			burst = 0
		}
		payload := map[string]any{
			"name": rl.Name, "requests_per_minute": rl.RequestsPerMinute, "burst": burst,
			"status_code": 429, "enabled": true, "dry_run": false,
		}
		if rl.MaxConnections > 0 {
			payload["max_connections"] = rl.MaxConnections
		}
		if existing, ok := rateByName[rl.Name]; ok {
			id := mapInt64(existing["id"])
			if id == 0 {
				return failWithRollback("rate limit existant sans identifiant: "+rl.Name, errors.New("identifiant rate limit introuvable"))
			}
			rateIDs[rl.Name] = id
			if rateLimitMatches(existing, payload) {
				continue
			}
			var out struct {
				RateLimit map[string]any `json:"rate_limit"`
			}
			if _, err := a.doJSON(ctx, http.MethodPut, "/api/rate-limits/"+strconv.FormatInt(id, 10), payload, bearerAuth, &out); err != nil {
				return failWithRollback("mise à jour rate limit "+rl.Name, err)
			}
			changed = true
		} else {
			var out struct {
				RateLimit map[string]any `json:"rate_limit"`
			}
			if _, err := a.doJSON(ctx, http.MethodPost, "/api/rate-limits", payload, bearerAuth, &out); err != nil {
				return failWithRollback("création rate limit "+rl.Name, err)
			}
			id := mapInt64(out.RateLimit["id"])
			if id == 0 {
				var listed []map[string]any
				if _, lerr := a.doJSON(ctx, http.MethodGet, "/api/rate-limits", nil, bearerAuth, &listed); lerr != nil {
					return failWithRollback("résolution rate limit "+rl.Name, lerr)
				}
				for _, item := range listed {
					if name, _ := item["name"].(string); name == rl.Name {
						id = mapInt64(item["id"])
						break
					}
				}
			}
			if id == 0 {
				return failWithRollback("création rate limit "+rl.Name, errors.New("identifiant rate limit introuvable"))
			}
			rateIDs[rl.Name] = id
			changed = true
		}
	}

	// 2) Proxy hosts always point to the internal ingress and carry hardened defaults.
	hostByDomain := map[string]map[string]any{}
	for _, h := range hosts {
		for _, domain := range mapStrings(h["domains"]) {
			hostByDomain[strings.ToLower(domain)] = h
		}
	}
	hostIDs := map[string]int64{}
	desiredHosts := map[string]bool{}
	for _, route := range desired.Routes {
		desiredHosts[strings.ToLower(route.Host)] = true
		scheme := strings.ToLower(strings.TrimSpace(route.UpstreamScheme))
		if scheme == "" {
			scheme = strings.ToLower(strings.TrimSpace(desired.InternalUpstream.Scheme))
		}
		if scheme == "" {
			scheme = "https"
		}
		payload := map[string]any{
			"domains":            []string{route.Host},
			"forward_scheme":     scheme,
			"forward_host":       route.UpstreamHost,
			"forward_port":       route.UpstreamPort,
			"websocket":          route.Policy.WebSocket,
			"block_exploits":     true,
			"advanced_config":    `more_set_input_headers "X-Request-ID: $request_id";`,
			"ssl_forced":         route.Policy.TLSForced,
			"http2":              true,
			"gzip":               true,
			"body_inspection":    route.Policy.BodyInspection,
			"body_max_kb":        1024,
			"body_oversize":      "block",
			"body_oversize_pass": append([]string{}, route.Policy.BodyOversizePass...),
			"under_attack":       route.Policy.UnderAttack,
			"security_headers":   route.Policy.SecurityHeaders,
			"max_upload_mb":      route.Policy.MaxUploadMB,
			"upstream_timeout_s": route.Policy.UpstreamTimeoutSeconds,
			"exploit_exempt":     exploitExemptPayload(route.Policy.ExploitExempt),
			"enabled":            true,
			"notes":              fmt.Sprintf("%s tenant=%s resource=%s profile=%s revision=%s", corvusManagedMarker, route.TenantUID, route.ResourceUID, route.Profile, desired.Revision),
		}
		if scheme == "https" {
			backendTLS := map[string]any{"verify": true}
			if name := strings.TrimSpace(desired.InternalIngressHost); name != "" {
				backendTLS["name"] = name
			}
			if ca := strings.TrimSpace(desired.InternalCAPEM); ca != "" {
				backendTLS["ca"] = ca
			}
			payload["backend_tls"] = backendTLS
		}
		if route.RateLimit.Name != "" {
			id := rateIDs[route.RateLimit.Name]
			if id <= 0 {
				return failWithRollback("rate limit manquant pour "+route.Host, fmt.Errorf("politique %q non résolue", route.RateLimit.Name))
			}
			payload["rate_limit_id"] = id
		}
		existing := hostByDomain[strings.ToLower(route.Host)]
		if existing != nil {
			id := mapInt64(existing["id"])
			hostIDs[strings.ToLower(route.Host)] = id
			if certID := mapInt64(existing["certificate_id"]); certID > 0 {
				payload["certificate_id"] = certID
			} else if route.ACMEEmail != "" {
				payload["certificate_request"] = map[string]any{"email": route.ACMEEmail, "challenge": "http-01"}
			}
			if hostMatches(existing, payload) {
				continue
			}
			var out struct {
				ProxyHost map[string]any `json:"proxy_host"`
			}
			if _, err := a.doJSON(ctx, http.MethodPut, "/api/proxy-hosts/"+strconv.FormatInt(id, 10), payload, bearerAuth, &out); err != nil {
				return failWithRollback("mise à jour hôte "+route.Host, err)
			}
			changed = true
		} else {
			if route.ACMEEmail != "" {
				payload["certificate_request"] = map[string]any{"email": route.ACMEEmail, "challenge": "http-01"}
			}
			var out struct {
				ProxyHost map[string]any `json:"proxy_host"`
			}
			if _, err := a.doJSON(ctx, http.MethodPost, "/api/proxy-hosts", payload, bearerAuth, &out); err != nil {
				return failWithRollback("création hôte "+route.Host, err)
			}
			id := mapInt64(out.ProxyHost["id"])
			hostIDs[strings.ToLower(route.Host)] = id
			changed = true
		}
	}

	// 2b) Public TCP streams (MQTT TLS termination) use a certificate managed by
	// the corresponding HTTP proxy host. Skip creation until that certificate
	// has been issued; the recurring edge-sync job retries automatically.
	var existingStreams []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/streams", nil, bearerAuth, &existingStreams); err != nil {
		return failWithRollback("lecture des streams Corvus", err)
	}
	var certificates []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/certificates", nil, bearerAuth, &certificates); err != nil {
		return failWithRollback("lecture des certificats Corvus", err)
	}
	validCertByDomain := map[string]int64{}
	for _, cert := range certificates {
		if status, _ := cert["status"].(string); !strings.EqualFold(strings.TrimSpace(status), "valid") {
			continue
		}
		id := mapInt64(cert["id"])
		if id <= 0 {
			continue
		}
		for _, domain := range mapStrings(cert["domains"]) {
			validCertByDomain[strings.ToLower(strings.TrimSpace(domain))] = id
		}
	}
	streamByPort := map[int]map[string]any{}
	for _, stream := range existingStreams {
		notes, _ := stream["notes"].(string)
		if !strings.Contains(notes, corvusManagedMarker) {
			continue
		}
		if port := int(mapInt64(stream["incoming_port"])); port > 0 {
			streamByPort[port] = stream
		}
	}
	desiredStreamPorts := map[int]bool{}
	for _, stream := range desired.Streams {
		if stream.IncomingPort <= 0 || stream.IncomingPort > 65535 || stream.ForwardPort <= 0 || stream.ForwardPort > 65535 {
			return failWithRollback("stream MQTT TLS invalide", fmt.Errorf("ports invalides pour %s: %d -> %d", stream.Host, stream.IncomingPort, stream.ForwardPort))
		}
		if desiredStreamPorts[stream.IncomingPort] {
			return failWithRollback("stream MQTT TLS dupliqué", fmt.Errorf("port %d demandé plusieurs fois", stream.IncomingPort))
		}
		desiredStreamPorts[stream.IncomingPort] = true
		certID := validCertByDomain[strings.ToLower(strings.TrimSpace(stream.Host))]
		if stream.TLS && certID == 0 {
			// Keep an existing managed stream in place while certificate issuance
			// is pending; a new stream waits for the next reconciliation cycle.
			continue
		}
		payload := map[string]any{
			"incoming_port":      stream.IncomingPort,
			"tcp_forwarding":     true,
			"udp_forwarding":     false,
			"forward_host":       stream.ForwardHost,
			"forward_port":       stream.ForwardPort,
			"certificate_id":     certID,
			"enabled":            true,
			"proxy_protocol_in":  false,
			"proxy_protocol_out": false,
			"ignore_bans":        false,
			"notes":              fmt.Sprintf("%s tenant=%s resource=%s host=%s revision=%s", corvusManagedMarker, stream.TenantUID, stream.ResourceUID, stream.Host, desired.Revision),
		}
		if certID == 0 {
			payload["certificate_id"] = nil
		}
		if existing := streamByPort[stream.IncomingPort]; existing != nil {
			id := mapInt64(existing["id"])
			if id <= 0 {
				return failWithRollback("stream existant sans identifiant", fmt.Errorf("port %d", stream.IncomingPort))
			}
			if streamMatches(existing, payload) {
				continue
			}
			if _, err := a.doJSON(ctx, http.MethodPut, "/api/streams/"+strconv.FormatInt(id, 10), payload, bearerAuth, nil); err != nil {
				return failWithRollback("mise à jour stream MQTT TLS "+stream.Host, err)
			}
			changed = true
			continue
		}
		if _, err := a.doJSON(ctx, http.MethodPost, "/api/streams", payload, bearerAuth, nil); err != nil {
			return failWithRollback("création stream MQTT TLS "+stream.Host, err)
		}
		changed = true
	}
	for _, stream := range existingStreams {
		notes, _ := stream["notes"].(string)
		if !strings.Contains(notes, corvusManagedMarker) {
			continue
		}
		if desiredStreamPorts[int(mapInt64(stream["incoming_port"]))] {
			continue
		}
		if _, err := a.doJSON(ctx, http.MethodDelete, "/api/streams/"+strconv.FormatInt(mapInt64(stream["id"]), 10), nil, bearerAuth, nil); err != nil {
			return failWithRollback("suppression stream obsolète", err)
		}
		changed = true
	}

	// 3) Security exceptions for explicit API/CLI/OIDC/Git/webhook bypasses.
	type exceptionKey struct {
		name   string
		hostID int64
		path   string
	}
	existingException := map[exceptionKey]map[string]any{}
	for _, ex := range exceptions {
		key, ok := corvusExceptionKey(ex)
		if ok {
			existingException[key] = ex
		}
	}
	desiredExceptionKeys := map[exceptionKey]bool{}
	createdExceptions := 0
	for _, ex := range desired.Exceptions {
		if err := validateBypassPath(ex.Path); err != nil {
			return failWithRollback("exception edge invalide", err)
		}
		hostID := hostIDs[strings.ToLower(ex.Host)]
		if hostID == 0 {
			continue
		}
		payload := map[string]any{
			"name":     ex.Name,
			"reason":   ex.Reason,
			"enabled":  true,
			"scope":    "hosts",
			"host_ids": []int64{hostID},
			"match": map[string]any{"groups": [][]map[string]any{{{
				"field": "http.path_normalized", "operator": "under", "value": []string{ex.Path},
			}}}},
			"skips":  append([]string(nil), ex.Skips...),
			"origin": map[string]any{"kind": corvusExceptionOriginKind},
		}
		if confirms := corvusConfirms(ex.Skips); len(confirms) > 0 {
			payload["confirm"] = confirms
		}
		key := exceptionKey{name: ex.Name, hostID: hostID, path: ex.Path}
		desiredExceptionKeys[key] = true
		if existing, ok := existingException[key]; ok {
			if exceptionMatches(existing, payload) {
				continue
			}
			if _, err := a.doJSON(ctx, http.MethodPut, "/api/security-exceptions/"+strconv.FormatInt(mapInt64(existing["id"]), 10), payload, bearerAuth, nil); err != nil {
				return failWithRollback("mise à jour exception "+ex.Name, err)
			}
			changed = true
			continue
		}
		if _, err := a.doJSON(ctx, http.MethodPost, "/api/security-exceptions", payload, bearerAuth, nil); err != nil {
			return failWithRollback("création exception "+ex.Name, err)
		}
		createdExceptions++
		changed = true
	}
	_ = createdExceptions

	// 4) Network/trusted proxy settings (session-only endpoint, only touched on drift).
	wantProxies := make([]string, 0, len(desired.TrustedProxies))
	wantProxies = append(wantProxies, desired.TrustedProxies...)
	if !valuesEqual(network["trusted_proxies"], wantProxies) || !strings.EqualFold(fmt.Sprint(network["real_ip_header"]), desired.RealIPHeader) {
		payload := map[string]any{"trusted_proxies": wantProxies, "real_ip_header": desired.RealIPHeader}
		if err := a.sessionRequestJSON(ctx, http.MethodPut, "/api/settings/network", payload, nil); err != nil {
			return failWithRollback("mise à jour réglages réseau Corvus", err)
		}
		changed = true
	}

	// 5) Automatic bans remain active but never ban loopback/internal proxy ranges.
	wantExempt := make([]string, 0, len(desired.AutobanExempt))
	wantExempt = append(wantExempt, desired.AutobanExempt...)
	if !valuesEqual(autoban["exempt"], wantExempt) {
		payload := map[string]any{}
		for k, v := range autoban {
			payload[k] = v
		}
		payload["enabled"] = true
		payload["exempt"] = wantExempt
		if _, err := a.doJSON(ctx, http.MethodPut, "/api/settings/autoban", payload, bearerAuth, nil); err != nil {
			return failWithRollback("mise à jour autoban Corvus", err)
		}
		changed = true
	}

	// 6) Remove dependent managed exceptions first, then hosts, then rate limits.
	for _, ex := range exceptions {
		name, _ := ex["name"].(string)
		key, ok := corvusExceptionKey(ex)
		if !ok || !strings.HasPrefix(name, corvusManagedPrefix) || !corvusManagedException(ex) || desiredExceptionKeys[key] {
			continue
		}
		if _, err := a.doJSON(ctx, http.MethodDelete, "/api/security-exceptions/"+strconv.FormatInt(mapInt64(ex["id"]), 10), nil, bearerAuth, nil); err != nil {
			return failWithRollback("suppression exception obsolète", err)
		}
		changed = true
	}
	for _, h := range hosts {
		notes, _ := h["notes"].(string)
		if !strings.Contains(notes, corvusManagedMarker) {
			continue
		}
		domains := mapStrings(h["domains"])
		stale := len(domains) > 0
		for _, d := range domains {
			if desiredHosts[strings.ToLower(d)] {
				stale = false
				break
			}
		}
		if !stale {
			continue
		}
		if _, err := a.doJSON(ctx, http.MethodDelete, "/api/proxy-hosts/"+strconv.FormatInt(mapInt64(h["id"]), 10), nil, bearerAuth, nil); err != nil {
			return failWithRollback("suppression hôte obsolète", err)
		}
		changed = true
	}
	for _, rl := range rateLimits {
		name, _ := rl["name"].(string)
		if !strings.HasPrefix(name, corvusManagedPrefix) || desiredRates[name] {
			continue
		}
		if _, err := a.doJSON(ctx, http.MethodDelete, "/api/rate-limits/"+strconv.FormatInt(mapInt64(rl["id"]), 10), nil, bearerAuth, nil); err != nil {
			return failWithRollback("suppression rate limit obsolète", err)
		}
		changed = true
	}

	result.RateLimits = len(desiredRates)
	if changed {
		var dep map[string]any
		if _, err := a.doJSON(ctx, http.MethodPost, "/api/deployments", map[string]any{"message": "minicloud-edge-sync " + desired.Revision}, bearerAuth, &dep); err != nil {
			return failWithRollback("déploiement configuration Corvus", err)
		}
		result.DeploymentID = mapInt64(dep["id"])
	}
	return result, nil
}

func streamMatches(existing, payload map[string]any) bool {
	for _, key := range []string{"incoming_port", "tcp_forwarding", "udp_forwarding", "forward_host", "forward_port", "certificate_id", "enabled", "notes"} {
		want, ok := payload[key]
		if !ok {
			continue
		}
		if !valuesEqual(existing[key], want) {
			return false
		}
	}
	return true
}

func rateLimitMatches(existing, payload map[string]any) bool {
	for _, key := range []string{"requests_per_minute", "burst", "status_code", "enabled", "dry_run", "max_connections"} {
		if want, ok := payload[key]; ok {
			if !valuesEqual(existing[key], want) {
				return false
			}
		}
	}
	return true
}

func exploitExemptPayload(items []EdgeExploitExemption) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		entry := map[string]any{"category": item.Category}
		if item.Path != "" {
			entry["path"] = item.Path
		} else {
			entry["path"] = ""
		}
		out = append(out, entry)
	}
	return out
}

func hostMatches(existing, payload map[string]any) bool {
	for key, want := range payload {
		switch key {
		case "certificate_request":
			continue
		case "domains":
			if !valuesEqual(existing[key], want) {
				return false
			}
		default:
			if _, present := existing[key]; !present {
				// Corvus may omit zero/default fields; compare desired to zero only for key flags.
				if want == nil || want == false || want == "" || want == 0 {
					continue
				}
				return false
			}
			if !valuesEqual(existing[key], want) {
				return false
			}
		}
	}
	return true
}

func corvusConfirms(skips []string) []string {
	hasCapacity := false
	hasBody := false
	for _, skip := range skips {
		switch {
		case skip == "challenge" || skip == "under_attack" || skip == "waitroom" || skip == "ratelimit":
			hasCapacity = true
		case skip == "body" || strings.HasPrefix(skip, "body:"):
			hasBody = true
		}
	}
	var out []string
	if hasCapacity {
		out = append(out, "capacity_hole")
	}
	if hasBody {
		out = append(out, "body_off")
	}
	sort.Strings(out)
	return out
}

func corvusExceptionKey(ex map[string]any) (struct {
	name   string
	hostID int64
	path   string
}, bool) {
	var key struct {
		name   string
		hostID int64
		path   string
	}
	key.name, _ = ex["name"].(string)
	hostIDs, _ := ex["host_ids"].([]any)
	if len(hostIDs) > 0 {
		key.hostID = mapInt64(hostIDs[0])
	}
	match, _ := ex["match"].(map[string]any)
	groups, _ := match["groups"].([]any)
	if len(groups) > 0 {
		if group, ok := groups[0].([]any); ok && len(group) > 0 {
			if cond, ok := group[0].(map[string]any); ok {
				vals := mapStrings(cond["value"])
				if len(vals) > 0 {
					key.path = vals[0]
				}
			}
		}
	}
	return key, key.name != "" && key.hostID > 0 && key.path != ""
}

func corvusManagedException(ex map[string]any) bool {
	origin, _ := ex["origin"].(map[string]any)
	kind, _ := origin["kind"].(string)
	return kind == corvusExceptionOriginKind
}

func exceptionMatches(existing, payload map[string]any) bool {
	for _, key := range []string{"name", "reason", "enabled", "scope", "host_ids", "match", "skips"} {
		want, ok := payload[key]
		if !ok {
			continue
		}
		if !valuesEqual(existing[key], want) {
			return false
		}
	}
	return true
}

func (a *CorvusAdapter) Health(ctx context.Context) (EdgeHealth, error) {
	health := EdgeHealth{Provider: AdapterCorvus, CheckedAt: time.Now().UTC()}
	var status struct {
		SetupRequired bool   `json:"setup_required"`
		Version       string `json:"version"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/status", nil, corvusAuth{}, &status); err != nil {
		return health, err
	}
	health.SetupRequired = status.SetupRequired
	health.Available = !status.SetupRequired
	health.Version = status.Version
	if status.SetupRequired {
		return health, nil
	}
	token, err := a.bearer(ctx)
	if err != nil {
		return health, err
	}
	auth := corvusAuth{Bearer: token}
	var overview struct {
		Redis bool `json:"redis"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/overview", nil, auth, &overview); err != nil {
		return health, err
	}
	health.RedisUp = &overview.Redis
	var bans []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/bans", nil, auth, &bans); err != nil {
		return health, err
	}
	health.Bans = len(bans)
	var upstream []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/upstream-errors", nil, auth, &upstream); err != nil {
		return health, err
	}
	health.UpstreamErrors = len(upstream)
	var certs []map[string]any
	if _, err := a.doJSON(ctx, http.MethodGet, "/api/certificates", nil, auth, &certs); err != nil {
		return health, err
	}
	health.Certificates = len(certs)
	for _, cert := range certs {
		if statusText, _ := cert["status"].(string); statusText == "error" {
			health.CertificateErrors++
		}
	}
	_, _, raw, err := a.doRaw(ctx, http.MethodGet, "/metrics", nil, auth)
	if err != nil {
		return health, err
	}
	metrics := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := fields[0]
		if idx := strings.IndexByte(key, '{'); idx >= 0 {
			key = key[:idx]
		}
		metrics[key] = fields[1]
	}
	health.Metrics = metrics
	health.ConfigVersion = metrics["corvus_config_version"]
	if rawGateway, ok := metrics["corvus_gateway_up"]; ok {
		up := rawGateway == "1"
		health.GatewayUp = &up
	}
	if rawRedis, ok := metrics["corvus_redis_up"]; ok {
		up := rawRedis == "1"
		health.RedisUp = &up
	}
	health.CheckedAt = time.Now().UTC()
	return health, nil
}
