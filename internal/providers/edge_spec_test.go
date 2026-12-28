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
	valid := `{"image":"nginx:1.29","exposure":"public","host":"app.acme.example","edge":{"profile":"api","rateLimitPerMinute":1200,"maxUploadMb":64,"exceptions":[{"category":"sqli","path":"/search"}]}}`
	if err := resources.ValidateSpec(rt, json.RawMessage(valid)); err != nil {
		t.Fatalf("valid edge spec rejected: %v", err)
	}
	for _, invalid := range []string{
		`{"image":"x","edge":{"enabled":false}}`,
		`{"image":"x","edge":{"profile":"not-a-profile"}}`,
		`{"image":"x","edge":{"rateLimitPerMinute":0}}`,
		`{"image":"x","edge":{"maxUploadMb":5000}}`,
		`{"image":"x","edge":{"exceptions":[{"category":"ratelimit","path":"/"}]}}`,
		`{"image":"x","edge":{"exceptions":[{"category":"sqli","path":"relative"}]}}`,
		`{"image":"x","edge":{"exceptions":[{"category":"sqli"}]}}`,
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
