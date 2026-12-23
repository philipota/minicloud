package main

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// resourceSubscription manages a platform subscription. The API has no update
// endpoint, so name and plan are ForceNew and the resource only reconciles
// create/read/delete. Import accepts either the subscription name or UID.
func resourceSubscription() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			sub, err := m.client.CreateSubscription(ctx, tenantOf(d, m), d.Get("name").(string), d.Get("plan").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(sub.UID)
			_ = d.Set("uid", sub.UID)
			_ = d.Set("name", sub.Name)
			_ = d.Set("plan", sub.Plan)
			_ = d.Set("state", sub.State)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			sub, err := m.client.GetSubscription(ctx, tenantOf(d, m), d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(sub.UID)
			_ = d.Set("uid", sub.UID)
			_ = d.Set("name", sub.Name)
			_ = d.Set("plan", sub.Plan)
			_ = d.Set("state", sub.State)
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteSubscription(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant": {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":   {Type: schema.TypeString, Required: true, ForceNew: true},
			"plan":   {Type: schema.TypeString, Optional: true, ForceNew: true, Default: "standard"},
			"uid":    {Type: schema.TypeString, Computed: true},
			"state":  {Type: schema.TypeString, Computed: true},
		},
	}
}
