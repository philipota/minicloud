package providers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestServiceConnectorValidationAndOutputSanitization(t *testing.T) {
	if err := validateServiceConnectors([]serviceConnectorSpec{{Name: "db", Resource: "app-db"}}); err != nil {
		t.Fatalf("valid connector rejected: %v", err)
	}
	for _, bad := range [][]serviceConnectorSpec{
		{{Name: "", Resource: "db"}},
		{{Name: "db", Resource: ""}},
		{{Name: "db", Resource: "db"}, {Name: "db", Resource: "other"}},
		{{Name: "db", Resource: "../escape"}},
	} {
		if err := validateServiceConnectors(bad); err == nil {
			t.Fatalf("invalid connectors accepted: %+v", bad)
		}
	}
	raw := sanitizeConnectorOutputs(map[string]any{
		"host": "127.0.0.1", "port": 5432, "database": "app",
		"password": "secret", "clientSecret": "secret", "accessToken": "secret",
		"privateKey": "secret", "credentials": map[string]any{"a": "b"},
		"nested": map[string]any{"url": "https://x", "token": "secret"},
	})
	if _, ok := raw["password"]; ok {
		t.Fatal("password output retained")
	}
	for _, key := range []string{"clientSecret", "accessToken", "privateKey", "credentials"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("sensitive key %s retained", key)
		}
	}
	nested, _ := raw["nested"].(map[string]any)
	if _, ok := nested["token"]; ok {
		t.Fatal("nested token retained")
	}
	if nested["url"] != "https://x" {
		t.Fatalf("nested non-secret lost: %v", nested)
	}
}

func TestContainerAppParseServiceConnectorsPullsAndProbes(t *testing.T) {
	p := &containerAppProvider{}
	valid := map[string]any{
		"image": "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		"port":  8080, "vault": "secrets", "imagePullSecret": "registry-pull",
		"serviceConnectors": []map[string]any{{"name": "db", "resource": "app-db"}},
		"probes": map[string]any{
			"path": "/healthz", "initialDelaySeconds": 2, "periodSeconds": 5, "timeoutSeconds": 1, "failureThreshold": 3,
			"readiness": map[string]any{"path": "/readyz", "port": 8080},
		},
	}
	raw, _ := json.Marshal(valid)
	spec, err := p.parse(domain.Resource{Spec: raw})
	if err != nil {
		t.Fatalf("valid workload spec rejected: %v", err)
	}
	if len(spec.ServiceConnectors) != 1 || spec.ImagePullSecret != "registry-pull" || spec.Probes.Readiness == nil {
		t.Fatalf("parsed spec=%+v", spec)
	}

	for _, mutate := range []func(map[string]any){
		func(m map[string]any) { m["probes"].(map[string]any)["periodSeconds"] = -1 },
		func(m map[string]any) { m["probes"].(map[string]any)["readiness"] = map[string]any{"path": "bad"} },
		func(m map[string]any) { m["serviceConnectors"] = []map[string]any{{"name": "db"}} },
	} {
		m := map[string]any{}
		for k, v := range valid {
			m[k] = v
		}
		probeCopy := map[string]any{}
		for k, v := range valid["probes"].(map[string]any) {
			probeCopy[k] = v
		}
		m["probes"] = probeCopy
		mutate(m)
		raw, _ := json.Marshal(m)
		if _, err := p.parse(domain.Resource{Spec: raw}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "probe") && !strings.Contains(strings.ToLower(err.Error()), "connector") {
			t.Fatalf("invalid spec accepted: %+v err=%v", m, err)
		}
	}
}

func TestWorkloadRegistryNormalizesLegacyHostToCanonicalEndpoint(t *testing.T) {
	stateDir := t.TempDir()
	deployment := `{"resourceUid":"platform-registry","hostPort":15033,"realm":"https://minicloud.example/api/v1/registry/token","service":"registry.home.lab","endpoint":"registry.minicloud.example","baseUrl":"https://127.0.0.1:15033"}`
	if err := os.WriteFile(filepath.Join(stateDir, "platform-registry.json"), []byte(deployment), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := normalizeInternalRegistryImage(stateDir, "169.254.1.2:15033/acme/prod/web@sha256:abc"); got != "registry.minicloud.example/acme/prod/web@sha256:abc" {
		t.Fatalf("normalized legacy host=%q", got)
	}
	if got := normalizeInternalRegistryImage(stateDir, "127.0.0.1:15033/acme/prod/web"); got != "registry.minicloud.example/acme/prod/web" {
		t.Fatalf("normalized loopback host=%q", got)
	}
	if got := normalizeInternalRegistryImage(stateDir, "registry.minicloud.example/acme/prod/web"); got != "registry.minicloud.example/acme/prod/web" {
		t.Fatalf("canonical host altered=%q", got)
	}
	if host := internalRegistryHost(stateDir, "registry.minicloud.example/acme/prod/web"); host != "registry.minicloud.example" {
		t.Fatalf("canonical registry host=%q", host)
	}
	if host := internalRegistryHost(stateDir, "169.254.1.2:15033/acme/prod/web"); host != "registry.minicloud.example" {
		t.Fatalf("legacy registry host=%q", host)
	}
}
