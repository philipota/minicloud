package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
)

func writeTestBackupArchive(t *testing.T, archivePath, passphrase string, manifest Manifest, entries map[string][]byte) {
	t.Helper()
	out, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := age.Encrypt(out, recipient)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(enc)
	tw := tar.NewWriter(gz)
	writeEntry := func(name string, data []byte) {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range entries {
		writeEntry(name, data)
	}
	manifestRaw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeEntry("manifest.json", manifestRaw)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRejectsManifestPathTraversal(t *testing.T) {
	const passphrase = "correct horse battery staple"
	passFile := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(passFile, []byte(passphrase+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../escape", "../../escape", "/etc/escape", `..\escape`, "resources/res-1/../../escape"} {
		if _, err := safeJoin(t.TempDir(), key); err == nil || !strings.Contains(err.Error(), "chemin interdit") {
			t.Fatalf("safeJoin accepted manifest key %q: %v", key, err)
		}
	}
	archive := filepath.Join(t.TempDir(), "malicious.age")
	writeTestBackupArchive(t, archive, passphrase, Manifest{
		Version: 1,
		Files:   map[string]string{"../escape": strings.Repeat("a", 64)},
	}, map[string][]byte{"safe.txt": []byte("safe")})
	stateDir := filepath.Join(t.TempDir(), "state")
	err := Restore(context.Background(), archive, stateDir, passFile, "")
	if err == nil || !strings.Contains(err.Error(), "chemin interdit") {
		t.Fatalf("manifest ../escape accepted or wrong error: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(stateDir), "escape")); !os.IsNotExist(statErr) {
		t.Fatal("manifest ../escape escaped stateDir")
	}
}
