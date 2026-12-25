package main

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestWorkerCLIVersionAndHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runWorker(context.Background(), []string{"--version"}, &out, &errBuf); code != 0 {
		t.Fatalf("--version exit code = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "NexusGrid worker") {
		t.Fatalf("unexpected --version output: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runWorker(context.Background(), []string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit code = %d", code)
	}
	if !strings.Contains(out.String(), "--slots") {
		t.Fatalf("expected --slots in help, got %q", out.String())
	}
}

func TestWorkerCLIValidationAndShutdown(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runWorker(context.Background(), []string{"--controller", "0.0.0.0:9090"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for non-loopback controller, got %d", code)
	}
	if code := runWorker(context.Background(), []string{"--slots", "0"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for zero slots, got %d", code)
	}
	if code := runWorker(context.Background(), []string{"extra"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for positional arg, got %d", code)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	out.Reset()
	errBuf.Reset()
	if code := runWorker(ctx, []string{"--controller", addr, "--id", "w-cli", "--slots", "2"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected clean shutdown exit code 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "w-cli") || !strings.Contains(out.String(), "stopped.") {
		t.Fatalf("unexpected worker lifecycle output: %q", out.String())
	}
}
