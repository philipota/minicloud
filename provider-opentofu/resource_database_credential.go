package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func databaseCredentialImportID(project, group, provider, typ, name, leaseUID string) string {
	return strings.Join([]string{project, group, provider, typ, name, leaseUID}, "/")
}

func importDatabaseCredentialState(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 6 {
		return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name/lease_uid")
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name/lease_uid")
		}
	}
	_ = d.Set("project", parts[0])
	_ = d.Set("resource_group", parts[1])
	_ = d.Set("provider_type", parts[2])
	_ = d.Set("type", parts[3])
	_ = d.Set("name", parts[4])
	d.SetId(parts[5])
	return []*schema.ResourceData{d}, nil
}

func applyCredentialLeaseState(d *schema.ResourceData, lease CredentialLease) {
	d.SetId(lease.UID)
	_ = d.Set("uid", lease.UID)
	_ = d.Set("tenant_uid", lease.TenantUID)
	_ = d.Set("resource_uid", lease.ResourceUID)
	_ = d.Set("username", lease.Username)
	_ = d.Set("secret_ref", lease.SecretRef)
	_ = d.Set("status", lease.Status)
	_ = d.Set("expires_at", formatTime(lease.ExpiresAt))
	_ = d.Set("created_at", formatTime(lease.CreatedAt))
	_ = d.Set("updated_at", formatTime(lease.UpdatedAt))
}

// resourceDatabaseCredential manages a short-lived database credential lease.
// The plaintext password is sensitive and returned only at creation; Read
// never reveals it and refreshes metadata from the list endpoint. Destroy
// revokes the lease (idempotent).
func resourceDatabaseCredential() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			issued, err := m.client.IssueDatabaseCredential(
				ctx,
				tenantOf(d, m),
				d.Get("project").(string),
				d.Get("resource_group").(string),
				d.Get("provider_type").(string),
				d.Get("type").(string),
				d.Get("name").(string),
				strings.TrimSpace(d.Get("user").(string)),
				d.Get("ttl_seconds").(int),
			)
			if err != nil {
				return diag.FromErr(err)
			}
			applyCredentialLeaseState(d, issued.Lease)
			_ = d.Set("user", issued.Lease.Username)
			_ = d.Set("password", issued.Password)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			leases, err := m.client.ListDatabaseCredentials(
				ctx,
				tenantOf(d, m),
				d.Get("project").(string),
				d.Get("resource_group").(string),
				d.Get("provider_type").(string),
				d.Get("type").(string),
				d.Get("name").(string),
			)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, lease := range leases {
				if lease.UID != d.Id() {
					continue
				}
				if lease.Status == "revoked" {
					d.SetId("")
					return nil
				}
				applyCredentialLeaseState(d, lease)
				_ = d.Set("user", lease.Username)
				return nil
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			err := m.client.RevokeDatabaseCredential(
				ctx,
				tenantOf(d, m),
				d.Get("project").(string),
				d.Get("resource_group").(string),
				d.Get("provider_type").(string),
				d.Get("type").(string),
				d.Get("name").(string),
				d.Id(),
			)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importDatabaseCredentialState},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group": {Type: schema.TypeString, Required: true, ForceNew: true},
			"provider_type":  {Type: schema.TypeString, Required: true, ForceNew: true},
			"type":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"user":           {Type: schema.TypeString, Required: true, ForceNew: true, Description: "Database username for the lease"},
			"ttl_seconds":    {Type: schema.TypeInt, Optional: true, Default: 3600, ForceNew: true, Description: "Lease lifetime in seconds (30 to 86400)"},
			"password":       {Type: schema.TypeString, Computed: true, Sensitive: true, Description: "One-time plaintext password returned at creation; never refreshed"},
			"uid":            {Type: schema.TypeString, Computed: true},
			"tenant_uid":     {Type: schema.TypeString, Computed: true},
			"resource_uid":   {Type: schema.TypeString, Computed: true},
			"username":       {Type: schema.TypeString, Computed: true},
			"secret_ref":     {Type: schema.TypeString, Computed: true},
			"status":         {Type: schema.TypeString, Computed: true},
			"expires_at":     {Type: schema.TypeString, Computed: true},
			"created_at":     {Type: schema.TypeString, Computed: true},
			"updated_at":     {Type: schema.TypeString, Computed: true},
		},
	}
}
