package security

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

const (
	// DefaultCAValidityDays is the default lifetime for a development CA certificate.
	DefaultCAValidityDays = 365

	// DefaultLeafValidityDays is the default lifetime for development leaf certificates.
	DefaultLeafValidityDays = 90
)

// CertInfo summarizes non-secret metadata of an X.509 certificate for inspection.
type CertInfo struct {
	Subject          string
	Issuer           string
	SerialNumber     string
	NotBefore        time.Time
	NotAfter         time.Time
	IsCA             bool
	ExtKeyUsages     []string
	DNSNames         []string
	IPAddresses      []string
	URIs             []string
	DerivedPrincipal *Principal
}

// InitCA creates a new development ECDSA P-256 Certificate Authority in outDir.
// It refuses to overwrite existing CA files unless force is true.
func InitCA(outDir string, validityDays int, force bool) (string, string, error) {
	if validityDays <= 0 {
		validityDays = DefaultCAValidityDays
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", "", fmt.Errorf("create output directory: %w", err)
	}
	certPath := filepath.Join(outDir, "ca.crt")
	keyPath := filepath.Join(outDir, "ca.key")
	if !force {
		if fileExists(certPath) || fileExists(keyPath) {
			return "", "", fmt.Errorf("CA already exists in %s (pass --force to overwrite)", outDir)
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate CA key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return "", "", err
	}
	now := time.Now().UTC().Add(-1 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "NexusGrid Development CA",
			Organization: []string{"NexusGrid"},
		},
		NotBefore:             now,
		NotAfter:              now.Add(time.Duration(validityDays) * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", fmt.Errorf("sign CA certificate: %w", err)
	}
	if err := writeCertAndKey(certPath, keyPath, der, priv); err != nil {
		return "", "", err
	}
	return certPath, keyPath, nil
}

// IssueControllerCert issues a controller server certificate with ServerAuth EKU and DNS/IP SANs.
func IssueControllerCert(caCertPath, caKeyPath, outDir, name string, dnsNames []string, ipAddrs []net.IP, validityDays int, force bool) (string, string, error) {
	if name == "" {
		name = "controller"
	}
	if err := ValidatePrincipalID(name); err != nil {
		return "", "", err
	}
	if len(dnsNames) == 0 && len(ipAddrs) == 0 {
		return "", "", errors.New("controller certificate requires at least one DNS or IP SAN")
	}
	uriStr, err := FormatIdentityURI(RoleController, name)
	if err != nil {
		return "", "", err
	}
	uri, _ := url.Parse(uriStr)

	certPath := filepath.Join(outDir, name+".crt")
	keyPath := filepath.Join(outDir, name+".key")
	return issueLeafCert(caCertPath, caKeyPath, certPath, keyPath, leafSpec{
		CommonName:   "nexusgrid-controller-" + name,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ipAddrs,
		URIs:         []*url.URL{uri},
		ValidityDays: validityDays,
		Force:        force,
	})
}

// IssueWorkerCert issues a worker client-auth certificate bound to nexusgrid://worker/<workerID>.
func IssueWorkerCert(caCertPath, caKeyPath, outDir, workerID string, validityDays int, force bool) (string, string, error) {
	uriStr, err := FormatIdentityURI(RoleWorker, workerID)
	if err != nil {
		return "", "", err
	}
	uri, _ := url.Parse(uriStr)
	certPath := filepath.Join(outDir, workerID+".crt")
	keyPath := filepath.Join(outDir, workerID+".key")
	return issueLeafCert(caCertPath, caKeyPath, certPath, keyPath, leafSpec{
		CommonName:   "nexusgrid-worker-" + workerID,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{uri},
		ValidityDays: validityDays,
		Force:        force,
	})
}

// IssueClientCert issues a client client-auth certificate bound to nexusgrid://client/<clientID>.
func IssueClientCert(caCertPath, caKeyPath, outDir, clientID string, validityDays int, force bool) (string, string, error) {
	uriStr, err := FormatIdentityURI(RoleClient, clientID)
	if err != nil {
		return "", "", err
	}
	uri, _ := url.Parse(uriStr)
	certPath := filepath.Join(outDir, clientID+".crt")
	keyPath := filepath.Join(outDir, clientID+".key")
	return issueLeafCert(caCertPath, caKeyPath, certPath, keyPath, leafSpec{
		CommonName:   "nexusgrid-client-" + clientID,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{uri},
		ValidityDays: validityDays,
		Force:        force,
	})
}

// IssueObserverCert issues a read-only observer client-auth certificate bound to nexusgrid://observer/<observerID>.
func IssueObserverCert(caCertPath, caKeyPath, outDir, observerID string, validityDays int, force bool) (string, string, error) {
	uriStr, err := FormatIdentityURI(RoleObserver, observerID)
	if err != nil {
		return "", "", err
	}
	uri, _ := url.Parse(uriStr)
	certPath := filepath.Join(outDir, observerID+".crt")
	keyPath := filepath.Join(outDir, observerID+".key")
	return issueLeafCert(caCertPath, caKeyPath, certPath, keyPath, leafSpec{
		CommonName:   "nexusgrid-observer-" + observerID,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{uri},
		ValidityDays: validityDays,
		Force:        force,
	})
}

// InspectCert parses a PEM certificate and returns its non-secret metadata.
func InspectCert(certPath string) (CertInfo, error) {
	raw, err := os.ReadFile(certPath)
	if err != nil {
		return CertInfo{}, fmt.Errorf("read certificate %q: %w", certPath, err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return CertInfo{}, fmt.Errorf("file %q does not contain a PEM certificate", certPath)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return CertInfo{}, fmt.Errorf("parse certificate %q: %w", certPath, err)
	}
	info := CertInfo{
		Subject:      cert.Subject.String(),
		Issuer:       cert.Issuer.String(),
		SerialNumber: cert.SerialNumber.Text(16),
		NotBefore:    cert.NotBefore.UTC(),
		NotAfter:     cert.NotAfter.UTC(),
		IsCA:         cert.IsCA,
		DNSNames:     append([]string(nil), cert.DNSNames...),
	}
	for _, ip := range cert.IPAddresses {
		info.IPAddresses = append(info.IPAddresses, ip.String())
	}
	for _, u := range cert.URIs {
		info.URIs = append(info.URIs, u.String())
	}
	for _, eku := range cert.ExtKeyUsage {
		switch eku {
		case x509.ExtKeyUsageServerAuth:
			info.ExtKeyUsages = append(info.ExtKeyUsages, "ServerAuth")
		case x509.ExtKeyUsageClientAuth:
			info.ExtKeyUsages = append(info.ExtKeyUsages, "ClientAuth")
		default:
			info.ExtKeyUsages = append(info.ExtKeyUsages, fmt.Sprintf("EKU(%d)", eku))
		}
	}
	if p, err := ExtractPrincipalFromCert(cert); err == nil {
		info.DerivedPrincipal = &p
	}
	return info, nil
}

type leafSpec struct {
	CommonName   string
	ExtKeyUsage  []x509.ExtKeyUsage
	DNSNames     []string
	IPAddresses  []net.IP
	URIs         []*url.URL
	ValidityDays int
	Force        bool
}

func issueLeafCert(caCertPath, caKeyPath, certPath, keyPath string, spec leafSpec) (string, string, error) {
	if spec.ValidityDays <= 0 {
		spec.ValidityDays = DefaultLeafValidityDays
	}
	if err := os.MkdirAll(filepath.Dir(certPath), 0o755); err != nil {
		return "", "", fmt.Errorf("create output directory: %w", err)
	}
	if !spec.Force {
		if fileExists(certPath) || fileExists(keyPath) {
			return "", "", fmt.Errorf("certificate already exists at %s (pass --force to overwrite)", certPath)
		}
	}

	caCert, caKey, err := loadCA(caCertPath, caKeyPath)
	if err != nil {
		return "", "", err
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate leaf key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return "", "", err
	}
	now := time.Now().UTC().Add(-1 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   spec.CommonName,
			Organization: []string{"NexusGrid"},
		},
		NotBefore:             now,
		NotAfter:              now.Add(time.Duration(spec.ValidityDays) * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           spec.ExtKeyUsage,
		BasicConstraintsValid: true,
		IsCA:                  false,
		DNSNames:              spec.DNSNames,
		IPAddresses:           spec.IPAddresses,
		URIs:                  spec.URIs,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &priv.PublicKey, caKey)
	if err != nil {
		return "", "", fmt.Errorf("sign leaf certificate: %w", err)
	}
	if err := writeCertAndKey(certPath, keyPath, der, priv); err != nil {
		return "", "", err
	}
	return certPath, keyPath, nil
}

func loadCA(certPath, keyPath string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certRaw, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read CA certificate %q: %w", certPath, err)
	}
	certBlock, _ := pem.Decode(certRaw)
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		return nil, nil, fmt.Errorf("CA certificate %q is not valid PEM", certPath)
	}
	caCert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse CA certificate: %w", err)
	}
	if !caCert.IsCA {
		return nil, nil, errors.New("signing certificate is not a CA")
	}

	keyRaw, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read CA key %q: %w", keyPath, err)
	}
	keyBlock, _ := pem.Decode(keyRaw)
	if keyBlock == nil {
		return nil, nil, fmt.Errorf("CA key %q is not valid PEM", keyPath)
	}
	parsedKey, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		ecKey, ecErr := x509.ParseECPrivateKey(keyBlock.Bytes)
		if ecErr != nil {
			return nil, nil, fmt.Errorf("parse CA private key: %w", err)
		}
		return caCert, ecKey, nil
	}
	ecKey, ok := parsedKey.(*ecdsa.PrivateKey)
	if !ok {
		return nil, nil, errors.New("CA private key must be ECDSA")
	}
	return caCert, ecKey, nil
}

func writeCertAndKey(certPath, keyPath string, certDER []byte, priv *ecdsa.PrivateKey) error {
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return fmt.Errorf("write certificate %q: %w", certPath, err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return fmt.Errorf("marshal private key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return fmt.Errorf("write private key %q: %w", keyPath, err)
	}
	return nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, fmt.Errorf("generate serial number: %w", err)
	}
	return serial, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
