package secretsync

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeFetcher struct {
	mu       sync.Mutex
	values   map[string]string
	versions map[string]string
	err      error
	calls    int
}

func (f *fakeFetcher) GetSecret(_ context.Context, ref, version string) ([]byte, string, string, error) {
	f.mu.Lock()
	f.calls++
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return nil, "", "", err
	}
	v, ok := f.values[ref]
	if !ok {
		return nil, "", "", fmt.Errorf("secret inconnu: %s", ref)
	}
	resolved := f.versions[ref]
	if resolved == "" {
		resolved = "v1"
	}
	return []byte(v), resolved, resolved, nil
}

func TestSyncOnceWritesAllBindingsAndReady(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{
		values: map[string]string{
			"secret://v/token": "tok-value",
			"secret://v/dbpw":  "pw-value",
		},
	}
	bindings := []Binding{
		{Name: "token", Ref: "secret://v/token", Path: "token", Mode: 0o600},
		{Name: "dbpw", Ref: "secret://v/dbpw", Path: "db/dbpw", Mode: 0o640},
	}
	report, err := SyncOnce(context.Background(), root, bindings, f)
	if err != nil {
		t.Fatal(err)
	}
	if report.Bindings != 2 || report.Written != 2 || report.Unchanged != 0 {
		t.Fatalf("report=%+v", report)
	}
	assertFile(t, root, "token", "tok-value", 0o600)
	assertFile(t, root, "db/dbpw", "pw-value", 0o640)
	if _, err := os.Stat(filepath.Join(root, ReadyMarker)); err != nil {
		t.Fatalf(".ready marker missing: %v", err)
	}
}

func TestSyncOnceVersionChangeReplacesAtomically(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/token": "old-value"},
		versions: map[string]string{"secret://v/token": "v1"},
	}
	bindings := []Binding{{Name: "token", Ref: "secret://v/token", Path: "token", Mode: 0o600}}
	if _, err := SyncOnce(context.Background(), root, bindings, f); err != nil {
		t.Fatal(err)
	}
	f.values["secret://v/token"] = "new-value"
	f.versions["secret://v/token"] = "v2"
	if _, err := SyncOnce(context.Background(), root, bindings, f); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "token", "new-value", 0o600)
}

func TestSyncOnceDigestUnchangedSkipsRewrite(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/token": "same-value"},
		versions: map[string]string{"secret://v/token": "v1"},
	}
	bindings := []Binding{{Name: "token", Ref: "secret://v/token", Path: "token", Mode: 0o600}}
	report, err := SyncOnce(context.Background(), root, bindings, f)
	if err != nil {
		t.Fatal(err)
	}
	if report.Written != 1 {
		t.Fatalf("first sync report=%+v", report)
	}
	report, err = SyncOnce(context.Background(), root, bindings, f)
	if err != nil {
		t.Fatal(err)
	}
	if report.Written != 0 || report.Unchanged != 1 {
		t.Fatalf("second sync report=%+v want written=0 unchanged=1", report)
	}
}

func TestSyncOnceFetcherErrorKeepsPreviousAndReturnsError(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/token": "v1-value"},
		versions: map[string]string{"secret://v/token": "v1"},
	}
	bindings := []Binding{{Name: "token", Ref: "secret://v/token", Path: "token", Mode: 0o600}}
	if _, err := SyncOnce(context.Background(), root, bindings, f); err != nil {
		t.Fatal(err)
	}
	f.err = fmt.Errorf("keyvault indisponible")
	if _, err := SyncOnce(context.Background(), root, bindings, f); err == nil {
		t.Fatal("expected fetch error to propagate")
	}
	assertFile(t, root, "token", "v1-value", 0o600)
}

func TestSyncOnceFetcherErrorOnFreshStartupWritesNothing(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{err: fmt.Errorf("keyvault indisponible")}
	bindings := []Binding{{Name: "token", Ref: "secret://v/token", Path: "token", Mode: 0o600}}
	if _, err := SyncOnce(context.Background(), root, bindings, f); err == nil {
		t.Fatal("expected error on startup")
	}
	if _, err := os.Stat(filepath.Join(root, "token")); err == nil {
		t.Fatal("secret file written despite fetch failure")
	}
	if _, err := os.Stat(filepath.Join(root, ReadyMarker)); err == nil {
		t.Fatal(".ready marker written despite fetch failure")
	}
}

func TestRunLogsNoSecretSentinel(t *testing.T) {
	root := t.TempDir()
	const sentinel = "SENTINEL-SECRET-VALUE-42"
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/token": sentinel},
		versions: map[string]string{"secret://v/token": "v1"},
	}
	var buf bytes.Buffer
	var mu sync.Mutex
	done := make(chan struct{})
	var once sync.Once
	logf := func(format string, args ...any) {
		mu.Lock()
		fmt.Fprintf(&buf, format+"\n", args...)
		mu.Unlock()
		once.Do(func() { close(done) })
	}
	cfg := Config{
		Bindings: []Binding{{Name: "token", Ref: "secret://v/token", Path: "token", Mode: 0o600}},
		Logf:     logf,
	}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- Run(ctx, root, cfg, f, time.Hour) }()
	<-done
	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	mu.Lock()
	got := buf.String()
	mu.Unlock()
	if strings.Contains(got, sentinel) {
		t.Fatalf("log leaked secret value: %s", got)
	}
	if !strings.Contains(got, "secret://v/token") {
		t.Fatalf("log missing ref: %s", got)
	}
	if !strings.Contains(got, "digest=sha256:") {
		t.Fatalf("log missing digest prefix: %s", got)
	}
}

func assertFile(t *testing.T, root, rel, want string, mode os.FileMode) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s=%q want %q", rel, got, want)
	}
	fi, err := os.Stat(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != mode.Perm() {
		t.Fatalf("%s mode=%o want %o", rel, fi.Mode().Perm(), mode.Perm())
	}
}
