package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/observability"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/worker"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runWorker(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func runWorker(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		return buildinfo.Run("worker", args, stdout, stderr)
	}

	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultID := fmt.Sprintf("worker-%d", os.Getpid())
	var (
		controllerAddr string
		workerID       string
		slots          int
		healthListen   string
		tlsCA          string
		tlsCert        string
		tlsKey         string
		serverName     string
	)
	fs.StringVar(&controllerAddr, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&workerID, "id", defaultID, "Unique worker identifier (must match certificate identity in mTLS mode)")
	fs.IntVar(&slots, "slots", 1, "Number of concurrent execution slots")
	fs.StringVar(&healthListen, "health-listen", os.Getenv("NEXUSGRID_WORKER_HEALTH_LISTEN"), "Optional HTTP listen address for worker /healthz and /readyz")
	fs.StringVar(&tlsCA, "tls-ca", os.Getenv("NEXUSGRID_TLS_CA"), "Path to CA certificate bundle")
	fs.StringVar(&tlsCert, "tls-cert", os.Getenv("NEXUSGRID_TLS_CERT"), "Path to worker TLS certificate")
	fs.StringVar(&tlsKey, "tls-key", os.Getenv("NEXUSGRID_TLS_KEY"), "Path to worker TLS private key")
	fs.StringVar(&serverName, "server-name", os.Getenv("NEXUSGRID_TLS_SERVER_NAME"), "Expected TLS server name for controller certificate verification")
	fs.Usage = func() {
		fmt.Fprintf(stdout, "NexusGrid worker %s\n", buildinfo.Version)
		fmt.Fprintln(stdout, "Usage:")
		fmt.Fprintln(stdout, "  worker --version")
		fmt.Fprintln(stdout, "  worker --help")
		fmt.Fprintf(stdout, "  worker --controller %s --id worker-a --slots 1\n", config.DefaultListenAddr)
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
		fmt.Fprintf(stderr, "worker: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}

	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		fmt.Fprintf(stderr, "worker: failed to initialize workload registry: %v\n", err)
		return 1
	}

	cfg := worker.DefaultConfig(domain.WorkerID(workerID), int32(slots))
	cfg.ControllerAddr = controllerAddr
	cfg.SupportedWorkloads = reg.List()
	cfg.TLS = security.TLSConfig{
		CAFile:     tlsCA,
		CertFile:   tlsCert,
		KeyFile:    tlsKey,
		ServerName: serverName,
	}
	if cfg.TLS.HasAnyPath() {
		if err := cfg.TLS.ValidateComplete(); err != nil {
			fmt.Fprintf(stderr, "worker: invalid TLS configuration: %v\n", err)
			return 2
		}
		if _, _, err := security.LoadClientTLSConfig(cfg.TLS, security.RoleWorker, workerID); err != nil {
			fmt.Fprintf(stderr, "worker: invalid worker TLS credentials: %v\n", err)
			return 2
		}
	}

	observability.ConfigureDefaultLogger(stdout)

	w, err := worker.New(cfg, reg)
	if err != nil {
		fmt.Fprintf(stderr, "worker: invalid configuration: %v\n", err)
		return 2
	}

	var healthSrv *http.Server
	if healthListen != "" {
		var hLis net.Listener
		healthSrv, hLis, err = observability.StartOpsServer(healthListen, observability.NewOpsHandler("worker", func(context.Context) error {
			if !w.Ready() {
				return errors.New("worker session not active")
			}
			return nil
		}, nil))
		if err != nil {
			fmt.Fprintf(stderr, "worker: failed to start health server on %s: %v\n", healthListen, err)
			return 1
		}
		fmt.Fprintf(stdout, "NexusGrid worker health endpoint listening on http://%s (/healthz, /readyz)\n", hLis.Addr().String())
	}

	fmt.Fprintf(stdout, "NexusGrid worker %s (id=%s, slots=%d) connecting to %s\n",
		buildinfo.Version, cfg.WorkerID, cfg.Slots, cfg.ControllerAddr)

	runErr := w.Run(ctx)
	if healthSrv != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = healthSrv.Shutdown(shutCtx)
		cancel()
	}
	if runErr != nil {
		fmt.Fprintf(stderr, "worker: fatal error: %v\n", runErr)
		return 1
	}

	fmt.Fprintf(stdout, "NexusGrid worker %s stopped.\n", cfg.WorkerID)
	return 0
}
