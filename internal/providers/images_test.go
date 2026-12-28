package providers

import (
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func TestDefaultStaticCaddyImageIsPinned(t *testing.T) {
	if !strings.Contains(DefaultStaticCaddyImage, ":2.10-alpine@sha256:") {
		t.Fatalf("static Caddy image must keep readable tag and digest: %q", DefaultStaticCaddyImage)
	}
	if err := cloudruntime.ValidateImageRef(DefaultStaticCaddyImage); err != nil {
		t.Fatalf("pinned static Caddy image rejected: %v", err)
	}
}
