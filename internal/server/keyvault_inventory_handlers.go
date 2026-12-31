package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

// keyVaultInventoryResource is the non-secret resource link metadata for a
// resource-backed vault. It is only populated when the backing resource is
// visible in the tenant store.
type keyVaultInventoryResource struct {
	UID              string `json:"uid"`
	Name             string `json:"name"`
	Project          string `json:"project"`
	ResourceGroup    string `json:"resourceGroup"`
	ProjectUID       string `json:"projectUid,omitempty"`
	ResourceGroupUID string `json:"resourceGroupUid,omitempty"`
}

// keyVaultInventoryPermissions reports the effective per-vault actions for the
// calling principal (resource/tenant scope and vault_secret are resolved by the
// canonical RBAC path). The UI only hides actions as a convenience; every
// action is re-authorized by the data-plane endpoints.
type keyVaultInventoryPermissions struct {
	Read   bool `json:"read"`
	Write  bool `json:"write"`
	Reveal bool `json:"reveal"`
}

type keyVaultInventoryItem struct {
	UID              string                       `json:"uid"`
	Name             string                       `json:"name"`
	Kind             string                       `json:"kind"`
	Source           string                       `json:"source,omitempty"`
	Namespace        string                       `json:"namespace,omitempty"`
	Version          int                          `json:"version"`
	KeyVersion       int                          `json:"keyVersion"`
	KeyFingerprint   string                       `json:"keyFingerprint,omitempty"`
	CreatedBy        string                       `json:"createdBy,omitempty"`
	UpdatedBy        string                       `json:"updatedBy,omitempty"`
	CreatedAt        int64                        `json:"createdAt,omitempty"`
	UpdatedAt        int64                        `json:"updatedAt,omitempty"`
	SecretCount      int                          `json:"secretCount"`
	KeyCount         int                          `json:"keyCount"`
	CertificateCount int                          `json:"certificateCount"`
	Permissions      keyVaultInventoryPermissions `json:"permissions"`
	Resource         *keyVaultInventoryResource   `json:"resource,omitempty"`
}

func (s *Server) keyVaultInventoryTenant(w http.ResponseWriter, r *http.Request) (domain.Tenant, auth.Principal, bool) {
	p, ok := s.principal(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthenticated", "authentification requise", nil)
		return domain.Tenant{}, auth.Principal{}, false
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return domain.Tenant{}, auth.Principal{}, false
	}
	return ten, p, true
}

func (s *Server) keyVaultInventoryPermissions(p auth.Principal, vaultName string) keyVaultInventoryPermissions {
	return keyVaultInventoryPermissions{
		Read:   s.KeyVaultScopeAllows(p, rbac.ActionVaultRead, vaultName, ""),
		Write:  s.KeyVaultScopeAllows(p, rbac.ActionVaultWrite, vaultName, ""),
		Reveal: s.KeyVaultScopeAllows(p, rbac.ActionVaultReveal, vaultName, ""),
	}
}

func (s *Server) keyVaultInventoryResources(ctx context.Context, tenantUID string) map[string]domain.Resource {
	out := map[string]domain.Resource{}
	if s.deps.Store == nil {
		return out
	}
	rows, err := s.deps.Store.ListResourcesByProviderType(ctx, "security", "keyvault")
	if err != nil {
		return out
	}
	for _, row := range rows {
		if row.TenantUID == tenantUID {
			out[row.UID] = row
		}
	}
	return out
}

func keyVaultInventoryResourceRef(rec keyvault.VaultRecord, resources map[string]domain.Resource) *keyVaultInventoryResource {
	if rec.Kind != keyvault.VaultKindResource {
		return nil
	}
	res, ok := resources[rec.UID]
	if !ok {
		return nil
	}
	return &keyVaultInventoryResource{
		UID: res.UID, Name: res.Name, Project: res.Project, ResourceGroup: res.ResourceGroup,
		ProjectUID: res.ProjectUID, ResourceGroupUID: res.GroupUID,
	}
}

func (s *Server) keyVaultInventoryItem(ctx context.Context, repo *keyvault.DBRepository, rec keyvault.VaultRecord, perms keyVaultInventoryPermissions, resources map[string]domain.Resource) (keyVaultInventoryItem, error) {
	item := keyVaultInventoryItem{
		UID: rec.UID, Name: rec.Name, Kind: rec.Kind, Source: rec.Source, Namespace: rec.Namespace,
		Version: rec.Version, KeyVersion: rec.KeyVersion, KeyFingerprint: rec.KeyFingerprint,
		CreatedBy: rec.CreatedBy, UpdatedBy: rec.UpdatedBy, CreatedAt: rec.CreatedAt, UpdatedAt: rec.UpdatedAt,
		Permissions: perms, Resource: keyVaultInventoryResourceRef(rec, resources),
	}
	secrets, err := repo.ListSecrets(ctx, rec.TenantUID, rec.UID, rec.Name, rec.BaseURL)
	if err != nil {
		return keyVaultInventoryItem{}, err
	}
	keys, err := repo.ListKeys(ctx, rec.TenantUID, rec.UID, rec.Name, rec.BaseURL)
	if err != nil {
		return keyVaultInventoryItem{}, err
	}
	certs, err := repo.ListCertificates(ctx, rec.TenantUID, rec.UID, rec.Name, rec.BaseURL)
	if err != nil {
		return keyVaultInventoryItem{}, err
	}
	item.SecretCount = len(secrets)
	item.KeyCount = len(keys)
	item.CertificateCount = len(certs)
	return item, nil
}

// handleKeyVaultInventoryList returns non-secret metadata for every unified
// KeyVault the principal may read: platform vaults, security/keyvault resource
// vaults and internal vaults. Access is filtered per vault using the canonical
// KeyVault RBAC scope (tenant, project/group/resource or explicit vault_secret
// bindings are not expanded to other vaults). Secret values are never read or
// returned.
func (s *Server) handleKeyVaultInventoryList(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.keyVaultInventoryTenant(w, r)
	if !ok {
		return
	}
	repo, err := s.ensureKeyVaultRepo()
	if err != nil || repo == nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	records, err := repo.ListVaults(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	resources := s.keyVaultInventoryResources(r.Context(), ten.UID)
	items := make([]keyVaultInventoryItem, 0, len(records))
	for _, rec := range records {
		perms := s.keyVaultInventoryPermissions(p, rec.Name)
		if !perms.Read {
			continue
		}
		item, ierr := s.keyVaultInventoryItem(r.Context(), repo, rec, perms, resources)
		if ierr != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
			return
		}
		items = append(items, item)
	}
	if len(items) == 0 && !s.KeyVaultScopeAllows(p, rbac.ActionVaultRead, "", "") {
		writeErr(w, http.StatusForbidden, "forbidden", "permission refusée", nil)
		return
	}
	window, total := pageSlice(items, page)
	resp := map[string]any{"items": window}
	applyPageMeta(resp, page, len(window), total)
	writeJSON(w, http.StatusOK, resp)
}

// handleKeyVaultInventoryGet returns metadata for one unified vault. Only the
// vault/read permission on the vault scope is required; values remain on the
// reveal endpoint.
func (s *Server) handleKeyVaultInventoryGet(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.keyVaultInventoryTenant(w, r)
	if !ok {
		return
	}
	repo, err := s.ensureKeyVaultRepo()
	if err != nil || repo == nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	rec, err := repo.GetVaultByUID(r.Context(), ten.UID, r.PathValue("uid"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "not_found", "coffre introuvable", nil)
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	perms := s.keyVaultInventoryPermissions(p, rec.Name)
	if !perms.Read {
		writeErr(w, http.StatusForbidden, "forbidden", "permission refusée", nil)
		return
	}
	resources := s.keyVaultInventoryResources(r.Context(), ten.UID)
	item, err := s.keyVaultInventoryItem(r.Context(), repo, rec, perms, resources)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleKeyVaultInventoryVersions returns the non-secret metadata history of a
// unified vault (newest first). Platform vault revisions created through the
// /vault/sets facade are exposed here as well.
func (s *Server) handleKeyVaultInventoryVersions(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.keyVaultInventoryTenant(w, r)
	if !ok {
		return
	}
	repo, err := s.ensureKeyVaultRepo()
	if err != nil || repo == nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	rec, err := repo.GetVaultByUID(r.Context(), ten.UID, r.PathValue("uid"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "not_found", "coffre introuvable", nil)
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	if !s.KeyVaultScopeAllows(p, rbac.ActionVaultRead, rec.Name, "") {
		writeErr(w, http.StatusForbidden, "forbidden", "permission refusée", nil)
		return
	}
	items, err := repo.ListVaultHistory(r.Context(), ten.UID, rec.UID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "erreur interne du coffre", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
