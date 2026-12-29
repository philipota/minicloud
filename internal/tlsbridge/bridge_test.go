package tlsbridge

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/pki"
)

func TestBridgeReoriginatesTLSWithInternalCA(t *testing.T) {
	dir := t.TempDir()
	mgr, err := pki.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Ensure(); err != nil {
		t.Fatal(err)
	}
	issued, err := mgr.IssueServerCertificate([]string{"broker.default.acme.home.lab"}, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := mgr.SaveLeaf("bridge-target", issued)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.LoadX509KeyPair(leaf.FullChainPath, leaf.KeyPath)
	if err != nil {
		t.Fatal(err)
	}
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	serverTLS := tls.NewListener(upstream, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}})
	go func() {
		for {
			c, err := serverTLS.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.WriteString(c, "hello-internal")
			}()
		}
	}()

	bridge, err := New(Config{
		Listen:     "127.0.0.1:0",
		Target:     upstream.Addr().String(),
		ServerName: "broker.default.acme.home.lab",
		CAFile:     mgr.TrustBundlePath(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- bridge.Run(ctx) }()
	select {
	case <-bridge.ready:
	case <-time.After(3 * time.Second):
		t.Fatal("bridge did not start listening")
	}
	conn, err := net.DialTimeout("tcp", bridge.listen.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	raw, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "hello-internal" {
		t.Fatalf("payload=%q", raw)
	}
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("bridge run: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridge did not stop")
	}
}

func TestBridgeRejectsUntrustedTarget(t *testing.T) {
	dir := t.TempDir()
	trusted, _ := pki.NewManager(filepath.Join(dir, "trusted"))
	_ = trusted.Ensure()
	other, _ := pki.NewManager(filepath.Join(dir, "other"))
	_ = other.Ensure()
	issued, _ := other.IssueServerCertificate([]string{"broker.internal"}, nil, time.Hour)
	leaf, _ := other.SaveLeaf("target", issued)
	cert, _ := tls.LoadX509KeyPair(leaf.FullChainPath, leaf.KeyPath)
	upstream, _ := net.Listen("tcp", "127.0.0.1:0")
	defer upstream.Close()
	serverTLS := tls.NewListener(upstream, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}})
	go func() {
		for {
			c, err := serverTLS.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	bridge, err := New(Config{
		Listen:     "127.0.0.1:0",
		Target:     upstream.Addr().String(),
		ServerName: "broker.internal",
		CAFile:     trusted.TrustBundlePath(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go bridge.Run(ctx)
	select {
	case <-bridge.ready:
	case <-time.After(3 * time.Second):
		t.Fatal("bridge did not start")
	}
	conn, err := net.DialTimeout("tcp", bridge.listen.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 1)
	if n, err := conn.Read(buf); err == nil || n != 0 {
		t.Fatalf("untrusted target was relayed: n=%d err=%v", n, err)
	}
}
