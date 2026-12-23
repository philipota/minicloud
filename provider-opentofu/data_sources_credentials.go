package main

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// dataSourceDatabaseCredentials lists credential leases for a database
// resource. It never returns password material.
func dataSourceDatabaseCredentials() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			resourceUID := strings.TrimSpace(d.Get("resource_uid").(string))
			project := strings.TrimSpace(d.Get("project").(string))
			group := strings.TrimSpace(d.Get("resource_group").(string))
			provider := strings.TrimSpace(d.Get("provider_type").(string))
			typ := strings.TrimSpace(d.Get("type").(string))
			name := strings.TrimSpace(d.Get("name").(string))
			if resourceUID != "" {
				res, err := m.client.GetResourceByUID(ctx, tenant, resourceUID)
				if err != nil {
					return diag.FromErr(err)
				}
				project, group = res.Project, res.ResourceGroup
				provider, typ, name = res.Provider, res.Type, res.Name
				if resourceUID == "" {
					resourceUID = res.UID
				}
			} else {
				for _, field := range []struct {
					name  string
					value string
				}{
					{"project", project}, {"resource_group", group}, {"provider_type", provider},
					{"type", typ}, {"name", name},
				} {
					if field.value == "" {
						return diag.Errorf("resource_uid ou coordonnées complètes requis (champ manquant: %s)", field.name)
					}
				}
			}
			leases, err := m.client.ListDatabaseCredentials(ctx, tenant, project, group, provider, typ, name)
			if err != nil {
				return diag.FromErr(err)
			}
			items := make([]any, 0, len(leases))
			for _, lease := range leases {
				if resourceUID == "" && lease.ResourceUID != "" {
					resourceUID = lease.ResourceUID
				}
				items = append(items, map[string]any{
					"uid":          lease.UID,
					"tenant_uid":   lease.TenantUID,
					"resource_uid": lease.ResourceUID,
					"username":     lease.Username,
					"secret_ref":   lease.SecretRef,
					"status":       lease.Status,
					"expires_at":   formatTime(lease.ExpiresAt),
					"created_at":   formatTime(lease.CreatedAt),
					"updated_at":   formatTime(lease.UpdatedAt),
				})
			}
			if err := d.Set("credentials", items); err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("tenant", tenant)
			_ = d.Set("project", project)
			_ = d.Set("resource_group", group)
			_ = d.Set("provider_type", provider)
			_ = d.Set("type", typ)
			_ = d.Set("name", name)
			_ = d.Set("resource_uid", resourceUID)
			id := strings.Join([]string{tenant, project, group, provider, typ, name}, "/")
			if resourceUID != "" {
				id = strings.Join([]string{tenant, resourceUID}, "/")
			}
			if strings.Trim(id, "/") == "" {
				id = "database-credentials"
			}
			d.SetId(id)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true},
			"resource_uid":   {Type: schema.TypeString, Optional: true, Computed: true},
			"project":        {Type: schema.TypeString, Optional: true, Computed: true},
			"resource_group": {Type: schema.TypeString, Optional: true, Computed: true},
			"provider_type":  {Type: schema.TypeString, Optional: true, Computed: true},
			"type":           {Type: schema.TypeString, Optional: true, Computed: true},
			"name":           {Type: schema.TypeString, Optional: true, Computed: true},
			"credentials": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"uid":          {Type: schema.TypeString, Computed: true},
						"tenant_uid":   {Type: schema.TypeString, Computed: true},
						"resource_uid": {Type: schema.TypeString, Computed: true},
						"username":     {Type: schema.TypeString, Computed: true},
						"secret_ref":   {Type: schema.TypeString, Computed: true},
						"status":       {Type: schema.TypeString, Computed: true},
						"expires_at":   {Type: schema.TypeString, Computed: true},
						"created_at":   {Type: schema.TypeString, Computed: true},
						"updated_at":   {Type: schema.TypeString, Computed: true},
					},
				},
			},
		},
	}
}
