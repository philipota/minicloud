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
			if p.Name != "" {
				_ = d.Set("name", p.Name)
			}
			if p.Subscription != "" {
				_ = d.Set("subscription", p.Subscription)
			}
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
			name := strings.TrimSpace(d.Get("name").(string))
			for _, p := range list {
				if p.UID == d.Id() || (name != "" && p.Name == name) || (name == "" && p.Name == d.Id()) {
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

func setResourceGroupState(d *schema.ResourceData, project string, g ResourceGroup) {
	if g.UID != "" {
		d.SetId(g.UID)
		_ = d.Set("uid", g.UID)
	}
	if g.Name != "" {
		_ = d.Set("name", g.Name)
	}
	if project = strings.TrimSpace(project); project != "" {
		_ = d.Set("project", project)
	}
}

func importResourceGroupState(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	raw := strings.TrimSpace(d.Id())
	if raw == "" {
		return nil, fmt.Errorf("identifiant d'import requis")
	}
	if !strings.Contains(raw, "/") {
		// UID import: keep the canonical UID in state; Read resolves the project.
		return []*schema.ResourceData{d}, nil
	}
	parts := strings.Split(raw, "/")
	if len(parts) != 2 {
		return nil, fmt.Errorf("format d'import attendu: projet/groupe ou UID")
	}
	project, name := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if project == "" || name == "" {
		return nil, fmt.Errorf("format d'import attendu: projet/groupe ou UID")
	}
	m := metaOf(meta)
	if m.client == nil {
		return nil, fmt.Errorf("client API requis pour l'import")
	}
	groups, err := m.client.ListResourceGroups(ctx, tenantOf(d, m), project)
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if g.Name == name || g.UID == name {
			setResourceGroupState(d, project, g)
			return []*schema.ResourceData{d}, nil
		}
	}
	return nil, fmt.Errorf("groupe de ressources introuvable: %s/%s", project, name)
}

func resourceResourceGroup() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			project := d.Get("project").(string)
			g, err := m.client.CreateResourceGroup(ctx, tenantOf(d, m), project, d.Get("name").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			if g.UID != "" {
				d.SetId(g.UID)
				_ = d.Set("uid", g.UID)
			}
			if g.Name != "" {
				_ = d.Set("name", g.Name)
			}
			if project != "" {
				_ = d.Set("project", project)
			}
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			project := strings.TrimSpace(d.Get("project").(string))
			name := strings.TrimSpace(d.Get("name").(string))
			if project == "" {
				// UID import without coordinates: locate the group across projects.
				projects, err := m.client.ListProjects(ctx, tenant)
				if errors.Is(err, ErrNotFound) {
					d.SetId("")
					return nil
				}
				if err != nil {
					return diag.FromErr(err)
				}
				for _, p := range projects {
					groups, err := m.client.ListResourceGroups(ctx, tenant, p.Name)
					if errors.Is(err, ErrNotFound) {
						continue
					}
					if err != nil {
						return diag.FromErr(err)
					}
					for _, g := range groups {
						if g.UID == d.Id() || (name != "" && g.Name == name) {
							setResourceGroupState(d, p.Name, g)
							return nil
						}
					}
				}
				d.SetId("")
				return nil
			}
			list, err := m.client.ListResourceGroups(ctx, tenant, project)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			for _, g := range list {
				if g.UID == d.Id() || (name != "" && g.Name == name) {
					setResourceGroupState(d, project, g)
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
		Importer: &schema.ResourceImporter{StateContext: importResourceGroupState},
		Schema: map[string]*schema.Schema{
			"tenant":  {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project": {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":    {Type: schema.TypeString, Required: true, ForceNew: true},
			"uid":     {Type: schema.TypeString, Computed: true},
		},
	}
}

func isFailedOperationStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "canceled", "cancelled":
		return true
	default:
		return false
	}
}

func operationFailure(op Operation) error {
	if !isFailedOperationStatus(op.Status) {
		return nil
	}
	if strings.TrimSpace(op.Error) != "" {
		return fmt.Errorf("opération échouée: %s", op.Error)
	}
	return fmt.Errorf("opération échouée")
}

func runResourceOperation(ctx context.Context, c *Client, op Operation) error {
	if err := operationFailure(op); err != nil {
		return err
	}
	if op.UID != "" {
		next, err := c.RunOperation(ctx, op.UID)
		if err != nil {
			return err
		}
		op = next
	}
	return operationFailure(op)
}

func parseGenericResourceImportID(id string) (tenant, project, group, provider, typ, name string, composite bool, err error) {
	raw := strings.TrimSpace(id)
	if raw == "" {
		return "", "", "", "", "", "", false, fmt.Errorf("identifiant d'import requis")
	}
	if !strings.Contains(raw, "/") {
		// UID import: keep the canonical UID in state; Read resolves coordinates.
		return "", "", "", "", "", "", false, nil
	}
	parts := strings.Split(raw, "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return "", "", "", "", "", "", false, fmt.Errorf("format d'import attendu: [tenant/]projet/groupe/provider/type/nom ou UID")
		}
	}
	switch len(parts) {
	case 5:
		project, group, provider, typ, name = parts[0], parts[1], parts[2], parts[3], parts[4]
	case 6:
		tenant, project, group, provider, typ, name = parts[0], parts[1], parts[2], parts[3], parts[4], parts[5]
	default:
		return "", "", "", "", "", "", false, fmt.Errorf("format d'import attendu: [tenant/]projet/groupe/provider/type/nom ou UID")
	}
	return tenant, project, group, provider, typ, name, true, nil
}

func importResourceGenericState(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	tenant, project, group, provider, typ, name, composite, err := parseGenericResourceImportID(d.Id())
	if err != nil {
		return nil, err
	}
	if !composite {
		return []*schema.ResourceData{d}, nil
	}
	m := metaOf(meta)
	if m.client == nil {
		return nil, fmt.Errorf("client API requis pour l'import")
	}
	apiTenant := tenant
	if apiTenant == "" {
		apiTenant = tenantOf(d, m)
	}
	if apiTenant == "" {
		return nil, fmt.Errorf("tenant requis pour l'import")
	}
	r, err := m.client.GetResource(ctx, apiTenant, project, group, provider, typ, name)
	if err != nil {
		return nil, err
	}
	if tenant != "" && (m.tenant == "" || tenant != m.tenant) {
		_ = d.Set("tenant", tenant)
	}
	_ = d.Set("project", project)
	_ = d.Set("resource_group", group)
	_ = d.Set("provider_type", provider)
	_ = d.Set("type", typ)
	_ = d.Set("name", name)
	applyResourceState(d, r)
	return []*schema.ResourceData{d}, nil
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
			// The PUT has been accepted: persist the resource ID even if the
			// asynchronous operation later fails.
			if r.UID != "" {
				d.SetId(r.UID)
				_ = d.Set("uid", r.UID)
			}
			if err := runResourceOperation(ctx, m.client, op); err != nil {
				return diag.FromErr(err)
			}
			loaded, getErr := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string))
			if getErr == nil {
				r = loaded
			} else if r.UID == "" {
				return diag.FromErr(getErr)
			}
			if r.UID != "" {
				applyResourceState(d, r)
			}
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			project := strings.TrimSpace(d.Get("project").(string))
			group := strings.TrimSpace(d.Get("resource_group").(string))
			provider := strings.TrimSpace(d.Get("provider_type").(string))
			typ := strings.TrimSpace(d.Get("type").(string))
			name := strings.TrimSpace(d.Get("name").(string))
			var (
				r   Resource
				err error
			)
			if project == "" || group == "" || provider == "" || typ == "" || name == "" {
				r, err = m.client.GetResourceByUID(ctx, tenantOf(d, m), d.Id())
			} else {
				r, err = m.client.GetResource(ctx, tenantOf(d, m), project, group, provider, typ, name)
			}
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
			r, op, err := putGeneric(ctx, d, m, d.Get("etag").(string))
			if err != nil {
				d.Partial(true)
				return diag.FromErr(err)
			}
			_ = replace
			_ = pathUnused
			if r.UID != "" {
				d.SetId(r.UID)
				_ = d.Set("uid", r.UID)
			}
			if err := runResourceOperation(ctx, m.client, op); err != nil {
				d.Partial(true)
				return diag.FromErr(err)
			}
			if loaded, getErr := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string)); getErr == nil {
				r = loaded
			}
			if r.UID != "" {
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
			if err := runResourceOperation(ctx, m.client, op); err != nil {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importResourceGenericState},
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
	if r.UID != "" {
		d.SetId(r.UID)
		_ = d.Set("uid", r.UID)
	}
	if r.ID != "" {
		_ = d.Set("id_path", r.ID)
	}
	_ = d.Set("etag", r.ETag)
	_ = d.Set("provisioning_state", r.Status.ProvisioningState)
	if r.Name != "" {
		_ = d.Set("name", r.Name)
	}
	if r.Project != "" {
		_ = d.Set("project", r.Project)
	}
	if r.ResourceGroup != "" {
		_ = d.Set("resource_group", r.ResourceGroup)
	}
	if r.Provider != "" {
		_ = d.Set("provider_type", r.Provider)
	}
	if r.Type != "" {
		_ = d.Set("type", r.Type)
	}
	if r.Plan != "" {
		_ = d.Set("plan", r.Plan)
	}
	if r.Location != "" {
		_ = d.Set("location", r.Location)
	}
	if len(r.Spec) > 0 {
		_ = d.Set("spec", string(r.Spec))
	}
	tags := r.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	_ = d.Set("tags", tags)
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
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			var perms []string
			for _, v := range d.Get("permissions").([]any) {
				perms = append(perms, v.(string))
			}
			if _, err := m.client.UpdateRole(ctx, d.Id(), perms); err != nil {
				return diag.FromErr(err)
			}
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
			"permissions": {Type: schema.TypeList, Required: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"builtin":     {Type: schema.TypeBool, Computed: true},
		},
	}
}
