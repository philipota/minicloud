// Package secretsync implements the per-pod secret-projection sidecar: it pulls
// file-secret bindings from the KeyVault data plane with a scoped managed
// identity and writes them atomically into a shared read-only-mounted volume.
//
// The package never logs, returns or stores a secret value; it only ever emits
// references, resolved versions and a truncated digest prefix.
package secretsync

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// ReadyMarker is the file written into the projection root after a successful
// sync, signalling the runtime that the initial projection is complete.
const ReadyMarker = ".ready"

// Binding is a projected file-secret binding. Its JSON shape is shared with the
// runtime's SecretBinding contract (internal/runtime.SecretBinding).
type Binding struct {
	Name       string `json:"name"`
	Ref        string `json:"ref"`
	Version    string `json:"version,omitempty"`
	Mode       uint32 `json:"mode,omitempty"`
	Path       string `json:"path"`
	ReloadMode string `json:"reloadMode,omitempty"` // "file-reload" | "container-restart"
}

// Fetcher resolves a KeyVault reference to its raw secret value plus the
// resolved version and ETag. Implementations must never log the value.
type Fetcher interface {
	GetSecret(ctx context.Context, ref, version string) (value []byte, resolvedVersion, etag string, err error)
}

// Config configures the sync loop and the secret-sync sidecar command.
type Config struct {
	TokenURL      string    `json:"tokenUrl,omitempty"`
	TokenAudience string    `json:"tokenAudience,omitempty"`
	ClientID      string    `json:"clientId,omitempty"`
	Scope         string    `json:"scope,omitempty"`
	VaultURL      string    `json:"vaultUrl,omitempty"`
	CertFile      string    `json:"certFile,omitempty"`
	KeyFile       string    `json:"keyFile,omitempty"`
	FullChainFile string    `json:"fullChainFile,omitempty"`
	CAFile        string    `json:"caFile,omitempty"`
	Bindings      []Binding `json:"bindings"`
	// Logf receives structured progress lines that never include secret values.
	Logf func(format string, args ...any) `json:"-"`
}

// BindingResult reports the outcome for one binding, without its value.
type BindingResult struct {
	Name    string `json:"name"`
	Ref     string `json:"ref"`
	Version string `json:"version,omitempty"`
	Digest  string `json:"digest,omitempty"` // truncated sha256 hex prefix
	Changed bool   `json:"changed"`
}

// SyncReport summarizes a sync pass. It never contains secret values.
type SyncReport struct {
	Bindings  int             `json:"bindings"`
	Written   int             `json:"written"`
	Unchanged int             `json:"unchanged"`
	Results   []BindingResult `json:"results,omitempty"`
}

const (
	defaultSyncInterval = 30 * time.Second
	maxSyncBackoff      = 5 * time.Minute
)

// stagingHook, when set by tests, is invoked before each changed binding is
// staged. Returning an error simulates a write-preparation failure after the
// preceding bindings were already staged, so tests can assert the previous
// projection is left untouched. It is never set in production.
var stagingHook func(binding Binding) error

// SyncOnce fetches every binding and writes the changed ones atomically, then
// writes the .ready marker. It runs in two phases: fetch every value first,
// then stage every changed file as a temp file (chmod/chown/write/fsync/close)
// without touching any final path. Only once every changed file is staged are
// all temp files renamed into place. A fetch or preparation failure therefore
// leaves the previous projection untouched and returns an error, so startup
// fails on the first sync instead of exposing a mixed set.
func SyncOnce(ctx context.Context, root string, bindings []Binding, fetcher Fetcher) (SyncReport, error) {
	report := SyncReport{Bindings: len(bindings)}
	if fetcher == nil {
		return report, errors.New("fetcher de secrets requis")
	}
	// Validate every path before doing any I/O or network work.
	for _, b := range bindings {
		if _, err := cleanRelPath(b.Path); err != nil {
			return report, fmt.Errorf("binding %q: %w", b.Name, err)
		}
	}

	type fetched struct {
		binding Binding
		value   []byte
		version string
		digest  string
	}
	fetchedAll := make([]fetched, 0, len(bindings))
	for _, b := range bindings {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		value, resolvedVersion, _, err := fetcher.GetSecret(ctx, b.Ref, b.Version)
		if err != nil {
			return report, fmt.Errorf("échec de récupération du secret %q: %w", b.Ref, err)
		}
		fetchedAll = append(fetchedAll, fetched{
			binding: b,
			value:   value,
			version: resolvedVersion,
			digest:  digestPrefix(value),
		})
	}

	// Phase 2: determine changes and stage every changed file as a temp file
	// without touching any final path.
	type prepared struct {
		file    *stagedFile
		binding Binding
		version string
		digest  string
	}
	var staged []prepared
	cleanup := func() {
		for _, p := range staged {
			if p.file != nil && p.file.tmp != "" {
				_ = os.Remove(p.file.tmp)
			}
		}
	}
	for _, f := range fetchedAll {
		if err := ctx.Err(); err != nil {
			cleanup()
			return report, err
		}
		b := f.binding
		mode := bindingMode(b)
		target := filepath.Join(root, b.Path)
		if same, err := fileMatches(target, f.value, mode); err == nil && same {
			report.Unchanged++
			report.Results = append(report.Results, BindingResult{Name: b.Name, Ref: b.Ref, Version: f.version, Digest: f.digest, Changed: false})
			continue
		}
		if stagingHook != nil {
			if err := stagingHook(b); err != nil {
				cleanup()
				return report, fmt.Errorf("écriture du secret projeté %q: %w", b.Path, err)
			}
		}
		sf, err := prepareAtomic(root, b.Path, f.value, mode)
		if err != nil {
			cleanup()
			return report, fmt.Errorf("écriture du secret projeté %q: %w", b.Path, err)
		}
		staged = append(staged, prepared{file: sf, binding: b, version: f.version, digest: f.digest})
	}

	// Phase 3: rename every staged file into place.
	for _, p := range staged {
		if err := commitStaged(p.file); err != nil {
			cleanup()
			return report, fmt.Errorf("écriture du secret projeté %q: %w", p.binding.Path, err)
		}
		report.Written++
		report.Results = append(report.Results, BindingResult{Name: p.binding.Name, Ref: p.binding.Ref, Version: p.version, Digest: p.digest, Changed: true})
	}

	// The .ready marker is written only after every rename succeeded.
	if err := WriteAtomic(root, ReadyMarker, []byte("ready\n"), 0o644); err != nil {
		return report, fmt.Errorf("écriture du marqueur de disponibilité: %w", err)
	}
	return report, nil
}

// Run synchronizes continuously until ctx is cancelled, polling with jitter and
// backoff. A failed sync keeps the last good projection and is retried with
// exponential backoff; a successful sync resets the backoff.
func Run(ctx context.Context, root string, cfg Config, fetcher Fetcher, interval time.Duration) error {
	logf := cfg.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if interval <= 0 {
		interval = defaultSyncInterval
	}
	backoff := interval
	for {
		report, err := SyncOnce(ctx, root, cfg.Bindings, fetcher)
		if err != nil {
			logf("secret-sync: échec de synchronisation: %v", err)
		} else {
			for _, r := range report.Results {
				logf("secret-sync: ref=%s version=%s digest=sha256:%s changed=%t", r.Ref, r.Version, r.Digest, r.Changed)
			}
			logf("secret-sync: synchronisé bindings=%d écrits=%d inchangés=%d", report.Bindings, report.Written, report.Unchanged)
			backoff = interval
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(jittered(backoff)):
		}
		if err != nil {
			backoff *= 2
			if backoff > maxSyncBackoff {
				backoff = maxSyncBackoff
			}
		}
	}
}

func jittered(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(d)/4+1))
	if err != nil {
		return d
	}
	return d + time.Duration(n.Int64())
}

// digestPrefix returns a truncated sha256 hex prefix used only for logging.
func digestPrefix(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6])
}

// bindingMode returns the effective file mode for a binding, defaulting to 0600.
func bindingMode(b Binding) os.FileMode {
	mode := os.FileMode(b.Mode)
	if mode == 0 {
		mode = 0o600
	}
	return mode
}

// fileMatches reports whether path exists as a regular file (not a symlink or
// directory) whose bytes and permission bits equal value and mode. A symlink or
// mode mismatch is reported as "not matching" so the binding is rewritten and
// any symlink is validated/rejected by the writer.
func fileMatches(path string, value []byte, mode os.FileMode) (bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() {
		return false, nil
	}
	if fi.Mode().Perm() != mode.Perm() {
		return false, nil
	}
	existing, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	return bytes.Equal(existing, value), nil
}
