package sharedservices

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/pki"
)

func newInternalTLSServer(t *testing.T, handler http.Handler) (baseURL string, bundlePEM []byte, client *http.Client) {
	t.Helper()
	manager, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	issued, err := manager.IssueServerCertificate(nil, []net.IP{net.ParseIP("127.0.0.1")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(issued.FullChainPEM, issued.PrivateKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	bundle, err := manager.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	return srv.URL, bundle, srv.Client()
}

func TestHTTPClientTrustsInternalCAAndRejectsUnknownCA(t *testing.T) {
	baseURL, bundle, _ := newInternalTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/health" {
			t.Errorf("path=%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	// Without CA trust (system roots only), the internal leaf must fail.
	if _, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: baseURL, Client: &http.Client{Transport: http.DefaultTransport}}); err != nil {
		t.Fatalf("construction should succeed: %v", err)
	}
	untrusted, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: baseURL})
	if err != nil {
		t.Fatal(err)
	}
	if err := untrusted.reconcile(context.Background()); err == nil {
		t.Fatal("internal TLS certificate validated without internal CA")
	} else {
		var up *UpstreamError
		if !errors.As(err, &up) || strings.Contains(err.Error(), "x509") {
			t.Fatalf("transport error should be sanitized, got %v", err)
		}
	}
	// CAPEM injection trusts the internal CA.
	withPEM, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: baseURL, CAPEM: bundle})
	if err != nil {
		t.Fatal(err)
	}
	if err := withPEM.reconcile(context.Background()); err != nil {
		t.Fatalf("CAPEM reconcile: %v", err)
	}
	// CAFile injection trusts the internal CA too.
	caFile := t.TempDir() + "/trust-bundle.pem"
	if err := writeTestFile(caFile, bundle); err != nil {
		t.Fatal(err)
	}
	withFile, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: baseURL, CAFile: caFile})
	if err != nil {
		t.Fatal(err)
	}
	if err := withFile.reconcile(context.Background()); err != nil {
		t.Fatalf("CAFile reconcile: %v", err)
	}
	pool, err := InternalCAPool(bundle)
	if err != nil {
		t.Fatal(err)
	}
	withPool, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: baseURL, RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	if err := withPool.reconcile(context.Background()); err != nil {
		t.Fatalf("RootCAs reconcile: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPErrorsNeverLeakResponseBodyOrTransportSecret(t *testing.T) {
	const probeValue = "super-probeValue-token-value"
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusInternalServerError,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"error":"echo ` + probeValue + `"}`)),
			Request:    r,
		}, nil
	})}
	svc, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: "https://backend.internal", Client: client, BearerToken: probeValue})
	if err != nil {
		t.Fatal(err)
	}
	err = svc.doJSON(context.Background(), http.MethodPost, "/accounts/x", map[string]string{"password": probeValue}, nil)
	if err == nil {
		t.Fatal("expected upstream status error")
	}
	if strings.Contains(err.Error(), probeValue) {
		t.Fatalf("error leaked probeValue: %v", err)
	}
	raw, _ := json.Marshal(err)
	if strings.Contains(string(raw), probeValue) {
		t.Fatalf("error JSON leaked probeValue: %s", raw)
	}

	transportClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("dial failed for " + probeValue)
	})}
	svc2, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: "https://backend.internal", Client: transportClient, BearerToken: probeValue})
	if err != nil {
		t.Fatal(err)
	}
	err = svc2.doJSON(context.Background(), http.MethodGet, "/health", nil, nil)
	if err == nil || strings.Contains(err.Error(), probeValue) {
		t.Fatalf("transport error leaked probeValue or missing: %v", err)
	}
}

func TestHTTPRejectsCredentialsInBaseURLAndBuildsBearerHeader(t *testing.T) {
	if _, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: "https://user:pass@backend.internal", Client: http.DefaultClient}); err == nil {
		t.Fatal("credentials in URL should be rejected")
	}
	var gotAuth string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotAuth = r.Header.Get("Authorization")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{}`)),
			Request:    r,
		}, nil
	})}
	svc, err := newHTTPService(ServiceChat, HTTPOptions{BaseURL: "https://backend.internal", Client: client, BearerToken: "admin-token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.doJSON(context.Background(), http.MethodGet, "/health", nil, nil); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer admin-token" {
		t.Fatalf("authorization header=%q", gotAuth)
	}
}
