package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCompatibilityDocsFederatedIdentitySupported guards the compatibility
// matrix against regressions that would mark federated workload identity as
// unimplemented again, and verifies the MSI identity header is documented.
func TestCompatibilityDocsFederatedIdentitySupported(t *testing.T) {
	matrixPath := filepath.Join("..", "..", "docs", "compatibility", "cloud-sdk-matrix.md")
	matrix, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatalf("read %s: %v", matrixPath, err)
	}
	content := string(matrix)
	if strings.Contains(content, "Non implémenté aujourd'hui") {
		t.Fatal("cloud-sdk-matrix.md still marks federated credentials as unimplemented")
	}
	// The federated token-exchange row must now be a supported/partial surface,
	// not a "Cible".
	federatedStatus := ""
	for _, line := range strings.Split(content, "\n") {
		if strings.Contains(line, "WorkloadIdentityCredential") {
			fields := strings.Split(line, "|")
			if len(fields) >= 5 {
				federatedStatus = strings.TrimSpace(fields[4])
			}
		}
	}
	if federatedStatus == "" {
		t.Fatal("cloud-sdk-matrix.md has no WorkloadIdentityCredential row")
	}
	if !strings.Contains(federatedStatus, "Supporté") && !strings.Contains(federatedStatus, "Partiel") {
		t.Fatalf("federated credential status is %q, want Supporté or Partiel", federatedStatus)
	}

	identityPath := filepath.Join("..", "..", "docs", "compatibility", "msal-cloud-identity.md")
	identity, err := os.ReadFile(identityPath)
	if err != nil {
		t.Fatalf("read %s: %v", identityPath, err)
	}
	if !strings.Contains(string(identity), "IDENTITY_HEADER") {
		t.Fatal("msal-cloud-identity.md does not document the MSI IDENTITY_HEADER")
	}
}
