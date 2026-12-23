package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// rotateTransitKey performs one or more rotations until the requested minimum
// encryption version is applied (when applyMin is true), or a single rotation
// when only rotation_token changed.
func rotateTransitKey(ctx context.Context, c *Client, tenant, name string, latest int, desiredMin int, applyMin bool) (TransitKey, error) {
	for {
		sendMin := 0
		if applyMin && latest+1 >= desiredMin {
			sendMin = desiredMin
		}
		before := latest
		key, err := c.RotateTransitKey(ctx, tenant, name, sendMin, latest)
		if err != nil {
			return TransitKey{}, err
		}
		if key.LatestVersion <= before {
			return TransitKey{}, fmt.Errorf("transit key rotation did not advance latest_version")
		}
		if !applyMin || desiredMin <= 0 || key.MinEncryptionVersion >= desiredMin {
			return key, nil
		}
		if sendMin == desiredMin && key.MinEncryptionVersion < desiredMin {
			return TransitKey{}, fmt.Errorf("transit key min_encryption_version not applied (got %d, want %d)", key.MinEncryptionVersion, desiredMin)
		}
		latest = key.LatestVersion
	}
}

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
			tenant := tenantOf(d, m)
			desiredMin := d.Get("min_encryption_version").(int)
			key, err := m.client.CreateTransitKey(ctx, tenant, d.Get("name").(string), d.Get("type").(string), d.Get("derived").(bool), d.Get("convergent").(bool))
			if err != nil {
				return diag.FromErr(err)
			}
			if desiredMin > 0 && key.MinEncryptionVersion < desiredMin {
				key, err = rotateTransitKey(ctx, m.client, tenant, key.Name, key.LatestVersion, desiredMin, true)
				if err != nil {
					d.SetId(key.Name)
					return diag.FromErr(err)
				}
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
			tokenChanged := d.HasChange("rotation_token")
			minChanged := d.HasChange("min_encryption_version")
			if !tokenChanged && !minChanged {
				return nil
			}
			version := d.Get("latest_version").(int)
			if version <= 0 {
				return diag.Errorf("transit key latest_version unknown; refresh state before rotating")
			}
			var key TransitKey
			var err error
			if minChanged {
				key, err = rotateTransitKey(ctx, m.client, tenantOf(d, m), d.Id(), version, d.Get("min_encryption_version").(int), true)
			} else {
				key, err = rotateTransitKey(ctx, m.client, tenantOf(d, m), d.Id(), version, 0, false)
			}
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
