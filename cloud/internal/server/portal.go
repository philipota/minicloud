package server

import (
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/philipota/arp-homelab/cloud/portal"
)

func portalContentType(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	default:
		return "application/octet-stream"
	}
}

func (s *Server) servePortalIndex(w http.ResponseWriter) {
	raw, err := fs.ReadFile(portal.Build, "build/index.html")
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<!doctype html><html lang="fr"><meta charset="utf-8"><title>Mini Cloud</title><body style="font-family:system-ui;background:#08101f;color:#eef4ff;padding:2rem"><h1>Mini Cloud</h1><p>Portail non construit. Exécutez <code>cd cloud/portal && npm install && npm run build</code>.</p></body></html>`))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handlePortal(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "api" || strings.HasPrefix(p, "api/") {
		writeErr(w, http.StatusNotFound, "not_found", "route inconnue", nil)
		return
	}
	if p == "" || p == "index.html" {
		s.servePortalIndex(w)
		return
	}
	if !strings.Contains(p, "..") {
		if raw, err := fs.ReadFile(portal.Build, "build/"+p); err == nil {
			w.Header().Set("Content-Type", portalContentType(p))
			if strings.HasPrefix(p, "_app/immutable/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(raw)
			return
		}
	}
	if strings.HasPrefix(p, "_app/") || path.Ext(p) != "" {
		http.NotFound(w, r)
		return
	}
	s.servePortalIndex(w)
}

var inlineScriptRE = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)

func buildPortalCSP() string {
	sources := []string{"'self'"}
	if raw, err := fs.ReadFile(portal.Build, "build/index.html"); err == nil {
		for _, match := range inlineScriptRE.FindAllSubmatch(raw, -1) {
			if strings.Contains(strings.ToLower(string(match[1])), "src=") {
				continue
			}
			sum := sha256.Sum256(match[2])
			sources = append(sources, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
		}
	}
	return "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; script-src " + strings.Join(sources, " ") + "; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'"
}
