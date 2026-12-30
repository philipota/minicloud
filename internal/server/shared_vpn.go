package server

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
)

// SharedVPNConfig injects the VPN adapter for one Server. Passing a nil
// adapter clears the injection and falls back to MINICLOUD_VPN_* environment
// configuration.
type SharedVPNConfig struct {
	Adapter *sharedservices.VPNAdapter
}

type vpnServerState struct {
	mu               sync.Mutex
	adapter          *sharedservices.VPNAdapter
	routesRegistered bool
	policy           func(*http.Request, sharedservices.VPNOwner, string) error
}

var vpnServerStates sync.Map // map[*Server]*vpnServerState

func (s *Server) sharedVPNState() *vpnServerState {
	if existing, ok := vpnServerStates.Load(s); ok {
		return existing.(*vpnServerState)
	}
	state := &vpnServerState{}
	actual, _ := vpnServerStates.LoadOrStore(s, state)
	return actual.(*vpnServerState)
}

// ConfigureSharedVPN injects (or clears) the VPN adapter for this server.
func (s *Server) ConfigureSharedVPN(cfg SharedVPNConfig) {
	state := s.sharedVPNState()
	state.mu.Lock()
	state.adapter = cfg.Adapter
	state.mu.Unlock()
}

// SetSharedVPNAdapter is a convenience wrapper around ConfigureSharedVPN.
func (s *Server) SetSharedVPNAdapter(adapter *sharedservices.VPNAdapter) {
	s.ConfigureSharedVPN(SharedVPNConfig{Adapter: adapter})
}

// SetSharedVPNConfigPolicy installs a step-up/rate-limit policy hook consulted
// before an owner's VPN peer configuration is re-revealed. A non-nil returned
// error denies the re-fetch.
func (s *Server) SetSharedVPNConfigPolicy(policy func(*http.Request, sharedservices.VPNOwner, string) error) {
	state := s.sharedVPNState()
	state.mu.Lock()
	state.policy = policy
	state.mu.Unlock()
}

func (s *Server) authorizeSharedVPNConfigReveal(r *http.Request, owner sharedservices.VPNOwner, peerID string) error {
	state := s.sharedVPNState()
	state.mu.Lock()
	policy := state.policy
	state.mu.Unlock()
	if policy == nil {
		return nil
	}
	return policy(r, owner, peerID)
}

type sharedRuntimeServerState struct {
	mu      sync.Mutex
	runtime *sharedservices.Runtime
}

var sharedRuntimeStates sync.Map // map[*Server]*sharedRuntimeServerState

// AttachSharedServicesRuntime stores the shared-services runtime for this
// server and wires its Meet/VPN adapters into the HTTP handlers when present.
func (s *Server) AttachSharedServicesRuntime(rt *sharedservices.Runtime) {
	state := &sharedRuntimeServerState{runtime: rt}
	if existing, ok := sharedRuntimeStates.Load(s); ok {
		state = existing.(*sharedRuntimeServerState)
		state.mu.Lock()
		state.runtime = rt
		state.mu.Unlock()
	} else {
		actual, _ := sharedRuntimeStates.LoadOrStore(s, state)
		state = actual.(*sharedRuntimeServerState)
		state.mu.Lock()
		state.runtime = rt
		state.mu.Unlock()
	}
	if rt == nil {
		return
	}
	if adapter, ok := rt.Adapter(sharedservices.ServiceMeet); ok {
		if meet, ok := adapter.(*sharedservices.MeetAdapter); ok {
			s.SetSharedMeetAdapter(meet)
		}
	}
	if adapter, ok := rt.Adapter(sharedservices.ServiceVPN); ok {
		if vpn, ok := adapter.(*sharedservices.VPNAdapter); ok {
			s.SetSharedVPNAdapter(vpn)
		}
	}
	if adapter, ok := rt.Adapter(sharedservices.ServiceChat); ok {
		if chat, ok := adapter.(*sharedservices.ChatAdapter); ok {
			s.SetSharedChatAdapter(chat)
		}
	}
}

// SharedServicesRuntime returns the runtime attached to this server, if any.
func (s *Server) SharedServicesRuntime() *sharedservices.Runtime {
	if existing, ok := sharedRuntimeStates.Load(s); ok {
		state := existing.(*sharedRuntimeServerState)
		state.mu.Lock()
		defer state.mu.Unlock()
		return state.runtime
	}
	return nil
}

func splitEnvList(name string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// resolveVPNAdapter returns the injected adapter or one built from
// MINICLOUD_VPN_* environment variables. It never renders tokens or keys.
func (s *Server) resolveVPNAdapter() (*sharedservices.VPNAdapter, bool, error) {
	state := s.sharedVPNState()
	state.mu.Lock()
	injected := state.adapter
	state.mu.Unlock()
	if injected != nil {
		return injected, true, nil
	}
	backendURL := strings.TrimSpace(os.Getenv("MINICLOUD_VPN_BACKEND_URL"))
	endpoint := strings.TrimSpace(os.Getenv("MINICLOUD_VPN_ENDPOINT"))
	serverKey := strings.TrimSpace(os.Getenv("MINICLOUD_VPN_SERVER_PUBLIC_KEY"))
	dns := splitEnvList("MINICLOUD_VPN_DNS")
	allowed := splitEnvList("MINICLOUD_VPN_ALLOWED_IPS")
	maxPeers, hasMaxPeers, err := envInt("MINICLOUD_VPN_MAX_PEERS")
	if err != nil {
		return nil, true, err
	}
	keepalive, hasKeepalive, err := envInt("MINICLOUD_VPN_KEEPALIVE")
	if err != nil {
		return nil, true, err
	}
	if backendURL == "" && endpoint == "" && serverKey == "" && len(dns) == 0 && len(allowed) == 0 && !hasMaxPeers && !hasKeepalive {
		return nil, false, nil
	}
	if backendURL == "" || endpoint == "" || serverKey == "" {
		return nil, true, errors.New("configuration VPN incomplète (MINICLOUD_VPN_BACKEND_URL, MINICLOUD_VPN_ENDPOINT et MINICLOUD_VPN_SERVER_PUBLIC_KEY requis)")
	}
	cfg := sharedservices.VPNConfig{
		HTTP: sharedservices.HTTPOptions{
			BaseURL:     backendURL,
			BearerToken: strings.TrimSpace(os.Getenv("MINICLOUD_VPN_BEARER_TOKEN")),
		},
		Endpoint:        endpoint,
		ServerPublicKey: serverKey,
		DNS:             dns,
		AllowedIPs:      allowed,
	}
	if hasMaxPeers {
		cfg.MaxPeersPerUser = maxPeers
	}
	if hasKeepalive {
		cfg.PersistentKeepalive = keepalive
	}
	adapter, err := sharedservices.NewVPNAdapter(cfg)
	if err != nil {
		return nil, true, err
	}
	return adapter, true, nil
}

// RegisterSharedVPNRoutes mounts the VPN self-service API on the server mux.
// It is idempotent and also invoked lazily by the shared-services handlers so
// the routes are available once the shared-services surface is used.
func (s *Server) RegisterSharedVPNRoutes() {
	s.registerSharedVPNRoutes()
}

func (s *Server) registerSharedVPNRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.sharedVPNState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/vpn/peers", s.auth(s.handleSharedVPNPeersList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/vpn/peers", s.auth(s.handleSharedVPNPeerCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}", s.auth(s.handleSharedVPNPeerRevoke))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}/config", s.auth(s.handleSharedVPNPeerConfig))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/vpn/config/{peer}", s.auth(s.handleSharedVPNPeerConfig))
	state.routesRegistered = true
}

type sharedVPNPeerConfigResponse struct {
	sharedservices.PeerSummary
	Config string `json:"config"`
	// PrivateKey is a deprecated compatibility alias derived from the canonical
	// config for existing OpenTofu/CLI consumers. It is never rendered by the
	// portal UI, which reads only Config.
	PrivateKey string `json:"privateKey,omitempty"`
}

// vpnPrivateKeyFromConfig extracts the base64 private key from a rendered
// WireGuard config so the deprecated privateKey alias can be served without
// storing a separate plaintext copy.
func vpnPrivateKeyFromConfig(config string) string {
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "PrivateKey = "); ok {
			return v
		}
	}
	return ""
}

func writeSharedVPNError(w http.ResponseWriter, err error) {
	var upstream *sharedservices.UpstreamError
	switch {
	case errors.Is(err, sharedservices.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "peer VPN introuvable", nil)
	case errors.Is(err, sharedservices.ErrQuotaExceeded):
		writeErr(w, http.StatusTooManyRequests, "quota_exceeded", "quota de peers VPN dépassé", nil)
	case errors.As(err, &upstream):
		writeErr(w, http.StatusBadGateway, "upstream_error", "service VPN momentanément indisponible", nil)
	default:
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", sanitizePublicError(err), nil)
	}
}

func (s *Server) sharedVPNRequestContext(w http.ResponseWriter, r *http.Request) (sharedservices.VPNOwner, *sharedservices.VPNAdapter, bool) {
	s.registerSharedVPNRoutes()
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs peuvent gérer leurs accès VPN", nil)
		return sharedservices.VPNOwner{}, nil, false
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return sharedservices.VPNOwner{}, nil, false
	}
	if s.forbid(w, p, rbac.ActionSharedVPNConnect, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return sharedservices.VPNOwner{}, nil, false
	}
	adapter, configured, cfgErr := s.resolveVPNAdapter()
	if cfgErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", cfgErr.Error(), nil)
		return sharedservices.VPNOwner{}, nil, false
	}
	if !configured {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "service VPN non configuré", nil)
		return sharedservices.VPNOwner{}, nil, false
	}
	return sharedservices.VPNOwner{TenantUID: ten.UID, PrincipalUID: p.UID}, adapter, true
}

func (s *Server) handleSharedVPNPeersList(w http.ResponseWriter, r *http.Request) {
	owner, adapter, ok := s.sharedVPNRequestContext(w, r)
	if !ok {
		return
	}
	peers, err := adapter.ListPeers(r.Context(), owner)
	if err != nil {
		writeSharedVPNError(w, err)
		return
	}
	if peers == nil {
		peers = []sharedservices.PeerSummary{}
	}
	// Only non-sensitive summaries are returned; private keys/configs never
	// leave the dedicated create/config responses.
	writeJSON(w, 200, map[string]any{"items": peers})
}

func (s *Server) handleSharedVPNPeerCreate(w http.ResponseWriter, r *http.Request) {
	owner, adapter, ok := s.sharedVPNRequestContext(w, r)
	if !ok {
		return
	}
	var req struct {
		Name      string     `json:"name"`
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", err.Error(), nil)
		return
	}
	access, err := adapter.CreatePeer(r.Context(), owner, sharedservices.PeerRequest{
		Name:      req.Name,
		ExpiresAt: req.ExpiresAt,
	})
	if err != nil {
		writeSharedVPNError(w, err)
		return
	}
	s.persistSharedVPNConfig(r.Context(), owner, access)
	p, _ := s.principal(r)
	s.record(r, p, owner.TenantUID, "", "shared.vpn.peer.create", access.ID, "vpn_peer", "Succeeded", map[string]any{
		"peerId": access.ID, "name": access.Name, "address": access.Address, "publicKey": access.PublicKey,
	})
	writeJSON(w, 201, sharedVPNPeerConfigResponse{
		PeerSummary: access.PeerSummary,
		Config:      access.WireGuardConfig(),
		PrivateKey:  vpnPrivateKeyFromConfig(access.WireGuardConfig()),
	})
}

func (s *Server) handleSharedVPNPeerRevoke(w http.ResponseWriter, r *http.Request) {
	owner, adapter, ok := s.sharedVPNRequestContext(w, r)
	if !ok {
		return
	}
	peerID := strings.TrimSpace(r.PathValue("peer"))
	if peerID == "" {
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", "identifiant de peer VPN requis", nil)
		return
	}
	peers, err := adapter.ListPeers(r.Context(), owner)
	if err != nil {
		writeSharedVPNError(w, err)
		return
	}
	owned := false
	for i := range peers {
		if peers[i].ID == peerID {
			owned = true
			break
		}
	}
	if !owned {
		writeErr(w, http.StatusNotFound, "not_found", "peer VPN introuvable", nil)
		return
	}
	if err := adapter.RevokePeer(r.Context(), owner, peerID); err != nil {
		writeSharedVPNError(w, err)
		return
	}
	s.deletePersistedSharedVPNConfig(r.Context(), owner, peerID)
	p, _ := s.principal(r)
	s.record(r, p, owner.TenantUID, "", "shared.vpn.peer.revoke", peerID, "vpn_peer", "Succeeded", map[string]any{
		"peerId": peerID,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSharedVPNPeerConfig(w http.ResponseWriter, r *http.Request) {
	owner, adapter, ok := s.sharedVPNRequestContext(w, r)
	if !ok {
		return
	}
	peerID := strings.TrimSpace(r.PathValue("peer"))
	if peerID == "" {
		writeErr(w, http.StatusUnprocessableEntity, "validation_error", "identifiant de peer VPN requis", nil)
		return
	}
	// Ownership is always checked against the owner-scoped listing before
	// serving a cached configuration: another user's peer is indistinguishable
	// from a missing peer.
	peers, err := adapter.ListPeers(r.Context(), owner)
	if err != nil {
		writeSharedVPNError(w, err)
		return
	}
	var summary *sharedservices.PeerSummary
	for i := range peers {
		if peers[i].ID == peerID {
			copied := peers[i]
			summary = &copied
			break
		}
	}
	if summary == nil {
		writeErr(w, http.StatusNotFound, "not_found", "peer VPN introuvable", nil)
		return
	}
	// Re-reveal of the configuration requires a recent step-up / rate-limit
	// policy gate; the canonical config is then decrypted on demand from the
	// secret store (no long-lived plaintext cache).
	if err := s.authorizeSharedVPNConfigReveal(r, owner, peerID); err != nil {
		writeErr(w, http.StatusForbidden, "step_up_required", "ré-authentification requise pour relire la configuration VPN", nil)
		return
	}
	config, ok := s.revealSharedVPNConfig(r.Context(), owner, peerID)
	if !ok {
		writeErr(w, http.StatusNotFound, "config_unavailable", "configuration du peer non disponible sur ce serveur", nil)
		return
	}
	p, _ := s.principal(r)
	s.record(r, p, owner.TenantUID, "", "shared.vpn.peer.config", peerID, "vpn_peer", "Succeeded", map[string]any{
		"peerId": peerID,
	})
	writeJSON(w, 200, sharedVPNPeerConfigResponse{
		PeerSummary: *summary,
		Config:      config,
		PrivateKey:  vpnPrivateKeyFromConfig(config),
	})
}
