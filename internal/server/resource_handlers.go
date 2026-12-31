package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) resourceScope(r *http.Request, ten domain.Tenant, proj domain.Project, rg domain.ResourceGroup, uid string) rbac.Scope {
	return rbac.Scope{Type: domain.ScopeResource, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID, ResourceUID: uid}
}

func (s *Server) handleResourcePut(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	scope := rbac.Scope{Type: domain.ScopeProject, TenantUID: ten.UID, ProjectUID: proj.UID}
	if s.forbid(w, p, rbac.ActionResourcesWrite, scope) {
		return
	}
	var body struct {
		Spec     json.RawMessage   `json:"spec"`
		Plan     string            `json:"plan"`
		Tags     map[string]string `json:"tags"`
		Location string            `json:"location"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	provider, typ, name := r.PathValue("provider"), r.PathValue("type"), r.PathValue("name")
	if !domain.ValidName(name) {
		writeErr(w, 422, "validation_error", "nom invalide", nil)
		return
	}
	existing, err := s.deps.Store.GetResourceByPathByTenantUID(r.Context(), ten.UID, proj.Name, rg.Name, provider, typ, name)
	cur := domain.Resource{Name: name, Provider: provider, Type: typ, APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: rg.Name, GroupUID: rg.UID, Plan: body.Plan, Tags: body.Tags, Location: body.Location, Spec: body.Spec}
	if err == nil {
		cur = existing
		cur.Plan = body.Plan
		cur.Tags = body.Tags
		cur.Spec = body.Spec
		if imm := r.Header.Get("If-Match"); imm != "" && strings.Trim(imm, `"`) != existing.ETag {
			writeErr(w, 409, "precondition_failed", "ETag obsolète", nil)
			return
		}
		replace := r.URL.Query().Get("replace") == "true"
		upd, op, err := s.deps.Resources.Update(r.Context(), p.UID, existing, cur, replace, r.Header.Get("Idempotency-Key"))
		if errors.Is(err, resources.ErrReplacementRequired) {
			writeErr(w, 409, "replacement_required", "remplacement requis", nil)
			return
		}
		if errors.Is(err, resources.ErrLocked) {
			writeErr(w, 409, "locked", "ressource verrouillée", nil)
			return
		}
		if errors.Is(err, resources.ErrHostConflict) {
			writeErr(w, 409, "host_conflict", err.Error(), nil)
			return
		}
		if errors.Is(err, store.ErrStaleGeneration) {
			writeErr(w, 409, "precondition_failed", "génération obsolète", nil)
			return
		}
		if err != nil {
			writeErr(w, 422, "validation_error", err.Error(), nil)
			return
		}
		w.Header().Set("Location", "/api/v1/operations/"+op.UID)
		writeJSON(w, 202, map[string]any{"resource": redactResourceForAPI(upd), "operation": op})
		return
	}
	if cur.Plan == "" {
		cur.Plan = "small"
	}
	if cur.Location == "" {
		cur.Location = "local"
	}
	created, op, err := s.deps.Resources.Create(r.Context(), p.UID, ten.Name, proj.Name, rg.Name, cur, r.Header.Get("Idempotency-Key"))
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "ressource existante", nil)
		return
	}
	if errors.Is(err, resources.ErrHostConflict) {
		writeErr(w, 409, "host_conflict", err.Error(), nil)
		return
	}
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	w.Header().Set("Location", "/api/v1/operations/"+op.UID)
	writeJSON(w, 202, map[string]any{"resource": redactResourceForAPI(created), "operation": op})
}

func (s *Server) getResourceForRequest(w http.ResponseWriter, r *http.Request, p interface{}, ten domain.Tenant, proj domain.Project, rg domain.ResourceGroup) (domain.Resource, bool) {
	res, err := s.deps.Store.GetResourceByPathByTenantUID(r.Context(), ten.UID, proj.Name, rg.Name, r.PathValue("provider"), r.PathValue("type"), r.PathValue("name"))
	if err != nil {
		writeErr(w, 404, "not_found", "ressource introuvable", nil)
		return domain.Resource{}, false
	}
	return res, true
}

func (s *Server) handleResourceGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	w.Header().Set("ETag", `"`+res.ETag+`"`)
	writeJSON(w, 200, redactResourceForAPI(res))
}

func (s *Server) handleResourceDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesDelete, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	op, err := s.deps.Resources.Delete(r.Context(), p.UID, res, r.Header.Get("Idempotency-Key"))
	if errors.Is(err, resources.ErrLocked) {
		writeErr(w, 409, "locked", "ressource verrouillée", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	w.Header().Set("Location", "/api/v1/operations/"+op.UID)
	writeJSON(w, 202, op)
}

func (s *Server) handleResourcePlan(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	var body struct {
		Spec json.RawMessage `json:"spec"`
		Plan string          `json:"plan"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	des := res
	if len(body.Spec) > 0 {
		des.Spec = body.Spec
	}
	if body.Plan != "" {
		des.Plan = body.Plan
	}
	dec, err := s.deps.Resources.Plan(r.Context(), res, des)
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, dec)
}

func (s *Server) handleLockPut(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionLocksManage, rbac.Scope{Type: domain.ScopeResourceGroup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID}) {
		return
	}
	var body struct {
		Kind string `json:"kind"`
	}
	if err := decodeJSON(r, &body); err != nil || (body.Kind != "CanNotDelete" && body.Kind != "ReadOnly") {
		writeErr(w, 422, "validation_error", "kind invalide", nil)
		return
	}
	uid, _ := domain.NewUID()
	lock := domain.ResourceLock{UID: uid, ScopeType: string(domain.ScopeResourceGroup), ScopeUID: rg.UID, Name: r.PathValue("name"), Kind: body.Kind, CreatedBy: p.UID}
	if err := s.deps.Store.CreateLock(r.Context(), lock); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "verrou existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "locks.create", rg.UID, "lock", "Succeeded", nil)
	writeJSON(w, 201, lock)
}
func (s *Server) handleLockDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionLocksManage, rbac.Scope{Type: domain.ScopeResourceGroup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID}) {
		return
	}
	if err := s.deps.Store.DeleteLock(r.Context(), string(domain.ScopeResourceGroup), rg.UID, r.PathValue("name")); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "locks.delete", rg.UID, "lock", "Succeeded", map[string]any{"scope": "resource_group"})
	writeJSON(w, 204, nil)
}

func (s *Server) handleLocksList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeResourceGroup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID}) {
		return
	}
	locks, err := s.deps.Store.ListLocksFor(r.Context(), string(domain.ScopeResourceGroup), rg.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": locks})
}

func (s *Server) handleLockGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeResourceGroup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID}) {
		return
	}
	lock, err := s.deps.Store.GetLock(r.Context(), string(domain.ScopeResourceGroup), rg.UID, r.PathValue("name"))
	if err != nil {
		writeErr(w, 404, "not_found", "verrou introuvable", nil)
		return
	}
	writeJSON(w, 200, lock)
}

func (s *Server) resourceForLock(w http.ResponseWriter, r *http.Request, rg domain.ResourceGroup) (domain.Resource, bool) {
	res, err := s.deps.Store.GetResource(r.Context(), r.PathValue("uid"))
	if err != nil || res.GroupUID != rg.UID {
		writeErr(w, 404, "not_found", "ressource introuvable", nil)
		return domain.Resource{}, false
	}
	return res, true
}

func (s *Server) handleResourceLockPut(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.resourceForLock(w, r, rg)
	if !ok {
		return
	}
	scope := rbac.Scope{Type: domain.ScopeResource, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID, ResourceUID: res.UID}
	if s.forbid(w, p, rbac.ActionLocksManage, scope) {
		return
	}
	var body struct {
		Kind string `json:"kind"`
	}
	if err := decodeJSON(r, &body); err != nil || (body.Kind != "CanNotDelete" && body.Kind != "ReadOnly") {
		writeErr(w, 422, "validation_error", "kind invalide", nil)
		return
	}
	uid, _ := domain.NewUID()
	lock := domain.ResourceLock{UID: uid, ScopeType: string(domain.ScopeResource), ScopeUID: res.UID, Name: r.PathValue("name"), Kind: body.Kind, CreatedBy: p.UID}
	if err := s.deps.Store.CreateLock(r.Context(), lock); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "verrou existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "locks.create", res.UID, "lock", "Succeeded", map[string]any{"scope": "resource"})
	writeJSON(w, 201, lock)
}

func (s *Server) handleResourceLockDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.resourceForLock(w, r, rg)
	if !ok {
		return
	}
	scope := rbac.Scope{Type: domain.ScopeResource, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID, ResourceUID: res.UID}
	if s.forbid(w, p, rbac.ActionLocksManage, scope) {
		return
	}
	if err := s.deps.Store.DeleteLock(r.Context(), string(domain.ScopeResource), res.UID, r.PathValue("name")); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "locks.delete", res.UID, "lock", "Succeeded", map[string]any{"scope": "resource"})
	writeJSON(w, 204, nil)
}

func (s *Server) handleResourceLocksList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.resourceForLock(w, r, rg)
	if !ok {
		return
	}
	scope := rbac.Scope{Type: domain.ScopeResource, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID, ResourceUID: res.UID}
	if s.forbid(w, p, rbac.ActionResourcesRead, scope) {
		return
	}
	locks, err := s.deps.Store.ListLocksFor(r.Context(), string(domain.ScopeResource), res.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": locks})
}

func (s *Server) handleResourceLockGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.resourceForLock(w, r, rg)
	if !ok {
		return
	}
	scope := rbac.Scope{Type: domain.ScopeResource, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID, ResourceUID: res.UID}
	if s.forbid(w, p, rbac.ActionResourcesRead, scope) {
		return
	}
	lock, err := s.deps.Store.GetLock(r.Context(), string(domain.ScopeResource), res.UID, r.PathValue("name"))
	if err != nil {
		writeErr(w, 404, "not_found", "verrou introuvable", nil)
		return
	}
	writeJSON(w, 200, lock)
}
func (s *Server) handleSecretReveal(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionSecretsReveal, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	ref := res.SecretRefs[r.PathValue("secret")]
	if ref == "" {
		writeErr(w, 404, "not_found", "secret introuvable", nil)
		return
	}
	plain, err := s.deps.Secrets.Reveal(r.Context(), ten.UID, ref)
	if err != nil {
		writeErr(w, 404, "not_found", "secret introuvable", nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "secrets.reveal", res.UID, "resource", "Succeeded", map[string]any{"secret": r.PathValue("secret")})
	writeJSON(w, 200, map[string]any{"name": r.PathValue("secret"), "value": string(plain)})
}

func (s *Server) handleResourceAction(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesAction, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	var params map[string]any
	if r.Body != nil && r.ContentLength != 0 {
		var body map[string]any
		if err := decodeJSONRequest(r, &body); err != nil {
			if errors.Is(err, errBodyTooLarge) {
				writeErr(w, http.StatusRequestEntityTooLarge, "payload_too_large", "corps de requête trop volumineux", nil)
				return
			}
			writeErr(w, 400, "invalid_json", "JSON invalide", nil)
			return
		}
		params = body
	}
	op, err := s.deps.Resources.ActionWithParams(r.Context(), p.UID, res, r.PathValue("action"), params, r.Header.Get("Idempotency-Key"))
	if errors.Is(err, resources.ErrLocked) {
		writeErr(w, 409, "locked", "ressource verrouillée", nil)
		return
	}
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, op)
}

func (s *Server) handleSecretRotate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesAction, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	if _, exists := res.SecretRefs[r.PathValue("secret")]; !exists {
		writeErr(w, 404, "not_found", "secret introuvable", nil)
		return
	}
	op, err := s.deps.Resources.ActionWithParams(r.Context(), p.UID, res, "rotate-secret", map[string]any{"name": r.PathValue("secret")}, r.Header.Get("Idempotency-Key"))
	if errors.Is(err, resources.ErrLocked) {
		writeErr(w, 409, "locked", "ressource verrouillée", nil)
		return
	}
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, op)
}

func (s *Server) handleResourceList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeResourceGroup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID}) {
		return
	}
	list, err := s.deps.Store.ListResources(r.Context(), ten.UID, proj.UID, rg.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": redactResourcesForAPI(list)})
}

func (s *Server) handleResourceBackupCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionBackupsManage, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	backup, op, err := s.deps.Resources.CreateBackup(r.Context(), p.UID, res, r.Header.Get("Idempotency-Key"))
	if errors.Is(err, resources.ErrLocked) {
		writeErr(w, 409, "locked", "ressource verrouillée", nil)
		return
	}
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"backup": backup, "operation": op})
}

func (s *Server) handleResourceBackupsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	list, err := s.deps.Store.ListResourceBackups(r.Context(), res.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", sanitizePublicError(err), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": list})
}

func (s *Server) handleResourceBackupGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	backup, err := s.deps.Store.GetResourceBackup(r.Context(), r.PathValue("backupUid"))
	if err != nil || backup.ResourceUID != res.UID {
		writeErr(w, 404, "not_found", "sauvegarde introuvable", nil)
		return
	}
	writeJSON(w, 200, backup)
}

func (s *Server) handleResourceBackupDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionBackupsManage, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	err := s.deps.Resources.DeleteBackup(r.Context(), p.UID, res, r.PathValue("backupUid"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "sauvegarde introuvable", nil)
		return
	}
	if errors.Is(err, resources.ErrLocked) {
		writeErr(w, 409, "locked", "ressource verrouillée", nil)
		return
	}
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	writeJSON(w, 204, nil)
}
