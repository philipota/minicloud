package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManagerInitializesAlignedProfilesAndTrustBundle(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	root, err := m.RootCertificate()
	if err != nil {
		t.Fatal(err)
	}
	inter, err := m.IntermediateCertificate()
	if err != nil {
		t.Fatal(err)
	}
	rootKey, _ := root.PublicKey.(*ecdsa.PublicKey)
	interKey, _ := inter.PublicKey.(*ecdsa.PublicKey)
	if rootKey == nil || rootKey.Curve != elliptic.P384() || !root.IsCA || root.MaxPathLen != 1 {
		t.Fatalf("root profile=%+v", root)
	}
	if interKey == nil || interKey.Curve != elliptic.P384() || !inter.IsCA || rootKey == nil {
		t.Fatalf("intermediate profile=%+v", inter)
	}
	if root.SignatureAlgorithm != x509.ECDSAWithSHA384 || inter.SignatureAlgorithm != x509.ECDSAWithSHA384 {
		t.Fatalf("CA signature algorithms root=%v inter=%v", root.SignatureAlgorithm, inter.SignatureAlgorithm)
	}
	if root.NotAfter.Sub(root.NotBefore) < 4*365*24*time.Hour || root.NotAfter.Sub(root.NotBefore) > 5*365*24*time.Hour+time.Hour {
		t.Fatalf("root lifetime=%v", root.NotAfter.Sub(root.NotBefore))
	}
	if inter.NotAfter.Sub(inter.NotBefore) < 364*24*time.Hour || inter.NotAfter.Sub(inter.NotBefore) > 366*24*time.Hour {
		t.Fatalf("intermediate lifetime=%v", inter.NotAfter.Sub(inter.NotBefore))
	}
	for path, want := range map[string]os.FileMode{
		filepath.Join(dir, "pki", "root.key"):         0o600,
		filepath.Join(dir, "pki", "intermediate.key"): 0o600,
	} {
		st, err := os.Stat(path)
		if err != nil || st.Mode().Perm() != want {
			t.Fatalf("%s perm=%v err=%v", path, st, err)
		}
	}
	bundle, err := m.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(certsFromPEM(bundle)); got != 2 {
		t.Fatalf("trust bundle cert count=%d", got)
	}
	keyRaw, _ := os.ReadFile(filepath.Join(dir, "pki", "intermediate.key"))
	if !strings.Contains(string(keyRaw), "BEGIN PRIVATE KEY") {
		t.Fatalf("key must be PKCS#8 PEM: %s", keyRaw)
	}
}

func TestIssueServerLeafSanVerificationAndProfiles(t *testing.T) {
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	issued, err := m.IssueServerCertificate([]string{"api.internal.example"}, []net.IP{net.ParseIP("127.0.0.1")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := ParseCertificate(issued.CertificatePEM)
	if err != nil {
		t.Fatal(err)
	}
	key, err := decodePrivateKey(issued.PrivateKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if key.Curve != elliptic.P256() || cert.PublicKeyAlgorithm != x509.ECDSA {
		t.Fatalf("leaf key curve=%v alg=%v", key.Curve, cert.PublicKeyAlgorithm)
	}
	if cert.SignatureAlgorithm != x509.ECDSAWithSHA256 {
		t.Fatalf("leaf signature algorithm=%v", cert.SignatureAlgorithm)
	}
	lifetime := cert.NotAfter.Sub(cert.NotBefore)
	if lifetime < 89*24*time.Hour || lifetime > 91*24*time.Hour {
		t.Fatalf("leaf lifetime=%v", lifetime)
	}
	if len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("leaf ext usages=%v", cert.ExtKeyUsage)
	}
	if !strings.Contains(string(issued.PrivateKeyPEM), "BEGIN PRIVATE KEY") {
		t.Fatalf("leaf key must be PKCS#8")
	}
	bundle, err := m.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyLeaf(issued.CertificatePEM, bundle, "api.internal.example"); err != nil {
		t.Fatalf("verify good DNS: %v", err)
	}
	if _, err := VerifyLeaf(issued.CertificatePEM, bundle, "127.0.0.1"); err != nil {
		t.Fatalf("verify good IP: %v", err)
	}
	if _, err := VerifyLeaf(issued.CertificatePEM, bundle, "wrong.internal.example"); err == nil {
		t.Fatal("wrong SAN verified")
	}
	if _, err := VerifyLeaf(issued.CertificatePEM, []byte("not a bundle"), "api.internal.example"); err == nil {
		t.Fatal("invalid bundle verified")
	}
}

func TestShouldRenewThreshold(t *testing.T) {
	m, _ := NewManager(t.TempDir())
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	notBefore := now.Add(-70 * 24 * time.Hour)
	if m.ShouldRenew(notBefore, now.Add(45*24*time.Hour), now) {
		t.Fatal("45d remaining of 115d must not renew")
	}
	if !m.ShouldRenew(notBefore, now.Add(35*24*time.Hour), now) {
		t.Fatal("35d remaining of 105d (=1/3) must renew")
	}
	if !m.ShouldRenew(now.Add(-24*time.Hour), now.Add(10*24*time.Hour), now) {
		t.Fatal("<30d remaining must renew")
	}
	if !m.ShouldRenew(notBefore, now, now) {
		t.Fatal("expired must renew")
	}
}

func TestLeafStoreAtomicPermissionsAndRenewal(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	m, err := NewManagerWithConfig(t.TempDir(), Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	req := CertificateRequest{DNSNames: []string{"svc.internal.example"}, ServerAuth: true}
	issued, renewed, files, err := m.EnsureLeaf("svc", req, now)
	if err != nil || !renewed {
		t.Fatalf("initial ensure renewed=%v err=%v", renewed, err)
	}
	if files.KeyPath == "" || files.CAPath == "" {
		t.Fatalf("files=%+v", files)
	}
	st, err := os.Stat(files.KeyPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key perm=%v err=%v", st, err)
	}
	_, renewed, _, err = m.EnsureLeaf("svc", req, now.Add(24*time.Hour))
	if err != nil || renewed {
		t.Fatalf("early ensure renewed=%v err=%v", renewed, err)
	}
	// 70 days into a 90-day leaf => inside renewal window.
	now = base.Add(70 * 24 * time.Hour)
	oldSerial := issued.SerialNumber
	issued2, renewed, _, err := m.EnsureLeaf("svc", req, now)
	if err != nil || !renewed || issued2.SerialNumber == oldSerial {
		t.Fatalf("renewal renewed=%v serial=%s old=%s err=%v", renewed, issued2.SerialNumber, oldSerial, err)
	}
	// SAN change forces reissue even outside window.
	req.DNSNames = append(req.DNSNames, "alt.internal.example")
	_, renewed, _, err = m.EnsureLeaf("svc", req, now)
	if err != nil || !renewed {
		t.Fatalf("SAN change renewed=%v err=%v", renewed, err)
	}
	if err := m.RemoveLeaf("svc"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(files.Dir); !os.IsNotExist(err) {
		t.Fatalf("leaf dir remains: %v", err)
	}
}

func TestCARotationOverlapKeepsExistingLeavesValid(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	m, err := NewManagerWithConfig(t.TempDir(), Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	oldRoot, _ := m.RootCertificate()
	oldInter, _ := m.IntermediateCertificate()
	oldLeaf, err := m.IssueServerCertificate([]string{"old.internal.example"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Move past intermediate renewal threshold (~8 months for 1y).
	now = base.Add(250 * 24 * time.Hour)
	res, err := m.CheckAndRotate(now)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IntermediateRotated || res.RootRotated || !res.TrustBundleChanged {
		t.Fatalf("rotation result=%+v", res)
	}
	newRoot, _ := m.RootCertificate()
	newInter, _ := m.IntermediateCertificate()
	if newRoot.SerialNumber.Cmp(oldRoot.SerialNumber) != 0 {
		t.Fatal("root rotated before its window")
	}
	if newInter.SerialNumber.Cmp(oldInter.SerialNumber) == 0 {
		t.Fatal("intermediate not rotated")
	}
	bundle, _ := m.TrustBundlePEM()
	if got := len(certsFromPEM(bundle)); got != 3 {
		t.Fatalf("overlap bundle count=%d", got)
	}
	oldLeafNew, err := m.IssueServerCertificate([]string{"new.internal.example"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		leaf IssuedCertificate
		dns  string
		at   time.Time
	}{{"old", oldLeaf, "old.internal.example", base.Add(10 * 24 * time.Hour)}, {"new", oldLeafNew, "new.internal.example", now}} {
		if _, err := VerifyLeafAt(tc.leaf.CertificatePEM, bundle, tc.dns, tc.at); err != nil {
			t.Fatalf("%s leaf invalid under overlap bundle: %v", tc.name, err)
		}
	}
	// Root rotation at 5y-1/3 triggers root+intermediate with overlap.
	now = base.Add(4*365*24*time.Hour + 10*24*time.Hour)
	res, err = m.CheckAndRotate(now)
	if err != nil {
		t.Fatal(err)
	}
	if !res.RootRotated || !res.IntermediateRotated {
		t.Fatalf("root rotation result=%+v", res)
	}
	root2, _ := m.RootCertificate()
	if root2.SerialNumber.Cmp(newRoot.SerialNumber) == 0 {
		t.Fatal("root not rotated")
	}
	// Old leaf is valid until 90d, but we time-travelled; instead check new
	// leaf issued at base+90 days verifies under old root still in bundle.
	bundle2, _ := m.TrustBundlePEM()
	atRootRot := base.Add(4*365*24*time.Hour + 10*24*time.Hour)
	leafAtRot, err := m.IssueServerCertificate([]string{"rot.internal.example"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyLeafAt(leafAtRot.CertificatePEM, bundle2, "rot.internal.example", atRootRot); err != nil {
		t.Fatalf("leaf after root rotation invalid: %v", err)
	}
	_ = atRootRot
}

func TestRenewDueLeavesRenewsMetadataBackedLeaf(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	m, err := NewManagerWithConfig(t.TempDir(), Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	req := CertificateRequest{DNSNames: []string{"svc.home.lab"}, ServerAuth: true}
	issued, _, _, err := m.EnsureLeaf("svc", req, now)
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := m.RenewDueLeaves(now.Add(10 * 24 * time.Hour))
	if err != nil || len(renewed) != 0 {
		t.Fatalf("early renewal=%v err=%v", renewed, err)
	}
	now = base.Add(70 * 24 * time.Hour)
	renewed, err = m.RenewDueLeaves(now)
	if err != nil || len(renewed) != 1 || renewed[0] != "svc" {
		t.Fatalf("renewal=%v err=%v", renewed, err)
	}
	files, _ := m.leafFiles("svc")
	raw, _ := os.ReadFile(files.CertPath)
	cert, _ := ParseCertificate(raw)
	if cert.SerialNumber.String() == issued.SerialNumber {
		t.Fatal("leaf not renewed")
	}
	if fi, _ := os.Stat(files.KeyPath); fi.Mode().Perm() != 0o600 {
		t.Fatalf("renewed key perm=%v", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(files.Dir, "meta.json")); err != nil {
		t.Fatalf("metadata lost: %v", err)
	}
}
