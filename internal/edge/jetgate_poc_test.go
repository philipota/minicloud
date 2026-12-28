package edge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJetgatePOCConfigIsStrictlyLoopbackAndNotProduction(t *testing.T) {
	dir := t.TempDir()
	cfg := JetgatePOCConfig{
		Host: "poc.example.test", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, StateDir: dir,
	}
	rendered, err := RenderJetgatePOCConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"poc.example.test {", "listen 127.0.0.1:18090", "app 127.0.0.1:18080", "isolated POC"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("Jetgate POC config missing %q:\n%s", want, rendered)
		}
	}
	path, err := WriteJetgatePOCConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 || filepath.Dir(path) != filepath.Join(dir, "jetgate-poc") {
		t.Fatalf("POC path=%s mode=%o", path, info.Mode().Perm())
	}
	for _, bad := range []JetgatePOCConfig{
		{Host: "poc.example.test", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, Listen: "0.0.0.0:18090", StateDir: dir},
		{Host: "poc.example.test", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, Listen: "127.0.0.1:80", StateDir: dir},
		{Host: "poc.example.test", UpstreamHost: "203.0.113.10", UpstreamPort: 18080, StateDir: dir},
		{Host: "bad host", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, StateDir: dir},
		{Host: "poc.example.test", UpstreamHost: "127.0.0.1", UpstreamPort: 0, StateDir: dir},
	} {
		if _, err := RenderJetgatePOCConfig(bad); err == nil {
			t.Fatalf("unsafe POC config accepted: %+v", bad)
		}
	}
	// Jetgate must stay out of the production chain until validated.
	if _, err := NewJetgateAdapter().Bootstrap(nil); err == nil {
		t.Fatal("Jetgate adapter must fail closed")
	}
}
