package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// dataSourceResource looks up a resource by its UID or by coordinates and
// returns its non-secret state: uid, etag, spec, outputs, secret refs and
// provisioning status.
func dataSourceResource() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			var r Resource
			var err error
			if uid := d.Get("uid").(string); uid != "" {
				r, err = m.client.GetResourceByUID(ctx, tenantOf(d, m), uid)
			} else {
				for _, key := range []string{"project", "resource_group", "provider_type", "type", "name"} {
					if strings.TrimSpace(d.Get(key).(string)) == "" {
						return diag.Errorf("uid ou coordonnées complètes requis (champ manquant: %s)", key)
					}
				}
				r, err = m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string))
			}
			if err != nil {
				return diag.FromErr(err)
			}
			applyResourceDataSourceState(d, r)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant":             {Type: schema.TypeString, Optional: true},
			"uid":                {Type: schema.TypeString, Optional: true, Computed: true},
			"project":            {Type: schema.TypeString, Optional: true},
			"resource_group":     {Type: schema.TypeString, Optional: true},
			"provider_type":      {Type: schema.TypeString, Optional: true},
			"type":               {Type: schema.TypeString, Optional: true},
			"name":               {Type: schema.TypeString, Optional: true, Computed: true},
			"id_path":            {Type: schema.TypeString, Computed: true},
			"plan":               {Type: schema.TypeString, Computed: true},
			"etag":               {Type: schema.TypeString, Computed: true},
			"spec":               {Type: schema.TypeString, Computed: true},
			"outputs_json":       {Type: schema.TypeString, Computed: true},
			"secret_refs_json":   {Type: schema.TypeString, Computed: true},
			"provisioning_state": {Type: schema.TypeString, Computed: true},
			"health":             {Type: schema.TypeString, Computed: true},
		},
	}
}

func applyResourceDataSourceState(d *schema.ResourceData, r Resource) {
	d.SetId(r.UID)
	_ = d.Set("uid", r.UID)
	_ = d.Set("name", r.Name)
	_ = d.Set("id_path", r.ID)
	_ = d.Set("plan", r.Plan)
	_ = d.Set("etag", r.ETag)
	_ = d.Set("spec", string(r.Spec))
	outputs, _ := json.Marshal(r.Outputs)
	_ = d.Set("outputs_json", string(outputs))
	refs, _ := json.Marshal(r.SecretRefs)
	_ = d.Set("secret_refs_json", string(refs))
	_ = d.Set("provisioning_state", r.Status.ProvisioningState)
	_ = d.Set("health", r.Status.Health)
}

// dataSourceResourceSecret reveals a named resource secret. The value is
// sensitive and never appears in a non-sensitive attribute or error.
func dataSourceResourceSecret() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			secret := d.Get("secret").(string)
			value, err := m.client.RevealSecret(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string), secret)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					return diag.Errorf("secret introuvable: %s", secret)
				}
				return diag.FromErr(err)
			}
			_ = d.Set("value", value)
			d.SetId(fmt.Sprintf("%s/%s/%s/%s/%s/%s", d.Get("project"), d.Get("resource_group"), d.Get("provider_type"), d.Get("type"), d.Get("name"), secret))
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true},
			"project":        {Type: schema.TypeString, Required: true},
			"resource_group": {Type: schema.TypeString, Required: true},
			"provider_type":  {Type: schema.TypeString, Required: true},
			"type":           {Type: schema.TypeString, Required: true},
			"name":           {Type: schema.TypeString, Required: true},
			"secret":         {Type: schema.TypeString, Required: true},
			"value":          {Type: schema.TypeString, Computed: true, Sensitive: true},
		},
	}
}

// dataSourceCatalog lists the platform catalog of resource types, optionally
// filtered by provider. The top-level filter attribute is named provider_type
// because `provider` is reserved by the Terraform SDK at the data source root.
func dataSourceCatalog() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			items, err := m.client.ListCatalog(ctx)
			if err != nil {
				return diag.FromErr(err)
			}
			provider := d.Get("provider_type").(string)
			types := make([]any, 0, len(items))
			for _, item := range items {
				if provider != "" && item.Provider != provider {
					continue
				}
				types = append(types, map[string]any{
					"provider":    item.Provider,
					"kind":        item.Kind,
					"name":        item.Name,
					"description": item.Description,
				})
			}
			if err := d.Set("types", types); err != nil {
				return diag.FromErr(err)
			}
			id := provider
			if id == "" {
				id = "catalog"
			}
			d.SetId(id)
			return nil
		},
		Schema: map[string]*schema.Schema{
			"provider_type": {Type: schema.TypeString, Optional: true},
			"types": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"provider":    {Type: schema.TypeString, Computed: true},
						"kind":        {Type: schema.TypeString, Computed: true},
						"name":        {Type: schema.TypeString, Computed: true},
						"description": {Type: schema.TypeString, Computed: true},
					},
				},
			},
		},
	}
}
