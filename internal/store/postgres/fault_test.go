package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var faultSchemaSeq atomic.Uint64

func openFaultSchema(t *testing.T) (config.DatabaseConfig, string) {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv(config.EnvTestDatabaseURL))
	if raw == "" {
		t.Skipf("%s is not set; skipping fault-injection test", config.EnvTestDatabaseURL)
	}
	schema := fmt.Sprintf("nexus_fault_%d_%d", time.Now().UnixNano(), faultSchemaSeq.Add(1))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		adminPool.Close()
		t.Fatalf("CREATE SCHEMA: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		_, _ = adminPool.Exec(cleanCtx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
	})

	poolCfg, err := pgxpool.ParseConfig(raw)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	poolCfg.ConnConfig.RuntimeParams = map[string]string{"search_path": schema}
	migrPool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("NewWithConfig: %v", err)
	}
	if _, err := Migrate(ctx, migrPool); err != nil {
		migrPool.Close()
		t.Fatalf("Migrate: %v", err)
	}
	migrPool.Close()

	dbCfg := config.DefaultDatabaseConfig()
	dbCfg.URL = raw
	return dbCfg, schema
}

func makeFaultJob(jobID domain.JobID, reqID domain.RequestID, tasksCount int64) (*domain.Job, []*domain.Task) {
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: tasksCount * 100, ChunkSize: 100}
	parts, _ := w.Partition(jobID, spec)
	tasks := make([]*domain.Task, 0, len(parts))
	for _, p := range parts {
		tasks = append(tasks, &domain.Task{
			ID: p.ID, JobID: jobID, Ordinal: p.Ordinal, Workload: w.ID(), Input: p.Input, State: domain.TaskStatePending,
		})
	}
	job := &domain.Job{
		ID: jobID, RequestID: reqID, Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStatePending,
	}
	return job, tasks
}

func TestUncertainCommitOutcomesFaultInjection(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	st, err := NewPostgresStore(ctx, Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			RetryPolicy: config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{1 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	errSimulatedAckLoss := errors.New("simulated post-commit ack loss")
	errSimulatedPreCommit := errors.New("simulated pre-commit failure")

	// Helper to run an operation with:
	// 1. Pre-commit failure (rolled back) -> replay creates once.
	// 2. Post-commit ack loss (committed, error returned, NOT blindly retried) -> replay deduplicates.
	// 3. DB connection interruption during commit (backend terminated) -> replay recovers cleanly.

	// --- 1. SubmitJob ---
	j1, t1 := makeFaultJob("j-fault-1", "req-fault-1", 2)
	var hookCalls atomic.Int32
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		hookCalls.Add(1)
		return errSimulatedPreCommit
	}
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-fault-1", Fingerprint: "fp-1", Job: j1, Tasks: t1,
	}); !errors.Is(err, errSimulatedPreCommit) {
		t.Fatalf("expected pre-commit error, got %v", err)
	}
	if hookCalls.Load() != 1 {
		t.Fatalf("withAuthTx must not retry non-retryable failure, calls=%d", hookCalls.Load())
	}

	// Post-commit ack loss on SubmitJob: commit succeeds, error returned.
	hookCalls.Store(0)
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		hookCalls.Add(1)
		if err := tx.Commit(ctx); err != nil {
			return mapPGError(err)
		}
		return errSimulatedAckLoss
	}
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-fault-1", Fingerprint: "fp-1", Job: j1, Tasks: t1,
	}); !errors.Is(err, errSimulatedAckLoss) {
		t.Fatalf("expected ack-loss error, got %v", err)
	}
	if hookCalls.Load() != 1 {
		t.Fatalf("withAuthTx must NEVER blindly retry uncertain commit, calls=%d", hookCalls.Load())
	}
	st.testCommitHook = nil

	// Replay SubmitJob with original request_id must deduplicate without creating a duplicate job.
	gotJob, dedup, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-fault-1", Fingerprint: "fp-1", Job: j1, Tasks: t1,
	})
	if err != nil || !dedup || gotJob.ID != "j-fault-1" {
		t.Fatalf("SubmitJob replay = (%+v, %v, %v), want deduplicated j-fault-1", gotJob, dedup, err)
	}

	// --- 2. RegisterWorker (DB connection interruption during commit + post-commit ack loss) ---
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		// Kill this transaction's backend connection right before commit.
		_, _ = tx.Exec(ctx, "SELECT pg_terminate_backend(pg_backend_pid())")
		return mapPGError(tx.Commit(ctx))
	}
	if _, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-fault", RegistrationID: "reg-fault-1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2,
	}); err == nil {
		t.Fatal("expected error when connection terminated during commit")
	}

	// Now post-commit ack loss on RegisterWorker.
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.Commit(ctx); err != nil {
			return mapPGError(err)
		}
		return errSimulatedAckLoss
	}
	if _, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-fault", RegistrationID: "reg-fault-1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2,
	}); !errors.Is(err, errSimulatedAckLoss) {
		t.Fatalf("expected ack-loss error on RegisterWorker, got %v", err)
	}
	st.testCommitHook = nil

	sess, dedup, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-fault", RegistrationID: "reg-fault-1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2,
	})
	if err != nil || !dedup {
		t.Fatalf("RegisterWorker replay = (%+v, %v, %v), want deduplicated", sess, dedup, err)
	}

	// --- 3. ClaimTask (post-commit ack loss) ---
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.Commit(ctx); err != nil {
			return mapPGError(err)
		}
		return errSimulatedAckLoss
	}
	if _, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "claim-fault-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
	}); !errors.Is(err, errSimulatedAckLoss) {
		t.Fatalf("expected ack-loss error on ClaimTask, got %v", err)
	}
	st.testCommitHook = nil

	c0, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "claim-fault-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || !c0.Deduplicated || c0.NoWork {
		t.Fatalf("ClaimTask replay = (%+v, %v), want Deduplicated=true", c0, err)
	}

	// --- 4. ReportResult success (post-commit ack loss) ---
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	res0, _ := w.Execute(ctx, c0.Task.Input)
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.Commit(ctx); err != nil {
			return mapPGError(err)
		}
		return errSimulatedAckLoss
	}
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: res0, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); !errors.Is(err, errSimulatedAckLoss) {
		t.Fatalf("expected ack-loss error on ReportResult success, got %v", err)
	}
	st.testCommitHook = nil

	if dup, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: res0, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil || !dup {
		t.Fatalf("ReportResult success replay = (%v, %v), want (true, nil)", dup, err)
	}

	// --- 5. ReportResult failure (post-commit ack loss) ---
	c1, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s1", ClaimID: "claim-fault-2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || c1.NoWork {
		t.Fatalf("ClaimTask c1: (%+v, %v)", c1, err)
	}
	fail1 := &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient boom", Retryable: true}
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.Commit(ctx); err != nil {
			return mapPGError(err)
		}
		return errSimulatedAckLoss
	}
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: fail1,
	}); !errors.Is(err, errSimulatedAckLoss) {
		t.Fatalf("expected ack-loss error on ReportResult failure, got %v", err)
	}
	st.testCommitHook = nil

	if dup, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: fail1,
	}); err != nil || !dup {
		t.Fatalf("ReportResult failure replay = (%v, %v), want (true, nil)", dup, err)
	}
	t1After, err := st.GetTask(c1.Task.ID)
	if err != nil || t1After.AttemptCount != 1 {
		t.Fatalf("expected AttemptCount == 1 (no duplicate retry scheduling), got %+v (err=%v)", t1After, err)
	}
}

func TestTakeoverWaitsForInProgressOldControllerTx(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	st1, err := NewPostgresStore(ctx, Options{
		Database: dbCfg,
		Schema:   schema,
		HolderID: "old-ctrl",
	})
	if err != nil {
		t.Fatalf("NewPostgresStore st1: %v", err)
	}
	defer st1.Close()

	inTx := make(chan struct{})
	releaseTx := make(chan struct{})
	st1.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		close(inTx)
		<-releaseTx
		return tx.Commit(ctx)
	}

	txDone := make(chan error, 1)
	go func() {
		_, err := st1.NextJobID()
		txDone <- err
	}()

	<-inTx
	// Drop st1's advisory-lock connection while its transaction is still in progress.
	if err := st1.SimulateAuthorityConnectionLoss(ctx); err != nil {
		t.Fatalf("SimulateAuthorityConnectionLoss: %v", err)
	}

	// Start st2: its acquireAuthority UPDATE controller_authority must block on st1's FOR SHARE lock!
	st2Done := make(chan error, 1)
	var st2 *PostgresStore
	go func() {
		var err error
		st2, err = NewPostgresStore(ctx, Options{
			Database: dbCfg,
			Schema:   schema,
			HolderID: "new-ctrl",
		})
		st2Done <- err
	}()

	select {
	case err := <-st2Done:
		t.Fatalf("st2 acquired authority prematurely while old tx was in progress (err=%v)", err)
	case <-time.After(150 * time.Millisecond):
		// Expected: st2 is blocked waiting for st1's in-progress transaction to finish.
	}

	close(releaseTx)
	if err := <-txDone; err != nil {
		t.Fatalf("in-progress old tx failed: %v", err)
	}
	if err := <-st2Done; err != nil {
		t.Fatalf("st2 failed after old tx completed: %v", err)
	}
	defer st2.Close()

	if st2.AuthorityEpoch() <= st1.AuthorityEpoch() {
		t.Fatalf("expected epoch advance: st1=%d st2=%d", st1.AuthorityEpoch(), st2.AuthorityEpoch())
	}
}

func TestSetRetryPolicyRollbackDoesNotAffectStore(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	st, err := NewPostgresStore(ctx, Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			MaxJobs:           4,
			MaxTotalTasks:     4,
			MaxAttemptHistory: 8,
			MaxClaimRecords:   8,
			RetryPolicy:       config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{5 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Simulate a commit failure on SetRetryPolicy so the transaction rolls back.
	errSimulatedRollback := errors.New("simulated SetRetryPolicy commit rollback")
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		return errSimulatedRollback
	}
	err = st.SetRetryPolicy(config.RetryPolicy{
		MaxAttempts: 4,
		RetryDelays: []time.Duration{5 * time.Millisecond, 10 * time.Millisecond, 15 * time.Millisecond},
	})
	if !errors.Is(err, errSimulatedRollback) {
		t.Fatalf("expected simulated rollback error, got %v", err)
	}
	st.testCommitHook = nil

	// Verify store_policy in PostgreSQL still has max_attempts = 2.
	var dbMaxAttempts int
	if err := st.Pool().QueryRow(ctx, `SELECT max_attempts FROM store_policy WHERE id = 1`).Scan(&dbMaxAttempts); err != nil {
		t.Fatalf("query store_policy: %v", err)
	}
	if dbMaxAttempts != 2 {
		t.Fatalf("store_policy.max_attempts = %d after rollback, want 2", dbMaxAttempts)
	}

	// Verify operational behavior still enforces MaxAttempts = 2:
	// Submitting 4 tasks reserves 4*2 = 8 attempts (fits within MaxAttemptHistory=8; 4*4=16 would fail).
	j, tasks := makeFaultJob("j-rb-pol", "req-rb-pol", 4)
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-rb-pol", Fingerprint: "fp-rb", Job: j, Tasks: tasks,
	}); err != nil {
		t.Fatalf("SubmitJob should succeed under rolled-back MaxAttempts=2: %v", err)
	}
}
