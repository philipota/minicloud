package local

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/account"
)

func (d *Driver) Backup(ctx context.Context, resourceUID string) (string, error) {
	if _, _, err := d.loadMeta(resourceUID); err != nil {
		return "", err
	}
	dataDir := filepath.Join(d.cfg.StateDir, "resources", resourceUID, "data")
	backupDir := filepath.Join(d.cfg.StateDir, "backups", resourceUID)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(backupDir, time.Now().UTC().Format("20060102T150405.000000000Z")+".tar.gz")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	walkErr := filepath.Walk(dataDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(dataDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(tw, in)
		return err
	})
	closeErr := errors.Join(tw.Close(), gz.Close(), f.Close())
	if walkErr != nil {
		return "", walkErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	_ = os.Chmod(path, 0o600)
	if d.owner.UID >= 0 {
		_ = os.Chown(path, d.owner.UID, d.owner.GID)
		_ = os.Chown(backupDir, d.owner.UID, d.owner.GID)
	}
	return path, nil
}

func (d *Driver) Restore(ctx context.Context, resourceUID string) error {
	if _, _, err := d.loadMeta(resourceUID); err != nil {
		return err
	}
	backupDir := filepath.Join(d.cfg.StateDir, "backups", resourceUID)
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tar.gz") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return errors.New("aucune sauvegarde disponible")
	}
	sort.Strings(names)
	return d.restoreFromPath(ctx, resourceUID, filepath.Join(backupDir, names[len(names)-1]))
}

// RestoreBackup restores a specific backup artifact, validating that path is
// inside <stateDir>/backups/<uid>/ before reading.
func (d *Driver) RestoreBackup(ctx context.Context, resourceUID, path string) error {
	if _, _, err := d.loadMeta(resourceUID); err != nil {
		return err
	}
	return d.restoreFromPath(ctx, resourceUID, path)
}

// DeleteBackup removes a specific backup artifact, validating that path is
// inside <stateDir>/backups/<uid>/ before removing.
func (d *Driver) DeleteBackup(ctx context.Context, resourceUID, path string) error {
	if !uidRE.MatchString(resourceUID) {
		return fmt.Errorf("resource uid invalide: %q", resourceUID)
	}
	resolved, err := d.resolveBackupPath(resourceUID, path)
	if err != nil {
		return err
	}
	if err := os.Remove(resolved); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// resolveBackupPath returns the absolute path only when it stays inside
// <stateDir>/backups/<uid>/, preventing arbitrary file access.
func (d *Driver) resolveBackupPath(resourceUID, path string) (string, error) {
	absDir, err := filepath.Abs(filepath.Join(d.cfg.StateDir, "backups", resourceUID))
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", errors.New("chemin de sauvegarde hors du répertoire autorisé")
	}
	return absPath, nil
}

func (d *Driver) restoreFromPath(ctx context.Context, resourceUID, path string) error {
	resolved, err := d.resolveBackupPath(resourceUID, path)
	if err != nil {
		return err
	}
	f, err := os.Open(resolved)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	dataDir := filepath.Join(d.cfg.StateDir, "resources", resourceUID, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	rootAbs, _ := filepath.Abs(dataDir)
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
		clean := filepath.Clean(strings.TrimPrefix(hdr.Name, "/"))
		if clean == "." || strings.HasPrefix(clean, "..") || strings.Contains(clean, "../") {
			return fmt.Errorf("chemin interdit: %s", hdr.Name)
		}
		target := filepath.Join(rootAbs, clean)
		if !strings.HasPrefix(target, rootAbs+string(os.PathSeparator)) {
			return fmt.Errorf("chemin interdit: %s", hdr.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(tr, hdr.Size))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = account.ChownTree(dataDir, d.owner)
			return err
		}
	}
	return account.ChownTree(dataDir, d.owner)
}
