package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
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
	)
	fs.StringVar(&controllerAddr, "controller", config.DefaultListenAddr, "Loopback controller gRPC address")
	fs.StringVar(&workerID, "id", defaultID, "Unique worker identifier")
	fs.IntVar(&slots, "slots", 1, "Number of concurrent execution slots")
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

	w, err := worker.New(cfg, reg)
	if err != nil {
		fmt.Fprintf(stderr, "worker: invalid configuration: %v\n", err)
		return 2
	}

	fmt.Fprintf(stdout, "NexusGrid worker %s (id=%s, slots=%d) connecting to %s\n",
		buildinfo.Version, cfg.WorkerID, cfg.Slots, cfg.ControllerAddr)

	if err := w.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "worker: fatal error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "NexusGrid worker %s stopped.\n", cfg.WorkerID)
	return 0
}
