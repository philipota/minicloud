package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func metaOf(meta any) *providerMeta {
	if m, ok := meta.(*providerMeta); ok {
		return m
	}
	return &providerMeta{}
}
func tenantOf(d *schema.ResourceData, m *providerMeta) string {
	if v, ok := d.GetOk("tenant"); ok && strings.TrimSpace(v.(string)) != "" {
		return strings.TrimSpace(v.(string))
	}
	return m.tenant
}
func importPassthrough(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	return []*schema.ResourceData{d}, nil
}

func resourceProject() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			p, err := m.client.CreateProjectInSubscription(ctx, tenantOf(d, m), d.Get("subscription").(string), d.Get("name").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(p.UID)
			_ = d.Set("uid", p.UID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			list, err := m.client.ListProjects(ctx, tenantOf(d, m))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, p := range list {
				if p.UID == d.Id() || p.Name == d.Get("name").(string) {
					d.SetId(p.UID)
					_ = d.Set("uid", p.UID)
					_ = d.Set("name", p.Name)
					if p.Subscription != "" {
						_ = d.Set("subscription", p.Subscription)
					}
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteProject(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":       {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":         {Type: schema.TypeString, Required: true, ForceNew: true},
			"subscription": {Type: schema.TypeString, Optional: true, ForceNew: true, Default: "default"},
			"uid":          {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceResourceGroup() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			g, err := m.client.CreateResourceGroup(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("name").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(g.UID)
			_ = d.Set("uid", g.UID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			list, err := m.client.ListResourceGroups(ctx, tenantOf(d, m), d.Get("project").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, g := range list {
				if g.UID == d.Id() || g.Name == d.Get("name").(string) {
					d.SetId(g.UID)
					_ = d.Set("uid", g.UID)
					_ = d.Set("name", g.Name)
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteResourceGroup(ctx, tenantOf(d, m), d.Get("project").(string), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":  {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project": {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":    {Type: schema.TypeString, Required: true, ForceNew: true},
			"uid":     {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceGeneric() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			r, op, err := putGeneric(ctx, d, m, "")
			if err != nil {
				return diag.FromErr(err)
			}
			if op.UID != "" {
				if op2, err := m.client.RunOperation(ctx, op.UID); err != nil {
					return diag.FromErr(err)
				} else if op2.Status == "Failed" {
					return diag.Errorf("opération échouée: %s", op2.Error)
				}
			}
			if loaded, err := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string)); err == nil {
				r = loaded
			}
			applyResourceState(d, r)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			r, err := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			applyResourceState(d, r)
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			replace := false
			if v, ok := d.GetOk("replace"); ok {
				replace = v.(bool)
			}
			_, op, err := putGeneric(ctx, d, m, d.Get("etag").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			_ = replace
			_ = pathUnused
			if op.UID != "" {
				if op2, err := m.client.RunOperation(ctx, op.UID); err != nil {
					return diag.FromErr(err)
				} else if op2.Status == "Failed" {
					return diag.Errorf("opération échouée: %s", op2.Error)
				}
			}
			if r, err := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string)); err == nil {
				applyResourceState(d, r)
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			op, err := m.client.DeleteResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string), d.Get("etag").(string))
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			if op.UID != "" {
				if _, err := m.client.RunOperation(ctx, op.UID); err != nil {
					return diag.FromErr(err)
				}
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group": {Type: schema.TypeString, Required: true, ForceNew: true},
			"provider_type":  {Type: schema.TypeString, Required: true, ForceNew: true},
			"type":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"plan":           {Type: schema.TypeString, Optional: true, Default: "small"},
			"spec": {Type: schema.TypeString, Required: true, ValidateFunc: func(i interface{}, k string) ([]string, []error) {
				var v any
				if err := json.Unmarshal([]byte(i.(string)), &v); err != nil {
					return nil, []error{err}
				}
				if _, ok := v.(map[string]any); !ok {
					return nil, []error{errors.New("spec doit être un objet JSON")}
				}
				return nil, nil
			}},
			"tags":               {Type: schema.TypeMap, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"location":           {Type: schema.TypeString, Optional: true, Default: "local"},
			"replace":            {Type: schema.TypeBool, Optional: true, Default: false},
			"uid":                {Type: schema.TypeString, Computed: true},
			"id_path":            {Type: schema.TypeString, Computed: true},
			"etag":               {Type: schema.TypeString, Computed: true},
			"provisioning_state": {Type: schema.TypeString, Computed: true},
			"outputs_json":       {Type: schema.TypeString, Computed: true},
			"secret_refs_json":   {Type: schema.TypeString, Computed: true},
		},
	}
}

var pathUnused = struct{}{}

func putGeneric(ctx context.Context, d *schema.ResourceData, m *providerMeta, etag string) (Resource, Operation, error) {
	specRaw := []byte(d.Get("spec").(string))
	payload := map[string]any{"spec": json.RawMessage(specRaw), "plan": d.Get("plan").(string), "location": d.Get("location").(string)}
	if tags, ok := d.GetOk("tags"); ok {
		payload["tags"] = tags
	}
	replace := false
	if v, ok := d.GetOk("replace"); ok {
		replace = v.(bool)
	}
	return m.client.PutResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string), payload, etag, replace)
}
func applyResourceState(d *schema.ResourceData, r Resource) {
	d.SetId(r.UID)
	_ = d.Set("uid", r.UID)
	_ = d.Set("id_path", r.ID)
	_ = d.Set("etag", r.ETag)
	_ = d.Set("provisioning_state", r.Status.ProvisioningState)
	raw, _ := json.Marshal(r.Outputs)
	_ = d.Set("outputs_json", string(raw))
	refs, _ := json.Marshal(r.SecretRefs)
	_ = d.Set("secret_refs_json", string(refs))
}

func resourceRoleAssignment() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			a, err := m.client.CreateRoleAssignment(ctx, tenantOf(d, m), d.Get("principal_uid").(string), d.Get("role").(string), d.Get("scope_type").(string), d.Get("scope_uid").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(a.UID)
			_ = d.Set("uid", a.UID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			list, err := m.client.ListRoleAssignments(ctx, tenantOf(d, m))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, a := range list {
				if a.UID == d.Id() {
					_ = d.Set("uid", a.UID)
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteRoleAssignment(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":        {Type: schema.TypeString, Optional: true, ForceNew: true},
			"principal_uid": {Type: schema.TypeString, Required: true, ForceNew: true},
			"role":          {Type: schema.TypeString, Required: true, ForceNew: true},
			"scope_type":    {Type: schema.TypeString, Required: true, ForceNew: true},
			"scope_uid":     {Type: schema.TypeString, Required: true, ForceNew: true},
			"uid":           {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceServicePrincipal() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			sp, err := m.client.CreateServicePrincipal(ctx, tenantOf(d, m), d.Get("name").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(sp.UID)
			_ = d.Set("uid", sp.UID)
			_ = d.Set("client_id", sp.ClientID)
			_ = d.Set("client_secret", sp.ClientSecret)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			list, err := m.client.ListServicePrincipals(ctx, tenantOf(d, m))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, sp := range list {
				if sp.UID == d.Id() {
					_ = d.Set("uid", sp.UID)
					_ = d.Set("name", sp.Name)
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteServicePrincipal(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":        {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":          {Type: schema.TypeString, Required: true, ForceNew: true},
			"uid":           {Type: schema.TypeString, Computed: true},
			"client_id":     {Type: schema.TypeString, Computed: true},
			"client_secret": {Type: schema.TypeString, Computed: true, Sensitive: true},
		},
	}
}

func resourceGroupPrincipal() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			g, err := m.client.CreateGroup(ctx, tenantOf(d, m), d.Get("name").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(g.UID)
			_ = d.Set("uid", g.UID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			list, err := m.client.ListGroups(ctx, tenantOf(d, m))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, g := range list {
				if g.UID == d.Id() || g.Name == d.Get("name").(string) {
					d.SetId(g.UID)
					_ = d.Set("uid", g.UID)
					_ = d.Set("name", g.Name)
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteGroup(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant": {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":   {Type: schema.TypeString, Required: true, ForceNew: true},
			"uid":    {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceRole() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			var perms []string
			for _, v := range d.Get("permissions").([]any) {
				perms = append(perms, v.(string))
			}
			r, err := m.client.CreateRole(ctx, d.Get("name").(string), perms)
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(r.Name)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			list, err := m.client.ListRoles(ctx)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, r := range list {
				if r.Name == d.Id() {
					_ = d.Set("name", r.Name)
					_ = d.Set("permissions", r.Permissions)
					_ = d.Set("builtin", r.BuiltIn)
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteRole(ctx, d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"name":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"permissions": {Type: schema.TypeList, Required: true, ForceNew: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"builtin":     {Type: schema.TypeBool, Computed: true},
		},
	}
}
