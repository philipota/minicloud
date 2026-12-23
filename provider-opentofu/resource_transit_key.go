package main

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// resourceTransitKey manages a tenant transit encryption key. Rotations are
// triggered by changing rotation_token or min_encryption_version and use the
// current latest_version as the If-Match precondition.
func resourceTransitKey() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			key, err := m.client.CreateTransitKey(ctx, tenantOf(d, m), d.Get("name").(string), d.Get("type").(string), d.Get("derived").(bool), d.Get("convergent").(bool))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(key.Name)
			_ = d.Set("name", key.Name)
			if key.Type != "" {
				_ = d.Set("type", key.Type)
			}
			_ = d.Set("derived", key.Derived)
			_ = d.Set("convergent", key.Convergent)
			_ = d.Set("latest_version", key.LatestVersion)
			if key.MinEncryptionVersion > 0 {
				_ = d.Set("min_encryption_version", key.MinEncryptionVersion)
			}
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			key, err := m.client.GetTransitKey(ctx, tenantOf(d, m), d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(key.Name)
			_ = d.Set("name", key.Name)
			_ = d.Set("type", key.Type)
			_ = d.Set("derived", key.Derived)
			_ = d.Set("convergent", key.Convergent)
			_ = d.Set("latest_version", key.LatestVersion)
			_ = d.Set("min_encryption_version", key.MinEncryptionVersion)
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if !d.HasChange("rotation_token") && !d.HasChange("min_encryption_version") {
				return nil
			}
			version := d.Get("latest_version").(int)
			if version <= 0 {
				return diag.Errorf("transit key latest_version unknown; refresh state before rotating")
			}
			key, err := m.client.RotateTransitKey(ctx, tenantOf(d, m), d.Id(), d.Get("min_encryption_version").(int), version)
			if err != nil {
				return conflictDiagnostic(err, "transit key")
			}
			_ = d.Set("latest_version", key.LatestVersion)
			_ = d.Set("min_encryption_version", key.MinEncryptionVersion)
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteTransitKey(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":                 {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":                   {Type: schema.TypeString, Required: true, ForceNew: true},
			"type":                   {Type: schema.TypeString, Optional: true, ForceNew: true, Default: "aes256-gcm96"},
			"derived":                {Type: schema.TypeBool, Optional: true, ForceNew: true, Default: false},
			"convergent":             {Type: schema.TypeBool, Optional: true, ForceNew: true, Default: false},
			"min_encryption_version": {Type: schema.TypeInt, Optional: true, Computed: true},
			"rotation_token":         {Type: schema.TypeString, Optional: true, Description: "Arbitrary value; changing it rotates the transit key"},
			"latest_version":         {Type: schema.TypeInt, Computed: true},
		},
	}
}
