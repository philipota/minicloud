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

func TestSyncOnceMidWriteFailureLeavesPreviousProjectionIntact(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/a": "a1", "secret://v/b": "b1"},
		versions: map[string]string{"secret://v/a": "v1", "secret://v/b": "v1"},
	}
	bindings := []Binding{
		{Name: "a", Ref: "secret://v/a", Path: "a", Mode: 0o600},
		{Name: "b", Ref: "secret://v/b", Path: "b", Mode: 0o600},
	}
	if _, err := SyncOnce(context.Background(), root, bindings, f); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "a", "a1", 0o600)
	assertFile(t, root, "b", "b1", 0o600)

	f.values["secret://v/a"] = "a2"
	f.values["secret://v/b"] = "b2"
	stagingHook = func(b Binding) error {
		if b.Name == "b" {
			return fmt.Errorf("injected write failure")
		}
		return nil
	}
	t.Cleanup(func() { stagingHook = nil })

	if _, err := SyncOnce(context.Background(), root, bindings, f); err == nil {
		t.Fatal("expected injected write failure")
	}
	// No final file changed: a was staged but must have been rolled back.
	assertFile(t, root, "a", "a1", 0o600)
	assertFile(t, root, "b", "b1", 0o600)

	// No stray temp files left in the projection root.
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".secret-sync-") {
			t.Fatalf("stray temp file %q left behind", e.Name())
		}
	}
}

func TestSyncOnceWriteFailureOnFreshStartupWritesNothing(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/a": "a", "secret://v/b": "b"},
		versions: map[string]string{"secret://v/a": "v1", "secret://v/b": "v1"},
	}
	bindings := []Binding{
		{Name: "a", Ref: "secret://v/a", Path: "a", Mode: 0o600},
		{Name: "b", Ref: "secret://v/b", Path: "b", Mode: 0o600},
	}
	stagingHook = func(b Binding) error {
		if b.Name == "b" {
			return fmt.Errorf("injected write failure")
		}
		return nil
	}
	t.Cleanup(func() { stagingHook = nil })

	if _, err := SyncOnce(context.Background(), root, bindings, f); err == nil {
		t.Fatal("expected write failure")
	}
	for _, p := range []string{"a", "b", ReadyMarker} {
		if _, err := os.Lstat(filepath.Join(root, p)); err == nil {
			t.Fatalf("%q exists despite write failure", p)
		}
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".secret-sync-") {
			t.Fatalf("stray temp file %q left behind", e.Name())
		}
	}
}

func TestSyncOnceModeOnlyChangeRewritesFile(t *testing.T) {
	root := t.TempDir()
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/token": "same-value"},
		versions: map[string]string{"secret://v/token": "v1"},
	}
	bindings := []Binding{{Name: "token", Ref: "secret://v/token", Path: "token", Mode: 0o600}}
	if _, err := SyncOnce(context.Background(), root, bindings, f); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "token", "same-value", 0o600)

	bindings[0].Mode = 0o640
	report, err := SyncOnce(context.Background(), root, bindings, f)
	if err != nil {
		t.Fatal(err)
	}
	if report.Written != 1 || report.Unchanged != 0 {
		t.Fatalf("mode-only change should rewrite, report=%+v", report)
	}
	assertFile(t, root, "token", "same-value", 0o640)
}

func TestSyncOnceMultiBindingNoPartialVisibility(t *testing.T) {
	root := t.TempDir()
	a1, a2 := strings.Repeat("A", 2048), strings.Repeat("X", 2048)
	b1, b2 := strings.Repeat("B", 2048), strings.Repeat("Y", 2048)
	f := &fakeFetcher{
		values:   map[string]string{"secret://v/a": a1, "secret://v/b": b1},
		versions: map[string]string{"secret://v/a": "v1", "secret://v/b": "v1"},
	}
	bindings := []Binding{
		{Name: "a", Ref: "secret://v/a", Path: "a", Mode: 0o600},
		{Name: "b", Ref: "secret://v/b", Path: "b", Mode: 0o600},
	}
	if _, err := SyncOnce(context.Background(), root, bindings, f); err != nil {
		t.Fatal(err)
	}
	f.values["secret://v/a"] = a2
	f.values["secret://v/b"] = b2

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			ra, errA := os.ReadFile(filepath.Join(root, "a"))
			rb, errB := os.ReadFile(filepath.Join(root, "b"))
			if errA != nil || errB != nil {
				continue
			}
			if sa := string(ra); sa != a1 && sa != a2 {
				t.Errorf("a observed partial content (%d bytes)", len(ra))
				return
			}
			if sb := string(rb); sb != b1 && sb != b2 {
				t.Errorf("b observed partial content (%d bytes)", len(rb))
				return
			}
		}
	}()
	if _, err := SyncOnce(context.Background(), root, bindings, f); err != nil {
		t.Fatal(err)
	}
	close(stop)
	wg.Wait()
	assertFile(t, root, "a", a2, 0o600)
	assertFile(t, root, "b", b2, 0o600)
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
