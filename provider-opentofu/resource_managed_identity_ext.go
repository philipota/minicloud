package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

type UserAssignedIdentity struct {
	PrincipalUID  string `json:"principalId"`
	TenantUID     string `json:"tenantId"`
	ClientID      string `json:"clientId"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	TokenEndpoint string `json:"tokenEndpoint,omitempty"`
}

type FederatedIdentityCredential struct {
	Name                 string   `json:"name"`
	IdentityPrincipalUID string   `json:"identityPrincipalUid"`
	Issuer               string   `json:"issuer"`
	Subject              string   `json:"subject"`
	Audiences            []string `json:"audiences"`
}

func (c *Client) CreateUserAssignedIdentity(ctx context.Context, tenant, name string) (UserAssignedIdentity, error) {
	var out UserAssignedIdentity
	_, _, err := c.do(ctx, "POST", "/api/v1/tenants/"+urlPath(tenant)+"/userAssignedIdentities", map[string]string{"name": name}, nil, &out)
	return out, err
}

func (c *Client) GetUserAssignedIdentity(ctx context.Context, tenant, ref string) (UserAssignedIdentity, error) {
	var out UserAssignedIdentity
	_, _, err := c.do(ctx, "GET", "/api/v1/tenants/"+urlPath(tenant)+"/userAssignedIdentities/"+urlPath(ref), nil, nil, &out)
	return out, err
}

func (c *Client) ListUserAssignedIdentities(ctx context.Context, tenant string) ([]UserAssignedIdentity, error) {
	var out struct {
		Items []UserAssignedIdentity `json:"items"`
	}
	_, _, err := c.do(ctx, "GET", "/api/v1/tenants/"+urlPath(tenant)+"/userAssignedIdentities", nil, nil, &out)
	return out.Items, err
}

func (c *Client) DeleteUserAssignedIdentity(ctx context.Context, tenant, ref string) error {
	_, _, err := c.do(ctx, "DELETE", "/api/v1/tenants/"+urlPath(tenant)+"/userAssignedIdentities/"+urlPath(ref), nil, nil, nil)
	return err
}

func (c *Client) CreateFederatedIdentityCredential(ctx context.Context, tenant, identity, name, issuer, subject string, audiences []string) (FederatedIdentityCredential, error) {
	var out FederatedIdentityCredential
	body := map[string]any{"name": name, "issuer": issuer, "subject": subject, "audiences": audiences}
	_, _, err := c.do(ctx, "POST", "/api/v1/tenants/"+urlPath(tenant)+"/userAssignedIdentities/"+urlPath(identity)+"/federatedIdentityCredentials", body, nil, &out)
	return out, err
}

func (c *Client) ListFederatedIdentityCredentials(ctx context.Context, tenant, identity string) ([]FederatedIdentityCredential, error) {
	var out struct {
		Items []FederatedIdentityCredential `json:"items"`
	}
	_, _, err := c.do(ctx, "GET", "/api/v1/tenants/"+urlPath(tenant)+"/userAssignedIdentities/"+urlPath(identity)+"/federatedIdentityCredentials", nil, nil, &out)
	return out.Items, err
}

func (c *Client) DeleteFederatedIdentityCredential(ctx context.Context, tenant, identity, name string) error {
	_, _, err := c.do(ctx, "DELETE", "/api/v1/tenants/"+urlPath(tenant)+"/userAssignedIdentities/"+urlPath(identity)+"/federatedIdentityCredentials/"+urlPath(name), nil, nil, nil)
	return err
}

func resourceUserAssignedIdentity() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			ua, err := m.client.CreateUserAssignedIdentity(ctx, tenantOf(d, m), d.Get("name").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(ua.Name)
			_ = d.Set("principal_id", ua.PrincipalUID)
			_ = d.Set("client_id", ua.ClientID)
			_ = d.Set("token_endpoint", ua.TokenEndpoint)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			ua, err := m.client.GetUserAssignedIdentity(ctx, tenantOf(d, m), d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			if ua.Name != "" {
				d.SetId(ua.Name)
			}
			_ = d.Set("name", ua.Name)
			_ = d.Set("principal_id", ua.PrincipalUID)
			_ = d.Set("client_id", ua.ClientID)
			_ = d.Set("token_endpoint", ua.TokenEndpoint)
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteUserAssignedIdentity(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"name":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"principal_id":   {Type: schema.TypeString, Computed: true},
			"client_id":      {Type: schema.TypeString, Computed: true},
			"token_endpoint": {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceFederatedIdentityCredential() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			cred, err := m.client.CreateFederatedIdentityCredential(ctx, tenantOf(d, m), d.Get("identity").(string), d.Get("name").(string), d.Get("issuer").(string), d.Get("subject").(string), stringList(d.Get("audiences")))
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(d.Get("identity").(string) + "/" + cred.Name)
			_ = d.Set("identity_principal_id", cred.IdentityPrincipalUID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			parts := strings.SplitN(d.Id(), "/", 2)
			if len(parts) != 2 {
				d.SetId("")
				return nil
			}
			items, err := m.client.ListFederatedIdentityCredentials(ctx, tenantOf(d, m), parts[0])
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					d.SetId("")
					return nil
				}
				return diag.FromErr(err)
			}
			for _, cred := range items {
				if cred.Name == parts[1] {
					_ = d.Set("identity", parts[0])
					_ = d.Set("name", cred.Name)
					_ = d.Set("issuer", cred.Issuer)
					_ = d.Set("subject", cred.Subject)
					_ = d.Set("audiences", cred.Audiences)
					_ = d.Set("identity_principal_id", cred.IdentityPrincipalUID)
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
			parts := strings.SplitN(d.Id(), "/", 2)
			if len(parts) == 2 {
				if err := m.client.DeleteFederatedIdentityCredential(ctx, tenantOf(d, m), parts[0], parts[1]); err != nil && !errors.Is(err, ErrNotFound) {
					return diag.FromErr(err)
				}
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":                {Type: schema.TypeString, Optional: true, ForceNew: true},
			"identity":              {Type: schema.TypeString, Required: true, ForceNew: true, Description: "User-assigned identity name or UID"},
			"name":                  {Type: schema.TypeString, Required: true, ForceNew: true},
			"issuer":                {Type: schema.TypeString, Required: true, ForceNew: true},
			"subject":               {Type: schema.TypeString, Required: true, ForceNew: true},
			"audiences":             {Type: schema.TypeList, Required: true, ForceNew: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"identity_principal_id": {Type: schema.TypeString, Computed: true},
		},
	}
}

var _ = fmt.Sprintf

func urlPath(s string) string { return url.PathEscape(s) }
