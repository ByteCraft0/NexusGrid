// Package security provides mutual TLS transport configuration, certificate-derived
// principal authentication, and development PKI provisioning for NexusGrid.
package security

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
)

// Role identifies the authenticated role of a NexusGrid participant.
type Role string

const (
	RoleUnspecified Role = ""
	RoleController  Role = "controller"
	RoleWorker      Role = "worker"
	RoleClient      Role = "client"
	RoleObserver    Role = "observer"
)

const (
	// IdentityURIScheme is the required URI SAN scheme for NexusGrid certificates.
	IdentityURIScheme = "nexusgrid"

	// AuthMethodMTLS indicates a principal authenticated via verified mutual TLS.
	AuthMethodMTLS = "mtls"

	// AuthMethodLoopback indicates a synthetic principal on an explicitly trusted loopback listener.
	AuthMethodLoopback = "loopback"

	// LoopbackClientSubject is the owner_id used for jobs submitted in trusted loopback mode.
	LoopbackClientSubject = "loopback:client"

	// LoopbackWorkerSubject is the principal_id used for workers in trusted loopback mode.
	LoopbackWorkerSubject = "loopback:worker"

	// LoopbackObserverSubject is the subject used for read-only observers in trusted loopback mode.
	LoopbackObserverSubject = "loopback:observer"
)

var (
	// ErrUnauthenticated is returned when peer authentication is missing or invalid.
	ErrUnauthenticated = errors.New("unauthenticated peer")

	// ErrInvalidCertificateIdentity is returned when a certificate lacks a valid NexusGrid identity.
	ErrInvalidCertificateIdentity = errors.New("invalid certificate identity")

	validPrincipalIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
)

// Principal represents an authenticated NexusGrid caller or server identity.
type Principal struct {
	Role       Role
	ID         string
	Subject    string
	AuthMethod string
	URI        string
}

// IsValid reports whether the principal has a known role, non-empty ID, and canonical subject.
func (p Principal) IsValid() bool {
	return (p.Role == RoleClient || p.Role == RoleWorker || p.Role == RoleController || p.Role == RoleObserver) &&
		p.ID != "" && p.Subject != ""
}

type principalCtxKey struct{}

// WithPrincipal attaches an authenticated Principal to ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFromContext retrieves the authenticated Principal from ctx, if present.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok && p.IsValid()
}

// ValidatePrincipalID checks that id is a safe, bounded identifier suitable for URI SANs and DB keys.
func ValidatePrincipalID(id string) error {
	if !validPrincipalIDRe.MatchString(id) {
		return fmt.Errorf("%w: principal ID %q must match %s", ErrInvalidCertificateIdentity, id, validPrincipalIDRe.String())
	}
	return nil
}

// FormatIdentityURI builds a canonical NexusGrid URI SAN for the given role and ID.
func FormatIdentityURI(role Role, id string) (string, error) {
	switch role {
	case RoleClient, RoleWorker, RoleController, RoleObserver:
	default:
		return "", fmt.Errorf("%w: unsupported role %q", ErrInvalidCertificateIdentity, role)
	}
	if err := ValidatePrincipalID(id); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s://%s/%s", IdentityURIScheme, role, id), nil
}

// ParseIdentityURI strictly parses a NexusGrid URI SAN (nexusgrid://<role>/<id>).
func ParseIdentityURI(raw string) (Role, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return RoleUnspecified, "", fmt.Errorf("%w: malformed URI SAN: %v", ErrInvalidCertificateIdentity, err)
	}
	if u.Scheme != IdentityURIScheme {
		return RoleUnspecified, "", fmt.Errorf("%w: unexpected URI scheme %q", ErrInvalidCertificateIdentity, u.Scheme)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" {
		return RoleUnspecified, "", fmt.Errorf("%w: URI SAN must not contain userinfo, port, query, or fragment", ErrInvalidCertificateIdentity)
	}
	role := Role(u.Host)
	switch role {
	case RoleClient, RoleWorker, RoleController, RoleObserver:
	default:
		return RoleUnspecified, "", fmt.Errorf("%w: unsupported URI role %q", ErrInvalidCertificateIdentity, u.Host)
	}
	if !strings.HasPrefix(u.Path, "/") {
		return RoleUnspecified, "", fmt.Errorf("%w: URI SAN missing identity path", ErrInvalidCertificateIdentity)
	}
	id := strings.TrimPrefix(u.Path, "/")
	if strings.Contains(id, "/") {
		return RoleUnspecified, "", fmt.Errorf("%w: URI SAN identity must be a single path segment", ErrInvalidCertificateIdentity)
	}
	if err := ValidatePrincipalID(id); err != nil {
		return RoleUnspecified, "", err
	}
	canonical, err := FormatIdentityURI(role, id)
	if err != nil {
		return RoleUnspecified, "", err
	}
	if raw != canonical {
		return RoleUnspecified, "", fmt.Errorf("%w: noncanonical identity URI %q (expected %q)", ErrInvalidCertificateIdentity, raw, canonical)
	}
	return role, id, nil
}

// ExtractPrincipalFromCert derives an authenticated client or worker Principal from a verified X.509 certificate.
// Arbitrary CommonName values are ignored; identity and role come strictly from EKU and the single URI SAN.
func ExtractPrincipalFromCert(cert *x509.Certificate) (Principal, error) {
	if cert == nil {
		return Principal{}, fmt.Errorf("%w: certificate is nil", ErrUnauthenticated)
	}
	if cert.IsCA {
		return Principal{}, fmt.Errorf("%w: CA certificate cannot be used as participant identity", ErrInvalidCertificateIdentity)
	}
	now := time.Now().UTC()
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return Principal{}, fmt.Errorf("%w: certificate outside validity window", ErrUnauthenticated)
	}
	if !hasEKU(cert, x509.ExtKeyUsageClientAuth) {
		return Principal{}, fmt.Errorf("%w: certificate lacks ClientAuth extended key usage", ErrInvalidCertificateIdentity)
	}
	if hasEKU(cert, x509.ExtKeyUsageServerAuth) {
		return Principal{}, fmt.Errorf("%w: server-auth certificate cannot be used as client/worker identity", ErrInvalidCertificateIdentity)
	}
	if len(cert.URIs) != 1 {
		return Principal{}, fmt.Errorf("%w: expected exactly 1 URI SAN, got %d", ErrInvalidCertificateIdentity, len(cert.URIs))
	}
	uriStr := cert.URIs[0].String()
	role, id, err := ParseIdentityURI(uriStr)
	if err != nil {
		return Principal{}, err
	}
	if role != RoleClient && role != RoleWorker && role != RoleObserver {
		return Principal{}, fmt.Errorf("%w: certificate role %q is not permitted for peer authentication", ErrInvalidCertificateIdentity, role)
	}
	return Principal{
		Role:       role,
		ID:         id,
		Subject:    fmt.Sprintf("%s:%s", role, id),
		AuthMethod: AuthMethodMTLS,
		URI:        uriStr,
	}, nil
}

// ExtractPrincipalFromPeer extracts and verifies the mTLS peer certificate principal from a gRPC context.
func ExtractPrincipalFromPeer(ctx context.Context) (Principal, error) {
	p, ok := peer.FromContext(ctx)
	if !ok || p == nil || p.AuthInfo == nil {
		return Principal{}, fmt.Errorf("%w: missing gRPC peer auth info", ErrUnauthenticated)
	}
	tlsInfo, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok {
		return Principal{}, fmt.Errorf("%w: peer is not authenticated with TLS", ErrUnauthenticated)
	}
	if len(tlsInfo.State.VerifiedChains) == 0 || len(tlsInfo.State.VerifiedChains[0]) == 0 {
		return Principal{}, fmt.Errorf("%w: missing verified TLS certificate chain", ErrUnauthenticated)
	}
	leaf := tlsInfo.State.VerifiedChains[0][0]
	return ExtractPrincipalFromCert(leaf)
}

func hasEKU(cert *x509.Certificate, target x509.ExtKeyUsage) bool {
	for _, eku := range cert.ExtKeyUsage {
		if eku == target {
			return true
		}
	}
	return false
}
