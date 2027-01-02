package integration

import (
	"os"
	"strings"
	"testing"
)

func TestFollowUpDeliveryDocsCoverDriveThemeMeetApiDocsAndMessageBroker(t *testing.T) {
	read := func(parts ...string) string {
		t.Helper()
		raw, err := os.ReadFile(repoFile(parts...))
		if err != nil {
			t.Fatalf("read %s: %v", strings.Join(parts, "/"), err)
		}
		return string(raw)
	}

	noLegacyDriveHost := []string{
		"operations/shared-services.md",
		"guide-produit-homelab.md",
		"examples/homelab.md",
		"administration.md",
		"reference/services-homelab-inventory.md",
	}
	for _, rel := range noLegacyDriveHost {
		doc := read("docs", rel)
		for _, forbidden := range []string{"files.<domain>", "files.<host", "minicloud_dns_record.files", "minicloud_resource.files"} {
			if strings.Contains(doc, forbidden) {
				t.Fatalf("docs/%s still references legacy Drive host/resource %q", rel, forbidden)
			}
		}
	}

	shared := read("docs", "operations", "shared-services.md")
	for _, want := range []string{
		"MiniCloud Message Broker",
		"broker.<host-public-url>",
		"consoleHost",
		"shared/broker/use",
		"shared-services/broker/me",
		"shared-services/broker/credential",
		"application-password",
		"Console Artemis",
		"1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16",
		"drive.<domain>",
	} {
		if !strings.Contains(shared, want) {
			t.Fatalf("docs/operations/shared-services.md missing %q", want)
		}
	}

	guide := read("docs", "guide-produit-homelab.md")
	for _, want := range []string{
		"minicloud.theme",
		"theme-init.js",
		"Sombre",
		"Clair",
		"Auto",
		"Ouvrir MiniCloud Meet",
		"/platform/services?service=meet",
		"Ouvrir MiniCloud Message Broker",
		"MiniCloud Message Broker",
		"drive.<domain>",
		"minicloud-overview-light.png",
		"minicloud-platform-broker.png",
		"minicloud-api-docs.png",
		"1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16",
		"/api/docs",
	} {
		if !strings.Contains(guide, want) {
			t.Fatalf("docs/guide-produit-homelab.md missing %q", want)
		}
	}

	admin := read("docs", "administration.md")
	for _, want := range []string{"theme-init.js", "/api/docs", "consoleHost", "broker.<domain>"} {
		if !strings.Contains(admin, want) {
			t.Fatalf("docs/administration.md missing %q", want)
		}
	}

	arch := read("docs", "architecture.md")
	for _, want := range []string{"MiniCloud Message Broker", "consoleHost", "shared/broker/use"} {
		if !strings.Contains(arch, want) {
			t.Fatalf("docs/architecture.md missing %q", want)
		}
	}

	home := read("docs", "README.md")
	for _, want := range []string{"MiniCloud Message Broker", "drive.<domain>", "thèmes sombre, clair et auto"} {
		if !strings.Contains(home, want) {
			t.Fatalf("docs/README.md missing %q", want)
		}
	}
}

func TestDeliveryDocsCoverForgejoPipelinesRegistryAndRelease(t *testing.T) {
	raw, err := os.ReadFile(repoFile("docs", "operations", "delivery.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{
		"MiniCloud Container Registry", "MiniCloud Delivery", "pipelines/agent",
		"pipelines-saas-agents", "minicloud/pipelines-tasks", "PythonBuild@1",
		"GoBuild@1", "JavaBuild@1", "KotlinBuild@1", "RustBuild@1",
		"DotNetBuild@1", "NodeBuild@1", "NextBuild@1", "BunBuild@1",
		"StaticBuild@1", "ContainerBuild@1", "ReleaseAttest@1",
		"pipelines/ci/authorize", "pipelines/ci/attest", "release.json",
		"serviceConnectors", "probes", "imagePullSecret", "check-release",
		"workload-release-sync", "registry-gc", "image-gc",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("docs/operations/delivery.md missing %q", want)
		}
	}
	nav, err := os.ReadFile(repoFile("mkdocs.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(nav), "operations/delivery.md") {
		t.Fatal("mkdocs.yml missing operations/delivery.md nav entry")
	}
	example, err := os.ReadFile(repoFile("examples", "webapp-oci", "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"section = \"registry\"", "section = \"pipelines\"", "spec.release", "serviceConnectors", "probes"} {
		if want == "spec.release" {
			if !strings.Contains(string(example), "release = {") {
				t.Fatal("webapp-oci main.tf missing release block")
			}
			continue
		}
		if !strings.Contains(string(example), want) {
			t.Fatalf("examples/webapp-oci/main.tf missing %q", want)
		}
	}
}
