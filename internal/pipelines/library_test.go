package pipelines

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var pinnedImageRE = regexp.MustCompile(`@sha256:[0-9a-f]{64}`)

func TestPipelinesTasksLibraryLayoutAndContract(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "pipelines-tasks")
	workflowTasks := map[string]string{
		"build-python.yml": "PythonBuild@1",
		"build-go.yml":     "GoBuild@1",
		"build-java.yml":   "JavaBuild@1",
		"build-kotlin.yml": "KotlinBuild@1",
		"build-rust.yml":   "RustBuild@1",
		"build-dotnet.yml": "DotNetBuild@1",
		"build-node.yml":   "NodeBuild@1",
		"build-nextjs.yml": "NextBuild@1",
		"build-bun.yml":    "BunBuild@1",
		"build-static.yml": "StaticBuild@1",
		"build-oci.yml":    "ContainerBuild@1",
	}
	actionDirs := []string{
		"python-build", "go-build", "java-build", "kotlin-build", "rust-build", "dotnet-build",
		"node-build", "next-build", "bun-build", "static-build", "container-build", "release-attest",
	}
	for wf, task := range workflowTasks {
		raw, err := os.ReadFile(filepath.Join(root, ".forgejo", "workflows", wf))
		if err != nil {
			t.Fatalf("workflow %s: %v", wf, err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("workflow %s YAML invalide: %v", wf, err)
		}
		text := string(raw)
		for _, want := range []string{
			"workflow_call:", "image:", "required: true", "runs-on:", "id-token: write",
			"actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683",
			"repository: minicloud/pipelines-tasks",
			"./.minicloud-tasks/actions/release-attest", task,
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("workflow %s missing %q", wf, want)
			}
		}
	}
	for _, dir := range actionDirs {
		raw, err := os.ReadFile(filepath.Join(root, "actions", dir, "action.yml"))
		if err != nil {
			t.Fatalf("action %s: %v", dir, err)
		}
		var action struct {
			Name  string           `yaml:"name"`
			Runs  map[string]any   `yaml:"runs"`
			Steps []map[string]any `yaml:"runs.steps"`
		}
		if err := yaml.Unmarshal(raw, &action); err != nil {
			t.Fatalf("action %s YAML invalide: %v", dir, err)
		}
		if action.Name == "" || action.Runs["using"] != "composite" {
			t.Fatalf("action %s invalid: %+v", dir, action)
		}
		if !strings.Contains(string(raw), "image:") {
			t.Fatalf("action %s missing image input", dir)
		}
	}
	templates, err := filepath.Glob(filepath.Join(root, "templates", "*.Containerfile"))
	if err != nil || len(templates) < 12 {
		t.Fatalf("templates=%v err=%v", templates, err)
	}
	for _, path := range templates {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		fromCount, pinnedCount := 0, 0
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "FROM ") {
				fromCount++
				if pinnedImageRE.MatchString(line) {
					pinnedCount++
				}
			}
		}
		if fromCount == 0 || fromCount != pinnedCount {
			t.Fatalf("%s has unpinned FROM stage (%d/%d):\n%s", path, pinnedCount, fromCount, text)
		}
		for _, want := range []string{"USER ", "PORT", "SSL_CERT_FILE"} {
			if !strings.Contains(text, want) && !(want == "SSL_CERT_FILE" && strings.Contains(text, "NODE_EXTRA_CA_CERTS")) {
				t.Fatalf("%s missing %q", path, want)
			}
		}
		if strings.Contains(text, "USER root") || strings.Contains(text, "USER 0:0") {
			t.Fatalf("%s runs as root", path)
		}
	}
	for _, rel := range []string{"scripts/build-and-push.sh", "scripts/attest-release.sh"} {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("script %s: %v", rel, err)
		}
		if !strings.Contains(string(raw), "/pipelines/ci/") || !strings.Contains(string(raw), "OIDC") {
			t.Fatalf("script %s missing CI policy contract", rel)
		}
	}
	for _, rel := range []string{"helpers/msi.sh", "helpers/python/minicloud.py", "helpers/node/minicloud.mjs"} {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("helper %s: %v", rel, err)
		}
		if !strings.Contains(string(raw), "MINICLOUD_SERVICE_CONNECTORS_FILE") && !strings.Contains(string(raw), "IDENTITY_ENDPOINT") {
			t.Fatalf("helper %s missing contract env", rel)
		}
	}
	readme, _ := os.ReadFile(filepath.Join(root, "README.md"))
	for _, stack := range []string{"Python", "Go", "Java", "Kotlin", "Rust", ".NET", "Next", "Bun", "Static", "Container"} {
		if !strings.Contains(string(readme), stack) {
			t.Fatalf("README missing stack %s", stack)
		}
	}
}
