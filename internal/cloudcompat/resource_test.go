package cloudcompat

import (
	"errors"
	"testing"
)

func TestBuildAndParseResourceID(t *testing.T) {
	path, err := BuildResourceID("sub-1", "rg-1", "Microsoft.KeyVault", "vaults", "kv-1")
	if err != nil {
		t.Fatal(err)
	}
	want := "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.KeyVault/vaults/kv-1"
	if path != want {
		t.Fatalf("BuildResourceID = %q, want %q", path, want)
	}

	id, err := ParseResourceID(want)
	if err != nil {
		t.Fatal(err)
	}
	if id.SubscriptionID != "sub-1" || id.ResourceGroup != "rg-1" || id.ProviderNamespace != "Microsoft.KeyVault" {
		t.Fatalf("parsed ID = %+v", id)
	}
	if id.Type() != "Microsoft.KeyVault/vaults" || id.RelativeType() != "vaults" || id.LeafType() != "vaults" {
		t.Fatalf("types = %q / %q / %q", id.Type(), id.RelativeType(), id.LeafType())
	}
	if id.Name() != "kv-1" || id.NamePath() != "kv-1" || id.IsChild() {
		t.Fatalf("name = %q path=%q child=%v", id.Name(), id.NamePath(), id.IsChild())
	}
	if len(id.Types()) != 1 || len(id.Names()) != 1 || id.Types()[0] != "vaults" || id.Names()[0] != "kv-1" {
		t.Fatalf("segments = %+v", id.Segments)
	}
	if id.String() != want {
		t.Fatalf("String = %q", id.String())
	}
	if got := id.ScopePath(); got != "/subscriptions/sub-1/resourceGroups/rg-1" {
		t.Fatalf("ScopePath = %q", got)
	}
	if got := id.CollectionPath(); got != "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.KeyVault/vaults" {
		t.Fatalf("CollectionPath = %q", got)
	}
	if got := id.ListPath(); got != id.CollectionPath() {
		t.Fatalf("ListPath = %q", got)
	}
	if _, ok := id.Parent(); ok {
		t.Fatal("top-level resource should not have a resource parent")
	}
}

func TestResourceIDChildAndParent(t *testing.T) {
	parent := MustParseResourceID("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.KeyVault/vaults/kv-1")
	child, err := parent.Child("secrets", "s1")
	if err != nil {
		t.Fatal(err)
	}
	want := "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.KeyVault/vaults/kv-1/secrets/s1"
	if child.String() != want {
		t.Fatalf("child = %q", child.String())
	}
	if !child.IsChild() || child.Name() != "s1" || child.NamePath() != "kv-1/s1" ||
		child.Type() != "Microsoft.KeyVault/vaults/secrets" || child.RelativeType() != "vaults/secrets" ||
		child.LeafType() != "secrets" {
		t.Fatalf("child fields = %+v", child)
	}
	if got := child.CollectionPath(); got != "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.KeyVault/vaults/kv-1/secrets" {
		t.Fatalf("child CollectionPath = %q", got)
	}

	gotParent, ok := child.Parent()
	if !ok || gotParent.String() != parent.String() {
		t.Fatalf("Parent = %+v, %v", gotParent, ok)
	}

	viaCtor, err := NewChildResourceID(parent, "secrets", "s1")
	if err != nil || viaCtor.String() != want {
		t.Fatalf("NewChildResourceID = %+v err=%v", viaCtor, err)
	}
	again, err := ParseResourceID(want)
	if err != nil || again.String() != want || len(again.Segments) != 2 {
		t.Fatalf("ParseResourceID(child) = %+v err=%v", again, err)
	}
}

func TestNewResourceIDMultiSegmentAndValidation(t *testing.T) {
	id, err := NewResourceID("sub-1", "rg-1", "Microsoft.KeyVault", "vaults/secrets", "kv-1/s1")
	if err != nil {
		t.Fatal(err)
	}
	want := "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.KeyVault/vaults/kv-1/secrets/s1"
	if id.String() != want {
		t.Fatalf("multi segment ID = %q", id.String())
	}

	invalidCalls := []struct {
		sub, rg, ns, typ, name string
	}{
		{"", "rg", "Microsoft.Foo", "bars", "b"},
		{"sub", "", "Microsoft.Foo", "bars", "b"},
		{"sub", "rg", "", "bars", "b"},
		{"sub", "rg", "Microsoft.Foo", "", "b"},
		{"sub", "rg", "Microsoft.Foo", "bars", ""},
		{"sub", "rg", "Microsoft.Foo", "bars", "b/c"},
		{"sub", "rg", "Microsoft.Foo", "bars/qux", "b"},
		{"sub", "rg", "Microsoft/Foo", "bars", "b"},
		{"sub", "rg", "Microsoft.Foo", "ba rs", "b"},
		{"sub", "rg", "Microsoft.Foo", "..", "b"},
	}
	for _, tc := range invalidCalls {
		if _, err := NewResourceID(tc.sub, tc.rg, tc.ns, tc.typ, tc.name); !errors.Is(err, ErrInvalidResourceID) {
			t.Fatalf("NewResourceID(%+v) err = %v, want ErrInvalidResourceID", tc, err)
		}
	}
	base := MustParseResourceID("/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/b")
	if _, err := base.Child("", "x"); !errors.Is(err, ErrInvalidResourceID) {
		t.Fatalf("empty child type err = %v", err)
	}
	if _, err := base.Child("children/x", "x"); !errors.Is(err, ErrInvalidResourceID) {
		t.Fatalf("slash child type err = %v", err)
	}
	if _, err := NewChildResourceID(ResourceID{SubscriptionID: "s", ResourceGroup: "r"}, "bars", "b"); !errors.Is(err, ErrInvalidResourceID) {
		t.Fatalf("child of namespace-less parent err = %v", err)
	}
}

func TestParseResourceIDScopesAndTenantLevel(t *testing.T) {
	cases := []string{
		"/providers/Microsoft.Management/managementGroups/mg-1",
		"/subscriptions/sub-1/providers/Microsoft.Foo/bars/b-1",
		"/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Foo/bars/b-1/children/c-1",
	}
	for _, raw := range cases {
		id, err := ParseResourceID(raw)
		if err != nil {
			t.Fatalf("ParseResourceID(%q): %v", raw, err)
		}
		if id.String() != raw {
			t.Fatalf("roundtrip %q -> %q", raw, id.String())
		}
	}
	tenant := MustParseResourceID(cases[0])
	if tenant.SubscriptionID != "" || tenant.ResourceGroup != "" || tenant.ScopePath() != "/" {
		t.Fatalf("tenant ID = %+v scope=%q", tenant, tenant.ScopePath())
	}
	subOnly := MustParseResourceID("/subscriptions/sub-1")
	if subOnly.ScopePath() != "/subscriptions/sub-1" || subOnly.String() != "/subscriptions/sub-1" {
		t.Fatalf("subscription scope = %+v path=%q", subOnly, subOnly.ScopePath())
	}
	rgOnly := MustParseResourceID("/subscriptions/sub-1/resourceGroups/rg-1")
	if rgOnly.ScopePath() != "/subscriptions/sub-1/resourceGroups/rg-1" || rgOnly.String() != rgOnly.ScopePath() {
		t.Fatalf("resource group scope = %+v path=%q", rgOnly, rgOnly.ScopePath())
	}

	// Structural keywords are case-insensitive and canonicalized.
	mixed := MustParseResourceID("/Subscriptions/sub-1/ResourceGroups/rg-1/Providers/Microsoft.KeyVault/vaults/kv-1")
	want := "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.KeyVault/vaults/kv-1"
	if mixed.String() != want {
		t.Fatalf("case normalization = %q", mixed.String())
	}
}

func TestParseCollectionPath(t *testing.T) {
	top, err := ParseCollectionPath("/subscriptions/s/resourceGroups/r/providers/Microsoft.KeyVault/vaults")
	if err != nil {
		t.Fatal(err)
	}
	if top.ResourceType != "vaults" || len(top.ParentSegments) != 0 || top.String() != "/subscriptions/s/resourceGroups/r/providers/Microsoft.KeyVault/vaults" {
		t.Fatalf("top collection = %+v", top)
	}
	if _, ok := top.ParentResourceID(); ok {
		t.Fatal("top-level collection should have no parent resource")
	}

	child, err := ParseCollectionPath("/subscriptions/s/resourceGroups/r/providers/Microsoft.KeyVault/vaults/kv/secrets")
	if err != nil {
		t.Fatal(err)
	}
	if child.ResourceType != "secrets" || len(child.ParentSegments) != 1 || child.String() != "/subscriptions/s/resourceGroups/r/providers/Microsoft.KeyVault/vaults/kv/secrets" {
		t.Fatalf("child collection = %+v", child)
	}
	parent, ok := child.ParentResourceID()
	if !ok || parent.String() != "/subscriptions/s/resourceGroups/r/providers/Microsoft.KeyVault/vaults/kv" {
		t.Fatalf("parent resource = %+v ok=%v", parent, ok)
	}

	tenantColl, err := ParseCollectionPath("/providers/Microsoft.Foo/bars")
	if err != nil || tenantColl.String() != "/providers/Microsoft.Foo/bars" {
		t.Fatalf("tenant collection = %+v err=%v", tenantColl, err)
	}
}

func TestParseResourceIDErrors(t *testing.T) {
	bad := []string{
		"",
		"/",
		"subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/b",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo",
		"/subscriptions/s/resourceGroups/r/providers",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/b/children",
		"/subscriptions/s/resourceGroups/r/foo/Microsoft.Foo/bars/b",
		"/subscriptions//resourceGroups/r/providers/Microsoft.Foo/bars/b",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/b?api-version=1",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/b#frag",
		"/subscriptions/s/resourceGroups/../providers/Microsoft.Foo/bars/b",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/a%2Fb",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/b/",
		"/resourceGroups/r/providers/Microsoft.Foo/bars/b",
		"/subscriptions/s/resourceGroups",
	}
	for _, raw := range bad {
		if _, err := ParseResourceID(raw); !errors.Is(err, ErrInvalidResourceID) {
			t.Fatalf("ParseResourceID(%q) err = %v, want ErrInvalidResourceID", raw, err)
		}
	}
	for _, raw := range []string{
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo",
		"/subscriptions/s/resourceGroups/r/providers/Microsoft.Foo/bars/b",
		"/subscriptions/s",
		"/providers/Microsoft.Foo/bars/b",
	} {
		if _, err := ParseCollectionPath(raw); !errors.Is(err, ErrInvalidResourceID) {
			t.Fatalf("ParseCollectionPath(%q) err = %v, want ErrInvalidResourceID", raw, err)
		}
	}

	id := ResourceID{SubscriptionID: "s", ResourceGroup: "r"}
	if err := id.Validate(); err != nil {
		t.Fatalf("scope-only ID should validate: %v", err)
	}
	if err := (ResourceID{ResourceGroup: "r"}).Validate(); !errors.Is(err, ErrInvalidResourceID) {
		t.Fatalf("rg without subscription err = %v", err)
	}
	if err := (ResourceID{ProviderNamespace: "Microsoft.Foo"}).Validate(); !errors.Is(err, ErrInvalidResourceID) {
		t.Fatalf("provider without segments err = %v", err)
	}
	if err := (ResourceID{Segments: []ResourceSegment{{Type: "bars", Name: "b"}}}).Validate(); !errors.Is(err, ErrInvalidResourceID) {
		t.Fatalf("segments without namespace err = %v", err)
	}
	var zero ResourceID
	if zero.String() != "/" {
		t.Fatalf("zero ResourceID String = %q", zero.String())
	}
}

func TestMustParseResourceIDPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for invalid resource ID")
		}
	}()
	MustParseResourceID("not-a-resource")
}
