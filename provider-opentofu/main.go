package main

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/plugin"
)

func Provider() *schema.Provider {
	return &schema.Provider{
		Schema: map[string]*schema.Schema{
			"endpoint":      {Type: schema.TypeString, Optional: true, Description: "Mini Cloud API endpoint"},
			"token":         {Type: schema.TypeString, Optional: true, Sensitive: true},
			"client_id":     {Type: schema.TypeString, Optional: true},
			"client_secret": {Type: schema.TypeString, Optional: true, Sensitive: true},
			"tenant":        {Type: schema.TypeString, Optional: true},
			"host":          hostSchema(),
		},
		ConfigureContextFunc: configureProvider,
		DataSourcesMap: map[string]*schema.Resource{
			"minicloud_tenant":                  dataSourceTenant(),
			"minicloud_resource":                dataSourceResource(),
			"minicloud_resource_secret":         dataSourceResourceSecret(),
			"minicloud_catalog":                 dataSourceCatalog(),
			"minicloud_shared_service_accounts": dataSourceSharedServiceAccounts(),
			"minicloud_meet_meetings":           dataSourceMeetMeetings(),
			"minicloud_pki_status":              dataSourcePKIStatus(),
			"minicloud_health":                  dataSourceHealth(),
			"minicloud_shared_service_access":   dataSourceSharedServiceAccess(),
			"minicloud_database_credentials":    dataSourceDatabaseCredentials(),
			"minicloud_vpn_peers":               dataSourceVPNPeers(),
			"minicloud_shared_service_configs":  dataSourceSharedServiceConfigs(),
		},
		ResourcesMap: map[string]*schema.Resource{
			"minicloud_project":                       resourceProject(),
			"minicloud_resource_group":                resourceResourceGroup(),
			"minicloud_resource":                      resourceGeneric(),
			"minicloud_role_assignment":               resourceRoleAssignment(),
			"minicloud_service_principal":             resourceServicePrincipal(),
			"minicloud_group":                         resourceGroupPrincipal(),
			"minicloud_user":                          resourceUser(),
			"minicloud_group_member":                  resourceGroupMember(),
			"minicloud_role":                          resourceRole(),
			"minicloud_vault_secret":                  resourceVaultSecret(),
			"minicloud_application":                   resourceApplication(),
			"minicloud_application_role":              resourceApplicationRole(),
			"minicloud_application_role_mapping":      resourceApplicationRoleMapping(),
			"minicloud_host_installation":             resourceHostInstallation(),
			"minicloud_host_setup":                    resourceHostSetup(),
			"minicloud_host_backup_repo":              resourceHostBackupRepo(),
			"minicloud_host_backup_snapshot":          resourceHostBackupSnapshot(),
			"minicloud_host_restore":                  resourceHostRestore(),
			"minicloud_subscription":                  resourceSubscription(),
			"minicloud_resource_lock":                 resourceResourceLock(),
			"minicloud_resource_identity":             resourceResourceIdentity(),
			"minicloud_user_assigned_identity":        resourceUserAssignedIdentity(),
			"minicloud_federated_identity_credential": resourceFederatedIdentityCredential(),
			"minicloud_dns_record":                    resourceDNSRecord(),
			"minicloud_notify_channel":                resourceNotifyChannel(),
			"minicloud_vault_set":                     resourceVaultSet(),
			"minicloud_transit_key":                   resourceTransitKey(),
			"minicloud_setting":                       resourceSetting(),
			"minicloud_resource_backup":               resourceResourceBackup(),
			"minicloud_resource_restore":              resourceResourceRestore(),
			"minicloud_database_credential":           resourceDatabaseCredential(),
			"minicloud_vpn_peer":                      resourceVPNPeer(),
			"minicloud_shared_service":                resourceSharedService(),
			"minicloud_shared_service_resync":         resourceSharedServiceResync(),
			"minicloud_meet_meeting":                  resourceMeetMeeting(),
			"minicloud_azure_servicebus_queue":        resourceAzureServiceBusQueue(),
			"minicloud_azure_servicebus_topic":        resourceAzureServiceBusTopic(),
			"minicloud_azure_servicebus_subscription": resourceAzureServiceBusSubscription(),
			"minicloud_azure_dns_zone":                resourceAzureDNSZone(),
			"minicloud_azure_dns_record_set":          resourceAzureDNSRecordSet(),
		},
	}
}

func main() {
	plugin.Serve(&plugin.ServeOpts{ProviderFunc: Provider})
}
