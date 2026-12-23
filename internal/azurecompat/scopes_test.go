package azurecompat

import (
	"errors"
	"testing"

	"github.com/philipota/minicloud/internal/rbac"
)

func TestNormalizeScope(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://vault.azure.net/.default", "https://vault.azure.net/.default"},
		{"https://VAULT.AZURE.NET/.default", "https://vault.azure.net/.default"},
		{"https://vault.azure.net", "https://vault.azure.net/.default"},
		{"  https://storage.azure.com/  ", "https://storage.azure.com/.default"},
		{"https://ServiceBus.Azure.Net/.default", "https://servicebus.azure.net/.default"},
		{"https://ossrdbms-aad.database.windows.net/.default", "https://ossrdbms-aad.database.windows.net/.default"},
		{"https://management.azure.com/.default", "https://management.azure.com/.default"},
		{"https://vault.azure.net:443/.default", "https://vault.azure.net/.default"},
	}
	for _, tc := range cases {
		got, err := NormalizeScope(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("NormalizeScope(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}

	if _, err := NormalizeScope(""); !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("empty err = %v", err)
	}
	for _, bad := range []string{
		"https://",
		"http://vault.azure.net/.default",
		"https://vault.azure.net/.default/extra",
		"https://vault.azure.net/user_impersonation",
		"https://vault.azure.net/.default?x=1",
		"https://vault.azure.net/.default#frag",
		"https://user@vault.azure.net/.default",
		"https://vault.azure.net:8443/.default",
		"https://vault.azure.net/.default extra",
	} {
		if _, err := NormalizeScope(bad); !errors.Is(err, ErrInvalidScope) {
			t.Fatalf("NormalizeScope(%q) err = %v, want ErrInvalidScope", bad, err)
		}
	}
}

func TestNormalizeScopes(t *testing.T) {
	got, err := NormalizeScopes("https://VAULT.azure.net/.default https://storage.azure.com/ https://vault.azure.net")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://vault.azure.net/.default", "https://storage.azure.com/.default"}
	if len(got) != len(want) {
		t.Fatalf("NormalizeScopes = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("NormalizeScopes[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if _, err := NormalizeScopes("   "); !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("empty scopes err = %v", err)
	}
	// Syntactic normalization accepts unknown audiences; Resolve/Validate reject them.
	unknown, err := NormalizeScopes("https://example.test")
	if err != nil || len(unknown) != 1 || unknown[0] != "https://example.test/.default" {
		t.Fatalf("unknown syntactically valid scope = %v err=%v", unknown, err)
	}
}

func TestResolveScopeMappings(t *testing.T) {
	cases := []struct {
		raw        string
		audience   string
		service    string
		permission string
	}{
		{AudienceVault + "/.default", AudienceVault, ServiceVault, string(rbac.ActionVaultRead)},
		{AudienceStorage + "/.default", AudienceStorage, ServiceStorage, string(rbac.ActionResourcesWrite)},
		{AudienceSQL + "/.default", AudienceSQL, ServiceSQL, string(rbac.ActionResourcesAction)},
		{AudienceServiceBus + "/.default", AudienceServiceBus, ServiceServiceBus, string(rbac.ActionResourcesRead)},
		{AudienceManagement + "/.default", AudienceManagement, ServiceManagement, string(rbac.ActionResourcesWrite)},
	}
	for _, tc := range cases {
		m, err := ResolveScope(tc.raw)
		if err != nil {
			t.Fatalf("ResolveScope(%q): %v", tc.raw, err)
		}
		if m.Scope != tc.audience+"/.default" || m.Audience != tc.audience || m.Service != tc.service {
			t.Fatalf("mapping(%q) = %+v", tc.raw, m)
		}
		if !m.AllowsService(tc.service) || m.AllowsService("other") {
			t.Fatalf("AllowsService mismatch for %+v", m)
		}
		if !m.AllowsPermission(tc.permission) {
			t.Fatalf("mapping %s missing permission %s: %v", tc.service, tc.permission, m.Permissions)
		}
		if m.AllowsPermission("") || m.AllowsPermission("not/a/permission") {
			t.Fatalf("unexpected permission match for %s", tc.service)
		}
	}

	if _, err := ResolveScope("https://example.test/.default"); !errors.Is(err, ErrUnsupportedScope) {
		t.Fatalf("unsupported err = %v", err)
	}
	if _, err := ResolveScope("http://vault.azure.net/.default"); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("invalid err = %v", err)
	}
}

func TestResolveScopeReturnsCopy(t *testing.T) {
	m, err := ResolveScope(AudienceVault + "/.default")
	if err != nil {
		t.Fatal(err)
	}
	m.Permissions[0] = "mutated/write"
	again, err := ResolveScope(AudienceVault + "/.default")
	if err != nil {
		t.Fatal(err)
	}
	if again.Permissions[0] == "mutated/write" {
		t.Fatal("mapping permissions were mutated through returned slice")
	}
}

func TestResolveScopesValidateAndAudience(t *testing.T) {
	raw := "https://vault.azure.net/.default https://STORAGE.azure.com/.default https://vault.azure.net"
	mappings, err := ResolveScopes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(mappings) != 2 || mappings[0].Service != ServiceVault || mappings[1].Service != ServiceStorage {
		t.Fatalf("ResolveScopes = %+v", mappings)
	}
	if _, err := ResolveScopes(""); !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("empty err = %v", err)
	}
	if _, err := ResolveScopes(AudienceVault + "/.default https://example.test"); !errors.Is(err, ErrUnsupportedScope) {
		t.Fatalf("mixed unknown err = %v", err)
	}

	if err := ValidateScope(AudienceSQL + "/.default"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateScopes(AudienceVault + " " + AudienceManagement); err != nil {
		t.Fatal(err)
	}
	if err := ValidateScopes(AudienceVault + " https://example.test"); !errors.Is(err, ErrUnsupportedScope) {
		t.Fatalf("ValidateScopes unknown err = %v", err)
	}
	if !IsSupportedScope(AudienceServiceBus) || IsSupportedScope("https://example.test") {
		t.Fatal("IsSupportedScope mismatch")
	}
	aud, err := AzureAudience("HTTPS://VAULT.AZURE.NET/.default")
	if err != nil || aud != AudienceVault {
		t.Fatalf("AzureAudience = %q err=%v", aud, err)
	}
}

func TestMappingsAndMappingForService(t *testing.T) {
	all := Mappings()
	if len(all) != 5 {
		t.Fatalf("len(Mappings) = %d, want 5", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].Scope > all[i].Scope {
			t.Fatalf("Mappings not sorted: %+v", all)
		}
	}
	for _, tc := range []struct {
		service string
		scope   string
	}{
		{ServiceVault, AudienceVault + "/.default"},
		{ServiceStorage, AudienceStorage + "/.default"},
		{ServiceSQL, AudienceSQL + "/.default"},
		{ServiceServiceBus, AudienceServiceBus + "/.default"},
		{ServiceManagement, AudienceManagement + "/.default"},
	} {
		m, ok := MappingForService(tc.service)
		if !ok || m.Scope != tc.scope {
			t.Fatalf("MappingForService(%q) = %+v, %v", tc.service, m, ok)
		}
	}
	if _, ok := MappingForService("unknown"); ok {
		t.Fatal("unknown service should not map")
	}
}

func TestAuthorizeScope(t *testing.T) {
	m, err := AuthorizeScope("https://vault.azure.net/.default https://storage.azure.com/.default", ServiceStorage, string(rbac.ActionResourcesRead))
	if err != nil {
		t.Fatal(err)
	}
	if m.Service != ServiceStorage {
		t.Fatalf("selected mapping = %+v", m)
	}
	if _, err := AuthorizeScope(AudienceVault+"/.default", ServiceStorage, string(rbac.ActionResourcesRead)); !errors.Is(err, ErrScopeNotAllowed) {
		t.Fatalf("wrong service err = %v", err)
	}
	if _, err := AuthorizeScope(AudienceVault+"/.default", ServiceVault, string(rbac.ActionResourcesRead)); !errors.Is(err, ErrScopeNotAllowed) {
		t.Fatalf("wrong permission err = %v", err)
	}
	if _, err := AuthorizeScope(AudienceVault+"/.default", ServiceVault, ""); err != nil {
		t.Fatalf("wildcard permission rejected: %v", err)
	}
	if _, err := AuthorizeScope(AudienceVault+"/.default", "", string(rbac.ActionVaultRead)); err != nil {
		t.Fatalf("wildcard service rejected: %v", err)
	}
	if _, err := AuthorizeScope("", ServiceVault, ""); !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("empty scope err = %v", err)
	}
}
