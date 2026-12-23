package main

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// VPNPeerSummary mirrors a WireGuard peer without private key or config.
type VPNPeerSummary struct {
	ID           string     `json:"id"`
	TenantUID    string     `json:"tenantUid,omitempty"`
	PrincipalUID string     `json:"principalUid,omitempty"`
	PublicKey    string     `json:"publicKey,omitempty"`
	Name         string     `json:"name,omitempty"`
	Address      string     `json:"address,omitempty"`
	AllowedIPs   []string   `json:"allowedIPs,omitempty"`
	CreatedAt    time.Time  `json:"createdAt,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
}

// VPNPeerAccess includes the one-time personal WireGuard configuration. The
// config and private key are sensitive and must not be logged.
type VPNPeerAccess struct {
	VPNPeerSummary
	Config     string `json:"config"`
	PrivateKey string `json:"privateKey"`
}

func vpnPeersPath(tenant string) string {
	return "/api/v1/tenants/" + url.PathEscape(tenant) + "/shared-services/vpn/peers"
}

// ListVPNPeers lists the caller's own WireGuard peers.
func (c *Client) ListVPNPeers(ctx context.Context, tenant string) ([]VPNPeerSummary, error) {
	var out struct {
		Items []VPNPeerSummary `json:"items"`
	}
	_, _, err := c.do(ctx, http.MethodGet, vpnPeersPath(tenant), nil, nil, &out)
	return out.Items, err
}

// CreateVPNPeer creates a personal peer and returns its one-time config.
func (c *Client) CreateVPNPeer(ctx context.Context, tenant, name string, expiresAt *time.Time) (VPNPeerAccess, error) {
	var out VPNPeerAccess
	body := map[string]any{}
	if name != "" {
		body["name"] = name
	}
	if expiresAt != nil {
		body["expiresAt"] = expiresAt.UTC().Format(time.RFC3339)
	}
	_, _, err := c.do(ctx, http.MethodPost, vpnPeersPath(tenant), body, nil, &out)
	return out, err
}

// GetVPNPeerConfig retrieves the cached WireGuard config for one own peer.
func (c *Client) GetVPNPeerConfig(ctx context.Context, tenant, peerID string) (VPNPeerAccess, error) {
	var out VPNPeerAccess
	_, _, err := c.do(ctx, http.MethodGet, vpnPeersPath(tenant)+"/"+url.PathEscape(peerID)+"/config", nil, nil, &out)
	return out, err
}

// RevokeVPNPeer revokes one own peer.
func (c *Client) RevokeVPNPeer(ctx context.Context, tenant, peerID string) error {
	_, _, err := c.do(ctx, http.MethodDelete, vpnPeersPath(tenant)+"/"+url.PathEscape(peerID), nil, nil, nil)
	return err
}
