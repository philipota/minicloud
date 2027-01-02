package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebAppOCIDeliveryExample(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "examples", "webapp-oci", "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		`resource "minicloud_setting" "registry"`, `section = "registry"`,
		`resource "minicloud_setting" "pipelines"`, `section = "pipelines"`,
		`type           = "agent"`, `provider_type  = "pipelines"`,
		`type           = "static"`, `release = {`, `repository = "acme/site"`,
		`serviceConnectors`, `probes`, `minicloud_resource_identity`,
		`var.image`, `image = var.image`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("webapp-oci example missing %q", want)
		}
	}
	readme, err := os.ReadFile(filepath.Join("..", "examples", "webapp-oci", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"spec.release", "MSI", "serviceConnectors", "break-glass"} {
		if !strings.Contains(string(readme), want) {
			t.Fatalf("webapp-oci README missing %q", want)
		}
	}
}
