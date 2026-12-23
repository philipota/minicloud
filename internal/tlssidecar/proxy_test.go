package tlssidecar

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/pki"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestProxyTerminatesTLSAndReloadsRotatedCertificate(t *testing.T) {
	// Plain echo target standing in for the application container.
	targetLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer targetLn.Close()
	go func() {
		for {
			c, err := targetLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()
	m, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	req := pki.CertificateRequest{DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ServerAuth: true}
	if _, _, _, err := m.EnsureLeaf("tls-test", req, time.Time{}); err != nil {
		t.Fatal(err)
	}
	leafDir, _ := m.LeafPath("tls-test")
	trustRaw, _ := m.TrustBundlePEM()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(trustRaw) {
		t.Fatal("empty trust bundle")
	}
	listenPort := freePort(t)
	proxy, err := New(Config{
		Listeners: []Listener{{Listen: "127.0.0.1:" + itoa(listenPort), Target: targetLn.Addr().String()}},
		CertFile:  filepath.Join(leafDir, "fullchain.pem"),
		KeyFile:   filepath.Join(leafDir, "key.pem"),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = proxy.Run(ctx) }()
	time.Sleep(50 * time.Millisecond)
	dial := func() (*tls.Conn, error) {
		return tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", "127.0.0.1:"+itoa(listenPort), &tls.Config{ServerName: "localhost", RootCAs: pool, MinVersion: tls.VersionTLS12})
	}
	conn, err := dial()
	if err != nil {
		t.Fatalf("tls dial: %v", err)
	}
	firstSerial := conn.ConnectionState().PeerCertificates[0].SerialNumber.String()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo=%q err=%v", buf, err)
	}
	_ = conn.Close()

	// Force a new certificate into the mounted leaf directory and ensure the
	// next handshake loads it without restarting the sidecar.
	issued, err := m.IssueCertificate(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveLeaf("tls-test", issued); err != nil {
		t.Fatal(err)
	}
	conn2, err := dial()
	if err != nil {
		t.Fatalf("tls dial after rotation: %v", err)
	}
	defer conn2.Close()
	secondSerial := conn2.ConnectionState().PeerCertificates[0].SerialNumber.String()
	if secondSerial == firstSerial {
		t.Fatal("TLS sidecar did not reload the rotated certificate")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
