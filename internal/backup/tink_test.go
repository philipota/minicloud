package backup

import "testing"

func TestBackupObjectIDMatchesHistoricalHMACWire(t *testing.T) {
	var key [32]byte
	for i := range key {
		key[i] = byte(i + 1)
	}
	r := &repo{objectIDKey: key}
	got := r.objectID([]byte("orders-data-0123456789"))
	const want = "8d6679072bad084501fef4d76b7d3ee600bfd23118a4f76cff6e35a969ae1905"
	if got != want {
		t.Fatalf("objectID changed wire format: got %q want %q", got, want)
	}
}
