package server

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

type localUserView struct {
	UID                    string   `json:"uid"`
	TenantUID              string   `json:"tenantUid"`
	Kind                   string   `json:"kind"`
	Subject                string   `json:"subject"`
	Name                   string   `json:"name"`
	Email                  string   `json:"email"`
	AuthSource             string   `json:"authSource"`
	Groups                 []string `json:"groups"`
	LocalGroups            []string `json:"localGroups"`
	Disabled               bool     `json:"disabled"`
	HasPassword            bool     `json:"hasPassword"`
	MFAEnabled             bool     `json:"mfaEnabled"`
	MFAPending             bool     `json:"mfaPending"`
	RecoveryCodesRemaining int      `json:"recoveryCodesRemaining"`
}

func (s *Server) localUserView(ctx context.Context, p domain.Principal) localUserView {
	groups, err := s.deps.Store.EffectiveGroups(ctx, p.TenantUID, p.UID)
	if err != nil {
		groups = append([]string{}, p.Groups...)
	}
	localGroups := []string{}
	if memberships, err := s.deps.Store.ListGroupsForPrincipal(ctx, p.UID); err == nil {
		for _, g := range memberships {
			localGroups = append(localGroups, g.Name)
		}
	}
	authSource := "federated"
	if p.SecretHash != "" {
		authSource = "local"
	}
	view := localUserView{
		UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Subject: p.Subject, Name: p.Name, Email: p.Email,
		AuthSource: authSource, Groups: groups, LocalGroups: localGroups, Disabled: p.Disabled, HasPassword: p.SecretHash != "",
	}
	if rec, err := s.deps.Store.GetPrincipalMFA(ctx, p.UID); err == nil {
		view.MFAEnabled = rec.Confirmed
		view.MFAPending = rec.TotpRef != "" && !rec.Confirmed
		view.RecoveryCodesRemaining = rec.RecoveryCodesRemaining
	}
	return view
}

func (s *Server) ensureLocalGroup(ctx context.Context, tenantUID, name string) (domain.Principal, bool, error) {
	group, err := s.deps.Store.GetGroupByName(ctx, tenantUID, name)
	if errors.Is(err, store.ErrNotFound) {
		group, err = s.deps.Store.CreateGroup(ctx, tenantUID, name)
		if err != nil {
			return domain.Principal{}, false, err
		}
		return group, true, nil
	}
	if err != nil {
		return domain.Principal{}, false, err
	}
	return group, false, nil
}

// directoryBatch preloads all principals, group edges and MFA records once so
// user/group list views do not issue per-row queries.
type directoryBatch struct {
	principals map[string]domain.Principal
	parentBy   map[string][]string
	mfaBy      map[string]domain.PrincipalMFA
}

func (s *Server) loadDirectoryBatch(ctx context.Context, tenantUID string, all []domain.Principal) (*directoryBatch, error) {
	batch := &directoryBatch{
		principals: make(map[string]domain.Principal, len(all)),
		parentBy:   map[string][]string{},
		mfaBy:      map[string]domain.PrincipalMFA{},
	}
	for _, p := range all {
		batch.principals[p.UID] = p
	}
	edges, err := s.deps.Store.ListGroupMemberEdges(ctx)
	if err != nil {
		return nil, err
	}
	for _, edge := range edges {
		// Keep only edges whose group belongs to this tenant.
		if g, ok := batch.principals[edge.GroupUID]; !ok || g.Kind != "group" {
			continue
		}
		batch.parentBy[edge.PrincipalUID] = append(batch.parentBy[edge.PrincipalUID], edge.GroupUID)
	}
	mfas, err := s.deps.Store.ListPrincipalMFAs(ctx)
	if err != nil {
		return nil, err
	}
	for _, rec := range mfas {
		batch.mfaBy[rec.PrincipalUID] = rec
	}
	return batch, nil
}

func (b *directoryBatch) effectiveGroups(p domain.Principal) []string {
	set := map[string]bool{}
	for _, g := range p.Groups {
		if g = strings.TrimSpace(g); g != "" {
			set[g] = true
		}
	}
	visited := map[string]bool{p.UID: true}
	queue := []string{p.UID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, groupUID := range b.parentBy[current] {
			if visited[groupUID] {
				continue
			}
			visited[groupUID] = true
			if group, ok := b.principals[groupUID]; ok && group.Kind == "group" {
				if name := strings.TrimSpace(group.Name); name != "" {
					set[name] = true
				}
			}
			queue = append(queue, groupUID)
		}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (b *directoryBatch) localGroupNames(p domain.Principal) []string {
	names := []string{}
	for _, groupUID := range b.parentBy[p.UID] {
		if group, ok := b.principals[groupUID]; ok && group.Kind == "group" {
			names = append(names, group.Name)
		}
	}
	sort.Strings(names)
	return names
}

func (b *directoryBatch) view(p domain.Principal) localUserView {
	groups := b.effectiveGroups(p)
	localGroups := b.localGroupNames(p)
	authSource := "federated"
	if p.SecretHash != "" {
		authSource = "local"
	}
	view := localUserView{
		UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Subject: p.Subject, Name: p.Name, Email: p.Email,
		AuthSource: authSource, Groups: groups, LocalGroups: localGroups, Disabled: p.Disabled, HasPassword: p.SecretHash != "",
	}
	if rec, ok := b.mfaBy[p.UID]; ok {
		view.MFAEnabled = rec.Confirmed
		view.MFAPending = rec.TotpRef != "" && !rec.Confirmed
		view.RecoveryCodesRemaining = rec.RecoveryCodesRemaining
	}
	return view
}

func (s *Server) handleDirectoryUsersList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	all, err := s.deps.Store.ListPrincipals(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	users := make([]domain.Principal, 0, len(all))
	for _, principal := range all {
		if principal.Kind == "user" {
			users = append(users, principal)
		}
	}
	window, total := pageSlice(users, page)
	batch, err := s.loadDirectoryBatch(r.Context(), ten.UID, all)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	out := make([]localUserView, 0, len(window))
	for _, principal := range window {
		out = append(out, batch.view(principal))
	}
	resp := map[string]any{"items": out}
	applyPageMeta(resp, page, len(out), total)
	writeJSON(w, 200, resp)
}

func (s *Server) handleDirectoryUserGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || user.TenantUID != ten.UID || user.Kind != "user" {
		writeErr(w, 404, "not_found", "utilisateur introuvable", nil)
		return
	}
	writeJSON(w, 200, s.localUserView(r.Context(), user))
}

func (s *Server) handleDirectoryUserCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name     string   `json:"name"`
		Email    string   `json:"email"`
		Password string   `json:"password"`
		Groups   []string `json:"groups"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Name == "" || req.Email == "" || !strings.Contains(req.Email, "@") || len(req.Password) < 8 {
		writeErr(w, 422, "validation_error", "nom, email valide et mot de passe de 8 caractères minimum requis", nil)
		return
	}
	groupNames := []string{}
	seenGroups := map[string]bool{}
	for _, raw := range req.Groups {
		name := strings.TrimSpace(raw)
		if name == "" || seenGroups[name] {
			continue
		}
		if !domain.ValidGroupName(name) {
			writeErr(w, 422, "validation_error", "nom de groupe invalide: "+name, nil)
			return
		}
		seenGroups[name] = true
		groupNames = append(groupNames, name)
	}
	subject := req.Email
	if existing, err := s.deps.Store.FindUserByEmail(r.Context(), ten.UID, req.Email); err == nil && existing.UID != "" {
		writeErr(w, 409, "conflict", "utilisateur local existant", nil)
		return
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	user, err := s.deps.Store.UpsertUserBySubject(r.Context(), ten.UID, subject, req.Email, req.Name, nil)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	hash, err := auth.HashSecret(req.Password)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.UpdatePrincipalSecretHash(r.Context(), user.UID, hash); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.UnblockUserByEmail(r.Context(), ten.UID, req.Email); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	for _, name := range groupNames {
		group, createdGroup, err := s.ensureLocalGroup(r.Context(), ten.UID, name)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		if createdGroup {
			s.record(r, p, ten.UID, "", "directory.groups.autocreate", group.UID, "group", "Succeeded", map[string]any{"name": name, "userId": user.UID})
		}
		if err := s.deps.Store.AddGroupMember(r.Context(), group.UID, user.UID); err != nil && !errors.Is(err, store.ErrConflict) {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
	}
	user, _ = s.deps.Store.GetPrincipal(r.Context(), user.UID)
	s.record(r, p, ten.UID, "", "directory.users.create", user.UID, "user", "Succeeded", map[string]any{"email": user.Email})
	writeJSON(w, 201, s.localUserView(r.Context(), user))
}

func (s *Server) handleDirectoryUserUpdate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || user.TenantUID != ten.UID || user.Kind != "user" {
		writeErr(w, 404, "not_found", "utilisateur introuvable", nil)
		return
	}
	var req struct {
		Name     *string `json:"name"`
		Email    *string `json:"email"`
		Disabled *bool   `json:"disabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	name := user.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			writeErr(w, 422, "validation_error", "nom requis", nil)
			return
		}
	}
	email := user.Email
	if req.Email != nil {
		email = strings.ToLower(strings.TrimSpace(*req.Email))
		if email == "" || !strings.Contains(email, "@") {
			writeErr(w, 422, "validation_error", "email invalide", nil)
			return
		}
		if existing, err := s.deps.Store.FindUserByEmail(r.Context(), ten.UID, email); err == nil && existing.UID != user.UID {
			writeErr(w, 409, "conflict", "email déjà utilisé", nil)
			return
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
	}
	disabled := user.Disabled
	if req.Disabled != nil {
		disabled = *req.Disabled
	}
	if err := s.deps.Store.UpdateUserProfile(r.Context(), user.UID, name, email, disabled); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, 404, "not_found", "utilisateur introuvable", nil)
			return
		}
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if req.Disabled != nil && disabled != user.Disabled {
		if _, err := s.deps.Store.RotateSecurityStamp(r.Context(), user.UID); err != nil {
			writeErr(w, 500, "internal_error", "rotation de la session impossible", nil)
			return
		}
	}
	if disabled {
		if err := s.deleteSharedNotifyState(r.Context(), ten.UID, user.UID); err != nil {
			writeErr(w, 500, "internal_error", "nettoyage des accès de notification impossible", nil)
			return
		}
		if err := sharedservices.DeleteBrokerAccountPassword(r.Context(), s.deps.Secrets, ten.UID, user.UID); err != nil {
			writeErr(w, 500, "internal_error", "nettoyage de l'accès broker impossible", nil)
			return
		}
	}
	updated, _ := s.deps.Store.GetPrincipal(r.Context(), user.UID)
	s.record(r, p, ten.UID, "", "directory.users.update", user.UID, "user", "Succeeded", map[string]any{"name": updated.Name, "email": updated.Email, "disabled": updated.Disabled})
	writeJSON(w, 200, s.localUserView(r.Context(), updated))
}

func (s *Server) handleDirectoryUserDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || user.TenantUID != ten.UID || user.Kind != "user" {
		writeErr(w, 404, "not_found", "utilisateur introuvable", nil)
		return
	}
	if user.UID == p.UID {
		writeErr(w, 409, "conflict", "un utilisateur ne peut pas se supprimer lui-même", nil)
		return
	}
	if user.SecretHash == "" {
		if err := s.deps.Store.BlockFederatedUser(r.Context(), ten.UID, user.Subject, user.Email); err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
	}
	if rec, mfaErr := s.deps.Store.GetPrincipalMFA(r.Context(), user.UID); mfaErr == nil && rec.TotpRef != "" && s.deps.Secrets != nil {
		_ = s.deps.Secrets.Delete(r.Context(), ten.UID, rec.TotpRef)
	}
	if err := s.deleteSharedNotifyState(r.Context(), ten.UID, user.UID); err != nil {
		writeErr(w, 500, "internal_error", "nettoyage des accès de notification impossible", nil)
		return
	}
	if err := sharedservices.DeleteBrokerAccountPassword(r.Context(), s.deps.Secrets, ten.UID, user.UID); err != nil {
		writeErr(w, 500, "internal_error", "nettoyage de l'accès broker impossible", nil)
		return
	}
	if err := s.deps.Store.DeletePrincipal(r.Context(), user.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "directory.users.delete", user.UID, "user", "Succeeded", map[string]any{"email": user.Email, "federated": user.SecretHash == ""})
	writeJSON(w, 204, nil)
}

func (s *Server) handleDirectoryUserPassword(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || user.TenantUID != ten.UID || user.Kind != "user" {
		writeErr(w, 404, "not_found", "utilisateur introuvable", nil)
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Password) < 8 {
		writeErr(w, 422, "validation_error", "mot de passe de 8 caractères minimum requis", nil)
		return
	}
	hash, err := auth.HashSecret(req.Password)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.UpdatePrincipalSecretHash(r.Context(), user.UID, hash); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if _, err := s.deps.Store.RotateSecurityStamp(r.Context(), user.UID); err != nil {
		writeErr(w, 500, "internal_error", "rotation de la session impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "directory.users.password", user.UID, "user", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{"uid": user.UID, "updated": true})
}
