package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// resourceResourceIdentity enables and manages the managed identity of a
// resource. No user-held bootstrap secret is exposed: the platform injects a
// pod-local sidecar that authenticates with a short-lived platform-managed
// certificate and returns short-lived tokens to the workload transparently.
func resourceResourceIdentity() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			refs := stringList(d.Get("user_assigned_identities"))
			var mi ManagedIdentity
			var err error
			if len(refs) > 0 {
				mi, err = m.client.EnableManagedIdentityWithUserAssigned(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string), refs)
			} else {
				mi, err = m.client.EnableManagedIdentity(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string))
			}
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(identityID(d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string)))
			_ = d.Set("principal_id", mi.PrincipalUID)
			_ = d.Set("client_id", mi.ClientID)
			_ = d.Set("token_endpoint", mi.TokenEndpoint)
			_ = d.Set("user_assigned_identities", userAssignedNames(mi.UserAssignedIdentities))
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if d.HasChange("user_assigned_identities") {
				mi, err := m.client.EnableManagedIdentityWithUserAssigned(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string), stringList(d.Get("user_assigned_identities")))
				if err != nil {
					return diag.FromErr(err)
				}
				_ = d.Set("principal_id", mi.PrincipalUID)
				_ = d.Set("client_id", mi.ClientID)
				_ = d.Set("token_endpoint", mi.TokenEndpoint)
				_ = d.Set("user_assigned_identities", userAssignedNames(mi.UserAssignedIdentities))
			}
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			mi, err := m.client.GetManagedIdentity(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("principal_id", mi.PrincipalUID)
			_ = d.Set("client_id", mi.ClientID)
			_ = d.Set("token_endpoint", mi.TokenEndpoint)
			_ = d.Set("user_assigned_identities", userAssignedNames(mi.UserAssignedIdentities))
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteManagedIdentity(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importResourceIdentityState},
		Schema: map[string]*schema.Schema{
			"tenant":                   {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":                  {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"provider_type":            {Type: schema.TypeString, Required: true, ForceNew: true},
			"type":                     {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":                     {Type: schema.TypeString, Required: true, ForceNew: true},
			"user_assigned_identities": {Type: schema.TypeList, Optional: true, MaxItems: 1, Elem: &schema.Schema{Type: schema.TypeString}, Description: "Attached user-assigned managed identity name/UID (one identity per resource pod)"},
			"principal_id":             {Type: schema.TypeString, Computed: true},
			"client_id":                {Type: schema.TypeString, Computed: true},
			"token_endpoint":           {Type: schema.TypeString, Computed: true},
		},
	}
}

func identityID(project, group, provider, typ, name string) string {
	return strings.Join([]string{project, group, provider, typ, name}, "/")
}

func importResourceIdentityState(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 5 {
		return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name")
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name")
		}
	}
	_ = d.Set("project", parts[0])
	_ = d.Set("resource_group", parts[1])
	_ = d.Set("provider_type", parts[2])
	_ = d.Set("type", parts[3])
	_ = d.Set("name", parts[4])
	d.SetId(identityID(parts[0], parts[1], parts[2], parts[3], parts[4]))
	return []*schema.ResourceData{d}, nil
}

func userAssignedNames(items []UserAssignedIdentity) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.Name != "" {
			out = append(out, item.Name)
		} else {
			out = append(out, item.ClientID)
		}
	}
	return out
}
