package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"filippo.io/age"
	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/runtime/backends"
	"github.com/philipota/minicloud/internal/store"
)

type Manifest struct {
	Version int               `json:"version"`
	Files   map[string]string `json:"files"`
}

func initStateDB(ctx context.Context, stateDir string) error {
	st, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	return st.Migrate(ctx)
}

func readPassphrase(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(string(raw))
	if len(p) < 8 {
		return "", errors.New("passphrase de sauvegarde trop courte (min 8 caractères)")
	}
	return p, nil
}

func isBackedUpFile(rel string) bool {
	base := filepath.Base(rel)
	if strings.HasSuffix(base, ".tmp") || strings.HasSuffix(base, "-wal") || strings.HasSuffix(base, "-shm") || strings.HasSuffix(base, ".lock") {
		return false
	}
	if rel == "state.db" {
		return false
	} // snapshot handled separately
	return true
}

type stateSource struct {
	rel string
	src string
}

func isProtectedTargetConfig(rel string) bool {
	switch rel {
	case "bootstrap.json", "database.dsn", "database.json", "database.credentials.json":
		return true
	default:
		return false
	}
}

func ensureRestoredDatabaseReady(ctx context.Context, stateDir string) error {
	parsed, _, err := database.StateConfig(stateDir)
	if err != nil {
		return err
	}
	if parsed.Info.Managed && parsed.Info.Driver != "sqlite" {
		ownerUser, ownerGroup := database.StateAppOwner(stateDir)
		rt, err := backends.Open(backends.Options{
			StateDir: stateDir, AppUser: ownerUser, AppGroup: ownerGroup,
			SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR"),
		})
		if err != nil {
			return err
		}
		if _, err := database.EnsureManaged(ctx, database.RuntimeOptions{StateDir: stateDir, Runtime: rt}, parsed.Requested); err != nil {
			return err
		}
	}
	return nil
}

func collectStateSources(ctx context.Context, stateDir string) ([]stateSource, func(), error) {
	parsed, _, parseErr := database.StateConfig(stateDir)
	if parseErr != nil {
		return nil, nil, parseErr
	}
	tmpDir, err := os.MkdirTemp("", "minicloud-backup-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	sources := []stateSource{}
	if parsed.Info.Driver == "sqlite" {
		if _, err := os.Stat(filepath.Join(stateDir, "state.db")); err != nil {
			cleanup()
			return nil, nil, fmt.Errorf("state.db introuvable: %w", err)
		}
		snapshot := filepath.Join(tmpDir, "state.db")
		st, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		if err := st.SnapshotTo(ctx, snapshot); err != nil {
			_ = st.Close()
			cleanup()
			return nil, nil, err
		}
		_ = st.Close()
		sources = append(sources, stateSource{rel: "state.db", src: snapshot})
	} else {
		st, _, err := database.OpenStateStore(ctx, stateDir)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		logical := filepath.Join(tmpDir, "state.logical.json")
		exportErr := st.ExportLogicalFile(ctx, logical)
		_ = st.Close()
		if exportErr != nil {
			cleanup()
			return nil, nil, exportErr
		}
		sources = append(sources, stateSource{rel: "state.logical.json", src: logical})
	}
	err = filepath.Walk(stateDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == stateDir {
			return nil
		}
		rel, err := filepath.Rel(stateDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			if strings.HasPrefix(rel, "backups") || strings.HasPrefix(rel, "resources/control-plane-db-") {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() || !isBackedUpFile(rel) {
			return nil
		}
		sources = append(sources, stateSource{rel: rel, src: path})
		return nil
	})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return sources, cleanup, nil
}

func Create(ctx context.Context, stateDir, archivePath, passphraseFile string) error {
	pass, err := readPassphrase(passphraseFile)
	if err != nil {
		return err
	}
	recipient, err := age.NewScryptRecipient(pass)
	if err != nil {
		return err
	}
	sources, cleanup, err := collectStateSources(ctx, stateDir)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	enc, err := age.Encrypt(out, recipient)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(enc)
	tw := tar.NewWriter(gz)
	manifest := Manifest{Version: 1, Files: map[string]string{}}
	writeOne := func(rel, src string) error {
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if rel == "secrets.key" {
			mode = 0o600
		}
		hdr := &tar.Header{Name: rel, Mode: int64(mode), Size: info.Size(), Typeflag: tar.TypeReg, ModTime: info.ModTime()}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(tw, io.TeeReader(f, h)); err != nil {
			return err
		}
		manifest.Files[rel] = hex.EncodeToString(h.Sum(nil))
		return nil
	}
	for _, source := range sources {
		if err := writeOne(source.rel, source.src); err != nil {
			return err
		}
	}
	manifestRaw, _ := json.MarshalIndent(manifest, "", "  ")
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(manifestRaw)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := tw.Write(manifestRaw); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return out.Close()
}

func validResourceUID(uid string) bool {
	if uid == "" {
		return true
	}
	for _, c := range uid {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func safeJoin(root, name string) (string, error) {
	if name == "" || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
		return "", fmt.Errorf("chemin interdit dans l'archive: %s", name)
	}
	for _, segment := range strings.Split(filepath.ToSlash(name), "/") {
		if segment == ".." {
			return "", fmt.Errorf("chemin interdit dans l'archive: %s", name)
		}
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("chemin interdit dans l'archive: %s", name)
	}
	target := filepath.Join(root, clean)
	rootClean := filepath.Clean(root)
	if target == rootClean || !strings.HasPrefix(target, rootClean+string(os.PathSeparator)) {
		return "", fmt.Errorf("chemin interdit dans l'archive: %s", name)
	}
	return target, nil
}

// readableDeploymentDir returns the state-relative deployment directory for a
// file stored in the tenant/service-aware pods/<type>/<tenant>/<slug>/ layout.
func readableDeploymentDir(rel string) (string, bool) {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
	parts := strings.Split(rel, "/")
	if len(parts) < 5 || parts[0] != "pods" {
		return "", false
	}
	for _, segment := range parts[1:4] {
		if segment == "" || segment == "." || segment == ".." {
			return "", false
		}
	}
	return strings.Join(parts[:4], "/") + "/", true
}

func readableResourceMetaPrefix(rel string) (string, bool) {
	prefix, ok := readableDeploymentDir(rel)
	if !ok {
		return "", false
	}
	if strings.TrimPrefix(filepath.ToSlash(rel), "./") != prefix+"resource.json" {
		return "", false
	}
	return prefix, true
}

func readableResourceUID(raw []byte) string {
	var meta struct {
		UID string `json:"uid"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return ""
	}
	return strings.TrimSpace(meta.UID)
}

// readableDeploymentForUIDInState resolves the current readable deployment
// directory for uid, so selective restore follows renames/migrations instead
// of resurrecting an obsolete name.
func readableDeploymentForUIDInState(stateDir, uid string) string {
	matches, _ := filepath.Glob(filepath.Join(stateDir, "pods", "*", "*", "*", "resource.json"))
	sort.Strings(matches)
	for _, metaPath := range matches {
		raw, err := os.ReadFile(metaPath)
		if err != nil || readableResourceUID(raw) != uid {
			continue
		}
		rel, err := filepath.Rel(stateDir, filepath.Dir(metaPath))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			continue
		}
		return filepath.ToSlash(rel) + "/"
	}
	return ""
}

// selectiveResourceTarget maps a snapshot file to its restore destination for
// a single-resource restore. Legacy resources/<uid>/ files keep their historic
// layout; readable deployments restore in place (or into the current renamed
// deployment), keeping current metadata when the deployment name changed.
func selectiveResourceTarget(rel, uid, legacyPrefix, snapshotDeployment, currentDeployment string) (targetRel string, skip bool, ok bool) {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
	if strings.HasPrefix(rel, legacyPrefix) {
		return "resources/" + uid + "/" + strings.TrimPrefix(rel, legacyPrefix), false, true
	}
	if snapshotDeployment != "" && strings.HasPrefix(rel, snapshotDeployment) {
		targetDir := currentDeployment
		if targetDir == "" {
			targetDir = snapshotDeployment
		}
		if targetDir != snapshotDeployment && rel == snapshotDeployment+"resource.json" {
			return "", true, true
		}
		return targetDir + strings.TrimPrefix(rel, snapshotDeployment), false, true
	}
	return "", false, false
}

func Restore(ctx context.Context, archivePath, stateDir, passphraseFile, resourceUID string) error {
	if !validResourceUID(resourceUID) {
		return fmt.Errorf("identifiant de ressource invalide: %q", resourceUID)
	}
	pass, err := readPassphrase(passphraseFile)
	if err != nil {
		return err
	}
	identity, err := age.NewScryptIdentity(pass)
	if err != nil {
		return err
	}
	in, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer in.Close()
	dec, err := age.Decrypt(in, identity)
	if err != nil {
		return fmt.Errorf("déchiffrement sauvegarde: %w", err)
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		return err
	}
	defer gz.Close()
	tmp, err := os.MkdirTemp("", "minicloud-restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tr := tar.NewReader(gz)
	var manifest *Manifest
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		target, err := safeJoin(tmp, hdr.Name)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		mode := os.FileMode(hdr.Mode) & 0o777
		if mode == 0 {
			mode = 0o600
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		h := sha256.New()
		if _, err := io.Copy(f, io.TeeReader(io.LimitReader(tr, hdr.Size), h)); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		if filepath.ToSlash(hdr.Name) == "manifest.json" {
			raw, _ := os.ReadFile(target)
			var m Manifest
			if err := json.Unmarshal(raw, &m); err != nil {
				return err
			}
			manifest = &m
		} else if hdr.Name != "" {
			_ = h
		}
	}
	if manifest == nil {
		return errors.New("manifest absent de la sauvegarde")
	}
	for rel, want := range manifest.Files {
		src, err := safeJoin(tmp, rel)
		if err != nil {
			return err
		}
		f, err := os.Open(src)
		if err != nil {
			return fmt.Errorf("fichier manquant: %s", rel)
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		_ = f.Close()
		if err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != want {
			return fmt.Errorf("checksum invalide: %s", rel)
		}
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(stateDir, 0o700); err != nil {
		return err
	}
	copyFile := func(src, dst string, mode os.FileMode) error {
		dir := filepath.Dir(dst)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".restore-*")
		if err != nil {
			return err
		}
		tmpName := out.Name()
		defer func() { _ = os.Remove(tmpName) }()
		if err := out.Chmod(mode); err != nil {
			_ = out.Close()
			return err
		}
		if _, err = io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		if err = out.Sync(); err != nil {
			_ = out.Close()
			return err
		}
		if err = out.Close(); err != nil {
			return err
		}
		if filepath.Base(dst) == "state.db" {
			_ = os.Remove(dst + "-wal")
			_ = os.Remove(dst + "-shm")
		}
		return os.Rename(tmpName, dst)
	}
	deploymentPrefix := ""
	currentDeployment := ""
	legacyPrefix := "resources/" + resourceUID + "/"
	if resourceUID != "" {
		metaRels := make([]string, 0)
		for rel := range manifest.Files {
			if _, ok := readableResourceMetaPrefix(rel); ok {
				metaRels = append(metaRels, rel)
			}
		}
		sort.Strings(metaRels)
		for _, rel := range metaRels {
			src, err := safeJoin(tmp, rel)
			if err != nil {
				return err
			}
			raw, err := os.ReadFile(src)
			if err != nil {
				return err
			}
			if readableResourceUID(raw) == resourceUID {
				deploymentPrefix, _ = readableDeploymentDir(rel)
				break
			}
		}
		if deploymentPrefix != "" {
			currentDeployment = readableDeploymentForUIDInState(stateDir, resourceUID)
		}
	}
	for rel := range manifest.Files {
		if rel == "state.logical.json" {
			continue
		}
		src, err := safeJoin(tmp, rel)
		if err != nil {
			return err
		}
		if resourceUID != "" {
			targetRel, skip, ok := selectiveResourceTarget(rel, resourceUID, legacyPrefix, deploymentPrefix, currentDeployment)
			if !ok || skip {
				continue
			}
			dst, err := safeJoin(stateDir, targetRel)
			if err != nil {
				return err
			}
			if err := copyFile(src, dst, 0o600); err != nil {
				return err
			}
			continue
		}
		mode := os.FileMode(0o600)
		if strings.HasSuffix(rel, ".json") {
			mode = 0o600
		}
		dst, err := safeJoin(stateDir, rel)
		if err != nil {
			return err
		}
		if isProtectedTargetConfig(rel) && fileExistsPath(dst) {
			continue
		}
		if err := copyFile(src, dst, mode); err != nil {
			return err
		}
	}
	if resourceUID == "" {
		if _, ok := manifest.Files["state.logical.json"]; ok {
			if err := ensureRestoredDatabaseReady(ctx, stateDir); err != nil {
				return err
			}
			st, _, err := database.OpenStateStore(ctx, stateDir)
			if err != nil {
				return err
			}
			importErr := st.ImportLogicalFile(ctx, filepath.Join(tmp, "state.logical.json"))
			_ = st.Close()
			if importErr != nil {
				return importErr
			}
		}
	}
	return nil
}

func fileExistsPath(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
