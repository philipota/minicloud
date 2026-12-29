package main

import (
	"context"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func formatTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return formatTime(*t)
}

func caInfoDataSourceSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeList,
		Computed: true,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"subject":    {Type: schema.TypeString, Computed: true},
				"issuer":     {Type: schema.TypeString, Computed: true},
				"not_before": {Type: schema.TypeString, Computed: true},
				"not_after":  {Type: schema.TypeString, Computed: true},
			},
		},
	}
}

func caInfoValue(info CAInfo) []any {
	return []any{map[string]any{
		"subject":    info.Subject,
		"issuer":     info.Issuer,
		"not_before": formatTime(info.NotBefore),
		"not_after":  formatTime(info.NotAfter),
	}}
}

// dataSourceSharedServiceAccounts exposes the tenant's automatic shared
// service accounts (chat, meet, drive, vpn, git, gotify or ntfy) without secret material.
func dataSourceSharedServiceAccounts() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			service := strings.TrimSpace(d.Get("service").(string))
			if service == "" {
				return diag.Errorf("service requis (chat, meet, drive, vpn, git, gotify ou ntfy)")
			}
			tenant := tenantOf(d, m)
			accounts, err := m.client.ListSharedServiceAccounts(ctx, tenant, service)
			if err != nil {
				return diag.FromErr(err)
			}
			items := make([]any, 0, len(accounts))
			for _, account := range accounts {
				items = append(items, map[string]any{
					"uid":            account.UID,
					"tenant_uid":     account.TenantUID,
					"principal_uid":  account.PrincipalUID,
					"service_id":     account.ServiceID,
					"external_id":    account.ExternalID,
					"status":         account.Status,
					"last_error":     account.LastError,
					"last_synced_at": formatTimePtr(account.LastSyncedAt),
					"created_at":     formatTime(account.CreatedAt),
					"updated_at":     formatTime(account.UpdatedAt),
				})
			}
			if err := d.Set("accounts", items); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("tenant", tenant)
			id := strings.Trim(strings.Join([]string{tenant, service}, "/"), "/")
			if id == "" {
				id = service
			}
			d.SetId(id)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant":  {Type: schema.TypeString, Optional: true},
			"service": {Type: schema.TypeString, Required: true},
			"accounts": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"uid":            {Type: schema.TypeString, Computed: true},
						"tenant_uid":     {Type: schema.TypeString, Computed: true},
						"principal_uid":  {Type: schema.TypeString, Computed: true},
						"service_id":     {Type: schema.TypeString, Computed: true},
						"external_id":    {Type: schema.TypeString, Computed: true},
						"status":         {Type: schema.TypeString, Computed: true},
						"last_error":     {Type: schema.TypeString, Computed: true},
						"last_synced_at": {Type: schema.TypeString, Computed: true},
						"created_at":     {Type: schema.TypeString, Computed: true},
						"updated_at":     {Type: schema.TypeString, Computed: true},
					},
				},
			},
		},
	}
}

// dataSourceMeetMeetings lists MiniCloud Meet meetings without password
// material.
func dataSourceMeetMeetings() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			meetings, err := m.client.ListSharedMeetings(ctx, tenant)
			if err != nil {
				return diag.FromErr(err)
			}
			items := make([]any, 0, len(meetings))
			for _, meeting := range meetings {
				items = append(items, map[string]any{
					"uid":                 meeting.UID,
					"tenant_uid":          meeting.TenantUID,
					"owner_principal_uid": meeting.OwnerPrincipalUID,
					"room":                meeting.Room,
					"title":               meeting.Title,
					"lobby":               meeting.Lobby,
					"has_password":        meeting.HasPassword,
					"join_url":            meeting.JoinURL,
					"expires_at":          formatTime(meeting.ExpiresAt),
					"created_at":          formatTime(meeting.CreatedAt),
				})
			}
			if err := d.Set("meetings", items); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("tenant", tenant)
			id := strings.Trim(tenant, "/")
			if id == "" {
				id = "meet-meetings"
			} else {
				id += "/meet-meetings"
			}
			d.SetId(id)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant": {Type: schema.TypeString, Optional: true},
			"meetings": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"uid":                 {Type: schema.TypeString, Computed: true},
						"tenant_uid":          {Type: schema.TypeString, Computed: true},
						"owner_principal_uid": {Type: schema.TypeString, Computed: true},
						"room":                {Type: schema.TypeString, Computed: true},
						"title":               {Type: schema.TypeString, Computed: true},
						"lobby":               {Type: schema.TypeBool, Computed: true},
						"has_password":        {Type: schema.TypeBool, Computed: true},
						"join_url":            {Type: schema.TypeString, Computed: true},
						"expires_at":          {Type: schema.TypeString, Computed: true},
						"created_at":          {Type: schema.TypeString, Computed: true},
					},
				},
			},
		},
	}
}

// dataSourcePKIStatus exposes non-secret internal CA and leaf certificate
// metadata.
func dataSourcePKIStatus() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			status, err := m.client.GetPKIStatus(ctx)
			if err != nil {
				return diag.FromErr(err)
			}
			if err := d.Set("root", caInfoValue(status.Root)); err != nil {
				return diag.FromErr(err)
			}
			if err := d.Set("intermediate", caInfoValue(status.Intermediate)); err != nil {
				return diag.FromErr(err)
			}
			leaves := make([]any, 0, len(status.Leaves))
			for _, leaf := range status.Leaves {
				leaves = append(leaves, map[string]any{
					"name":       leaf.Name,
					"subject":    leaf.Subject,
					"not_before": formatTime(leaf.NotBefore),
					"not_after":  formatTime(leaf.NotAfter),
					"dns_names":  leaf.DNSNames,
				})
			}
			if err := d.Set("leaves", leaves); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("trust_bundle", status.TrustBundle)
			d.SetId("pki-status")
			return nil
		},
		Schema: map[string]*schema.Schema{
			"root":         caInfoDataSourceSchema(),
			"intermediate": caInfoDataSourceSchema(),
			"leaves": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name":       {Type: schema.TypeString, Computed: true},
						"subject":    {Type: schema.TypeString, Computed: true},
						"not_before": {Type: schema.TypeString, Computed: true},
						"not_after":  {Type: schema.TypeString, Computed: true},
						"dns_names":  {Type: schema.TypeList, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}},
					},
				},
			},
			"trust_bundle": {Type: schema.TypeString, Computed: true},
		},
	}
}

// dataSourceHealth exposes the aggregated platform health report.
func dataSourceHealth() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			report, err := m.client.GetHealth(ctx)
			if err != nil {
				return diag.FromErr(err)
			}
			components := make([]any, 0, len(report.Components))
			for _, component := range report.Components {
				components = append(components, map[string]any{
					"name":       component.Name,
					"status":     component.Status,
					"latency_ms": component.LatencyMS,
					"message":    component.Message,
				})
			}
			if err := d.Set("components", components); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("status", report.Status)
			_ = d.Set("timestamp", formatTime(report.Timestamp))
			d.SetId("health")
			return nil
		},
		Schema: map[string]*schema.Schema{
			"status":    {Type: schema.TypeString, Computed: true},
			"timestamp": {Type: schema.TypeString, Computed: true},
			"components": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name":       {Type: schema.TypeString, Computed: true},
						"status":     {Type: schema.TypeString, Computed: true},
						"latency_ms": {Type: schema.TypeInt, Computed: true},
						"message":    {Type: schema.TypeString, Computed: true},
					},
				},
			},
		},
	}
}

// dataSourceSharedServiceAccess exposes the caller's effective shared-service
// permissions without secret material.
func dataSourceSharedServiceAccess() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			access, err := m.client.ListSharedServiceAccess(ctx, tenant)
			if err != nil {
				return diag.FromErr(err)
			}
			items := make([]any, 0, len(access.Items))
			for _, item := range access.Items {
				items = append(items, map[string]any{
					"service_id":     item.ServiceID,
					"can_use":        item.CanUse,
					"can_create":     item.CanCreate,
					"can_connect":    item.CanConnect,
					"can_manage_own": item.CanManageOwn,
				})
			}
			if err := d.Set("items", items); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("tenant", tenant)
			_ = d.Set("principal_uid", access.PrincipalUID)
			id := strings.Trim(tenant, "/")
			if id == "" {
				id = "shared-service-access"
			} else {
				id += "/shared-service-access"
			}
			d.SetId(id)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant":        {Type: schema.TypeString, Optional: true},
			"principal_uid": {Type: schema.TypeString, Computed: true},
			"items": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"service_id":     {Type: schema.TypeString, Computed: true},
						"can_use":        {Type: schema.TypeBool, Computed: true},
						"can_create":     {Type: schema.TypeBool, Computed: true},
						"can_connect":    {Type: schema.TypeBool, Computed: true},
						"can_manage_own": {Type: schema.TypeBool, Computed: true},
					},
				},
			},
		},
	}
}

// dataSourceVPNPeers lists the caller's own WireGuard peer summaries without
// private keys or configuration.
func dataSourceVPNPeers() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			peers, err := m.client.ListVPNPeers(ctx, tenant)
			if err != nil {
				return diag.FromErr(err)
			}
			items := make([]any, 0, len(peers))
			for _, peer := range peers {
				items = append(items, map[string]any{
					"id":            peer.ID,
					"tenant_uid":    peer.TenantUID,
					"principal_uid": peer.PrincipalUID,
					"public_key":    peer.PublicKey,
					"name":          peer.Name,
					"address":       peer.Address,
					"allowed_ips":   peer.AllowedIPs,
					"created_at":    formatTime(peer.CreatedAt),
					"expires_at":    formatTimePtr(peer.ExpiresAt),
				})
			}
			if err := d.Set("peers", items); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("tenant", tenant)
			id := strings.Trim(tenant, "/")
			if id == "" {
				id = "vpn-peers"
			} else {
				id += "/vpn-peers"
			}
			d.SetId(id)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant": {Type: schema.TypeString, Optional: true},
			"peers": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"id":            {Type: schema.TypeString, Computed: true},
						"tenant_uid":    {Type: schema.TypeString, Computed: true},
						"principal_uid": {Type: schema.TypeString, Computed: true},
						"public_key":    {Type: schema.TypeString, Computed: true},
						"name":          {Type: schema.TypeString, Computed: true},
						"address":       {Type: schema.TypeString, Computed: true},
						"allowed_ips":   {Type: schema.TypeList, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}},
						"created_at":    {Type: schema.TypeString, Computed: true},
						"expires_at":    {Type: schema.TypeString, Computed: true},
					},
				},
			},
		},
	}
}

// dataSourceSharedServiceConfigs lists the persisted non-secret configuration
// of every shared service for the tenant.
func dataSourceSharedServiceConfigs() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			items := make([]any, 0, 6)
			for _, service := range []string{"chat", "meet", "drive", "vpn", "gotify", "ntfy"} {
				view, err := m.client.GetSharedServiceConfig(ctx, tenant, service)
				if err != nil {
					return diag.FromErr(err)
				}
				items = append(items, map[string]any{
					"service":            service,
					"enabled":            view.Enabled,
					"auto_provision":     view.AutoProvision,
					"max_participants":   view.MaxParticipants,
					"default_quota":      view.DefaultQuota,
					"endpoint":           view.Endpoint,
					"version":            int(view.Version),
					"adapter_configured": view.AdapterConfigured,
					"runtime_configured": view.RuntimeConfigured,
				})
			}
			if err := d.Set("services", items); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("tenant", tenant)
			id := strings.Trim(tenant, "/")
			if id == "" {
				id = "shared-service-configs"
			} else {
				id += "/shared-service-configs"
			}
			d.SetId(id)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant": {Type: schema.TypeString, Optional: true},
			"services": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"service":            {Type: schema.TypeString, Computed: true},
						"enabled":            {Type: schema.TypeBool, Computed: true},
						"auto_provision":     {Type: schema.TypeBool, Computed: true},
						"max_participants":   {Type: schema.TypeInt, Computed: true},
						"default_quota":      {Type: schema.TypeInt, Computed: true},
						"endpoint":           {Type: schema.TypeString, Computed: true},
						"version":            {Type: schema.TypeInt, Computed: true},
						"adapter_configured": {Type: schema.TypeBool, Computed: true},
						"runtime_configured": {Type: schema.TypeBool, Computed: true},
					},
				},
			},
		},
	}
}
