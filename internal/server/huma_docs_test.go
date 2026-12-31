package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/version"
)

func TestHumaOpenAPIExposesV1VersionAndSecurityScheme(t *testing.T) {
	e := newEnv(t)
	status, doc, _ := e.do("GET", "/api/v1/openapi.json", "", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("openapi status=%d", status)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("openapi version=%v", doc["openapi"])
	}
	info, _ := doc["info"].(map[string]any)
	if info["version"] != version.Version {
		t.Fatalf("info.version=%v want %s", info["version"], version.Version)
	}
	components, _ := doc["components"].(map[string]any)
	schemes, _ := components["securitySchemes"].(map[string]any)
	if schemes["bearerAuth"] == nil || schemes["cookieAuth"] == nil {
		t.Fatalf("security schemes missing: %v", schemes)
	}
	paths, _ := doc["paths"].(map[string]any)
	if paths["/api/v1/health"] == nil {
		t.Fatalf("health path missing from OpenAPI")
	}
}

func TestAPIDocsServesSelfHostedSwaggerUIAndVersionSelector(t *testing.T) {
	e := newEnv(t)
	resp, err := http.Get(e.ts.URL + "/api/docs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("api docs status=%d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	body := string(raw)
	if !strings.Contains(body, "/api/docs/assets/swagger-ui-bundle.js") {
		t.Fatalf("api docs missing local Swagger UI asset")
	}
	if strings.Contains(body, "unpkg.com") || strings.Contains(body, "https://") {
		t.Fatalf("api docs must not reference external assets")
	}
	if !strings.Contains(body, `data-spec-url="/api/v1/openapi.json"`) || !strings.Contains(body, `data-version="v1"`) {
		t.Fatalf("api docs config attributes missing")
	}
	if strings.Contains(body, "<script>") {
		t.Fatalf("api docs must not use inline script under strict CSP")
	}
	if !strings.Contains(body, `data-versions="[{&#34;version&#34;:&#34;v1&#34;`) {
		t.Fatalf("api docs versions attribute must be HTML-escaped: %s", body)
	}
	if got := strings.Count(body, `<option value="v1"`); got != 1 {
		t.Fatalf("api docs must render exactly one v1 option, got %d", got)
	}
	respScript, err := http.Get(e.ts.URL + "/api/docs/assets/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	defer respScript.Body.Close()
	if respScript.StatusCode != http.StatusOK {
		t.Fatalf("docs.js status=%d", respScript.StatusCode)
	}
	scriptRaw, _ := io.ReadAll(respScript.Body)
	script := string(scriptRaw)
	if strings.Contains(script, `createElement("option")`) || strings.Contains(script, `appendChild(option)`) {
		t.Fatalf("docs.js must not append a duplicate version option from data-versions")
	}
	status, versions, _ := e.do("GET", "/api/docs/versions", "", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("versions status=%d", status)
	}
	items, _ := versions["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("versions=%v", versions)
	}
	first, _ := items[0].(map[string]any)
	if first["version"] != "v1" || first["url"] != "/api/v1/openapi.json" {
		t.Fatalf("version item=%v", first)
	}
	respAsset, err := http.Get(e.ts.URL + "/api/docs/assets/swagger-ui.css")
	if err != nil {
		t.Fatal(err)
	}
	defer respAsset.Body.Close()
	if respAsset.StatusCode != http.StatusOK {
		t.Fatalf("swagger asset status=%d", respAsset.StatusCode)
	}
}

func TestHumaOpenAPIServesYAML(t *testing.T) {
	e := newEnv(t)
	resp, err := http.Get(e.ts.URL + "/api/v1/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("openapi yaml status=%d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(raw), "openapi: 3.1.0") {
		t.Fatalf("unexpected yaml: %s", string(raw[:min(len(raw), 120)]))
	}
}

func TestHumaOpenAPIGenericRequestAndResponseSchemas(t *testing.T) {
	e := newEnv(t)
	status, doc, _ := e.do("GET", "/api/v1/openapi.json", "", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("openapi status=%d", status)
	}
	paths, _ := doc["paths"].(map[string]any)
	projects, _ := paths["/api/v1/tenants/{tenant}/projects"].(map[string]any)
	post, _ := projects["post"].(map[string]any)
	if post["requestBody"] == nil {
		t.Fatalf("POST projects missing requestBody schema: %v", post)
	}
	responses, _ := post["responses"].(map[string]any)
	if responses["200"] == nil {
		t.Fatalf("POST projects missing 200 response: %v", responses)
	}
	tags, _ := post["tags"].([]any)
	if len(tags) == 0 || tags[0] != "resources" {
		t.Fatalf("POST projects tags=%v want resources", tags)
	}
}
