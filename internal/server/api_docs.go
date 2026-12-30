package server

import (
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/server/swaggerui"
)

func (s *Server) handleAPIDocs(w http.ResponseWriter, r *http.Request) {
	version := supportedAPIVersions[0]
	if requested := strings.TrimSpace(r.URL.Query().Get("version")); requested != "" {
		for _, candidate := range supportedAPIVersions {
			if candidate.Version == requested {
				version = candidate
				break
			}
		}
	}
	specURL := version.OpenAPIPath + ".json"
	html := fmt.Sprintf(`<!doctype html>
<html lang="fr">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>MiniCloud API · %s</title>
  <link rel="stylesheet" href="/api/docs/assets/swagger-ui.css">
  <style>
    body { margin: 0; background: #0b1220; color: #e8eef8; font-family: ui-sans-serif, system-ui, sans-serif; }
    .docs-bar { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; padding: 12px 16px; border-bottom: 1px solid #26344d; background: #111a2b; }
    .docs-bar strong { font-size: 15px; }
    .docs-bar label { color: #93a4bd; font-size: 13px; }
    .docs-bar select { background: #162238; color: #e8eef8; border: 1px solid #26344d; border-radius: 6px; padding: 6px 8px; }
    .docs-bar a { color: #5eead4; font-size: 13px; margin-left: auto; }
    .docs-hint { padding: 8px 16px; color: #93a4bd; font-size: 12px; border-bottom: 1px solid #1d2a40; }
    #swagger-ui { background: #fff; }
  </style>
</head>
<body data-version="%s" data-spec-url="%s" data-versions="%s">
  <div class="docs-bar">
    <strong>MiniCloud API</strong>
    <label for="api-version">Version</label>
    <select id="api-version" aria-label="Version de l'API">%s</select>
    <a href="/">Retour au portail</a>
  </div>
  <div class="docs-hint">Authentification : bouton Authorize Bearer (jeton MiniCloud Identity) ou session portail. Pour les mutations avec cookie de session, ajoutez l'en-tête <code>X-CSRF-Token</code>.</div>
  <div id="swagger-ui"></div>
  <script src="/api/docs/assets/docs.js" defer></script>
  <script src="/api/docs/assets/swagger-ui-bundle.js" defer></script>
</body>
</html>`, version.Version, version.Version, specURL, html.EscapeString(docsJSON(supportedAPIVersions)), func() string {
		var opts strings.Builder
		for _, v := range supportedAPIVersions {
			selected := ""
			if v.Version == version.Version {
				selected = " selected"
			}
			fmt.Fprintf(&opts, `<option value="%s"%s>%s</option>`, v.Version, selected, v.Version)
		}
		return opts.String()
	}())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(html))
}

func docsJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func (s *Server) handleAPIDocsVersions(w http.ResponseWriter, r *http.Request) {
	items := make([]map[string]string, 0, len(supportedAPIVersions))
	for _, v := range supportedAPIVersions {
		items = append(items, map[string]string{"version": v.Version, "url": v.OpenAPIPath + ".json"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAPIDocsAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/docs/assets/")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	if name == "swagger-ui.css" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
	} else if name == "swagger-ui-bundle.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
	} else if name == "docs.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(apiDocsScript))
		return
	} else {
		http.NotFound(w, r)
		return
	}
	raw, err := fs.ReadFile(swaggerui.Assets, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(raw)
}

const apiDocsScript = `(function () {
  var body = document.body;
  var versions = JSON.parse(body.dataset.versions || "[]");
  var selected = body.dataset.version || "";
  var specUrl = body.dataset.specUrl || "/api/v1/openapi.json";
  var select = document.getElementById("api-version");
  if (select) {
    versions.forEach(function (item) {
      var option = document.createElement("option");
      option.value = item.version;
      option.textContent = item.version;
      option.selected = item.version === selected;
      select.appendChild(option);
    });
    select.addEventListener("change", function () {
      var target = versions.find(function (item) { return item.version === select.value; });
      if (target) window.location.search = "?version=" + encodeURIComponent(target.version);
    });
  }
  function boot() {
    if (!window.SwaggerUIBundle) { window.setTimeout(boot, 50); return; }
    window.ui = SwaggerUIBundle({
      url: specUrl,
      dom_id: "#swagger-ui",
      deepLinking: true,
      persistAuthorization: true,
      tryItOutEnabled: true,
      displayRequestDuration: true
    });
  }
  boot();
})();`
