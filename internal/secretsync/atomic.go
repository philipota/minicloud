package secretsync

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// stagedFile is a temporary file fully written, chmod'd, fsync'd and closed,
// ready to be atomically renamed over its final path. Its tmp path lives in the
// same directory as target so the rename stays on one filesystem.
type stagedFile struct {
	tmp    string
	target string
	dir    string
}

// WriteAtomic writes value to root/relPath atomically: the content is first
// written to a temporary file created with O_EXCL in the same directory,
// chmod'd, fsync'd, then renamed over the final path and the directory is
// fsync'd. A reader therefore never observes a partially written file. It
// rejects absolute paths, path traversal, NUL bytes and any symlink in the
// target path or its parent components, so a projected file can never escape
// the projection root.
func WriteAtomic(root, relPath string, value []byte, mode os.FileMode) error {
	s, err := prepareAtomic(root, relPath, value, mode)
	if err != nil {
		return err
	}
	if err := commitStaged(s); err != nil {
		_ = os.Remove(s.tmp)
		return err
	}
	return nil
}

// prepareAtomic validates the target path and writes value to a temporary file
// in the target directory (chmod/chown/write/fsync/close) without touching the
// final path, so a set of files can be staged together before any becomes
// visible.
func prepareAtomic(root, relPath string, value []byte, mode os.FileMode) (*stagedFile, error) {
	rel, err := cleanRelPath(relPath)
	if err != nil {
		return nil, err
	}
	if mode == 0 {
		mode = 0o600
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(absRoot, rel)
	if !withinRoot(absRoot, target) {
		return nil, fmt.Errorf("chemin projeté hors racine: %q", relPath)
	}
	dir := filepath.Dir(target)
	if err := ensureDirNoSymlink(absRoot, dir); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(target); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("cible projetée est un lien symbolique: %q", relPath)
		}
		if fi.IsDir() {
			return nil, fmt.Errorf("cible projetée est un répertoire: %q", relPath)
		}
	}

	tmp, err := os.CreateTemp(dir, ".secret-sync-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	abort := func(err error) (*stagedFile, error) {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return nil, err
	}
	if err := tmp.Chmod(mode); err != nil {
		return abort(err)
	}
	// Keep ownership aligned with the sidecar account (no-op when already owned).
	_ = tmp.Chown(os.Geteuid(), os.Getegid())
	if _, err := tmp.Write(value); err != nil {
		return abort(err)
	}
	if err := tmp.Sync(); err != nil {
		return abort(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return nil, err
	}
	return &stagedFile{tmp: tmpName, target: target, dir: dir}, nil
}

// commitStaged renames a staged temporary file over its final path and fsyncs
// the containing directory. On success the staged tmp is marked consumed.
func commitStaged(s *stagedFile) error {
	if err := os.Rename(s.tmp, s.target); err != nil {
		return err
	}
	s.tmp = ""
	return syncDir(s.dir)
}

// BundleFile is one file inside a multi-file bundle.
type BundleFile struct {
	RelPath string
	Value   []byte
	Mode    os.FileMode
}

// WriteBundle writes a set of files as one consistent release under
// root/relDir/releases/<digest>/ and then atomically swaps the root/relDir/current
// symlink to point at it. The previous release is kept for rollback; older
// releases are pruned. Readers resolving through `current` always see a single
// consistent release, never a mix of two.
func WriteBundle(root, relDir string, files []BundleFile) error {
	rel, err := cleanRelPath(relDir)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("bundle de secrets vide")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	bundleDir := filepath.Join(absRoot, rel)
	if !withinRoot(absRoot, bundleDir) {
		return fmt.Errorf("répertoire de bundle hors racine: %q", relDir)
	}
	if err := ensureDirNoSymlink(absRoot, bundleDir); err != nil {
		return err
	}

	digest := bundleDigest(files)
	current := filepath.Join(bundleDir, "current")

	// Digest unchanged: the current symlink already points at this release.
	if fi, err := os.Lstat(current); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if target, rerr := os.Readlink(current); rerr == nil && target == filepath.Join("releases", digest) {
			return nil
		}
	}

	releaseRoot := filepath.Join(absRoot, rel, "releases", digest)
	if err := ensureDirNoSymlink(absRoot, releaseRoot); err != nil {
		return err
	}
	for _, f := range files {
		if _, err := cleanRelPath(f.RelPath); err != nil {
			return err
		}
		mode := f.Mode
		if mode == 0 {
			mode = 0o600
		}
		if err := WriteAtomic(releaseRoot, f.RelPath, f.Value, mode); err != nil {
			return err
		}
	}
	if err := syncDir(releaseRoot); err != nil {
		return err
	}

	// Atomically swap the `current` symlink via a temp symlink + rename.
	tmpLink := filepath.Join(bundleDir, ".current-"+digest+"-tmp")
	_ = os.Remove(tmpLink)
	if err := os.Symlink(filepath.Join("releases", digest), tmpLink); err != nil {
		return err
	}
	prev := ""
	if fi, err := os.Lstat(current); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if target, rerr := os.Readlink(current); rerr == nil {
			prev = target
		}
	}
	if err := os.Rename(tmpLink, current); err != nil {
		_ = os.Remove(tmpLink)
		return err
	}
	if err := syncDir(bundleDir); err != nil {
		return err
	}
	pruneReleases(bundleDir, digest, prev)
	return nil
}

// bundleDigest hashes the sorted file set (relative path, effective mode and
// content) so the release directory name is deterministic, content-addressed
// and changes when a file's mode changes.
func bundleDigest(files []BundleFile) string {
	h := sha256.New()
	sorted := append([]BundleFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].RelPath < sorted[j].RelPath })
	for _, f := range sorted {
		h.Write([]byte(f.RelPath))
		h.Write([]byte{0})
		mode := f.Mode
		if mode == 0 {
			mode = 0o600
		}
		h.Write([]byte{byte(mode), byte(mode >> 8), byte(mode >> 16), byte(mode >> 24)})
		h.Write([]byte{0})
		h.Write(f.Value)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// pruneReleases keeps the current and previous releases and removes the rest.
func pruneReleases(bundleDir, currentDigest, prevTarget string) {
	releasesDir := filepath.Join(bundleDir, "releases")
	entries, err := os.ReadDir(releasesDir)
	if err != nil {
		return
	}
	keep := map[string]bool{currentDigest: true}
	if strings.HasPrefix(prevTarget, "releases/") {
		keep[strings.TrimPrefix(prevTarget, "releases/")] = true
	}
	for _, e := range entries {
		if !e.IsDir() || keep[e.Name()] {
			continue
		}
		_ = os.RemoveAll(filepath.Join(releasesDir, e.Name()))
	}
}

// cleanRelPath validates a projected relative path and returns its cleaned form.
func cleanRelPath(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("chemin projeté vide")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("chemin projeté absolu interdit: %q", rel)
	}
	if strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf("chemin projeté contient un octet nul: %q", rel)
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("chemin projeté invalide: %q", rel)
	}
	return clean, nil
}

// withinRoot reports whether target is root or a descendant of root.
func withinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// ensureDirNoSymlink creates dir under root and refuses any symlinked component
// so the final rename can never resolve outside the projection root.
func ensureDirNoSymlink(root, dir string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	if fi, err := os.Lstat(root); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return errors.New("racine de projection invalide")
		}
	} else if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			if err := os.Mkdir(cur, 0o700); err != nil && !os.IsExist(err) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("composant de chemin projeté est un lien symbolique: %q", part)
		}
		if !fi.IsDir() {
			return fmt.Errorf("composant de chemin projeté n'est pas un répertoire: %q", part)
		}
	}
	return nil
}

// syncDir fsyncs a directory so the rename is durable. Filesystems that do not
// support directory fsync (for example overlayfs) are tolerated.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EBADF) {
			return nil
		}
		return err
	}
	return nil
}
