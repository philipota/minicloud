package providers

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/philipota/minicloud/internal/domain"
)

var bucketNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

type bucketDecl struct {
	Name       string          `json:"name"`
	Versioning json.RawMessage `json:"versioning,omitempty"`
}

type s3Spec struct {
	Buckets []bucketDecl `json:"buckets"`
	// CredentialMode is the optional credential policy. Only "static" (default)
	// is reconciled by this provider; "lease" maps to the S3/MSI token gateway
	// (short-lived) and is rejected here to avoid a long-lived app password.
	CredentialMode string `json:"credentialMode,omitempty"`
}

type bucketAdmin interface {
	EnsureBucket(ctx context.Context, name string, versioning bool) error
	DeleteBucket(ctx context.Context, name string) error
	ListBuckets(ctx context.Context) ([]string, error)
}

type bucketAdminFactory func(ctx context.Context, endpoint, accessKey, secretKey string) (bucketAdmin, error)

type s3Provider struct {
	*simpleProvider
	bucketFactory bucketAdminFactory
}

func validateBucketName(name string) error {
	if !bucketNameRE.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("nom de bucket S3 invalide: %q", name)
	}
	return nil
}

func parseBucketVersioning(raw json.RawMessage) (bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false, nil
	}
	var enabled bool
	if err := json.Unmarshal(trimmed, &enabled); err == nil {
		return enabled, nil
	}
	var status string
	if err := json.Unmarshal(trimmed, &status); err != nil {
		return false, errors.New("versioning bucket invalide")
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "disabled", "false", "off", "suspended":
		return false, nil
	case "enabled", "true", "on":
		return true, nil
	default:
		return false, fmt.Errorf("versioning bucket invalide: %q", status)
	}
}

func parseS3Spec(raw json.RawMessage) (s3Spec, error) {
	var spec s3Spec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec S3 invalide: %w", err)
		}
	}
	if err := validateStaticCredentialMode(spec.CredentialMode); err != nil {
		return spec, fmt.Errorf("spec S3: %w", err)
	}
	seen := map[string]bool{}
	for _, bucket := range spec.Buckets {
		if err := validateBucketName(bucket.Name); err != nil {
			return spec, err
		}
		if seen[bucket.Name] {
			return spec, fmt.Errorf("bucket S3 dupliqué: %q", bucket.Name)
		}
		seen[bucket.Name] = true
		if _, err := parseBucketVersioning(bucket.Versioning); err != nil {
			return spec, err
		}
	}
	return spec, nil
}

func preserveS3OutputMetadata(r domain.Resource, out map[string]any) map[string]any {
	merged := copyOutputs(out)
	for _, key := range []string{"s3ManagedBuckets", "s3VersionedBuckets"} {
		if _, ok := merged[key]; !ok {
			if v, ok := r.Outputs[key]; ok {
				merged[key] = v
			}
		}
	}
	return merged
}

func (p *s3Provider) openBucketAdmin(ctx context.Context, r domain.Resource, outputs map[string]any, refs map[string]string) (bucketAdmin, error) {
	adminRef := refs["password"]
	if adminRef == "" {
		adminRef = r.SecretRefs["password"]
	}
	if adminRef == "" {
		return nil, errors.New("mot de passe administrateur S3 introuvable dans les secretRefs")
	}
	secretPlain, err := p.sec.Reveal(ctx, r.TenantUID, adminRef)
	if err != nil {
		return nil, fmt.Errorf("mot de passe administrateur S3 introuvable: %w", err)
	}
	host, _ := outputs["host"].(string)
	if host == "" {
		host = "127.0.0.1"
	}
	port := sqlPort(outputs["port"])
	if port <= 0 {
		return nil, errors.New("port S3 introuvable dans les sorties")
	}
	accessKey, _ := outputs["accessKey"].(string)
	if accessKey == "" {
		accessKey = "app"
	}
	scheme := "http"
	if strings.TrimSpace(p.stateDir) != "" {
		scheme = "https"
	}
	endpoint := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
	factory := p.bucketFactory
	var admin bucketAdmin
	if err := retryTransient(ctx, func() error {
		var openErr error
		if factory != nil {
			admin, openErr = factory(ctx, endpoint, accessKey, string(secretPlain))
		} else {
			rootCert := filepath.Join(p.stateDir, "pki", "trust-bundle.pem")
			admin, openErr = openMinIOBucketAdminWithRoot(ctx, endpoint, accessKey, string(secretPlain), rootCert)
		}
		return openErr
	}); err != nil {
		return nil, err
	}
	return admin, nil
}

func (p *s3Provider) reconcileBuckets(ctx context.Context, r domain.Resource, out map[string]any, refs map[string]string) (map[string]any, map[string]string, error) {
	spec, err := parseS3Spec(r.Spec)
	if err != nil {
		return nil, nil, err
	}
	outputs := preserveS3OutputMetadata(r, out)
	prevNames := stringSliceFromAny(r.Outputs["s3ManagedBuckets"])
	prevVersioned := stringSet(stringSliceFromAny(r.Outputs["s3VersionedBuckets"]))
	prevManaged := stringSet(prevNames)
	if len(spec.Buckets) == 0 && len(prevNames) == 0 {
		return outputs, refs, nil
	}
	admin, err := p.openBucketAdmin(ctx, r, outputs, refs)
	if err != nil {
		return nil, nil, err
	}
	if closer, ok := admin.(io.Closer); ok {
		defer closer.Close()
	}
	var existingList []string
	if err := retryTransient(ctx, func() error {
		var listErr error
		existingList, listErr = admin.ListBuckets(ctx)
		return listErr
	}); err != nil {
		return nil, nil, err
	}
	existing := stringSet(existingList)
	desired := map[string]bool{}
	desiredNames := make([]string, 0, len(spec.Buckets))
	var versionedNames []string
	for _, bucket := range spec.Buckets {
		versioned, err := parseBucketVersioning(bucket.Versioning)
		if err != nil {
			return nil, nil, err
		}
		desired[bucket.Name] = versioned
		desiredNames = append(desiredNames, bucket.Name)
		if versioned {
			versionedNames = append(versionedNames, bucket.Name)
		}
		wasVersioned := prevVersioned[bucket.Name]
		if !existing[bucket.Name] || !prevManaged[bucket.Name] || wasVersioned != versioned {
			if err := retryTransient(ctx, func() error { return admin.EnsureBucket(ctx, bucket.Name, versioned) }); err != nil {
				return nil, nil, fmt.Errorf("bucket S3 %q: %w", bucket.Name, err)
			}
		}
	}
	for _, old := range prevNames {
		if _, keep := desired[old]; !keep {
			if err := retryTransient(ctx, func() error { return admin.DeleteBucket(ctx, old) }); err != nil {
				return nil, nil, fmt.Errorf("suppression bucket S3 %q: %w", old, err)
			}
		}
	}
	sort.Strings(versionedNames)
	outputs["s3ManagedBuckets"] = desiredNames
	outputs["s3VersionedBuckets"] = versionedNames
	return outputs, refs, nil
}

func (p *s3Provider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if _, err := parseS3Spec(r.Spec); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, r)
	if err != nil {
		return status, out, refs, err
	}
	outputs, mergedRefs, err := p.reconcileBuckets(ctx, r, out, refs)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	return status, outputs, mergedRefs, nil
}

func (p *s3Provider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	status, err := p.simpleProvider.Observe(ctx, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || status.Health != "Healthy" {
		return status, err
	}
	spec, err := parseS3Spec(r.Spec)
	if err != nil {
		return status, err
	}
	if len(spec.Buckets) == 0 {
		return status, nil
	}
	admin, err := p.openBucketAdmin(ctx, r, r.Outputs, r.SecretRefs)
	if err != nil {
		return status, err
	}
	if closer, ok := admin.(io.Closer); ok {
		defer closer.Close()
	}
	var list []string
	if err := retryTransient(ctx, func() error {
		var listErr error
		list, listErr = admin.ListBuckets(ctx)
		return listErr
	}); err != nil {
		return status, err
	}
	existing := stringSet(list)
	for _, bucket := range spec.Buckets {
		if !existing[bucket.Name] {
			status.Health = "Degraded"
		}
	}
	return status, nil
}

func (p *s3Provider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		status, out, refs, err := p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
		if err != nil {
			return status, out, refs, err
		}
		mergedExisting := mergeRefs(r.SecretRefs, refs)
		rCopy := r
		rCopy.Outputs = preserveS3OutputMetadata(r, out)
		rCopy.SecretRefs = mergedExisting
		outputs, mergedRefs, err := p.reconcileBuckets(ctx, rCopy, out, mergedExisting)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		return status, outputs, mergedRefs, nil
	}
	return p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
}

func openMinIOBucketAdmin(ctx context.Context, endpoint, accessKey, secretKey string) (bucketAdmin, error) {
	return openMinIOBucketAdminWithRoot(ctx, endpoint, accessKey, secretKey, "")
}

func openMinIOBucketAdminWithRoot(ctx context.Context, endpoint, accessKey, secretKey, rootCert string) (bucketAdmin, error) {
	secure := strings.HasPrefix(strings.ToLower(endpoint), "https://")
	opts := &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, ""), Secure: secure}
	if secure && strings.TrimSpace(rootCert) != "" {
		raw, err := os.ReadFile(rootCert)
		if err != nil {
			return nil, fmt.Errorf("CA interne S3: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(raw) {
			return nil, errors.New("bundle de confiance S3 invalide")
		}
		opts.Transport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}
	}
	client, err := minio.New(endpoint, opts)
	if err != nil {
		return nil, fmt.Errorf("client S3: %w", err)
	}
	return &minioBucketAdmin{client: client}, nil
}

type minioBucketAdmin struct {
	client *minio.Client
}

func (a *minioBucketAdmin) EnsureBucket(ctx context.Context, name string, versioning bool) error {
	if err := validateBucketName(name); err != nil {
		return err
	}
	exists, err := a.client.BucketExists(ctx, name)
	if err != nil {
		return err
	}
	if !exists {
		if err := a.client.MakeBucket(ctx, name, minio.MakeBucketOptions{}); err != nil {
			// A concurrent creator may have won the race.
			if resp := minio.ToErrorResponse(err); resp.Code != "BucketAlreadyOwnedByYou" && resp.Code != "BucketAlreadyExists" {
				return err
			}
		}
	}
	cfg, err := a.client.GetBucketVersioning(ctx, name)
	if err != nil {
		return err
	}
	if versioning {
		if cfg.Status == minio.Enabled {
			return nil
		}
		return a.client.SetBucketVersioning(ctx, name, minio.BucketVersioningConfiguration{Status: minio.Enabled})
	}
	if cfg.Status == "" || cfg.Status == minio.Suspended {
		return nil
	}
	return a.client.SetBucketVersioning(ctx, name, minio.BucketVersioningConfiguration{Status: minio.Suspended})
}

func (a *minioBucketAdmin) DeleteBucket(ctx context.Context, name string) error {
	if err := validateBucketName(name); err != nil {
		return err
	}
	// Removing a bucket declared in HCL also cleans the objects that belong to
	// that managed bucket; no unrelated bucket is touched.
	objects := a.client.ListObjects(ctx, name, minio.ListObjectsOptions{Recursive: true})
	for obj := range objects {
		if obj.Err != nil {
			if resp := minio.ToErrorResponse(obj.Err); resp.Code == "NoSuchBucket" {
				return nil
			}
			return obj.Err
		}
		if err := a.client.RemoveObject(ctx, name, obj.Key, minio.RemoveObjectOptions{}); err != nil {
			if resp := minio.ToErrorResponse(err); resp.Code == "NoSuchBucket" {
				return nil
			}
			return err
		}
	}
	err := a.client.RemoveBucket(ctx, name)
	if err == nil {
		return nil
	}
	if resp := minio.ToErrorResponse(err); resp.Code == "NoSuchBucket" {
		return nil
	}
	return err
}

func (a *minioBucketAdmin) ListBuckets(ctx context.Context) ([]string, error) {
	list, err := a.client.ListBuckets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, b := range list {
		out = append(out, b.Name)
	}
	return out, nil
}
