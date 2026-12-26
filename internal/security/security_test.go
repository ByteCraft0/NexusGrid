package security

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseIdentityURI(t *testing.T) {
	tests := []struct {
		name    string
		uri     string
		role    Role
		id      string
		wantErr bool
	}{
		{name: "valid client", uri: "nexusgrid://client/alice", role: RoleClient, id: "alice"},
		{name: "valid worker", uri: "nexusgrid://worker/worker-01.lan", role: RoleWorker, id: "worker-01.lan"},
		{name: "valid controller", uri: "nexusgrid://controller/ctrl-1", role: RoleController, id: "ctrl-1"},
		{name: "wrong scheme", uri: "spiffe://client/alice", wantErr: true},
		{name: "unknown role", uri: "nexusgrid://admin/root", wantErr: true},
		{name: "missing id", uri: "nexusgrid://client/", wantErr: true},
		{name: "nested path", uri: "nexusgrid://client/a/b", wantErr: true},
		{name: "query rejected", uri: "nexusgrid://client/alice?x=1", wantErr: true},
		{name: "port rejected", uri: "nexusgrid://client:80/alice", wantErr: true},
		{name: "userinfo rejected", uri: "nexusgrid://u@client/alice", wantErr: true},
		{name: "uppercase scheme rejected", uri: "NEXUSGRID://client/alice", wantErr: true},
		{name: "percent encoded id rejected", uri: "nexusgrid://client/alic%65", wantErr: true},
		{name: "empty fragment rejected", uri: "nexusgrid://client/alice#", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			role, id, err := ParseIdentityURI(tc.uri)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.uri)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.uri, err)
			}
			if role != tc.role || id != tc.id {
				t.Fatalf("got (%q, %q), want (%q, %q)", role, id, tc.role, tc.id)
			}
		})
	}
}

func TestPKIAndTLSLoading(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, err := InitCA(dir, 30, false)
	if err != nil {
		t.Fatalf("InitCA: %v", err)
	}
	// Refuses overwrite without force.
	if _, _, err := InitCA(dir, 30, false); err == nil {
		t.Fatal("expected InitCA to refuse overwrite without force")
	}

	ctrlCert, ctrlKey, err := IssueControllerCert(caCert, caKey, dir, "ctrl", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, 30, false)
	if err != nil {
		t.Fatalf("IssueControllerCert: %v", err)
	}
	wrkCert, wrkKey, err := IssueWorkerCert(caCert, caKey, dir, "worker-a", 30, false)
	if err != nil {
		t.Fatalf("IssueWorkerCert: %v", err)
	}
	cliCert, cliKey, err := IssueClientCert(caCert, caKey, dir, "alice", 30, false)
	if err != nil {
		t.Fatalf("IssueClientCert: %v", err)
	}

	if _, err := LoadServerTLSConfig(TLSConfig{CAFile: caCert, CertFile: ctrlCert, KeyFile: ctrlKey}); err != nil {
		t.Fatalf("LoadServerTLSConfig: %v", err)
	}
	// Rejects using client cert as server cert.
	if _, err := LoadServerTLSConfig(TLSConfig{CAFile: caCert, CertFile: cliCert, KeyFile: cliKey}); err == nil {
		t.Fatal("expected LoadServerTLSConfig to reject client cert")
	}

	_, wrkPrincipal, err := LoadClientTLSConfig(TLSConfig{CAFile: caCert, CertFile: wrkCert, KeyFile: wrkKey}, RoleWorker, "worker-a")
	if err != nil {
		t.Fatalf("LoadClientTLSConfig(worker): %v", err)
	}
	if wrkPrincipal.Subject != "worker:worker-a" {
		t.Fatalf("unexpected worker principal: %+v", wrkPrincipal)
	}

	// Rejects worker ID mismatch.
	if _, _, err := LoadClientTLSConfig(TLSConfig{CAFile: caCert, CertFile: wrkCert, KeyFile: wrkKey}, RoleWorker, "worker-b"); err == nil {
		t.Fatal("expected LoadClientTLSConfig to reject mismatched worker ID")
	}
	// Rejects wrong role.
	if _, _, err := LoadClientTLSConfig(TLSConfig{CAFile: caCert, CertFile: cliCert, KeyFile: cliKey}, RoleWorker, ""); err == nil {
		t.Fatal("expected LoadClientTLSConfig to reject client cert for worker role")
	}
	// Rejects server cert as client cert.
	if _, _, err := LoadClientTLSConfig(TLSConfig{CAFile: caCert, CertFile: ctrlCert, KeyFile: ctrlKey}, RoleClient, ""); err == nil {
		t.Fatal("expected LoadClientTLSConfig to reject server cert for client role")
	}

	info, err := InspectCert(filepath.Join(dir, "worker-a.crt"))
	if err != nil {
		t.Fatalf("InspectCert: %v", err)
	}
	if info.DerivedPrincipal == nil || info.DerivedPrincipal.Subject != "worker:worker-a" {
		t.Fatalf("InspectCert derived principal mismatch: %+v", info.DerivedPrincipal)
	}
}

func TestExtractPrincipalFromCert_RejectsAmbiguousAndExpired(t *testing.T) {
	u1, _ := url.Parse("nexusgrid://client/alice")
	u2, _ := url.Parse("nexusgrid://worker/bob")
	now := time.Now().UTC()

	// Multiple URIs must be rejected.
	cert := &x509.Certificate{
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:        []*url.URL{u1, u2},
	}
	if _, err := ExtractPrincipalFromCert(cert); err == nil {
		t.Fatal("expected error for multiple URI SANs")
	}

	// Expired cert must be rejected.
	cert.URIs = []*url.URL{u1}
	cert.NotAfter = now.Add(-time.Minute)
	if _, err := ExtractPrincipalFromCert(cert); err == nil {
		t.Fatal("expected error for expired certificate")
	}

	// Both ServerAuth and ClientAuth must be rejected.
	cert.NotAfter = now.Add(time.Hour)
	cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}
	if _, err := ExtractPrincipalFromCert(cert); err == nil {
		t.Fatal("expected error for dual-purpose ServerAuth+ClientAuth cert")
	}

	// CA certificate must not be accepted as ordinary participant identity or server cert.
	caAsParticipant := &x509.Certificate{
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:                  []*url.URL{u1},
	}
	if _, err := ExtractPrincipalFromCert(caAsParticipant); err == nil {
		t.Fatal("expected error for CA certificate used as participant identity")
	}
	caAsServer := &x509.Certificate{
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              []string{"localhost"},
	}
	if err := ValidateServerCert(caAsServer, nil); err == nil {
		t.Fatal("expected error for CA certificate used as controller server cert")
	}
}

func TestLeafKeyCannotIssueTrustedParticipantCert(t *testing.T) {
	dir := t.TempDir()
	caCertPath, caKeyPath, err := InitCA(dir, 30, false)
	if err != nil {
		t.Fatalf("InitCA: %v", err)
	}
	wrkCertPath, wrkKeyPath, err := IssueWorkerCert(caCertPath, caKeyPath, dir, "worker-a", 30, false)
	if err != nil {
		t.Fatalf("IssueWorkerCert: %v", err)
	}

	// IssueWorkerCert refuses to sign with a non-CA leaf cert.
	if _, _, err := IssueClientCert(wrkCertPath, wrkKeyPath, dir, "forged-client", 30, false); err == nil {
		t.Fatal("expected IssueClientCert to reject non-CA signing certificate")
	}

	// Even if a forged leaf certificate is manually signed by worker-a's key, CA verification must reject it.
	caPool, err := loadCertPool(caCertPath)
	if err != nil {
		t.Fatalf("loadCertPool: %v", err)
	}
	wrkCert, err := os.ReadFile(wrkCertPath)
	if err != nil {
		t.Fatalf("ReadFile wrkCert: %v", err)
	}
	wrkBlock, _ := pem.Decode(wrkCert)
	wrkParsed, err := x509.ParseCertificate(wrkBlock.Bytes)
	if err != nil {
		t.Fatalf("ParseCertificate wrkCert: %v", err)
	}
	wrkKeyPEM, err := os.ReadFile(wrkKeyPath)
	if err != nil {
		t.Fatalf("ReadFile wrkKey: %v", err)
	}
	wrkKeyBlock, _ := pem.Decode(wrkKeyPEM)
	wrkKeyAny, err := x509.ParsePKCS8PrivateKey(wrkKeyBlock.Bytes)
	if err != nil {
		t.Fatalf("ParsePKCS8PrivateKey: %v", err)
	}
	wrkPriv := wrkKeyAny.(*ecdsa.PrivateKey)

	forgedPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	u, _ := url.Parse("nexusgrid://client/forged")
	now := time.Now().UTC()
	forgedTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(9999),
		Subject:               pkix.Name{CommonName: "forged"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		URIs:                  []*url.URL{u},
	}
	forgedDER, err := x509.CreateCertificate(rand.Reader, forgedTmpl, wrkParsed, &forgedPriv.PublicKey, wrkPriv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	forgedCert, err := x509.ParseCertificate(forgedDER)
	if err != nil {
		t.Fatalf("ParseCertificate forged: %v", err)
	}
	if _, err := forgedCert.Verify(x509.VerifyOptions{
		Roots:         caPool,
		Intermediates: func() *x509.CertPool { p := x509.NewCertPool(); p.AddCert(wrkParsed); return p }(),
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err == nil {
		t.Fatal("expected forged certificate signed by worker leaf key to fail CA verification")
	}
}
