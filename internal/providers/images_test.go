package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func TestPinnedImageConstantsAreValid(t *testing.T) {
	cases := map[string]string{
		"postgres":   images.Postgres17,
		"mariadb":    images.MariaDB114,
		"valkey":     images.Valkey8,
		"memcached":  images.Memcached16,
		"artemis":    images.ActiveMQArtemis2570,
		"minio":      images.MinIO,
		"sync-in":    images.SyncInServer271,
		"onlyoffice": images.OnlyOfficeDocumentserver100001,
		"eurooffice": images.EuroOfficeDocumentserver931,
		"drawio":     images.Drawio3309,
		"forgejo":    images.Forgejo13,
		"wg-easy":    images.WGEasy15,
		"libredb":    images.LibreDBStudio250,
		"caddy":      images.Caddy210Alpine,
		"corvus":     images.CorvusGateway1122,
		"jitsi-web":  images.JitsiWeb,
		"prosody":    images.JitsiProsody,
		"jicofo":     images.JitsiJicofo,
		"jvb":        images.JitsiJVB,
	}
	for name, ref := range cases {
		if !strings.Contains(ref, "@sha256:") || !strings.Contains(ref, ":") {
			t.Fatalf("%s image must keep readable tag and sha256 digest: %q", name, ref)
		}
		if err := cloudruntime.ValidateImageRef(ref); err != nil {
			t.Fatalf("%s image rejected by runtime validation: %v", name, err)
		}
	}
	if DefaultStaticCaddyImage != images.Caddy210Alpine || cloudruntime.ValidateImageRef(DefaultStaticCaddyImage) != nil {
		t.Fatalf("catalog Caddy default is not pinned: %q", DefaultStaticCaddyImage)
	}
}

func TestProvidersRejectUnpinnedImages(t *testing.T) {
	_, rsvc, _, _, _ := setup(t)
	ctx := context.Background()
	cases := []struct {
		provider, kind string
		spec           map[string]any
	}{
		{"web", "static", map[string]any{"image": "docker.io/library/caddy:2.10-alpine", "storageGb": 1}},
		{"compute", "container-app", map[string]any{"image": "nginx:1.29", "port": 8080}},
	}
	for _, tc := range cases {
		prov, ok := rsvc.Provider(tc.provider, tc.kind)
		if !ok {
			t.Fatalf("provider %s/%s missing", tc.provider, tc.kind)
		}
		raw, _ := json.Marshal(tc.spec)
		r := domain.Resource{UID: "unpinned-" + tc.kind, Name: "unpinned", Provider: tc.provider, Type: tc.kind, TenantUID: "t1", Plan: "small", Spec: raw}
		if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-unpinned-" + tc.kind}, r); err == nil || !strings.Contains(strings.ToLower(err.Error()), "digest") {
			t.Fatalf("%s/%s accepted unpinned image or wrong error: %v", tc.provider, tc.kind, err)
		}
	}
}
