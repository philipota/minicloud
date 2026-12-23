package main

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// resourceUser manages a local directory user. The password is write-only:
// Read never populates it from the API, so the configured value (or an empty
// value after import) stays untouched in state.
func resourceUser() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			wantDisabled := d.Get("disabled").(bool)
			created, err := m.client.CreateUser(ctx, tenantOf(d, m), d.Get("name").(string), d.Get("email").(string), d.Get("password").(string), nil)
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(created.UID)
			_ = d.Set("uid", created.UID)
			if created.Name != "" {
				_ = d.Set("name", created.Name)
			}
			if created.Email != "" {
				_ = d.Set("email", created.Email)
			}
			if created.Disabled != wantDisabled {
				disabled := wantDisabled
				updated, err := m.client.UpdateUser(ctx, tenantOf(d, m), created.UID, UserUpdate{Disabled: &disabled})
				if err != nil {
					return diag.FromErr(err)
				}
				_ = d.Set("disabled", updated.Disabled)
			} else {
				_ = d.Set("disabled", created.Disabled)
			}
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			user, err := m.client.GetUser(ctx, tenantOf(d, m), d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("uid", user.UID)
			_ = d.Set("name", user.Name)
			_ = d.Set("email", user.Email)
			_ = d.Set("disabled", user.Disabled)
			// Never set password: the API does not return it and doing so
			// would leak or clobber the write-only credential in state.
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			var patch UserUpdate
			profileChanged := false
			if d.HasChange("name") {
				v := d.Get("name").(string)
				patch.Name = &v
				profileChanged = true
			}
			if d.HasChange("email") {
				v := d.Get("email").(string)
				patch.Email = &v
				profileChanged = true
			}
			if d.HasChange("disabled") {
				v := d.Get("disabled").(bool)
				patch.Disabled = &v
				profileChanged = true
			}
			if profileChanged {
				updated, err := m.client.UpdateUser(ctx, tenantOf(d, m), d.Id(), patch)
				if err != nil {
					return diag.FromErr(err)
				}
				if updated.UID != "" {
					_ = d.Set("uid", updated.UID)
				}
				if updated.Name != "" {
					_ = d.Set("name", updated.Name)
				}
				if updated.Email != "" {
					_ = d.Set("email", updated.Email)
				}
				_ = d.Set("disabled", updated.Disabled)
			}
			if d.HasChange("password") {
				password := d.Get("password").(string)
				if password != "" {
					if err := m.client.SetUserPassword(ctx, tenantOf(d, m), d.Id(), password); err != nil {
						return diag.FromErr(err)
					}
				}
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteUser(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":   {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":     {Type: schema.TypeString, Required: true},
			"email":    {Type: schema.TypeString, Required: true},
			"password": {Type: schema.TypeString, Required: true, Sensitive: true},
			"disabled": {Type: schema.TypeBool, Optional: true, Default: false},
			"uid":      {Type: schema.TypeString, Computed: true},
		},
	}
}
