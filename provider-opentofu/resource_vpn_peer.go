package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func applyVPNPeerSummary(d *schema.ResourceData, peer VPNPeerSummary) {
	d.SetId(peer.ID)
	_ = d.Set("peer_id", peer.ID)
	_ = d.Set("tenant_uid", peer.TenantUID)
	_ = d.Set("principal_uid", peer.PrincipalUID)
	_ = d.Set("public_key", peer.PublicKey)
	_ = d.Set("address", peer.Address)
	_ = d.Set("allowed_ips", peer.AllowedIPs)
	_ = d.Set("created_at", formatTime(peer.CreatedAt))
	if peer.ExpiresAt != nil {
		_ = d.Set("peer_expires_at", formatTime(*peer.ExpiresAt))
	} else {
		_ = d.Set("peer_expires_at", "")
	}
	if peer.Name != "" {
		_ = d.Set("name", peer.Name)
	}
}

// resourceVPNPeer manages one personal WireGuard peer. Create returns the
// sensitive config/private key once; Read refreshes only non-sensitive
// metadata from the owner-scoped list. Destroy revokes the peer.
func resourceVPNPeer() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			var expiresAt *time.Time
			if raw := strings.TrimSpace(d.Get("expires_at").(string)); raw != "" {
				parsed, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					return diag.Errorf("expires_at doit être au format RFC3339")
				}
				expiresAt = &parsed
			}
			access, err := m.client.CreateVPNPeer(ctx, tenantOf(d, m), strings.TrimSpace(d.Get("name").(string)), expiresAt)
			if err != nil {
				return diag.FromErr(err)
			}
			applyVPNPeerSummary(d, access.VPNPeerSummary)
			_ = d.Set("config", access.Config)
			_ = d.Set("private_key", access.PrivateKey)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			peers, err := m.client.ListVPNPeers(ctx, tenantOf(d, m))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, peer := range peers {
				if peer.ID == d.Id() {
					applyVPNPeerSummary(d, peer)
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.RevokeVPNPeer(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":          {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":            {Type: schema.TypeString, Optional: true, ForceNew: true},
			"expires_at":      {Type: schema.TypeString, Optional: true, ForceNew: true, Description: "Optional RFC3339 expiration"},
			"peer_id":         {Type: schema.TypeString, Computed: true},
			"tenant_uid":      {Type: schema.TypeString, Computed: true},
			"principal_uid":   {Type: schema.TypeString, Computed: true},
			"public_key":      {Type: schema.TypeString, Computed: true},
			"address":         {Type: schema.TypeString, Computed: true},
			"allowed_ips":     {Type: schema.TypeList, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"created_at":      {Type: schema.TypeString, Computed: true},
			"peer_expires_at": {Type: schema.TypeString, Computed: true},
			"config":          {Type: schema.TypeString, Computed: true, Sensitive: true, Description: "Personal WireGuard configuration returned at creation"},
			"private_key":     {Type: schema.TypeString, Computed: true, Sensitive: true, Description: "Personal WireGuard private key returned at creation"},
		},
	}
}
