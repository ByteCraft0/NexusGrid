package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMigrateCLIVersionHelpAndValidation(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runMigrate(context.Background(), []string{"--version"}, &out, &errBuf); code != 0 {
		t.Fatalf("--version exit code = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "NexusGrid migrate") {
		t.Fatalf("unexpected --version output: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runMigrate(context.Background(), []string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit code = %d", code)
	}
	if !strings.Contains(out.String(), "--check") {
		t.Fatalf("expected --check in help, got %q", out.String())
	}

	t.Setenv(config.EnvDatabaseURL, "")
	out.Reset()
	errBuf.Reset()
	if code := runMigrate(context.Background(), nil, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for missing URL, got %d", code)
	}

	out.Reset()
	errBuf.Reset()
	if code := runMigrate(context.Background(), []string{"extra"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for positional arg, got %d", code)
	}

	out.Reset()
	errBuf.Reset()
	if code := runMigrate(context.Background(), []string{"--unknown-flag"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for unknown flag, got %d", code)
	}

	t.Setenv(config.EnvTestDatabaseURL, "not-a-valid-url")
	out.Reset()
	errBuf.Reset()
	if code := runMigrate(context.Background(), []string{"--test-db"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 for malformed URL, got %d", code)
	}

	// Unreachable DB must return exit code 1 and redact credentials.
	t.Setenv(config.EnvTestDatabaseURL, "postgres://user:supersecret@127.0.0.1:1/nexusgrid_test?sslmode=disable")
	out.Reset()
	errBuf.Reset()
	if code := runMigrate(context.Background(), []string{"--test-db"}, &out, &errBuf); code != 1 {
		t.Fatalf("expected exit code 1 for unreachable DB, got %d", code)
	}
	if strings.Contains(errBuf.String(), "supersecret") {
		t.Fatalf("stderr leaked credentials: %q", errBuf.String())
	}
}

func TestMigrateCLIIsolatedSchemaLifecycle(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv(config.EnvTestDatabaseURL))
	if raw == "" {
		t.Skipf("%s not set; skipping migrate CLI integration test", config.EnvTestDatabaseURL)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	schema := fmt.Sprintf("nexus_migr_cli_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		adminPool.Close()
		t.Fatalf("CREATE SCHEMA: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
	})

	sep := "?"
	if strings.Contains(raw, "?") {
		sep = "&"
	}
	schemaURL := raw + sep + "search_path=" + schema
	t.Setenv(config.EnvTestDatabaseURL, schemaURL)

	var out, errBuf bytes.Buffer
	// --check before migration must fail with exit code 1.
	if code := runMigrate(ctx, []string{"--test-db", "--check"}, &out, &errBuf); code != 1 {
		t.Fatalf("--check before migration exit=%d, stderr=%s", code, errBuf.String())
	}

	// Concurrent migrate invocations against the same schema must all succeed cleanly.
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var o, e bytes.Buffer
			if code := runMigrate(ctx, []string{"--test-db"}, &o, &e); code != 0 {
				t.Errorf("concurrent migrate exit=%d, stderr=%s", code, e.String())
			}
		}()
	}
	wg.Wait()

	// --check after migration must succeed with exit code 0.
	out.Reset()
	errBuf.Reset()
	if code := runMigrate(ctx, []string{"--test-db", "--check"}, &out, &errBuf); code != 0 {
		t.Fatalf("--check after migration exit=%d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "schema compatible") {
		t.Fatalf("unexpected --check output: %q", out.String())
	}
}
