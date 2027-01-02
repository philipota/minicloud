package pipelines

import "testing"

func TestMatchProtectionPattern(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		name    string
		want    bool
	}{
		{"v*", "v1.2.3", true},
		{"v*", "main", false},
		{"release/*", "release/1.0", true},
		{"^v[0-9]+\\.[0-9]+$", "v12.3", true},
		{"^v[0-9]+$", "v12.x", false},
		{"", "main", false},
	} {
		if got := matchProtectionPattern(tc.pattern, tc.name); got != tc.want {
			t.Fatalf("pattern %q ref %q = %v want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
}
