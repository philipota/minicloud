package sharedservices

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/curve25519"
)

// WireGuardPrivateKey wraps a Curve25519 private key. It is redacted from
// fmt, slog and JSON by default; callers must explicitly call Expose() to
// deliver it in an authorised TLS response or Key Vault secret.
type WireGuardPrivateKey struct {
	raw [32]byte
	set bool
}

func newWireGuardPrivateKey(raw [32]byte) WireGuardPrivateKey {
	return WireGuardPrivateKey{raw: raw, set: true}
}

// Expose returns the base64 private key. Only use it on an explicitly
// authorised delivery path (TLS response or Key Vault write).
func (k WireGuardPrivateKey) Expose() string {
	if !k.set {
		return ""
	}
	return base64.StdEncoding.EncodeToString(k.raw[:])
}

func (k WireGuardPrivateKey) String() string {
	if !k.set {
		return ""
	}
	return "[redacted]"
}

func (k WireGuardPrivateKey) GoString() string {
	return `sharedservices.WireGuardPrivateKey("[redacted]")`
}

func (k WireGuardPrivateKey) LogValue() slog.Value {
	return slog.StringValue("[redacted]")
}

func (k WireGuardPrivateKey) MarshalJSON() ([]byte, error) {
	return []byte(`"[redacted]"`), nil
}

// WireGuardKeyPair is a generated X25519 key pair. Only the public key is
// serialised or printable; the private half is accessed explicitly.
type WireGuardKeyPair struct {
	PublicKey string `json:"publicKey"`
	private   WireGuardPrivateKey
}

// GenerateWireGuardKeyPair generates a clamped Curve25519 private key and its
// base64 WireGuard public key.
func GenerateWireGuardKeyPair() (WireGuardKeyPair, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return WireGuardKeyPair{}, errors.New("génération de clé WireGuard impossible")
	}
	raw[0] &= 248
	raw[31] = (raw[31] & 127) | 64
	pub, err := curve25519.X25519(raw[:], curve25519.Basepoint)
	if err != nil || len(pub) != 32 {
		return WireGuardKeyPair{}, errors.New("génération de clé WireGuard impossible")
	}
	return WireGuardKeyPair{
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		private:   newWireGuardPrivateKey(raw),
	}, nil
}

// PrivateKey returns the redacted-wrapper private key.
func generateWireGuardPresharedKey() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", errors.New("génération de clé pré-partagée WireGuard impossible")
	}
	return base64.StdEncoding.EncodeToString(raw[:]), nil
}

func (k WireGuardKeyPair) PrivateKey() WireGuardPrivateKey { return k.private }

// ExposePrivateKey explicitly reveals the base64 private key.
func (k WireGuardKeyPair) ExposePrivateKey() string { return k.private.Expose() }

func (k WireGuardKeyPair) String() string {
	return fmt.Sprintf("WireGuardKeyPair{PublicKey:%s, PrivateKey:[redacted]}", k.PublicKey)
}

func (k WireGuardKeyPair) GoString() string { return k.String() }

func (k WireGuardKeyPair) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("publicKey", k.PublicKey),
		slog.String("privateKey", "[redacted]"),
	)
}

func parseWireGuardKey(key string) ([32]byte, error) {
	var out [32]byte
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil || len(raw) != 32 {
		return out, errors.New("clé WireGuard invalide")
	}
	copy(out[:], raw)
	return out, nil
}

// ValidateWireGuardKey verifies that key is a base64-encoded 32-byte key.
func ValidateWireGuardKey(key string) error {
	_, err := parseWireGuardKey(key)
	return err
}

// VPNOwner scopes every peer operation to one tenant and principal. Adapters
// never expose an unscoped peer listing or revocation call.
type VPNOwner struct {
	TenantUID    string `json:"tenantUid"`
	PrincipalUID string `json:"principalUid"`
}

func (o VPNOwner) validate() error {
	if strings.TrimSpace(o.TenantUID) == "" || strings.TrimSpace(o.PrincipalUID) == "" {
		return errors.New("tenant et principal requis pour les accès VPN")
	}
	if !safeLine(o.TenantUID, 256) || !safeLine(o.PrincipalUID, 256) {
		return errors.New("identité VPN invalide")
	}
	return nil
}

// PeerRequest asks WireGuard access for an owner. The adapter generates keys
// locally; only the public key is sent to the backend.
type PeerRequest struct {
	Name      string     `json:"name,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// PeerSummary is the non-sensitive view of a WireGuard peer. It never
// contains private key material.
type PeerSummary struct {
	ID                      string     `json:"id"`
	TenantUID               string     `json:"tenantUid,omitempty"`
	PrincipalUID            string     `json:"principalUid,omitempty"`
	PublicKey               string     `json:"publicKey,omitempty"`
	Name                    string     `json:"name,omitempty"`
	Address                 string     `json:"address,omitempty"`
	AllowedIPs              []string   `json:"allowedIPs,omitempty"`
	CreatedAt               time.Time  `json:"createdAt,omitempty"`
	ExpiresAt               *time.Time `json:"expiresAt,omitempty"`
	Active                  bool       `json:"active"`
	Status                  string     `json:"status,omitempty"`
	LatestHandshakeAt       *time.Time `json:"latestHandshakeAt,omitempty"`
	LastHandshakeAgeSeconds *int64     `json:"lastHandshakeAgeSeconds,omitempty"`
	RemoteEndpoint          string     `json:"remoteEndpoint,omitempty"`
	UploadBytes             uint64     `json:"uploadBytes"`
	DownloadBytes           uint64     `json:"downloadBytes"`
	UploadRateBps           uint64     `json:"uploadRateBps"`
	DownloadRateBps         uint64     `json:"downloadRateBps"`
	PingMs                  *float64   `json:"pingMs,omitempty"`
}

// PeerAccess embeds the non-sensitive peer summary and holds the personal
// WireGuard configuration. Private key and configuration are unexported,
// redacted from fmt/slog and omitted from JSON.
type PeerAccess struct {
	PeerSummary
	private WireGuardPrivateKey
	config  string
}

// WireGuardConfig returns the personal client configuration text. It contains
// the private key and must only be sent on an authorised TLS response or
// stored in Key Vault.
func (p PeerAccess) WireGuardConfig() string { return p.config }

// ExposePrivateKey explicitly reveals the base64 private key.
func (p PeerAccess) ExposePrivateKey() string { return p.private.Expose() }

func (p PeerAccess) String() string {
	return fmt.Sprintf("PeerAccess{ID:%s, PublicKey:%s, Address:%s, PrivateKey:[redacted], Config:[redacted]}",
		p.ID, p.PublicKey, p.Address)
}

func (p PeerAccess) GoString() string { return p.String() }

func (p PeerAccess) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", p.ID),
		slog.String("publicKey", p.PublicKey),
		slog.String("address", p.Address),
		slog.String("privateKey", "[redacted]"),
	)
}

const (
	DefaultVPNKeepalive = 25
	DefaultVPNMaxPeers  = 10
)

// DefaultVPNDNS is the ordered filtering DNS list written to WireGuard peer
// configurations when VPNConfig.DNS is empty.
var DefaultVPNDNS = []string{"1.1.1.3", "1.0.0.3", "94.140.14.15", "94.140.15.16"}

// VPNConfig configures the MiniCloud VPN adapter (WireGuard/wg-easy backend
// contract).
type VPNConfig struct {
	HTTP HTTPOptions

	Endpoint            string
	ServerPublicKey     string
	DNS                 []string
	AllowedIPs          []string
	PersistentKeepalive int
	MaxPeersPerUser     int
	Clock               func() time.Time
}

// VPNAdapter endpoints (all scoped to owner tenant/principal):
//
//	PUT    /accounts/{externalID}                                  account/quota
//	POST   /accounts/{externalID}/disable                          disable account
//	DELETE /accounts/{externalID}                                  delete account
//	GET    /tenants/{tenant}/principals/{principal}/peers          own peers only
//	POST   /tenants/{tenant}/principals/{principal}/peers          register public key
//	DELETE /tenants/{tenant}/principals/{principal}/peers/{id}     revoke own peer
//	GET    /health                                                  health probe
type VPNAdapter struct {
	svc             *httpService
	endpoint        string
	serverPublicKey string
	dns             []string
	allowedIPs      []string
	keepalive       int
	maxPeers        int
	now             func() time.Time
}

func NewVPNAdapter(cfg VPNConfig) (*VPNAdapter, error) {
	svc, err := newHTTPService(ServiceVPN, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" || !safeLine(endpoint, 255) || strings.ContainsAny(endpoint, " \t") {
		return nil, errors.New("vpn: endpoint WireGuard invalide")
	}
	if _, _, err := net.SplitHostPort(endpoint); err != nil {
		return nil, errors.New("vpn: endpoint WireGuard invalide")
	}
	if _, err := parseWireGuardKey(cfg.ServerPublicKey); err != nil {
		return nil, errors.New("vpn: clé publique serveur WireGuard invalide")
	}
	configuredDNS := cfg.DNS
	if len(configuredDNS) == 0 {
		configuredDNS = append([]string(nil), DefaultVPNDNS...)
	}
	dns, err := normalizeDNS(configuredDNS)
	if err != nil {
		return nil, err
	}
	allowed, err := normalizeAllowedIPs(cfg.AllowedIPs)
	if err != nil {
		return nil, err
	}
	keepalive := cfg.PersistentKeepalive
	if keepalive == 0 {
		keepalive = DefaultVPNKeepalive
	}
	if keepalive < 0 || keepalive > 65535 {
		return nil, errors.New("vpn: keepalive WireGuard invalide")
	}
	maxPeers := cfg.MaxPeersPerUser
	if maxPeers == 0 {
		maxPeers = DefaultVPNMaxPeers
	}
	if maxPeers < 0 {
		return nil, errors.New("vpn: quota de peers invalide")
	}
	now := cfg.Clock
	if now == nil {
		now = time.Now
	}
	return &VPNAdapter{
		svc:             svc,
		endpoint:        endpoint,
		serverPublicKey: strings.TrimSpace(cfg.ServerPublicKey),
		dns:             dns,
		allowedIPs:      allowed,
		keepalive:       keepalive,
		maxPeers:        maxPeers,
		now:             func() time.Time { return now().UTC() },
	}, nil
}

func (a *VPNAdapter) ServiceID() string { return ServiceVPN }

func ownerPrefix(owner VPNOwner) string {
	return "/tenants/" + url.PathEscape(owner.TenantUID) + "/principals/" + url.PathEscape(owner.PrincipalUID)
}

func peersPath(owner VPNOwner) string {
	return ownerPrefix(owner) + "/peers"
}

type vpnPeerRequestPayload struct {
	PublicKey    string     `json:"publicKey"`
	PresharedKey string     `json:"presharedKey,omitempty"`
	Name         string     `json:"name,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
}

type vpnPeerWire struct {
	ID                      string     `json:"id"`
	TenantUID               string     `json:"tenantUid"`
	PrincipalUID            string     `json:"principalUid"`
	PublicKey               string     `json:"publicKey"`
	Name                    string     `json:"name"`
	Address                 string     `json:"address"`
	AllowedIPs              []string   `json:"allowedIPs"`
	DNS                     []string   `json:"dns"`
	Endpoint                string     `json:"endpoint"`
	ServerPublicKey         string     `json:"serverPublicKey"`
	CreatedAt               time.Time  `json:"createdAt"`
	ExpiresAt               *time.Time `json:"expiresAt"`
	Active                  bool       `json:"active"`
	Status                  string     `json:"status"`
	LatestHandshakeAt       *time.Time `json:"latestHandshakeAt"`
	LastHandshakeAgeSeconds *int64     `json:"lastHandshakeAgeSeconds"`
	RemoteEndpoint          string     `json:"remoteEndpoint"`
	UploadBytes             uint64     `json:"uploadBytes"`
	DownloadBytes           uint64     `json:"downloadBytes"`
	UploadRateBps           uint64     `json:"uploadRateBps"`
	DownloadRateBps         uint64     `json:"downloadRateBps"`
	PingMs                  *float64   `json:"pingMs"`
}

type vpnPeerListWire struct {
	Items []vpnPeerWire `json:"items"`
}

// CreatePeer generates a personal WireGuard key pair locally, registers only
// the public key with the backend and returns the personal configuration.
func (a *VPNAdapter) CreatePeer(ctx context.Context, owner VPNOwner, req PeerRequest) (PeerAccess, error) {
	if err := owner.validate(); err != nil {
		return PeerAccess{}, err
	}
	name := strings.TrimSpace(req.Name)
	if name != "" && (!safeLine(name, 128)) {
		return PeerAccess{}, errors.New("nom de peer WireGuard invalide")
	}
	now := a.now()
	if req.ExpiresAt != nil && !req.ExpiresAt.After(now) {
		return PeerAccess{}, errors.New("expiration du peer WireGuard invalide")
	}
	if a.maxPeers > 0 {
		existing, err := a.ListPeers(ctx, owner)
		if err != nil {
			return PeerAccess{}, err
		}
		active := 0
		for _, peer := range existing {
			if peer.ExpiresAt == nil || peer.ExpiresAt.After(now) {
				active++
			}
		}
		if active >= a.maxPeers {
			return PeerAccess{}, fmt.Errorf("%w: nombre maximal de peers atteint", ErrQuotaExceeded)
		}
	}
	keys, err := GenerateWireGuardKeyPair()
	if err != nil {
		return PeerAccess{}, err
	}
	presharedKey, err := generateWireGuardPresharedKey()
	if err != nil {
		return PeerAccess{}, err
	}
	payload := vpnPeerRequestPayload{
		PublicKey:    keys.PublicKey,
		PresharedKey: presharedKey,
		Name:         name,
		ExpiresAt:    req.ExpiresAt,
	}
	var wire vpnPeerWire
	if err := a.svc.doJSON(ctx, http.MethodPost, peersPath(owner), payload, &wire); err != nil {
		return PeerAccess{}, err
	}
	if strings.TrimSpace(wire.ID) == "" || !safeLine(wire.ID, 256) {
		return PeerAccess{}, errors.New("vpn: réponse backend invalide")
	}
	if wire.TenantUID != "" && wire.TenantUID != owner.TenantUID {
		return PeerAccess{}, errors.New("vpn: propriétaire du peer incohérent")
	}
	if wire.PrincipalUID != "" && wire.PrincipalUID != owner.PrincipalUID {
		return PeerAccess{}, errors.New("vpn: propriétaire du peer incohérent")
	}
	if wire.PublicKey != "" && wire.PublicKey != keys.PublicKey {
		return PeerAccess{}, errors.New("vpn: clé publique du peer incohérente")
	}
	address := strings.TrimSpace(wire.Address)
	if err := validateAddress(address); err != nil {
		return PeerAccess{}, err
	}
	var allowedIPs []string
	if len(wire.AllowedIPs) == 0 {
		allowedIPs = append([]string(nil), a.allowedIPs...)
	} else {
		normalized, err := normalizeAllowedIPs(wire.AllowedIPs)
		if err != nil {
			return PeerAccess{}, errors.New("vpn: allowedIPs du peer invalides")
		}
		allowedIPs = normalized
	}
	dns := a.dns
	if len(wire.DNS) > 0 {
		normalized, err := normalizeDNS(wire.DNS)
		if err != nil {
			return PeerAccess{}, errors.New("vpn: DNS du peer invalides")
		}
		dns = normalized
	}
	endpoint := a.endpoint
	if candidate := strings.TrimSpace(wire.Endpoint); candidate != "" {
		if !safeLine(candidate, 255) || strings.ContainsAny(candidate, " \t") {
			return PeerAccess{}, errors.New("vpn: endpoint du peer invalide")
		}
		if _, _, err := net.SplitHostPort(candidate); err != nil {
			return PeerAccess{}, errors.New("vpn: endpoint du peer invalide")
		}
		endpoint = candidate
	}
	serverPublicKey := a.serverPublicKey
	if candidate := strings.TrimSpace(wire.ServerPublicKey); candidate != "" {
		if _, err := parseWireGuardKey(candidate); err != nil {
			return PeerAccess{}, errors.New("vpn: clé publique serveur invalide")
		}
		serverPublicKey = candidate
	}
	expiresAt := wire.ExpiresAt
	if expiresAt == nil {
		expiresAt = req.ExpiresAt
	}
	createdAt := wire.CreatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	peerName := strings.TrimSpace(wire.Name)
	if peerName == "" {
		peerName = name
	} else if !safeLine(peerName, 128) {
		peerName = name
	}
	config := buildWireGuardConfig(keys.PrivateKey(), address, dns, serverPublicKey, presharedKey, endpoint, allowedIPs, a.keepalive)
	summary := PeerSummary{
		ID:           wire.ID,
		TenantUID:    owner.TenantUID,
		PrincipalUID: owner.PrincipalUID,
		PublicKey:    keys.PublicKey,
		Name:         peerName,
		Address:      address,
		AllowedIPs:   append([]string(nil), allowedIPs...),
		CreatedAt:    createdAt,
		ExpiresAt:    expiresAt,
	}
	return PeerAccess{PeerSummary: summary, private: keys.PrivateKey(), config: config}, nil
}

// ListPeers returns only peers owned by owner. Results are filtered again on
// the client side so a misbehaving backend cannot leak another user's peers.
func (a *VPNAdapter) ListPeers(ctx context.Context, owner VPNOwner) ([]PeerSummary, error) {
	if err := owner.validate(); err != nil {
		return nil, err
	}
	var wire vpnPeerListWire
	if err := a.svc.doJSON(ctx, http.MethodGet, peersPath(owner), nil, &wire); err != nil {
		return nil, err
	}
	out := make([]PeerSummary, 0, len(wire.Items))
	for _, item := range wire.Items {
		if strings.TrimSpace(item.ID) == "" || !safeLine(item.ID, 256) {
			continue
		}
		if item.TenantUID != "" && item.TenantUID != owner.TenantUID {
			continue
		}
		if item.PrincipalUID != "" && item.PrincipalUID != owner.PrincipalUID {
			continue
		}
		out = append(out, PeerSummary{
			ID:                      item.ID,
			TenantUID:               owner.TenantUID,
			PrincipalUID:            owner.PrincipalUID,
			PublicKey:               item.PublicKey,
			Name:                    item.Name,
			Address:                 item.Address,
			AllowedIPs:              append([]string(nil), item.AllowedIPs...),
			CreatedAt:               item.CreatedAt,
			ExpiresAt:               item.ExpiresAt,
			Active:                  item.Active,
			Status:                  item.Status,
			LatestHandshakeAt:       item.LatestHandshakeAt,
			LastHandshakeAgeSeconds: item.LastHandshakeAgeSeconds,
			RemoteEndpoint:          item.RemoteEndpoint,
			UploadBytes:             item.UploadBytes,
			DownloadBytes:           item.DownloadBytes,
			UploadRateBps:           item.UploadRateBps,
			DownloadRateBps:         item.DownloadRateBps,
			PingMs:                  item.PingMs,
		})
	}
	return out, nil
}

// RevokePeer deletes one peer through the owner-scoped endpoint. A peer
// belonging to another user is not reachable and returns ErrNotFound.
func (a *VPNAdapter) RevokePeer(ctx context.Context, owner VPNOwner, peerID string) error {
	if err := owner.validate(); err != nil {
		return err
	}
	peerID = strings.TrimSpace(peerID)
	if peerID == "" || !safeLine(peerID, 256) {
		return errors.New("identifiant de peer WireGuard invalide")
	}
	err := a.svc.doJSON(ctx, http.MethodDelete, peersPath(owner)+"/"+url.PathEscape(peerID), nil, nil)
	if isHTTPStatus(err, http.StatusNotFound) {
		return ErrNotFound
	}
	return err
}

type vpnAccountPayload struct {
	accountPayload
	MaxPeers int `json:"maxPeers"`
}

func (a *VPNAdapter) accountPayload(account Account, disabled bool) vpnAccountPayload {
	return vpnAccountPayload{
		accountPayload: baseAccountPayload(ServiceVPN, account, disabled),
		MaxPeers:       a.maxPeers,
	}
}

// Ensure idempotently registers the user's VPN namespace/quota.
func (a *VPNAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceVPN, account); err != nil {
		return err
	}
	return a.svc.ensureAccount(ctx, strings.TrimSpace(account.ExternalID), a.accountPayload(account, accountIsDisabled(account)))
}

// Update synchronises profile and quota metadata.
func (a *VPNAdapter) Update(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceVPN, account); err != nil {
		return err
	}
	return a.svc.updateAccount(ctx, strings.TrimSpace(account.ExternalID), a.accountPayload(account, accountIsDisabled(account)))
}

// Disable revokes all of the principal's peers and disables the account.
func (a *VPNAdapter) Disable(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceVPN, account); err != nil {
		return err
	}
	if err := a.revokeAllPeers(ctx, account); err != nil {
		return err
	}
	return a.svc.disableAccount(ctx, strings.TrimSpace(account.ExternalID))
}

// Delete revokes all of the principal's peers and removes the account.
func (a *VPNAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceVPN, account); err != nil {
		return err
	}
	if err := a.revokeAllPeers(ctx, account); err != nil {
		return err
	}
	return a.svc.deleteAccount(ctx, strings.TrimSpace(account.ExternalID))
}

// Reconcile probes the WireGuard management backend health.
func (a *VPNAdapter) Reconcile(ctx context.Context) error {
	return a.svc.reconcile(ctx)
}

func (a *VPNAdapter) revokeAllPeers(ctx context.Context, account Account) error {
	owner := VPNOwner{TenantUID: strings.TrimSpace(account.TenantUID), PrincipalUID: strings.TrimSpace(account.PrincipalUID)}
	peers, err := a.ListPeers(ctx, owner)
	if err != nil {
		if isHTTPStatus(err, http.StatusNotFound) {
			return nil
		}
		return err
	}
	for _, peer := range peers {
		if err := a.RevokePeer(ctx, owner, peer.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

func validateAddress(address string) error {
	if address == "" || !safeLine(address, 255) {
		return errors.New("vpn: adresse WireGuard manquante ou invalide")
	}
	for _, part := range strings.Split(address, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return errors.New("vpn: adresse WireGuard invalide")
		}
		if _, _, err := net.ParseCIDR(part); err != nil {
			if net.ParseIP(part) == nil {
				return errors.New("vpn: adresse WireGuard invalide")
			}
		}
	}
	return nil
}

func normalizeDNS(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{}, nil
	}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		value := strings.TrimSpace(raw)
		if value == "" || !safeLine(value, 253) || strings.ContainsAny(value, " \t,") {
			return nil, errors.New("vpn: DNS WireGuard invalide")
		}
		if net.ParseIP(value) == nil {
			if strings.ContainsAny(value, "/:@") {
				return nil, errors.New("vpn: DNS WireGuard invalide")
			}
			for _, label := range strings.Split(value, ".") {
				if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
					return nil, errors.New("vpn: DNS WireGuard invalide")
				}
				for _, r := range label {
					if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-' {
						return nil, errors.New("vpn: DNS WireGuard invalide")
					}
				}
			}
		}
		out = append(out, value)
	}
	return out, nil
}

func normalizeAllowedIPs(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{"0.0.0.0/0", "::/0"}, nil
	}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		value := strings.TrimSpace(raw)
		if value == "" || !safeLine(value, 64) {
			return nil, errors.New("vpn: allowedIPs WireGuard invalides")
		}
		if _, _, err := net.ParseCIDR(value); err != nil {
			return nil, errors.New("vpn: allowedIPs WireGuard invalides")
		}
		out = append(out, value)
	}
	return out, nil
}

func buildWireGuardConfig(private WireGuardPrivateKey, address string, dns []string, serverPublicKey, presharedKey, endpoint string, allowedIPs []string, keepalive int) string {
	var b strings.Builder
	b.WriteString("[Interface]\n")
	b.WriteString("PrivateKey = ")
	b.WriteString(private.Expose())
	b.WriteString("\nAddress = ")
	b.WriteString(address)
	if len(dns) > 0 {
		b.WriteString("\nDNS = ")
		b.WriteString(strings.Join(dns, ", "))
	}
	b.WriteString("\n\n[Peer]\n")
	b.WriteString("PublicKey = ")
	b.WriteString(serverPublicKey)
	if strings.TrimSpace(presharedKey) != "" {
		b.WriteString("\nPresharedKey = ")
		b.WriteString(strings.TrimSpace(presharedKey))
	}
	b.WriteString("\nEndpoint = ")
	b.WriteString(endpoint)
	b.WriteString("\nAllowedIPs = ")
	b.WriteString(strings.Join(allowedIPs, ", "))
	if keepalive > 0 {
		b.WriteString("\nPersistentKeepalive = ")
		b.WriteString(fmt.Sprintf("%d", keepalive))
	}
	b.WriteString("\n")
	return b.String()
}
