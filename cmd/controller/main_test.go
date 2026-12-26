package main

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestControllerCLIVersionAndHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runController(context.Background(), []string{"--version"}, &out, &errBuf); code != 0 {
		t.Fatalf("--version exit code = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "NexusGrid controller") {
		t.Fatalf("unexpected --version output: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runController(context.Background(), []string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit code = %d", code)
	}
	if !strings.Contains(out.String(), "--listen") {
		t.Fatalf("expected --listen in help, got %q", out.String())
	}
}

func TestControllerCLIValidationAndShutdown(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runController(context.Background(), []string{"--listen", "0.0.0.0:9090"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for non-loopback listen, got %d", code)
	}
	if code := runController(context.Background(), []string{"--store", "unknown"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for unknown store backend, got %d", code)
	}
	if code := runController(context.Background(), []string{"extra"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for positional arg, got %d", code)
	}

	// Pick an unused loopback port and test graceful shutdown.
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
	if code := runController(ctx, []string{"--listen", addr}, &out, &errBuf); code != 0 {
		t.Fatalf("expected clean shutdown exit code 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "listening on") || !strings.Contains(out.String(), "stopped.") {
		t.Fatalf("unexpected controller lifecycle output: %q", out.String())
	}
}
