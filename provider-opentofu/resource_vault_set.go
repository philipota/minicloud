package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// toStringMap converts a Terraform TypeMap value into map[string]string.
func toStringMap(v any) map[string]string {
	out := map[string]string{}
	switch raw := v.(type) {
	case map[string]string:
		for k, val := range raw {
			out[k] = val
		}
	case map[string]any:
		for k, val := range raw {
			if s, ok := val.(string); ok {
				out[k] = s
			}
		}
	}
	return out
}

// conflictDiagnostic maps an optimistic-concurrency conflict (409) to an
// actionable diagnostic telling the operator to refresh state before retrying.
func conflictDiagnostic(err error, subject string) diag.Diagnostics {
	if errors.Is(err, ErrConflict) {
		return diag.Diagnostics{{
			Severity: diag.Error,
			Summary:  subject + " version conflict",
			Detail:   fmt.Sprintf("The remote object changed since it was read; refresh state (tofu refresh / terraform refresh) and retry: %v", err),
		}}
	}
	return diag.FromErr(err)
}

// resourceVaultSet manages a versioned encrypted vault set. Entries are
// write-only: Read fetches metadata only and never reveals entry values.
func resourceVaultSet() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			set, err := m.client.CreateVaultSet(ctx, tenantOf(d, m), d.Get("name").(string), toStringMap(d.Get("entries")))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(set.UID)
			_ = d.Set("uid", set.UID)
			if set.Name != "" {
				_ = d.Set("name", set.Name)
			}
			_ = d.Set("version", set.Version)
			_ = d.Set("key_version", set.KeyVersion)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			set, err := m.client.GetVaultSet(ctx, tenantOf(d, m), d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(set.UID)
			_ = d.Set("uid", set.UID)
			_ = d.Set("name", set.Name)
			_ = d.Set("version", set.Version)
			_ = d.Set("key_version", set.KeyVersion)
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if d.HasChange("name") || d.HasChange("entries") {
				version := d.Get("version").(int)
				if version <= 0 {
					return diag.Errorf("vault set version unknown; refresh state before updating")
				}
				set, err := m.client.UpdateVaultSet(ctx, tenantOf(d, m), d.Id(), d.Get("name").(string), toStringMap(d.Get("entries")), version)
				if err != nil {
					return conflictDiagnostic(err, "vault set")
				}
				_ = d.Set("uid", set.UID)
				_ = d.Set("name", set.Name)
				_ = d.Set("version", set.Version)
				_ = d.Set("key_version", set.KeyVersion)
			}
			if d.HasChange("rotation_token") {
				version := d.Get("version").(int)
				if version <= 0 {
					return diag.Errorf("vault set version unknown; refresh state before rotating")
				}
				set, err := m.client.RotateVaultSet(ctx, tenantOf(d, m), d.Id(), version)
				if err != nil {
					return conflictDiagnostic(err, "vault set")
				}
				_ = d.Set("uid", set.UID)
				_ = d.Set("version", set.Version)
				_ = d.Set("key_version", set.KeyVersion)
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			version := d.Get("version").(int)
			if version <= 0 {
				return diag.Errorf("vault set version unknown; refresh state before deleting")
			}
			if err := m.client.DeleteVaultSet(ctx, tenantOf(d, m), d.Id(), version); err != nil && !errors.Is(err, ErrNotFound) {
				return conflictDiagnostic(err, "vault set")
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":           {Type: schema.TypeString, Required: true},
			"entries":        {Type: schema.TypeMap, Required: true, Sensitive: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"rotation_token": {Type: schema.TypeString, Optional: true, Description: "Arbitrary value; changing it rotates the vault set key"},
			"uid":            {Type: schema.TypeString, Computed: true},
			"version":        {Type: schema.TypeInt, Computed: true},
			"key_version":    {Type: schema.TypeInt, Computed: true},
		},
	}
}
