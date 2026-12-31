package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"

	"github.com/philipota/minicloud/internal/sharedservices"
)

// sharedVPNPersistedConfig is encrypted at rest by the secrets service. It is
// only ever revealed to the owner through the dedicated config response and
// never appears in audit events or error messages. The WireGuard config already
// contains the private key, so no separate private-key field is persisted.
type sharedVPNPersistedConfig struct {
	Config  string                     `json:"config"`
	Summary sharedservices.PeerSummary `json:"summary"`
}

func sharedVPNSecretRef(owner sharedservices.VPNOwner, peerID string) string {
	sum := sha256.Sum256([]byte(peerID))
	return "secret://shared-services/vpn/peers/" + url.PathEscape(owner.PrincipalUID) + "/" + hex.EncodeToString(sum[:16])
}

// persistSharedVPNConfig stores the personal peer configuration in the encrypted
// secret store so it can be re-revealed on demand. No plaintext copy is kept in
// process memory.
func (s *Server) persistSharedVPNConfig(ctx context.Context, owner sharedservices.VPNOwner, access sharedservices.PeerAccess) {
	if s.deps.Secrets == nil {
		return
	}
	payload, err := json.Marshal(sharedVPNPersistedConfig{
		Config:  access.WireGuardConfig(),
		Summary: access.PeerSummary,
	})
	if err != nil {
		return
	}
	ref := sharedVPNSecretRef(owner, access.ID)
	if _, err := s.deps.Secrets.Put(ctx, owner.TenantUID, owner.PrincipalUID, ref, payload); err != nil {
		// A repeated peer ID (or a retried creation) replaces the persisted
		// payload.
		_, _ = s.deps.Secrets.Rotate(ctx, owner.TenantUID, ref, payload)
	}
}

// revealSharedVPNConfig decrypts the personal peer configuration on demand from
// the secret store. It returns the canonical WireGuard config (which already
// embeds the private key) and never keeps a plaintext copy in memory.
func (s *Server) revealSharedVPNConfig(ctx context.Context, owner sharedservices.VPNOwner, peerID string) (string, bool) {
	if s.deps.Secrets == nil {
		return "", false
	}
	raw, err := s.deps.Secrets.Reveal(ctx, owner.TenantUID, sharedVPNSecretRef(owner, peerID))
	if err != nil {
		return "", false
	}
	var persisted sharedVPNPersistedConfig
	if err := json.Unmarshal(raw, &persisted); err != nil || persisted.Config == "" {
		return "", false
	}
	return persisted.Config, true
}

func (s *Server) deletePersistedSharedVPNConfig(ctx context.Context, owner sharedservices.VPNOwner, peerID string) {
	if s.deps.Secrets != nil {
		_ = s.deps.Secrets.Delete(ctx, owner.TenantUID, sharedVPNSecretRef(owner, peerID))
	}
}
