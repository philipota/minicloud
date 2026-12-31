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

// platformRotation captures the previous values of every rotated ref so the
// handler can roll back atomically on a downstream failure.
type platformRotation struct {
	refs     []string
	previous map[string][]byte
	values   map[string]string
	applied  []string
}

// rollbackPlatformRotation restores, best-effort, every already-rotated ref to
// its previous value by rotating back. It returns the joined errors (nil when
// every restore succeeded).
func (s *Server) rollbackPlatformRotation(ctx context.Context, rot *platformRotation) error {
	if rot == nil || s.deps.Secrets == nil {
		return nil
	}
	var errs []error
	for _, ref := range rot.applied {
		if prev, ok := rot.previous[ref]; ok {
			if _, err := s.deps.Secrets.Rotate(ctx, "", ref, prev); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// rotatePlatformSecretRefs rotates every secret://platform/* reference for a
// service atomically: it captures the previous value of each ref, generates a
// fresh value for each, then applies the rotations in one pass. On the first
// failure it rolls back the refs already rotated and returns the error, so no
// mixed KeyVault state is left behind. Secret values are never returned or
// logged.
func (s *Server) rotatePlatformSecretRefs(ctx context.Context, serviceID string) (*platformRotation, error) {
	refs := platformSecretRefsForService(serviceID)
	if len(refs) == 0 {
		return nil, errors.New("service plateforme non embarqué")
	}
	if s.deps.Secrets == nil {
		return nil, errors.New("secret store indisponible")
	}
	rot := &platformRotation{refs: refs, previous: map[string][]byte{}, values: map[string]string{}}
	for _, ref := range refs {
		raw, err := s.deps.Secrets.Reveal(ctx, "", ref)
		if err != nil {
			return nil, err
		}
		rot.previous[ref] = raw
		value, err := randomPlatformSecret()
		if err != nil {
			return nil, err
		}
		rot.values[ref] = value
	}
	rotate := s.platformSecretRotateHook
	if rotate == nil {
		rotate = func(rctx context.Context, ref string, value []byte) error {
			_, err := s.deps.Secrets.Rotate(rctx, "", ref, value)
			return err
		}
	}
	for _, ref := range refs {
		if err := rotate(ctx, ref, []byte(rot.values[ref])); err != nil {
			_ = s.rollbackPlatformRotation(ctx, rot)
			return nil, err
		}
		rot.applied = append(rot.applied, ref)
	}
	return rot, nil
}

func randomPlatformSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// redeployPlatform redeploys an embedded platform pod after its secrets are
// rotated. Production wiring goes through the shared-services runtime; a
// test seam (platformRedeployHook) takes precedence when set. It fails closed
// when no redeploy capability is wired.
func (s *Server) redeployPlatform(ctx context.Context, serviceID string) error {
	if s.platformRedeployHook != nil {
		return s.platformRedeployHook(ctx, serviceID)
	}
	if s.deps.SharedServices != nil {
		return s.deps.SharedServices.RedeployPlatform(ctx, serviceID)
	}
	return errors.New("plateforme non embarquée")
}

// handlePlatformServiceRotateSecret rotates the embedded platform pod's
// KeyVault secrets and redeploys the pod atomically. It is authenticated and
// requires settings-management permission; no unauthenticated mutation is
// possible. A rotation or redeploy failure rolls the secrets back and returns
// an error with no success audit.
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
	rot, err := s.rotatePlatformSecretRefs(r.Context(), serviceID)
	if err != nil {
		writeErr(w, 500, "internal_error", "rotation des secrets plateforme impossible", nil)
		return
	}
	if err := s.redeployPlatform(r.Context(), serviceID); err != nil {
		_ = s.rollbackPlatformRotation(r.Context(), rot)
		writeErr(w, 502, "upstream_error", "redéploiement du service plateforme impossible", nil)
		return
	}
	s.record(r, p, p.TenantUID, "", "platform.secrets.rotate", serviceID, "platform_service", "Succeeded", map[string]any{
		"service": serviceID, "rotated": len(rot.applied),
	})
	writeJSON(w, 200, map[string]any{
		"service": serviceID, "rotated": len(rot.applied), "restarted": true,
	})
}
