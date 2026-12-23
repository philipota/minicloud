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
// never appears in audit events or error messages.
type sharedVPNPersistedConfig struct {
	Config     string                     `json:"config"`
	PrivateKey string                     `json:"privateKey"`
	Summary    sharedservices.PeerSummary `json:"summary"`
}

func sharedVPNSecretRef(owner sharedservices.VPNOwner, peerID string) string {
	sum := sha256.Sum256([]byte(peerID))
	return "secret://shared-services/vpn/peers/" + url.PathEscape(owner.PrincipalUID) + "/" + hex.EncodeToString(sum[:16])
}

func (s *Server) cacheSharedVPNConfigContext(ctx context.Context, owner sharedservices.VPNOwner, access sharedservices.PeerAccess) {
	state := s.sharedVPNState()
	state.mu.Lock()
	if state.configs == nil {
		state.configs = map[string]sharedVPNCachedConfig{}
	}
	state.configs[sharedVPNConfigCacheKey(owner, access.ID)] = sharedVPNCachedConfig{
		config:     access.WireGuardConfig(),
		privateKey: access.ExposePrivateKey(),
		summary:    access.PeerSummary,
	}
	state.mu.Unlock()
	if s.deps.Secrets == nil {
		return
	}
	payload, err := json.Marshal(sharedVPNPersistedConfig{
		Config:     access.WireGuardConfig(),
		PrivateKey: access.ExposePrivateKey(),
		Summary:    access.PeerSummary,
	})
	if err != nil {
		return
	}
	ref := sharedVPNSecretRef(owner, access.ID)
	if _, err := s.deps.Secrets.Put(ctx, owner.TenantUID, owner.PrincipalUID, ref, payload); err != nil {
		// A repeated peer ID (or a retried creation) replaces the persisted
		// payload; failures keep the in-memory cache as a controlled fallback.
		_, _ = s.deps.Secrets.Rotate(ctx, owner.TenantUID, ref, payload)
	}
}

func (s *Server) cachedSharedVPNConfigContext(ctx context.Context, owner sharedservices.VPNOwner, peerID string) (sharedVPNCachedConfig, bool) {
	state := s.sharedVPNState()
	state.mu.Lock()
	value, ok := state.configs[sharedVPNConfigCacheKey(owner, peerID)]
	state.mu.Unlock()
	if ok {
		return value, true
	}
	if s.deps.Secrets == nil {
		return sharedVPNCachedConfig{}, false
	}
	raw, err := s.deps.Secrets.Reveal(ctx, owner.TenantUID, sharedVPNSecretRef(owner, peerID))
	if err != nil {
		return sharedVPNCachedConfig{}, false
	}
	var persisted sharedVPNPersistedConfig
	if err := json.Unmarshal(raw, &persisted); err != nil || persisted.Config == "" || persisted.PrivateKey == "" {
		return sharedVPNCachedConfig{}, false
	}
	value = sharedVPNCachedConfig{
		config:     persisted.Config,
		privateKey: persisted.PrivateKey,
		summary:    persisted.Summary,
	}
	state.mu.Lock()
	if state.configs == nil {
		state.configs = map[string]sharedVPNCachedConfig{}
	}
	state.configs[sharedVPNConfigCacheKey(owner, peerID)] = value
	state.mu.Unlock()
	return value, true
}

func (s *Server) deleteCachedSharedVPNConfigContext(ctx context.Context, owner sharedservices.VPNOwner, peerID string) {
	state := s.sharedVPNState()
	state.mu.Lock()
	delete(state.configs, sharedVPNConfigCacheKey(owner, peerID))
	state.mu.Unlock()
	if s.deps.Secrets != nil {
		_ = s.deps.Secrets.Delete(ctx, owner.TenantUID, sharedVPNSecretRef(owner, peerID))
	}
}
