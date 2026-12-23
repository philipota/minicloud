package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// lockID builds the stable Terraform ID for a resource lock. Resource-scope
// locks append the resource coordinates so imports and drift detection can
// reconstruct the target unambiguously.
func lockID(project, group, name, provider, typ, resName string) string {
	if provider != "" && typ != "" && resName != "" {
		return strings.Join([]string{project, group, name, provider, typ, resName}, "/")
	}
	return strings.Join([]string{project, group, name}, "/")
}

// lockResourceUID resolves the target resource UID when the optional resource
// coordinates are set. An empty result means the lock is group-scoped.
func lockResourceUID(ctx context.Context, d *schema.ResourceData, m *providerMeta) (string, error) {
	provider := d.Get("provider_type").(string)
	typ := d.Get("type").(string)
	resName := d.Get("resource_name").(string)
	if provider == "" && typ == "" && resName == "" {
		return "", nil
	}
	if provider == "" || typ == "" || resName == "" {
		return "", fmt.Errorf("provider_type, type et resource_name doivent être définis ensemble")
	}
	return m.client.GetResourceUID(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), provider, typ, resName)
}

// resourceResourceLock manages a CanNotDelete/ReadOnly lock on a resource group
// or a single resource. Delete is idempotent; Read clears the ID when the lock
// (or its target resource) no longer exists.
func resourceResourceLock() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			resourceUID, err := lockResourceUID(ctx, d, m)
			if err != nil {
				return diag.FromErr(err)
			}
			lock, err := m.client.CreateLock(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("name").(string), d.Get("kind").(string), resourceUID)
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(lockID(d.Get("project").(string), d.Get("resource_group").(string), d.Get("name").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("resource_name").(string)))
			_ = d.Set("uid", lock.UID)
			_ = d.Set("scope_type", scopeTypeName(lock.ScopeType))
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			resourceUID, err := lockResourceUID(ctx, d, m)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			lock, err := m.client.GetLock(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("name").(string), resourceUID)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("uid", lock.UID)
			_ = d.Set("kind", lock.Kind)
			_ = d.Set("scope_type", scopeTypeName(lock.ScopeType))
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			resourceUID, err := lockResourceUID(ctx, d, m)
			if errors.Is(err, ErrNotFound) {
				// A resource-scoped lock cannot exist without its target resource;
				// never fall back to deleting a same-named group lock.
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			if err := m.client.DeleteLock(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("name").(string), resourceUID); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importResourceLockState},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group": {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"kind":           {Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validateLockKind},
			"provider_type":  {Type: schema.TypeString, Optional: true, ForceNew: true},
			"type":           {Type: schema.TypeString, Optional: true, ForceNew: true},
			"resource_name":  {Type: schema.TypeString, Optional: true, ForceNew: true},
			"uid":            {Type: schema.TypeString, Computed: true},
			"scope_type":     {Type: schema.TypeString, Computed: true},
		},
	}
}

func scopeTypeName(scopeType string) string {
	if scopeType == "resource" {
		return "resource"
	}
	return "resource_group"
}

func validateLockKind(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok || (v != "CanNotDelete" && v != "ReadOnly") {
		return nil, []error{fmt.Errorf("%s doit être CanNotDelete ou ReadOnly", k)}
	}
	return nil, nil
}

func importResourceLockState(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	switch len(parts) {
	case 3:
		_ = d.Set("project", parts[0])
		_ = d.Set("resource_group", parts[1])
		_ = d.Set("name", parts[2])
		d.SetId(lockID(parts[0], parts[1], parts[2], "", "", ""))
	case 6:
		_ = d.Set("project", parts[0])
		_ = d.Set("resource_group", parts[1])
		_ = d.Set("name", parts[2])
		_ = d.Set("provider_type", parts[3])
		_ = d.Set("type", parts[4])
		_ = d.Set("resource_name", parts[5])
		d.SetId(lockID(parts[0], parts[1], parts[2], parts[3], parts[4], parts[5]))
	default:
		return nil, fmt.Errorf("format d'import attendu: project/group/name[/provider/type/resourceName]")
	}
	return []*schema.ResourceData{d}, nil
}
