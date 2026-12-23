package server

import (
	"bytes"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

// blobServerState owns the Blob REST handler for one Server. The backend
// can be injected directly (tests, custom wiring) or built lazily from MinIO
// environment variables.
type blobServerState struct {
	mu      sync.Mutex
	backend cloudcompat.ObjectBackend
	handler *cloudcompat.BlobHandler
}

var blobStates sync.Map // map[*Server]*blobServerState

func (s *Server) blobState() *blobServerState {
	if existing, ok := blobStates.Load(s); ok {
		return existing.(*blobServerState)
	}
	state := &blobServerState{}
	actual, _ := blobStates.LoadOrStore(s, state)
	return actual.(*blobServerState)
}

// SetBlobBackend injects the object backend used by BlobHandler.
// Passing nil clears the injected backend and falls back to MinIO env config.
func (s *Server) SetBlobBackend(backend cloudcompat.ObjectBackend) {
	state := s.blobState()
	state.mu.Lock()
	state.backend = backend
	state.handler = nil
	state.mu.Unlock()
}

// BlobHandler returns the Cloud Blob REST data-plane handler wrapped in
// MiniCloud authentication. Mount it on a path prefix (for example
// /api/v1/blob/ or /api/v1/storage/); the prefix is stripped before requests
// are forwarded to cloudcompat.BlobHandler.
func (s *Server) BlobHandler() http.Handler {
	return s.auth(s.handleBlob)
}

func configuredBlobAccount() string {
	return firstNonEmpty(
		strings.TrimSpace(os.Getenv("MINICLOUD_BLOB_ACCOUNT")),
		strings.TrimSpace(os.Getenv("MINICLOUD_MINIO_ACCOUNT")),
		"minicloud",
	)
}

func (s *Server) blobHandler() (*cloudcompat.BlobHandler, error) {
	state := s.blobState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.handler != nil {
		return state.handler, nil
	}
	backend := state.backend
	if backend == nil {
		built, err := NewBlobBackendFromEnv()
		if err != nil {
			return nil, err
		}
		backend = built
	}
	handler, err := cloudcompat.NewBlobHandler(cloudcompat.BlobHandlerConfig{
		Backend:     backend,
		AccountName: configuredBlobAccount(),
		Authorize: func(r *http.Request) error {
			if _, ok := s.principal(r); !ok {
				return errors.New("cloud blob: request is not authenticated")
			}
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	state.backend = backend
	state.handler = handler
	return handler, nil
}

type blobStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *blobStatusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *blobStatusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

// blobEndpointWriter rewrites the XML ServiceEndpoint attribute on list
// responses so path-style SDK routes advertise their original account/base
// instead of leaking the internal gateway host or dropping the account.
type blobEndpointWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *blobEndpointWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *blobEndpointWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *blobEndpointWriter) flush(oldEndpoint, newEndpoint string) {
	status := w.status
	if status == 0 {
		status = http.StatusOK
	}
	body := w.body.Bytes()
	if oldEndpoint != "" && newEndpoint != "" && oldEndpoint != newEndpoint {
		oldAttr := []byte(`ServiceEndpoint="` + oldEndpoint + `"`)
		newAttr := []byte(`ServiceEndpoint="` + newEndpoint + `"`)
		body = bytes.ReplaceAll(body, oldAttr, newAttr)
	}
	w.ResponseWriter.WriteHeader(status)
	_, _ = w.ResponseWriter.Write(body)
}

func serverBlobServiceEndpoint(scheme, host string) string {
	if host == "" {
		return ""
	}
	return scheme + "://" + host + "/"
}

type blobErrorXML struct {
	XMLName xml.Name `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

func writeServerBlobError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	if message == "" {
		message = code
	}
	requestID := cloudcompat.RequestID(r)
	if w.Header().Get(cloudcompat.HeaderRequestID) == "" {
		w.Header().Set(cloudcompat.HeaderRequestID, requestID)
	}
	if w.Header().Get(cloudcompat.HeaderMSVersion) == "" {
		version := cloudcompat.BlobDefaultAPIVersion
		if r != nil {
			if requested := strings.TrimSpace(r.Header.Get(cloudcompat.HeaderMSVersion)); requested != "" {
				version = requested
			}
		}
		w.Header().Set(cloudcompat.HeaderMSVersion, version)
	}
	w.Header().Set("x-ms-error-code", code)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(blobErrorXML{Code: code, Message: message})
}

// scopeMappedAllowed accepts MiniCloud OAuth scopes and Cloud resource
// scopes mapped by internal/cloudcompat.
func scopeMappedAllowed(scopes []string, service string, action rbac.Action) bool {
	if auth.ScopeAllowsAction(scopes, string(action)) {
		return true
	}
	for _, raw := range scopes {
		for _, field := range strings.Fields(raw) {
			mapping, err := cloudcompat.ResolveScope(field)
			if err != nil {
				continue
			}
			if mapping.AllowsService(service) && mapping.AllowsPermission(string(action)) {
				return true
			}
		}
	}
	return false
}

// scopedAllowed validates an Cloud resource scope when the principal was
// authenticated with a client-scoped token, then always enforces MiniCloud
// RBAC on the principal.
func (s *Server) scopedAllowed(p auth.Principal, service string, action rbac.Action, scope rbac.Scope) bool {
	if p.ClientID != "" && p.Kind != "managed_identity" {
		if !scopeMappedAllowed(p.Scopes, service, action) {
			return false
		}
		// Scope was validated above; s.allowed re-checks scopes when ClientID
		// is set, so evaluate RBAC with the client ID cleared.
		p.ClientID = ""
	}
	return s.allowed(p, action, scope)
}

func blobRequestPath(path string) string {
	if path == "" {
		return "/"
	}
	for _, prefix := range []string{
		"/api/v1/storage/objects/",
		"/api/v1/storage/blob/",
		"/api/v1/storage/",
		"/api/v1/objects/",
		"/api/v1/blob/",
	} {
		if strings.HasPrefix(path, prefix) {
			return "/" + strings.TrimPrefix(path, prefix)
		}
	}
	for _, prefix := range []string{"/api/v1/storage/objects", "/api/v1/storage", "/api/v1/objects", "/api/v1/blob"} {
		if path == prefix {
			return "/"
		}
	}
	return path
}

func blobTarget(path, comp string) (container, blob, targetKind, targetUID string) {
	trimmed := strings.TrimPrefix(path, "/")
	container = trimmed
	if idx := strings.IndexByte(trimmed, '/'); idx >= 0 {
		container = trimmed[:idx]
		blob = trimmed[idx+1:]
	}
	if container == "" {
		return "", "", "blob_account", ""
	}
	if blob == "" {
		return container, "", "blob_container", container
	}
	return container, blob, "blob", container + "/" + blob
}

func blobAction(method string) rbac.Action {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return rbac.ActionResourcesRead
	case http.MethodDelete:
		return rbac.ActionResourcesDelete
	default:
		return rbac.ActionResourcesWrite
	}
}

func blobAuditDetails(r *http.Request, account, container, blob, comp string, status int) map[string]any {
	details := map[string]any{
		"method": r.Method,
		"status": status,
	}
	if account != "" {
		details["account"] = account
	}
	if container != "" {
		details["container"] = container
	}
	if blob != "" {
		details["blob"] = blob
	}
	if comp != "" {
		details["comp"] = comp
	}
	if version := strings.TrimSpace(r.Header.Get(cloudcompat.HeaderMSVersion)); version != "" {
		details["apiVersion"] = version
	}
	return details
}

// handleBlob exposes the Cloud Blob REST data plane behind MiniCloud
// authentication, RBAC and audit. s.auth has already established the
// principal before this handler runs.
func (s *Server) handleBlob(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		writeServerBlobError(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Server failed to authenticate the request.")
		return
	}
	path := blobRequestPath(r.URL.Path)
	comp := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("comp")))
	container, blob, targetKind, targetUID := blobTarget(path, comp)
	route, hasBlobRoute := cloudSDKRequestRoute(r)
	hasBlobRoute = hasBlobRoute && route.kind == "blob"
	account := configuredBlobAccount()
	if hasBlobRoute && strings.TrimSpace(route.name) != "" {
		account = route.name
	}
	action := blobAction(r.Method)
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !s.scopedAllowed(p, cloudcompat.ServiceStorage, action, scope) {
		details := blobAuditDetails(r, account, container, blob, comp, http.StatusForbidden)
		s.record(r, p, p.TenantUID, "", "blob.request", targetUID, targetKind, "Denied", details)
		writeServerBlobError(w, r, http.StatusForbidden, "AuthenticationFailed", "Server failed to authenticate the request.")
		return
	}

	handler, err := s.blobHandler()
	if err != nil {
		details := blobAuditDetails(r, account, container, blob, comp, http.StatusInternalServerError)
		s.record(r, p, p.TenantUID, "", "blob.request", targetUID, targetKind, "Failed", details)
		writeServerBlobError(w, r, http.StatusInternalServerError, "InternalError", "The server encountered an internal error.")
		return
	}

	forwarded := r.Clone(r.Context())
	urlCopy := *r.URL
	urlCopy.Path = path
	urlCopy.RawPath = ""
	scheme := requestScheme(r)
	urlCopy.Scheme = scheme
	forwarded.URL = &urlCopy

	endpointHost := strings.TrimSpace(r.Host)
	if hasBlobRoute && route.hostBased {
		if host := strings.TrimSpace(route.host); host != "" {
			endpointHost = host
		}
	}
	if endpointHost == "" {
		endpointHost = requestAuthority(r)
	}
	forwarded.Host = endpointHost

	desiredEndpoint := ""
	if hasBlobRoute {
		if route.hostBased {
			desiredEndpoint = serverBlobServiceEndpoint(scheme, endpointHost)
		} else if route.basePath != "" {
			desiredEndpoint = scheme + "://" + endpointHost + "/" + strings.Trim(route.basePath, "/") + "/"
		}
	}
	oldEndpoint := serverBlobServiceEndpoint(scheme, endpointHost)
	needsEndpointRewrite := desiredEndpoint != "" && desiredEndpoint != oldEndpoint
	isListRequest := forwarded.Method == http.MethodGet && strings.EqualFold(strings.TrimSpace(forwarded.URL.Query().Get("comp")), "list")

	recorder := &blobStatusWriter{ResponseWriter: w}
	var handlerWriter http.ResponseWriter = recorder
	var endpointWriter *blobEndpointWriter
	if needsEndpointRewrite && isListRequest {
		endpointWriter = &blobEndpointWriter{ResponseWriter: recorder}
		handlerWriter = endpointWriter
	}
	handler.ServeHTTP(handlerWriter, forwarded)
	if endpointWriter != nil {
		endpointWriter.flush(oldEndpoint, desiredEndpoint)
	}
	status := recorder.status
	if status == 0 {
		status = http.StatusOK
	}
	result := "Succeeded"
	if status >= http.StatusBadRequest {
		result = "Failed"
	}
	details := blobAuditDetails(r, account, container, blob, comp, status)
	s.record(r, p, p.TenantUID, "", "blob.request", targetUID, targetKind, result, details)
}

func firstBlobEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

// NewBlobBackendFromEnv builds the MinIO-backed Cloud Blob ObjectBackend
// from environment configuration. It never includes credentials or endpoint
// values in returned errors.
func NewBlobBackendFromEnv() (cloudcompat.ObjectBackend, error) {
	endpoint := firstBlobEnv("MINICLOUD_MINIO_ENDPOINT", "MINIO_ENDPOINT", "S3_ENDPOINT")
	accessKey := firstBlobEnv("MINICLOUD_MINIO_ACCESS_KEY", "MINIO_ACCESS_KEY", "MINIO_ROOT_USER", "S3_ACCESS_KEY")
	secretKey := firstBlobEnv("MINICLOUD_MINIO_SECRET_KEY", "MINIO_SECRET_KEY", "MINIO_ROOT_PASSWORD", "S3_SECRET_KEY")
	if endpoint == "" || accessKey == "" || secretKey == "" {
		return nil, errors.New("cloud blob: MinIO backend is not configured")
	}

	secure := false
	if strings.Contains(endpoint, "://") {
		parsed, err := url.Parse(endpoint)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, errors.New("cloud blob: invalid MinIO endpoint configuration")
		}
		endpoint = parsed.Host
		secure = parsed.Scheme == "https"
	} else {
		endpoint = strings.TrimSuffix(endpoint, "/")
	}
	if raw := firstBlobEnv("MINICLOUD_MINIO_SECURE", "MINIO_SECURE", "MINICLOUD_MINIO_USE_TLS"); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			secure = parsed
		}
	}

	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: secure,
	})
	if err != nil {
		return nil, errors.New("cloud blob: invalid MinIO backend configuration")
	}
	backend, err := cloudcompat.NewMinIOObjectBackend(client)
	if err != nil {
		return nil, errors.New("cloud blob: MinIO backend is unavailable")
	}
	return backend, nil
}
