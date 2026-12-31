package providers

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestSecretEnvPolicyRejectsUnknownEnv verifies that an env-only secret whose
// name is not in the provider allowlist is rejected, and that the error names
// only the environment variable (never its value).
func TestSecretEnvPolicyRejectsUnknownEnv(t *testing.T) {
	err := ValidateSecretEnvPolicy("db", "postgresql", map[string]string{"HACKED_SECRET": "s3cret-value"})
	if err == nil {
		t.Fatal("expected unknown env secret to be rejected")
	}
	if !strings.Contains(err.Error(), "HACKED_SECRET") {
		t.Fatalf("error must name the offending env: %v", err)
	}
	if strings.Contains(err.Error(), "s3cret-value") {
		t.Fatalf("error must never expose the secret value: %v", err)
	}
}

// TestSecretEnvPolicyAcceptsAllowlisted verifies that a genuinely allowlisted
// env-only secret passes the policy.
func TestSecretEnvPolicyAcceptsAllowlisted(t *testing.T) {
	if err := ValidateSecretEnvPolicy("db", "postgresql", map[string]string{"POSTGRES_PASSWORD": "s3cret-value"}); err != nil {
		t.Fatalf("allowlisted env secret rejected: %v", err)
	}
}

// TestSecretEnvPolicyPlatformAllowlistEnforced verifies the platform manager
// allowlist: an allowlisted component env is accepted and an unknown one is
// rejected without leaking the value.
func TestSecretEnvPolicyPlatformAllowlistEnforced(t *testing.T) {
	if err := ValidatePlatformSecretEnv("chat", map[string]string{"CHAT_BACKEND_TOKEN": "t0ken"}); err != nil {
		t.Fatalf("allowlisted platform env rejected: %v", err)
	}
	err := ValidatePlatformSecretEnv("chat", map[string]string{"EVIL_SECRET": "s3cret-value"})
	if err == nil {
		t.Fatal("expected unknown platform env secret to be rejected")
	}
	if !strings.Contains(err.Error(), "EVIL_SECRET") {
		t.Fatalf("error must name the offending env: %v", err)
	}
	if strings.Contains(err.Error(), "s3cret-value") {
		t.Fatalf("error must never expose the secret value: %v", err)
	}
}

// TestSecretEnvPolicyErrorNamesEnvOnly verifies the error shape across both
// policy functions: it contains the env name and never the value.
func TestSecretEnvPolicyErrorNamesEnvOnly(t *testing.T) {
	err := ValidateSecretEnvPolicy("sql", "mariadb", map[string]string{"LEAKED_PASSWORD": "value-42"})
	if err == nil {
		t.Fatal("expected rejection")
	}
	if !strings.Contains(err.Error(), "LEAKED_PASSWORD") || strings.Contains(err.Error(), "value-42") {
		t.Fatalf("unexpected error shape: %v", err)
	}
}

// TestSecretEnvPolicySidecarEnforced closes the provider-sidecar enforcement
// gap: a provider-injected sidecar SecretEnv (storage/drive sidecar db
// MARIADB_ROOT_PASSWORD) is allowlisted, while any unknown sidecar env secret
// is rejected without leaking its value.
func TestSecretEnvPolicySidecarEnforced(t *testing.T) {
	if err := ValidateSidecarSecretEnvPolicy("storage", "drive", "db", map[string]string{"MARIADB_ROOT_PASSWORD": "r00t"}); err != nil {
		t.Fatalf("allowlisted sidecar env rejected: %v", err)
	}
	err := ValidateSidecarSecretEnvPolicy("storage", "drive", "db", map[string]string{"INJECTED_PASSWORD": "s3cret-value"})
	if err == nil {
		t.Fatal("expected unknown sidecar env secret to be rejected")
	}
	if !strings.Contains(err.Error(), "INJECTED_PASSWORD") {
		t.Fatalf("error must name the offending env: %v", err)
	}
	if strings.Contains(err.Error(), "s3cret-value") {
		t.Fatalf("error must never expose the secret value: %v", err)
	}
	// The same name in the wrong sidecar (or absent sidecar) is not allowed.
	if err := ValidateSidecarSecretEnvPolicy("storage", "drive", "app", map[string]string{"MARIADB_ROOT_PASSWORD": "x"}); err == nil {
		t.Fatal("expected sidecar name to be part of the allowlist key")
	}
}

// TestSecretEnvPolicyAllRestartRequired asserts the final env-only inventory is
// uniformly restart-required: no remaining env-only exception may claim a
// reload without restart.
func TestSecretEnvPolicyAllRestartRequired(t *testing.T) {
	for key, entry := range secretEnvAllowlist() {
		if !entry.RestartRequired {
			t.Fatalf("provider allowlist %s: RestartRequired must be true", key)
		}
		if entry.Reason == "" {
			t.Fatalf("provider allowlist %s: missing reason", key)
		}
	}
	for key, entry := range platformSecretEnvAllowlist() {
		if !entry.RestartRequired {
			t.Fatalf("platform allowlist %s: RestartRequired must be true", key)
		}
	}
	for key, entry := range sidecarSecretEnvAllowlist() {
		if !entry.RestartRequired {
			t.Fatalf("sidecar allowlist %s: RestartRequired must be true", key)
		}
	}
}

// backtickToken extracts the first backtick-quoted token from a markdown cell,
// e.g. "`db` (MariaDB embarqué)" -> "db". Cells without a backtick return the
// trimmed cell verbatim.
func backtickToken(cell string) string {
	start := strings.Index(cell, "`")
	if start < 0 {
		return strings.TrimSpace(cell)
	}
	end := strings.Index(cell[start+1:], "`")
	if end < 0 {
		return strings.TrimSpace(cell)
	}
	return cell[start+1 : start+1+end]
}

// splitTableRow splits a markdown table line by '|', trims each cell and drops
// the leading/trailing empty cells introduced by the row delimiters.
func splitTableRow(line string) []string {
	parts := strings.Split(line, "|")
	cells := make([]string, 0, len(parts))
	for _, p := range parts {
		cells = append(cells, strings.TrimSpace(p))
	}
	if len(cells) > 0 && cells[0] == "" {
		cells = cells[1:]
	}
	if len(cells) > 0 && cells[len(cells)-1] == "" {
		cells = cells[:len(cells)-1]
	}
	return cells
}

// docAllowlistKeys parses docs/operations/secret-env-exceptions.md and returns
// the set of exception keys described by its tables. The key scheme mirrors the
// Go allowlists:
//   - section 1 (provider main, header has "Source"):   provider/type/ENV
//   - section 2 (platform, header has "Composant"):      component/ENV
//   - section 3 (provider sidecar, header has "Sidecar"): provider/type/sidecar/ENV
func docAllowlistKeys(t *testing.T) map[string]bool {
	t.Helper()
	docPath := filepath.Join("..", "..", "docs", "operations", "secret-env-exceptions.md")
	raw, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("read doc: %v", err)
	}
	keys := map[string]bool{}
	section := ""
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			continue
		}
		cells := splitTableRow(line)
		if len(cells) < 2 {
			continue
		}
		// Skip the markdown separator row (|---|---|...).
		if strings.Trim(cells[0], "-") == "" {
			continue
		}
		joined := strings.Join(cells, " ")
		if strings.Contains(joined, "restartRequired") {
			// Header row: classify the table by its distinctive column.
			switch {
			case strings.Contains(joined, "Composant"):
				section = "platform"
			case strings.Contains(joined, "Sidecar"):
				section = "sidecar"
			default:
				section = "provider"
			}
			continue
		}
		if section == "" {
			continue
		}
		switch section {
		case "provider":
			keys[backtickToken(cells[0])+"/"+backtickToken(cells[1])] = true
		case "platform":
			keys[backtickToken(cells[0])+"/"+backtickToken(cells[2])] = true
		case "sidecar":
			keys[backtickToken(cells[0])+"/"+backtickToken(cells[1])+"/"+backtickToken(cells[2])] = true
		}
	}
	return keys
}

// codeAllowlistKeys returns the canonical key set from the Go allowlists, the
// source of truth the documentation must mirror exactly.
func codeAllowlistKeys() map[string]bool {
	keys := map[string]bool{}
	for key := range secretEnvAllowlist() {
		keys[key] = true
	}
	for key := range platformSecretEnvAllowlist() {
		keys[key] = true
	}
	for key := range sidecarSecretEnvAllowlist() {
		keys[key] = true
	}
	return keys
}

func sortedKeySet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestSecretEnvPolicyDocsMatch verifies the operations inventory
// (docs/operations/secret-env-exceptions.md) mirrors the Go allowlists exactly,
// in both directions: a new allowlist entry missing from the doc fails, and a
// doc row without a matching allowlist entry fails.
func TestSecretEnvPolicyDocsMatch(t *testing.T) {
	doc := docAllowlistKeys(t)
	code := codeAllowlistKeys()
	if len(doc) != len(code) {
		t.Fatalf("doc has %d keys, allowlist has %d keys\nonly-in-doc: %v\nonly-in-allowlist: %v",
			len(doc), len(code), sortedKeySet(diffKeys(doc, code)), sortedKeySet(diffKeys(code, doc)))
	}
	for key := range code {
		if !doc[key] {
			t.Fatalf("allowlist key %q missing from docs", key)
		}
	}
	for key := range doc {
		if !code[key] {
			t.Fatalf("doc key %q not in allowlist", key)
		}
	}
}

func diffKeys(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		if !b[k] {
			out[k] = true
		}
	}
	return out
}
