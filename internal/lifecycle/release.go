package lifecycle

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var versionRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func ArchiveName(version, goos, goarch string) string {
	return fmt.Sprintf("minicloud-%s-%s-%s.tar.gz", version, goos, goarch)
}

func ChecksumsName() string { return "minicloud-SHA256SUMS" }

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// WriteArchive writes a versioned tar.gz plus its SHA256SUMS file.
func WriteArchive(outputDir, version, goos, goarch string, files map[string][]byte) (string, string, error) {
	if !versionRE.MatchString(version) {
		return "", "", errors.New("version invalide")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", "", err
	}
	archivePath := filepath.Join(outputDir, ArchiveName(version, goos, goarch))
	archiveFile, err := os.Create(archivePath)
	if err != nil {
		return "", "", err
	}
	gw := gzip.NewWriter(archiveFile)
	tw := tar.NewWriter(gw)
	names := make([]string, 0, len(files)+1)
	for name := range files {
		names = append(names, name)
	}
	names = append(names, "VERSION")
	sort.Strings(names)
	all := map[string][]byte{"VERSION": []byte(version + "\n")}
	for k, v := range files {
		all[k] = v
	}
	for _, name := range names {
		data := all[name]
		mode := int64(0o644)
		if strings.HasPrefix(name, "bin/") {
			mode = 0o755
		}
		hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: headerTime()}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = archiveFile.Close()
			return "", "", err
		}
		if _, err := tw.Write(data); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = archiveFile.Close()
			return "", "", err
		}
	}
	if err := tw.Close(); err != nil {
		return "", "", err
	}
	if err := gw.Close(); err != nil {
		return "", "", err
	}
	if err := archiveFile.Close(); err != nil {
		return "", "", err
	}
	sum, err := sha256File(archivePath)
	if err != nil {
		return "", "", err
	}
	sumsPath := filepath.Join(outputDir, ChecksumsName())
	entries := map[string]string{}
	if existing, err := os.ReadFile(sumsPath); err == nil {
		for _, line := range strings.Split(string(existing), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 {
				entries[strings.TrimPrefix(fields[1], "*")] = fields[0]
			}
		}
	}
	entries[filepath.Base(archivePath)] = sum
	names = names[:0]
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	var sums strings.Builder
	for _, name := range names {
		sums.WriteString(entries[name] + "  " + name + "\n")
	}
	if err := os.WriteFile(sumsPath, []byte(sums.String()), 0o644); err != nil {
		return "", "", err
	}
	return archivePath, sumsPath, nil
}

func headerTime() (t time.Time) { return time.Unix(0, 0).UTC() }

func ChecksumFor(sumsContent, filename string) (string, error) {
	for _, line := range strings.Split(sumsContent, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == filename {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("checksum absent pour %s", filename)
}

func VerifyChecksum(path, expected string) error {
	actual, err := sha256File(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, strings.TrimSpace(expected)) {
		return fmt.Errorf("checksum invalide pour %s", filepath.Base(path))
	}
	return nil
}

// ExtractArchive extracts a release archive safely and returns its version.
func ExtractArchive(archivePath, dest string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	root, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	version := ""
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		name := filepath.ToSlash(strings.TrimPrefix(hdr.Name, "./"))
		if name == "" || name == "." {
			continue
		}
		if strings.HasPrefix(name, "/") || strings.Contains(name, "..") || hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return "", fmt.Errorf("chemin d'archive interdit: %s", hdr.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		abs, _ := filepath.Abs(target)
		if abs != root && !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
			return "", fmt.Errorf("chemin d'archive interdit: %s", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		data, err := io.ReadAll(io.LimitReader(tr, 512<<20))
		if err != nil {
			return "", err
		}
		mode := os.FileMode(hdr.Mode & 0o777)
		if mode == 0 {
			mode = 0o644
		}
		if strings.HasPrefix(name, "bin/") {
			mode = 0o755
		}
		if err := os.WriteFile(target, data, mode); err != nil {
			return "", err
		}
		if err := os.Chmod(target, mode); err != nil {
			return "", err
		}
		if name == "VERSION" {
			version = strings.TrimSpace(string(data))
		}
	}
	if version == "" {
		return "", errors.New("VERSION absent de l'archive")
	}
	if !versionRE.MatchString(version) {
		return "", errors.New("version invalide dans l'archive")
	}
	for _, required := range []string{"bin/minicloud", "bin/cloudd"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(required))); err != nil {
			return "", fmt.Errorf("binaire requis absent: %s", required)
		}
	}
	return version, nil
}

// BuildRelease builds minicloud, cloudd and the OpenTofu provider and packages them.
func BuildRelease(ctx context.Context, runner Runner, sourceDir, version, goos, goarch, outputDir string) (string, string, error) {
	if !versionRE.MatchString(version) {
		return "", "", errors.New("version invalide")
	}
	if runner == nil {
		runner = OSRunner{}
	}
	if sourceDir == "" {
		var err error
		sourceDir, err = os.Getwd()
		if err != nil {
			return "", "", err
		}
	}
	tmp, err := os.MkdirTemp("", "minicloud-release-*")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmp)
	build := func(workDir, pkg, outName string) ([]byte, error) {
		out := filepath.Join(tmp, outName)
		args := []string{"build", "-ldflags", "-X github.com/philipota/minicloud/internal/version.Version=" + version, "-o", out}
		args = append(args, pkg)
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = workDir
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch)
		if raw, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("go build %s: %v: %s", pkg, err, raw)
		}
		return os.ReadFile(out)
	}
	buildStatic := func(workDir, pkg, outName string) ([]byte, error) {
		out := filepath.Join(tmp, outName)
		args := []string{"build", "-ldflags", "-X github.com/philipota/minicloud/internal/version.Version=" + version, "-o", out, pkg}
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = workDir
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
		if raw, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("go build %s: %v: %s", pkg, err, raw)
		}
		return os.ReadFile(out)
	}
	_ = runner
	files := map[string][]byte{}
	minicloudData, err := build(sourceDir, "./cmd/minicloud", "minicloud")
	if err != nil {
		return "", "", err
	}
	clouddData, err := build(sourceDir, "./cmd/cloudd", "cloudd")
	if err != nil {
		return "", "", err
	}
	msiAgentData, err := buildStatic(sourceDir, "./cmd/msi-agent", "minicloud-msi-agent")
	if err != nil {
		return "", "", err
	}
	tlsProxyData, err := buildStatic(sourceDir, "./cmd/tls-proxy", "minicloud-tls-proxy")
	if err != nil {
		return "", "", err
	}
	providerDir := filepath.Join(sourceDir, "provider-opentofu")
	providerData, err := build(providerDir, ".", "terraform-provider-minicloud")
	if err != nil {
		return "", "", err
	}
	files["bin/minicloud"] = minicloudData
	files["bin/cloudd"] = clouddData
	files["bin/minicloud-msi-agent"] = msiAgentData
	files["bin/minicloud-tls-proxy"] = tlsProxyData
	files["bin/terraform-provider-minicloud"] = providerData
	if readme, err := os.ReadFile(filepath.Join(sourceDir, "README.md")); err == nil {
		files["README.md"] = readme
	}
	return WriteArchive(outputDir, version, goos, goarch, files)
}

// PeekArchiveVersion reads VERSION from a release archive without extracting it.
func PeekArchiveVersion(archivePath string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", errors.New("VERSION absent de l'archive")
		}
		if err != nil {
			return "", err
		}
		if filepath.ToSlash(strings.TrimPrefix(hdr.Name, "./")) != "VERSION" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, 256))
		if err != nil {
			return "", err
		}
		version := strings.TrimSpace(string(data))
		if !versionRE.MatchString(version) {
			return "", errors.New("version invalide dans l'archive")
		}
		return version, nil
	}
}

var _ = exec.Command
