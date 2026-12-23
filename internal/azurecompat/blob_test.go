package azurecompat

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
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeBlobObject struct {
	info BlobInfo
	data []byte
}

type fakeBlobContainer struct {
	info  ContainerInfo
	blobs map[string]*fakeBlobObject
}

type fakeObjectBackend struct {
	mu         sync.Mutex
	now        func() time.Time
	containers map[string]*fakeBlobContainer
	counter    int
}

func newFakeObjectBackend(now func() time.Time) *fakeObjectBackend {
	if now == nil {
		now = func() time.Time { return time.Unix(1700000000, 0).UTC() }
	}
	return &fakeObjectBackend{now: now, containers: make(map[string]*fakeBlobContainer)}
}

func (f *fakeObjectBackend) nextETag() string {
	f.counter++
	return fmt.Sprintf("etag%08d", f.counter)
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (f *fakeObjectBackend) CreateContainer(_ context.Context, name string, metadata map[string]string) (ContainerInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.containers[name]; exists {
		return ContainerInfo{}, ErrContainerExists
	}
	info := ContainerInfo{
		Name:         name,
		ETag:         f.nextETag(),
		LastModified: f.now(),
		Metadata:     cloneStringMap(metadata),
	}
	f.containers[name] = &fakeBlobContainer{info: info, blobs: make(map[string]*fakeBlobObject)}
	return info, nil
}

func (f *fakeObjectBackend) DeleteContainer(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	container, ok := f.containers[name]
	if !ok {
		return ErrContainerNotFound
	}
	if len(container.blobs) > 0 {
		return ErrContainerNotEmpty
	}
	delete(f.containers, name)
	return nil
}

func (f *fakeObjectBackend) GetContainer(_ context.Context, name string) (ContainerInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	container, ok := f.containers[name]
	if !ok {
		return ContainerInfo{}, ErrContainerNotFound
	}
	info := container.info
	info.Metadata = cloneStringMap(info.Metadata)
	return info, nil
}

func (f *fakeObjectBackend) ListContainers(_ context.Context, opts ListContainersOptions) (ContainerPage, error) {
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
		limit = BlobDefaultPageSize
	}
	page := ContainerPage{}
	if len(names) > limit {
		names = names[:limit]
		page.NextMarker = names[len(names)-1]
	}
	for _, name := range names {
		info := f.containers[name].info
		info.Metadata = cloneStringMap(info.Metadata)
		page.Containers = append(page.Containers, info)
	}
	return page, nil
}

func (f *fakeObjectBackend) PutBlob(_ context.Context, container, name string, data []byte, opts PutBlobOptions) (BlobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return BlobInfo{}, ErrContainerNotFound
	}
	existing := c.blobs[name]
	current := ""
	created := f.now()
	if existing != nil {
		current = existing.info.ETag
		created = existing.info.Created
	}
	if err := matchPreconditions(opts.IfMatch, opts.IfNoneMatch, current); err != nil {
		return BlobInfo{}, err
	}
	now := f.now()
	info := BlobInfo{
		Container:    container,
		Name:         name,
		Size:         int64(len(data)),
		ETag:         f.nextETag(),
		LastModified: now,
		Created:      created,
		ContentType:  opts.ContentType,
		Metadata:     cloneStringMap(opts.Metadata),
		Tags:         cloneStringMap(opts.Tags),
	}
	sum := md5.Sum(data)
	info.ContentMD5 = base64.StdEncoding.EncodeToString(sum[:])
	c.blobs[name] = &fakeBlobObject{info: info, data: append([]byte(nil), data...)}
	c.info.LastModified = now
	out := info
	out.Metadata = cloneStringMap(info.Metadata)
	out.Tags = cloneStringMap(info.Tags)
	return out, nil
}

func (f *fakeObjectBackend) GetBlob(_ context.Context, container, name string, opts GetBlobOptions) (BlobResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return BlobResult{}, ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return BlobResult{}, ErrBlobNotFound
	}
	if err := matchPreconditions(opts.IfMatch, opts.IfNoneMatch, obj.info.ETag); err != nil {
		return BlobResult{}, err
	}
	data := append([]byte(nil), obj.data...)
	if opts.Range != nil {
		size := int64(len(data))
		if opts.Range.Offset < 0 || opts.Range.Offset >= size || opts.Range.Length == 0 {
			return BlobResult{}, ErrInvalidRange
		}
		end := size
		if opts.Range.Length > 0 && opts.Range.Offset+opts.Range.Length < end {
			end = opts.Range.Offset + opts.Range.Length
		}
		data = data[opts.Range.Offset:end]
	}
	info := obj.info
	info.Metadata = cloneStringMap(info.Metadata)
	info.Tags = cloneStringMap(info.Tags)
	return BlobResult{Info: info, Data: data, TotalSize: obj.info.Size}, nil
}

func (f *fakeObjectBackend) GetBlobProperties(_ context.Context, container, name string) (BlobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return BlobInfo{}, ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return BlobInfo{}, ErrBlobNotFound
	}
	info := obj.info
	info.Metadata = cloneStringMap(info.Metadata)
	info.Tags = cloneStringMap(info.Tags)
	return info, nil
}

func (f *fakeObjectBackend) SetBlobProperties(_ context.Context, container, name string, opts SetBlobPropertiesOptions) (BlobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return BlobInfo{}, ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return BlobInfo{}, ErrBlobNotFound
	}
	if err := matchPreconditions(opts.IfMatch, "", obj.info.ETag); err != nil {
		return BlobInfo{}, err
	}
	if opts.ContentType != nil {
		obj.info.ContentType = *opts.ContentType
	}
	if opts.ReplaceMetadata {
		obj.info.Metadata = cloneStringMap(opts.Metadata)
	}
	if opts.ReplaceTags {
		obj.info.Tags = cloneStringMap(opts.Tags)
	}
	obj.info.ETag = f.nextETag()
	obj.info.LastModified = f.now()
	info := obj.info
	info.Metadata = cloneStringMap(info.Metadata)
	info.Tags = cloneStringMap(info.Tags)
	return info, nil
}

func (f *fakeObjectBackend) DeleteBlob(_ context.Context, container, name string, opts DeleteBlobOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return ErrContainerNotFound
	}
	obj, ok := c.blobs[name]
	if !ok {
		return ErrBlobNotFound
	}
	if err := matchPreconditions(opts.IfMatch, "", obj.info.ETag); err != nil {
		return err
	}
	delete(c.blobs, name)
	c.info.LastModified = f.now()
	return nil
}

func (f *fakeObjectBackend) ListBlobs(_ context.Context, container string, opts ListBlobsOptions) (BlobPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.containers[container]
	if !ok {
		return BlobPage{}, ErrContainerNotFound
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
		limit = BlobDefaultPageSize
	}
	page := BlobPage{}
	if len(names) > limit {
		names = names[:limit]
		page.NextMarker = names[len(names)-1]
	}
	for _, name := range names {
		info := c.blobs[name].info
		info.Metadata = cloneStringMap(info.Metadata)
		info.Tags = cloneStringMap(info.Tags)
		page.Blobs = append(page.Blobs, info)
	}
	return page, nil
}

func newTestBlobHandler(t *testing.T, cfg BlobHandlerConfig) (*BlobHandler, *fakeObjectBackend) {
	t.Helper()
	if cfg.Backend == nil {
		fake := newFakeObjectBackend(nil)
		cfg.Backend = fake
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Unix(1700000000, 0).UTC() }
	}
	handler, err := NewBlobHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fake, _ := cfg.Backend.(*fakeObjectBackend)
	return handler, fake
}

func blobRequest(t *testing.T, h *BlobHandler, method, target string, body []byte, headers map[string]string) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://minicloud.test"+target, reader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	if h != nil {
		h.ServeHTTP(rr, req)
	}
	return rr, rr.Body.Bytes()
}

func decodeBlobError(t *testing.T, rr *httptest.ResponseRecorder, body []byte) blobErrorXML {
	t.Helper()
	var errXML blobErrorXML
	if err := xml.Unmarshal(body, &errXML); err != nil {
		t.Fatalf("decode blob error XML %q: %v", string(body), err)
	}
	return errXML
}

func TestBlobHandlerWireRoundTrip(t *testing.T) {
	handler, _ := newTestBlobHandler(t, BlobHandlerConfig{
		AccountName: "minicloud",
		PageSize:    10,
	})

	// Container create / conflict / properties.
	rr, body := blobRequest(t, handler, http.MethodPut, "/media?restype=container", nil, map[string]string{
		"x-ms-meta-owner":        "alice",
		"x-ms-version":           "2021-12-02",
		"x-ms-client-request-id": "client-1",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create container status=%d body=%s", rr.Code, body)
	}
	if rr.Header().Get("ETag") == "" {
		t.Fatalf("create container missing ETag: %v", rr.Header())
	}
	if rr.Header().Get(HeaderMSVersion) != "2021-12-02" || rr.Header().Get(HeaderClientRequestID) != "client-1" {
		t.Fatalf("correlation headers = %v", rr.Header())
	}
	if rr.Header().Get(HeaderRequestID) == "" {
		t.Fatalf("missing x-ms-request-id")
	}
	rr, body = blobRequest(t, handler, http.MethodPut, "/media?restype=container", nil, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("duplicate container status=%d body=%s", rr.Code, body)
	}
	if rr.Header().Get("x-ms-error-code") != "ContainerAlreadyExists" {
		t.Fatalf("error header=%q", rr.Header().Get("x-ms-error-code"))
	}
	if errXML := decodeBlobError(t, rr, body); errXML.Code != "ContainerAlreadyExists" {
		t.Fatalf("error code=%q", errXML.Code)
	}
	rr, _ = blobRequest(t, handler, http.MethodGet, "/media?restype=container", nil, nil)
	if rr.Code != http.StatusOK || rr.Header().Get("x-ms-meta-owner") != "alice" {
		t.Fatalf("get container status=%d headers=%v", rr.Code, rr.Header())
	}
	rr, _ = blobRequest(t, handler, http.MethodHead, "/media?restype=container", nil, nil)
	if rr.Code != http.StatusOK || rr.Body.Len() != 0 {
		t.Fatalf("head container status=%d body=%q", rr.Code, rr.Body.String())
	}

	// Blob PUT with content type, metadata and tags.
	blobContent := []byte("hello blob")
	rr, body = blobRequest(t, handler, http.MethodPut, "/media/folder/hello.txt", blobContent, map[string]string{
		"Content-Type":   "text/plain",
		"x-ms-blob-type": "BlockBlob",
		"x-ms-meta-lang": "en",
		"x-ms-tags":      "tier=gold&team=platform",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("put blob status=%d body=%s", rr.Code, body)
	}
	etag := rr.Header().Get("ETag")
	if etag == "" || !strings.HasPrefix(etag, "\"") {
		t.Fatalf("put blob ETag=%q", etag)
	}
	sum := md5.Sum(blobContent)
	if got, want := rr.Header().Get("Content-MD5"), base64.StdEncoding.EncodeToString(sum[:]); got != want {
		t.Fatalf("Content-MD5=%q want %q", got, want)
	}
	if rr.Header().Get("x-ms-request-server-encrypted") != "true" {
		t.Fatalf("missing server-encrypted header")
	}

	// HEAD blob.
	rr, body = blobRequest(t, handler, http.MethodHead, "/media/folder/hello.txt", nil, nil)
	if rr.Code != http.StatusOK || len(body) != 0 {
		t.Fatalf("head blob status=%d body=%q", rr.Code, body)
	}
	if rr.Header().Get("Content-Length") != "10" || rr.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("head blob headers=%v", rr.Header())
	}
	if rr.Header().Get("ETag") != etag || rr.Header().Get("x-ms-meta-lang") != "en" {
		t.Fatalf("head blob metadata headers=%v", rr.Header())
	}
	if rr.Header().Get("x-ms-tags") != "team=platform&tier=gold" && rr.Header().Get("x-ms-tags") != "tier=gold&team=platform" {
		t.Fatalf("head blob tags=%q", rr.Header().Get("x-ms-tags"))
	}

	// GET blob.
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, nil)
	if rr.Code != http.StatusOK || string(body) != string(blobContent) {
		t.Fatalf("get blob status=%d body=%q", rr.Code, body)
	}
	if rr.Header().Get("ETag") != etag || rr.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("get blob headers=%v", rr.Header())
	}

	// Ranged reads: explicit range, open-ended range, suffix range, invalid range.
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, map[string]string{"Range": "bytes=0-4"})
	if rr.Code != http.StatusPartialContent || string(body) != "hello" {
		t.Fatalf("range 0-4 status=%d body=%q", rr.Code, body)
	}
	if rr.Header().Get("Content-Range") != "bytes 0-4/10" {
		t.Fatalf("Content-Range=%q", rr.Header().Get("Content-Range"))
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, map[string]string{"Range": "bytes=6-"})
	if rr.Code != http.StatusPartialContent || string(body) != "blob" {
		t.Fatalf("range 6- status=%d body=%q", rr.Code, body)
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, map[string]string{"Range": "bytes=-3"})
	if rr.Code != http.StatusPartialContent || string(body) != "lob" {
		t.Fatalf("suffix range status=%d body=%q", rr.Code, body)
	}
	if rr.Header().Get("Content-Range") != "bytes 7-9/10" {
		t.Fatalf("suffix Content-Range=%q", rr.Header().Get("Content-Range"))
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, map[string]string{"Range": "bytes=99-100"})
	if rr.Code != http.StatusRequestedRangeNotSatisfiable || decodeBlobError(t, rr, body).Code != "InvalidRange" {
		t.Fatalf("invalid range status=%d body=%s", rr.Code, body)
	}

	// Conditional GET If-None-Match returns 304; mismatched If-Match PUT returns 412.
	rr, _ = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, map[string]string{"If-None-Match": etag})
	if rr.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match GET status=%d", rr.Code)
	}
	rr, body = blobRequest(t, handler, http.MethodPut, "/media/folder/hello.txt", []byte("bad"), map[string]string{"If-Match": `"wrong-etag"`})
	if rr.Code != http.StatusPreconditionFailed || decodeBlobError(t, rr, body).Code != "ConditionNotMet" {
		t.Fatalf("If-Match PUT status=%d body=%s", rr.Code, body)
	}
	// Correct If-Match allows update and rotates the ETag.
	rr, _ = blobRequest(t, handler, http.MethodPut, "/media/folder/hello.txt", []byte("hello blob v2"), map[string]string{
		"If-Match": etag, "x-ms-blob-type": "BlockBlob",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("conditional update status=%d body=%s", rr.Code, rr.Body.String())
	}
	newETag := rr.Header().Get("ETag")
	if newETag == "" || newETag == etag {
		t.Fatalf("expected rotated ETag, got %q", newETag)
	}
	// If-None-Match "*" refuses overwriting an existing blob.
	rr, _ = blobRequest(t, handler, http.MethodPut, "/media/folder/hello.txt", []byte("won't write"), map[string]string{"If-None-Match": "*"})
	if rr.Code != http.StatusPreconditionFailed {
		t.Fatalf("If-None-Match * existing status=%d", rr.Code)
	}

	// Metadata and tags update components.
	rr, _ = blobRequest(t, handler, http.MethodPut, "/media/folder/hello.txt?comp=metadata", nil, map[string]string{
		"x-ms-meta-lang": "fr", "x-ms-meta-new": "value",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("set metadata status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr, _ = blobRequest(t, handler, http.MethodHead, "/media/folder/hello.txt", nil, nil)
	if rr.Header().Get("x-ms-meta-lang") != "fr" || rr.Header().Get("x-ms-meta-new") != "value" {
		t.Fatalf("updated metadata headers=%v", rr.Header())
	}
	tagsPayload := `<Tags><TagSet><Tag><Key>tier</Key><Value>silver</Value></Tag></TagSet></Tags>`
	rr, _ = blobRequest(t, handler, http.MethodPut, "/media/folder/hello.txt?comp=tags", []byte(tagsPayload), map[string]string{"Content-Type": "application/xml"})
	if rr.Code != http.StatusOK {
		t.Fatalf("put tags status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt?comp=tags", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("get tags status=%d body=%s", rr.Code, body)
	}
	var decodedTags tagsXML
	if err := xml.Unmarshal(body, &decodedTags); err != nil || len(decodedTags.TagSet.Tags) != 1 || decodedTags.TagSet.Tags[0].Value != "silver" {
		t.Fatalf("get tags tags=%+v err=%v body=%s", decodedTags, err, body)
	}

	// Delete with wrong ETag fails, with matching ETag succeeds.
	rr, _ = blobRequest(t, handler, http.MethodDelete, "/media/folder/hello.txt", nil, map[string]string{"If-Match": `"stale"`})
	if rr.Code != http.StatusPreconditionFailed {
		t.Fatalf("delete wrong ETag status=%d", rr.Code)
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("get blob before delete status=%d", rr.Code)
	}
	currentETag := rr.Header().Get("ETag")
	if currentETag != newETag {
		// metadata/tags updates rotate the ETag in the fake.
		currentETag = rr.Header().Get("ETag")
	}
	rr, _ = blobRequest(t, handler, http.MethodDelete, "/media/folder/hello.txt", nil, map[string]string{"If-Match": currentETag})
	if rr.Code != http.StatusAccepted || rr.Header().Get("x-ms-delete-type-permanent") != "true" {
		t.Fatalf("delete blob status=%d headers=%v", rr.Code, rr.Header())
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/folder/hello.txt", nil, nil)
	if rr.Code != http.StatusNotFound || decodeBlobError(t, rr, body).Code != "BlobNotFound" {
		t.Fatalf("get deleted blob status=%d body=%s", rr.Code, body)
	}
}

func TestBlobHandlerListPagination(t *testing.T) {
	handler, _ := newTestBlobHandler(t, BlobHandlerConfig{AccountName: "minicloud", PageSize: 2})
	for _, container := range []string{"alpha", "bravo", "charlie"} {
		rr, body := blobRequest(t, handler, http.MethodPut, "/"+container+"?restype=container", nil, nil)
		if rr.Code != http.StatusCreated {
			t.Fatalf("create %s status=%d body=%s", container, rr.Code, body)
		}
	}
	// Account-level container list with marker pagination.
	rr, body := blobRequest(t, handler, http.MethodGet, "/?comp=list&maxresults=1", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list containers status=%d body=%s", rr.Code, body)
	}
	var page listContainersXML
	if err := xml.Unmarshal(body, &page); err != nil {
		t.Fatalf("decode container list: %v body=%s", err, body)
	}
	if len(page.Containers.Items) != 1 || page.Containers.Items[0].Name != "alpha" || page.NextMarker != "alpha" {
		t.Fatalf("container page 1 = %+v", page)
	}
	if page.ServiceEndpoint == "" {
		t.Fatalf("missing ServiceEndpoint")
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/?comp=list&maxresults=1&marker="+page.NextMarker, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list containers page 2 status=%d body=%s", rr.Code, body)
	}
	page = listContainersXML{}
	if err := xml.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Containers.Items) != 1 || page.Containers.Items[0].Name != "bravo" || page.NextMarker != "bravo" {
		t.Fatalf("container page 2 = %+v", page)
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/?comp=list&prefix=ch", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list containers prefix status=%d body=%s", rr.Code, body)
	}
	page = listContainersXML{}
	_ = xml.Unmarshal(body, &page)
	if len(page.Containers.Items) != 1 || page.Containers.Items[0].Name != "charlie" || page.NextMarker != "" {
		t.Fatalf("container prefix page = %+v", page)
	}

	// Blob list inside alpha with maxresults=2 and nextMarker follow-up.
	for _, name := range []string{"a/1", "a/2", "b/1", "b/2", "c/1"} {
		rr, body := blobRequest(t, handler, http.MethodPut, "/alpha/"+name, []byte(name), map[string]string{"x-ms-meta-key": name})
		if rr.Code != http.StatusCreated {
			t.Fatalf("put %s status=%d body=%s", name, rr.Code, body)
		}
	}
	var names []string
	marker := ""
	for pages := 0; pages < 5; pages++ {
		target := "/alpha?restype=container&comp=list&maxresults=2"
		if marker != "" {
			target += "&marker=" + marker
		}
		rr, body = blobRequest(t, handler, http.MethodGet, target, nil, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("list blobs status=%d body=%s", rr.Code, body)
		}
		var blobPage listBlobsXML
		if err := xml.Unmarshal(body, &blobPage); err != nil {
			t.Fatalf("decode blob list: %v body=%s", err, body)
		}
		if blobPage.ContainerName != "alpha" {
			t.Fatalf("ContainerName=%q", blobPage.ContainerName)
		}
		for _, item := range blobPage.Blobs.Items {
			names = append(names, item.Name)
			if item.Properties.BlobType != "BlockBlob" || item.Properties.Etag == "" || item.Properties.ContentLength != int64(len(item.Name)) {
				t.Fatalf("blob list item properties = %+v", item.Properties)
			}
		}
		if blobPage.NextMarker == "" {
			break
		}
		if pages == 4 {
			t.Fatalf("pagination did not terminate")
		}
		marker = blobPage.NextMarker
	}
	want := []string{"a/1", "a/2", "b/1", "b/2", "c/1"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("listed names=%v want %v", names, want)
	}
	// Prefix filter with metadata include.
	rr, body = blobRequest(t, handler, http.MethodGet, "/alpha?restype=container&comp=list&prefix=b/&include=metadata", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list prefix status=%d body=%s", rr.Code, body)
	}
	var filtered listBlobsXML
	if err := xml.Unmarshal(body, &filtered); err != nil {
		t.Fatal(err)
	}
	if len(filtered.Blobs.Items) != 2 || filtered.Blobs.Items[0].Name != "b/1" {
		t.Fatalf("prefix list = %+v", filtered.Blobs.Items)
	}
	if filtered.Blobs.Items[0].Metadata == nil || (*filtered.Blobs.Items[0].Metadata)["key"] != "b/1" {
		t.Fatalf("expected metadata on list item: %+v", filtered.Blobs.Items[0])
	}

	// Container deletion refuses non-empty, succeeds after deleting blobs.
	rr, body = blobRequest(t, handler, http.MethodDelete, "/alpha?restype=container", nil, nil)
	if rr.Code != http.StatusConflict || decodeBlobError(t, rr, body).Code != "ContainerNotEmpty" {
		t.Fatalf("delete non-empty status=%d body=%s", rr.Code, body)
	}
	for _, name := range want {
		rr, _ = blobRequest(t, handler, http.MethodDelete, "/alpha/"+name, nil, nil)
		if rr.Code != http.StatusAccepted {
			t.Fatalf("delete %s status=%d", name, rr.Code)
		}
	}
	rr, _ = blobRequest(t, handler, http.MethodDelete, "/alpha?restype=container", nil, nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("delete empty container status=%d", rr.Code)
	}
	rr, body = blobRequest(t, handler, http.MethodHead, "/alpha?restype=container", nil, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("head deleted container status=%d body=%s", rr.Code, body)
	}
}

func TestBlobHandlerAuthValidationAndNoTokenLeak(t *testing.T) {
	const expectedToken = "auth-token-value-must-not-leak"
	handler, _ := newTestBlobHandler(t, BlobHandlerConfig{
		Authorize: func(r *http.Request) error {
			if r.Header.Get("Authorization") != "Bearer "+expectedToken {
				return errors.New("invalid bearer: " + r.Header.Get("Authorization"))
			}
			return nil
		},
	})
	// Rejected request must return Azure XML error and never echo the token.
	rr, body := blobRequest(t, handler, http.MethodPut, "/media?restype=container", nil, map[string]string{
		"Authorization": "Bearer wrong-secret-token",
	})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("unauthorized status=%d body=%s", rr.Code, body)
	}
	if strings.Contains(string(body), "wrong-secret-token") || strings.Contains(string(rr.Header().Values("X-Ms-Error-Code")[0]), "wrong-secret-token") {
		t.Fatalf("response leaked rejected token: body=%s headers=%v", body, rr.Header())
	}
	if code := decodeBlobError(t, rr, body).Code; code != "AuthenticationFailed" {
		t.Fatalf("auth error code=%q", code)
	}
	rr, body = blobRequest(t, handler, http.MethodPut, "/media?restype=container", nil, map[string]string{
		"Authorization": "Bearer " + expectedToken,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("authorized status=%d body=%s", rr.Code, body)
	}

	// Invalid names, methods and query components fail with Azure error codes.
	rr, body = blobRequest(t, handler, http.MethodPut, "/Bad_Name?restype=container", nil, map[string]string{"Authorization": "Bearer " + expectedToken})
	if rr.Code != http.StatusBadRequest || decodeBlobError(t, rr, body).Code != "InvalidResourceName" {
		t.Fatalf("invalid name status=%d body=%s", rr.Code, body)
	}
	rr, body = blobRequest(t, handler, http.MethodPost, "/media?restype=container", nil, map[string]string{"Authorization": "Bearer " + expectedToken})
	if rr.Code != http.StatusMethodNotAllowed || decodeBlobError(t, rr, body).Code != "UnsupportedHttpVerb" {
		t.Fatalf("unsupported verb status=%d body=%s", rr.Code, body)
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/?comp=bogus", nil, map[string]string{"Authorization": "Bearer " + expectedToken})
	if rr.Code != http.StatusBadRequest || decodeBlobError(t, rr, body).Code != "InvalidQueryParameterValue" {
		t.Fatalf("invalid query status=%d body=%s", rr.Code, body)
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/media/missing", nil, map[string]string{"Authorization": "Bearer " + expectedToken})
	if rr.Code != http.StatusNotFound || decodeBlobError(t, rr, body).Code != "BlobNotFound" {
		t.Fatalf("missing blob status=%d body=%s", rr.Code, body)
	}
	rr, body = blobRequest(t, handler, http.MethodGet, "/missing?restype=container", nil, map[string]string{"Authorization": "Bearer " + expectedToken})
	if rr.Code != http.StatusNotFound || decodeBlobError(t, rr, body).Code != "ContainerNotFound" {
		t.Fatalf("missing container status=%d body=%s", rr.Code, body)
	}

	if _, err := NewBlobHandler(BlobHandlerConfig{}); err == nil {
		t.Fatalf("handler without backend should fail")
	}
	if _, err := NewMinIOObjectBackend(nil); err == nil {
		t.Fatalf("minio backend without client should fail")
	}
}
