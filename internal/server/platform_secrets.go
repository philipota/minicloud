package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/rbac"
)

// platformSecretRefsForService returns the canonical secret://platform/* KeyVault
// references owned by an embedded platform service. An unknown or non-embedded
// service yields an empty list.
func platformSecretRefsForService(serviceID string) []string {
	switch strings.ToLower(strings.TrimSpace(serviceID)) {
	case "chat":
		return []string{
			"secret://platform/chat/backend-token",
			"secret://platform/chat/portal-secret-key",
			"secret://platform/chat/snikket-admin-password",
			"secret://platform/chat/sso-token",
		}
	case "meet":
		return []string{
			"secret://platform/meet/backend-token",
			"secret://platform/meet/jwt-secret",
			"secret://platform/meet/internal-token",
			"secret://platform/meet/jicofo-password",
			"secret://platform/meet/jvb-password",
		}
	case "vpn":
		return []string{"secret://platform/vpn/backend-token"}
	default:
		return nil
	}
}

// rotatePlatformSecretRefs rotates every secret://platform/* reference for a
// service to a fresh strong value, one versioned write per ref. The refs are
// rotated in full before any redeploy is triggered; on a partial failure the
// refs already rotated stay rotated (they are independent platform secrets)
// and the error is returned without redeploying. Secret values are never
// returned or logged.
func (s *Server) rotatePlatformSecretRefs(ctx context.Context, serviceID string) ([]string, error) {
	refs := platformSecretRefsForService(serviceID)
	if len(refs) == 0 {
		return nil, errors.New("service plateforme non embarqué")
	}
	if s.deps.Secrets == nil {
		return nil, errors.New("secret store indisponible")
	}
	rotated := make([]string, 0, len(refs))
	for _, ref := range refs {
		value, err := randomPlatformSecret()
		if err != nil {
			return rotated, err
		}
		if _, err := s.deps.Secrets.Rotate(ctx, "", ref, []byte(value)); err != nil {
			return rotated, err
		}
		rotated = append(rotated, ref)
	}
	return rotated, nil
}

func randomPlatformSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// handlePlatformServiceRotateSecret rotates the embedded platform pod's
// KeyVault secrets and redeploys the pod. It is authenticated and requires
// settings-management permission; no unauthenticated mutation is possible.
func (s *Server) handlePlatformServiceRotateSecret(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sharedAdminPrincipal(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	serviceID := sharedServicePathID(r)
	refs := platformSecretRefsForService(serviceID)
	if len(refs) == 0 {
		writeErr(w, 404, "not_found", "service plateforme non embarqué", nil)
		return
	}
	rotated, err := s.rotatePlatformSecretRefs(r.Context(), serviceID)
	if err != nil {
		writeErr(w, 500, "internal_error", "rotation des secrets plateforme impossible", nil)
		return
	}
	if s.platformRedeployHook != nil {
		if err := s.platformRedeployHook(r.Context(), serviceID); err != nil {
			writeErr(w, 502, "upstream_error", "redéploiement du service plateforme impossible", nil)
			return
		}
	}
	s.record(r, p, p.TenantUID, "", "platform.secrets.rotate", serviceID, "platform_service", "Succeeded", map[string]any{
		"service": serviceID, "rotated": len(rotated),
	})
	writeJSON(w, 200, map[string]any{
		"service": serviceID, "rotated": len(rotated), "restarted": s.platformRedeployHook != nil,
	})
}
