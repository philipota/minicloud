package edge

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	SecretRefCorvusBackupKey = "secret://edge/corvus/backup-key"
	DefaultBackupRetention   = 7
	edgeBackupMagic          = "MCE1"
)

// EdgeBackupGateway is implemented by gateways that can export a restorable
// configuration/data archive.
type EdgeBackupGateway interface {
	Backup(ctx context.Context) ([]byte, error)
}

type BackupResult struct {
	Provider  string    `json:"provider"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Encrypted bool      `json:"encrypted"`
	CreatedAt time.Time `json:"createdAt"`
}

func encryptEdgeBackup(plaintext []byte, key [32]byte) ([]byte, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(edgeBackupMagic)+len(nonce)+len(plaintext)+gcm.Overhead())
	out = append(out, edgeBackupMagic...)
	out = append(out, nonce...)
	out = gcm.Seal(out, nonce, plaintext, []byte(edgeBackupMagic))
	return out, nil
}

func decryptEdgeBackup(blob []byte, key [32]byte) ([]byte, error) {
	defer func() {
		for i := range blob {
			blob[i] = 0
		}
	}()
	if len(blob) < len(edgeBackupMagic)+12+16 || string(blob[:len(edgeBackupMagic)]) != edgeBackupMagic {
		return nil, errors.New("backup edge: format ou en-tête invalide")
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := blob[len(edgeBackupMagic) : len(edgeBackupMagic)+gcm.NonceSize()]
	ciphertext := blob[len(edgeBackupMagic)+gcm.NonceSize():]
	return gcm.Open(nil, nonce, ciphertext, []byte(edgeBackupMagic))
}

func (m *Manager) backupDir() (string, error) {
	stateDir := strings.TrimSpace(m.cfg.StateDir)
	if stateDir == "" {
		return "", errors.New("edge backup: state dir requis")
	}
	dir := filepath.Join(stateDir, "edge", "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// Backup exports the gateway archive, encrypts it with a dedicated KeyVault
// key, stores it under <stateDir>/edge/backups and enforces retention.
func (m *Manager) Backup(ctx context.Context) (BackupResult, error) {
	result := BackupResult{Provider: AdapterCorvus, Encrypted: true}
	if _, err := m.Bootstrap(ctx); err != nil {
		m.audit(ctx, "edge.backup", "Failed", map[string]any{"error": "bootstrap failed"})
		return result, err
	}
	gateway, ok := m.adapter.(EdgeBackupGateway)
	if !ok {
		return result, ErrNotSupported
	}
	plain, err := gateway.Backup(ctx)
	if err != nil {
		m.audit(ctx, "edge.backup", "Failed", map[string]any{"error": "gateway backup failed"})
		return result, fmt.Errorf("edge backup: %w", err)
	}
	defer func() {
		for i := range plain {
			plain[i] = 0
		}
	}()
	keyRaw, err := ensureEdgeSecret(ctx, m.cfg.Secrets, SecretRefCorvusBackupKey, 32)
	if err != nil {
		return result, err
	}
	key := sha256.Sum256([]byte(keyRaw))
	blob, err := encryptEdgeBackup(plain, key)
	if err != nil {
		return result, fmt.Errorf("edge backup: chiffrement: %w", err)
	}
	dir, err := m.backupDir()
	if err != nil {
		return result, err
	}
	now := m.now().UTC()
	name := "corvus-" + now.Format("20060102T150405.000000000Z") + ".mcbackup"
	finalPath := filepath.Join(dir, name)
	tmp, err := os.CreateTemp(dir, ".corvus-backup-*.tmp")
	if err != nil {
		return result, err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return result, err
	}
	if _, err := tmp.Write(blob); err != nil {
		_ = tmp.Close()
		return result, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return result, err
	}
	if err := tmp.Close(); err != nil {
		return result, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return result, err
	}
	cleanup = false
	result.Path = finalPath
	result.Size = int64(len(blob))
	result.CreatedAt = now
	if err := m.pruneBackups(dir); err != nil {
		return result, err
	}
	m.audit(ctx, "edge.backup", "Succeeded", map[string]any{"size": result.Size, "encrypted": true})
	return result, nil
}

func (m *Manager) pruneBackups(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "corvus-") && strings.HasSuffix(name, ".mcbackup") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	retention := m.cfg.BackupRetention
	if retention <= 0 {
		retention = DefaultBackupRetention
	}
	if len(names) <= retention {
		return nil
	}
	for _, name := range names[:len(names)-retention] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
