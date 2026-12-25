package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// TestProviderHostBootstrapLifecycle drives the registered host installation
// resource through the provider's ConfigureContextFunc using a fake transport:
// configure (host-only, no API credentials) -> apply -> read -> destroy.
func TestProviderHostBootstrapLifecycle(t *testing.T) {
	p := Provider()
	cfg := schema.TestResourceDataRaw(t, p.Schema, map[string]any{
		"host": []any{map[string]any{
			"transport": "local",
			"prefix":    "/opt/minicloud",
			"state_dir": t.TempDir(),
		}},
	})
	metaI, diags := p.ConfigureContextFunc(context.Background(), cfg)
	if diags.HasError() {
		t.Fatalf("configure diags = %v", diags)
	}
	meta, ok := metaI.(*providerMeta)
	if !ok {
		t.Fatalf("configured meta = %T, want *providerMeta", metaI)
	}
	if meta.host == nil {
		t.Fatal("host-only configure did not create a host transport")
	}
	if meta.client != nil {
		t.Fatal("host-only configure must not create an API client before setup")
	}
	configuredHost := meta.host
	t.Cleanup(func() { _ = configuredHost.Close() })

	// Swap in the shared fake transport after configure so the test never
	// touches a real host path.
	ft := newFakeTransport()
	meta.host = ft

	const (
		prefix   = "/opt/minicloud"
		stateDir = "/var/lib/minicloud"
	)
	healthy := true
	ft.install = statusJSON(prefix, "1.0.0", "", "https://example.test", &healthy)
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")

	res := p.ResourcesMap["minicloud_host_installation"]
	if res == nil {
		t.Fatal("missing minicloud_host_installation resource")
	}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"prefix":        prefix,
		"state_dir":     stateDir,
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       false,
		"service_state": "stopped",
	})
	ctx := context.Background()

	if diags := res.CreateContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if d.Id() != prefix {
		t.Fatalf("id = %q, want %q", d.Id(), prefix)
	}
	if got := d.Get("current_version").(string); got != "1.0.0" {
		t.Fatalf("current_version = %q, want 1.0.0", got)
	}
	if runs := ft.runsWithSub("install"); len(runs) != 1 {
		t.Fatalf("install runs = %d, want 1", len(runs))
	}

	ft.existing[filepath.Join(prefix, "current", "bin", "minicloudctl")] = true
	ft.status = statusJSON(prefix, "1.0.0", "", "https://example.test", &healthy)
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("read diags = %v", diags)
	}
	if d.Id() != prefix {
		t.Fatalf("read cleared id = %q", d.Id())
	}

	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if d.Id() != "" {
		t.Fatalf("delete did not clear id: %q", d.Id())
	}
	if !ft.removedContains(prefix) {
		t.Fatalf("destroy did not remove prefix %q", prefix)
	}
	if ft.removedContains(stateDir) {
		t.Fatalf("destroy must preserve state dir %q by default", stateDir)
	}
}
