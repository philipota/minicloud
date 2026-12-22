package main

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/plugin"
)

func Provider() *schema.Provider {
	return &schema.Provider{
		Schema: map[string]*schema.Schema{
			"endpoint":      {Type: schema.TypeString, Required: true, Description: "Mini Cloud API endpoint"},
			"token":         {Type: schema.TypeString, Optional: true, Sensitive: true},
			"client_id":     {Type: schema.TypeString, Optional: true},
			"client_secret": {Type: schema.TypeString, Optional: true, Sensitive: true},
			"tenant":        {Type: schema.TypeString, Optional: true},
		},
		ConfigureContextFunc: configureProvider,
		DataSourcesMap: map[string]*schema.Resource{
			"minicloud_tenant": dataSourceTenant(),
		},
		ResourcesMap: map[string]*schema.Resource{
			"minicloud_project":                  resourceProject(),
			"minicloud_resource_group":           resourceResourceGroup(),
			"minicloud_resource":                 resourceGeneric(),
			"minicloud_role_assignment":          resourceRoleAssignment(),
			"minicloud_service_principal":        resourceServicePrincipal(),
			"minicloud_group":                    resourceGroupPrincipal(),
			"minicloud_role":                     resourceRole(),
			"minicloud_vault_secret":             resourceVaultSecret(),
			"minicloud_application":              resourceApplication(),
			"minicloud_application_role":         resourceApplicationRole(),
			"minicloud_application_role_mapping": resourceApplicationRoleMapping(),
		},
	}
}

func configureProvider(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
	c, err := NewClient(d.Get("endpoint").(string), d.Get("token").(string), d.Get("client_id").(string), d.Get("client_secret").(string))
	if err != nil {
		return nil, diag.FromErr(err)
	}
	return &providerMeta{client: c, tenant: strings.TrimSpace(d.Get("tenant").(string))}, nil
}

func main() {
	plugin.Serve(&plugin.ServeOpts{ProviderFunc: Provider})
}
