package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/philipota/minicloud/internal/database"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"filippo.io/age"
	macsubtle "github.com/tink-crypto/tink-go/v2/mac/subtle"
)

const (
	RepoFormat       = "minicloud-backup-repo"
	RepoVersion      = 2
	DefaultChunkSize = 1 << 20
	MaxChunkSize     = 64 << 20
)

type RepoConfig struct {
	Format    string    `json:"format"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	ChunkSize int       `json:"chunkSize"`
	PublicKey string    `json:"publicKey"`
	Cipher    string    `json:"cipher"`
}

type SnapshotFile struct {
	Path    string    `json:"path"`
	Mode    uint32    `json:"mode"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	SHA256  string    `json:"sha256"`
	Chunks  []string  `json:"chunks"`
}

type Snapshot struct {
	Version   int            `json:"version"`
	ID        string         `json:"id"`
	CreatedAt time.Time      `json:"createdAt"`
	Source    string         `json:"source"`
	Files     []SnapshotFile `json:"files"`
}

type SnapshotSummary struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Source    string    `json:"source"`
	Files     int       `json:"files"`
	Size      int64     `json:"size"`
}

type VerifyReport struct {
	OK                  bool  `json:"ok"`
	Snapshots           int   `json:"snapshots"`
	Files               int   `json:"files"`
	Chunks              int   `json:"chunks"`
	UniqueChunks        int   `json:"uniqueChunks"`
	Bytes               int64 `json:"bytes"`
	Objects             int   `json:"objects"`
	UnreferencedObjects int   `json:"unreferencedObjects"`
}

type PruneOptions struct {
	KeepLast    int
	KeepDaily   int
	KeepWeekly  int
	KeepMonthly int
	DryRun      bool
}

type PruneReport struct {
	Kept           []string `json:"kept"`
	Removed        []string `json:"removed"`
	RemovedObjects int      `json:"removedObjects"`
	FreedBytes     int64    `json:"freedBytes"`
	DryRun         bool     `json:"dryRun"`
}

type repo struct {
	dir         string
	config      RepoConfig
	identity    *age.X25519Identity
	recipient   age.Recipient
	objectIDKey [32]byte
}

func newRepoConfig(chunkSize int, publicKey string, now time.Time) RepoConfig {
	return RepoConfig{
		Format: RepoFormat, Version: RepoVersion, CreatedAt: now.UTC(),
		ChunkSize: chunkSize, PublicKey: publicKey, Cipher: "age-x25519-scrypt-key",
	}
}

func InitRepo(repoDir, passphraseFile string) error {
	return initRepoWithChunkSize(repoDir, passphraseFile, DefaultChunkSize)
}

func initRepoWithChunkSize(repoDir, passphraseFile string, chunkSize int) error {
	if chunkSize <= 0 || chunkSize > MaxChunkSize {
		return errors.New("taille de chunk invalide")
	}
	pass, err := readPassphrase(passphraseFile)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(repoDir, "config.json")); err == nil {
		return errors.New("dépôt de sauvegarde déjà initialisé")
	}
	if err := os.MkdirAll(repoDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(repoDir, 0o700); err != nil {
		return err
	}
	for _, dir := range []string{"objects", "snapshots"} {
		if err := os.MkdirAll(filepath.Join(repoDir, dir), 0o700); err != nil {
			return err
		}
	}
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		return err
	}
	cfg := newRepoConfig(chunkSize, identity.Recipient().String(), time.Now().UTC())
	cfgRaw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	scryptRecipient, err := age.NewScryptRecipient(pass)
	if err != nil {
		return err
	}
	var keyBuf bytes.Buffer
	keyWriter, err := age.Encrypt(&keyBuf, scryptRecipient)
	if err != nil {
		return err
	}
	if _, err := keyWriter.Write([]byte(identity.String())); err != nil {
		_ = keyWriter.Close()
		return err
	}
	if err := keyWriter.Close(); err != nil {
		return err
	}
	if err := atomicWriteFile(filepath.Join(repoDir, "key.age"), keyBuf.Bytes(), 0o600); err != nil {
		return err
	}
	if err := atomicWriteFile(filepath.Join(repoDir, "config.json"), append(cfgRaw, '\n'), 0o600); err != nil {
		return err
	}
	return nil
}

func openRepo(repoDir, passphraseFile string) (*repo, error) {
	pass, err := readPassphrase(passphraseFile)
	if err != nil {
		return nil, err
	}
	rawCfg, err := os.ReadFile(filepath.Join(repoDir, "config.json"))
	if err != nil {
		return nil, fmt.Errorf("configuration du dépôt illisible: %w", err)
	}
	var cfg RepoConfig
	if err := json.Unmarshal(rawCfg, &cfg); err != nil {
		return nil, fmt.Errorf("configuration du dépôt invalide: %w", err)
	}
	if cfg.Format != RepoFormat || cfg.Version != RepoVersion {
		return nil, fmt.Errorf("format de dépôt non supporté: %s v%d", cfg.Format, cfg.Version)
	}
	if cfg.ChunkSize <= 0 || cfg.ChunkSize > MaxChunkSize {
		return nil, errors.New("taille de chunk invalide dans la configuration")
	}
	rawKey, err := os.ReadFile(filepath.Join(repoDir, "key.age"))
	if err != nil {
		return nil, fmt.Errorf("clé de dépôt illisible: %w", err)
	}
	scryptIdentity, err := age.NewScryptIdentity(pass)
	if err != nil {
		return nil, err
	}
	decrypted, err := age.Decrypt(bytes.NewReader(rawKey), scryptIdentity)
	if err != nil {
		return nil, errors.New("mot de passe du dépôt invalide")
	}
	keyRaw, err := io.ReadAll(io.LimitReader(decrypted, 4096))
	if err != nil {
		return nil, err
	}
	identity, err := age.ParseX25519Identity(strings.TrimSpace(string(keyRaw)))
	if err != nil {
		return nil, fmt.Errorf("clé de dépôt invalide: %w", err)
	}
	if identity.Recipient().String() != cfg.PublicKey {
		return nil, errors.New("la clé du dépôt ne correspond pas à la configuration")
	}
	idKey, err := hkdf.Key(sha3.New256, []byte(identity.String()), nil, "minicloud-backup-repo/v1/object-ids", 32)
	if err != nil {
		return nil, err
	}
	r := &repo{dir: repoDir, config: cfg, identity: identity, recipient: identity.Recipient()}
	copy(r.objectIDKey[:], idKey)
	clear(idKey)
	return r, nil
}

func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func validHexID(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validSnapshotID(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, c := range id {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (r *repo) objectPath(hash string) string {
	return filepath.Join(r.dir, "objects", hash[:2], hash+".age")
}

func (r *repo) snapshotPath(id string) string {
	return filepath.Join(r.dir, "snapshots", id+".age")
}

func (r *repo) seal(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, r.recipient)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (r *repo) unseal(data []byte) ([]byte, error) {
	rd, err := age.Decrypt(bytes.NewReader(data), r.identity)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(rd)
}

func (r *repo) objectID(plaintext []byte) string {
	mac, err := macsubtle.NewHMAC("SHA256", r.objectIDKey[:], 32)
	if err != nil {
		return ""
	}
	tag, err := mac.ComputeMAC(plaintext)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(tag)
}

func (r *repo) putObject(plaintext []byte) (string, bool, error) {
	hash := r.objectID(plaintext)
	if !validHexID(hash, 64) {
		return "", false, fmt.Errorf("hash d'objet invalide: %q", hash)
	}
	path := r.objectPath(hash)
	if st, err := os.Stat(path); err == nil {
		if st.Size() > 0 {
			return hash, false, nil
		}
	} else if !os.IsNotExist(err) {
		return "", false, err
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	gz.Name = ""
	gz.ModTime = time.Time{}
	if _, err := gz.Write(plaintext); err != nil {
		_ = gz.Close()
		return "", false, err
	}
	if err := gz.Close(); err != nil {
		return "", false, err
	}
	sealed, err := r.seal(compressed.Bytes())
	if err != nil {
		return "", false, err
	}
	if err := atomicWriteFile(path, sealed, 0o600); err != nil {
		return "", false, err
	}
	return hash, true, nil
}

func (r *repo) getObject(hash string) ([]byte, error) {
	if !validHexID(hash, 64) {
		return nil, fmt.Errorf("hash d'objet invalide: %q", hash)
	}
	raw, err := os.ReadFile(r.objectPath(hash))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("objet de sauvegarde manquant: %s", hash)
	}
	if err != nil {
		return nil, err
	}
	plainCompressed, err := r.unseal(raw)
	if err != nil {
		return nil, fmt.Errorf("objet de sauvegarde corrompu %s: %w", hash, err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(plainCompressed))
	if err != nil {
		return nil, fmt.Errorf("objet de sauvegarde corrompu %s: %w", hash, err)
	}
	data, err := io.ReadAll(gz)
	closeErr := gz.Close()
	if err != nil {
		return nil, fmt.Errorf("objet de sauvegarde corrompu %s: %w", hash, err)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("objet de sauvegarde corrompu %s: %w", hash, closeErr)
	}
	expected := r.objectID(data)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(hash)) != 1 {
		return nil, fmt.Errorf("checksum d'objet invalide: %s", hash)
	}
	return data, nil
}

func validateSnapshot(snap Snapshot, expectedID string) error {
	if snap.Version != RepoVersion {
		return fmt.Errorf("version de snapshot non supportée: %d", snap.Version)
	}
	if !validSnapshotID(snap.ID) {
		return fmt.Errorf("identifiant de snapshot invalide: %q", snap.ID)
	}
	if expectedID != "" && snap.ID != expectedID {
		return fmt.Errorf("identifiant de snapshot incohérent: %s != %s", snap.ID, expectedID)
	}
	seen := map[string]bool{}
	for _, file := range snap.Files {
		if file.Path == "" || strings.HasPrefix(file.Path, "/") || strings.Contains(file.Path, "\\") {
			return fmt.Errorf("chemin de snapshot invalide: %q", file.Path)
		}
		if _, err := safeJoin("/snapshot-root", file.Path); err != nil {
			return err
		}
		if seen[file.Path] {
			return fmt.Errorf("fichier dupliqué dans le snapshot: %s", file.Path)
		}
		seen[file.Path] = true
		if !validHexID(file.SHA256, 64) || file.Size < 0 {
			return fmt.Errorf("métadonnées invalides pour %s", file.Path)
		}
		for _, chunk := range file.Chunks {
			if !validHexID(chunk, 64) {
				return fmt.Errorf("hash de chunk invalide pour %s", file.Path)
			}
		}
	}
	return nil
}

func snapshotFileFor(ctx context.Context, r *repo, rel, src string, chunkSize int) (SnapshotFile, error) {
	info, err := os.Stat(src)
	if err != nil {
		return SnapshotFile{}, err
	}
	f, err := os.Open(src)
	if err != nil {
		return SnapshotFile{}, err
	}
	defer f.Close()
	mode := uint32(info.Mode().Perm())
	if rel == "secrets.key" {
		mode = 0o600
	}
	full := sha256.New()
	chunks := []string{}
	buf := make([]byte, chunkSize)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return SnapshotFile{}, err
		}
		n, readErr := io.ReadFull(f, buf)
		if n > 0 {
			_, _ = full.Write(buf[:n])
			total += int64(n)
			hash, _, err := r.putObject(buf[:n])
			if err != nil {
				return SnapshotFile{}, err
			}
			chunks = append(chunks, hash)
		}
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			break
		}
		if readErr != nil {
			return SnapshotFile{}, readErr
		}
	}
	return SnapshotFile{
		Path: rel, Mode: mode, Size: total, ModTime: info.ModTime().UTC(),
		SHA256: hex.EncodeToString(full.Sum(nil)), Chunks: chunks,
	}, nil
}

func CreateSnapshot(ctx context.Context, repoDir, stateDir, passphraseFile string) (Snapshot, error) {
	source, err := os.Hostname()
	if err != nil || strings.TrimSpace(source) == "" {
		source = "minicloud"
	}
	return createSnapshotAt(ctx, repoDir, stateDir, passphraseFile, time.Now().UTC(), source)
}

func createSnapshotAt(ctx context.Context, repoDir, stateDir, passphraseFile string, at time.Time, source string) (Snapshot, error) {
	r, err := openRepo(repoDir, passphraseFile)
	if err != nil {
		return Snapshot{}, err
	}
	sources, cleanup, err := collectStateSources(ctx, stateDir)
	if err != nil {
		return Snapshot{}, err
	}
	defer cleanup()
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	suffix, err := randomHex(4)
	if err != nil {
		return Snapshot{}, err
	}
	id := at.Format("20060102T150405Z") + "-" + suffix
	files := make([]SnapshotFile, 0, len(sources))
	for _, sourceFile := range sources {
		if err := ctx.Err(); err != nil {
			return Snapshot{}, err
		}
		file, err := snapshotFileFor(ctx, r, sourceFile.rel, sourceFile.src, r.config.ChunkSize)
		if err != nil {
			return Snapshot{}, fmt.Errorf("sauvegarde de %s: %w", sourceFile.rel, err)
		}
		files = append(files, file)
	}
	snap := Snapshot{Version: RepoVersion, ID: id, CreatedAt: at, Source: source, Files: files}
	raw, err := json.Marshal(snap)
	if err != nil {
		return Snapshot{}, err
	}
	sealed, err := r.seal(raw)
	if err != nil {
		return Snapshot{}, err
	}
	if err := atomicWriteFile(r.snapshotPath(id), sealed, 0o600); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func (r *repo) loadSnapshot(id string) (Snapshot, error) {
	if !validSnapshotID(id) {
		return Snapshot{}, fmt.Errorf("identifiant de snapshot invalide: %q", id)
	}
	raw, err := os.ReadFile(r.snapshotPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, fmt.Errorf("snapshot introuvable: %s", id)
	}
	if err != nil {
		return Snapshot{}, err
	}
	plain, err := r.unseal(raw)
	if err != nil {
		return Snapshot{}, fmt.Errorf("snapshot corrompu %s: %w", id, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(plain, &snap); err != nil {
		return Snapshot{}, fmt.Errorf("snapshot invalide %s: %w", id, err)
	}
	if err := validateSnapshot(snap, id); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func (r *repo) loadAllSnapshots() ([]Snapshot, error) {
	entries, err := os.ReadDir(filepath.Join(r.dir, "snapshots"))
	if err != nil {
		return nil, err
	}
	snaps := []Snapshot{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".age") || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".age")
		snap, err := r.loadSnapshot(id)
		if err != nil {
			return nil, err
		}
		snaps = append(snaps, snap)
	}
	sort.Slice(snaps, func(i, j int) bool {
		if snaps[i].CreatedAt.Equal(snaps[j].CreatedAt) {
			return snaps[i].ID > snaps[j].ID
		}
		return snaps[i].CreatedAt.After(snaps[j].CreatedAt)
	})
	return snaps, nil
}

func summarizeSnapshot(snap Snapshot) SnapshotSummary {
	var size int64
	for _, f := range snap.Files {
		size += f.Size
	}
	return SnapshotSummary{ID: snap.ID, CreatedAt: snap.CreatedAt, Source: snap.Source, Files: len(snap.Files), Size: size}
}

func ListSnapshots(repoDir, passphraseFile string) ([]SnapshotSummary, error) {
	r, err := openRepo(repoDir, passphraseFile)
	if err != nil {
		return nil, err
	}
	snaps, err := r.loadAllSnapshots()
	if err != nil {
		return nil, err
	}
	out := make([]SnapshotSummary, 0, len(snaps))
	for _, snap := range snaps {
		out = append(out, summarizeSnapshot(snap))
	}
	return out, nil
}

func (r *repo) resolveSnapshot(id string) (Snapshot, error) {
	if id == "" || id == "latest" {
		snaps, err := r.loadAllSnapshots()
		if err != nil {
			return Snapshot{}, err
		}
		if len(snaps) == 0 {
			return Snapshot{}, errors.New("aucun snapshot dans le dépôt")
		}
		return snaps[0], nil
	}
	return r.loadSnapshot(id)
}

func RestoreSnapshot(ctx context.Context, repoDir, passphraseFile, snapshotID, stateDir, resourceUID string) error {
	if !validResourceUID(resourceUID) {
		return fmt.Errorf("identifiant de ressource invalide: %q", resourceUID)
	}
	r, err := openRepo(repoDir, passphraseFile)
	if err != nil {
		return err
	}
	snap, err := r.resolveSnapshot(snapshotID)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "minicloud-repo-restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	deploymentPrefix := ""
	currentDeployment := ""
	legacyPrefix := "resources/" + resourceUID + "/"
	if resourceUID != "" {
		metaFiles := make([]SnapshotFile, 0)
		for _, file := range snap.Files {
			if _, ok := readableResourceMetaPrefix(file.Path); ok {
				metaFiles = append(metaFiles, file)
			}
		}
		sort.Slice(metaFiles, func(i, j int) bool { return metaFiles[i].Path < metaFiles[j].Path })
		for _, file := range metaFiles {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := r.reconstructFile(ctx, file, stage); err != nil {
				return err
			}
			raw, err := os.ReadFile(filepath.Join(stage, filepath.FromSlash(file.Path)))
			if err != nil {
				return err
			}
			if readableResourceUID(raw) == resourceUID {
				deploymentPrefix, _ = readableDeploymentDir(file.Path)
				break
			}
		}
		if deploymentPrefix != "" {
			currentDeployment = readableDeploymentForUIDInState(stateDir, resourceUID)
		}
	}
	selected := make([]SnapshotFile, 0, len(snap.Files))
	for _, file := range snap.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if resourceUID != "" {
			_, _, ok := selectiveResourceTarget(file.Path, resourceUID, legacyPrefix, deploymentPrefix, currentDeployment)
			if !ok {
				continue
			}
		}
		selected = append(selected, file)
		if err := r.reconstructFile(ctx, file, stage); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(stateDir, 0o700); err != nil {
		return err
	}
	copyStaged := func(src, dst string) error {
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	hasLogical := false
	for _, file := range selected {
		if file.Path == "state.logical.json" {
			hasLogical = resourceUID == ""
			continue
		}
		src := filepath.Join(stage, filepath.FromSlash(file.Path))
		var dst string
		if resourceUID != "" {
			targetRel, skip, ok := selectiveResourceTarget(file.Path, resourceUID, legacyPrefix, deploymentPrefix, currentDeployment)
			if !ok || skip {
				continue
			}
			dst, err = safeJoin(stateDir, targetRel)
			if err != nil {
				return err
			}
		} else {
			dst = filepath.Join(stateDir, filepath.FromSlash(file.Path))
			if isProtectedTargetConfig(file.Path) && fileExistsPath(dst) {
				continue
			}
		}
		if err := copyStaged(src, dst); err != nil {
			return err
		}
	}
	if hasLogical {
		if err := ensureRestoredDatabaseReady(ctx, stateDir); err != nil {
			return err
		}
		st, _, err := database.OpenStateStore(ctx, stateDir)
		if err != nil {
			return err
		}
		importErr := st.ImportLogicalFile(ctx, filepath.Join(stage, "state.logical.json"))
		_ = st.Close()
		if importErr != nil {
			return importErr
		}
	}
	return nil
}

func (r *repo) reconstructFile(ctx context.Context, file SnapshotFile, stage string) error {
	target, err := safeJoin(stage, file.Path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	var total int64
	for _, chunkHash := range file.Chunks {
		if err := ctx.Err(); err != nil {
			_ = out.Close()
			return err
		}
		data, err := r.getObject(chunkHash)
		if err != nil {
			_ = out.Close()
			return fmt.Errorf("restauration de %s: %w", file.Path, err)
		}
		if _, err := out.Write(data); err != nil {
			_ = out.Close()
			return err
		}
		_, _ = hasher.Write(data)
		total += int64(len(data))
	}
	if err := out.Close(); err != nil {
		return err
	}
	if total != file.Size {
		return fmt.Errorf("taille restaurée invalide pour %s: %d != %d", file.Path, total, file.Size)
	}
	if hex.EncodeToString(hasher.Sum(nil)) != file.SHA256 {
		return fmt.Errorf("checksum restauré invalide pour %s", file.Path)
	}
	return nil
}

func repositoryObjectCount(repoDir string) (int, error) {
	count := 0
	err := filepath.Walk(filepath.Join(repoDir, "objects"), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.IsDir() && strings.HasSuffix(path, ".age") && !strings.HasPrefix(filepath.Base(path), ".") {
			count++
		}
		return nil
	})
	return count, err
}

func VerifyRepo(repoDir, passphraseFile, snapshotID string) (VerifyReport, error) {
	r, err := openRepo(repoDir, passphraseFile)
	if err != nil {
		return VerifyReport{}, err
	}
	checkAll := snapshotID == ""
	var snaps []Snapshot
	if checkAll {
		snaps, err = r.loadAllSnapshots()
		if err != nil {
			return VerifyReport{}, err
		}
	} else {
		snap, err := r.resolveSnapshot(snapshotID)
		if err != nil {
			return VerifyReport{}, err
		}
		snaps = []Snapshot{snap}
	}
	report := VerifyReport{}
	chunks := map[string]bool{}
	for _, snap := range snaps {
		report.Snapshots++
		for _, file := range snap.Files {
			hasher := sha256.New()
			var size int64
			for _, chunkHash := range file.Chunks {
				data, err := r.getObject(chunkHash)
				if err != nil {
					return report, fmt.Errorf("snapshot %s: %w", snap.ID, err)
				}
				chunks[chunkHash] = true
				report.Chunks++
				_, _ = hasher.Write(data)
				size += int64(len(data))
			}
			if size != file.Size || hex.EncodeToString(hasher.Sum(nil)) != file.SHA256 {
				return report, fmt.Errorf("snapshot %s: checksum invalide pour %s", snap.ID, file.Path)
			}
			report.Files++
			report.Bytes += size
		}
	}
	report.UniqueChunks = len(chunks)
	objects, err := repositoryObjectCount(repoDir)
	if err != nil {
		return report, err
	}
	report.Objects = objects
	if checkAll && objects >= len(chunks) {
		report.UnreferencedObjects = objects - len(chunks)
	}
	report.OK = true
	return report, nil
}

func PruneRepo(repoDir, passphraseFile string, opts PruneOptions) (PruneReport, error) {
	if opts.KeepLast <= 0 && opts.KeepDaily <= 0 && opts.KeepWeekly <= 0 && opts.KeepMonthly <= 0 {
		return PruneReport{}, errors.New("au moins une politique de rétention est requise")
	}
	r, err := openRepo(repoDir, passphraseFile)
	if err != nil {
		return PruneReport{}, err
	}
	snaps, err := r.loadAllSnapshots()
	if err != nil {
		return PruneReport{}, err
	}
	keep := map[string]bool{}
	dailySeen, weeklySeen, monthlySeen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	dailyCount, weeklyCount, monthlyCount := 0, 0, 0
	for i, snap := range snaps {
		created := snap.CreatedAt.UTC()
		if opts.KeepLast > 0 && i < opts.KeepLast {
			keep[snap.ID] = true
		}
		dayKey := created.Format("2006-01-02")
		if !dailySeen[dayKey] {
			dailySeen[dayKey] = true
			if opts.KeepDaily > 0 && dailyCount < opts.KeepDaily {
				keep[snap.ID] = true
				dailyCount++
			}
		}
		year, week := created.ISOWeek()
		weekKey := fmt.Sprintf("%04d-W%02d", year, week)
		if !weeklySeen[weekKey] {
			weeklySeen[weekKey] = true
			if opts.KeepWeekly > 0 && weeklyCount < opts.KeepWeekly {
				keep[snap.ID] = true
				weeklyCount++
			}
		}
		monthKey := created.Format("2006-01")
		if !monthlySeen[monthKey] {
			monthlySeen[monthKey] = true
			if opts.KeepMonthly > 0 && monthlyCount < opts.KeepMonthly {
				keep[snap.ID] = true
				monthlyCount++
			}
		}
	}
	report := PruneReport{Kept: []string{}, Removed: []string{}, DryRun: opts.DryRun}
	keptSnaps := []Snapshot{}
	for _, snap := range snaps {
		if keep[snap.ID] {
			report.Kept = append(report.Kept, snap.ID)
			keptSnaps = append(keptSnaps, snap)
		} else {
			report.Removed = append(report.Removed, snap.ID)
		}
	}
	if opts.DryRun {
		return report, nil
	}
	for _, id := range report.Removed {
		if err := os.Remove(r.snapshotPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return report, err
		}
	}
	referenced := map[string]bool{}
	for _, snap := range keptSnaps {
		for _, file := range snap.Files {
			for _, chunk := range file.Chunks {
				referenced[chunk] = true
			}
		}
	}
	err = filepath.Walk(filepath.Join(repoDir, "objects"), func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info.IsDir() || !strings.HasSuffix(path, ".age") || strings.HasPrefix(filepath.Base(path), ".") {
			return nil
		}
		hash := strings.TrimSuffix(filepath.Base(path), ".age")
		if referenced[hash] {
			return nil
		}
		size := info.Size()
		if err := os.Remove(path); err != nil {
			return err
		}
		report.RemovedObjects++
		report.FreedBytes += size
		return nil
	})
	if err != nil {
		return report, err
	}
	return report, nil
}
