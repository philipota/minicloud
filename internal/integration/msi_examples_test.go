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
		repoFile("scripts", "msal_managed_identity_probe.py"),
		repoFile("docs", "compatibility", "msal-cloud-identity.md"),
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
	if !strings.Contains(string(py), "ManagedIdentityClient") || !strings.Contains(string(py), "api://minicloud") {
		t.Fatalf("Python example must demonstrate managed identity token acquisition")
	}
	if !strings.Contains(string(py), "MINICLOUD_CLIENT_ID") {
		t.Fatalf("Python example must select user-assigned identity with a neutral MINICLOUD_* variable")
	}
	node, _ := os.ReadFile(repoFile("examples", "node", "msi-client", "client.mjs"))
	if !strings.Contains(string(node), "api-version") || !strings.Contains(string(node), "IDENTITY_ENDPOINT") {
		t.Fatalf("Node example must demonstrate cloud-identity compatible sidecar request")
	}
	if !strings.Contains(string(node), "MINICLOUD_CLIENT_ID") {
		t.Fatalf("Node example must select user-assigned identity with a neutral MINICLOUD_* variable")
	}
	doc, _ := os.ReadFile(repoFile("docs", "compatibility", "msal-cloud-identity.md"))
	for _, required := range []string{
		"ManagedIdentityClient", "client_credentials", "private_key_jwt",
		"Variables d'environnement neutres", "MINICLOUD_CLIENT_ID",
		"MINICLOUD_CLIENT_SECRET", "MINICLOUD_MANAGED_IDENTITY", "oidc_authority", "mi_res_id",
		"AZURE_POD_IDENTITY_AUTHORITY_HOST", "IDENTITY_SERVER_THUMBPRINT", "clientid",
		"TestMSALPythonManagedIdentityEndToEnd", "plusieurs identités user-assigned", "introspect",
	} {
		if !strings.Contains(string(doc), required) {
			t.Fatalf("compatibility documentation missing %q", required)
		}
	}
}
