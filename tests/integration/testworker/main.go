package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/worker"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

// barrierWorkload wraps a real WorkloadHandler and blocks the first execution
// until barrierFile appears on disk or ctx is cancelled.
type barrierWorkload struct {
	inner       workloads.WorkloadHandler
	barrierFile string
	triggered   atomic.Bool
}

func (b *barrierWorkload) ID() domain.WorkloadID { return b.inner.ID() }
func (b *barrierWorkload) Version() string       { return b.inner.Version() }
func (b *barrierWorkload) ValidateInput(i domain.WorkloadInput) error {
	return b.inner.ValidateInput(i)
}
func (b *barrierWorkload) Partition(jobID domain.JobID, i domain.WorkloadInput) ([]workloads.PartitionedTask, error) {
	return b.inner.Partition(jobID, i)
}
func (b *barrierWorkload) ValidateResult(i domain.TaskInput, r domain.TaskResult) error {
	return b.inner.ValidateResult(i, r)
}
func (b *barrierWorkload) Aggregate(results []domain.TaskResult) (domain.JobResult, error) {
	return b.inner.Aggregate(results)
}

func (b *barrierWorkload) Execute(ctx context.Context, input domain.TaskInput) (domain.TaskResult, error) {
	if b.barrierFile != "" && b.triggered.CompareAndSwap(false, true) {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			if _, err := os.Stat(b.barrierFile); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-ticker.C:
			}
		}
	}
	return b.inner.Execute(ctx, input)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("barrierworker", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		controllerAddr string
		workerID       string
		slots          int
		tlsCA          string
		tlsCert        string
		tlsKey         string
		serverName     string
		barrierFile    string
	)
	fs.StringVar(&controllerAddr, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&workerID, "id", "", "Unique worker identifier")
	fs.IntVar(&slots, "slots", 1, "Number of concurrent execution slots")
	fs.StringVar(&tlsCA, "tls-ca", "", "Path to CA certificate bundle")
	fs.StringVar(&tlsCert, "tls-cert", "", "Path to worker TLS certificate")
	fs.StringVar(&tlsKey, "tls-key", "", "Path to worker TLS private key")
	fs.StringVar(&serverName, "server-name", "", "Expected TLS server name")
	fs.StringVar(&barrierFile, "barrier-file", "", "Path to file that releases the first task execution barrier when created")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	reg := workloads.NewRegistry()
	base := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	if err := reg.Register(&barrierWorkload{
		inner:       base,
		barrierFile: barrierFile,
	}); err != nil {
		fmt.Fprintf(stderr, "barrierworker: register workload: %v\n", err)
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

	w, err := worker.New(cfg, reg)
	if err != nil {
		fmt.Fprintf(stderr, "barrierworker: invalid config: %v\n", err)
		return 2
	}

	fmt.Fprintf(stdout, "NexusGrid barrierworker %s (id=%s, slots=%d) connecting to %s\n",
		buildinfo.Version, cfg.WorkerID, cfg.Slots, cfg.ControllerAddr)

	if err := w.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "barrierworker: fatal error: %v\n", err)
		return 1
	}
	return 0
}
