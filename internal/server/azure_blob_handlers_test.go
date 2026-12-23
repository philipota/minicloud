package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
)

type serverFakeBlobObj struct {
	info azurecompat.BlobInfo
	data []byte
}

type serverFakeBlobContainer struct {
	info  azurecompat.ContainerInfo
	blobs map[string]*serverFakeBlobObj
}

type serverFakeBlobBackend struct {
	mu         sync.Mutex
	containers map[string]*serverFakeBlobContainer
	counter    int
	now        time.Time
}

func newServerFakeBlobBackend() *serverFakeBlobBackend {
	return &serverFakeBlobBackend{
		containers: map[string]*serverFakeBlobContainer{},
		now:        time.Unix(1700000000, 0).UTC(),
	}
}

func cloneServerStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (f *serverFakeBlobBackend) nextETag() string {
	f.counter++
	return fmt.Sprintf("etag%08d", f.counter)
}

func (f *serverFakeBlobBackend) CreateContainer(_ context.Context, name string, metadata map[string]string) (azurecompat.ContainerInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.containers[name]; ok {
		return azurecompat.ContainerInfo{}, azurecompat.ErrContainerExists
	}
	info := azurecompat.ContainerInfo{Name: name, ETag: f.nextETag(), LastModified: f.now, Metadata: cloneServerStringMap(metadata)}
	f.containers[name] = &serverFakeBlobContainer{info: info, blobs: map[string]*serverFakeBlobObj{}}
	return info, nil
}

func (f *serverFakeBlobBackend) DeleteContainer(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[name]
	if !ok {
		return azurecompat.ErrContainerNotFound
	}
	if len(c.blobs) > 0 {
		return azurecompat.ErrContainerNotEmpty
	}
	delete(f.containers, name)
	return nil
}

func (f *serverFakeBlobBackend) GetContainer(_ context.Context, name string) (azurecompat.ContainerInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[name]
	if !ok {
		return azurecompat.ContainerInfo{}, azurecompat.ErrContainerNotFound
	}
	info := c.info
	info.Metadata = cloneServerStringMap(info.Metadata)
	return info, nil
}

func (f *serverFakeBlobBackend) ListContainers(_ context.Context, opts azurecompat.ListContainersOptions) (azurecompat.ContainerPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(f.containers))
	for name := range f.containers {
		if opts.Prefix != "" && !strings.HasPrefix(name, opts.Prefix) {
			continue
		}
		if opts.Marker != "" && name <= opts.Marker {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	limit := opts.MaxResults
	if limit <= 0 {
		limit = azurecompat.BlobDefaultPageSize
	}
	page := azurecompat.ContainerPage{}
	if len(names) > limit {
		names = names[:limit]
		page.NextMarker = names[len(names)-1]
	}
	for _, name := range names {
		info := f.containers[name].info
		info.Metadata = cloneServerStringMap(info.Metadata)
		page.Containers = append(page.Containers, info)
	}
	return page, nil
}

func (f *serverFakeBlobBackend) checkPreconditions(ifMatch, ifNoneMatch, current string) error {
	if ifMatch != "" && strings.Trim(ifMatch, `"`) != current {
		return azurecompat.ErrPreconditionFailed
	}
	if ifNoneMatch == "*" && current != "" {
		return azurecompat.ErrPreconditionFailed
	}
	return nil
}

func (f *serverFakeBlobBackend) PutBlob(_ context.Context, container, name string, data []byte, opts azurecompat.PutBlobOptions) (azurecompat.BlobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return azurecompat.BlobInfo{}, azurecompat.ErrContainerNotFound
	}
	existing := c.blobs[name]
	current := ""
	if existing != nil {
		current = existing.info.ETag
	}
	if err := f.checkPreconditions(opts.IfMatch, opts.IfNoneMatch, current); err != nil {
		return azurecompat.BlobInfo{}, err
	}
	sum := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%x", data)))
	_ = sum
	info := azurecompat.BlobInfo{
		Container: container, Name: name, Size: int64(len(data)), ETag: f.nextETag(),
		LastModified: f.now, Created: f.now, ContentType: opts.ContentType,
		Metadata: cloneServerStringMap(opts.Metadata), Tags: cloneServerStringMap(opts.Tags),
	}
	c.blobs[name] = &serverFakeBlobObj{info: info, data: append([]byte(nil), data...)}
	c.info.LastModified = f.now
	out := info
	out.Metadata = cloneServerStringMap(info.Metadata)
	out.Tags = cloneServerStringMap(info.Tags)
	return out, nil
}

func (f *serverFakeBlobBackend) GetBlob(_ context.Context, container, name string, opts azurecompat.GetBlobOptions) (azurecompat.BlobResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return azurecompat.BlobResult{}, azurecompat.ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return azurecompat.BlobResult{}, azurecompat.ErrBlobNotFound
	}
	if err := f.checkPreconditions(opts.IfMatch, opts.IfNoneMatch, obj.info.ETag); err != nil {
		return azurecompat.BlobResult{}, err
	}
	data := append([]byte(nil), obj.data...)
	if opts.Range != nil {
		size := int64(len(data))
		if opts.Range.Offset < 0 || opts.Range.Offset >= size || opts.Range.Length == 0 {
			return azurecompat.BlobResult{}, azurecompat.ErrInvalidRange
		}
		end := size
		if opts.Range.Length > 0 && opts.Range.Offset+opts.Range.Length < end {
			end = opts.Range.Offset + opts.Range.Length
		}
		data = data[opts.Range.Offset:end]
	}
	info := obj.info
	info.Metadata = cloneServerStringMap(info.Metadata)
	info.Tags = cloneServerStringMap(info.Tags)
	return azurecompat.BlobResult{Info: info, Data: data, TotalSize: obj.info.Size}, nil
}

func (f *serverFakeBlobBackend) GetBlobProperties(_ context.Context, container, name string) (azurecompat.BlobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return azurecompat.BlobInfo{}, azurecompat.ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return azurecompat.BlobInfo{}, azurecompat.ErrBlobNotFound
	}
	info := obj.info
	info.Metadata = cloneServerStringMap(info.Metadata)
	info.Tags = cloneServerStringMap(info.Tags)
	return info, nil
}

func (f *serverFakeBlobBackend) SetBlobProperties(_ context.Context, container, name string, opts azurecompat.SetBlobPropertiesOptions) (azurecompat.BlobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return azurecompat.BlobInfo{}, azurecompat.ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return azurecompat.BlobInfo{}, azurecompat.ErrBlobNotFound
	}
	if opts.ContentType != nil {
		obj.info.ContentType = *opts.ContentType
	}
	if opts.ReplaceMetadata {
		obj.info.Metadata = cloneServerStringMap(opts.Metadata)
	}
	if opts.ReplaceTags {
		obj.info.Tags = cloneServerStringMap(opts.Tags)
	}
	obj.info.ETag = f.nextETag()
	obj.info.LastModified = f.now
	return obj.info, nil
}

func (f *serverFakeBlobBackend) DeleteBlob(_ context.Context, container, name string, opts azurecompat.DeleteBlobOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return azurecompat.ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return azurecompat.ErrBlobNotFound
	}
	if err := f.checkPreconditions(opts.IfMatch, "", obj.info.ETag); err != nil {
		return err
	}
	delete(c.blobs, name)
	return nil
}

func (f *serverFakeBlobBackend) ListBlobs(_ context.Context, container string, opts azurecompat.ListBlobsOptions) (azurecompat.BlobPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return azurecompat.BlobPage{}, azurecompat.ErrContainerNotFound
	}
	names := make([]string, 0, len(c.blobs))
	for name := range c.blobs {
		if opts.Prefix != "" && !strings.HasPrefix(name, opts.Prefix) {
			continue
		}
		if opts.Marker != "" && name <= opts.Marker {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	limit := opts.MaxResults
	if limit <= 0 {
		limit = azurecompat.BlobDefaultPageSize
	}
	page := azurecompat.BlobPage{}
	if len(names) > limit {
		names = names[:limit]
		page.NextMarker = names[len(names)-1]
	}
	for _, name := range names {
		info := c.blobs[name].info
		info.Metadata = cloneServerStringMap(info.Metadata)
		info.Tags = cloneServerStringMap(info.Tags)
		page.Blobs = append(page.Blobs, info)
	}
	return page, nil
}

func blobServerRawRequest(t *testing.T, method, url, token string, body []byte, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw, res.Header
}

func decodeServerBlobError(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	var envelope struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	if err := xml.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("decode blob XML error %q: %v", string(raw), err)
	}
	return envelope.Code, envelope.Message
}

func TestAzureBlobHandlerWireRBACAuditAndNoSecretLeak(t *testing.T) {
	e := newEnv(t)
	backend := newServerFakeBlobBackend()
	e.srv.SetAzureBlobBackend(backend)
	ts := httptest.NewServer(e.srv.AzureBlobHandler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/api/v1/blob"

	// Unauthenticated request is rejected by s.auth.
	st, raw, _ := blobServerRawRequest(t, http.MethodPut, base+"/media?restype=container", "", nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("unauth container create=%d body=%s", st, raw)
	}

	// Reader has resources/read only, so writes are denied without echoing payload.
	const deniedPayload = "reader-secret-value"
	st, raw, _ = blobServerRawRequest(t, http.MethodPut, base+"/media?restype=container", e.readerToken, nil, nil)
	if st != http.StatusForbidden {
		t.Fatalf("reader container create=%d body=%s", st, raw)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodPut, base+"/media/denied.txt", e.readerToken, []byte(deniedPayload), nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), deniedPayload) {
		t.Fatalf("reader blob put=%d body=%s", st, raw)
	}

	// Owner creates container and writes a blob through the Azure Blob wire.
	st, raw, hdr := blobServerRawRequest(t, http.MethodPut, base+"/media?restype=container", e.ownerToken, nil, map[string]string{
		"x-ms-version":           "2021-12-02",
		"x-ms-client-request-id": "blob-client-1",
	})
	if st != http.StatusCreated {
		t.Fatalf("owner container create=%d body=%s", st, raw)
	}
	if hdr.Get("ETag") == "" || hdr.Get("x-ms-version") != "2021-12-02" || hdr.Get("x-ms-client-request-id") != "blob-client-1" || hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("container headers=%v", hdr)
	}

	const blobContent = "hello-blob-secret-content"
	st, raw, hdr = blobServerRawRequest(t, http.MethodPut, base+"/media/folder/hello.txt", e.ownerToken, []byte(blobContent), map[string]string{
		"Content-Type":   "text/plain",
		"x-ms-blob-type": "BlockBlob",
		"x-ms-meta-lang": "en",
		"x-ms-tags":      "tier=gold",
	})
	if st != http.StatusCreated {
		t.Fatalf("owner blob put=%d body=%s", st, raw)
	}
	etag := hdr.Get("ETag")
	if etag == "" || !strings.HasPrefix(etag, `"`) {
		t.Fatalf("blob ETag=%q", etag)
	}

	// GET, HEAD, range and list.
	st, raw, hdr = blobServerRawRequest(t, http.MethodGet, base+"/media/folder/hello.txt", e.readerToken, nil, nil)
	if st != http.StatusOK || string(raw) != blobContent || hdr.Get("ETag") != etag || hdr.Get("x-ms-meta-lang") != "en" {
		t.Fatalf("blob get=%d body=%q headers=%v", st, raw, hdr)
	}
	st, raw, hdr = blobServerRawRequest(t, http.MethodHead, base+"/media/folder/hello.txt", e.readerToken, nil, nil)
	if st != http.StatusOK || len(raw) != 0 || hdr.Get("Content-Length") != fmt.Sprint(len(blobContent)) {
		t.Fatalf("blob head=%d body=%q headers=%v", st, raw, hdr)
	}
	st, raw, hdr = blobServerRawRequest(t, http.MethodGet, base+"/media/folder/hello.txt", e.readerToken, nil, map[string]string{"Range": "bytes=0-4"})
	if st != http.StatusPartialContent || string(raw) != "hello" || hdr.Get("Content-Range") == "" {
		t.Fatalf("blob range=%d body=%q headers=%v", st, raw, hdr)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodGet, base+"/media?restype=container&comp=list&prefix=folder/", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), "folder/hello.txt") {
		t.Fatalf("blob list=%d body=%s", st, raw)
	}

	// Legacy Azure storage scope is accepted and mapped to storage RBAC.
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	ownerUID := me["uid"].(string)
	storageToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "blob-client", []string{azurecompat.AudienceStorage + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodPut, base+"/media/storage-scope.txt", storageToken, []byte("storage-scope-payload"), map[string]string{"x-ms-blob-type": "BlockBlob"})
	if st != http.StatusCreated {
		t.Fatalf("storage scope put=%d body=%s", st, raw)
	}
	vaultToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "blob-client", []string{azurecompat.AudienceVault + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodPut, base+"/media/wrong-scope.txt", vaultToken, []byte("wrong-scope"), map[string]string{"x-ms-blob-type": "BlockBlob"})
	if st != http.StatusForbidden || strings.Contains(string(raw), "wrong-scope") {
		t.Fatalf("vault scope put=%d body=%s", st, raw)
	}

	// Azure errors are XML with x-ms-error-code and never leak backend text.
	st, raw, hdr = blobServerRawRequest(t, http.MethodGet, base+"/media/missing.txt", e.readerToken, nil, nil)
	if st != http.StatusNotFound || hdr.Get("x-ms-error-code") != "BlobNotFound" {
		t.Fatalf("missing blob=%d headers=%v body=%s", st, hdr, raw)
	}
	if code, _ := decodeServerBlobError(t, raw); code != "BlobNotFound" {
		t.Fatalf("missing blob code=%q body=%s", code, raw)
	}

	// Audit records requests but no body, metadata or secret values.
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	for _, secret := range []string{deniedPayload, blobContent, "tier=gold", "storage-scope-payload"} {
		if strings.Contains(auditJSON, secret) {
			t.Fatalf("audit leaked %q: %s", secret, auditJSON)
		}
	}
	blobAudits := 0
	deniedAudits := 0
	for _, ev := range events {
		if ev.Action == "blob.request" {
			blobAudits++
			if ev.Result == "Denied" {
				deniedAudits++
			}
			for _, forbidden := range []string{"body", "value", "metadata", "token", "password"} {
				if _, ok := ev.Details[forbidden]; ok {
					t.Fatalf("audit details contain %q: %+v", forbidden, ev)
				}
			}
		}
	}
	if blobAudits == 0 || deniedAudits == 0 {
		t.Fatalf("missing blob audit events audits=%d denied=%d", blobAudits, deniedAudits)
	}
}

func TestAzureBlobBackendFromEnvDoesNotLeakSecret(t *testing.T) {
	for _, key := range []string{
		"MINICLOUD_MINIO_ENDPOINT", "MINIO_ENDPOINT", "S3_ENDPOINT",
		"MINICLOUD_MINIO_ACCESS_KEY", "MINIO_ACCESS_KEY", "MINIO_ROOT_USER", "S3_ACCESS_KEY",
		"MINICLOUD_MINIO_SECRET_KEY", "MINIO_SECRET_KEY", "MINIO_ROOT_PASSWORD", "S3_SECRET_KEY",
		"MINICLOUD_MINIO_SECURE", "MINIO_SECURE", "MINICLOUD_MINIO_USE_TLS",
	} {
		t.Setenv(key, "")
	}

	const sentinelSecret = "never-echo-this-secret-key"
	t.Setenv("MINICLOUD_MINIO_SECRET_KEY", sentinelSecret)
	if _, err := NewAzureBlobBackendFromEnv(); err == nil {
		t.Fatal("expected error when endpoint/access key are missing")
	} else if strings.Contains(err.Error(), sentinelSecret) {
		t.Fatalf("config error leaked secret: %v", err)
	}

	t.Setenv("MINICLOUD_MINIO_ENDPOINT", "https://minio.internal:9000")
	t.Setenv("MINICLOUD_MINIO_ACCESS_KEY", "app")
	backend, err := NewAzureBlobBackendFromEnv()
	if err != nil {
		t.Fatalf("NewAzureBlobBackendFromEnv: %v", err)
	}
	if backend == nil {
		t.Fatal("expected MinIO backend")
	}
}
