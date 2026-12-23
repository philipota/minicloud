package integration

import (
	"os"
	"strings"
	"testing"
)

func TestMSIExamplesAndDocumentationArePresentWithoutSecrets(t *testing.T) {
	files := []string{
		repoFile("examples", "python", "msi_mariadb", "app.py"),
		repoFile("examples", "python", "msi_mariadb", "requirements.txt"),
		repoFile("examples", "python", "msi_mariadb", "README.md"),
		repoFile("examples", "node", "msi-client", "client.mjs"),
		repoFile("examples", "node", "msi-client", "README.md"),
		repoFile("docs", "compatibility", "msal-azure-identity.md"),
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("missing required MSI artifact %s: %v", path, err)
		}
		text := string(raw)
		if strings.TrimSpace(text) == "" {
			t.Fatalf("empty MSI artifact %s", path)
		}
		if strings.Contains(text, "BEGIN PRIVATE KEY") || strings.Contains(text, "client_secret=") || strings.Contains(text, "password=") {
			t.Fatalf("possible hard-coded secret in %s", path)
		}
	}
	py, _ := os.ReadFile(repoFile("examples", "python", "msi_mariadb", "app.py"))
	if !strings.Contains(string(py), "ManagedIdentityCredential") || !strings.Contains(string(py), "api://minicloud/.default") {
		t.Fatalf("Python example must demonstrate azure-identity ManagedIdentityCredential")
	}
	if !strings.Contains(string(py), "MINICLOUD_CLIENT_ID") || strings.Contains(string(py), "AZURE_CLIENT_ID") {
		t.Fatalf("Python example must select user-assigned identity with a neutral MINICLOUD_* variable")
	}
	node, _ := os.ReadFile(repoFile("examples", "node", "msi-client", "client.mjs"))
	if !strings.Contains(string(node), "api-version") || !strings.Contains(string(node), "IDENTITY_ENDPOINT") {
		t.Fatalf("Node example must demonstrate azure-identity compatible sidecar request")
	}
	if !strings.Contains(string(node), "MINICLOUD_CLIENT_ID") || strings.Contains(string(node), "AZURE_CLIENT_ID") {
		t.Fatalf("Node example must select user-assigned identity with a neutral MINICLOUD_* variable")
	}
	doc, _ := os.ReadFile(repoFile("docs", "compatibility", "msal-azure-identity.md"))
	for _, required := range []string{
		"ManagedIdentityCredential", "ManagedIdentityClient", "client_credentials", "private_key_jwt",
		"Variables d'environnement sans préfixe `AZURE_`", "MINICLOUD_CLIENT_ID",
		"MINICLOUD_CLIENT_SECRET", "MINICLOUD_MANAGED_IDENTITY", "oidc_authority", "mi_res_id",
	} {
		if !strings.Contains(string(doc), required) {
			t.Fatalf("compatibility documentation missing %q", required)
		}
	}
}
