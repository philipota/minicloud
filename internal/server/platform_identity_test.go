package server

import (
	"context"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	msipkg "github.com/philipota/minicloud/internal/msi"
)

// TestIdentityResponseAdvertisesSidecarIdentityHeader pins that the managed
// identity response advertises the actual non-secret X-IDENTITY-HEADER value
// shared with the pod-local MSI sidecar, eliminating the legacy "none"
// mismatch that left clients unable to authenticate against /msi/token.
func TestIdentityResponseAdvertisesSidecarIdentityHeader(t *testing.T) {
	mi := domain.ManagedIdentity{
		PrincipalUID: "principal-1",
		TenantUID:    "tenant-1",
		ResourceUID:  "resource-1",
		ClientID:     "client-1",
		Type:         "SystemAssigned",
	}
	resp := (&Server{}).identityResponse(context.Background(), domain.Tenant{UID: "tenant-1"}, mi, nil)

	if got, ok := resp["identityHeader"].(string); !ok || got != msipkg.SidecarIdentityHeader {
		t.Fatalf("identityHeader=%v want %q", resp["identityHeader"], msipkg.SidecarIdentityHeader)
	}
	if got := resp["identityEndpoint"]; got != msipkg.SidecarAuthorityURL+"/msi/token" {
		t.Fatalf("identityEndpoint=%v", got)
	}
	if got := resp["tokenEndpoint"]; got != msipkg.SidecarAuthorityURL {
		t.Fatalf("tokenEndpoint=%v", got)
	}
	// The header value must not be the legacy sentinel and must not expose a
	// secret: it is a fixed non-secret constant.
	if resp["identityHeader"] == "none" {
		t.Fatalf("identityHeader still reports legacy %q", resp["identityHeader"])
	}
}
