package ingress

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/pki"
)

func TestHandleStreamTLSTerminatesPublicAndReoriginatesInternalTLS(t *testing.T) {
	internalPKI, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := internalPKI.Ensure(); err != nil {
		t.Fatal(err)
	}
	targetIssued, err := internalPKI.IssueServerCertificate([]string{"broker.default.acme.home.lab"}, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	targetCert, err := tls.X509KeyPair(targetIssued.FullChainPEM, targetIssued.PrivateKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	targetLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer targetLn.Close()
	targetTLS := tls.NewListener(targetLn, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{targetCert}})
	go func() {
		for {
			conn, err := targetTLS.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()

	publicPKI, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := publicPKI.Ensure(); err != nil {
		t.Fatal(err)
	}
	publicIssued, err := publicPKI.IssueServerCertificate([]string{"mqtt.acme.example"}, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	publicCert, err := tls.X509KeyPair(publicIssued.FullChainPEM, publicIssued.PrivateKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	publicTLS := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{publicCert}}

	s := New()
	s.ConfigureInternalCA(internalPKI, []string{"home.lab"})
	targetPort := targetLn.Addr().(*net.TCPAddr).Port
	if err := s.UpdateStreamRoutes(map[string]StreamRoute{
		"mqtt.acme.example": {Host: "mqtt.acme.example", TargetHost: "127.0.0.1", TargetPort: targetPort, ServerName: "broker.default.acme.home.lab"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateStreamRoutes(map[string]StreamRoute{
		"bad.example": {TargetHost: "203.0.113.10", TargetPort: 443, ServerName: "broker.internal"},
	}); err == nil {
		t.Fatal("non-loopback stream target accepted")
	}
	// The rejected update must not replace the previous table.
	if _, ok := s.streamRoute("mqtt.acme.example"); !ok {
		t.Fatal("valid stream route lost after rejected update")
	}

	serverConn, clientConn := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.handleStreamTLS(ctx, serverConn, publicTLS)
	clientTLS := tls.Client(clientConn, &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: "mqtt.acme.example",
		RootCAs:    mustPool(t, publicPKI),
	})
	defer clientTLS.Close()
	_ = clientTLS.SetDeadline(time.Now().Add(3 * time.Second))
	if err := clientTLS.Handshake(); err != nil {
		t.Fatalf("public TLS handshake: %v", err)
	}
	if _, err := clientTLS.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(clientTLS, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping" {
		t.Fatalf("echo=%q", buf)
	}
}
