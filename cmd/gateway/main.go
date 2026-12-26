package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/gateway"
	"github.com/ByteCraft0/NexusGrid/internal/security"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		return buildinfo.Run("gateway", []string{"--version"}, stdout, stderr)
	}

	fs := flag.NewFlagSet("gateway", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		listenAddr           string
		ctrlAddr             string
		secMode              string
		caFile               string
		serverName           string
		clientCert           string
		clientKey            string
		observerCert         string
		observerKey          string
		staticDir            string
		bootstrapOut         string
		allowNonLoopbackBind bool
	)

	fs.StringVar(&listenAddr, "listen", envOrDefault("NEXUSGRID_GATEWAY_LISTEN", "127.0.0.1:8080"), "Loopback HTTP listen address")
	fs.BoolVar(&allowNonLoopbackBind, "allow-non-loopback-bind", envBoolOrDefault("NEXUSGRID_GATEWAY_ALLOW_NON_LOOPBACK_BIND", false), "Allow binding non-loopback container interface (use only behind loopback-published Docker port forwarding)")
	fs.StringVar(&ctrlAddr, "controller", envOrDefault("NEXUSGRID_CONTROLLER_ADDR", "127.0.0.1:9090"), "Authoritative gRPC controller address")
	fs.StringVar(&secMode, "security-mode", envOrDefault("NEXUSGRID_SECURITY_MODE", string(security.SecurityModeMTLS)), "Controller security mode (mtls or loopback)")
	fs.StringVar(&caFile, "tls-ca", os.Getenv("NEXUSGRID_TLS_CA"), "CA certificate path")
	fs.StringVar(&serverName, "tls-server-name", envOrDefault("NEXUSGRID_TLS_SERVER_NAME", "localhost"), "Expected controller TLS server name")
	fs.StringVar(&clientCert, "client-cert", os.Getenv("NEXUSGRID_CLIENT_CERT"), "Client mTLS certificate path")
	fs.StringVar(&clientKey, "client-key", os.Getenv("NEXUSGRID_CLIENT_KEY"), "Client mTLS private key path")
	fs.StringVar(&observerCert, "observer-cert", os.Getenv("NEXUSGRID_OBSERVER_CERT"), "Observer mTLS certificate path")
	fs.StringVar(&observerKey, "observer-key", os.Getenv("NEXUSGRID_OBSERVER_KEY"), "Observer mTLS private key path")
	fs.StringVar(&staticDir, "static-dir", os.Getenv("NEXUSGRID_STATIC_DIR"), "Path to built frontend dist directory")
	fs.StringVar(&bootstrapOut, "bootstrap-file", "", "Optional 0600 file path to write the one-time bootstrap token")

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
		fmt.Fprintf(stderr, "gateway: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}

	cfg := gateway.Config{
		ListenAddr:           listenAddr,
		ControllerAddr:       ctrlAddr,
		SecurityMode:         security.SecurityMode(secMode),
		CAFile:               caFile,
		ServerName:           serverName,
		ClientCertFile:       clientCert,
		ClientKeyFile:        clientKey,
		ObserverCertFile:     observerCert,
		ObserverKeyFile:      observerKey,
		StaticDir:            staticDir,
		AllowNonLoopbackBind: allowNonLoopbackBind,
	}

	gw, bootstrapToken, err := gateway.New(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "gateway: initialization failed: %v\n", err)
		return 1
	}

	addr, err := gw.Start()
	if err != nil {
		gw.CloseUpstreams()
		fmt.Fprintf(stderr, "gateway: failed to start: %v\n", err)
		return 1
	}

	if bootstrapOut != "" {
		if err := os.WriteFile(bootstrapOut, []byte(bootstrapToken+"\n"), 0o600); err != nil {
			fmt.Fprintf(stderr, "gateway: failed to write bootstrap file: %v\n", err)
			_ = gw.Shutdown(context.Background())
			return 1
		}
	}

	ttl := cfg.BootstrapTTL
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	fmt.Fprintf(stdout, "NexusGrid gateway listening on http://%s (controller: %s, mode: %s)\n", addr.String(), cfg.ControllerAddr, cfg.SecurityMode)
	if bootstrapOut == "" {
		fmt.Fprintf(stdout, "One-time bootstrap token (valid %s): %s\n", ttl, bootstrapToken)
	} else {
		fmt.Fprintf(stdout, "One-time bootstrap token written to %s (valid %s)\n", bootstrapOut, ttl)
	}

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-sigCtx.Done()

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := gw.Shutdown(shutCtx); err != nil {
		fmt.Fprintf(stderr, "gateway: shutdown error: %v\n", err)
		return 1
	}
	return 0
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBoolOrDefault(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
