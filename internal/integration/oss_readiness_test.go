package integration

import (
	"os"
	"strings"
	"testing"
)

func TestOpenSourceReadinessArtifacts(t *testing.T) {
	required := []string{
		repoFile("LICENSE"),
		repoFile("SECURITY.md"),
		repoFile("CONTRIBUTING.md"),
		repoFile("README.md"),
		repoFile("mkdocs.yml"),
		repoFile("requirements-docs.txt"),
		repoFile("docs_hooks.py"),
		repoFile(".github", "workflows", "pages.yml"),
		repoFile("docs", "README.md"),
		repoFile("docs", "architecture-overview.md"),
		repoFile("docs", "roles", "architects.md"),
		repoFile("docs", "roles", "ops.md"),
		repoFile("docs", "roles", "developers.md"),
		repoFile("docs", "tutorials", "installation.md"),
		repoFile("docs", "tutorials", "operations.md"),
		repoFile("docs", "tutorials", "developers.md"),
		repoFile("docs", "examples", "api-clients.md"),
		repoFile("examples", "clients", "README.md"),
		repoFile("examples", "clients", "python", "client.py"),
		repoFile("examples", "clients", "java", "src", "main", "java", "dev", "minicloud", "example", "MiniCloudClient.java"),
		repoFile("examples", "clients", "csharp", "Program.cs"),
		repoFile("examples", "clients", "go", "main.go"),
		repoFile("examples", "clients", "typescript", "client.ts"),
	}
	for _, path := range required {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("missing public documentation artifact %s: %v", path, err)
		}
		if strings.TrimSpace(string(raw)) == "" {
			t.Fatalf("empty public documentation artifact %s", path)
		}
	}

	license, _ := os.ReadFile(repoFile("LICENSE"))
	for _, want := range []string{"MIT License", "Copyright (c) 2026 The MiniCloud contributors", "Permission is hereby granted"} {
		if !strings.Contains(string(license), want) {
			t.Fatalf("LICENSE missing %q", want)
		}
	}
	readme, _ := os.ReadFile(repoFile("README.md"))
	for _, want := range []string{"License: MIT", "philipota.github.io/minicloud", "docs/tutorials/installation.md", "examples/clients/"} {
		if !strings.Contains(string(readme), want) {
			t.Fatalf("README missing %q", want)
		}
	}
	mkdocs, _ := os.ReadFile(repoFile("mkdocs.yml"))
	for _, want := range []string{"architecture-overview.md", "roles/architects.md", "tutorials/installation.md", "examples/api-clients.md"} {
		if !strings.Contains(string(mkdocs), want) {
			t.Fatalf("mkdocs.yml missing nav entry %q", want)
		}
	}
}
