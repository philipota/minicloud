package providers

import (
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func workloadProbePath(spec *containerProbesSpec, release bool) string {
	if spec != nil {
		if spec.Readiness != nil && strings.TrimSpace(spec.Readiness.Path) != "" {
			return strings.TrimSpace(spec.Readiness.Path)
		}
		if strings.TrimSpace(spec.Path) != "" {
			return strings.TrimSpace(spec.Path)
		}
	}
	if release {
		return "/healthz"
	}
	return ""
}

func probeWorkloadHTTP(stateDir string, port int, path string) error {
	if port <= 0 {
		return fmt.Errorf("probe: port invalide: %d", port)
	}
	if strings.TrimSpace(path) == "" {
		path = "/"
	}
	scheme := "http"
	if strings.TrimSpace(stateDir) != "" {
		scheme = "https"
	}
	probeURL, err := containerProbeURL(scheme, port, path)
	if err != nil {
		return err
	}
	client := providerHTTPClient(stateDir, 2*time.Second)
	var lastErr error
	for attempt := 0; attempt < 20; attempt++ {
		resp, err := client.Get(probeURL.String())
		if err != nil {
			lastErr = fmt.Errorf("probe %s: %w", probeURL.Path, err)
			time.Sleep(500 * time.Millisecond)
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("probe %s: HTTP %d", probeURL.Path, resp.StatusCode)
			time.Sleep(500 * time.Millisecond)
			continue
		}
		return nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("probe %s: échec", probeURL.Path)
	}
	return lastErr
}

func previousHealthyImage(r domain.Resource, current string) string {
	for _, key := range []string{"lastHealthyImage", "image"} {
		if value, _ := r.Outputs[key].(string); strings.TrimSpace(value) != "" && strings.TrimSpace(value) != current {
			if cloudruntime.ValidateImageRef(strings.TrimSpace(value)) == nil {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}
