package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func stringList(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func resourceVaultSecret() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			project, group, vault, name := d.Get("project").(string), d.Get("resource_group").(string), d.Get("vault").(string), d.Get("name").(string)
			value := d.Get("value").(string)
			rotate := false
			if res, err := m.client.GetResource(ctx, tenant, project, group, "security", "keyvault", vault); err == nil {
				if _, ok := res.SecretRefs[name]; ok {
					rotate = true
				}
			}
			if err := m.client.PutVaultSecret(ctx, tenant, project, group, vault, name, value, rotate); err != nil {
				return diag.FromErr(err)
			}
			d.SetId(fmt.Sprintf("%s/%s/%s/%s", project, group, vault, name))
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			res, err := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), "security", "keyvault", d.Get("vault").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			if _, ok := res.SecretRefs[d.Get("name").(string)]; !ok {
				d.SetId("")
			}
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.PutVaultSecret(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("vault").(string), d.Get("name").(string), d.Get("value").(string), true); err != nil {
				return diag.FromErr(err)
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteVaultSecret(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("vault").(string), d.Get("name").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group": {Type: schema.TypeString, Required: true, ForceNew: true},
			"vault":          {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"value":          {Type: schema.TypeString, Required: true, Sensitive: true},
		},
	}
}

func resourceApplication() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			app := Application{Name: d.Get("name").(string), Public: d.Get("public").(bool), Trusted: d.Get("trusted").(bool), RedirectURIs: stringList(d.Get("redirect_uris")), Scopes: stringList(d.Get("scopes")), ClientCertificate: d.Get("client_certificate").(string), RequiredPermission: strings.TrimSpace(d.Get("required_permission").(string))}
			created, err := m.client.CreateApplication(ctx, tenantOf(d, m), app)
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(created.Application.ClientID)
			_ = d.Set("client_id", created.Application.ClientID)
			_ = d.Set("service_principal_id", created.Application.ServicePrincipalID)
			_ = d.Set("client_secret", created.ClientSecret)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			app, err := m.client.GetApplication(ctx, tenantOf(d, m), d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("name", app.Name)
			_ = d.Set("public", app.Public)
			_ = d.Set("trusted", app.Trusted)
			_ = d.Set("redirect_uris", app.RedirectURIs)
			_ = d.Set("scopes", app.Scopes)
			_ = d.Set("required_permission", app.RequiredPermission)
			_ = d.Set("client_id", app.ClientID)
			_ = d.Set("service_principal_id", app.ServicePrincipalID)
			_ = d.Set("client_certificate", app.ClientCertificate)
			if app.Public {
				_ = d.Set("client_secret", "")
			}
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			var patch ApplicationUpdate
			changed := false
			if d.HasChange("name") {
				v := d.Get("name").(string)
				patch.Name = &v
				changed = true
			}
			if d.HasChange("public") {
				v := d.Get("public").(bool)
				patch.Public = &v
				changed = true
			}
			if d.HasChange("trusted") {
				v := d.Get("trusted").(bool)
				patch.Trusted = &v
				changed = true
			}
			if d.HasChange("redirect_uris") {
				patch.RedirectURIs = stringList(d.Get("redirect_uris"))
				changed = true
			}
			if d.HasChange("scopes") {
				patch.Scopes = stringList(d.Get("scopes"))
				changed = true
			}
			if d.HasChange("client_certificate") {
				v := strings.TrimSpace(d.Get("client_certificate").(string))
				patch.ClientCertificate = &v
				changed = true
			}
			if d.HasChange("required_permission") {
				v := strings.TrimSpace(d.Get("required_permission").(string))
				patch.RequiredPermission = &v
				changed = true
			}
			if changed {
				updated, err := m.client.UpdateApplication(ctx, tenantOf(d, m), d.Id(), patch)
				if err != nil {
					return diag.FromErr(err)
				}
				app := updated.Application
				if app.ClientID != "" {
					d.SetId(app.ClientID)
					_ = d.Set("client_id", app.ClientID)
				}
				if app.Name != "" {
					_ = d.Set("name", app.Name)
				}
				_ = d.Set("public", app.Public)
				_ = d.Set("trusted", app.Trusted)
				if app.RedirectURIs != nil {
					_ = d.Set("redirect_uris", app.RedirectURIs)
				}
				if app.Scopes != nil {
					_ = d.Set("scopes", app.Scopes)
				}
				_ = d.Set("required_permission", app.RequiredPermission)
				if app.Public {
					_ = d.Set("client_secret", "")
				} else if updated.ClientSecret != "" {
					_ = d.Set("client_secret", updated.ClientSecret)
				}
			}
			if d.HasChange("rotation_token") {
				secret, err := m.client.RotateApplicationSecret(ctx, tenantOf(d, m), d.Id())
				if err != nil {
					return diag.FromErr(err)
				}
				_ = d.Set("client_secret", secret)
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteApplication(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":               {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":                 {Type: schema.TypeString, Required: true},
			"public":               {Type: schema.TypeBool, Optional: true, Default: false},
			"trusted":              {Type: schema.TypeBool, Optional: true, Default: false},
			"redirect_uris":        {Type: schema.TypeList, Required: true, MinItems: 1, Elem: &schema.Schema{Type: schema.TypeString}},
			"client_certificate":   {Type: schema.TypeString, Optional: true, Description: "Optional PEM client certificate for private_key_jwt authentication"},
			"required_permission":  {Type: schema.TypeString, Optional: true, Default: "", Description: "Optional MiniCloud RBAC permission required for user OIDC authorization (empty means none)"},
			"scopes":               {Type: schema.TypeList, Optional: true, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"rotation_token":       {Type: schema.TypeString, Optional: true, Description: "Arbitrary value; changing it rotates the application client secret"},
			"client_id":            {Type: schema.TypeString, Computed: true},
			"service_principal_id": {Type: schema.TypeString, Computed: true},
			"client_secret":        {Type: schema.TypeString, Computed: true, Sensitive: true},
		},
	}
}

func resourceApplicationRole() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			role, err := m.client.CreateApplicationRole(ctx, tenantOf(d, m), d.Get("client_id").(string), d.Get("role").(string), d.Get("description").(string))
			if err != nil && !errors.Is(err, ErrConflict) {
				return diag.FromErr(err)
			}
			if role.Role == "" {
				role.Role = d.Get("role").(string)
			}
			d.SetId(d.Get("client_id").(string) + ":" + role.Role)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			roles, err := m.client.ListApplicationRoles(ctx, tenantOf(d, m), d.Get("client_id").(string))
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					d.SetId("")
					return nil
				}
				return diag.FromErr(err)
			}
			for _, r := range roles {
				if r.Role == d.Get("role").(string) {
					_ = d.Set("description", r.Description)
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
			if err := m.client.DeleteApplicationRole(ctx, tenantOf(d, m), d.Get("client_id").(string), d.Get("role").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importApplicationRoleState},
		Schema: map[string]*schema.Schema{
			"tenant":      {Type: schema.TypeString, Optional: true, ForceNew: true},
			"client_id":   {Type: schema.TypeString, Required: true, ForceNew: true},
			"role":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"description": {Type: schema.TypeString, Optional: true, ForceNew: true},
		},
	}
}

func resourceApplicationRoleMapping() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if _, err := m.client.CreateApplicationRoleMapping(ctx, tenantOf(d, m), d.Get("client_id").(string), d.Get("group").(string), d.Get("role").(string)); err != nil && !errors.Is(err, ErrConflict) {
				return diag.FromErr(err)
			}
			d.SetId(strings.Join([]string{d.Get("client_id").(string), d.Get("group").(string), d.Get("role").(string)}, ":"))
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			list, err := m.client.ListApplicationRoleMappings(ctx, tenantOf(d, m), d.Get("client_id").(string))
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					d.SetId("")
					return nil
				}
				return diag.FromErr(err)
			}
			for _, item := range list {
				if item.Group == d.Get("group").(string) && item.Role == d.Get("role").(string) {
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
			if err := m.client.DeleteApplicationRoleMapping(ctx, tenantOf(d, m), d.Get("client_id").(string), d.Get("group").(string), d.Get("role").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importApplicationRoleMappingState},
		Schema: map[string]*schema.Schema{
			"tenant":    {Type: schema.TypeString, Optional: true, ForceNew: true},
			"client_id": {Type: schema.TypeString, Required: true, ForceNew: true},
			"group":     {Type: schema.TypeString, Required: true, ForceNew: true},
			"role":      {Type: schema.TypeString, Required: true, ForceNew: true},
		},
	}
}

func importApplicationRoleState(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return nil, fmt.Errorf("format d'import attendu: client_id/role")
	}
	clientID, role := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	_ = d.Set("client_id", clientID)
	_ = d.Set("role", role)
	d.SetId(clientID + ":" + role)
	return []*schema.ResourceData{d}, nil
}

func importApplicationRoleMappingState(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 3 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
		return nil, fmt.Errorf("format d'import attendu: client_id/group/role")
	}
	clientID, group, role := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	_ = d.Set("client_id", clientID)
	_ = d.Set("group", group)
	_ = d.Set("role", role)
	d.SetId(strings.Join([]string{clientID, group, role}, ":"))
	return []*schema.ResourceData{d}, nil
}

func dataSourceTenant() *schema.Resource {
	return &schema.Resource{
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			name := strings.TrimSpace(d.Get("name").(string))
			if name == "" {
				name = strings.TrimSpace(m.tenant)
			}
			tenants, err := m.client.ListTenants(ctx)
			if err != nil {
				return diag.FromErr(err)
			}
			for _, t := range tenants {
				if name == "" || t.Name == name || t.UID == name {
					d.SetId(t.UID)
					_ = d.Set("uid", t.UID)
					_ = d.Set("name", t.Name)
					return nil
				}
			}
			return diag.Errorf("tenant introuvable: %s", name)
		},
		Schema: map[string]*schema.Schema{
			"name": {Type: schema.TypeString, Optional: true},
			"uid":  {Type: schema.TypeString, Computed: true},
		},
	}
}
