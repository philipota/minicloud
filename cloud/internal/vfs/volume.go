package vfs

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
)

const (
	VolumeFormat       = "minicloud-vfs-volume"
	VolumeVersion      = 1
	DefaultChunkSize   = 1 << 20
	MaxChunkSize       = 64 << 20
	encryptedChunkName = "aes-256-gcm-hkdf-sha3"
)

var (
	ErrNotFound = errors.New("chemin virtuel introuvable")
	ErrInvalid  = errors.New("requête de stockage invalide")
)

type VolumeConfig struct {
	Format    string    `json:"format"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	ChunkSize int       `json:"chunkSize"`
	Cipher    string    `json:"cipher"`
}

type Entry struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	Mode    uint32    `json:"mode"`
	ModTime time.Time `json:"modTime"`
	SHA256  string    `json:"sha256"`
	Chunks  []string  `json:"chunks"`
}

type Index struct {
	Version int              `json:"version"`
	Entries map[string]Entry `json:"entries"`
}

type PutResult struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Created bool   `json:"created"`
	Chunks  int    `json:"chunks"`
}

type SyncResult struct {
	Added     int   `json:"added"`
	Updated   int   `json:"updated"`
	Unchanged int   `json:"unchanged"`
	Removed   int   `json:"removed"`
	Bytes     int64 `json:"bytes"`
}

type RemoveResult struct {
	Removed int `json:"removed"`
}

type CheckReport struct {
	OK                  bool  `json:"ok"`
	Files               int   `json:"files"`
	Chunks              int   `json:"chunks"`
	UniqueChunks        int   `json:"uniqueChunks"`
	Bytes               int64 `json:"bytes"`
	Objects             int   `json:"objects"`
	UnreferencedObjects int   `json:"unreferencedObjects"`
}

type GCResult struct {
	RemovedObjects int   `json:"removedObjects"`
	FreedBytes     int64 `json:"freedBytes"`
}

type volume struct {
	dir        string
	config     VolumeConfig
	master     [32]byte
	chunkIDKey [32]byte
	indexKey   [32]byte
}

func readPassphrase(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(string(raw))
	if len(p) < 8 {
		return "", errors.New("mot de passe trop court (min 8 caractères)")
	}
	return p, nil
}

func InitVolume(volumeDir, passphraseFile string) error {
	return initVolumeWithChunkSize(volumeDir, passphraseFile, DefaultChunkSize)
}

func initVolumeWithChunkSize(volumeDir, passphraseFile string, chunkSize int) error {
	if chunkSize <= 0 || chunkSize > MaxChunkSize {
		return errors.New("taille de chunk invalide")
	}
	pass, err := readPassphrase(passphraseFile)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(volumeDir, "volume.json")); err == nil {
		return errors.New("volume déjà initialisé")
	}
	if err := os.MkdirAll(volumeDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(volumeDir, 0o700); err != nil {
		return err
	}
	for _, sub := range []string{"chunks"} {
		if err := os.MkdirAll(filepath.Join(volumeDir, sub), 0o700); err != nil {
			return err
		}
	}
	master := make([]byte, 32)
	if _, err := rand.Read(master); err != nil {
		return err
	}
	recipient, err := age.NewScryptRecipient(pass)
	if err != nil {
		return err
	}
	var sealed bytes.Buffer
	w, err := age.Encrypt(&sealed, recipient)
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(base64.RawStdEncoding.EncodeToString(master))); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := atomicWrite(filepath.Join(volumeDir, "key.age"), sealed.Bytes(), 0o600); err != nil {
		return err
	}
	cfg := VolumeConfig{
		Format: VolumeFormat, Version: VolumeVersion, CreatedAt: time.Now().UTC(),
		ChunkSize: chunkSize, Cipher: encryptedChunkName,
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(volumeDir, "volume.json"), append(raw, '\n'), 0o600)
}

func deriveKey(master [32]byte, info string) ([]byte, error) {
	return hkdf.Key(sha3.New256, master[:], []byte("minicloud-vfs/v1"), info, 32)
}

func openVolume(volumeDir, passphraseFile string) (*volume, error) {
	pass, err := readPassphrase(passphraseFile)
	if err != nil {
		return nil, err
	}
	rawCfg, err := os.ReadFile(filepath.Join(volumeDir, "volume.json"))
	if err != nil {
		return nil, fmt.Errorf("configuration du volume illisible: %w", err)
	}
	var cfg VolumeConfig
	if err := json.Unmarshal(rawCfg, &cfg); err != nil {
		return nil, fmt.Errorf("configuration du volume invalide: %w", err)
	}
	if cfg.Format != VolumeFormat || cfg.Version != VolumeVersion || cfg.Cipher != encryptedChunkName || cfg.ChunkSize <= 0 || cfg.ChunkSize > MaxChunkSize {
		return nil, errors.New("format de volume non supporté")
	}
	rawKey, err := os.ReadFile(filepath.Join(volumeDir, "key.age"))
	if err != nil {
		return nil, fmt.Errorf("clé du volume illisible: %w", err)
	}
	scryptIdentity, err := age.NewScryptIdentity(pass)
	if err != nil {
		return nil, err
	}
	decrypted, err := age.Decrypt(bytes.NewReader(rawKey), scryptIdentity)
	if err != nil {
		return nil, errors.New("mot de passe du volume invalide")
	}
	keyRaw, err := io.ReadAll(io.LimitReader(decrypted, 1024))
	if err != nil {
		return nil, err
	}
	masterBytes, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(keyRaw)))
	if err != nil || len(masterBytes) != 32 {
		return nil, errors.New("clé maîtresse du volume invalide")
	}
	v := &volume{dir: volumeDir, config: cfg}
	copy(v.master[:], masterBytes)
	clear(masterBytes)
	idKey, err := deriveKey(v.master, "chunk-ids")
	if err != nil {
		return nil, err
	}
	defer clear(idKey)
	copy(v.chunkIDKey[:], idKey)
	indexKey, err := deriveKey(v.master, "index")
	if err != nil {
		return nil, err
	}
	defer clear(indexKey)
	copy(v.indexKey[:], indexKey)
	return v, nil
}

func atomicWrite(filePath string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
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
	return os.Rename(name, filePath)
}

func (v *volume) lock(exclusive bool) (func(), error) {
	f, err := os.OpenFile(filepath.Join(v.dir, "volume.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func normalizeVirtualPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "/" {
		return "/", nil
	}
	if strings.ContainsRune(raw, '\x00') || strings.Contains(raw, "\\") {
		return "", fmt.Errorf("%w: caractère interdit dans le chemin", ErrInvalid)
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: caractère de contrôle dans le chemin", ErrInvalid)
		}
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: traversal interdit", ErrInvalid)
		}
	}
	cleaned := path.Clean(raw)
	if !strings.HasPrefix(cleaned, "/") || cleaned == "." {
		return "", fmt.Errorf("%w: chemin invalide", ErrInvalid)
	}
	return cleaned, nil
}

func validHexID(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (v *volume) chunkID(data []byte) string {
	mac := hmac.New(sha256.New, v.chunkIDKey[:])
	_, _ = mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

func (v *volume) chunkPath(id string) string {
	return filepath.Join(v.dir, "chunks", id[:2], id)
}

func (v *volume) sealChunk(id string, plaintext []byte) ([]byte, error) {
	key, err := deriveKey(v.master, "chunk/"+id)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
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
	aad := []byte("minicloud-vfs:v1|chunk|" + id)
	return append(nonce, gcm.Seal(nil, nonce, plaintext, aad)...), nil
}

func (v *volume) openChunk(id string) ([]byte, error) {
	if !validHexID(id) {
		return nil, fmt.Errorf("identifiant de chunk invalide: %q", id)
	}
	raw, err := os.ReadFile(v.chunkPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("chunk manquant: %s", id)
	}
	if err != nil {
		return nil, err
	}
	key, err := deriveKey(v.master, "chunk/"+id)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return nil, fmt.Errorf("chunk corrompu: %s", id)
	}
	nonce := raw[:gcm.NonceSize()]
	plaintext, err := gcm.Open(nil, nonce, raw[gcm.NonceSize():], []byte("minicloud-vfs:v1|chunk|"+id))
	if err != nil {
		return nil, fmt.Errorf("chunk corrompu: %s", id)
	}
	expected := v.chunkID(plaintext)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(id)) != 1 {
		return nil, fmt.Errorf("identifiant de chunk invalide: %s", id)
	}
	return plaintext, nil
}

func (v *volume) putChunk(data []byte) (string, error) {
	id := v.chunkID(data)
	chunkPath := v.chunkPath(id)
	if st, err := os.Stat(chunkPath); err == nil && st.Size() > 0 {
		return id, nil
	}
	sealed, err := v.sealChunk(id, data)
	if err != nil {
		return "", err
	}
	if err := atomicWrite(chunkPath, sealed, 0o600); err != nil {
		return "", err
	}
	return id, nil
}

func (v *volume) sealIndex(idx Index) ([]byte, error) {
	raw, err := json.Marshal(idx)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(v.indexKey[:])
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
	return append(nonce, gcm.Seal(nil, nonce, raw, []byte("minicloud-vfs:v1|index"))...), nil
}

func (v *volume) loadIndex() (Index, error) {
	idx := Index{Version: VolumeVersion, Entries: map[string]Entry{}}
	raw, err := os.ReadFile(filepath.Join(v.dir, "index.enc"))
	if errors.Is(err, os.ErrNotExist) {
		return idx, nil
	}
	if err != nil {
		return Index{}, err
	}
	block, err := aes.NewCipher(v.indexKey[:])
	if err != nil {
		return Index{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return Index{}, err
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return Index{}, errors.New("index du volume corrompu")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte("minicloud-vfs:v1|index"))
	if err != nil {
		return Index{}, errors.New("index du volume corrompu")
	}
	if err := json.Unmarshal(plain, &idx); err != nil {
		return Index{}, errors.New("index du volume invalide")
	}
	if idx.Version != VolumeVersion || idx.Entries == nil {
		return Index{}, errors.New("index du volume invalide")
	}
	for p, entry := range idx.Entries {
		if _, err := normalizeVirtualPath(p); err != nil || p == "/" {
			return Index{}, errors.New("chemin d'index invalide")
		}
		if entry.Path != p {
			return Index{}, errors.New("index incohérent")
		}
		for _, chunk := range entry.Chunks {
			if !validHexID(chunk) {
				return Index{}, errors.New("index de chunk invalide")
			}
		}
	}
	return idx, nil
}

func (v *volume) saveIndex(idx Index) error {
	sealed, err := v.sealIndex(idx)
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(v.dir, "index.enc"), sealed, 0o600)
}

func (v *volume) entryFromFile(virtualPath, source string) (Entry, error) {
	info, err := os.Stat(source)
	if err != nil {
		return Entry{}, err
	}
	if !info.Mode().IsRegular() {
		return Entry{}, fmt.Errorf("%w: fichier régulier requis: %s", ErrInvalid, source)
	}
	f, err := os.Open(source)
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()
	full := sha256.New()
	chunks := []string{}
	buf := make([]byte, v.config.ChunkSize)
	var total int64
	for {
		n, readErr := io.ReadFull(f, buf)
		if n > 0 {
			_, _ = full.Write(buf[:n])
			total += int64(n)
			id, err := v.putChunk(buf[:n])
			if err != nil {
				return Entry{}, err
			}
			chunks = append(chunks, id)
		}
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			break
		}
		if readErr != nil {
			return Entry{}, readErr
		}
	}
	return Entry{
		Path: virtualPath, Size: total, Mode: uint32(info.Mode().Perm()), ModTime: info.ModTime().UTC(),
		SHA256: hex.EncodeToString(full.Sum(nil)), Chunks: chunks,
	}, nil
}

func PutFile(volumeDir, passphraseFile, virtualPath, sourcePath string) (PutResult, error) {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return PutResult{}, err
	}
	virtualPath, err = normalizeVirtualPath(virtualPath)
	if err != nil {
		return PutResult{}, err
	}
	if virtualPath == "/" {
		return PutResult{}, fmt.Errorf("%w: chemin de fichier requis", ErrInvalid)
	}
	unlock, err := v.lock(true)
	if err != nil {
		return PutResult{}, err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return PutResult{}, err
	}
	entry, err := v.entryFromFile(virtualPath, sourcePath)
	if err != nil {
		return PutResult{}, err
	}
	_, existed := idx.Entries[virtualPath]
	idx.Entries[virtualPath] = entry
	if err := v.saveIndex(idx); err != nil {
		return PutResult{}, err
	}
	return PutResult{Path: virtualPath, Size: entry.Size, Created: !existed, Chunks: len(entry.Chunks)}, nil
}

func virtualJoin(root, rel string) (string, error) {
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == "" {
		return normalizeVirtualPath(root)
	}
	joined := path.Join(root, rel)
	return normalizeVirtualPath(joined)
}

func prefixFor(root string) string {
	if root == "/" {
		return "/"
	}
	return root + "/"
}

func matchesPrefix(p, prefix string) bool {
	if prefix == "/" {
		return true
	}
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

func SyncDirectory(volumeDir, passphraseFile, sourceDir, virtualRoot string, deleteMissing bool) (SyncResult, error) {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return SyncResult{}, err
	}
	virtualRoot, err = normalizeVirtualPath(virtualRoot)
	if err != nil {
		return SyncResult{}, err
	}
	info, err := os.Stat(sourceDir)
	if err != nil {
		return SyncResult{}, err
	}
	if !info.IsDir() {
		return SyncResult{}, fmt.Errorf("%w: répertoire source requis", ErrInvalid)
	}
	unlock, err := v.lock(true)
	if err != nil {
		return SyncResult{}, err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return SyncResult{}, err
	}
	result := SyncResult{}
	if virtualRoot != "/" {
		if _, exists := idx.Entries[virtualRoot]; exists {
			// A file already exists at the sync root path; refuse to mix it with a directory.
			return SyncResult{}, fmt.Errorf("%w: un fichier existe à %s", ErrInvalid, virtualRoot)
		}
	}
	seen := map[string]bool{}
	err = filepath.Walk(sourceDir, func(srcPath string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if srcPath == sourceDir {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(sourceDir, srcPath)
		if err != nil {
			return err
		}
		virtualPath, err := virtualJoin(virtualRoot, rel)
		if err != nil {
			return err
		}
		if virtualPath == "/" {
			return fmt.Errorf("%w: chemin virtuel invalide", ErrInvalid)
		}
		entry, err := v.entryFromFile(virtualPath, srcPath)
		if err != nil {
			return err
		}
		old, existed := idx.Entries[virtualPath]
		idx.Entries[virtualPath] = entry
		seen[virtualPath] = true
		result.Bytes += entry.Size
		if !existed {
			result.Added++
		} else if old.SHA256 != entry.SHA256 || old.Size != entry.Size {
			result.Updated++
		} else {
			result.Unchanged++
		}
		return nil
	})
	if err != nil {
		return SyncResult{}, err
	}
	if deleteMissing {
		for p := range idx.Entries {
			if !matchesPrefix(p, virtualRoot) || seen[p] {
				continue
			}
			delete(idx.Entries, p)
			result.Removed++
		}
	}
	if err := v.saveIndex(idx); err != nil {
		return SyncResult{}, err
	}
	return result, nil
}

func ListEntries(volumeDir, passphraseFile, virtualPath string) ([]Entry, error) {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return nil, err
	}
	virtualPath, err = normalizeVirtualPath(virtualPath)
	if err != nil {
		return nil, err
	}
	unlock, err := v.lock(false)
	if err != nil {
		return nil, err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for p, entry := range idx.Entries {
		if matchesPrefix(p, virtualPath) {
			out = append(out, entry)
		}
	}
	if len(out) == 0 && virtualPath != "/" {
		return nil, ErrNotFound
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func StatEntry(volumeDir, passphraseFile, virtualPath string) (Entry, error) {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return Entry{}, err
	}
	virtualPath, err = normalizeVirtualPath(virtualPath)
	if err != nil {
		return Entry{}, err
	}
	unlock, err := v.lock(false)
	if err != nil {
		return Entry{}, err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return Entry{}, err
	}
	entry, ok := idx.Entries[virtualPath]
	if !ok {
		return Entry{}, ErrNotFound
	}
	return entry, nil
}

func (v *volume) reconstructEntry(entry Entry, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".restore-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	hasher := sha256.New()
	var total int64
	for _, chunkID := range entry.Chunks {
		data, err := v.openChunk(chunkID)
		if err != nil {
			_ = tmp.Close()
			return err
		}
		if _, err := tmp.Write(data); err != nil {
			_ = tmp.Close()
			return err
		}
		_, _ = hasher.Write(data)
		total += int64(len(data))
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if total != entry.Size || hex.EncodeToString(hasher.Sum(nil)) != entry.SHA256 {
		return fmt.Errorf("checksum invalide pour %s", entry.Path)
	}
	return os.Rename(tmpName, dest)
}

func ExportPath(volumeDir, passphraseFile, virtualPath, outputPath string) error {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return err
	}
	virtualPath, err = normalizeVirtualPath(virtualPath)
	if err != nil {
		return err
	}
	unlock, err := v.lock(false)
	if err != nil {
		return err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return err
	}
	if entry, ok := idx.Entries[virtualPath]; ok {
		return v.reconstructEntry(entry, outputPath)
	}
	entries := []Entry{}
	for p, entry := range idx.Entries {
		if virtualPath == "/" || (p != virtualPath && strings.HasPrefix(p, virtualPath+"/")) {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		return ErrNotFound
	}
	if err := os.MkdirAll(outputPath, 0o700); err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	for _, entry := range entries {
		rel := strings.TrimPrefix(entry.Path, "/")
		if virtualPath != "/" {
			rel = strings.TrimPrefix(entry.Path, strings.TrimSuffix(virtualPath, "/")+"/")
		}
		target := filepath.Join(outputPath, filepath.FromSlash(rel))
		cleanRoot := filepath.Clean(outputPath)
		if !strings.HasPrefix(filepath.Clean(target), cleanRoot+string(os.PathSeparator)) {
			return fmt.Errorf("%w: chemin d'export invalide", ErrInvalid)
		}
		if err := v.reconstructEntry(entry, target); err != nil {
			return err
		}
	}
	return nil
}

func RemovePath(volumeDir, passphraseFile, virtualPath string, recursive bool) (int, error) {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return 0, err
	}
	virtualPath, err = normalizeVirtualPath(virtualPath)
	if err != nil {
		return 0, err
	}
	if virtualPath == "/" && !recursive {
		return 0, fmt.Errorf("%w: récursif requis pour la racine", ErrInvalid)
	}
	unlock, err := v.lock(true)
	if err != nil {
		return 0, err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return 0, err
	}
	removed := 0
	if _, ok := idx.Entries[virtualPath]; ok {
		delete(idx.Entries, virtualPath)
		removed = 1
	} else {
		prefix := virtualPath + "/"
		for p := range idx.Entries {
			if virtualPath == "/" || strings.HasPrefix(p, prefix) {
				if !recursive {
					return 0, fmt.Errorf("%w: récursif requis pour un répertoire", ErrInvalid)
				}
				delete(idx.Entries, p)
				removed++
			}
		}
	}
	if removed == 0 {
		return 0, ErrNotFound
	}
	if err := v.saveIndex(idx); err != nil {
		return 0, err
	}
	return removed, nil
}

func countObjectFiles(volumeDir string) (int, error) {
	count := 0
	err := filepath.Walk(filepath.Join(volumeDir, "chunks"), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.IsDir() && !strings.HasPrefix(filepath.Base(path), ".") {
			count++
		}
		return nil
	})
	return count, err
}

func Check(volumeDir, passphraseFile string) (CheckReport, error) {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return CheckReport{}, err
	}
	unlock, err := v.lock(false)
	if err != nil {
		return CheckReport{}, err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return CheckReport{}, err
	}
	report := CheckReport{}
	unique := map[string]bool{}
	for _, entry := range idx.Entries {
		hasher := sha256.New()
		var total int64
		for _, chunkID := range entry.Chunks {
			data, err := v.openChunk(chunkID)
			if err != nil {
				return report, err
			}
			unique[chunkID] = true
			report.Chunks++
			_, _ = hasher.Write(data)
			total += int64(len(data))
		}
		if total != entry.Size || hex.EncodeToString(hasher.Sum(nil)) != entry.SHA256 {
			return report, fmt.Errorf("checksum invalide pour %s", entry.Path)
		}
		report.Files++
		report.Bytes += total
	}
	report.UniqueChunks = len(unique)
	objects, err := countObjectFiles(volumeDir)
	if err != nil {
		return report, err
	}
	report.Objects = objects
	if objects >= len(unique) {
		report.UnreferencedObjects = objects - len(unique)
	}
	report.OK = true
	return report, nil
}

func GC(volumeDir, passphraseFile string) (GCResult, error) {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return GCResult{}, err
	}
	unlock, err := v.lock(true)
	if err != nil {
		return GCResult{}, err
	}
	defer unlock()
	idx, err := v.loadIndex()
	if err != nil {
		return GCResult{}, err
	}
	referenced := map[string]bool{}
	for _, entry := range idx.Entries {
		for _, chunkID := range entry.Chunks {
			referenced[chunkID] = true
		}
	}
	result := GCResult{}
	err = filepath.Walk(filepath.Join(volumeDir, "chunks"), func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info.IsDir() || strings.HasPrefix(filepath.Base(p), ".") {
			return nil
		}
		if referenced[filepath.Base(p)] {
			return nil
		}
		size := info.Size()
		if err := os.Remove(p); err != nil {
			return err
		}
		result.RemovedObjects++
		result.FreedBytes += size
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func RotatePassphrase(volumeDir, passphraseFile, newPassphraseFile string) error {
	v, err := openVolume(volumeDir, passphraseFile)
	if err != nil {
		return err
	}
	newPass, err := readPassphrase(newPassphraseFile)
	if err != nil {
		return err
	}
	unlock, err := v.lock(true)
	if err != nil {
		return err
	}
	defer unlock()
	recipient, err := age.NewScryptRecipient(newPass)
	if err != nil {
		return err
	}
	var sealed bytes.Buffer
	w, err := age.Encrypt(&sealed, recipient)
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(base64.RawStdEncoding.EncodeToString(v.master[:]))); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return atomicWrite(filepath.Join(volumeDir, "key.age"), sealed.Bytes(), 0o600)
}
