package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/secrets"
)

// keyVaultServerState owns the Key Vault data-plane services exposed by one
// Server, isolated by tenant and vault name.
type keyVaultServerState struct {
	mu        sync.Mutex
	services  map[string]*persistentKeyVaultService
	masterKey []byte
	keyLoaded bool
	keyErr    error
}

var keyVaultStates sync.Map // map[*Server]*keyVaultServerState

func (s *Server) keyVaultState() *keyVaultServerState {
	if existing, ok := keyVaultStates.Load(s); ok {
		return existing.(*keyVaultServerState)
	}
	state := &keyVaultServerState{services: map[string]*persistentKeyVaultService{}}
	actual, _ := keyVaultStates.LoadOrStore(s, state)
	return actual.(*keyVaultServerState)
}

func (s *Server) removeKeyVaultService(tenantUID, vault string) {
	state := s.keyVaultState()
	key := strings.TrimSpace(tenantUID) + "|" + strings.TrimSpace(vault)
	state.mu.Lock()
	delete(state.services, key)
	state.mu.Unlock()
}

func (s *Server) cleanupDeletedResource(ctx context.Context, r domain.Resource) {
	if r.Provider == "security" && r.Type == "keyvault" {
		s.removeKeyVaultService(r.TenantUID, r.Name)
		if snapshot := keyVaultSnapshotPath(s.cfg.StateDir, r.TenantUID, r.Name); snapshot != "" {
			_ = os.Remove(snapshot)
		}
	}
	if s.deps.Secrets != nil {
		for _, ref := range r.SecretRefs {
			_ = s.deps.Secrets.Delete(ctx, r.TenantUID, ref)
		}
	}
}

func (s *Server) keyVaultService(tenantUID, vault, baseURL string) *persistentKeyVaultService {
	state := s.keyVaultState()
	key := tenantUID + "|" + vault
	state.mu.Lock()
	defer state.mu.Unlock()
	if svc := state.services[key]; svc != nil {
		return svc
	}
	if !state.keyLoaded {
		state.keyLoaded = true
		state.masterKey, state.keyErr = loadKeyVaultPersistenceKey(s.cfg.StateDir)
	}
	svc := newPersistentKeyVaultService(tenantUID, vault, baseURL, s.cfg.PublicURL, s.cfg.StateDir, state.masterKey, state.keyErr)
	state.services[key] = svc
	return svc
}

// keyVaultSnapshotPath returns the per-(tenant, vault) encrypted snapshot path.
// Hashing the key keeps arbitrary vault names out of filesystem paths.
func keyVaultSnapshotPath(stateDir, tenantUID, vault string) string {
	if strings.TrimSpace(stateDir) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tenantUID + "|" + vault))
	return filepath.Join(stateDir, "keyvault", fmt.Sprintf("%x.snapshot.json", sum[:]))
}

// loadKeyVaultPersistenceKey returns a stable 32-byte key for the state dir.
// Without a state dir an ephemeral key keeps the service memory-only.
func loadKeyVaultPersistenceKey(stateDir string) ([]byte, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		return key, nil
	}
	return secrets.LoadOrCreateKey(filepath.Join(stateDir, "keyvault.key"))
}

// persistentKeyVaultService wraps a Key Vault Service with an encrypted
// snapshot file under the server state dir. Secret mutations are committed to
// the snapshot before the response is sent; startup restores metadata, version
// order, attributes, tags and encrypted secret values.
type persistentKeyVaultService struct {
	*keyvault.Service
	mu           sync.Mutex
	vault        string
	publicURL    string
	vaultURL     string
	snapshotPath string
	masterKey    []byte
	initErr      error
}

func newPersistentKeyVaultService(tenantUID, vault, baseURL, publicURL, stateDir string, masterKey []byte, keyErr error) *persistentKeyVaultService {
	vaultURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	svc := &persistentKeyVaultService{vault: vault, publicURL: publicURL, vaultURL: vaultURL, masterKey: masterKey}
	if keyErr != nil {
		svc.initErr = keyErr
		return svc
	}
	backend, err := keyvault.NewInMemoryEncryptedSecretBackend(masterKey)
	if err != nil {
		svc.initErr = err
		return svc
	}
	svc.snapshotPath = keyVaultSnapshotPath(stateDir, tenantUID, vault)
	service := keyvault.NewService(keyvault.Config{BaseURL: baseURL, SecretBackend: backend})
	if svc.snapshotPath != "" {
		if _, err := os.Stat(svc.snapshotPath); err == nil {
			if err := service.LoadSecretSnapshot(context.Background(), vaultURL, svc.snapshotPath, masterKey); err != nil {
				svc.initErr = err
				return svc
			}
		} else if !os.IsNotExist(err) {
			svc.initErr = err
			return svc
		}
	}
	svc.Service = service
	return svc
}

func keyVaultSecretMutation(r *http.Request) bool {
	switch r.Method {
	case http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return false
	}
	if r.URL == nil {
		return false
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	return len(parts) > 0 && parts[0] == "secrets"
}

// keyVaultBufferedResponse lets a mutation persist its snapshot before any
// success response is released to the client.
type keyVaultBufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *keyVaultBufferedResponse) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *keyVaultBufferedResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *keyVaultBufferedResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *keyVaultBufferedResponse) flush(dst http.ResponseWriter) {
	for key, values := range w.header {
		dst.Header().Del(key)
		for _, value := range values {
			dst.Header().Add(key, value)
		}
	}
	status := w.status
	if status == 0 {
		status = http.StatusOK
	}
	dst.WriteHeader(status)
	_, _ = dst.Write(w.body.Bytes())
}

func (p *persistentKeyVaultService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.initErr != nil || p.Service == nil {
		keyvault.WriteError(w, http.StatusInternalServerError, keyvault.ErrorCodeInternalError, "secret operation failed", "")
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	buffered := &keyVaultBufferedResponse{header: make(http.Header)}
	p.Service.ServeHTTP(buffered, r)
	status := buffered.status
	if status == 0 {
		status = http.StatusOK
	}
	if keyVaultSecretMutation(r) && status >= http.StatusOK && status < http.StatusMultipleChoices && p.snapshotPath != "" {
		if err := p.Service.SaveSecretSnapshot(r.Context(), p.vaultURL, p.snapshotPath, p.masterKey); err != nil {
			keyvault.WriteError(w, http.StatusInternalServerError, keyvault.ErrorCodeInternalError, "secret operation failed", "")
			return
		}
	}
	if status >= http.StatusOK && status < http.StatusMultipleChoices {
		desiredBase := keyVaultResponseBaseURL(p.publicURL, r, p.vault)
		if payload := rewriteKeyVaultResponseBaseURLs(buffered.body.Bytes(), p.vaultURL, desiredBase); !bytes.Equal(payload, buffered.body.Bytes()) {
			buffered.body.Reset()
			_, _ = buffered.body.Write(payload)
		}
	}
	buffered.flush(w)
}

// keyVaultSDKBaseURL returns the original SDK base URL when the request was
// rewritten from a hostname or path-prefix SDK route. The gateway path
// (/api/v1/keyvault/...) is internal and must not leak into response URLs.
func keyVaultSDKBaseURL(r *http.Request) (string, bool) {
	route, ok := cloudSDKRequestRoute(r)
	if !ok || route.kind != "vault" {
		return "", false
	}
	scheme := requestScheme(r)
	if route.hostBased {
		host := strings.TrimSpace(route.host)
		if host == "" {
			host = requestAuthority(r)
		}
		return scheme + "://" + host, true
	}
	base := scheme + "://" + requestAuthority(r)
	if route.basePath != "" {
		base += "/" + strings.Trim(route.basePath, "/")
	}
	return base, true
}

func keyVaultResponseBaseURL(publicURL string, r *http.Request, vault string) string {
	if base, ok := keyVaultSDKBaseURL(r); ok {
		return base
	}
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if base == "" {
		base = requestScheme(r) + "://" + requestAuthority(r)
	}
	return base + "/api/v1/keyvault/" + url.PathEscape(vault)
}

func keyVaultBaseURL(s *Server, r *http.Request, vault string) string {
	return keyVaultResponseBaseURL(s.cfg.PublicURL, r, vault)
}

func keyVaultResponseURLField(name string) bool {
	switch name {
	case "id", "kid", "sid", "recoveryId", "nextLink":
		return true
	default:
		return false
	}
}

func rewriteKeyVaultURLValue(v any, oldBase, newBase string) bool {
	switch value := v.(type) {
	case map[string]any:
		changed := false
		for key, item := range value {
			// Tags are user-controlled strings and must never be rewritten.
			if key == "tags" {
				continue
			}
			if text, ok := item.(string); ok {
				if !keyVaultResponseURLField(key) || !strings.HasPrefix(text, oldBase) {
					continue
				}
				if len(text) != len(oldBase) && text[len(oldBase)] != '/' && text[len(oldBase)] != '?' {
					continue
				}
				value[key] = newBase + text[len(oldBase):]
				changed = true
				continue
			}
			if rewriteKeyVaultURLValue(item, oldBase, newBase) {
				changed = true
			}
		}
		return changed
	case []any:
		changed := false
		for _, item := range value {
			if rewriteKeyVaultURLValue(item, oldBase, newBase) {
				changed = true
			}
		}
		return changed
	default:
		return false
	}
}

// rewriteKeyVaultResponseBaseURLs rewrites only URL-bearing JSON fields so
// secret values, key material and user tags are never modified.
func rewriteKeyVaultResponseBaseURLs(body []byte, oldBase, newBase string) []byte {
	oldBase = strings.TrimRight(strings.TrimSpace(oldBase), "/")
	newBase = strings.TrimRight(strings.TrimSpace(newBase), "/")
	if oldBase == "" || newBase == "" || oldBase == newBase || len(bytes.TrimSpace(body)) == 0 {
		return body
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return body
	}
	if !rewriteKeyVaultURLValue(root, oldBase, newBase) {
		return body
	}
	encoded, err := json.Marshal(root)
	if err != nil {
		return body
	}
	return append(encoded, '\n')
}

type keyVaultRequestInfo struct {
	action      rbac.Action
	auditAction string
	targetKind  string
	resource    string
	name        string
	version     string
}

func keyVaultRequestMeta(method string, parts []string) keyVaultRequestInfo {
	info := keyVaultRequestInfo{action: rbac.ActionVaultRead, auditAction: "keyvault.request", targetKind: "keyvault"}
	if len(parts) == 0 {
		if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
			info.action = rbac.ActionVaultWrite
		}
		return info
	}
	info.resource = parts[0]
	if len(parts) > 1 && parts[1] != "" {
		info.name = parts[1]
	}
	if len(parts) > 2 && parts[2] != "" {
		if info.resource == "keys" && len(parts) == 3 && method == http.MethodPost {
			// /keys/{name}/{operation}: the third segment is an operation, not a version.
		} else {
			info.version = parts[2]
		}
	}
	switch info.resource {
	case "secrets":
		info.targetKind = "keyvault_secret"
		switch method {
		case http.MethodGet:
			versions := len(parts) >= 3 && parts[2] == "versions"
			if len(parts) == 1 || versions {
				info.action = rbac.ActionVaultRead
			} else {
				// Reading a secret bundle reveals its value.
				info.action = rbac.ActionVaultReveal
			}
			switch {
			case len(parts) == 1:
				info.auditAction = "keyvault.secret.list"
			case versions:
				info.auditAction = "keyvault.secret.versions"
			default:
				info.auditAction = "keyvault.secret.get"
			}
		case http.MethodPut:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.secret.set"
		case http.MethodPatch:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.secret.update"
		case http.MethodDelete:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.secret.delete"
		default:
			info.action = rbac.ActionVaultWrite
		}
	case "keys":
		info.targetKind = "keyvault_key"
		switch method {
		case http.MethodGet:
			info.action = rbac.ActionVaultRead
			switch {
			case len(parts) == 1:
				info.auditAction = "keyvault.key.list"
			case len(parts) >= 3 && parts[2] == "versions":
				info.auditAction = "keyvault.key.versions"
			default:
				info.auditAction = "keyvault.key.get"
			}
		case http.MethodPut:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.create"
		case http.MethodPatch:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.update"
		case http.MethodDelete:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.delete"
		case http.MethodPost:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.operation"
			if len(parts) >= 3 && parts[len(parts)-1] != "" {
				info.auditAction = "keyvault.key." + parts[len(parts)-1]
			}
		default:
			info.action = rbac.ActionVaultWrite
		}
	case "certificates":
		info.targetKind = "keyvault_certificate"
		switch method {
		case http.MethodGet:
			info.action = rbac.ActionVaultRead
			switch {
			case len(parts) == 1:
				info.auditAction = "keyvault.certificate.list"
			case len(parts) >= 3 && parts[2] == "versions":
				info.auditAction = "keyvault.certificate.versions"
			case len(parts) >= 4 && parts[3] == "policy":
				info.auditAction = "keyvault.certificate.policy"
			default:
				info.auditAction = "keyvault.certificate.get"
			}
		case http.MethodPut:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.certificate.put"
		case http.MethodPatch:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.certificate.update"
		case http.MethodDelete:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.certificate.delete"
		default:
			info.action = rbac.ActionVaultWrite
		}
	default:
		if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
			info.action = rbac.ActionVaultWrite
		}
	}
	return info
}

func keyVaultScopesAllow(scopes []string, action rbac.Action) bool {
	if auth.ScopeAllowsAction(scopes, string(action)) {
		return true
	}
	for _, raw := range scopes {
		for _, field := range strings.Fields(raw) {
			mapping, err := cloudcompat.ResolveScope(field)
			if err != nil {
				continue
			}
			if mapping.AllowsService(cloudcompat.ServiceVault) && mapping.AllowsPermission(string(action)) {
				return true
			}
		}
	}
	return false
}

// keyVaultAllowed accepts both MiniCloud API scopes and Cloud Key Vault
// resource scopes, then always enforces MiniCloud RBAC on the principal.
func (s *Server) keyVaultAllowed(p auth.Principal, action rbac.Action, scope rbac.Scope) bool {
	if p.ClientID != "" && p.Kind != "managed_identity" {
		if !keyVaultScopesAllow(p.Scopes, action) {
			return false
		}
		// Scope was validated above; s.allowed re-checks scopes when ClientID is
		// set, so evaluate RBAC with the client ID cleared.
		p.ClientID = ""
	}
	return s.allowed(p, action, scope)
}

func keyVaultTargetUID(vault string, info keyVaultRequestInfo) string {
	if info.name != "" {
		return vault + "/" + info.name
	}
	return vault
}

func keyVaultAuditDetails(vault, method string, info keyVaultRequestInfo, status int, apiVersion string) map[string]any {
	details := map[string]any{
		"vault":    vault,
		"method":   method,
		"status":   status,
		"resource": info.resource,
	}
	if info.name != "" {
		details["name"] = info.name
	}
	if info.version != "" {
		details["version"] = info.version
	}
	if apiVersion != "" {
		details["apiVersion"] = apiVersion
	}
	return details
}
