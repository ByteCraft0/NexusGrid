package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/observability"
	"github.com/ByteCraft0/NexusGrid/internal/security"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runController(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func runController(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		return buildinfo.Run("controller", args, stdout, stderr)
	}

	fs := flag.NewFlagSet("controller", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profile      string
		listenAddr   string
		opsListen    string
		storeBackend string
		securityMode string
		tlsCA        string
		tlsCert      string
		tlsKey       string
	)
	fs.StringVar(&profile, "profile", envOrDefault(config.EnvProfile, config.ProfileDevelopment), "Deployment profile (development or production)")
	fs.StringVar(&listenAddr, "listen", envOrDefault(config.EnvListenAddr, config.DefaultListenAddr), "Controller gRPC listen address (e.g. 127.0.0.1:9090 or 0.0.0.0:9090 with mTLS)")
	fs.StringVar(&opsListen, "ops-listen", os.Getenv("NEXUSGRID_OPS_LISTEN"), "Optional HTTP listen address for /healthz, /readyz, and /metrics (e.g. 127.0.0.1:9091)")
	fs.StringVar(&storeBackend, "store", envOrDefault(config.EnvStoreBackend, config.StoreBackendMemory), "Backing store backend (memory or postgres)")
	fs.StringVar(&securityMode, "security-mode", os.Getenv("NEXUSGRID_SECURITY_MODE"), "Security mode (loopback or mtls; defaults to mtls when TLS flags are set in development, required mtls in production)")
	fs.StringVar(&tlsCA, "tls-ca", os.Getenv("NEXUSGRID_TLS_CA"), "Path to CA certificate bundle for client verification")
	fs.StringVar(&tlsCert, "tls-cert", os.Getenv("NEXUSGRID_TLS_CERT"), "Path to controller server TLS certificate")
	fs.StringVar(&tlsKey, "tls-key", os.Getenv("NEXUSGRID_TLS_KEY"), "Path to controller server TLS private key")
	fs.Usage = func() {
		fmt.Fprintf(stdout, "NexusGrid controller %s\n", buildinfo.Version)
		fmt.Fprintln(stdout, "Usage:")
		fmt.Fprintln(stdout, "  controller --version")
		fmt.Fprintln(stdout, "  controller --help")
		fmt.Fprintf(stdout, "  controller --listen %s --store memory\n", config.DefaultListenAddr)
		fmt.Fprintf(stdout, "  controller --listen 0.0.0.0:9090 --store postgres --security-mode mtls --tls-ca ca.crt --tls-cert controller.crt --tls-key controller.key\n")
		fs.PrintDefaults()
	}

	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fs.Usage()
		return 0
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "controller: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}

	cfg := config.DefaultControllerConfig()
	cfg.Profile = profile
	cfg.ListenAddr = listenAddr
	cfg.StoreBackend = storeBackend
	cfg.SecurityMode = security.SecurityMode(securityMode)
	cfg.TLS = security.TLSConfig{
		CAFile:   tlsCA,
		CertFile: tlsCert,
		KeyFile:  tlsKey,
	}
	if cfg.StoreBackend == config.StoreBackendPostgres {
		cfg.Database.URL = os.Getenv(config.EnvDatabaseURL)
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "controller: invalid configuration: %v\n", err)
		return 2
	}

	observability.ConfigureDefaultLogger(stdout)

	srv, err := controller.NewDefaultServer(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "controller: failed to initialize server: %v\n", err)
		return 1
	}

	var opsSrv *http.Server
	if opsListen != "" {
		var opsLis net.Listener
		opsSrv, opsLis, err = observability.StartOpsServer(opsListen, observability.NewOpsHandler("controller", srv.Ready, srv.Metrics()))
		if err != nil {
			fmt.Fprintf(stderr, "controller: failed to start ops server on %s: %v\n", opsListen, err)
			return 1
		}
		fmt.Fprintf(stdout, "NexusGrid controller ops endpoint listening on http://%s (/healthz, /readyz, /metrics)\n", opsLis.Addr().String())
	}

	addr, err := srv.Start()
	if err != nil {
		if opsSrv != nil {
			_ = opsSrv.Close()
		}
		fmt.Fprintf(stderr, "controller: failed to listen on %s: %v\n", cfg.ListenAddr, err)
		return 1
	}

	fmt.Fprintf(stdout, "NexusGrid controller %s listening on %s (store=%s, security=%s)\n",
		buildinfo.Version, addr.String(), cfg.StoreBackend, cfg.EffectiveSecurityMode())

	<-ctx.Done()
	fmt.Fprintln(stdout, "NexusGrid controller shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if opsSrv != nil {
		_ = opsSrv.Shutdown(shutdownCtx)
	}
	if err := srv.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(stderr, "controller: shutdown warning: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "NexusGrid controller stopped.")
	return 0
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
