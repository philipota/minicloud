package pipelines

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPipelinesExamplesUseApprovedWorkflows verifies every shipped stack
// example uses a thin workflow_calls contract accepted by the CI policy with
// bounded inputs and the tenant/project image namespace.
func TestPipelinesExamplesUseApprovedWorkflows(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "pipelines-apps")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read examples: %v", err)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name(), ".forgejo", "workflows", "build.yml")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: missing thin workflow: %v", entry.Name(), err)
		}
		calls, err := ValidateCallerWorkflow(raw, []string{"v1"}, "acme", "prod")
		if err != nil {
			t.Fatalf("%s: invalid thin workflow: %v", entry.Name(), err)
		}
		if len(calls) != 1 || calls[0].Image == "" || calls[0].Task == "" {
			t.Fatalf("%s: unexpected calls=%+v", entry.Name(), calls)
		}
		seen[calls[0].Task] = true
	}
	for _, task := range []string{
		"PythonBuild@1", "GoBuild@1", "JavaBuild@1", "KotlinBuild@1",
		"RustBuild@1", "DotNetBuild@1", "NodeBuild@1", "BunBuild@1",
		"NextBuild@1", "StaticBuild@1", "ContainerBuild@1",
	} {
		if !seen[task] {
			t.Fatalf("no example covers task %s", task)
		}
	}
}

// TestPipelinesContainerfilesArePinnedAndNonRoot guards the build contract:
// every FROM image is digest-pinned and every runtime declares a non-root USER.
func TestPipelinesContainerfilesArePinnedAndNonRoot(t *testing.T) {
	roots := []string{
		filepath.Join("..", "..", "examples", "pipelines-tasks", "templates"),
		filepath.Join("..", "..", "examples", "pipelines-apps"),
	}
	var files []string
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && (d.Name() == "Containerfile" || filepath.Ext(d.Name()) == ".Containerfile") {
				files = append(files, path)
			}
			return nil
		})
	}
	if len(files) < 15 {
		t.Fatalf("expected standardized Containerfiles, found %d", len(files))
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		froms := 0
		user := false
		lines := splitLines(string(raw))
		for _, line := range lines {
			trimmed := trimSpace(line)
			if hasPrefixFold(trimmed, "FROM ") {
				froms++
				if !contains(trimmed, "@sha256:") {
					t.Errorf("%s: unpinned FROM: %s", path, trimmed)
				}
			}
			if hasPrefixFold(trimmed, "USER ") && !contains(trimmed, "root") {
				user = true
			}
		}
		if froms == 0 {
			t.Errorf("%s: no FROM", path)
		}
		if !user {
			t.Errorf("%s: missing non-root USER", path)
		}
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && stringsEqualFold(s[:len(prefix)], prefix)
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func stringsEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'a' && ca <= 'z' {
			ca -= 32
		}
		if cb >= 'a' && cb <= 'z' {
			cb -= 32
		}
		if ca != cb {
			return false
		}
	}
	return true
}
