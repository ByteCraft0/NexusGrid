package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/ByteCraft0/NexusGrid/internal/security"
)

func runCertCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		printCertUsage(stdout)
		return 0
	}
	switch args[0] {
	case "init-ca":
		return runCertInitCA(args[1:], stdout, stderr)
	case "issue-controller":
		return runCertIssueController(args[1:], stdout, stderr)
	case "issue-worker":
		return runCertIssueLeaf(security.RoleWorker, args[1:], stdout, stderr)
	case "issue-client":
		return runCertIssueLeaf(security.RoleClient, args[1:], stdout, stderr)
	case "issue-observer":
		return runCertIssueLeaf(security.RoleObserver, args[1:], stdout, stderr)
	case "inspect":
		return runCertInspect(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "cert: unknown subcommand %q\n", args[0])
		printCertUsage(stderr)
		return 2
	}
}

func printCertUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  nexus cert init-ca --out-dir <dir> [--days 365] [--force]")
	fmt.Fprintln(w, "  nexus cert issue-controller --ca-cert <ca.crt> --ca-key <ca.key> --out-dir <dir> [--name controller] [--dns localhost,ctrl.lan] [--ip 127.0.0.1] [--days 90] [--force]")
	fmt.Fprintln(w, "  nexus cert issue-worker --ca-cert <ca.crt> --ca-key <ca.key> --out-dir <dir> --id <worker-id> [--days 90] [--force]")
	fmt.Fprintln(w, "  nexus cert issue-client --ca-cert <ca.crt> --ca-key <ca.key> --out-dir <dir> --id <client-id> [--days 90] [--force]")
	fmt.Fprintln(w, "  nexus cert issue-observer --ca-cert <ca.crt> --ca-key <ca.key> --out-dir <dir> --id <observer-id> [--days 90] [--force]")
	fmt.Fprintln(w, "  nexus cert inspect --cert <path.crt>")
}

func runCertInitCA(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cert init-ca", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var outDir string
	var days int
	var force bool
	fs.StringVar(&outDir, "out-dir", "certs", "Output directory for ca.crt and ca.key")
	fs.IntVar(&days, "days", security.DefaultCAValidityDays, "Validity period in days")
	fs.BoolVar(&force, "force", false, "Overwrite existing CA files")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	certPath, keyPath, err := security.InitCA(outDir, days, force)
	if err != nil {
		fmt.Fprintf(stderr, "cert init-ca: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "CA certificate: %s\nCA private key: %s\n", certPath, keyPath)
	return 0
}

func runCertIssueController(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cert issue-controller", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var caCert, caKey, outDir, name, dnsCSV, ipCSV string
	var days int
	var force bool
	fs.StringVar(&caCert, "ca-cert", "", "Path to CA certificate")
	fs.StringVar(&caKey, "ca-key", "", "Path to CA private key")
	fs.StringVar(&outDir, "out-dir", "certs", "Output directory")
	fs.StringVar(&name, "name", "controller", "Controller certificate name")
	fs.StringVar(&dnsCSV, "dns", "localhost", "Comma-separated DNS SANs")
	fs.StringVar(&ipCSV, "ip", "127.0.0.1", "Comma-separated IP SANs")
	fs.IntVar(&days, "days", security.DefaultLeafValidityDays, "Validity period in days")
	fs.BoolVar(&force, "force", false, "Overwrite existing certificate files")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if caCert == "" || caKey == "" {
		fmt.Fprintln(stderr, "cert issue-controller: --ca-cert and --ca-key are required")
		return 2
	}
	var dnsNames []string
	for _, s := range strings.Split(dnsCSV, ",") {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			dnsNames = append(dnsNames, trimmed)
		}
	}
	var ips []net.IP
	for _, s := range strings.Split(ipCSV, ",") {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			ip := net.ParseIP(trimmed)
			if ip == nil {
				fmt.Fprintf(stderr, "cert issue-controller: invalid IP SAN %q\n", trimmed)
				return 2
			}
			ips = append(ips, ip)
		}
	}
	certPath, keyPath, err := security.IssueControllerCert(caCert, caKey, outDir, name, dnsNames, ips, days, force)
	if err != nil {
		fmt.Fprintf(stderr, "cert issue-controller: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Controller certificate: %s\nController key: %s\n", certPath, keyPath)
	return 0
}

func runCertIssueLeaf(role security.Role, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cert issue-"+string(role), flag.ContinueOnError)
	fs.SetOutput(stderr)
	var caCert, caKey, outDir, id string
	var days int
	var force bool
	fs.StringVar(&caCert, "ca-cert", "", "Path to CA certificate")
	fs.StringVar(&caKey, "ca-key", "", "Path to CA private key")
	fs.StringVar(&outDir, "out-dir", "certs", "Output directory")
	fs.StringVar(&id, "id", "", "Unique "+string(role)+" identity")
	fs.IntVar(&days, "days", security.DefaultLeafValidityDays, "Validity period in days")
	fs.BoolVar(&force, "force", false, "Overwrite existing certificate files")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if caCert == "" || caKey == "" || id == "" {
		fmt.Fprintf(stderr, "cert issue-%s: --ca-cert, --ca-key, and --id are required\n", role)
		return 2
	}
	var certPath, keyPath string
	var err error
	switch role {
	case security.RoleWorker:
		certPath, keyPath, err = security.IssueWorkerCert(caCert, caKey, outDir, id, days, force)
	case security.RoleObserver:
		certPath, keyPath, err = security.IssueObserverCert(caCert, caKey, outDir, id, days, force)
	default:
		certPath, keyPath, err = security.IssueClientCert(caCert, caKey, outDir, id, days, force)
	}
	if err != nil {
		fmt.Fprintf(stderr, "cert issue-%s: %v\n", role, err)
		return 1
	}
	fmt.Fprintf(stdout, "%s certificate: %s\n%s key: %s\n", role, certPath, role, keyPath)
	return 0
}

func runCertInspect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cert inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var certPath string
	fs.StringVar(&certPath, "cert", "", "Path to PEM certificate to inspect")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if certPath == "" {
		fmt.Fprintln(stderr, "cert inspect: --cert is required")
		return 2
	}
	info, err := security.InspectCert(certPath)
	if err != nil {
		fmt.Fprintf(stderr, "cert inspect: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Subject: %s\n", info.Subject)
	fmt.Fprintf(stdout, "Issuer: %s\n", info.Issuer)
	fmt.Fprintf(stdout, "Serial: %s\n", info.SerialNumber)
	fmt.Fprintf(stdout, "Valid From: %s\n", info.NotBefore.Format("2006-01-02T15:04:05Z"))
	fmt.Fprintf(stdout, "Valid Until: %s\n", info.NotAfter.Format("2006-01-02T15:04:05Z"))
	fmt.Fprintf(stdout, "IsCA: %v\n", info.IsCA)
	if len(info.ExtKeyUsages) > 0 {
		fmt.Fprintf(stdout, "EKU: %s\n", strings.Join(info.ExtKeyUsages, ", "))
	}
	if len(info.DNSNames) > 0 {
		fmt.Fprintf(stdout, "DNS SANs: %s\n", strings.Join(info.DNSNames, ", "))
	}
	if len(info.IPAddresses) > 0 {
		fmt.Fprintf(stdout, "IP SANs: %s\n", strings.Join(info.IPAddresses, ", "))
	}
	if len(info.URIs) > 0 {
		fmt.Fprintf(stdout, "URI SANs: %s\n", strings.Join(info.URIs, ", "))
	}
	if info.DerivedPrincipal != nil {
		fmt.Fprintf(stdout, "NexusGrid Principal: %s (role=%s, id=%s)\n", info.DerivedPrincipal.Subject, info.DerivedPrincipal.Role, info.DerivedPrincipal.ID)
	}
	return 0
}
