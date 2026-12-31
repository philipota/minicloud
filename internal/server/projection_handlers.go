package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/projection"
	"github.com/philipota/minicloud/internal/secrets"
)

// handleProjectionRead resolves a single secret by its full ref for the
// secret-sync sidecar of a resource. Authorization is scoped to the resource's
// own identity: a ref is allowed only when it lives under the identity's own
// resource UID or is listed in that resource's projection allowlist (written by
// the provider at apply time). Reveals are tenant-scoped by the secret store, so
// a cross-tenant or arbitrary ref is never readable. Responses carry the value
// plus a resolved version and ETag; audit records only the ref, never the value.
func (s *Server) handleProjectionRead(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok || p.ClientID == "" || p.Kind != "managed_identity" {
		writeErr(w, http.StatusForbidden, "forbidden", "identité de projection requise", nil)
		return
	}
	if s.deps.Store == nil || s.deps.Secrets == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "plan de contrôle indisponible", nil)
		return
	}
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	version := strings.TrimSpace(r.URL.Query().Get("version"))
	baseRef, err := projectionBaseRef(ref)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_ref", "référence de secret invalide", nil)
		return
	}

	mi, _, err := s.deps.Store.GetManagedIdentityByClientID(r.Context(), p.TenantUID, p.ClientID)
	if err != nil {
		s.recordProjectionRead(r, p, baseRef, "Denied")
		writeErr(w, http.StatusForbidden, "forbidden", "identité de projection inconnue", nil)
		return
	}
	resourceUID := strings.TrimSpace(mi.ResourceUID)
	if resourceUID == "" {
		s.recordProjectionRead(r, p, baseRef, "Denied")
		writeErr(w, http.StatusForbidden, "forbidden", "identité de projection non liée", nil)
		return
	}

	if !s.projectionRefAllowed(resourceUID, baseRef) {
		s.recordProjectionRead(r, p, baseRef, "Denied")
		writeErr(w, http.StatusForbidden, "forbidden", "référence de secret non autorisée", nil)
		return
	}

	tenant := mi.TenantUID
	if platformRefScope(baseRef) {
		// Edge/platform refs are tenant-agnostic bootstrap secrets stored under
		// an empty tenant scope.
		tenant = ""
	}
	value, resolvedVersion, etag, err := revealProjectionRef(r.Context(), s.deps.Secrets, tenant, baseRef, version)
	if err != nil {
		s.recordProjectionRead(r, p, baseRef, "Failed")
		writeErr(w, http.StatusNotFound, "secret_not_found", "secret introuvable", nil)
		return
	}
	s.recordProjectionRead(r, p, baseRef, "Succeeded")
	writeJSON(w, http.StatusOK, map[string]string{
		"value":   value,
		"id":      baseRef,
		"version": resolvedVersion,
		"etag":    etag,
	})
}

// projectionRefAllowed authorizes a versionless ref for a resource identity:
// its own generated refs (secret://<resourceUID>/...) or any ref recorded in the
// resource's projection allowlist.
func (s *Server) projectionRefAllowed(resourceUID, ref string) bool {
	if strings.HasPrefix(ref, "secret://"+resourceUID+"/") {
		return true
	}
	allowed, ok := projection.LoadAllowlist(s.cfg.StateDir, resourceUID)
	if !ok {
		return false
	}
	return allowed[ref]
}

// platformRefScope reports whether a ref is a tenant-agnostic edge/platform
// bootstrap secret stored under the empty tenant scope.
func platformRefScope(ref string) bool {
	return strings.HasPrefix(ref, "secret://edge/") || strings.HasPrefix(ref, "secret://platform/")
}

// projectionBaseRef validates and canonicalizes a versionless secret ref.
func projectionBaseRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(ref, "secret://") {
		return "", errors.New("référence de secret invalide")
	}
	rest := strings.TrimPrefix(ref, "secret://")
	rest = strings.TrimSuffix(rest, "/")
	if rest == "" || strings.Contains(rest, "@") || strings.ContainsAny(rest, "\x00\r\n") {
		return "", errors.New("référence de secret invalide")
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", errors.New("référence de secret invalide")
	}
	return "secret://" + rest, nil
}

// revealProjectionRef reads a secret value plus resolved version and ETag. A
// pinned version resolves against the versioned KeyVault ref first, then against
// a provider-generated secret's integer version column; a pinned version that
// matches neither is a not-found rather than a silent fall-back to the current
// value (so a stale pin never leaks newer data). An empty version keeps the
// current-ref semantics.
func revealProjectionRef(ctx context.Context, sec *secrets.Service, tenant, baseRef, version string) (string, string, string, error) {
	if version != "" {
		// KeyVault repo stores versioned refs as baseRef@version rows.
		if plain, err := sec.Reveal(ctx, tenant, baseRef+"@"+version); err == nil {
			return string(plain), version, version, nil
		}
		// Provider-generated secrets store an integer Version column.
		if plain, err := sec.RevealVersion(ctx, tenant, baseRef, version); err == nil {
			return string(plain), version, version, nil
		}
		return "", "", "", errors.New("version de secret introuvable")
	}
	plain, err := sec.Reveal(ctx, tenant, baseRef)
	if err != nil {
		return "", "", "", err
	}
	return string(plain), baseRef, baseRef, nil
}

func (s *Server) recordProjectionRead(r *http.Request, p auth.Principal, ref, result string) {
	s.record(r, p, p.TenantUID, "", "projection.secret.read", ref, "projection_secret", result, map[string]any{"ref": ref})
}
