package providers

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
)

type fakeBucketAdmin struct {
	buckets     map[string]bool
	ensureCalls []string
	deleteCalls []string
	listCalls   int
}

func newFakeBucketAdmin() *fakeBucketAdmin {
	return &fakeBucketAdmin{buckets: map[string]bool{}}
}

func (f *fakeBucketAdmin) EnsureBucket(ctx context.Context, name string, versioning bool) error {
	f.ensureCalls = append(f.ensureCalls, name)
	f.buckets[name] = versioning
	return nil
}

func (f *fakeBucketAdmin) DeleteBucket(ctx context.Context, name string) error {
	f.deleteCalls = append(f.deleteCalls, name)
	delete(f.buckets, name)
	return nil
}

func (f *fakeBucketAdmin) ListBuckets(ctx context.Context) ([]string, error) {
	f.listCalls++
	names := make([]string, 0, len(f.buckets))
	for n := range f.buckets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

func TestS3ProviderBucketsReconcileAndRemoval(t *testing.T) {
	cat, rsvc, _, _, _ := setup(t)
	ctx := context.Background()
	provRaw, _ := rsvc.Provider("storage", "s3")
	s3Prov, ok := provRaw.(*s3Provider)
	if !ok {
		t.Fatalf("storage/s3 provider=%T, want *s3Provider", provRaw)
	}
	fake := newFakeBucketAdmin()
	fake.buckets["unrelated"] = true
	var conns []string
	s3Prov.bucketFactory = func(ctx context.Context, endpoint, accessKey, secretKey string) (bucketAdmin, error) {
		conns = append(conns, endpoint+"|"+accessKey+"|"+secretKey)
		return fake, nil
	}
	r := domain.Resource{
		UID: "uid-s3-1", Name: "objects", Provider: "storage", Type: "s3", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":50,"buckets":[{"name":"assets","versioning":true},{"name":"logs","versioning":false}]}`),
	}
	status, out, refs, err := s3Prov.Apply(ctx, domain.Operation{UID: "op-s3-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("s3 apply status=%+v err=%v", status, err)
	}
	if len(conns) != 1 || !strings.HasPrefix(conns[0], "http://") {
		t.Fatalf("admin conns=%v", conns)
	}
	if !fake.buckets["assets"] || fake.buckets["logs"] || !fake.buckets["unrelated"] {
		t.Fatalf("buckets=%v", fake.buckets)
	}
	if len(fake.ensureCalls) != 2 {
		t.Fatalf("ensure calls=%v", fake.ensureCalls)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), conns[0][strings.LastIndex(conns[0], "|")+1:]) {
		t.Fatalf("s3 admin secret leaked in outputs: %s", rawOut)
	}

	// Repeat is idempotent: no extra creates and no deletes.
	r.Outputs, r.SecretRefs = out, refs
	_, out2, refs2, err := s3Prov.Apply(ctx, domain.Operation{UID: "op-s3-2"}, r)
	if err != nil {
		t.Fatalf("repeat s3 apply: %v", err)
	}
	if len(fake.ensureCalls) != 2 || len(fake.deleteCalls) != 0 {
		t.Fatalf("repeat ensure=%v delete=%v", fake.ensureCalls, fake.deleteCalls)
	}

	// rotate-secret rotates the generated admin secret and preserves managed
	// bucket metadata for later removals.
	r.Outputs, r.SecretRefs = out2, refs2
	prevConn := conns[len(conns)-1]
	_, outRot, refsRot, err := s3Prov.ActionWithParams(ctx, domain.Operation{UID: "op-s3-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("s3 rotate-secret: %v", err)
	}
	if len(conns) <= 1 || conns[len(conns)-1] == prevConn {
		t.Fatalf("s3 rotate-secret did not rotate admin secret: conns=%v", conns)
	}
	if got := stringSliceFromAny(outRot["s3ManagedBuckets"]); len(got) != 2 {
		t.Fatalf("s3 rotate-secret lost managed bucket metadata: %v", outRot)
	}
	if len(fake.ensureCalls) != 2 {
		t.Fatalf("s3 rotate-secret unexpectedly recreated buckets: %v", fake.ensureCalls)
	}

	// Update assets versioning to false, remove logs; unrelated bucket stays.
	r.Outputs, r.SecretRefs = outRot, refsRot
	r.Spec = json.RawMessage(`{"storageGb":50,"buckets":[{"name":"assets","versioning":false}]}`)
	_, out3, refs3, err := s3Prov.Apply(ctx, domain.Operation{UID: "op-s3-3"}, r)
	if err != nil {
		t.Fatalf("update s3 apply: %v", err)
	}
	if fake.buckets["assets"] || !fake.buckets["unrelated"] {
		t.Fatalf("updated buckets=%v", fake.buckets)
	}
	if _, exists := fake.buckets["logs"]; exists {
		t.Fatalf("removed bucket still exists: %v", fake.buckets)
	}
	if len(fake.deleteCalls) != 1 || fake.deleteCalls[0] != "logs" {
		t.Fatalf("delete calls=%v", fake.deleteCalls)
	}
	if len(fake.ensureCalls) != 3 || fake.ensureCalls[2] != "assets" {
		t.Fatalf("versioning update ensure=%v", fake.ensureCalls)
	}

	// Observe checks declared buckets through ListBuckets.
	r.Outputs, r.SecretRefs = out3, refs3
	if status, err := s3Prov.Observe(ctx, r); err != nil || status.Health != "Healthy" {
		t.Fatalf("observe healthy status=%+v err=%v", status, err)
	}
	fake.buckets = map[string]bool{"unrelated": true}
	if status, err := s3Prov.Observe(ctx, r); err != nil || status.Health != "Degraded" {
		t.Fatalf("observe missing bucket status=%+v err=%v", status, err)
	}
	_ = cat
}

func TestS3ProviderInvalidBucketName(t *testing.T) {
	cat, rsvc, _, _, _ := setup(t)
	provRaw, _ := rsvc.Provider("storage", "s3")
	s3Prov := provRaw.(*s3Provider)
	called := false
	s3Prov.bucketFactory = func(ctx context.Context, endpoint, accessKey, secretKey string) (bucketAdmin, error) {
		called = true
		return newFakeBucketAdmin(), nil
	}
	r := domain.Resource{
		UID: "uid-s3-bad", Name: "objects", Provider: "storage", Type: "s3", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":50,"buckets":[{"name":"Bad_Name"}]}`),
	}
	if _, _, _, err := s3Prov.Apply(context.Background(), domain.Operation{UID: "op-bad"}, r); err == nil || called {
		t.Fatalf("invalid bucket name accepted or admin called: err=%v called=%v", err, called)
	}
	rt, err := cat.Get("storage", "s3")
	if err != nil {
		t.Fatal(err)
	}
	if err := resources.ValidateSpec(rt, json.RawMessage(`{"storageGb":50,"buckets":[{"name":"Bad_Name"}]}`)); err == nil {
		t.Fatal("schema accepted invalid bucket name")
	}
}
