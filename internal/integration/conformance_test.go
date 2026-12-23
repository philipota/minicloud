package integration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type conformanceRuntime struct{}

func (conformanceRuntime) Ensure(_ context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	ports := map[string]int{}
	for i, p := range spec.Ports {
		ports[p.Name] = 16000 + i
	}
	return cloudruntime.ObservedState{Running: true, HostPorts: ports}, nil
}
func (conformanceRuntime) Observe(context.Context, string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (conformanceRuntime) Delete(context.Context, string) error                  { return nil }
func (conformanceRuntime) Logs(context.Context, string, int) ([]string, error) { return nil, nil }

func conformanceFixture(t *testing.T) (*catalog.Registry, *resources.Service) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	if err := providers.RegisterAll(cat, rsvc, conformanceRuntime{}, sec, st, dir); err != nil {
		t.Fatal(err)
	}
	return cat, rsvc
}

func parseMarkdownTable(t *testing.T, path string) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	rows := map[string][]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") || strings.Contains(line, "---") {
			continue
		}
		parts := strings.Split(strings.Trim(line, "|"), "|")
		if len(parts) < 2 {
			continue
		}
		key := strings.Trim(strings.TrimSpace(parts[0]), "` ")
		if key == "" || strings.EqualFold(key, "type") || strings.EqualFold(key, "capacité") || strings.EqualFold(key, "capacity") {
			continue
		}
		cells := make([]string, 0, len(parts)-1)
		for _, p := range parts[1:] {
			cells = append(cells, strings.TrimSpace(p))
		}
		rows[key] = cells
	}
	return rows
}

func repoFile(parts ...string) string {
	all := append([]string{"..", ".."}, parts...)
	return filepath.Join(all...)
}

func runResourceConformance(t *testing.T, rt catalog.ResourceType, rsvc *resources.Service) {
	t.Helper()
	key := rt.Provider + "/" + rt.Kind
	if rt.Service == "" || rt.ServiceVersion == "" || rt.Name == "" || rt.Description == "" || len(rt.Capabilities) == 0 {
		t.Errorf("%s: incomplete public service metadata: %+v", key, rt)
	}
	if len(rt.Plans) == 0 {
		t.Errorf("%s: no plans defined", key)
	}
	var schema map[string]any
	if err := json.Unmarshal(rt.SpecSchema, &schema); err != nil {
		t.Errorf("%s: invalid spec schema: %v", key, err)
	} else if ap, ok := schema["additionalProperties"].(bool); !ok || ap {
		t.Errorf("%s: spec schema must set additionalProperties:false", key)
	}
	if _, ok := rsvc.Provider(rt.Provider, rt.Kind); !ok {
		t.Errorf("%s: provider not registered", key)
	}
}

func TestResourceConformanceMatrixCoversCatalog(t *testing.T) {
	cat, rsvc := conformanceFixture(t)
	matrix := parseMarkdownTable(t, repoFile("docs", "reference", "resource-conformance-matrix.md"))
	visible := cat.List()
	if len(visible) == 0 {
		t.Fatal("no visible catalog types")
	}
	families := map[string]bool{}
	for _, rt := range visible {
		key := rt.Provider + "/" + rt.Kind
		row, ok := matrix[key]
		if !ok {
			t.Errorf("visible catalog type %s missing from resource conformance matrix", key)
			continue
		}
		if len(row) < 7 {
			t.Errorf("%s: matrix row must have TLS, MSI/SPN, secrets, actions/backup, protocols/endpoints, engine/OSS, replacement/legacy, tests columns: %v", key, row)
		}
		for i, cell := range row {
			if strings.TrimSpace(cell) == "" || strings.Contains(strings.ToUpper(cell), "TODO") {
				t.Errorf("%s: matrix cell %d is empty or TODO", key, i)
			}
		}
		families[rt.Service] = true
		runResourceConformance(t, rt, rsvc)
	}
	for _, required := range []string{"sql", "s3", "drive", "git", "messaging", "vpn", "web", "dns", "container-app", "vault", "notify"} {
		if !families[required] {
			t.Errorf("catalog smoke family %q missing (present services: %v)", required, families)
		}
	}
}
