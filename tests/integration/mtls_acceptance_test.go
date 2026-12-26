package integration_test

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func requireTestDB(t *testing.T) string {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("NEXUSGRID_TEST_DATABASE_URL"))
	if raw == "" {
		if os.Getenv("CI") != "" || os.Getenv("NEXUSGRID_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal("NEXUSGRID_TEST_DATABASE_URL must be set in CI / required Postgres test mode")
		}
		t.Skip("NEXUSGRID_TEST_DATABASE_URL not set; skipping independent-process mTLS acceptance test")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("malformed NEXUSGRID_TEST_DATABASE_URL")
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" || dbName == "nexusgrid" || !strings.Contains(strings.ToLower(dbName), "test") {
		t.Fatalf("unsafe test database name %q (must be a dedicated test database)", dbName)
	}
	return raw
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func buildBin(t *testing.T, dir, pkg, name string) string {
	t.Helper()
	out := filepath.Join(dir, name+exeSuffix())
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = filepath.Join("..", "..")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, string(b))
	}
	return out
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

func waitForTCP(t *testing.T, addr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("controller did not listen on %s within %s", addr, timeout)
}

func openIsolatedIntegrationDB(t *testing.T) string {
	t.Helper()
	raw := requireTestDB(t)
	schema := fmt.Sprintf("nexus_int_%d", time.Now().UnixNano())

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if _, err := pool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		pool.Close()
		t.Fatalf("CREATE SCHEMA %s: %v", schema, err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		_, _ = pool.Exec(cleanCtx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		pool.Close()
	})

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestIndependentProcessMTLSAcceptance(t *testing.T) {
	dbURL := openIsolatedIntegrationDB(t)

	binDir := t.TempDir()
	ctrlBin := buildBin(t, binDir, "./cmd/controller", "controller")
	wrkBin := buildBin(t, binDir, "./cmd/worker", "worker")
	nexusBin := buildBin(t, binDir, "./cmd/nexus", "nexus")
	migBin := buildBin(t, binDir, "./cmd/migrate", "migrate")

	// 1. Run PostgreSQL migrations against the test DB.
	migCmd := exec.Command(migBin)
	migCmd.Env = append(os.Environ(), "NEXUSGRID_DATABASE_URL="+dbURL)
	if out, err := migCmd.CombinedOutput(); err != nil {
		t.Fatalf("migrate up: %v\n%s", err, string(out))
	}

	// 2. Provision PKI using nexus cert.
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	w1ID := "worker-1-" + suffix
	w2ID := "worker-2-" + suffix
	certDir := t.TempDir()
	runNexusCert := func(args ...string) {
		t.Helper()
		cmd := exec.Command(nexusBin, append([]string{"cert"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("nexus cert %v: %v\n%s", args, err, string(out))
		}
	}
	runNexusCert("init-ca", "--out-dir", certDir, "--days", "30")
	caCert := filepath.Join(certDir, "ca.crt")
	caKey := filepath.Join(certDir, "ca.key")
	runNexusCert("issue-controller", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--name", "controller", "--dns", "localhost", "--ip", "127.0.0.1")
	runNexusCert("issue-worker", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", w1ID)
	runNexusCert("issue-worker", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", w2ID)
	runNexusCert("issue-client", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", "client-1")
	runNexusCert("issue-client", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", "client-2")

	ctrlAddr := freeLoopbackAddr(t)
	startController := func() (*exec.Cmd, *bytes.Buffer) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, ctrlBin,
			"--listen", ctrlAddr,
			"--store", "postgres",
			"--security-mode", "mtls",
			"--tls-ca", caCert,
			"--tls-cert", filepath.Join(certDir, "controller.crt"),
			"--tls-key", filepath.Join(certDir, "controller.key"),
		)
		cmd.Env = append(os.Environ(), "NEXUSGRID_DATABASE_URL="+dbURL)
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start controller: %v", err)
		}
		waitForTCP(t, ctrlAddr, 10*time.Second)
		return cmd, &buf
	}

	startWorker := func(id string) (*exec.Cmd, *bytes.Buffer) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, wrkBin,
			"--controller", ctrlAddr,
			"--id", id,
			"--slots", "1",
			"--tls-ca", caCert,
			"--tls-cert", filepath.Join(certDir, id+".crt"),
			"--tls-key", filepath.Join(certDir, id+".key"),
			"--server-name", "localhost",
		)
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start worker %s: %v", id, err)
		}
		return cmd, &buf
	}

	ctrlCmd, ctrlLog := startController()
	w1Cmd, _ := startWorker(w1ID)
	w2Cmd, _ := startWorker(w2ID)

	// Wait briefly for workers to register.
	time.Sleep(1 * time.Second)

	// 3. Submit primary acceptance job as client-1.
	reqID := fmt.Sprintf("accept-primes-%d", time.Now().UnixNano())
	subCmd := exec.Command(nexusBin, "submit",
		"--controller", ctrlAddr,
		"--request-id", reqID,
		"--workload", "count_primes_v1",
		"--start", "1",
		"--end", "100000",
		"--chunk-size", "25000",
		"--wait",
		"--wait-timeout", "30s",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-1.crt"),
		"--tls-key", filepath.Join(certDir, "client-1.key"),
		"--server-name", "localhost",
	)
	subOutBytes, err := subCmd.CombinedOutput()
	subOut := string(subOutBytes)
	if err != nil {
		t.Fatalf("client-1 submit failed: %v\noutput:\n%s\ncontroller:\n%s", err, subOut, ctrlLog.String())
	}
	if !strings.Contains(subOut, "total=4") || !strings.Contains(subOut, "completed=4") ||
		!strings.Contains(subOut, "Final Aggregated Result: 9592") ||
		!strings.Contains(subOut, "JOB_STATE_COMPLETED") {
		t.Fatalf("unexpected primary acceptance output:\n%s", subOut)
	}

	jobIDMatch := regexp.MustCompile(`Job ID:\s+(\S+)`).FindStringSubmatch(subOut)
	if len(jobIDMatch) < 2 {
		t.Fatalf("failed to parse Job ID from output:\n%s", subOut)
	}
	jobID := jobIDMatch[1]

	// 4. Verify client-2 cannot inspect or cancel client-1's job.
	for _, action := range [][]string{
		{"get", "--job-id", jobID},
		{"cancel", "--job-id", jobID, "--reason", "unauthorized"},
	} {
		args := append(action,
			"--controller", ctrlAddr,
			"--tls-ca", caCert,
			"--tls-cert", filepath.Join(certDir, "client-2.crt"),
			"--tls-key", filepath.Join(certDir, "client-2.key"),
			"--server-name", "localhost",
		)
		out, err := exec.Command(nexusBin, args...).CombinedOutput()
		if err == nil {
			t.Fatalf("expected client-2 %s to fail, succeeded:\n%s", action[0], string(out))
		}
	}

	// 5. Verify unauthorized worker impersonation fails at startup (worker-2 cert with --id worker-1).
	spoofCmd := exec.Command(wrkBin,
		"--controller", ctrlAddr,
		"--id", w1ID,
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, w2ID+".crt"),
		"--tls-key", filepath.Join(certDir, w2ID+".key"),
		"--server-name", "localhost",
	)
	if out, err := spoofCmd.CombinedOutput(); err == nil {
		t.Fatalf("expected worker impersonation to fail, succeeded:\n%s", string(out))
	}

	// 6. Worker-loss recovery over mTLS + PostgreSQL:
	//    Submit 1..25,000,000, observe active task ownership, kill that worker mid-flight,
	//    verify lease/session expiry, redistribution to surviving worker, attempt_count >= 2, and 1,565,927.
	reqID2 := fmt.Sprintf("accept-loss-%d", time.Now().UnixNano())
	sub2OutBytes, err := exec.Command(nexusBin, "submit",
		"--controller", ctrlAddr,
		"--request-id", reqID2,
		"--workload", "count_primes_v1",
		"--start", "1",
		"--end", "25000000",
		"--chunk-size", "500000",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-1.crt"),
		"--tls-key", filepath.Join(certDir, "client-1.key"),
		"--server-name", "localhost",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("submit worker-loss job failed: %v\n%s", err, string(sub2OutBytes))
	}
	job2Match := regexp.MustCompile(`Job ID:\s+(\S+)`).FindStringSubmatch(string(sub2OutBytes))
	if len(job2Match) < 2 {
		t.Fatalf("failed to parse Job ID for worker-loss job:\n%s", string(sub2OutBytes))
	}
	job2ID := job2Match[1]

	var victimID, survivorID string
	var victimCmd *exec.Cmd
	obsDeadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(obsDeadline) {
		out, err := exec.Command(nexusBin, "get",
			"--controller", ctrlAddr,
			"--job-id", job2ID,
			"--tls-ca", caCert,
			"--tls-cert", filepath.Join(certDir, "client-1.crt"),
			"--tls-key", filepath.Join(certDir, "client-1.key"),
			"--server-name", "localhost",
		).CombinedOutput()
		if err == nil {
			s := string(out)
			if strings.Contains(s, "worker="+w1ID) {
				victimID, survivorID, victimCmd = w1ID, w2ID, w1Cmd
				break
			}
			if strings.Contains(s, "worker="+w2ID) {
				victimID, survivorID, victimCmd = w2ID, w1ID, w2Cmd
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if victimCmd == nil {
		t.Fatalf("did not observe active task ownership by either worker before completion")
	}

	// Forcibly terminate the worker owning an active task.
	if victimCmd.Process != nil {
		_ = victimCmd.Process.Kill()
		_, _ = victimCmd.Process.Wait()
	}

	// Wait for surviving worker to complete the job after lease/session expiry.
	job2FinalBytes, err := exec.Command(nexusBin, "get",
		"--controller", ctrlAddr,
		"--job-id", job2ID,
		"--wait",
		"--wait-timeout", "90s",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-1.crt"),
		"--tls-key", filepath.Join(certDir, "client-1.key"),
		"--server-name", "localhost",
	).CombinedOutput()
	job2Final := string(job2FinalBytes)
	if err != nil || !strings.Contains(job2Final, "Final Aggregated Result: 1565927") || !strings.Contains(job2Final, "JOB_STATE_COMPLETED") {
		t.Fatalf("worker-loss recovery job failed: %v\n%s\ncontroller:\n%s", err, job2Final, ctrlLog.String())
	}
	progMatch := regexp.MustCompile(`Progress: total=(\d+).*attempts=(\d+)`).FindStringSubmatch(job2Final)
	if len(progMatch) < 3 {
		t.Fatalf("failed to parse progress from worker-loss output:\n%s", job2Final)
	}
	if progMatch[1] == progMatch[2] {
		t.Fatalf("expected at least one retried task (attempts > total), got total=%s attempts=%s\n%s", progMatch[1], progMatch[2], job2Final)
	}
	if !strings.Contains(job2Final, "worker="+survivorID) {
		t.Fatalf("expected redistributed task ownership by surviving worker %s (victim=%s):\n%s", survivorID, victimID, job2Final)
	}

	// 7. Controller-crash recovery over mTLS + PostgreSQL:
	//    Restart victim worker so 2 workers are active, submit 1..25,000,000,
	//    observe active leases and unfinished job, kill controller, restart against same DB,
	//    verify recovery of original job ID, client-1 access, client-2 denial, and 1,565,927.
	victimRestartedCmd, _ := startWorker(victimID)
	defer func() {
		if victimRestartedCmd.Process != nil {
			_ = victimRestartedCmd.Process.Kill()
			_, _ = victimRestartedCmd.Process.Wait()
		}
	}()
	time.Sleep(500 * time.Millisecond)

	reqID3 := fmt.Sprintf("accept-crash-%d", time.Now().UnixNano())
	sub3OutBytes, err := exec.Command(nexusBin, "submit",
		"--controller", ctrlAddr,
		"--request-id", reqID3,
		"--workload", "count_primes_v1",
		"--start", "1",
		"--end", "25000000",
		"--chunk-size", "500000",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-1.crt"),
		"--tls-key", filepath.Join(certDir, "client-1.key"),
		"--server-name", "localhost",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("submit controller-crash job failed: %v\n%s", err, string(sub3OutBytes))
	}
	job3Match := regexp.MustCompile(`Job ID:\s+(\S+)`).FindStringSubmatch(string(sub3OutBytes))
	if len(job3Match) < 2 {
		t.Fatalf("failed to parse Job ID for controller-crash job:\n%s", string(sub3OutBytes))
	}
	job3ID := job3Match[1]

	sawActiveLeases := false
	crashObsDeadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(crashObsDeadline) {
		out, err := exec.Command(nexusBin, "get",
			"--controller", ctrlAddr,
			"--job-id", job3ID,
			"--tls-ca", caCert,
			"--tls-cert", filepath.Join(certDir, "client-1.crt"),
			"--tls-key", filepath.Join(certDir, "client-1.key"),
			"--server-name", "localhost",
		).CombinedOutput()
		if err == nil {
			s := string(out)
			if strings.Contains(s, "JOB_STATE_RUNNING") && strings.Contains(s, "TASK_STATE_LEASED") {
				sawActiveLeases = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !sawActiveLeases {
		t.Fatalf("did not observe active leases on unfinished job %s before controller crash", job3ID)
	}

	// Forcibly terminate controller while job3ID is actively running with leased tasks.
	if ctrlCmd.Process != nil {
		_ = ctrlCmd.Process.Kill()
		_, _ = ctrlCmd.Process.Wait()
	}

	// Restart controller against the exact same PostgreSQL database.
	ctrlCmd2, ctrlLog2 := startController()
	defer func() {
		if ctrlCmd2.Process != nil {
			_ = ctrlCmd2.Process.Kill()
			_, _ = ctrlCmd2.Process.Wait()
		}
	}()

	getAfterRestart, err := exec.Command(nexusBin, "get",
		"--controller", ctrlAddr,
		"--job-id", job3ID,
		"--wait",
		"--wait-timeout", "90s",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-1.crt"),
		"--tls-key", filepath.Join(certDir, "client-1.key"),
		"--server-name", "localhost",
	).CombinedOutput()
	job3Final := string(getAfterRestart)
	if err != nil || !strings.Contains(job3Final, "Final Aggregated Result: 1565927") || !strings.Contains(job3Final, "JOB_STATE_COMPLETED") {
		t.Fatalf("client-1 get after controller crash/restart failed: %v\n%s\ncontroller2:\n%s", err, job3Final, ctrlLog2.String())
	}

	if out, err := exec.Command(nexusBin, "get",
		"--controller", ctrlAddr,
		"--job-id", job3ID,
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-2.crt"),
		"--tls-key", filepath.Join(certDir, "client-2.key"),
		"--server-name", "localhost",
	).CombinedOutput(); err == nil {
		t.Fatalf("client-2 should not access job after controller restart:\n%s", string(out))
	}
}
