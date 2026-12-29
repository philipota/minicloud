package ingress

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/pki"
)

func TestInternalDomainRoutesUseInternalCAAndNeverACME(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer upstream.Close()
	target := strings.TrimPrefix(upstream.URL, "http://")
	m, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	s.ConfigureInternalCA(m, []string{"home.lab"})
	fake := &fakeCertManager{}
	s.certs = fake
	if err := s.UpdateRoutes(context.Background(), map[string]string{
		"app.home.lab":   target,
		"public.example": target,
	}); err != nil {
		t.Fatal(err)
	}
	if len(fake.manageCalls) != 1 || len(fake.manageCalls[0]) != 1 || fake.manageCalls[0][0] != "public.example" {
		t.Fatalf("only public route must be sent to ACME: %v", fake.manageCalls)
	}
	s.mu.RLock()
	cert := s.internalCerts["app.home.lab"]
	s.mu.RUnlock()
	if cert == nil || len(cert.Certificate) == 0 {
		t.Fatal("internal route has no certificate")
	}
	bundle, err := m.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	leafPEM := pki.PEMFromCert(cert.Leaf)
	if cert.Leaf == nil {
		parsed, perr := pki.ParseCertificate(cert.Certificate[0])
		if perr != nil {
			t.Fatal(perr)
		}
		leafPEM = pki.PEMFromCert(parsed)
	}
	if _, err := pki.VerifyLeaf(leafPEM, bundle, "app.home.lab"); err != nil {
		t.Fatalf("internal cert verification: %v", err)
	}
	if _, err := pki.VerifyLeaf(leafPEM, bundle, "other.home.lab"); err == nil {
		t.Fatal("certificate verifies wrong host")
	}
	certDir, err := m.LeafPath(internalLeafName("app.home.lab"))
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(certDir, "key.pem")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("internal key perm=%v err=%v", st, err)
	}
	if err := s.UpdateRoutes(context.Background(), map[string]string{"public.example": target}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(certDir); !os.IsNotExist(err) {
		t.Fatalf("removed internal route left cert dir: %v", err)
	}
}

func TestPinnedInternalIngressHostSurvivesRouteSync(t *testing.T) {
	m, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	s.ConfigureInternalCA(m, []string{"home.lab"})
	if err := s.EnsureInternalHost("ingress.home.lab"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRoutes(context.Background(), map[string]string{}); err != nil {
		t.Fatal(err)
	}
	s.mu.RLock()
	cert := s.internalCerts["ingress.home.lab"]
	s.mu.RUnlock()
	if cert == nil {
		t.Fatal("pinned ingress certificate was removed by route sync")
	}
	bundle, _ := m.TrustBundlePEM()
	if _, err := pki.VerifyLeaf(pki.PEMFromCert(cert.Leaf), bundle, "ingress.home.lab"); err != nil {
		t.Fatalf("pinned ingress certificate invalid: %v", err)
	}
	if err := s.EnsureInternalHost("attacker.example"); err == nil {
		t.Fatal("host outside internal domains was pinned")
	}
}

func TestIngressHTTPSUpstreamTrustsInternalCA(t *testing.T) {
	ctx := context.Background()
	m, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	issued, err := m.IssueCertificate(pki.ServerLeafRequest("ingress-upstream", "home.lab"))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(issued.FullChainPEM, issued.PrivateKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	upstream := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("internal-tls-ok"))
		}),
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}},
	}
	go func() { _ = upstream.ServeTLS(ln, "", "") }()
	defer upstream.Close()
	s := New()
	s.ConfigureInternalCA(m, []string{"home.lab"})
	if err := s.UpdateRoutes(ctx, map[string]string{
		"portal.example.test": "https://" + ln.Addr().String(),
	}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://portal.example.test/", nil)
	req.Host = "portal.example.test"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "internal-tls-ok" {
		t.Fatalf("HTTPS upstream through internal CA failed: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestInternalCertsRenewOnScheduleAndCAOverlap(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m, err := pki.NewManagerWithConfig(t.TempDir(), pki.Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer upstream.Close()
	s := New()
	s.ConfigureInternalCA(m, []string{"home.lab"})
	if err := s.AddRoute("svc.home.lab", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	s.mu.RLock()
	serial1 := s.internalCerts["svc.home.lab"].Leaf.SerialNumber
	s.mu.RUnlock()
	if serial1 == nil {
		t.Fatal("leaf not parsed")
	}
	// Still valid and outside renewal window: certificate must be reused.
	now = now.Add(10 * 24 * time.Hour)
	if err := s.RenewInternalCertificates(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.mu.RLock()
	serial2 := s.internalCerts["svc.home.lab"].Leaf.SerialNumber
	s.mu.RUnlock()
	if serial2.Cmp(serial1) != 0 {
		t.Fatal("leaf renewed too early")
	}
	// 70 days into a 90-day leaf: renewal window.
	now = now.Add(60 * 24 * time.Hour)
	if err := s.RenewInternalCertificates(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.mu.RLock()
	cert3 := s.internalCerts["svc.home.lab"]
	s.mu.RUnlock()
	if cert3.Leaf.SerialNumber.Cmp(serial1) == 0 {
		t.Fatal("leaf not renewed inside window")
	}
	bundle, _ := m.TrustBundlePEM()
	leafPEM := pki.PEMFromCert(cert3.Leaf)
	if _, err := pki.VerifyLeafAt(leafPEM, bundle, "svc.home.lab", now); err != nil {
		t.Fatalf("renewed leaf invalid: %v", err)
	}
}

func TestInternalTLSHandshakeSelectsCertificate(t *testing.T) {
	now := time.Now().UTC()
	m, err := pki.NewManagerWithConfig(t.TempDir(), pki.Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer upstream.Close()
	s := New()
	s.ConfigureInternalCA(m, []string{"home.lab"})
	if err := s.AddRoute("svc.home.lab", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	// use handler through a real TLS listener with the same lookup logic via Run
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	done := make(chan error, 1)
	go func() {
		done <- s.Run(ctx, Config{HTTPSAddr: addr, StateDir: t.TempDir(), PKI: m, InternalDomains: []string{"home.lab"}})
	}()
	var resp *http.Response
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: "svc.home.lab", RootCAs: mustPool(t, m)}}}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/", nil)
		req.Host = "svc.home.lab"
		resp, err = client.Do(req)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || resp == nil || resp.StatusCode != 200 {
		t.Fatalf("handshake/https request err=%v resp=%v", err, resp)
	}
	_ = resp.Body.Close()
	tryResp, err := (&http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: "evil.home.lab", RootCAs: mustPool(t, m)}}}).Get("https://" + addr + "/")
	if err == nil {
		_ = tryResp.Body.Close()
		t.Fatal("unknown internal host handshake succeeded")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func mustPool(t *testing.T, m *pki.Manager) *x509.CertPool {
	t.Helper()
	raw, err := m.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		t.Fatal("empty trust bundle")
	}
	return pool
}
