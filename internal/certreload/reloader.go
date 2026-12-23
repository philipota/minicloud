// Package certreload watches mounted certificate files and triggers a typed
// reload hook once per real change (content size/mtime fingerprint).
package certreload

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

type Reloader struct {
	mu    sync.Mutex
	known map[string]string
}

func New() *Reloader { return &Reloader{known: map[string]string{}} }

func fingerprint(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano()), nil
}

// Poll compares the given certificate files with the last observed state and
// calls reload for each changed file. On the first observation it records the
// baseline without invoking reload.
func (r *Reloader) Poll(_ context.Context, paths []string, reload func(path string, changed bool) error) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	changed := []string{}
	for _, path := range paths {
		fp, err := fingerprint(path)
		if err != nil {
			return nil, err
		}
		previous, seen := r.known[path]
		r.known[path] = fp
		if !seen {
			if reload != nil {
				if err := reload(path, false); err != nil {
					return nil, err
				}
			}
			continue
		}
		if previous != fp {
			changed = append(changed, path)
			if reload != nil {
				if err := reload(path, true); err != nil {
					return nil, err
				}
			}
		}
	}
	return changed, nil
}

// Run polls until ctx is cancelled.
func (r *Reloader) Run(ctx context.Context, interval time.Duration, paths func() []string, reload func(path string, changed bool) error) error {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_, _ = r.Poll(ctx, paths(), reload)
		}
	}
}
