package providers

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func TestContainerAppProbePathRejectsSSRFInputs(t *testing.T) {
	p := &containerAppProvider{}
	for _, path := range []string{
		"healthz",
		"http://169.254.169.254/latest/meta-data",
		"//169.254.169.254/latest",
		"/@169.254.169.254/",
		"/healthz?target=http://169.254.169.254",
		"/healthz#fragment",
		"/healthz\r\nX-Injected: true",
		"/../admin",
		"/healthz\x00",
		"/healthz\\..\\admin",
	} {
		raw, _ := json.Marshal(map[string]any{
			"image":  "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
			"probes": map[string]any{"path": path},
		})
		if _, err := p.parse(domain.Resource{Spec: raw}); err == nil {
			t.Fatalf("probe path %q accepted", path)
		}
		if _, err := containerProbeURL("http", 8080, path); err == nil {
			t.Fatalf("probe URL for path %q accepted", path)
		}
	}

	u, err := containerProbeURL("http", 8080, "/healthz")
	if err != nil {
		t.Fatalf("valid probe URL rejected: %v", err)
	}
	if u.Scheme != "http" || u.Host != "127.0.0.1:8080" || u.Path != "/healthz" {
		t.Fatalf("unexpected probe URL: %s", u.String())
	}
}

func TestContainerAppInvalidProbeDoesNotDial(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	addr := listener.Addr().(*net.TCPAddr)
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()

	raw, _ := json.Marshal(map[string]any{
		"image":  "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		"probes": map[string]any{"path": "http://169.254.169.254/latest"},
	})
	p := &containerAppProvider{rt: &fakeRuntime{}}
	_, err = p.Observe(context.Background(), domain.Resource{
		UID: "container-probe", Spec: raw,
		Outputs: map[string]any{"port": float64(addr.Port)},
	})
	if err != nil {
		t.Fatalf("Observe invalid probe: %v", err)
	}
	select {
	case conn := <-accepted:
		_ = conn.Close()
		t.Fatal("invalid probe performed an outgoing connection")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestContainerAppValidProbePathAllowed(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{
		"image":  "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		"probes": map[string]any{"path": "/healthz"},
	})
	p := &containerAppProvider{}
	spec, err := p.parse(domain.Resource{Spec: raw})
	if err != nil {
		t.Fatalf("valid probe rejected: %v", err)
	}
	if !strings.HasPrefix(spec.Probes.Path, "/") || spec.Probes.Path != "/healthz" {
		t.Fatalf("probe path=%q", spec.Probes.Path)
	}
}
