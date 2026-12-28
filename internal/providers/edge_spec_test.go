package providers

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/resources"
)

func TestServiceSpecSchemaAllowsScopedEdgeOverrides(t *testing.T) {
	raw := serviceSpecSchema("compute", "container-app", nil)
	rt := catalog.ResourceType{Provider: "compute", Kind: "container-app", SpecSchema: raw}
	valid := `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"app.acme.example","edge":{"profile":"api","rateLimitPerMinute":1200,"maxUploadMb":64,"exceptions":[{"category":"sqli","path":"/search"}]}}`
	if err := resources.ValidateSpec(rt, json.RawMessage(valid)); err != nil {
		t.Fatalf("valid edge spec rejected: %v", err)
	}
	for _, invalid := range []string{
		`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","edge":{"enabled":false}}`,
		`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","edge":{"profile":"not-a-profile"}}`,
		`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","edge":{"rateLimitPerMinute":0}}`,
		`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","edge":{"maxUploadMb":5000}}`,
		`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","edge":{"exceptions":[{"category":"ratelimit","path":"/"}]}}`,
		`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","edge":{"exceptions":[{"category":"sqli","path":"relative"}]}}`,
		`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","edge":{"exceptions":[{"category":"sqli"}]}}`,
	} {
		if err := resources.ValidateSpec(rt, json.RawMessage(invalid)); err == nil {
			t.Fatalf("invalid edge spec accepted: %s", invalid)
		}
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	props := schema["properties"].(map[string]any)
	if _, ok := props["edge"]; !ok {
		t.Fatalf("schema missing edge property: %s", raw)
	}
	if strings.Contains(string(raw), `"enabled"`) {
		t.Fatalf("edge schema must not allow disabling TLS/WAF: %s", raw)
	}
}
