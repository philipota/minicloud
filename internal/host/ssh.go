package host

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// SSHConfig configures the strict SSH host transport.
//
// PrivateKey holds the raw private key material (sensitive, optional). At
// most one of PrivateKey and PrivateKeyFile is used; when neither is set the
// transport falls back to the SSH agent at SSH_AUTH_SOCK.
type SSHConfig struct {
	Address        string
	Port           int // default 22
	User           string
	PrivateKeyFile string
	PrivateKey     string // sensitive, optional
	KnownHostsFile string
	Timeout        time.Duration
}

// SSH implements Transport over a strict SSH connection with SFTP file
// operations. Host key verification is never disabled.
type SSH struct {
	client *ssh.Client
}

var _ Transport = (*SSH)(nil)

// NewSSH validates cfg, then dials the host with strict known_hosts
// verification. It returns an error on any config problem, unknown or
// mismatched host key, or connection failure, before any operation can run.
func NewSSH(cfg SSHConfig) (*SSH, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("host: ssh address is required")
	}
	if strings.TrimSpace(cfg.User) == "" {
		return nil, errors.New("host: ssh user is required")
	}

	port := cfg.Port
	if port == 0 {
		port = 22
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("host: ssh port %d out of range", cfg.Port)
	}

	if strings.TrimSpace(cfg.KnownHostsFile) == "" {
		return nil, errors.New("host: ssh known_hosts file is required")
	}

	auth, err := sshAuth(cfg)
	if err != nil {
		return nil, err
	}

	hostKeyCallback, err := knownhosts.New(cfg.KnownHostsFile)
	if err != nil {
		return nil, fmt.Errorf("host: load known_hosts %s: %w", cfg.KnownHostsFile, err)
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	addr := net.JoinHostPort(cfg.Address, strconv.Itoa(port))
	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            auth,
		HostKeyCallback: hostKeyCallback,
		Timeout:         timeout,
	})
	if err != nil {
		return nil, fmt.Errorf("host: ssh dial %s: %w", addr, err)
	}

	return &SSH{client: client}, nil
}

func sshAuth(cfg SSHConfig) ([]ssh.AuthMethod, error) {
	switch {
	case cfg.PrivateKey != "":
		signer, err := ssh.ParsePrivateKey([]byte(cfg.PrivateKey))
		if err != nil {
			return nil, fmt.Errorf("host: parse private key: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	case cfg.PrivateKeyFile != "":
		key, err := os.ReadFile(cfg.PrivateKeyFile)
		if err != nil {
			return nil, fmt.Errorf("host: read private key file: %w", err)
		}
		signer, err := ssh.ParsePrivateKey(key)
		if err != nil {
			return nil, fmt.Errorf("host: parse private key file: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	default:
		return sshAgentAuth()
	}
}

func sshAgentAuth() ([]ssh.AuthMethod, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, errors.New("host: no ssh auth configured (private_key, private_key_file, or SSH_AUTH_SOCK agent)")
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		return nil, fmt.Errorf("host: dial ssh agent: %w", err)
	}
	ag := agent.NewClient(conn)
	return []ssh.AuthMethod{ssh.PublicKeysCallback(ag.Signers)}, nil
}

func (s *SSH) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	session, err := s.client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("host: ssh new session: %w", err)
	}
	defer session.Close()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = session.Close()
		case <-done:
		}
	}()

	cmd := buildCommand(name, args)
	out, err := session.CombinedOutput(cmd)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return out, ctxErr
	}
	if err != nil {
		return out, fmt.Errorf("host: ssh run %s: %w", name, err)
	}
	return out, nil
}

// buildCommand joins an argv into a single remote command string with each
// element POSIX-shell quoted, so the remote shell never re-interprets
// metacharacters inside an argument.
func buildCommand(name string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellQuote(name))
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (s *SSH) sftp() (*sftp.Client, error) {
	client, err := sftp.NewClient(s.client)
	if err != nil {
		return nil, fmt.Errorf("host: sftp dial: %w", err)
	}
	return client, nil
}

func (s *SSH) ReadFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client, err := s.sftp()
	if err != nil {
		return nil, err
	}
	defer client.Close()

	f, err := client.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}

func (s *SSH) WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := s.sftp()
	if err != nil {
		return err
	}
	defer client.Close()

	dir := filepath.Dir(path)
	tmp := filepath.Join(dir, "."+filepath.Base(path)+".tmp-"+randomSuffix())

	f, err := client.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}

	cleanup := func() {
		_ = f.Close()
		_ = client.Remove(tmp)
	}

	if _, err := f.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp file for %s: %w", path, err)
	}
	if err := f.Chmod(mode); err != nil {
		cleanup()
		return fmt.Errorf("chmod temp file for %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = client.Remove(tmp)
		return fmt.Errorf("close temp file for %s: %w", path, err)
	}
	if err := client.PosixRename(tmp, path); err != nil {
		_ = client.Remove(tmp)
		return fmt.Errorf("rename temp file to %s: %w", path, err)
	}
	return nil
}

func (s *SSH) Remove(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := s.sftp()
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.Remove(path); err != nil {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}

func (s *SSH) RemoveAll(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := s.sftp()
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.RemoveAll(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("remove all %s: %w", path, err)
	}
	return nil
}

func (s *SSH) MkdirAll(ctx context.Context, path string, mode fs.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := s.sftp()
	if err != nil {
		return err
	}
	defer client.Close()

	// SFTP MkdirAll applies 0755 to newly created directories; the requested
	// mode is honored as a best effort on the leaf directory only.
	if err := client.MkdirAll(path); err != nil {
		return fmt.Errorf("mkdir all %s: %w", path, err)
	}
	if err := client.Chmod(path, mode); err != nil {
		return fmt.Errorf("chmod %s: %w", path, err)
	}
	return nil
}

func (s *SSH) Readlink(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	client, err := s.sftp()
	if err != nil {
		return "", err
	}
	defer client.Close()

	target, err := client.ReadLink(path)
	if err != nil {
		return "", fmt.Errorf("readlink %s: %w", path, err)
	}
	return target, nil
}

func (s *SSH) Symlink(ctx context.Context, target, link string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := s.sftp()
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.Symlink(target, link); err != nil {
		return fmt.Errorf("symlink %s -> %s: %w", link, target, err)
	}
	return nil
}

func (s *SSH) Rename(ctx context.Context, oldPath, newPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := s.sftp()
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.PosixRename(oldPath, newPath); err != nil {
		return fmt.Errorf("rename %s to %s: %w", oldPath, newPath, err)
	}
	return nil
}

func (s *SSH) Exists(ctx context.Context, path string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	client, err := s.sftp()
	if err != nil {
		return false, err
	}
	defer client.Close()

	_, err = client.Lstat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, fmt.Errorf("stat %s: %w", path, err)
}

func (s *SSH) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.client.Dial(network, address)
}

func (s *SSH) Close() error {
	return s.client.Close()
}

func randomSuffix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}
