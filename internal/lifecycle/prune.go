package lifecycle

import (
	"os"
	"path/filepath"
	"strings"
)

// pruneReleaseDirs keeps only the current and previous release directories
// (plus any explicitly listed extra versions). Stale staging/old directories
// left by interrupted updates are removed as well.
func pruneReleaseDirs(prefix string, extra ...string) {
	keep := map[string]bool{}
	for _, name := range extra {
		if v := strings.TrimSpace(name); v != "" {
			keep[v] = true
		}
	}
	for _, link := range []string{"current", "previous"} {
		if v, err := currentVersionLink(prefix, link); err == nil && strings.TrimSpace(v) != "" {
			keep[v] = true
		}
	}
	entries, err := os.ReadDir(filepath.Join(prefix, "releases"))
	if err != nil {
		return
	}
	releases := filepath.Join(prefix, "releases")
	for _, entry := range entries {
		name := entry.Name()
		if keep[name] {
			continue
		}
		_ = os.RemoveAll(filepath.Join(releases, name))
	}
}

// pruneProviderVersions keeps only the explicitly listed provider versions in
// the OpenTofu filesystem mirror.
func pruneProviderVersions(to string, keep ...string) {
	keepSet := map[string]bool{}
	for _, name := range keep {
		if v := strings.TrimPrefix(strings.TrimSpace(name), "v"); v != "" {
			keepSet[v] = true
		}
	}
	base := filepath.Join(to, "registry.opentofu.org", "minicloud", "minicloud")
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if keepSet[entry.Name()] {
			continue
		}
		_ = os.RemoveAll(filepath.Join(base, entry.Name()))
	}
}
