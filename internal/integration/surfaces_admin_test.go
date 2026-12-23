package integration

import (
	"os"
	"strings"
	"testing"
)

type extendedAdminCapability struct {
	ID           string
	APIPaths     []string
	CLIMarker    string
	PortalMarker string
	TFMarker     string
}

func TestAdminSurfaceMatrixCoversConvergenceCapabilitiesAndOpenAPI(t *testing.T) {
	capabilities := []extendedAdminCapability{
		{
			ID: "shared-service-config",
			APIPaths: []string{
				"/api/v1/tenants/{tenant}/shared-services/config",
				"/api/v1/tenants/{tenant}/shared-services/{service}/config",
				"/api/v1/tenants/{tenant}/shared-services/{service}/accounts/resync",
				"/api/v1/tenants/{tenant}/shared-services/{service}/reconcile",
				"/api/v1/platform/services/{service}",
				"/api/v1/platform/services/{service}/resync",
			},
			CLIMarker:    "runPlatformSharedConfig",
			PortalMarker: "Configuration persistée",
			TFMarker:     "minicloud_shared_service",
		},
		{
			ID:           "meet-meetings",
			APIPaths:     []string{"/api/v1/tenants/{tenant}/shared-services/meet/meetings", "/api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}"},
			CLIMarker:    "platform meet show",
			PortalMarker: "confirmRevokeSharedMeeting",
			TFMarker:     "minicloud_meet_meeting",
		},
		{
			ID:           "shared-services",
			APIPaths:     []string{"/api/v1/tenants/{tenant}/shared-services/access", "/api/v1/tenants/{tenant}/shared-services/{service}/accounts"},
			CLIMarker:    "platform access",
			PortalMarker: "PlatformServicesScreen",
			TFMarker:     "minicloud_shared_service_access",
		},
		{
			ID:           "vpn-self-service",
			APIPaths:     []string{"/api/v1/tenants/{tenant}/shared-services/vpn/peers", "/api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}/config"},
			CLIMarker:    "platform vpn peers",
			PortalMarker: "Mes pairs personnels",
			TFMarker:     "minicloud_vpn_peer",
		},
		{
			ID:           "pki-health",
			APIPaths:     []string{"/api/v1/pki/status", "/api/v1/health"},
			CLIMarker:    "runPKI",
			PortalMarker: "Santé de la plateforme",
			TFMarker:     "minicloud_pki_status",
		},
		{
			ID:           "azure-servicebus-management",
			APIPaths:     []string{"/api/v1/azure/servicebus/token", "/api/v1/azure/servicebus/"},
			CLIMarker:    "runAzureServiceBus",
			PortalMarker: "AzureManagementScreen",
			TFMarker:     "minicloud_azure_servicebus_queue",
		},
		{
			ID:           "azure-dns-management",
			APIPaths:     []string{"/api/v1/azure/dns/"},
			CLIMarker:    "runAzureDNS",
			PortalMarker: "AzureManagementScreen",
			TFMarker:     "minicloud_azure_dns_zone",
		},
	}

	matrixPath := repoFile("docs", "reference", "admin-surface-matrix.md")
	matrix := parseMarkdownTable(t, matrixPath)
	openapi := openAPIPaths(t)
	cliText := readTree(t, repoFile("internal", "cli"), ".go")
	portalText := readTree(t, repoFile("portal", "src"), ".svelte", ".ts")
	providerText := readTree(t, repoFile("provider-opentofu"), ".go")

	for _, cap := range capabilities {
		row, ok := matrix[cap.ID]
		if !ok {
			t.Errorf("admin capability %s missing from admin-surface-matrix.md", cap.ID)
			continue
		}
		if len(row) < 7 {
			t.Errorf("%s: expected at least 7 matrix cells, got %v", cap.ID, row)
		}
		for i, cell := range row {
			if strings.TrimSpace(cell) == "" || strings.Contains(strings.ToUpper(cell), "TODO") {
				t.Errorf("%s: admin matrix cell %d empty or TODO", cap.ID, i)
			}
		}
		for _, path := range cap.APIPaths {
			if _, ok := openapi[path]; !ok {
				t.Errorf("%s: API path %s missing from /api/v1/openapi.json", cap.ID, path)
			}
		}
		if cap.CLIMarker != "" && !strings.Contains(cliText, cap.CLIMarker) {
			t.Errorf("%s: CLI marker %q not found", cap.ID, cap.CLIMarker)
		}
		if cap.PortalMarker != "" && !strings.Contains(portalText, cap.PortalMarker) {
			t.Errorf("%s: portal marker %q not found", cap.ID, cap.PortalMarker)
		}
		if cap.TFMarker != "" && !strings.Contains(providerText, cap.TFMarker) {
			t.Errorf("%s: Terraform marker %q not found", cap.ID, cap.TFMarker)
		}
	}

	raw, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, required := range []string{
		"Service Bus / Event Hubs",
		"pas de listener AMQP 1.0/CBS wire",
		"SetAzureServiceBusBackend",
		"AllowMemoryFallback",
		"Azure DNS",
		"SetAzureDNSBackend",
		"StoreAzureDNSBackend",
		"pas de listener/proxy réseau SQL ou cache",
		"DELETE /shared-services/config",
		"PATCH /meet/meetings/{uid}",
		"RegisterAzureGatewayRoutes",
		"RegisterAzureMQTTRoutes",
		"Prometheus",
		"shared-service-config",
		"meet-meetings",
	} {
		if !strings.Contains(text, required) {
			t.Errorf("admin matrix missing honest limitation/gap wording %q", required)
		}
	}
}
