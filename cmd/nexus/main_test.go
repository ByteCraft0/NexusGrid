package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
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
