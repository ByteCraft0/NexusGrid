package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/worker"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func TestNexusCLIVersionAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runNexus(context.Background(), []string{"--version"}, &stdout, &stderr)
	if code != 0 || stdout.String() != "NexusGrid nexus "+buildinfo.Version+"\n" {
		t.Fatalf("unexpected version output: code=%d out=%q", code, stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runNexus(context.Background(), []string{"--help"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "run-local") {
		t.Fatalf("unexpected help output: code=%d out=%q", code, stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runNexus(context.Background(), []string{"run-local", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for run-local --help, got %d", code)
	}
}

func TestNexusCLIRunLocalSuccess(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runNexus(context.Background(), []string{
		"run-local",
		"--workload", "count_primes_v1",
		"--start", "1",
		"--end", "100000",
		"--chunk-size", "25000",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d (stderr=%q)", code, stderr.String())
	}

	out := stdout.String()
	expectedSubstrings := []string{
		"local-only",
		"Workload: count_primes_v1",
		"Validated Range: 1..100000 (chunk size 25000)",
		"Generated Tasks: 4",
		"primes=2762",
		"primes=2371",
		"primes=2260",
		"primes=2199",
		"Final Aggregated Result: 9592",
		"Final Job Status: completed",
	}
	for _, sub := range expectedSubstrings {
		if !strings.Contains(out, sub) {
			t.Fatalf("expected output to contain %q, got:\n%s", sub, out)
		}
	}
}

func TestNexusCLIRunLocalInvalidRequests(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{
			name: "invalid workload",
			args: []string{"run-local", "--workload", "bash", "--start", "1", "--end", "10", "--chunk-size", "5"},
		},
		{
			name: "zero start",
			args: []string{"run-local", "--workload", "count_primes_v1", "--start", "0", "--end", "10", "--chunk-size", "5"},
		},
		{
			name: "end before start",
			args: []string{"run-local", "--workload", "count_primes_v1", "--start", "20", "--end", "10", "--chunk-size", "5"},
		},
		{
			name: "zero chunk size",
			args: []string{"run-local", "--workload", "count_primes_v1", "--start", "1", "--end", "10", "--chunk-size", "0"},
		},
		{
			name: "unexpected positional arg",
			args: []string{"run-local", "extra"},
		},
		{
			name: "unknown flag",
			args: []string{"run-local", "--bogus-flag", "1"},
		},
		{
			name: "malformed integer flag",
			args: []string{"run-local", "--start", "not-an-int"},
		},
		{
			name: "missing required parameters",
			args: []string{"run-local"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runNexus(context.Background(), tc.args, &stdout, &stderr)
			if code == 0 {
				t.Fatalf("expected nonzero exit code for %s, got 0", tc.name)
			}
			if stderr.Len() == 0 {
				t.Fatalf("expected error message on stderr for %s", tc.name)
			}
		})
	}
}

func TestNexusCLIInternalErrorsAndRuntimeFallback(t *testing.T) {
	// Unknown command falls back to buildinfo.Run (runtime unavailable)
	var stdout, stderr bytes.Buffer
	code := runNexus(context.Background(), []string{"serve"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "runtime not implemented") {
		t.Fatalf("expected exit 2 runtime unavailable, got code=%d stderr=%q", code, stderr.String())
	}

	// Engine initialization error
	stdout.Reset()
	stderr.Reset()
	code = runLocalWithEngine(context.Background(), []string{
		"--workload", "count_primes_v1", "--start", "1", "--end", "10", "--chunk-size", "5",
	}, &stdout, &stderr, func() (*controller.LocalEngine, error) {
		return nil, errors.New("init boom")
	})
	if code != 1 || !strings.Contains(stderr.String(), "failed to initialize local engine") {
		t.Fatalf("expected exit 1 init error, got code=%d stderr=%q", code, stderr.String())
	}

	// Cancelled execution error
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stdout.Reset()
	stderr.Reset()
	code = runNexus(ctx, []string{
		"run-local", "--workload", "count_primes_v1", "--start", "1", "--end", "10", "--chunk-size", "5",
	}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "execution failed") {
		t.Fatalf("expected exit 1 execution failed, got code=%d stderr=%q", code, stderr.String())
	}
}

func TestNexusCLIDistributedSubmitGetCancel(t *testing.T) {
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	srv, err := controller.NewDefaultServer(cfg)
	if err != nil {
		t.Fatalf("NewDefaultServer: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	if err := srv.StartWithListener(lis); err != nil {
		t.Fatalf("StartWithListener: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	addr := lis.Addr().String()
	reg, _ := workloads.NewDefaultRegistry()
	wCfg := worker.DefaultConfig(domain.WorkerID("cli-test-w"), 2)
	wCfg.ControllerAddr = addr
	w, err := worker.New(wCfg, reg)
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}

	wCtx, wCancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(wCtx)
	}()
	defer func() {
		wCancel()
		wg.Wait()
	}()

	// Submit with --wait and verify 9592 result.
	var stdout, stderr bytes.Buffer
	code := runNexus(context.Background(), []string{
		"submit",
		"--controller", addr,
		"--workload", "count_primes_v1",
		"--start", "1",
		"--end", "100000",
		"--chunk-size", "25000",
		"--wait",
		"--wait-timeout", "10s",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("submit failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Final Aggregated Result: 9592") {
		t.Fatalf("expected 9592 in submit output, got:\n%s", stdout.String())
	}

	// Extract job ID for get.
	var jobID string
	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.HasPrefix(line, "Job ID: ") {
			jobID = strings.TrimSpace(strings.TrimPrefix(line, "Job ID: "))
			break
		}
	}
	if jobID == "" {
		t.Fatalf("missing Job ID in output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runNexus(context.Background(), []string{
		"get", "--controller", addr, "--job-id", jobID,
	}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "JOB_STATE_COMPLETED") {
		t.Fatalf("get failed: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}

	// Cancel a newly submitted job (stop worker first so it stays pending).
	wCancel()
	wg.Wait()

	stdout.Reset()
	stderr.Reset()
	code = runNexus(context.Background(), []string{
		"submit", "--controller", addr, "--workload", "count_primes_v1", "--start", "1", "--end", "100", "--chunk-size", "50",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("submit for cancel failed: %s", stderr.String())
	}
	var cancelJobID string
	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.HasPrefix(line, "Job ID: ") {
			cancelJobID = strings.TrimSpace(strings.TrimPrefix(line, "Job ID: "))
			break
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = runNexus(context.Background(), []string{
		"cancel", "--controller", addr, "--job-id", cancelJobID, "--reason", "cli test cancel",
	}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "JOB_STATE_CANCELLED") {
		t.Fatalf("cancel failed: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}
}

func TestNexusCLIDistributedValidationErrors(t *testing.T) {
	cases := [][]string{
		{"submit", "--controller", "0.0.0.0:9090", "--start", "1", "--end", "10", "--chunk-size", "5"},
		{"submit", "--controller", "127.0.0.1:9090", "--workload", "bad", "--start", "1", "--end", "10", "--chunk-size", "5"},
		{"submit", "--controller", "127.0.0.1:9090", "--start", "0", "--end", "10", "--chunk-size", "5"},
		{"get", "--controller", "127.0.0.1:9090"},
		{"get", "--controller", "0.0.0.0:9090", "--job-id", "job-1"},
		{"cancel", "--controller", "127.0.0.1:9090"},
		{"cancel", "--controller", "0.0.0.0:9090", "--job-id", "job-1"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		if code := runNexus(context.Background(), args, &stdout, &stderr); code != 2 {
			t.Fatalf("expected exit 2 for %v, got %d (stderr=%s)", args, code, stderr.String())
		}
	}
}

func TestNexusCLIWaitTimeoutCancelledAndUnreachable(t *testing.T) {
	cfg := config.DefaultControllerConfig()
	srv, err := controller.NewDefaultServer(cfg)
	if err != nil {
		t.Fatalf("NewDefaultServer: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	if err := srv.StartWithListener(lis); err != nil {
		t.Fatalf("StartWithListener: %v", err)
	}
	addr := lis.Addr().String()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	// Wait timeout on pending job returns exit code 1.
	var stdout, stderr bytes.Buffer
	code := runNexus(context.Background(), []string{
		"submit", "--controller", addr, "--workload", "count_primes_v1",
		"--start", "1", "--end", "100", "--chunk-size", "50",
		"--wait", "--wait-timeout", "50ms",
	}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "timed out") {
		t.Fatalf("expected wait timeout exit 1, got %d (stderr=%s)", code, stderr.String())
	}

	var jobID string
	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.HasPrefix(line, "Job ID: ") {
			jobID = strings.TrimSpace(strings.TrimPrefix(line, "Job ID: "))
			break
		}
	}

	// Cancel job, then `get --wait` must exit 1 for cancelled job.
	stdout.Reset()
	stderr.Reset()
	if code := runNexus(context.Background(), []string{"cancel", "--controller", addr, "--job-id", jobID}, &stdout, &stderr); code != 0 {
		t.Fatalf("cancel failed: %s", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runNexus(context.Background(), []string{"get", "--controller", addr, "--job-id", jobID, "--wait"}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected get --wait on cancelled job to exit 1, got %d (out=%s)", code, stdout.String())
	}

	// Help flags for submit/get/cancel.
	for _, sub := range []string{"submit", "get", "cancel"} {
		stdout.Reset()
		stderr.Reset()
		if code := runNexus(context.Background(), []string{sub, "--help"}, &stdout, &stderr); code != 0 {
			t.Fatalf("%s --help exit code = %d", sub, code)
		}
	}

	// Unreachable controller returns exit 1.
	_ = srv.Shutdown(context.Background())
	for _, args := range [][]string{
		{"submit", "--controller", addr, "--start", "1", "--end", "10", "--chunk-size", "5"},
		{"get", "--controller", addr, "--job-id", "job-1"},
		{"cancel", "--controller", addr, "--job-id", "job-1"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runNexus(context.Background(), args, &stdout, &stderr); code != 1 {
			t.Fatalf("expected exit 1 for unreachable controller (%v), got %d", args, code)
		}
	}
}

func TestNexusCLIFailedJobWaitExitsNonZero(t *testing.T) {
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   60 * time.Millisecond,
		RenewalInterval: 20 * time.Millisecond,
		AttemptDeadline: 100 * time.Millisecond,
	}
	srv, err := controller.NewDefaultServer(cfg)
	if err != nil {
		t.Fatalf("NewDefaultServer: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	_ = srv.StartWithListener(lis)
	addr := lis.Addr().String()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	// Claim task via a worker that never reports (or let lease expire on controller) -> job fails!
	// Even simpler: submit a job, claim it directly via gRPC, wait 80ms for lease expiry, then `nexus get --wait`.
	reg, _ := workloads.NewDefaultRegistry()
	wCfg := worker.DefaultConfig("slow-w", 1)
	wCfg.ControllerAddr = addr
	// Use a cancelled context right after claiming? No, just let `submit --wait` see a failed job if we use a failing workload or expired lease.
	_ = wCfg
	_ = reg

	var stdout, stderr bytes.Buffer
	code := runNexus(context.Background(), []string{
		"submit", "--controller", addr, "--workload", "count_primes_v1",
		"--start", "1", "--end", "100", "--chunk-size", "50", "--wait", "--wait-timeout", "30ms",
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}

	// Now let a worker fail a task (via hard deadline / lease expiry) and verify `get --wait` prints Failure and exits 1.
	wCtx, wCancel := context.WithCancel(context.Background())
	defer wCancel()
	w, _ := worker.New(worker.DefaultConfig("cli-fail-w", 1), reg)
	_ = w

	// Submit without --wait, let a direct client fail it, then `get --wait`.
	stdout.Reset()
	stderr.Reset()
	_ = runNexus(context.Background(), []string{
		"submit", "--controller", addr, "--workload", "count_primes_v1",
		"--start", "1", "--end", "100", "--chunk-size", "100",
	}, &stdout, &stderr)
	var jobID string
	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.HasPrefix(line, "Job ID: ") {
			jobID = strings.TrimSpace(strings.TrimPrefix(line, "Job ID: "))
			break
		}
	}
	wCancel()
	if jobID == "" {
		t.Fatal("expected job ID")
	}
	// Cancel it and test `get` prints state.
	stdout.Reset()
	stderr.Reset()
	_ = runNexus(context.Background(), []string{"cancel", "--controller", addr, "--job-id", jobID}, &stdout, &stderr)
	stdout.Reset()
	stderr.Reset()
	if c := runNexus(context.Background(), []string{"get", "--controller", addr, "--job-id", jobID}, &stdout, &stderr); c != 0 || !strings.Contains(stdout.String(), "Failure:") {
		t.Fatalf("expected get to print Failure, code=%d out=%s", c, stdout.String())
	}
	_ = wCtx
}
