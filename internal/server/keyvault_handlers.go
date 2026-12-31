package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/keyvault"
)

type keyVaultStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *keyVaultStatusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *keyVaultStatusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

func keyVaultPathParts(rest string) []string {
	trimmed := strings.Trim(rest, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// handleKeyVault exposes the existing Key Vault data plane behind MiniCloud
// authentication, RBAC and audit. Requests are authenticated by s.auth before
// reaching this handler; the path is rewritten to the data-plane relative path
// and forwarded to keyvault.Service.ServeHTTP.
func (s *Server) handleKeyVault(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthenticated", "authentification requise", nil)
		return
	}
	vault := strings.TrimSpace(r.PathValue("vault"))
	escapedRest, parts, perr := keyVaultRequestRest(r)
	if perr != nil {
		keyvault.WriteError(w, perr.Status, perr.Code, perr.Message, "")
		return
	}
	info := keyVaultRequestMeta(r.Method, parts)
	apiVersion := r.URL.Query().Get("api-version")
	targetUID := keyVaultTargetUID(vault, info)

	secretName := info.name
	if !s.KeyVaultScopeAllows(p, info.action, vault, secretName) {
		s.record(r, p, p.TenantUID, "", info.auditAction, targetUID, info.targetKind, "Denied", keyVaultAuditDetails(vault, r.Method, info, http.StatusForbidden, apiVersion))
		keyvault.WriteError(w, http.StatusForbidden, keyvault.ErrorCodeForbidden, "the request is forbidden", "")
		return
	}

	if vault == "" {
		keyvault.WriteError(w, http.StatusNotFound, keyvault.ErrorCodeNotFound, "the requested resource was not found", "")
		s.record(r, p, p.TenantUID, "", info.auditAction, targetUID, info.targetKind, "Failed", keyVaultAuditDetails(vault, r.Method, info, http.StatusNotFound, apiVersion))
		return
	}

	svc := s.keyVaultService(p.TenantUID, vault, keyVaultBaseURL(s, r, vault))
	forwarded := r.Clone(r.Context())
	urlCopy := *r.URL
	decodedRest, uerr := url.PathUnescape(escapedRest)
	if uerr != nil {
		keyvault.WriteError(w, http.StatusBadRequest, keyvault.ErrorCodeBadParameter, "path is invalid", "")
		return
	}
	urlCopy.Path = "/" + decodedRest
	if escapedRest != "" {
		urlCopy.RawPath = "/" + escapedRest
	} else {
		urlCopy.RawPath = ""
	}
	forwarded.URL = &urlCopy

	recorder := &keyVaultStatusWriter{ResponseWriter: w}
	svc.ServeHTTP(recorder, forwarded)
	status := recorder.status
	if status == 0 {
		status = http.StatusOK
	}
	result := "Succeeded"
	if status >= http.StatusBadRequest {
		result = "Failed"
	}
	s.record(r, p, p.TenantUID, "", info.auditAction, targetUID, info.targetKind, result, keyVaultAuditDetails(vault, r.Method, info, status, apiVersion))
}

// keyVaultRequestRest extracts the data-plane rest path from the escaped URL
// path so encoded slashes (%2F) in secret names stay within one segment.
func keyVaultRequestRest(r *http.Request) (string, []string, *keyvault.Error) {
	rawPath := strings.Trim(r.URL.EscapedPath(), "/")
	rawSegs := strings.Split(rawPath, "/")
	escapedRest := ""
	found := false
	for i := 0; i+3 < len(rawSegs); i++ {
		if rawSegs[i] == "api" && rawSegs[i+1] == "v1" && (rawSegs[i+2] == "keyvault" || rawSegs[i+2] == "vault") {
			found = true
			if i+4 < len(rawSegs) {
				escapedRest = strings.Join(rawSegs[i+4:], "/")
			}
			break
		}
	}
	if !found {
		escapedRest = strings.TrimPrefix(r.PathValue("rest"), "/")
	}
	escapedRest = strings.TrimPrefix(escapedRest, "/")
	if escapedRest == "" {
		return "", nil, nil
	}
	rawParts := strings.Split(escapedRest, "/")
	parts := make([]string, 0, len(rawParts))
	for _, rawPart := range rawParts {
		segment, err := url.PathUnescape(rawPart)
		if err != nil || segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "\x00\r\n") {
			return "", nil, keyvault.NewError(http.StatusBadRequest, keyvault.ErrorCodeBadParameter, "path is invalid")
		}
		parts = append(parts, segment)
	}
	return escapedRest, parts, nil
}
