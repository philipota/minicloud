package host

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshTestServer is an in-process SSH server that also serves an SFTP
// subsystem. Commands received via "exec" are run through the local shell so
// tests can prove the client never interpolates argv through a shell.
type sshTestServer struct {
	listener net.Listener
	hostKey  ssh.PublicKey

	mu       sync.Mutex
	execCmds []string
}

func startSSHServer(t *testing.T) *sshTestServer {
	t.Helper()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}

	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	srv := &sshTestServer{listener: ln, hostKey: signer.PublicKey()}
	go srv.serve(cfg)
	t.Cleanup(func() { _ = ln.Close() })
	return srv
}

func (s *sshTestServer) serve(cfg *ssh.ServerConfig) {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn, cfg)
	}
}

func (s *sshTestServer) handleConn(conn net.Conn, cfg *ssh.ServerConfig) {
	defer conn.Close()
	_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)

	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported channel type")
			continue
		}
		ch, chReqs, err := newCh.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, chReqs)
	}
}

func (s *sshTestServer) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	for req := range reqs {
		switch req.Type {
		case "exec":
			var payload struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			s.mu.Lock()
			s.execCmds = append(s.execCmds, payload.Command)
			s.mu.Unlock()
			if err := req.Reply(true, nil); err != nil {
				_ = ch.Close()
				return
			}
			go runRemote(ch, payload.Command)
			return
		case "subsystem":
			var payload struct{ Name string }
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			if payload.Name != "sftp" {
				_ = req.Reply(false, nil)
				continue
			}
			if err := req.Reply(true, nil); err != nil {
				_ = ch.Close()
				return
			}
			go serveSFTP(ch)
			return
		default:
			_ = req.Reply(false, nil)
		}
	}
}

func runRemote(ch ssh.Channel, cmd string) {
	c := exec.Command("sh", "-c", cmd)
	out, err := c.CombinedOutput()
	status := uint32(0)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			status = uint32(ee.ExitCode())
		} else {
			status = 127
		}
	}
	_, _ = ch.Write(out)
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
	_ = ch.Close()
}

func serveSFTP(ch ssh.Channel) {
	defer ch.Close()
	server, err := sftp.NewServer(ch)
	if err != nil {
		return
	}
	_ = server.Serve()
}

func (s *sshTestServer) addr() string { return s.listener.Addr().String() }

func (s *sshTestServer) recordedExec() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.execCmds...)
}

// clientKeyPEM returns a throwaway ed25519 private key in OpenSSH PEM form.
func clientKeyPEM(t *testing.T) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatalf("marshal client key: %v", err)
	}
	return string(pem.EncodeToMemory(block))
}

func writeKnownHosts(t *testing.T, path, addr string, key ssh.PublicKey) {
	t.Helper()
	line := knownhosts.Line([]string{addr}, key) + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}
}

func sshConfigFor(t *testing.T, srv *sshTestServer, knownHostsFile string) SSHConfig {
	t.Helper()
	host, portStr, err := net.SplitHostPort(srv.addr())
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return SSHConfig{
		Address:        host,
		Port:           port,
		User:           "root",
		PrivateKey:     clientKeyPEM(t),
		KnownHostsFile: knownHostsFile,
	}
}

func TestSSHRejectsBadKnownHosts(t *testing.T) {
	srv := startSSHServer(t)
	dir := t.TempDir()
	kh := filepath.Join(dir, "known_hosts")

	// Record a *different* key for the host so verification must fail.
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate other key: %v", err)
	}
	otherPub, err := ssh.NewPublicKey(other.Public())
	if err != nil {
		t.Fatalf("new public key: %v", err)
	}
	writeKnownHosts(t, kh, srv.addr(), otherPub)

	_, err = NewSSH(sshConfigFor(t, srv, kh))
	if err == nil {
		t.Fatal("NewSSH() succeeded with mismatched known_hosts, want error")
	}
}

func TestSSHRejectsMissingKnownHosts(t *testing.T) {
	srv := startSSHServer(t)
	dir := t.TempDir()
	kh := filepath.Join(dir, "known_hosts")

	// Empty known_hosts: the host's key is absent, so verification must fail.
	if err := os.WriteFile(kh, nil, 0o600); err != nil {
		t.Fatalf("write empty known_hosts: %v", err)
	}

	_, err := NewSSH(sshConfigFor(t, srv, kh))
	if err == nil {
		t.Fatal("NewSSH() succeeded with missing known_hosts entry, want error")
	}
}

func TestSSHRunUsesArgvWithoutShell(t *testing.T) {
	srv := startSSHServer(t)
	dir := t.TempDir()
	kh := filepath.Join(dir, "known_hosts")
	writeKnownHosts(t, kh, srv.addr(), srv.hostKey)

	tr, err := NewSSH(sshConfigFor(t, srv, kh))
	if err != nil {
		t.Fatalf("NewSSH() error = %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	// An argument that would create a file if a shell re-interpreted it.
	target := filepath.Join(t.TempDir(), "nope")
	arg := "$HOME;touch " + target

	ctx := context.Background()
	out, err := tr.Run(ctx, "printf", "%s|%s", "a b", arg)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got, want := string(out), "a b|"+arg; got != want {
		t.Fatalf("Run() output = %q, want %q", got, want)
	}

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("%s exists after Run(), shell interpolation leaked: %v", target, err)
	}

	cmds := srv.recordedExec()
	if len(cmds) != 1 {
		t.Fatalf("recorded exec commands = %v, want exactly 1", cmds)
	}
	want := "'printf' '%s|%s' 'a b' '" + arg + "'"
	if cmds[0] != want {
		t.Fatalf("exec command = %q, want shell-quoted argv %q", cmds[0], want)
	}
}

func TestSSHWriteFileMode0600(t *testing.T) {
	srv := startSSHServer(t)
	dir := t.TempDir()
	kh := filepath.Join(dir, "known_hosts")
	writeKnownHosts(t, kh, srv.addr(), srv.hostKey)

	tr, err := NewSSH(sshConfigFor(t, srv, kh))
	if err != nil {
		t.Fatalf("NewSSH() error = %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	ctx := context.Background()
	path := filepath.Join(dir, "provider-credentials.json")
	if err := tr.WriteFile(ctx, path, []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() (local) error = %v", err)
	}
	if string(data) != "top-secret" {
		t.Fatalf("file content = %q, want %q", data, "top-secret")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600", perm)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 2 { // known_hosts + provider-credentials.json
		t.Fatalf("directory entries = %v, want exactly known_hosts and provider-credentials.json", entries)
	}
	for _, e := range entries {
		if e.Name() == filepath.Base(path) {
			continue
		}
		if e.Name() != "known_hosts" {
			t.Fatalf("unexpected leftover file %q (temp file not cleaned up?)", e.Name())
		}
	}
}
