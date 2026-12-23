package cloudcompat

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
)

const (
	// BlobDefaultPageSize is the default maximum number of list entries.
	BlobDefaultPageSize = 5000
	// BlobDefaultAPIVersion is used when the caller did not send x-ms-version.
	BlobDefaultAPIVersion = "2023-11-03"
	maxBlobRequestBytes   = 64 << 20
)

// Sentinel errors implemented by ObjectBackend implementations. The HTTP
// handler maps them to stable Cloud Blob error codes without echoing backend
// error text.
var (
	ErrContainerNotFound  = errors.New("cloudcompat: container not found")
	ErrContainerExists    = errors.New("cloudcompat: container already exists")
	ErrContainerNotEmpty  = errors.New("cloudcompat: container is not empty")
	ErrBlobNotFound       = errors.New("cloudcompat: blob not found")
	ErrBlobAlreadyExists  = errors.New("cloudcompat: blob already exists")
	ErrPreconditionFailed = errors.New("cloudcompat: precondition failed")
	ErrInvalidRange       = errors.New("cloudcompat: invalid range")
)

// ContainerInfo is the metadata for an Cloud Blob container (a MinIO bucket).
type ContainerInfo struct {
	Name         string
	ETag         string
	LastModified time.Time
	Metadata     map[string]string
}

// ListContainersOptions controls container enumeration.
type ListContainersOptions struct {
	Prefix     string
	Marker     string
	MaxResults int
}

// ContainerPage is one page of container enumeration.
type ContainerPage struct {
	Containers []ContainerInfo
	NextMarker string
}

// BlobInfo is the metadata for an Cloud Blob (a MinIO object).
type BlobInfo struct {
	Container    string
	Name         string
	Size         int64
	ETag         string
	LastModified time.Time
	Created      time.Time
	ContentType  string
	ContentMD5   string
	Metadata     map[string]string
	Tags         map[string]string
}

// PutBlobOptions carries write metadata and optimistic concurrency
// preconditions. IfMatch and IfNoneMatch contain the raw HTTP header values
// when non-empty and must be enforced atomically by the backend.
type PutBlobOptions struct {
	ContentType string
	Metadata    map[string]string
	Tags        map[string]string
	IfMatch     string
	IfNoneMatch string
}

// ByteRange is a byte range request. A negative Length means "to the end of
// the blob".
type ByteRange struct {
	Offset int64
	Length int64
}

// GetBlobOptions controls blob reads and preconditions.
type GetBlobOptions struct {
	Range       *ByteRange
	IfMatch     string
	IfNoneMatch string
}

// BlobResult is the result of a blob read together with the full object size
// (useful for Content-Range on partial reads).
type BlobResult struct {
	Info      BlobInfo
	Data      []byte
	TotalSize int64
}

// SetBlobPropertiesOptions updates blob properties without rewriting data.
type SetBlobPropertiesOptions struct {
	ContentType     *string
	Metadata        map[string]string
	ReplaceMetadata bool
	Tags            map[string]string
	ReplaceTags     bool
	IfMatch         string
}

// DeleteBlobOptions controls blob preconditions on delete.
type DeleteBlobOptions struct {
	IfMatch string
}

// ListBlobsOptions controls blob enumeration within a container.
type ListBlobsOptions struct {
	Prefix          string
	Marker          string
	MaxResults      int
	IncludeMetadata bool
}

// BlobPage is one page of blob enumeration.
type BlobPage struct {
	Blobs      []BlobInfo
	NextMarker string
}

// ObjectBackend is the injectable persistence contract behind the Cloud Blob
// REST handler. In production it is implemented by MinIOObjectBackend so S3
// and Cloud Blob REST read and write the same buckets and objects; tests use
// an in-memory fake.
type ObjectBackend interface {
	CreateContainer(ctx context.Context, name string, metadata map[string]string) (ContainerInfo, error)
	DeleteContainer(ctx context.Context, name string) error
	GetContainer(ctx context.Context, name string) (ContainerInfo, error)
	ListContainers(ctx context.Context, opts ListContainersOptions) (ContainerPage, error)

	PutBlob(ctx context.Context, container, name string, data []byte, opts PutBlobOptions) (BlobInfo, error)
	GetBlob(ctx context.Context, container, name string, opts GetBlobOptions) (BlobResult, error)
	GetBlobProperties(ctx context.Context, container, name string) (BlobInfo, error)
	SetBlobProperties(ctx context.Context, container, name string, opts SetBlobPropertiesOptions) (BlobInfo, error)
	DeleteBlob(ctx context.Context, container, name string, opts DeleteBlobOptions) error
	ListBlobs(ctx context.Context, container string, opts ListBlobsOptions) (BlobPage, error)
}

// BlobHandlerConfig configures the Cloud Blob REST handler.
type BlobHandlerConfig struct {
	// Backend is required.
	Backend ObjectBackend
	// AccountName is used in XML service endpoints when the request has no host.
	AccountName string
	// Now supplies timestamps for response headers; defaults to time.Now.
	Now func() time.Time
	// PageSize is the default list page size; defaults to BlobDefaultPageSize.
	PageSize int
	// Authorize is an optional request authentication/RBAC hook. When it
	// returns an error the handler replies 403 AuthenticationFailed without
	// echoing the error, so token values can never leak in responses.
	Authorize func(r *http.Request) error
}

// BlobHandler serves a minimal Cloud Blob REST API over an ObjectBackend.
type BlobHandler struct {
	backend     ObjectBackend
	accountName string
	now         func() time.Time
	pageSize    int
	authorize   func(r *http.Request) error
}

// NewBlobHandler creates an Cloud Blob REST handler.
func NewBlobHandler(cfg BlobHandlerConfig) (*BlobHandler, error) {
	if cfg.Backend == nil {
		return nil, errors.New("cloudcompat: blob backend is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = BlobDefaultPageSize
	}
	return &BlobHandler{
		backend:     cfg.Backend,
		accountName: strings.TrimSpace(cfg.AccountName),
		now:         cfg.Now,
		pageSize:    cfg.PageSize,
		authorize:   cfg.Authorize,
	}, nil
}

func (h *BlobHandler) clock() time.Time {
	if h != nil && h.now != nil {
		return h.now().UTC()
	}
	return time.Now().UTC()
}

func canonicBlobETag(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if tag, err := ParseETag(raw); err == nil {
		return tag.String()
	}
	return FormatETag(strings.Trim(raw, `"`))
}

func blobHTTPTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(http.TimeFormat)
}

func metadataHeader(metadata map[string]string) map[string]string {
	if len(metadata) == 0 {
		return nil
	}
	out := make(map[string]string, len(metadata))
	for k, v := range metadata {
		key := strings.ToLower(strings.TrimSpace(k))
		if key == "" {
			continue
		}
		out[key] = v
	}
	return out
}

func parseMetadataHeaders(r *http.Request) map[string]string {
	out := map[string]string{}
	for key, values := range r.Header {
		lower := strings.ToLower(key)
		if !strings.HasPrefix(lower, "x-ms-meta-") {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(key[len("x-ms-meta-"):]))
		if name == "" || len(values) == 0 {
			continue
		}
		out[name] = values[0]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func setMetadataHeaders(w http.ResponseWriter, metadata map[string]string) {
	for k, v := range metadata {
		w.Header().Set("x-ms-meta-"+k, v)
	}
}

func parseTagsHeader(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(values))
	for k, vals := range values {
		if len(vals) > 0 {
			out[k] = vals[0]
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func encodeTagsHeader(tags map[string]string) string {
	if len(tags) == 0 {
		return ""
	}
	q := url.Values{}
	for k, v := range tags {
		q.Set(k, v)
	}
	return q.Encode()
}

func writeBlobError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	if message == "" {
		message = code
	}
	requestID := RequestID(r)
	if w.Header().Get(HeaderRequestID) == "" {
		w.Header().Set(HeaderRequestID, requestID)
	}
	if w.Header().Get(HeaderMSVersion) == "" {
		version := BlobDefaultAPIVersion
		if r != nil {
			if requested := strings.TrimSpace(r.Header.Get(HeaderMSVersion)); requested != "" {
				version = requested
			}
		}
		w.Header().Set(HeaderMSVersion, version)
	}
	w.Header().Set("x-ms-error-code", code)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(blobErrorXML{Code: code, Message: message})
}

type blobErrorXML struct {
	XMLName xml.Name `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

func (h *BlobHandler) writeBackendError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrContainerNotFound):
		writeBlobError(w, r, http.StatusNotFound, "ContainerNotFound", "The specified container does not exist.")
	case errors.Is(err, ErrContainerExists):
		writeBlobError(w, r, http.StatusConflict, "ContainerAlreadyExists", "The specified container already exists.")
	case errors.Is(err, ErrContainerNotEmpty):
		writeBlobError(w, r, http.StatusConflict, "ContainerNotEmpty", "The specified container is not empty.")
	case errors.Is(err, ErrBlobNotFound):
		writeBlobError(w, r, http.StatusNotFound, "BlobNotFound", "The specified blob does not exist.")
	case errors.Is(err, ErrBlobAlreadyExists):
		writeBlobError(w, r, http.StatusConflict, "BlobAlreadyExists", "The specified blob already exists.")
	case errors.Is(err, ErrPreconditionFailed):
		if r != nil && r.Method == http.MethodGet && strings.TrimSpace(r.Header.Get("If-None-Match")) != "" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		writeBlobError(w, r, http.StatusPreconditionFailed, "ConditionNotMet", "The condition specified was not met.")
	case errors.Is(err, ErrInvalidRange):
		writeBlobError(w, r, http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "The range specified is invalid.")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeBlobError(w, r, http.StatusRequestTimeout, "OperationTimedOut", "The operation timed out.")
	default:
		writeBlobError(w, r, http.StatusInternalServerError, "InternalError", "The server encountered an internal error.")
	}
}

func validContainerName(name string) bool {
	if len(name) < 3 || len(name) > 63 {
		return false
	}
	if name[0] == '-' || name[len(name)-1] == '-' || strings.Contains(name, "--") {
		return false
	}
	for _, c := range name {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return false
	}
	return true
}

func validBlobName(name string) bool {
	if name == "" || len(name) > 1024 {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validatePreconditions(ifMatch, ifNoneMatch string) error {
	if strings.TrimSpace(ifMatch) != "" {
		if _, err := ParseIfMatch(ifMatch); err != nil {
			return err
		}
	}
	if strings.TrimSpace(ifNoneMatch) != "" {
		if _, err := ParseIfMatch(ifNoneMatch); err != nil {
			return err
		}
	}
	return nil
}

func matchPreconditions(ifMatch, ifNoneMatch, current string) error {
	if strings.TrimSpace(ifMatch) != "" {
		m, err := ParseIfMatch(ifMatch)
		if err != nil {
			return ErrPreconditionFailed
		}
		if current == "" {
			return ErrPreconditionFailed
		}
		if !m.Matches(canonicBlobETag(current)) {
			return ErrPreconditionFailed
		}
	}
	if strings.TrimSpace(ifNoneMatch) != "" {
		m, err := ParseIfMatch(ifNoneMatch)
		if err != nil {
			return ErrPreconditionFailed
		}
		if m.Wildcard {
			if current != "" {
				return ErrPreconditionFailed
			}
			return nil
		}
		if current != "" && m.Matches(canonicBlobETag(current)) {
			return ErrPreconditionFailed
		}
	}
	return nil
}

type xmlMetadata map[string]string

func (m *xmlMetadata) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	values := map[string]string{}
	for {
		token, err := d.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		switch t := token.(type) {
		case xml.StartElement:
			var value string
			if err := d.DecodeElement(&value, &t); err != nil {
				return err
			}
			values[t.Name.Local] = value
		case xml.EndElement:
			if t.Name == start.Name {
				*m = values
				return nil
			}
		}
	}
	*m = values
	return nil
}

func (m xmlMetadata) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	start.Name.Local = "Metadata"
	if err := e.EncodeToken(start); err != nil {
		return err
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		name := sanitizeXMLElementName(k)
		if name == "" {
			continue
		}
		if err := e.EncodeElement(m[k], xml.StartElement{Name: xml.Name{Local: name}}); err != nil {
			return err
		}
	}
	return e.EncodeToken(start.End())
}

func sanitizeXMLElementName(name string) string {
	var b strings.Builder
	for i, r := range name {
		allowed := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && ((r >= '0' && r <= '9') || r == '-' || r == '.'))
		if allowed {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func metadataPtr(metadata map[string]string) *xmlMetadata {
	if len(metadata) == 0 {
		return nil
	}
	m := xmlMetadata(metadata)
	return &m
}

type blobXMLProperties struct {
	CreationTime    string `xml:"Creation-Time,omitempty"`
	LastModified    string `xml:"Last-Modified,omitempty"`
	Etag            string `xml:"Etag,omitempty"`
	ContentLength   int64  `xml:"Content-Length"`
	ContentType     string `xml:"Content-Type,omitempty"`
	ContentMD5      string `xml:"Content-MD5,omitempty"`
	BlobType        string `xml:"BlobType,omitempty"`
	AccessTier      string `xml:"AccessTier,omitempty"`
	ServerEncrypted bool   `xml:"ServerEncrypted,omitempty"`
}

type containerXMLProperties struct {
	LastModified string `xml:"Last-Modified,omitempty"`
	Etag         string `xml:"Etag,omitempty"`
	LeaseStatus  string `xml:"LeaseStatus,omitempty"`
	LeaseState   string `xml:"LeaseState,omitempty"`
}

type containerListEntry struct {
	Name       string                 `xml:"Name"`
	Properties containerXMLProperties `xml:"Properties"`
	Metadata   *xmlMetadata           `xml:"Metadata,omitempty"`
}

type blobListEntry struct {
	Name       string            `xml:"Name"`
	Properties blobXMLProperties `xml:"Properties"`
	Metadata   *xmlMetadata      `xml:"Metadata,omitempty"`
}

type listContainersXML struct {
	XMLName         xml.Name             `xml:"EnumerationResults"`
	ServiceEndpoint string               `xml:"ServiceEndpoint,attr"`
	Prefix          string               `xml:"Prefix,omitempty"`
	Marker          string               `xml:"Marker,omitempty"`
	MaxResults      int                  `xml:"MaxResults,omitempty"`
	Containers      containerListWrapper `xml:"Containers"`
	NextMarker      string               `xml:"NextMarker,omitempty"`
}

type containerListWrapper struct {
	Items []containerListEntry `xml:"Container"`
}

type listBlobsXML struct {
	XMLName         xml.Name        `xml:"EnumerationResults"`
	ServiceEndpoint string          `xml:"ServiceEndpoint,attr"`
	ContainerName   string          `xml:"ContainerName,attr,omitempty"`
	Prefix          string          `xml:"Prefix,omitempty"`
	Marker          string          `xml:"Marker,omitempty"`
	MaxResults      int             `xml:"MaxResults,omitempty"`
	Blobs           blobListWrapper `xml:"Blobs"`
	NextMarker      string          `xml:"NextMarker,omitempty"`
}

type blobListWrapper struct {
	Items []blobListEntry `xml:"Blob"`
}

type tagsXML struct {
	XMLName xml.Name  `xml:"Tags"`
	TagSet  tagSetXML `xml:"TagSet"`
}

type tagSetXML struct {
	Tags []tagXML `xml:"Tag"`
}

type tagXML struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}

func serviceEndpoint(r *http.Request, account string) string {
	scheme := "https"
	host := account
	if r != nil {
		if r.TLS == nil {
			scheme = "http"
		}
		if r.URL != nil && r.URL.Scheme != "" {
			scheme = r.URL.Scheme
		}
		if r.Host != "" {
			host = r.Host
		}
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host + "/"
}

func (h *BlobHandler) pageSizeFor(requested int) (int, error) {
	if requested < 0 {
		return 0, errors.New("invalid maxresults")
	}
	if requested == 0 {
		return h.pageSize, nil
	}
	if requested > BlobDefaultPageSize {
		requested = BlobDefaultPageSize
	}
	return requested, nil
}

func queryInt(q url.Values, key string) (int, error) {
	raw := strings.TrimSpace(q.Get(key))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, errors.New("invalid integer query parameter")
	}
	return n, nil
}

// ServeHTTP implements the Cloud Blob REST wire protocol for the configured
// ObjectBackend.
func (h *BlobHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.backend == nil {
		writeBlobError(w, r, http.StatusInternalServerError, "InternalError", "Blob backend is not configured.")
		return
	}
	if r == nil || r.URL == nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidRequest", "The request is invalid.")
		return
	}
	SetResponseHeaders(w, r)
	if h.authorize != nil {
		if err := h.authorize(r); err != nil {
			writeBlobError(w, r, http.StatusForbidden, "AuthenticationFailed", "Server failed to authenticate the request.")
			return
		}
	}

	path := strings.TrimPrefix(r.URL.Path, "/")
	container, blob := "", ""
	if idx := strings.IndexByte(path, '/'); idx >= 0 {
		container = path[:idx]
		blob = path[idx+1:]
	} else {
		container = path
	}
	// "/container/" addresses the container itself, not an empty blob name.
	if blob == "" && strings.HasSuffix(path, "/") {
		blob = ""
	}
	q := r.URL.Query()
	comp := strings.ToLower(strings.TrimSpace(q.Get("comp")))

	if container == "" {
		h.handleAccount(w, r, q, comp)
		return
	}
	if !validContainerName(container) {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidResourceName", "The specified resource name contains invalid characters.")
		return
	}
	if blob == "" {
		h.handleContainer(w, r, container, q, comp)
		return
	}
	if !validBlobName(blob) {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidResourceName", "The specified resource name contains invalid characters.")
		return
	}
	h.handleBlob(w, r, container, blob, q, comp)
}

func (h *BlobHandler) handleAccount(w http.ResponseWriter, r *http.Request, q url.Values, comp string) {
	if r.Method != http.MethodGet {
		writeBlobError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The HTTP verb is not supported for this resource.")
		return
	}
	if comp != "list" {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
		return
	}
	maxResults, err := h.pageSizeFor(intOrZero(q.Get("maxresults")))
	if err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
		return
	}
	if _, err := queryInt(q, "maxresults"); err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
		return
	}
	prefix := q.Get("prefix")
	marker := strings.TrimSpace(q.Get("marker"))
	page, err := h.backend.ListContainers(r.Context(), ListContainersOptions{
		Prefix: prefix, Marker: marker, MaxResults: maxResults,
	})
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	resp := listContainersXML{
		ServiceEndpoint: serviceEndpoint(r, h.accountName),
		Prefix:          prefix,
		Marker:          marker,
		MaxResults:      maxResults,
		NextMarker:      page.NextMarker,
	}
	for _, c := range page.Containers {
		resp.Containers.Items = append(resp.Containers.Items, containerListEntry{
			Name: c.Name,
			Properties: containerXMLProperties{
				LastModified: blobHTTPTime(c.LastModified),
				Etag:         canonicBlobETag(c.ETag),
				LeaseStatus:  "unlocked",
				LeaseState:   "available",
			},
			Metadata: metadataPtr(c.Metadata),
		})
	}
	h.writeXML(w, http.StatusOK, resp)
}

func intOrZero(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return -1
	}
	return n
}

func (h *BlobHandler) writeXML(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(payload)
}

func (h *BlobHandler) handleContainer(w http.ResponseWriter, r *http.Request, container string, q url.Values, comp string) {
	switch r.Method {
	case http.MethodPut:
		if comp != "" {
			writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
			return
		}
		metadata := parseMetadataHeaders(r)
		info, err := h.backend.CreateContainer(r.Context(), container, metadata)
		if err != nil {
			h.writeBackendError(w, r, err)
			return
		}
		h.writeContainerHeaders(w, info)
		w.WriteHeader(http.StatusCreated)
	case http.MethodDelete:
		if comp != "" {
			writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
			return
		}
		if err := h.backend.DeleteContainer(r.Context(), container); err != nil {
			h.writeBackendError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	case http.MethodGet, http.MethodHead:
		if comp == "list" {
			if r.Method == http.MethodHead {
				writeBlobError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The HTTP verb is not supported for this resource.")
				return
			}
			h.listBlobs(w, r, container, q)
			return
		}
		if comp != "" && comp != "metadata" {
			writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
			return
		}
		info, err := h.backend.GetContainer(r.Context(), container)
		if err != nil {
			h.writeBackendError(w, r, err)
			return
		}
		h.writeContainerHeaders(w, info)
		setMetadataHeaders(w, info.Metadata)
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		if comp == "metadata" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		writeBlobError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The HTTP verb is not supported for this resource.")
	}
}

func (h *BlobHandler) writeContainerHeaders(w http.ResponseWriter, info ContainerInfo) {
	if etag := canonicBlobETag(info.ETag); etag != "" {
		w.Header().Set(HeaderETag, etag)
	}
	if !info.LastModified.IsZero() {
		w.Header().Set("Last-Modified", blobHTTPTime(info.LastModified))
	}
}

func (h *BlobHandler) listBlobs(w http.ResponseWriter, r *http.Request, container string, q url.Values) {
	if _, err := queryInt(q, "maxresults"); err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
		return
	}
	maxResults, err := h.pageSizeFor(intOrZero(q.Get("maxresults")))
	if err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
		return
	}
	prefix := q.Get("prefix")
	marker := strings.TrimSpace(q.Get("marker"))
	includeMetadata := false
	for _, include := range strings.Split(q.Get("include"), ",") {
		if strings.EqualFold(strings.TrimSpace(include), "metadata") {
			includeMetadata = true
		}
	}
	page, err := h.backend.ListBlobs(r.Context(), container, ListBlobsOptions{
		Prefix: prefix, Marker: marker, MaxResults: maxResults, IncludeMetadata: includeMetadata,
	})
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	resp := listBlobsXML{
		ServiceEndpoint: serviceEndpoint(r, h.accountName),
		ContainerName:   container,
		Prefix:          prefix,
		Marker:          marker,
		MaxResults:      maxResults,
		NextMarker:      page.NextMarker,
	}
	for _, b := range page.Blobs {
		entry := blobListEntry{
			Name: b.Name,
			Properties: blobXMLProperties{
				CreationTime:    blobHTTPTime(b.Created),
				LastModified:    blobHTTPTime(b.LastModified),
				Etag:            canonicBlobETag(b.ETag),
				ContentLength:   b.Size,
				ContentType:     b.ContentType,
				ContentMD5:      b.ContentMD5,
				BlobType:        "BlockBlob",
				AccessTier:      "Hot",
				ServerEncrypted: true,
			},
		}
		if includeMetadata {
			entry.Metadata = metadataPtr(b.Metadata)
		}
		resp.Blobs.Items = append(resp.Blobs.Items, entry)
	}
	h.writeXML(w, http.StatusOK, resp)
}

func (h *BlobHandler) writeBlobHeaders(w http.ResponseWriter, info BlobInfo, contentLength int64) {
	if etag := canonicBlobETag(info.ETag); etag != "" {
		w.Header().Set(HeaderETag, etag)
	}
	if !info.LastModified.IsZero() {
		w.Header().Set("Last-Modified", blobHTTPTime(info.LastModified))
	}
	contentType := info.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("x-ms-blob-type", "BlockBlob")
	if info.ContentMD5 != "" {
		w.Header().Set("Content-MD5", info.ContentMD5)
	}
	if tags := encodeTagsHeader(info.Tags); tags != "" {
		w.Header().Set("x-ms-tags", tags)
	}
	setMetadataHeaders(w, info.Metadata)
}

func (h *BlobHandler) handleBlob(w http.ResponseWriter, r *http.Request, container, blob string, q url.Values, comp string) {
	switch comp {
	case "", "metadata", "properties", "tags":
	default:
		writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
		return
	}
	switch r.Method {
	case http.MethodPut:
		switch comp {
		case "metadata", "properties":
			h.setBlobProperties(w, r, container, blob, comp)
		case "tags":
			h.putBlobTags(w, r, container, blob)
		default:
			h.putBlob(w, r, container, blob)
		}
	case http.MethodGet, http.MethodHead:
		switch comp {
		case "metadata", "properties":
			info, err := h.backend.GetBlobProperties(r.Context(), container, blob)
			if err != nil {
				h.writeBackendError(w, r, err)
				return
			}
			if r.Method == http.MethodHead {
				h.writeBlobHeaders(w, info, info.Size)
				w.WriteHeader(http.StatusOK)
				return
			}
			h.writeBlobHeaders(w, info, 0)
			w.WriteHeader(http.StatusOK)
		case "tags":
			if r.Method == http.MethodHead {
				writeBlobError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The HTTP verb is not supported for this resource.")
				return
			}
			h.getBlobTags(w, r, container, blob)
		default:
			if r.Method == http.MethodHead {
				h.headBlob(w, r, container, blob)
				return
			}
			h.getBlob(w, r, container, blob)
		}
	case http.MethodDelete:
		if comp != "" {
			writeBlobError(w, r, http.StatusBadRequest, "InvalidQueryParameterValue", "Value for one of the query parameters specified in the request URI is invalid.")
			return
		}
		if err := validatePreconditions(r.Header.Get(HeaderIfMatch), ""); err != nil {
			writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
			return
		}
		if err := h.backend.DeleteBlob(r.Context(), container, blob, DeleteBlobOptions{IfMatch: strings.TrimSpace(r.Header.Get(HeaderIfMatch))}); err != nil {
			h.writeBackendError(w, r, err)
			return
		}
		w.Header().Set("x-ms-delete-type-permanent", "true")
		w.WriteHeader(http.StatusAccepted)
	default:
		writeBlobError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The HTTP verb is not supported for this resource.")
	}
}

func (h *BlobHandler) putBlob(w http.ResponseWriter, r *http.Request, container, blob string) {
	if blobType := strings.TrimSpace(r.Header.Get("x-ms-blob-type")); blobType != "" && !strings.EqualFold(blobType, "BlockBlob") {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
		return
	}
	ifMatch := strings.TrimSpace(r.Header.Get(HeaderIfMatch))
	ifNoneMatch := strings.TrimSpace(r.Header.Get("If-None-Match"))
	if err := validatePreconditions(ifMatch, ifNoneMatch); err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
		return
	}
	if r.ContentLength > maxBlobRequestBytes {
		writeBlobError(w, r, http.StatusRequestEntityTooLarge, "RequestBodyTooLarge", "The request body is too large.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBlobRequestBytes+1))
	if err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidInput", "The request body is invalid.")
		return
	}
	if len(data) > maxBlobRequestBytes {
		writeBlobError(w, r, http.StatusRequestEntityTooLarge, "RequestBodyTooLarge", "The request body is too large.")
		return
	}
	tags, err := parseTagsHeader(r.Header.Get("x-ms-tags"))
	if err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
		return
	}
	contentType := strings.TrimSpace(r.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	info, err := h.backend.PutBlob(r.Context(), container, blob, data, PutBlobOptions{
		ContentType: contentType,
		Metadata:    parseMetadataHeaders(r),
		Tags:        tags,
		IfMatch:     ifMatch,
		IfNoneMatch: ifNoneMatch,
	})
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	// Content-MD5 is a Blob wire-protocol integrity header, not a security signature.
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-md5
	sum := md5.Sum(data)
	if info.ContentMD5 == "" {
		info.ContentMD5 = base64.StdEncoding.EncodeToString(sum[:])
	}
	h.writeBlobHeaders(w, info, 0)
	w.Header().Set("x-ms-request-server-encrypted", "true")
	w.WriteHeader(http.StatusCreated)
}

func (h *BlobHandler) getBlob(w http.ResponseWriter, r *http.Request, container, blob string) {
	ifMatch := strings.TrimSpace(r.Header.Get(HeaderIfMatch))
	ifNoneMatch := strings.TrimSpace(r.Header.Get("If-None-Match"))
	if err := validatePreconditions(ifMatch, ifNoneMatch); err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
		return
	}
	var requested *ByteRange
	rangeHeader := strings.TrimSpace(r.Header.Get("Range"))
	if rangeHeader != "" {
		parsed, suffix, err := parseRangeHeader(rangeHeader)
		if err != nil {
			writeBlobError(w, r, http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "The range specified is invalid.")
			return
		}
		if suffix > 0 {
			info, err := h.backend.GetBlobProperties(r.Context(), container, blob)
			if err != nil {
				h.writeBackendError(w, r, err)
				return
			}
			offset := info.Size - suffix
			if offset < 0 {
				offset = 0
			}
			requested = &ByteRange{Offset: offset, Length: suffix}
		} else {
			requested = parsed
		}
	}
	result, err := h.backend.GetBlob(r.Context(), container, blob, GetBlobOptions{
		Range: requested, IfMatch: ifMatch, IfNoneMatch: ifNoneMatch,
	})
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	status := http.StatusOK
	if requested != nil {
		status = http.StatusPartialContent
		h.writeBlobHeaders(w, result.Info, int64(len(result.Data)))
		end := requested.Offset + int64(len(result.Data)) - 1
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", requested.Offset, end, result.TotalSize))
	} else {
		h.writeBlobHeaders(w, result.Info, int64(len(result.Data)))
	}
	w.WriteHeader(status)
	_, _ = w.Write(result.Data)
}

func parseRangeHeader(raw string) (*ByteRange, int64, error) {
	if !strings.HasPrefix(strings.ToLower(raw), "bytes=") {
		return nil, 0, ErrInvalidRange
	}
	spec := strings.TrimSpace(raw[len("bytes="):])
	if spec == "" || strings.Contains(spec, ",") {
		return nil, 0, ErrInvalidRange
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return nil, 0, ErrInvalidRange
	}
	startRaw, endRaw := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if startRaw == "" {
		if endRaw == "" {
			return nil, 0, ErrInvalidRange
		}
		suffix, err := strconv.ParseInt(endRaw, 10, 64)
		if err != nil || suffix <= 0 {
			return nil, 0, ErrInvalidRange
		}
		return nil, suffix, nil
	}
	start, err := strconv.ParseInt(startRaw, 10, 64)
	if err != nil || start < 0 {
		return nil, 0, ErrInvalidRange
	}
	if endRaw == "" {
		return &ByteRange{Offset: start, Length: -1}, 0, nil
	}
	end, err := strconv.ParseInt(endRaw, 10, 64)
	if err != nil || end < start {
		return nil, 0, ErrInvalidRange
	}
	return &ByteRange{Offset: start, Length: end - start + 1}, 0, nil
}

func (h *BlobHandler) headBlob(w http.ResponseWriter, r *http.Request, container, blob string) {
	if err := validatePreconditions(r.Header.Get(HeaderIfMatch), r.Header.Get("If-None-Match")); err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
		return
	}
	info, err := h.backend.GetBlobProperties(r.Context(), container, blob)
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	if err := matchPreconditions(r.Header.Get(HeaderIfMatch), r.Header.Get("If-None-Match"), info.ETag); err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	h.writeBlobHeaders(w, info, info.Size)
	w.WriteHeader(http.StatusOK)
}

func (h *BlobHandler) setBlobProperties(w http.ResponseWriter, r *http.Request, container, blob, comp string) {
	ifMatch := strings.TrimSpace(r.Header.Get(HeaderIfMatch))
	if err := validatePreconditions(ifMatch, ""); err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
		return
	}
	opts := SetBlobPropertiesOptions{IfMatch: ifMatch}
	if comp == "metadata" {
		opts.Metadata = parseMetadataHeaders(r)
		opts.ReplaceMetadata = true
	} else {
		contentType := strings.TrimSpace(r.Header.Get("x-ms-blob-content-type"))
		if contentType != "" {
			opts.ContentType = &contentType
		}
	}
	info, err := h.backend.SetBlobProperties(r.Context(), container, blob, opts)
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	h.writeBlobHeaders(w, info, 0)
	w.WriteHeader(http.StatusOK)
}

func (h *BlobHandler) getBlobTags(w http.ResponseWriter, r *http.Request, container, blob string) {
	info, err := h.backend.GetBlobProperties(r.Context(), container, blob)
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	resp := tagsXML{}
	keys := make([]string, 0, len(info.Tags))
	for k := range info.Tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		resp.TagSet.Tags = append(resp.TagSet.Tags, tagXML{Key: k, Value: info.Tags[k]})
	}
	h.writeXML(w, http.StatusOK, resp)
}

func (h *BlobHandler) putBlobTags(w http.ResponseWriter, r *http.Request, container, blob string) {
	ifMatch := strings.TrimSpace(r.Header.Get(HeaderIfMatch))
	if err := validatePreconditions(ifMatch, ""); err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidHeaderValue", "The value for one of the HTTP headers is not in the correct format.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeBlobError(w, r, http.StatusBadRequest, "InvalidInput", "The request body is invalid.")
		return
	}
	var tags tagsXML
	if len(bytes.TrimSpace(body)) > 0 {
		if err := xml.Unmarshal(body, &tags); err != nil {
			writeBlobError(w, r, http.StatusBadRequest, "InvalidXmlDocument", "The XML document is not valid.")
			return
		}
	}
	values := make(map[string]string, len(tags.TagSet.Tags))
	for _, t := range tags.TagSet.Tags {
		if strings.TrimSpace(t.Key) == "" {
			writeBlobError(w, r, http.StatusBadRequest, "InvalidInput", "The request body is invalid.")
			return
		}
		values[t.Key] = t.Value
	}
	info, err := h.backend.SetBlobProperties(r.Context(), container, blob, SetBlobPropertiesOptions{
		Tags: values, ReplaceTags: true, IfMatch: ifMatch,
	})
	if err != nil {
		h.writeBackendError(w, r, err)
		return
	}
	h.writeBlobHeaders(w, info, 0)
	w.WriteHeader(http.StatusOK)
}

// ---------------------------------------------------------------------------
// MinIO/S3 ObjectBackend adapter

// MinIOObjectBackend adapts a MinIO client so Cloud containers are MinIO
// buckets and Cloud blobs are MinIO objects. S3 and Cloud Blob REST therefore
// operate on the exact same objects; there is no second store or sync.
type MinIOObjectBackend struct {
	client *minio.Client
}

// NewMinIOObjectBackend wraps client as an ObjectBackend.
func NewMinIOObjectBackend(client *minio.Client) (*MinIOObjectBackend, error) {
	if client == nil {
		return nil, errors.New("cloudcompat: minio client is required")
	}
	return &MinIOObjectBackend{client: client}, nil
}

func mapMinIOError(err error) error {
	if err == nil {
		return nil
	}
	response := minio.ToErrorResponse(err)
	switch response.Code {
	case "NoSuchBucket":
		return ErrContainerNotFound
	case "NoSuchKey":
		return ErrBlobNotFound
	case "BucketAlreadyExists", "BucketAlreadyOwnedByYou":
		return ErrContainerExists
	case "BucketNotEmpty":
		return ErrContainerNotEmpty
	case "PreconditionFailed":
		return ErrPreconditionFailed
	case "InvalidRange":
		return ErrInvalidRange
	}
	if response.Code == "NoSuchUpload" {
		return ErrBlobNotFound
	}
	return err
}

func minIOBlobInfo(container, name string, obj minio.ObjectInfo) BlobInfo {
	metadata := map[string]string{}
	for k, v := range obj.UserMetadata {
		metadata[strings.ToLower(k)] = v
	}
	if len(metadata) == 0 && len(obj.Metadata) > 0 {
		for k, values := range obj.Metadata {
			if strings.HasPrefix(strings.ToLower(k), "x-amz-meta-") && len(values) > 0 {
				metadata[strings.ToLower(strings.TrimPrefix(k, "X-Amz-Meta-"))] = values[0]
			}
		}
	}
	var tags map[string]string
	if len(obj.UserTags) > 0 {
		tags = make(map[string]string, len(obj.UserTags))
		for k, v := range obj.UserTags {
			tags[k] = v
		}
	}
	return BlobInfo{
		Container:    container,
		Name:         name,
		Size:         obj.Size,
		ETag:         strings.Trim(obj.ETag, `"`),
		LastModified: obj.LastModified,
		Created:      obj.LastModified,
		ContentType:  obj.ContentType,
		ContentMD5:   obj.ChecksumMD5,
		Metadata:     metadata,
		Tags:         tags,
	}
}

func (b *MinIOObjectBackend) CreateContainer(ctx context.Context, name string, metadata map[string]string) (ContainerInfo, error) {
	if b == nil || b.client == nil {
		return ContainerInfo{}, errors.New("cloudcompat: minio backend not configured")
	}
	exists, err := b.client.BucketExists(ctx, name)
	if err != nil {
		return ContainerInfo{}, mapMinIOError(err)
	}
	if exists {
		return ContainerInfo{}, ErrContainerExists
	}
	if err := b.client.MakeBucket(ctx, name, minio.MakeBucketOptions{}); err != nil {
		return ContainerInfo{}, mapMinIOError(err)
	}
	return ContainerInfo{Name: name, LastModified: time.Now().UTC(), Metadata: metadata}, nil
}

func (b *MinIOObjectBackend) DeleteContainer(ctx context.Context, name string) error {
	if b == nil || b.client == nil {
		return errors.New("cloudcompat: minio backend not configured")
	}
	exists, err := b.client.BucketExists(ctx, name)
	if err != nil {
		return mapMinIOError(err)
	}
	if !exists {
		return ErrContainerNotFound
	}
	if err := b.client.RemoveBucket(ctx, name); err != nil {
		return mapMinIOError(err)
	}
	return nil
}

func (b *MinIOObjectBackend) GetContainer(ctx context.Context, name string) (ContainerInfo, error) {
	if b == nil || b.client == nil {
		return ContainerInfo{}, errors.New("cloudcompat: minio backend not configured")
	}
	exists, err := b.client.BucketExists(ctx, name)
	if err != nil {
		return ContainerInfo{}, mapMinIOError(err)
	}
	if !exists {
		return ContainerInfo{}, ErrContainerNotFound
	}
	info := ContainerInfo{Name: name}
	if buckets, err := b.client.ListBuckets(ctx); err == nil {
		for _, bucket := range buckets {
			if bucket.Name == name {
				info.LastModified = bucket.CreationDate
				break
			}
		}
	}
	return info, nil
}

func (b *MinIOObjectBackend) ListContainers(ctx context.Context, opts ListContainersOptions) (ContainerPage, error) {
	if b == nil || b.client == nil {
		return ContainerPage{}, errors.New("cloudcompat: minio backend not configured")
	}
	buckets, err := b.client.ListBuckets(ctx)
	if err != nil {
		return ContainerPage{}, mapMinIOError(err)
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].Name < buckets[j].Name })
	all := make([]ContainerInfo, 0, len(buckets))
	for _, bucket := range buckets {
		if opts.Prefix != "" && !strings.HasPrefix(bucket.Name, opts.Prefix) {
			continue
		}
		if opts.Marker != "" && bucket.Name <= opts.Marker {
			continue
		}
		all = append(all, ContainerInfo{Name: bucket.Name, LastModified: bucket.CreationDate})
	}
	limit := opts.MaxResults
	if limit <= 0 || limit > BlobDefaultPageSize {
		limit = BlobDefaultPageSize
	}
	page := ContainerPage{}
	if len(all) > limit {
		page.Containers = all[:limit]
		page.NextMarker = page.Containers[len(page.Containers)-1].Name
	} else {
		page.Containers = all
	}
	return page, nil
}

func (b *MinIOObjectBackend) PutBlob(ctx context.Context, container, name string, data []byte, opts PutBlobOptions) (BlobInfo, error) {
	if b == nil || b.client == nil {
		return BlobInfo{}, errors.New("cloudcompat: minio backend not configured")
	}
	exists, err := b.client.BucketExists(ctx, container)
	if err != nil {
		return BlobInfo{}, mapMinIOError(err)
	}
	if !exists {
		return BlobInfo{}, ErrContainerNotFound
	}
	if opts.IfMatch != "" || opts.IfNoneMatch != "" {
		current, err := b.GetBlobProperties(ctx, container, name)
		switch {
		case err == nil:
			if err := matchPreconditions(opts.IfMatch, opts.IfNoneMatch, current.ETag); err != nil {
				return BlobInfo{}, err
			}
		case errors.Is(err, ErrBlobNotFound):
			if err := matchPreconditions(opts.IfMatch, opts.IfNoneMatch, ""); err != nil {
				return BlobInfo{}, err
			}
		default:
			return BlobInfo{}, err
		}
	}
	contentType := opts.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	putOpts := minio.PutObjectOptions{
		ContentType:  contentType,
		UserMetadata: metadataHeader(opts.Metadata),
		UserTags:     opts.Tags,
	}
	if opts.IfMatch != "" {
		putOpts.SetMatchETag(strings.Trim(opts.IfMatch, `"`))
	}
	if opts.IfNoneMatch != "" {
		putOpts.SetMatchETagExcept(strings.Trim(opts.IfNoneMatch, `"`))
	}
	upload, err := b.client.PutObject(ctx, container, name, bytes.NewReader(data), int64(len(data)), putOpts)
	if err != nil {
		return BlobInfo{}, mapMinIOError(err)
	}
	info := BlobInfo{
		Container:    container,
		Name:         name,
		Size:         int64(len(data)),
		ETag:         strings.Trim(upload.ETag, `"`),
		LastModified: upload.LastModified,
		Created:      upload.LastModified,
		ContentType:  contentType,
		Metadata:     metadataHeader(opts.Metadata),
		Tags:         opts.Tags,
	}
	// Content-MD5 is required by the Blob/S3 wire protocol for compatibility.
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-md5
	sum := md5.Sum(data)
	info.ContentMD5 = base64.StdEncoding.EncodeToString(sum[:])
	return info, nil
}

func (b *MinIOObjectBackend) GetBlob(ctx context.Context, container, name string, opts GetBlobOptions) (BlobResult, error) {
	if b == nil || b.client == nil {
		return BlobResult{}, errors.New("cloudcompat: minio backend not configured")
	}
	stat, err := b.client.StatObject(ctx, container, name, minio.StatObjectOptions{})
	if err != nil {
		return BlobResult{}, mapMinIOError(err)
	}
	info := minIOBlobInfo(container, name, stat)
	if err := matchPreconditions(opts.IfMatch, opts.IfNoneMatch, info.ETag); err != nil {
		return BlobResult{}, err
	}
	if opts.Range != nil {
		if opts.Range.Offset < 0 || opts.Range.Length == 0 || opts.Range.Offset >= info.Size {
			return BlobResult{}, ErrInvalidRange
		}
		if info.Size == 0 {
			return BlobResult{}, ErrInvalidRange
		}
	}
	getOpts := minio.GetObjectOptions{}
	if opts.Range != nil {
		end := info.Size - 1
		if opts.Range.Length > 0 && opts.Range.Offset+opts.Range.Length-1 < end {
			end = opts.Range.Offset + opts.Range.Length - 1
		}
		if err := getOpts.SetRange(opts.Range.Offset, end); err != nil {
			return BlobResult{}, ErrInvalidRange
		}
	}
	obj, err := b.client.GetObject(ctx, container, name, getOpts)
	if err != nil {
		return BlobResult{}, mapMinIOError(err)
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		return BlobResult{}, mapMinIOError(err)
	}
	if opts.Range != nil {
		expected := opts.Range.Length
		if expected < 0 || opts.Range.Offset+expected > info.Size {
			expected = info.Size - opts.Range.Offset
		}
		data = data[:min(int64(len(data)), expected)]
	}
	return BlobResult{Info: info, Data: data, TotalSize: info.Size}, nil
}

func (b *MinIOObjectBackend) GetBlobProperties(ctx context.Context, container, name string) (BlobInfo, error) {
	if b == nil || b.client == nil {
		return BlobInfo{}, errors.New("cloudcompat: minio backend not configured")
	}
	stat, err := b.client.StatObject(ctx, container, name, minio.StatObjectOptions{})
	if err != nil {
		return BlobInfo{}, mapMinIOError(err)
	}
	return minIOBlobInfo(container, name, stat), nil
}

func (b *MinIOObjectBackend) SetBlobProperties(ctx context.Context, container, name string, opts SetBlobPropertiesOptions) (BlobInfo, error) {
	if b == nil || b.client == nil {
		return BlobInfo{}, errors.New("cloudcompat: minio backend not configured")
	}
	current, err := b.GetBlobProperties(ctx, container, name)
	if err != nil {
		return BlobInfo{}, err
	}
	if err := matchPreconditions(opts.IfMatch, "", current.ETag); err != nil {
		return BlobInfo{}, err
	}
	dest := minio.CopyDestOptions{
		Bucket:          container,
		Object:          name,
		ReplaceMetadata: opts.ReplaceMetadata,
		UserMetadata:    metadataHeader(opts.Metadata),
		ReplaceTags:     opts.ReplaceTags,
		UserTags:        opts.Tags,
	}
	if opts.ContentType != nil {
		dest.ContentType = *opts.ContentType
	}
	src := minio.CopySrcOptions{Bucket: container, Object: name}
	if _, err := b.client.CopyObject(ctx, dest, src); err != nil {
		return BlobInfo{}, mapMinIOError(err)
	}
	return b.GetBlobProperties(ctx, container, name)
}

func (b *MinIOObjectBackend) DeleteBlob(ctx context.Context, container, name string, opts DeleteBlobOptions) error {
	if b == nil || b.client == nil {
		return errors.New("cloudcompat: minio backend not configured")
	}
	current, err := b.GetBlobProperties(ctx, container, name)
	if err != nil {
		return err
	}
	if err := matchPreconditions(opts.IfMatch, "", current.ETag); err != nil {
		return err
	}
	if err := b.client.RemoveObject(ctx, container, name, minio.RemoveObjectOptions{}); err != nil {
		return mapMinIOError(err)
	}
	return nil
}

func (b *MinIOObjectBackend) ListBlobs(ctx context.Context, container string, opts ListBlobsOptions) (BlobPage, error) {
	if b == nil || b.client == nil {
		return BlobPage{}, errors.New("cloudcompat: minio backend not configured")
	}
	exists, err := b.client.BucketExists(ctx, container)
	if err != nil {
		return BlobPage{}, mapMinIOError(err)
	}
	if !exists {
		return BlobPage{}, ErrContainerNotFound
	}
	all := make([]BlobInfo, 0)
	for obj := range b.client.ListObjects(ctx, container, minio.ListObjectsOptions{
		Prefix: opts.Prefix, Recursive: true,
	}) {
		if obj.Err != nil {
			return BlobPage{}, mapMinIOError(obj.Err)
		}
		if opts.Marker != "" && obj.Key <= opts.Marker {
			continue
		}
		all = append(all, minIOBlobInfo(container, obj.Key, obj))
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	limit := opts.MaxResults
	if limit <= 0 || limit > BlobDefaultPageSize {
		limit = BlobDefaultPageSize
	}
	page := BlobPage{}
	if len(all) > limit {
		page.Blobs = all[:limit]
		page.NextMarker = page.Blobs[len(page.Blobs)-1].Name
	} else {
		page.Blobs = all
	}
	return page, nil
}
