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
	"sync"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type managedProc struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	logs   *syncBuffer
	waitCh chan error
	once   sync.Once
}

func startManagedProc(t *testing.T, bin string, env []string, args ...string) *managedProc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(env) > 0 {
		cmd.Env = env
	}
	logs := &syncBuffer{}
	cmd.Stdout = logs
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start %s: %v", filepath.Base(bin), err)
	}
	p := &managedProc{
		cmd:    cmd,
		cancel: cancel,
		logs:   logs,
		waitCh: make(chan error, 1),
	}
	go func() {
		p.waitCh <- cmd.Wait()
	}()
	t.Cleanup(func() {
		_ = p.stop()
	})
	return p
}

func (p *managedProc) stop() error {
	var err error
	p.once.Do(func() {
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		if p.cancel != nil {
			p.cancel()
		}
		if p.waitCh != nil {
			err = <-p.waitCh
		}
	})
	return err
}

func dialWorkerServiceClient(t *testing.T, addr string, tlsCfg security.TLSConfig, workerID string) (nexusv1.WorkerServiceClient, *grpc.ClientConn) {
	t.Helper()
	loaded, _, err := security.LoadClientTLSConfig(tlsCfg, security.RoleWorker, workerID)
	if err != nil {
		t.Fatalf("LoadClientTLSConfig(worker=%s): %v", workerID, err)
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(credentials.NewTLS(loaded)),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(config.DefaultMaxMessageSize),
			grpc.MaxCallSendMsgSize(config.DefaultMaxMessageSize),
		),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient(worker=%s): %v", workerID, err)
	}
	return nexusv1.NewWorkerServiceClient(conn), conn
}

func dialJobServiceClient(t *testing.T, addr string, tlsCfg security.TLSConfig) (nexusv1.JobServiceClient, *grpc.ClientConn) {
	t.Helper()
	loaded, _, err := security.LoadClientTLSConfig(tlsCfg, security.RoleClient, "")
	if err != nil {
		t.Fatalf("LoadClientTLSConfig: %v", err)
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(credentials.NewTLS(loaded)),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(config.DefaultMaxMessageSize),
			grpc.MaxCallSendMsgSize(config.DefaultMaxMessageSize),
		),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	return nexusv1.NewJobServiceClient(conn), conn
}

func getAllJobDetails(ctx context.Context, client nexusv1.JobServiceClient, jobID string) (*nexusv1.GetJobResponse, error) {
	var full *nexusv1.GetJobResponse
	offset := int32(0)
	for {
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		resp, err := client.GetJob(callCtx, &nexusv1.GetJobRequest{
			JobId:      jobID,
			TaskOffset: offset,
			MaxTasks:   100,
		})
		cancel()
		if err != nil {
			return nil, err
		}
		if full == nil {
			full = resp
		} else {
			full.Tasks = append(full.Tasks, resp.GetTasks()...)
		}
		if !resp.GetTasksTruncated() || resp.GetNextTaskOffset() <= offset {
			break
		}
		offset = resp.GetNextTaskOffset()
	}
	return full, nil
}

func findActiveWorkerLease(resp *nexusv1.GetJobResponse, workerID string) (taskID, attemptID, sessionID string, ok bool) {
	if resp == nil {
		return "", "", "", false
	}
	for _, task := range resp.GetTasks() {
		if task.GetState() != nexusv1.TaskState_TASK_STATE_LEASED {
			continue
		}
		if task.GetWorkerId() != workerID || task.GetCurrentAttemptId() == "" {
			continue
		}
		for _, att := range task.GetAttempts() {
			if att.GetAttemptId() == task.GetCurrentAttemptId() &&
				att.GetWorkerId() == workerID &&
				att.GetState() == nexusv1.AttemptState_ATTEMPT_STATE_ACTIVE {
				return task.GetTaskId(), task.GetCurrentAttemptId(), task.GetSessionId(), true
			}
		}
	}
	return "", "", "", false
}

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
	barrierWrkBin := buildBin(t, binDir, "./tests/integration/testworker", "barrierworker")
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
	w3ID := "worker-3-" + suffix
	w4ID := "worker-4-" + suffix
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
	runNexusCert("issue-worker", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", w3ID)
	runNexusCert("issue-worker", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", w4ID)
	runNexusCert("issue-client", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", "client-1")
	runNexusCert("issue-client", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", "client-2")

	ctrlAddr := freeLoopbackAddr(t)
	startController := func() *managedProc {
		p := startManagedProc(t, ctrlBin,
			append(os.Environ(), "NEXUSGRID_DATABASE_URL="+dbURL),
			"--listen", ctrlAddr,
			"--store", "postgres",
			"--security-mode", "mtls",
			"--tls-ca", caCert,
			"--tls-cert", filepath.Join(certDir, "controller.crt"),
			"--tls-key", filepath.Join(certDir, "controller.key"),
		)
		waitForTCP(t, ctrlAddr, 10*time.Second)
		return p
	}

	startWorker := func(bin, id string, extraArgs ...string) *managedProc {
		args := []string{
			"--controller", ctrlAddr,
			"--id", id,
			"--slots", "1",
			"--tls-ca", caCert,
			"--tls-cert", filepath.Join(certDir, id+".crt"),
			"--tls-key", filepath.Join(certDir, id+".key"),
			"--server-name", "localhost",
		}
		args = append(args, extraArgs...)
		return startManagedProc(t, bin, nil, args...)
	}

	ctrlProc := startController()
	w1Proc := startWorker(wrkBin, w1ID)
	w2Proc := startWorker(wrkBin, w2ID)

	client1TLS := security.TLSConfig{
		CAFile:     caCert,
		CertFile:   filepath.Join(certDir, "client-1.crt"),
		KeyFile:    filepath.Join(certDir, "client-1.key"),
		ServerName: "localhost",
	}
	jobClient, jobConn := dialJobServiceClient(t, ctrlAddr, client1TLS)
	defer func() { _ = jobConn.Close() }()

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
		t.Fatalf("client-1 submit failed: %v\noutput:\n%s\ncontroller:\n%s", err, subOut, ctrlProc.logs.String())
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
	//    Stop w1 and start w3 (a deterministic barrier worker) alongside w2 (cmd/worker).
	//    w3's first task execution blocks until a release file is created (never created for the victim),
	//    submit 1..25,000,000, verify active lease + attempt ownership via typed gRPC, kill w3 mid-flight,
	//    and verify lease/session expiry, redistribution to w2, attempt_count >= 2, and 1,565,927.
	_ = w1Proc.stop()
	victimID, survivorID := w3ID, w2ID
	victimBarrierFile := filepath.Join(t.TempDir(), "victim-release.flag")
	victimProc := startWorker(barrierWrkBin, victimID, "--barrier-file", victimBarrierFile)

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

	var victimTaskID, victimAttemptID, victimSessionID string
	obsDeadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(obsDeadline) {
		resp, err := getAllJobDetails(context.Background(), jobClient, job2ID)
		if err == nil {
			if tid, aid, sid, ok := findActiveWorkerLease(resp, victimID); ok {
				victimTaskID, victimAttemptID, victimSessionID = tid, aid, sid
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if victimTaskID == "" || victimAttemptID == "" {
		t.Fatalf("did not observe active task lease by victim worker %s before timeout\ncontroller:\n%s\nvictim:\n%s",
			victimID, ctrlProc.logs.String(), victimProc.logs.String())
	}
	t.Logf("worker-loss fault injection: victim=%s session=%s task=%s attempt=%s",
		victimID, victimSessionID, victimTaskID, victimAttemptID)

	// Forcibly terminate the victim worker while its attempt is blocked in Execute.
	_ = victimProc.stop()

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
		t.Fatalf("worker-loss recovery job failed: %v\n%s\ncontroller:\n%s", err, job2Final, ctrlProc.logs.String())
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

	// Authoritative typed gRPC verification of worker-loss recovery invariants.
	job2Details, err := getAllJobDetails(context.Background(), jobClient, job2ID)
	if err != nil {
		t.Fatalf("GetJob(%s) after recovery failed: %v", job2ID, err)
	}
	if job2Details.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
		t.Fatalf("expected JOB_STATE_COMPLETED, got %v", job2Details.GetState())
	}
	if job2Details.GetProgress().GetTotalTasks() != 50 || job2Details.GetProgress().GetCompletedTasks() != 50 {
		t.Fatalf("expected 50/50 completed tasks, got %d/%d",
			job2Details.GetProgress().GetCompletedTasks(), job2Details.GetProgress().GetTotalTasks())
	}
	if job2Details.GetProgress().GetTotalAttempts() <= 50 {
		t.Fatalf("expected total attempts > 50, got %d", job2Details.GetProgress().GetTotalAttempts())
	}
	if got := job2Details.GetResult().GetCountPrimes().GetPrimeCount(); got != 1565927 {
		t.Fatalf("expected aggregate prime count 1565927, got %d", got)
	}

	var recoveredTask *nexusv1.TaskStatus
	for _, task := range job2Details.GetTasks() {
		completedAttempts := 0
		for _, att := range task.GetAttempts() {
			if att.GetState() == nexusv1.AttemptState_ATTEMPT_STATE_COMPLETED {
				completedAttempts++
			}
		}
		if completedAttempts != 1 {
			t.Fatalf("task %s expected exactly 1 completed attempt (no duplicate/stale acceptance), got %d", task.GetTaskId(), completedAttempts)
		}
		if task.GetTaskId() == victimTaskID {
			recoveredTask = task
		}
	}
	if recoveredTask == nil {
		t.Fatalf("victim task %s not found in GetJob response", victimTaskID)
	}
	if recoveredTask.GetState() != nexusv1.TaskState_TASK_STATE_COMPLETED {
		t.Fatalf("victim task %s expected TASK_STATE_COMPLETED, got %v", victimTaskID, recoveredTask.GetState())
	}
	if recoveredTask.GetWorkerId() != survivorID {
		t.Fatalf("victim task %s expected reassignment to survivor %s, got %s", victimTaskID, survivorID, recoveredTask.GetWorkerId())
	}
	if recoveredTask.GetCurrentAttemptId() == "" || recoveredTask.GetCurrentAttemptId() == victimAttemptID {
		t.Fatalf("victim task %s expected new attempt ID != %s, got %s", victimTaskID, victimAttemptID, recoveredTask.GetCurrentAttemptId())
	}
	if recoveredTask.GetAttemptCount() < 2 || len(recoveredTask.GetAttempts()) < 2 {
		t.Fatalf("victim task %s expected >= 2 attempts, got attempt_count=%d len(attempts)=%d",
			victimTaskID, recoveredTask.GetAttemptCount(), len(recoveredTask.GetAttempts()))
	}

	var sawExpiredOriginal, sawCompletedSurvivor bool
	for _, att := range recoveredTask.GetAttempts() {
		if att.GetAttemptId() == victimAttemptID {
			if att.GetState() == nexusv1.AttemptState_ATTEMPT_STATE_COMPLETED {
				t.Fatalf("stale victim attempt %s must not be marked COMPLETED", victimAttemptID)
			}
			if att.GetState() == nexusv1.AttemptState_ATTEMPT_STATE_EXPIRED {
				sawExpiredOriginal = true
			}
		} else if att.GetState() == nexusv1.AttemptState_ATTEMPT_STATE_COMPLETED {
			if att.GetWorkerId() != survivorID {
				t.Fatalf("recovered attempt %s expected worker %s, got %s", att.GetAttemptId(), survivorID, att.GetWorkerId())
			}
			sawCompletedSurvivor = true
		}
	}
	if !sawExpiredOriginal {
		t.Fatalf("expected original victim attempt %s to be marked ATTEMPT_STATE_EXPIRED", victimAttemptID)
	}
	if !sawCompletedSurvivor {
		t.Fatalf("expected a new completed attempt by survivor %s on task %s", survivorID, victimTaskID)
	}
	t.Logf("worker-loss recovery verified: task=%s original_attempt=%s -> recovered_attempt=%s (attempts=%d, total_attempts=%d)",
		victimTaskID, victimAttemptID, recoveredTask.GetCurrentAttemptId(),
		recoveredTask.GetAttemptCount(), job2Details.GetProgress().GetTotalAttempts())

	// Explicitly attempt to submit a stale result for the expired victim attempt and verify rejection.
	victimWorkerTLS := security.TLSConfig{
		CAFile:     caCert,
		CertFile:   filepath.Join(certDir, victimID+".crt"),
		KeyFile:    filepath.Join(certDir, victimID+".key"),
		ServerName: "localhost",
	}
	victimWrkClient, victimWrkConn := dialWorkerServiceClient(t, ctrlAddr, victimWorkerTLS, victimID)
	defer func() { _ = victimWrkConn.Close() }()

	staleCtx, staleCancel := context.WithTimeout(context.Background(), 5*time.Second)
	staleResp, staleErr := victimWrkClient.ReportResult(staleCtx, &nexusv1.ReportResultRequest{
		WorkerId:  victimID,
		SessionId: victimSessionID,
		TaskId:    victimTaskID,
		AttemptId: victimAttemptID,
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{
				Output: &nexusv1.TaskResult_CountPrimes{
					CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 999999},
				},
			},
		},
	})
	staleCancel()
	if staleErr == nil && staleResp.GetAccepted() {
		t.Fatalf("expected stale ReportResult for expired attempt %s to be rejected, but it was accepted", victimAttemptID)
	}
	t.Logf("stale-result rejection verified: attempt=%s err=%v accepted=%v reason=%q",
		victimAttemptID, staleErr, staleResp.GetAccepted(), staleResp.GetRejectionReason())

	job2AfterStale, err := getAllJobDetails(context.Background(), jobClient, job2ID)
	if err != nil {
		t.Fatalf("GetJob(%s) after stale result attempt failed: %v", job2ID, err)
	}
	if got := job2AfterStale.GetResult().GetCountPrimes().GetPrimeCount(); got != 1565927 {
		t.Fatalf("stale result altered final aggregate: expected 1565927, got %d", got)
	}
	for _, task := range job2AfterStale.GetTasks() {
		if task.GetTaskId() == victimTaskID {
			if task.GetWorkerId() != survivorID || task.GetCurrentAttemptId() != recoveredTask.GetCurrentAttemptId() {
				t.Fatalf("stale result altered recovered task %s: worker=%s attempt=%s",
					victimTaskID, task.GetWorkerId(), task.GetCurrentAttemptId())
			}
		}
	}

	// 7. Controller-crash recovery over mTLS + PostgreSQL:
	//    Ensure w4 (barrier worker) claims a task of job3 and blocks on crashBarrierFile,
	//    bring w2 back online so 2 workers are active, verify active lease on an unfinished
	//    job via typed gRPC, kill controller, restart against same DB, release barrier, and
	//    verify recovery of original job ID, client-1 access, client-2 denial, and 1,565,927.
	_ = w2Proc.stop()
	crashWorkerID := w4ID
	crashBarrierFile := filepath.Join(t.TempDir(), "crash-release.flag")
	crashWorkerProc := startWorker(barrierWrkBin, crashWorkerID, "--barrier-file", crashBarrierFile)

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

	var crashTaskID, crashAttemptID string
	crashObsDeadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(crashObsDeadline) {
		resp, err := getAllJobDetails(context.Background(), jobClient, job3ID)
		if err == nil && resp.GetState() == nexusv1.JobState_JOB_STATE_RUNNING {
			if tid, aid, _, ok := findActiveWorkerLease(resp, crashWorkerID); ok {
				crashTaskID, crashAttemptID = tid, aid
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if crashTaskID == "" {
		resp, gerr := getAllJobDetails(context.Background(), jobClient, job3ID)
		t.Fatalf("did not observe active lease on unfinished job %s before controller crash (getErr=%v state=%v progress=%+v)\ncrashWorker:\n%s\ncontroller:\n%s",
			job3ID, gerr, resp.GetState(), resp.GetProgress(), crashWorkerProc.logs.String(), ctrlProc.logs.String())
	}
	_ = startWorker(wrkBin, survivorID)
	t.Logf("controller-crash fault injection: job=%s active_task=%s active_attempt=%s", job3ID, crashTaskID, crashAttemptID)

	// Forcibly terminate controller while job3ID is actively running with leased tasks.
	_ = ctrlProc.stop()

	// Restart controller against the exact same PostgreSQL database, then release the barrier.
	ctrlProc2 := startController()
	if err := os.WriteFile(crashBarrierFile, []byte("release\n"), 0o600); err != nil {
		t.Fatalf("write crash release flag: %v", err)
	}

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
		t.Fatalf("client-1 get after controller crash/restart failed: %v\n%s\ncontroller2:\n%s", err, job3Final, ctrlProc2.logs.String())
	}

	jobClient2, jobConn2 := dialJobServiceClient(t, ctrlAddr, client1TLS)
	defer func() { _ = jobConn2.Close() }()
	job3Details, err := getAllJobDetails(context.Background(), jobClient2, job3ID)
	if err != nil {
		t.Fatalf("GetJob(%s) after controller restart failed: %v", job3ID, err)
	}
	if job3Details.GetJobId() != job3ID || job3Details.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
		t.Fatalf("expected recovered job %s in JOB_STATE_COMPLETED, got id=%s state=%v", job3ID, job3Details.GetJobId(), job3Details.GetState())
	}
	if job3Details.GetProgress().GetCompletedTasks() != 50 || job3Details.GetResult().GetCountPrimes().GetPrimeCount() != 1565927 {
		t.Fatalf("unexpected recovered job3 outcome: completed=%d aggregate=%d",
			job3Details.GetProgress().GetCompletedTasks(), job3Details.GetResult().GetCountPrimes().GetPrimeCount())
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

func TestWorkerRestartAfterExpiryPostgres(t *testing.T) {
	dbURL := openIsolatedIntegrationDB(t)

	binDir := t.TempDir()
	ctrlBin := buildBin(t, binDir, "./cmd/controller", "controller")
	wrkBin := buildBin(t, binDir, "./cmd/worker", "worker")
	nexusBin := buildBin(t, binDir, "./cmd/nexus", "nexus")
	migBin := buildBin(t, binDir, "./cmd/migrate", "migrate")

	migCmd := exec.Command(migBin)
	migCmd.Env = append(os.Environ(), "NEXUSGRID_DATABASE_URL="+dbURL)
	if out, err := migCmd.CombinedOutput(); err != nil {
		t.Fatalf("migrate up: %v\n%s", err, string(out))
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	w1ID := "worker-restart-" + suffix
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
	runNexusCert("issue-client", "--ca-cert", caCert, "--ca-key", caKey, "--out-dir", certDir, "--id", "client-1")

	ctrlAddr := freeLoopbackAddr(t)
	_ = startManagedProc(t, ctrlBin,
		append(os.Environ(), "NEXUSGRID_DATABASE_URL="+dbURL),
		"--listen", ctrlAddr,
		"--store", "postgres",
		"--security-mode", "mtls",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "controller.crt"),
		"--tls-key", filepath.Join(certDir, "controller.key"),
	)
	waitForTCP(t, ctrlAddr, 10*time.Second)

	w1TLS := security.TLSConfig{
		CAFile:     caCert,
		CertFile:   filepath.Join(certDir, w1ID+".crt"),
		KeyFile:    filepath.Join(certDir, w1ID+".key"),
		ServerName: "localhost",
	}
	wrkClient, wrkConn := dialWorkerServiceClient(t, ctrlAddr, w1TLS, w1ID)
	defer func() { _ = wrkConn.Close() }()

	// 1. Register an initial session for w1ID with an explicit registration_id.
	oldRegID := w1ID + "-reg-initial"
	regCtx, regCancel := context.WithTimeout(context.Background(), 5*time.Second)
	regResp, err := wrkClient.RegisterWorker(regCtx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           w1ID,
		SupportedWorkloads: []string{"count_primes_v1"},
		AvailableSlots:     1,
		RegistrationId:     oldRegID,
	})
	regCancel()
	if err != nil || regResp.GetSessionId() == "" {
		t.Fatalf("initial RegisterWorker failed: resp=%v err=%v", regResp, err)
	}

	// 2. Wait for the initial session to expire in PostgreSQL (sweeper marks it inactive).
	expired := false
	expDeadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(expDeadline) {
		cctx, ccancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, rerr := wrkClient.RegisterWorker(cctx, &nexusv1.RegisterWorkerRequest{
			WorkerId:           w1ID,
			SupportedWorkloads: []string{"count_primes_v1"},
			AvailableSlots:     1,
			RegistrationId:     oldRegID,
		})
		ccancel()
		if status.Code(rerr) == codes.FailedPrecondition {
			expired = true
			break
		}
		time.Sleep(1 * time.Second)
	}
	if !expired {
		t.Fatalf("initial session %s did not expire in PostgreSQL within timeout", regResp.GetSessionId())
	}

	// 3. Start the real worker binary with the same authenticated w1ID; it must register and complete a job.
	_ = startManagedProc(t, wrkBin, nil,
		"--controller", ctrlAddr,
		"--id", w1ID,
		"--slots", "1",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, w1ID+".crt"),
		"--tls-key", filepath.Join(certDir, w1ID+".key"),
		"--server-name", "localhost",
	)

	sub1Out, err := exec.Command(nexusBin, "submit",
		"--controller", ctrlAddr,
		"--request-id", "restart-pg-1-"+suffix,
		"--workload", "count_primes_v1",
		"--start", "1",
		"--end", "100000",
		"--chunk-size", "100000",
		"--wait",
		"--wait-timeout", "30s",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-1.crt"),
		"--tls-key", filepath.Join(certDir, "client-1.key"),
		"--server-name", "localhost",
	).CombinedOutput()
	if err != nil || !strings.Contains(string(sub1Out), "Final Aggregated Result: 9592") {
		t.Fatalf("restarted worker failed to complete job1: %v\n%s", err, string(sub1Out))
	}

	// 4. Replay the old registration_id; controller must reject it without revoking the newer active session.
	replayCtx, replayCancel := context.WithTimeout(context.Background(), 5*time.Second)
	_, replayErr := wrkClient.RegisterWorker(replayCtx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           w1ID,
		SupportedWorkloads: []string{"count_primes_v1"},
		AvailableSlots:     1,
		RegistrationId:     oldRegID,
	})
	replayCancel()
	if status.Code(replayErr) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition when replaying old registration_id %q, got %v", oldRegID, replayErr)
	}

	sub2Out, err := exec.Command(nexusBin, "submit",
		"--controller", ctrlAddr,
		"--request-id", "restart-pg-2-"+suffix,
		"--workload", "count_primes_v1",
		"--start", "1",
		"--end", "100000",
		"--chunk-size", "100000",
		"--wait",
		"--wait-timeout", "30s",
		"--tls-ca", caCert,
		"--tls-cert", filepath.Join(certDir, "client-1.crt"),
		"--tls-key", filepath.Join(certDir, "client-1.key"),
		"--server-name", "localhost",
	).CombinedOutput()
	if err != nil || !strings.Contains(string(sub2Out), "Final Aggregated Result: 9592") {
		t.Fatalf("restarted worker session was disrupted after old registration_id replay: %v\n%s", err, string(sub2Out))
	}
}
