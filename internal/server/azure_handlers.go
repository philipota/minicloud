package server

import (
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/rbac"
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
	rest := strings.TrimPrefix(r.PathValue("rest"), "/")
	parts := keyVaultPathParts(rest)
	info := keyVaultRequestMeta(r.Method, parts)
	apiVersion := r.URL.Query().Get("api-version")
	targetUID := keyVaultTargetUID(vault, info)

	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !s.keyVaultAllowed(p, info.action, scope) {
		s.record(r, p, p.TenantUID, "", info.auditAction, targetUID, info.targetKind, "Denied", keyVaultAuditDetails(vault, r.Method, info, http.StatusForbidden, apiVersion))
		keyvault.WriteAzureError(w, http.StatusForbidden, keyvault.ErrorCodeForbidden, "the request is forbidden", "")
		return
	}

	if vault == "" {
		keyvault.WriteAzureError(w, http.StatusNotFound, keyvault.ErrorCodeNotFound, "the requested resource was not found", "")
		s.record(r, p, p.TenantUID, "", info.auditAction, targetUID, info.targetKind, "Failed", keyVaultAuditDetails(vault, r.Method, info, http.StatusNotFound, apiVersion))
		return
	}

	svc := s.keyVaultService(p.TenantUID, vault, keyVaultBaseURL(s, r, vault))
	forwarded := r.Clone(r.Context())
	urlCopy := *r.URL
	urlCopy.Path = "/" + rest
	urlCopy.RawPath = ""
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
