package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/store/postgres"
	"github.com/ByteCraft0/NexusGrid/internal/store/storetest"
	"github.com/ByteCraft0/NexusGrid/internal/worker"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"github.com/jackc/pgx/v5/pgxpool"
)

var testSchemaSeq atomic.Uint64

func requireTestDatabaseURL(t *testing.T) string {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv(config.EnvTestDatabaseURL))
	if raw == "" {
		if os.Getenv("CI") != "" || os.Getenv("NEXUSGRID_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatalf("%s must be set in CI / required Postgres test mode", config.EnvTestDatabaseURL)
		}
		t.Skipf("%s is not set; skipping real PostgreSQL integration test", config.EnvTestDatabaseURL)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("malformed %s", config.EnvTestDatabaseURL)
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	// Safety guard: never allow destructive test cleanup against the development database.
	if dbName == "" || dbName == "nexusgrid" || !strings.Contains(strings.ToLower(dbName), "test") {
		t.Fatalf("unsafe test database name %q in %s (must be a dedicated test database such as nexusgrid_test)", dbName, config.EnvTestDatabaseURL)
	}
	return raw
}

func openTestSchema(t *testing.T) (config.DatabaseConfig, string) {
	t.Helper()
	dbURL := requireTestDatabaseURL(t)
	schema := fmt.Sprintf("nexus_test_%d_%d", time.Now().UnixNano(), testSchemaSeq.Add(1))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		adminPool.Close()
		t.Fatalf("create isolated schema %s: %v", schema, err)
	}

	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		_, _ = adminPool.Exec(cleanCtx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
	})

	poolCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string)
	}
	poolCfg.ConnConfig.RuntimeParams["search_path"] = schema
	migrPool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig: %v", err)
	}
	if _, err := postgres.Migrate(ctx, migrPool); err != nil {
		migrPool.Close()
		t.Fatalf("Migrate: %v", err)
	}
	migrPool.Close()

	dbCfg := config.DefaultDatabaseConfig()
	dbCfg.URL = dbURL
	return dbCfg, schema
}

func TestPostgresStoreContractSuite(t *testing.T) {
	storetest.RunDistributedStoreContractSuite(t, func(t *testing.T, limits store.StoreLimits) store.DistributedStore {
		t.Helper()
		dbCfg, schema := openTestSchema(t)
		st, err := postgres.NewPostgresStore(context.Background(), postgres.Options{
			Database: dbCfg,
			Limits:   limits,
			Schema:   schema,
		})
		if err != nil {
			t.Fatalf("NewPostgresStore: %v", err)
		}
		t.Cleanup(func() {
			_ = st.Close()
		})
		return st
	})
}

func TestPostgresMigrationsAndCompatibility(t *testing.T) {
	dbURL := requireTestDatabaseURL(t)
	schema := fmt.Sprintf("nexus_migr_%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer adminPool.Close()

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		t.Fatalf("CREATE SCHEMA: %v", err)
	}
	defer func() {
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
	}()

	poolCfg, _ := pgxpool.ParseConfig(dbURL)
	poolCfg.ConnConfig.RuntimeParams = map[string]string{"search_path": schema}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("NewWithConfig: %v", err)
	}
	defer pool.Close()

	// Unmigrated schema must fail compatibility check.
	if _, err := postgres.CheckSchemaCompatibility(ctx, pool); !errors.Is(err, postgres.ErrSchemaNotMigrated) {
		t.Fatalf("expected ErrSchemaNotMigrated, got %v", err)
	}

	// First Migrate applies v1, v2, v3, and v4.
	st1, err := postgres.Migrate(ctx, pool)
	if err != nil || st1.CurrentVersion != 4 || len(st1.Applied) != 4 {
		t.Fatalf("first Migrate = (%+v, %v)", st1, err)
	}

	// Repeated Migrate is a safe no-op.
	st2, err := postgres.Migrate(ctx, pool)
	if err != nil || st2.CurrentVersion != 4 || len(st2.Applied) != 0 {
		t.Fatalf("second Migrate = (%+v, %v)", st2, err)
	}

	// Compatibility check passes.
	ver, err := postgres.CheckSchemaCompatibility(ctx, pool)
	if err != nil || ver != 4 {
		t.Fatalf("CheckSchemaCompatibility = (%d, %v)", ver, err)
	}

	// Unsupported future version is rejected.
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (version, name) VALUES (999, 'future_schema')`); err != nil {
		t.Fatalf("insert future migration: %v", err)
	}
	if _, err := postgres.CheckSchemaCompatibility(ctx, pool); !errors.Is(err, postgres.ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on check, got %v", err)
	}
	if _, err := postgres.Migrate(ctx, pool); !errors.Is(err, postgres.ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on migrate, got %v", err)
	}
}

func TestPostgresSingleControllerAuthorityAndFencing(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st1, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		HolderID: "ctrl-1",
	})
	if err != nil {
		t.Fatalf("NewPostgresStore ctrl-1: %v", err)
	}
	defer st1.Close()

	// Second concurrent controller must be rejected.
	_, err = postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		HolderID: "ctrl-2",
	})
	if !errors.Is(err, store.ErrControllerFenced) {
		t.Fatalf("expected ErrControllerFenced for second controller, got %v", err)
	}

	// Simulate loss of authority-holding connection on ctrl-1.
	if err := st1.SimulateAuthorityConnectionLoss(ctx); err != nil {
		t.Fatalf("SimulateAuthorityConnectionLoss: %v", err)
	}
	if !st1.IsAuthorityLost() {
		t.Fatal("expected IsAuthorityLost() == true")
	}

	// Stale ctrl-1 must refuse authoritative mutations.
	if _, err := st1.NextJobID(); !errors.Is(err, store.ErrControllerFenced) {
		t.Fatalf("expected ErrControllerFenced on stale ctrl-1, got %v", err)
	}

	// New controller ctrl-2 can now acquire authority and advance epoch.
	st2, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		HolderID: "ctrl-2",
	})
	if err != nil {
		t.Fatalf("NewPostgresStore ctrl-2 after ctrl-1 loss: %v", err)
	}
	defer st2.Close()
	if st2.AuthorityEpoch() <= st1.AuthorityEpoch() {
		t.Fatalf("expected ctrl-2 epoch (%d) > ctrl-1 epoch (%d)", st2.AuthorityEpoch(), st1.AuthorityEpoch())
	}
}

func TestPostgresDatabaseConstraintsAndUnavailableHandling(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}

	// Verify unique completed-attempt constraint at SQL level.
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 100, ChunkSize: 100}
	parts, _ := w.Partition("job-sql-1", spec)
	job := &domain.Job{
		ID: "job-sql-1", RequestID: "req-sql-1", Workload: w.ID(), WorkloadVersion: w.Version(),
		Input: spec, State: domain.JobStateRunning,
	}
	tasks := []*domain.Task{{
		ID: parts[0].ID, JobID: "job-sql-1", Ordinal: 0, Workload: w.ID(), Input: parts[0].Input, State: domain.TaskStatePending,
	}}
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-sql-1", Fingerprint: "fp", Job: job, Tasks: tasks,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	// Insert two completed attempts for the same task directly -> unique partial index must reject the second.
	_, err = st.Pool().Exec(ctx, `
		INSERT INTO attempts (attempt_id, job_id, task_id, attempt_number, worker_id, session_id, slot_id, claim_id, state, lease_expires_at, hard_deadline, created_at, updated_at)
		VALUES ('att-1', 'job-sql-1', $1, 1, 'w1', 's1', 'sl1', 'c1', 'completed', now(), now(), now(), now())
	`, string(parts[0].ID))
	if err != nil {
		t.Fatalf("insert first completed attempt: %v", err)
	}
	_, err = st.Pool().Exec(ctx, `
		INSERT INTO attempts (attempt_id, job_id, task_id, attempt_number, worker_id, session_id, slot_id, claim_id, state, lease_expires_at, hard_deadline, created_at, updated_at)
		VALUES ('att-2', 'job-sql-1', $1, 2, 'w1', 's1', 'sl1', 'c2', 'completed', now(), now(), now(), now())
	`, string(parts[0].ID))
	if err == nil {
		t.Fatal("expected unique partial index idx_attempts_one_completed_per_task to reject second completed attempt")
	}

	// Closing store (simulating DB unavailable) must return ErrDatabaseUnavailable / ErrControllerFenced, never fallback.
	_ = st.Close()
	if _, err := st.GetJob("job-sql-1"); !errors.Is(err, store.ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable after close, got %v", err)
	}
}

func TestPostgresRestartRecoveryScenarios(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	policy := config.RetryPolicy{MaxAttempts: 3, RetryDelays: []time.Duration{200 * time.Millisecond, 500 * time.Millisecond}}
	st1, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database:       dbCfg,
		Schema:         schema,
		Limits:         store.StoreLimits{RetryPolicy: policy},
		SessionTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore st1: %v", err)
	}
	defer st1.Close()

	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 300, ChunkSize: 100} // 3 tasks
	parts, _ := w.Partition("job-rec", spec)
	tasks := make([]*domain.Task, 0, len(parts))
	for _, p := range parts {
		tasks = append(tasks, &domain.Task{
			ID: p.ID, JobID: "job-rec", Ordinal: p.Ordinal, Workload: w.ID(), Input: p.Input, State: domain.TaskStatePending,
		})
	}
	job := &domain.Job{
		ID: "job-rec", RequestID: "req-rec", Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStatePending,
	}
	if _, _, err := st1.SubmitJob(store.SubmitJobParams{
		RequestID: "req-rec", Fingerprint: "fp-rec", Job: job, Tasks: tasks,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	sess, _, err := st1.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w1", RegistrationID: "reg-1", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 3,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// Task 0: completed before crash.
	c0, _ := st1.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "c0",
		SupportedWorkloads: []domain.WorkloadID{w.ID()}, LeaseDuration: 10 * time.Second, AttemptDeadline: 30 * time.Second, SessionTimeout: 10 * time.Second,
	})
	r0, _ := w.Execute(ctx, c0.Task.Input)
	if _, err := st1.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: r0, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil {
		t.Fatalf("ReportResult task 0: %v", err)
	}

	// Task 1: active with short lease that will expire before restart.
	c1, _ := st1.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{w.ID()}, LeaseDuration: 50 * time.Millisecond, AttemptDeadline: 10 * time.Second, SessionTimeout: 10 * time.Second,
	})

	// Task 2: active with long unexpired lease.
	c2, _ := st1.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s2", ClaimID: "c2",
		SupportedWorkloads: []domain.WorkloadID{w.ID()}, LeaseDuration: 15 * time.Second, AttemptDeadline: 30 * time.Second, SessionTimeout: 10 * time.Second,
	})

	// Close st1 (crash/restart) and wait for c1's short lease to expire.
	_ = st1.Close()
	time.Sleep(100 * time.Millisecond)

	// Restart controller store st2 against same schema.
	st2, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database:       dbCfg,
		Schema:         schema,
		Limits:         store.StoreLimits{RetryPolicy: policy},
		SessionTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore st2: %v", err)
	}
	defer st2.Close()

	// Task 0 must still be completed with its result preserved.
	t0After, err := st2.GetTask(c0.Task.ID)
	if err != nil || t0After.State != domain.TaskStateCompleted || t0After.Result == nil {
		t.Fatalf("task 0 not preserved: (%+v, %v)", t0After, err)
	}

	// Task 1's expired attempt must be expired & task 1 scheduled for retry (pending with RetryReadyAt).
	t1After, err := st2.GetTask(c1.Task.ID)
	if err != nil || t1After.State != domain.TaskStatePending || t1After.AttemptCount != 1 || t1After.RetryReadyAt == nil {
		t.Fatalf("task 1 not recovered for retry: (%+v, %v)", t1After, err)
	}

	// Task 2's unexpired lease must still be active and completable!
	r2, _ := w.Execute(ctx, c2.Task.Input)
	if _, err := st2.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c2.Task.ID, AttemptID: c2.Attempt.ID,
		Result: r2, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil {
		t.Fatalf("ReportResult task 2 after restart: %v", err)
	}

	// Replay of task 0's result after restart must be deduplicated cleanly.
	dup0, err := st2.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: r0, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	})
	if err != nil || !dup0 {
		t.Fatalf("ReportResult replay task 0 after restart = (%v, %v)", dup0, err)
	}

	// Wait for task 1's retry_ready_at, claim attempt 2, and complete job.
	time.Sleep(220 * time.Millisecond)
	c1Retry, err := st2.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s1", ClaimID: "c1-retry",
		SupportedWorkloads: []domain.WorkloadID{w.ID()}, LeaseDuration: 10 * time.Second, AttemptDeadline: 30 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || c1Retry.NoWork || c1Retry.Task.ID != c1.Task.ID || c1Retry.Attempt.AttemptNumber != 2 {
		t.Fatalf("ClaimTask retry = (%+v, %v)", c1Retry, err)
	}
	r1, _ := w.Execute(ctx, c1Retry.Task.Input)
	if _, err := st2.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c1Retry.Task.ID, AttemptID: c1Retry.Attempt.ID,
		Result: r1, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil {
		t.Fatalf("ReportResult task 1 retry: %v", err)
	}

	finalJob, err := st2.GetJob("job-rec")
	if err != nil || finalJob.State != domain.JobStateCompleted {
		t.Fatalf("finalJob = (%+v, %v)", finalJob, err)
	}
	// NextJobID must advance past existing job!
	nextID, err := st2.NextJobID()
	if err != nil || nextID == "job-000001" {
		// Note: job-rec didn't use NextJobID, but Recover advances next_val >= COUNT(*) = 1 -> NextJobID returns job-000002.
		t.Fatalf("NextJobID after restart = (%q, %v)", nextID, err)
	}
}

func TestPostgresPrimaryAcceptance100kCrashAndRestart(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}

	cfg := config.DefaultControllerConfig()
	cfg.ListenAddr = "127.0.0.1:9090"
	cfg.StoreBackend = config.StoreBackendPostgres
	cfg.Database = dbCfg
	cfg.HeartbeatInterval = 400 * time.Millisecond
	cfg.SessionTimeout = 2 * time.Second
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   600 * time.Millisecond,
		RenewalInterval: 200 * time.Millisecond,
		AttemptDeadline: 30 * time.Second,
	}

	st1, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database:       dbCfg,
		Schema:         schema,
		SessionTimeout: cfg.SessionTimeout,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore st1: %v", err)
	}
	defer st1.Close()
	srv1, err := controller.NewServer(cfg, st1, reg)
	if err != nil {
		_ = st1.Close()
		t.Fatalf("NewServer srv1: %v", err)
	}
	lis1, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = st1.Close()
		t.Fatalf("net.Listen 1: %v", err)
	}
	if err := srv1.StartWithListener(lis1); err != nil {
		_ = lis1.Close()
		_ = st1.Close()
		t.Fatalf("srv1.StartWithListener: %v", err)
	}

	// Submit 1..100,000, chunk 25,000 (4 tasks, expected 9,592).
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 100000, ChunkSize: 25000}
	jobID, err := st1.NextJobID()
	if err != nil {
		t.Fatalf("NextJobID: %v", err)
	}
	parts, _ := w.Partition(jobID, spec)
	tasks := make([]*domain.Task, 0, len(parts))
	for _, p := range parts {
		tasks = append(tasks, &domain.Task{
			ID: p.ID, JobID: jobID, Ordinal: p.Ordinal, Workload: w.ID(), Input: p.Input, State: domain.TaskStatePending,
		})
	}
	job := &domain.Job{
		ID: jobID, RequestID: "req-primary-100k", Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStatePending,
	}
	if _, _, err := st1.SubmitJob(store.SubmitJobParams{
		RequestID: "req-primary-100k", Fingerprint: "fp-100k", Job: job, Tasks: tasks,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	// Complete task 0 and claim task 1 as an active unfinished attempt before crash.
	sess, _, err := st1.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-precrash", RegistrationID: "reg-precrash", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 2,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	c0, err := st1.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "c0",
		SupportedWorkloads: []domain.WorkloadID{w.ID()}, LeaseDuration: cfg.Lease.LeaseDuration, AttemptDeadline: cfg.Lease.AttemptDeadline, SessionTimeout: cfg.SessionTimeout,
	})
	if err != nil || c0.NoWork {
		t.Fatalf("ClaimTask 0: (%+v, %v)", c0, err)
	}
	r0, _ := w.Execute(ctx, c0.Task.Input)
	if _, err := st1.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: r0, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil {
		t.Fatalf("ReportResult 0: %v", err)
	}
	c1, err := st1.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{w.ID()}, LeaseDuration: cfg.Lease.LeaseDuration, AttemptDeadline: cfg.Lease.AttemptDeadline, SessionTimeout: cfg.SessionTimeout,
	})
	if err != nil || c1.NoWork {
		t.Fatalf("ClaimTask 1: (%+v, %v)", c1, err)
	}

	// Terminate controller 1 unexpectedly.
	_ = srv1.Shutdown(ctx)
	_ = st1.Close()

	// Wait for c1's short lease to expire, then restart controller 2 on the same PostgreSQL schema.
	time.Sleep(750 * time.Millisecond)

	st2, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database:       dbCfg,
		Schema:         schema,
		SessionTimeout: cfg.SessionTimeout,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore st2: %v", err)
	}
	defer st2.Close()

	// Verify original job ID still exists and task 0 accepted result remains present.
	preRestartJob, preTasks, _, err := st2.GetJobDetails(jobID)
	if err != nil {
		t.Fatalf("GetJobDetails after restart: %v", err)
	}
	if preRestartJob.ID != jobID || preRestartJob.Progress.CompletedTasks != 1 {
		t.Fatalf("unexpected pre-restart state: job=%+v", preRestartJob)
	}
	if preTasks[0].State != domain.TaskStateCompleted || preTasks[0].Result == nil {
		t.Fatalf("task 0 result not preserved: %+v", preTasks[0])
	}

	srv2, err := controller.NewServer(cfg, st2, reg)
	if err != nil {
		t.Fatalf("NewServer srv2: %v", err)
	}
	lis2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen 2: %v", err)
	}
	if err := srv2.StartWithListener(lis2); err != nil {
		_ = lis2.Close()
		t.Fatalf("srv2.StartWithListener: %v", err)
	}
	defer srv2.Shutdown(context.Background())

	wCfg := worker.Config{
		ControllerAddr:     lis2.Addr().String(),
		WorkerID:           "w-postcrash",
		Slots:              2,
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
	}
	wrk, err := worker.New(wCfg, reg)
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}
	wCtx, wCancel := context.WithTimeout(ctx, 15*time.Second)
	defer wCancel()
	go func() {
		_ = wrk.Run(wCtx)
	}()

	deadline := time.Now().Add(12 * time.Second)
	var finalJob *domain.Job
	for time.Now().Before(deadline) {
		j, err := st2.GetJob(jobID)
		if err == nil && j.State.IsTerminal() {
			finalJob = j
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	wCancel()

	if finalJob == nil || finalJob.State != domain.JobStateCompleted {
		t.Fatalf("job did not complete after restart: %+v", finalJob)
	}
	jr, ok := finalJob.Result.(workloads.CountPrimesJobResult)
	if !ok || jr.PrimeCount != 9592 {
		t.Fatalf("final PrimeCount = %+v, want 9592", finalJob.Result)
	}
	// Verify task 0 still has only 1 attempt (not re-run).
	finalTasks, err := st2.ListJobTasks(jobID)
	if err != nil || len(finalTasks) != 4 || finalTasks[0].AttemptCount != 1 {
		t.Fatalf("task 0 was re-run or missing: %+v (err=%v)", finalTasks, err)
	}
}

func TestPostgresCorruptStateAndStoreMethods(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Exercise CreateJob, TransitionJob, TransitionTask, RecordTaskResult, FinalizeJob, GetAttempt, Heartbeat.
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 100, ChunkSize: 100}
	parts, _ := w.Partition("job-direct", spec)
	job := &domain.Job{
		ID: "job-direct", Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStatePending,
	}
	tasks := []*domain.Task{{
		ID: parts[0].ID, JobID: "job-direct", Ordinal: 0, Workload: w.ID(), Input: parts[0].Input, State: domain.TaskStatePending,
	}}
	if err := st.CreateJob(job, tasks); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := st.TransitionJob("job-direct", domain.JobStateRunning, nil); err != nil {
		t.Fatalf("TransitionJob: %v", err)
	}
	if err := st.TransitionTask(parts[0].ID, domain.TaskStateLeased, "att-direct-1", nil); err != nil {
		t.Fatalf("TransitionTask: %v", err)
	}
	if err := st.RecordTaskResult(parts[0].ID, workloads.CountPrimesResult{PrimeCount: 25}); err != nil {
		t.Fatalf("RecordTaskResult: %v", err)
	}
	// Idempotent RecordTaskResult replay.
	if err := st.RecordTaskResult(parts[0].ID, workloads.CountPrimesResult{PrimeCount: 25}); err != nil {
		t.Fatalf("RecordTaskResult replay: %v", err)
	}
	if err := st.FinalizeJob("job-direct", workloads.CountPrimesJobResult{PrimeCount: 25}); err != nil {
		t.Fatalf("FinalizeJob: %v", err)
	}

	sess, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-hb", RegistrationID: "reg-hb", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	if _, err := st.Heartbeat(sess.WorkerID, sess.SessionID, 10*time.Second); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if gotSess, err := st.GetWorkerSession(sess.WorkerID); err != nil || gotSess.SessionID != sess.SessionID {
		t.Fatalf("GetWorkerSession: (%+v, %v)", gotSess, err)
	}

	// DB check constraint prevents completed task with NULL result_json at SQL layer.
	if _, err := st.Pool().Exec(ctx, `UPDATE tasks SET result_json = NULL WHERE task_id = $1`, string(parts[0].ID)); err == nil {
		t.Fatal("expected check constraint violation for completed task with NULL result_json")
	}

	// Corrupt state invariant check: inconsistent occupied_slots must fail Recover safely.
	if _, err := st.Pool().Exec(ctx, `UPDATE worker_sessions SET occupied_slots = total_slots WHERE worker_id = $1`, string(sess.WorkerID)); err != nil {
		t.Fatalf("corrupt worker_sessions: %v", err)
	}
	if err := st.Recover(ctx); !errors.Is(err, store.ErrCorruptStoreState) {
		t.Fatalf("expected ErrCorruptStoreState, got %v", err)
	}
}

func TestPostgresAdditionalEdgeCases(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			MaxAttemptHistory: 3,
			MaxClaimRecords:   3,
			RetryPolicy:       config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{10 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// SetRetryPolicy increasing MaxAttempts beyond capacity must fail.
	err = st.SetRetryPolicy(config.RetryPolicy{
		MaxAttempts: 4,
		RetryDelays: []time.Duration{time.Second, 2 * time.Second, 3 * time.Second},
	})
	// Currently 0 tasks, so it succeeds; now submit 1 task (reserves 2) and try increasing to 4 (reserves 4 > 3).
	if err != nil {
		t.Fatalf("SetRetryPolicy with 0 tasks: %v", err)
	}
	_ = st.SetRetryPolicy(config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{10 * time.Millisecond}})

	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 100, ChunkSize: 100}
	parts, _ := w.Partition("job-edge", spec)
	job := &domain.Job{
		ID: "job-edge", RequestID: "req-edge", Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStatePending,
	}
	tasks := []*domain.Task{{
		ID: parts[0].ID, JobID: "job-edge", Ordinal: 0, Workload: w.ID(), Input: parts[0].Input, State: domain.TaskStatePending,
	}}
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-edge", Fingerprint: "fp-edge", Job: job, Tasks: tasks,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	if err := st.SetRetryPolicy(config.RetryPolicy{
		MaxAttempts: 4,
		RetryDelays: []time.Duration{time.Second, 2 * time.Second, 3 * time.Second},
	}); !errors.Is(err, store.ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded increasing retry policy, got %v", err)
	}

	// Register, claim, GetAttempt, RecordTaskFailure on a separate task.
	sess, _, _ := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-edge", RegistrationID: "reg-edge", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 1,
	})
	out, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "c-edge",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || out.NoWork {
		t.Fatalf("ClaimTask: (%+v, %v)", out, err)
	}
	att, err := st.GetAttempt(out.Attempt.ID)
	if err != nil || att.ID != out.Attempt.ID {
		t.Fatalf("GetAttempt: (%+v, %v)", att, err)
	}
	if _, err := st.GetAttempt("nonexistent-att"); !errors.Is(err, store.ErrAttemptNotFound) {
		t.Fatalf("expected ErrAttemptNotFound, got %v", err)
	}

	// GetJobDetailsPage out-of-range offset returns empty slice without error.
	_, page, _, nextOff, trunc, err := st.GetJobDetailsPage("job-edge", 10, 5)
	if err != nil || len(page) != 0 || nextOff != 1 || trunc {
		t.Fatalf("GetJobDetailsPage out-of-range = (len=%d, next=%d, trunc=%v, err=%v)", len(page), nextOff, trunc, err)
	}

	// RecordTaskFailure on a fresh direct job.
	parts2, _ := w.Partition("job-fail-direct", spec)
	if err := st.CreateJob(&domain.Job{
		ID: "job-fail-direct", Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStateRunning,
	}, []*domain.Task{{
		ID: parts2[0].ID, JobID: "job-fail-direct", Ordinal: 0, Workload: w.ID(), Input: parts2[0].Input, State: domain.TaskStatePending,
	}}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := st.RecordTaskFailure(parts2[0].ID, &domain.Failure{Code: domain.FailureCodeInvalidInput, Message: "bad"}); err != nil {
		t.Fatalf("RecordTaskFailure: %v", err)
	}
}
