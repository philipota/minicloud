package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strings"

	assets "github.com/philipota/arp-homelab/portal/web"
)

var inlineScriptPattern = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)

func buildCSP(indexHTML []byte) string {
	scriptSources := []string{"'self'"}
	for _, match := range inlineScriptPattern.FindAllSubmatch(indexHTML, -1) {
		attrs := strings.ToLower(string(match[1]))
		if strings.Contains(attrs, "src=") {
			continue
		}
		sum := sha256.Sum256(match[2])
		scriptSources = append(scriptSources, fmt.Sprintf("'sha256-%s'", base64.StdEncoding.EncodeToString(sum[:])))
	}
	// SvelteKit's client runtime creates its visually hidden ARIA announcer with a
	// fixed style attribute. Allow only that exact style attribute by hash; script
	// and style elements stay self-only.
	const svelteAnnouncerStyleHash = "'sha256-S8qMpvofolR8Mpjy4kQvEm7m1q8clzU4dfDH0AmvZjo='"
	return "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; script-src " +
		strings.Join(scriptSources, " ") +
		"; style-src 'self'; style-src-attr 'unsafe-hashes' " + svelteAnnouncerStyleHash +
		"; img-src 'self' data:; font-src 'self'; connect-src 'self'"
}

func loadIndexHTML() ([]byte, error) {
	raw, err := assets.FS.ReadFile("build/index.html")
	if err != nil {
		return nil, fmt.Errorf("frontend SvelteKit introuvable dans build/index.html: %w", err)
	}
	return raw, nil
}

func loadErrorTemplate() (*template.Template, error) {
	raw, err := assets.FS.ReadFile("error.html")
	if err != nil {
		return nil, err
	}
	return template.New("error").Parse(string(raw))
}

func isSPARoute(path string) bool {
	if path == "" || path == "services" || path == "services/" || path == "architecture" || path == "account" || path == "identity" {
		return true
	}
	return strings.HasPrefix(path, "services/")
}

func isBlockedStatic(path string) bool {
	return strings.HasPrefix(path, "architecture-archify")
}

func contentTypeFor(name string) string {
	switch {
	case strings.HasSuffix(name, ".js"):
		return "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml"):
		return "application/yaml; charset=utf-8"
	case strings.HasSuffix(name, ".json"):
		return "application/json; charset=utf-8"
	case strings.HasSuffix(name, ".map"):
		return "application/json; charset=utf-8"
	case strings.HasSuffix(name, ".png"):
		return "image/png"
	case strings.HasSuffix(name, ".ico"):
		return "image/x-icon"
	case strings.HasSuffix(name, ".html"):
		return "text/html; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(s.indexHTML)
}

func (s *Server) handleFrontend(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "api/docs" {
		if _, ok := s.currentSession(r); !ok {
			s.redirect(w, r, http.StatusSeeOther, "/auth/login")
			return
		}
		s.serveSPA(w, r, http.StatusOK)
		return
	}
	if strings.HasPrefix(path, "api/") || path == "api" {
		writeAPIError(w, http.StatusNotFound, "not_found", "route inconnue")
		return
	}
	if strings.HasPrefix(path, "static/") {
		path = strings.TrimPrefix(path, "static/")
	}

	if isSPARoute(path) {
		if _, ok := s.currentSession(r); !ok {
			s.redirect(w, r, http.StatusSeeOther, "/auth/login")
			return
		}
		s.serveSPA(w, r, http.StatusOK)
		return
	}

	if path != "" && path != "index.html" && !isBlockedStatic(path) {
		if raw, err := assets.FS.ReadFile("build/" + path); err == nil {
			cacheControl := "public, max-age=3600"
			if strings.HasPrefix(path, "_app/immutable/") {
				cacheControl = "public, max-age=31536000, immutable"
			} else if path == "error.css" || path == "favicon.svg" {
				cacheControl = "no-cache"
			}
			w.Header().Set("Content-Type", contentTypeFor(path))
			w.Header().Set("Cache-Control", cacheControl)
			w.WriteHeader(http.StatusOK)
			_, _ = bytes.NewReader(raw).WriteTo(w)
			return
		}
	}

	if isBlockedStatic(path) {
		s.renderErrorPage(w, r, http.StatusNotFound, "Ressource introuvable", "Cette ressource n'est pas disponible à cette adresse.")
		return
	}

	if _, ok := s.currentSession(r); ok {
		s.serveSPA(w, r, http.StatusNotFound)
		return
	}
	s.renderErrorPage(w, r, http.StatusNotFound, "Page introuvable", "La ressource demandée n'existe pas.")
}

func (s *Server) renderErrorPage(w http.ResponseWriter, r *http.Request, status int, title, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if s.errorTmpl == nil {
		http.Error(w, message, status)
		return
	}
	if err := s.errorTmpl.Execute(w, struct {
		Title   string
		Message string
	}{Title: title, Message: message}); err != nil {
		s.logger.Error("error template", "error", err)
	}
	_ = r
}
