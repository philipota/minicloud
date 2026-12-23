package certreload

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReloaderCallsHookOncePerCertificateChange(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	if err := os.WriteFile(cert, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := New()
	calls := 0
	reload := func(path string, changed bool) error {
		if changed {
			calls++
		}
		return nil
	}
	if changed, err := r.Poll(context.Background(), []string{cert}, reload); err != nil || len(changed) != 0 {
		t.Fatalf("baseline changed=%v err=%v", changed, err)
	}
	if err := os.WriteFile(cert, []byte("version-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if changed, err := r.Poll(context.Background(), []string{cert}, reload); err != nil || len(changed) != 1 || calls != 1 {
		t.Fatalf("rotation changed=%v calls=%d err=%v", changed, calls, err)
	}
	if changed, err := r.Poll(context.Background(), []string{cert}, reload); err != nil || len(changed) != 0 || calls != 1 {
		t.Fatalf("no-change changed=%v calls=%d err=%v", changed, calls, err)
	}
}
