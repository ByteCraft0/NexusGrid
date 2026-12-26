package security

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// SecurityMode controls controller transport and authentication enforcement.
type SecurityMode string

const (
	// SecurityModeLoopback permits plaintext gRPC strictly on loopback listeners for local development.
	SecurityModeLoopback SecurityMode = "loopback"

	// SecurityModeMTLS enforces mutual TLS and certificate-based authorization on all RPCs.
	SecurityModeMTLS SecurityMode = "mtls"
)

// TLSConfig holds filesystem paths and verification parameters for mutual TLS.
type TLSConfig struct {
	CAFile     string
	CertFile   string
	KeyFile    string
	ServerName string
}

// IsEmpty reports whether no TLS paths or server name are configured.
func (c TLSConfig) IsEmpty() bool {
	return strings.TrimSpace(c.CAFile) == "" &&
		strings.TrimSpace(c.CertFile) == "" &&
		strings.TrimSpace(c.KeyFile) == "" &&
		strings.TrimSpace(c.ServerName) == ""
}

// HasAnyPath reports whether any TLS credential path is configured.
func (c TLSConfig) HasAnyPath() bool {
	return strings.TrimSpace(c.CAFile) != "" ||
		strings.TrimSpace(c.CertFile) != "" ||
		strings.TrimSpace(c.KeyFile) != ""
}

// ValidateComplete ensures CA, cert, and key paths are all set and readable.
func (c TLSConfig) ValidateComplete() error {
	if strings.TrimSpace(c.CAFile) == "" {
		return errors.New("tls-ca path is required")
	}
	if strings.TrimSpace(c.CertFile) == "" {
		return errors.New("tls-cert path is required")
	}
	if strings.TrimSpace(c.KeyFile) == "" {
		return errors.New("tls-key path is required")
	}
	for _, item := range []struct {
		name string
		path string
	}{
		{"tls-ca", c.CAFile},
		{"tls-cert", c.CertFile},
		{"tls-key", c.KeyFile},
	} {
		info, err := os.Stat(item.path)
		if err != nil {
			return fmt.Errorf("%s file %q: %w", item.name, item.path, err)
		}
		if info.IsDir() {
			return fmt.Errorf("%s path %q is a directory", item.name, item.path)
		}
	}
	return nil
}

// LoadServerTLSConfig loads and validates a mutual TLS server configuration.
// It fails closed on missing files, invalid keypairs, expired certs, missing ServerAuth EKU,
// missing DNS/IP SANs, or client/worker role certificates.
func LoadServerTLSConfig(cfg TLSConfig) (*tls.Config, error) {
	if err := cfg.ValidateComplete(); err != nil {
		return nil, err
	}
	caPool, err := loadCertPool(cfg.CAFile)
	if err != nil {
		return nil, err
	}
	cert, leaf, err := loadKeyPairAndLeaf(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, err
	}
	if err := ValidateServerCert(leaf, caPool); err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    caPool,
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// LoadClientTLSConfig loads and validates a mutual TLS client or worker configuration.
// It verifies the certificate's ClientAuth EKU, URI SAN role, and optional expectedID.
func LoadClientTLSConfig(cfg TLSConfig, expectedRole Role, expectedID string) (*tls.Config, Principal, error) {
	if err := cfg.ValidateComplete(); err != nil {
		return nil, Principal{}, err
	}
	caPool, err := loadCertPool(cfg.CAFile)
	if err != nil {
		return nil, Principal{}, err
	}
	cert, leaf, err := loadKeyPairAndLeaf(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, Principal{}, err
	}
	principal, err := ExtractPrincipalFromCert(leaf)
	if err != nil {
		return nil, Principal{}, fmt.Errorf("invalid %s certificate: %w", expectedRole, err)
	}
	if expectedRole != RoleUnspecified && principal.Role != expectedRole {
		return nil, Principal{}, fmt.Errorf("certificate role %q does not match expected role %q", principal.Role, expectedRole)
	}
	if expectedID != "" && principal.ID != expectedID {
		return nil, Principal{}, fmt.Errorf("certificate identity %q does not match configured ID %q", principal.ID, expectedID)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:       caPool,
		CurrentTime: time.Now().UTC(),
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		return nil, Principal{}, fmt.Errorf("certificate failed CA verification: %w", err)
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caPool,
		ServerName:   strings.TrimSpace(cfg.ServerName),
		MinVersion:   tls.VersionTLS12,
	}
	return tlsCfg, principal, nil
}

// ValidateServerCert verifies that a controller server certificate is valid for ServerAuth,
// chains to caPool, has DNS or IP SANs, and does not masquerade as a client or worker cert.
func ValidateServerCert(leaf *x509.Certificate, caPool *x509.CertPool) error {
	if leaf == nil {
		return errors.New("server certificate is nil")
	}
	if leaf.IsCA {
		return errors.New("CA certificate cannot be used as controller server certificate")
	}
	now := time.Now().UTC()
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return errors.New("server certificate is outside its validity window")
	}
	if !hasEKU(leaf, x509.ExtKeyUsageServerAuth) {
		return errors.New("server certificate lacks ServerAuth extended key usage")
	}
	if hasEKU(leaf, x509.ExtKeyUsageClientAuth) {
		return errors.New("server certificate must not carry ClientAuth extended key usage")
	}
	if len(leaf.DNSNames) == 0 && len(leaf.IPAddresses) == 0 {
		return errors.New("server certificate must include at least one DNS or IP SAN")
	}
	for _, uri := range leaf.URIs {
		role, _, err := ParseIdentityURI(uri.String())
		if err == nil && (role == RoleClient || role == RoleWorker) {
			return fmt.Errorf("server certificate must not carry %s identity URI", role)
		}
	}
	if caPool != nil {
		if _, err := leaf.Verify(x509.VerifyOptions{
			Roots:       caPool,
			CurrentTime: now,
			KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}); err != nil {
			return fmt.Errorf("server certificate failed CA verification: %w", err)
		}
	}
	return nil
}

func loadCertPool(caPath string) (*x509.CertPool, error) {
	raw, err := os.ReadFile(caPath)
	if err != nil {
		return nil, fmt.Errorf("read CA bundle %q: %w", caPath, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		return nil, fmt.Errorf("CA bundle %q contains no valid PEM certificates", caPath)
	}
	return pool, nil
}

func loadKeyPairAndLeaf(certPath, keyPath string) (tls.Certificate, *x509.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("load TLS keypair: %w", err)
	}
	if len(cert.Certificate) == 0 {
		return tls.Certificate{}, nil, errors.New("TLS certificate chain is empty")
	}
	leaf := cert.Leaf
	if leaf == nil {
		leaf, err = x509.ParseCertificate(cert.Certificate[0])
		if err != nil {
			return tls.Certificate{}, nil, fmt.Errorf("parse leaf certificate: %w", err)
		}
		cert.Leaf = leaf
	}
	return cert, leaf, nil
}
