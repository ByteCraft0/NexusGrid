package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func main() {
	os.Exit(runNexus(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func runNexus(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "run-local" {
		return runLocalCommand(ctx, args[1:], stdout, stderr)
	}

	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintf(stdout, "NexusGrid nexus %s\n", buildinfo.Version)
		fmt.Fprintln(stdout, "Usage:")
		fmt.Fprintln(stdout, "  nexus --version")
		fmt.Fprintln(stdout, "  nexus --help")
		fmt.Fprintln(stdout, "  nexus run-local --workload <id> --start <int64> --end <int64> --chunk-size <int64>")
		return 0
	}

	return buildinfo.Run("nexus", args, stdout, stderr)
}

func runLocalCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runLocalWithEngine(ctx, args, stdout, stderr, controller.NewDefaultLocalEngine)
}

func runLocalWithEngine(ctx context.Context, args []string, stdout, stderr io.Writer, newEngine func() (*controller.LocalEngine, error)) int {
	fs := flag.NewFlagSet("run-local", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		workloadFlag  string
		startFlag     int64
		endFlag       int64
		chunkSizeFlag int64
	)

	fs.StringVar(&workloadFlag, "workload", string(workloads.CountPrimesV1), "Approved typed workload identifier")
	fs.Int64Var(&startFlag, "start", 0, "Inclusive range start (>= 1)")
	fs.Int64Var(&endFlag, "end", 0, "Inclusive range end (>= start)")
	fs.Int64Var(&chunkSizeFlag, "chunk-size", 0, "Task partition chunk size (> 0)")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "run-local: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}

	workloadID := domain.WorkloadID(workloadFlag)
	if err := workloads.ValidateWorkload(workloadID); err != nil {
		fmt.Fprintf(stderr, "run-local: invalid workload: %v\n", err)
		return 2
	}

	spec := workloads.CountPrimesSpec{
		RangeStart: startFlag,
		RangeEnd:   endFlag,
		ChunkSize:  chunkSizeFlag,
	}

	engine, err := newEngine()
	if err != nil {
		fmt.Fprintf(stderr, "run-local: failed to initialize local engine: %v\n", err)
		return 1
	}

	job, tasks, err := engine.RunJob(ctx, controller.RunJobRequest{
		Workload: workloadID,
		Input:    spec,
	})
	if err != nil {
		fmt.Fprintf(stderr, "run-local: execution failed: %v\n", err)
		return 1
	}

	jobResult, ok := job.Result.(workloads.CountPrimesJobResult)
	if !ok {
		fmt.Fprintln(stderr, "run-local: unexpected job result type")
		return 1
	}

	fmt.Fprintln(stdout, "NexusGrid Local Execution (local-only; controller/worker network runtime not implemented)")
	fmt.Fprintf(stdout, "Job ID: %s\n", job.ID)
	fmt.Fprintf(stdout, "Workload: %s (%s)\n", job.Workload, job.WorkloadVersion)
	fmt.Fprintf(stdout, "Validated Range: %d..%d (chunk size %d)\n", spec.RangeStart, spec.RangeEnd, spec.ChunkSize)
	fmt.Fprintf(stdout, "Generated Tasks: %d\n", len(tasks))
	for _, t := range tasks {
		in, okIn := t.Input.(workloads.CountPrimesTaskInput)
		res, okRes := t.Result.(workloads.CountPrimesResult)
		if !okIn || !okRes {
			fmt.Fprintf(stderr, "run-local: unexpected task payload on task %s\n", t.ID)
			return 1
		}
		fmt.Fprintf(stdout, "  Task %d (%s): range %d..%d -> primes=%d [%s]\n",
			t.Ordinal, t.ID, in.RangeStart, in.RangeEnd, res.PrimeCount, t.State)
	}
	fmt.Fprintf(stdout, "Final Aggregated Result: %d\n", jobResult.PrimeCount)
	fmt.Fprintf(stdout, "Final Job Status: %s\n", job.State)
	return 0
}
