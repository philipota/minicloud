package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/vault"
)

func (s *Server) vaultRequest(w http.ResponseWriter, r *http.Request, action rbac.Action) (domain.Tenant, auth.Principal, bool) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Tenant{}, auth.Principal{}, false
	}
	if s.deps.Vault == nil {
		writeErr(w, 503, "unavailable", "coffre indisponible", nil)
		return domain.Tenant{}, auth.Principal{}, false
	}
	if s.forbid(w, p, action, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return domain.Tenant{}, auth.Principal{}, false
	}
	return ten, p, true
}

func writeVaultError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "not_found", "coffre introuvable", nil)
	case errors.Is(err, store.ErrStaleGeneration):
		writeErr(w, 409, "precondition_failed", "version du coffre obsolète", nil)
	case errors.Is(err, store.ErrConflict):
		writeErr(w, 409, "conflict", "coffre en conflit", nil)
	case errors.Is(err, vault.ErrInvalid):
		writeErr(w, 422, "validation_error", sanitizePublicError(err), nil)
	case errors.Is(err, vault.ErrAuthentication):
		writeErr(w, 409, "vault_authentication_failed", "authentification du coffre échouée", nil)
	default:
		writeErr(w, 500, "internal_error", "erreur interne du coffre", nil)
	}
}

func expectedVaultVersion(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, nil
	}
	raw = strings.Trim(strings.TrimSpace(raw), `"`)
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("version If-Match invalide")
	}
	return n, nil
}

func setVaultETag(w http.ResponseWriter, version int) {
	w.Header().Set("ETag", `"`+strconv.Itoa(version)+`"`)
}

func (s *Server) handleVaultList(w http.ResponseWriter, r *http.Request) {
	ten, _, ok := s.vaultRequest(w, r, rbac.ActionVaultRead)
	if !ok {
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	items, err := s.deps.Vault.List(r.Context(), ten.UID)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	window, total := pageSlice(items, page)
	resp := map[string]any{"items": window}
	applyPageMeta(resp, page, len(window), total)
	writeJSON(w, 200, resp)
}

func (s *Server) handleVaultCreate(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.vaultRequest(w, r, rbac.ActionVaultWrite)
	if !ok {
		return
	}
	var body struct {
		Name    string            `json:"name"`
		Entries map[string]string `json:"entries"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	set, err := s.deps.Vault.Create(r.Context(), ten.UID, p.UID, body.Name, body.Entries)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "vault.create", set.UID, "vault_set", "Succeeded", map[string]any{"name": set.Name, "entryCount": set.EntryCount, "keyVersion": set.KeyVersion, "version": set.Version})
	setVaultETag(w, set.Version)
	w.Header().Set("Location", "/api/v1/tenants/"+ten.Name+"/vault/sets/"+set.UID)
	writeJSON(w, 201, set)
}

func (s *Server) handleVaultGet(w http.ResponseWriter, r *http.Request) {
	ten, _, ok := s.vaultRequest(w, r, rbac.ActionVaultRead)
	if !ok {
		return
	}
	set, err := s.deps.Vault.Get(r.Context(), ten.UID, r.PathValue("uid"))
	if err != nil {
		writeVaultError(w, err)
		return
	}
	setVaultETag(w, set.Version)
	writeJSON(w, 200, set)
}

func (s *Server) handleVaultUpdate(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.vaultRequest(w, r, rbac.ActionVaultWrite)
	if !ok {
		return
	}
	expected, err := expectedVaultVersion(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	var body struct {
		Name    string            `json:"name"`
		Entries map[string]string `json:"entries"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	set, err := s.deps.Vault.Update(r.Context(), ten.UID, p.UID, r.PathValue("uid"), body.Name, body.Entries, expected)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "vault.update", set.UID, "vault_set", "Succeeded", map[string]any{"name": set.Name, "entryCount": set.EntryCount, "keyVersion": set.KeyVersion, "version": set.Version})
	setVaultETag(w, set.Version)
	writeJSON(w, 200, set)
}

func (s *Server) handleVaultReveal(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.vaultRequest(w, r, rbac.ActionVaultReveal)
	if !ok {
		return
	}
	set, err := s.deps.Vault.Reveal(r.Context(), ten.UID, r.PathValue("uid"))
	if err != nil {
		writeVaultError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "vault.reveal", set.UID, "vault_set", "Succeeded", map[string]any{"name": set.Name, "entryCount": set.EntryCount, "keyVersion": set.KeyVersion, "version": set.Version})
	writeJSON(w, 200, set)
}

func (s *Server) handleVaultRotate(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.vaultRequest(w, r, rbac.ActionVaultWrite)
	if !ok {
		return
	}
	expected, err := expectedVaultVersion(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	set, err := s.deps.Vault.Rotate(r.Context(), ten.UID, p.UID, r.PathValue("uid"), expected)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "vault.rotate", set.UID, "vault_set", "Succeeded", map[string]any{"name": set.Name, "entryCount": set.EntryCount, "keyVersion": set.KeyVersion, "version": set.Version})
	setVaultETag(w, set.Version)
	writeJSON(w, 200, set)
}

func (s *Server) handleVaultDelete(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.vaultRequest(w, r, rbac.ActionVaultWrite)
	if !ok {
		return
	}
	expected, err := expectedVaultVersion(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	uid := r.PathValue("uid")
	if err := s.deps.Vault.Delete(r.Context(), ten.UID, uid, expected); err != nil {
		writeVaultError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "vault.delete", uid, "vault_set", "Succeeded", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleVaultVersions(w http.ResponseWriter, r *http.Request) {
	ten, _, ok := s.vaultRequest(w, r, rbac.ActionVaultRead)
	if !ok {
		return
	}
	items, err := s.deps.Vault.ListVersions(r.Context(), ten.UID, r.PathValue("uid"))
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

// handleVaultMigrationConflicts exposes persisted sanitized KeyVault migration
// conflict identifiers (names/UIDs/refs only, never values) for operators.
func (s *Server) handleVaultMigrationConflicts(w http.ResponseWriter, r *http.Request) {
	ten, _, ok := s.vaultRequest(w, r, rbac.ActionVaultRead)
	if !ok {
		return
	}
	repo, err := s.ensureKeyVaultRepo()
	if err != nil || repo == nil {
		writeErr(w, 500, "internal_error", "erreur interne du coffre", nil)
		return
	}
	conflicts, err := repo.ListMigrationConflicts(r.Context(), "", "")
	if err != nil {
		writeErr(w, 500, "internal_error", "erreur interne du coffre", nil)
		return
	}
	items := make([]map[string]any, 0, len(conflicts))
	for _, conflict := range conflicts {
		if conflict.TenantUID != "" && conflict.TenantUID != ten.UID {
			continue
		}
		items = append(items, map[string]any{
			"scope": conflict.Scope, "identifier": conflict.Identifier, "tenantUid": conflict.TenantUID,
		})
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
