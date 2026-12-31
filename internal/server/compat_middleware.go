package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/rbac"
)

// keyVaultServerState owns the Key Vault data-plane services exposed by one
// Server, isolated by tenant and vault name, plus the shared canonical DB
// repository.
type keyVaultServerState struct {
	mu       sync.Mutex
	services map[string]*persistentKeyVaultService
	repo     *keyvault.DBRepository
	initErr  error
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
		if repo, _ := s.ensureKeyVaultRepo(); repo != nil {
			_ = repo.DeleteVault(ctx, r.TenantUID, r.UID)
		}
		// Legacy snapshot file cleanup (pre-canonical-repository artifacts).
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

// ensureKeyVaultRepo lazily builds the canonical repository and runs the
// one-time snapshot/central-ref migration before the first keyvault request is
// served. It is safe for concurrent callers.
func (s *Server) ensureKeyVaultRepo() (*keyvault.DBRepository, error) {
	state := s.keyVaultState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.repo == nil {
		state.repo = keyvault.NewDBRepository(s.deps.Store, s.deps.Secrets)
		if s.deps.Vault != nil {
			s.deps.Vault.ConfigureKeyVaultRepository(state.repo)
		}
		if s.pki != nil {
			state.repo.SetCertificateBackend(newPKICertificateBackend(s.pki))
		}
		if s.deps.Transit != nil {
			state.repo.SetTransit(newTransitKeyBackend(s.deps.Transit))
		}
		if _, err := keyvault.MigrateKeyVaultSnapshots(context.Background(), state.repo, s.cfg.StateDir); err != nil {
			state.initErr = err
		}
		if state.initErr == nil {
			if report, err := keyvault.MigrateSecretRefsToKeyVault(context.Background(), state.repo); err != nil {
				state.initErr = err
			} else {
				log.Printf("keyvault: secret ref migration: %s", report.String())
				if len(report.Conflicts) > 0 {
					log.Printf("keyvault: secret ref migration conflicts (sanitized): %v", report.Conflicts)
				}
			}
		}
		if state.initErr == nil && s.deps.Secrets != nil && state.repo != nil {
			s.deps.Secrets.SetUnifiedStore(state.repo)
		}
	}
	return state.repo, state.initErr
}

// auditKeyVaultMigrationConflicts exposes persisted sanitized migration
// conflicts in logs and audit events (never secret values).
func (s *Server) auditKeyVaultMigrationConflicts(ctx context.Context) {
	repo, err := s.ensureKeyVaultRepo()
	if err != nil || repo == nil {
		return
	}
	conflicts, err := repo.ListMigrationConflicts(ctx, "", "")
	if err != nil || len(conflicts) == 0 {
		return
	}
	log.Printf("keyvault: %d persisted migration conflict(s) (sanitized)", len(conflicts))
	if s.deps.Audit == nil {
		return
	}
	groups := map[string][]string{}
	for _, conflict := range conflicts {
		groups[conflict.TenantUID] = append(groups[conflict.TenantUID], conflict.Scope+":"+conflict.Identifier)
	}
	for tenantUID, identifiers := range groups {
		_ = s.deps.Audit.Record(ctx, domain.AuditEvent{
			TenantUID: tenantUID, ActorUID: "system", Action: "keyvault.migration.conflict",
			TargetKind: "keyvault_migration", Result: "Failed",
			Details: map[string]any{"count": len(identifiers), "conflicts": identifiers},
		})
	}
}

func (s *Server) keyVaultService(tenantUID, vault, baseURL string) *persistentKeyVaultService {
	// Resolve/build a service bound to the current vault name and base URL so
	// a platform vault rename is reflected immediately in IDs and paths. The
	// canonical repository itself holds all persistent state.
	repo, initErr := s.ensureKeyVaultRepo()
	return newPersistentKeyVaultService(repo, initErr, tenantUID, vault, baseURL, s.cfg.PublicURL)
}

// keyVaultSnapshotPath returns the per-(tenant, vault) encrypted snapshot path
// for legacy snapshot cleanup during the canonical-repository transition.
func keyVaultSnapshotPath(stateDir, tenantUID, vault string) string {
	return keyvault.SnapshotPath(stateDir, tenantUID, vault)
}

// persistentKeyVaultService wraps a Key Vault Service backed by the canonical
// DB repository. Secret metadata and encrypted values persist through the
// repository (shared with the management plane) instead of a local snapshot
// file, so provider actions and the data plane observe the same state across
// instances.
type persistentKeyVaultService struct {
	*keyvault.Service
	mu        sync.Mutex
	vault     string
	publicURL string
	vaultURL  string
	vaultUID  string
	initErr   error
}

func newPersistentKeyVaultService(repo *keyvault.DBRepository, initErr error, tenantUID, vault, baseURL, publicURL string) *persistentKeyVaultService {
	vaultURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	svc := &persistentKeyVaultService{vault: vault, publicURL: publicURL, vaultURL: vaultURL}
	if initErr != nil {
		svc.initErr = initErr
		return svc
	}
	if repo == nil {
		svc.initErr = errors.New("keyvault: canonical repository unavailable")
		return svc
	}
	vaultRec, _, err := repo.ResolveVault(context.Background(), tenantUID, vault, baseURL)
	if err != nil {
		svc.initErr = err
		return svc
	}
	svc.vaultUID = vaultRec.UID
	svc.Service = keyvault.NewService(keyvault.Config{
		BaseURL:     baseURL,
		SecretStore: repo,
		KeyBackend:  repo.NewKeyBackend(tenantUID, vaultRec.UID),
		TenantUID:   tenantUID,
		VaultUID:    vaultRec.UID,
		VaultName:   vault,
	})
	return svc
}

// keyVaultBufferedResponse buffers a data-plane response so its base URLs can
// be rewritten before the response is released to the client.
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

// keyVaultScope resolves the RBAC scope for a vault: the vault resource scope
// when the keyvault resource is registered (enabling vault-scoped grants),
// otherwise the tenant scope (so tenant-level roles keep working for
// data-plane-only vaults).
func (s *Server) keyVaultScope(p auth.Principal, vault string) rbac.Scope {
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	repo, _ := s.ensureKeyVaultRepo()
	if repo == nil {
		return scope
	}
	uid, projectUID, groupUID, ok := repo.ResolveVaultResource(context.Background(), p.TenantUID, vault)
	if !ok {
		return scope
	}
	return rbac.Scope{Type: domain.ScopeResource, TenantUID: p.TenantUID, ProjectUID: projectUID, ResourceGroupUID: groupUID, ResourceUID: uid}
}

// KeyVaultScopeAllows accepts both MiniCloud API scopes and Cloud Key Vault
// resource scopes, then always enforces MiniCloud RBAC scoped by vault and,
// when secretName is non-empty, by an explicit vault/secret binding.
func (s *Server) KeyVaultScopeAllows(p auth.Principal, action rbac.Action, vault, secretName string) bool {
	if p.ClientID != "" && p.Kind != "managed_identity" {
		if !keyVaultScopesAllow(p.Scopes, action) {
			return false
		}
		// Scope was validated above; loadAuthz re-checks scopes when ClientID is
		// set, so evaluate RBAC with the client ID cleared.
		p.ClientID = ""
	}
	az := s.loadAuthz(context.Background(), p)
	scope := s.keyVaultScope(p, vault)
	if az.can(action, scope) {
		return true
	}
	if secretName != "" && scope.ResourceUID != "" {
		return az.canKeyVaultSecret(action, p.TenantUID, scope.ResourceUID, secretName)
	}
	return false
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
