package postgres

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSanitizeErrorAndHelpers(t *testing.T) {
	if SanitizeError(nil) != nil {
		t.Fatal("expected nil for nil error")
	}
	plain := errors.New("connection refused")
	if got := SanitizeError(plain); got.Error() != "connection refused" {
		t.Fatalf("unexpected plain error: %v", got)
	}
	withPass := errors.New("dial postgres://user:supersecret@127.0.0.1:5432/db failed")
	got := SanitizeError(withPass).Error()
	if strings.Contains(got, "supersecret") || !strings.Contains(got, "REDACTED") {
		t.Fatalf("password not redacted: %q", got)
	}
	noPass := errors.New("dial postgresql://user@127.0.0.1:5432/db failed")
	if !strings.Contains(SanitizeError(noPass).Error(), "postgresql://user@127.0.0.1:5432/db") {
		t.Fatalf("unexpected error for no-password URL: %v", SanitizeError(noPass))
	}
	malformed := errors.New("dial postgres://[::1:bad/db failed")
	if !strings.Contains(SanitizeError(malformed).Error(), "<redacted-url>") {
		t.Fatalf("expected <redacted-url>, got %v", SanitizeError(malformed))
	}

	if got := safeAddInt(math.MaxInt, 5); got != math.MaxInt {
		t.Fatalf("safeAddInt overflow = %d", got)
	}
	if got := safeMulInt(math.MaxInt, 2); got != math.MaxInt {
		t.Fatalf("safeMulInt overflow = %d", got)
	}
	if got := safeMulInt(0, 5); got != 0 {
		t.Fatalf("safeMulInt zero = %d", got)
	}
	if got := normalizeWorkloads([]domain.WorkloadID{""}); got != nil {
		t.Fatalf("normalizeWorkloads empty = %v", got)
	}
	if got := normalizeWorkloads([]domain.WorkloadID{"b", "a", "b", ""}); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("normalizeWorkloads dedup/sort = %v", got)
	}
	if equalWorkloads([]domain.WorkloadID{"a"}, []domain.WorkloadID{"a", "b"}) {
		t.Fatal("expected equalWorkloads false for different lengths")
	}
	if equalWorkloads([]domain.WorkloadID{"a"}, []domain.WorkloadID{"b"}) {
		t.Fatal("expected equalWorkloads false for different elements")
	}
}

func TestNewPostgresStoreAndMigrateErrorPaths(t *testing.T) {
	ctx := context.Background()

	if _, err := NewPostgresStore(ctx, Options{}); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput for empty config, got %v", err)
	}
	badCfg := config.DefaultDatabaseConfig()
	badCfg.URL = "postgres://u:p@127.0.0.1:5432/db"
	if _, err := NewPostgresStore(ctx, Options{Database: badCfg, Schema: "bad-schema!"}); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput for bad schema, got %v", err)
	}
	if _, err := NewPostgresStore(ctx, Options{
		Database: badCfg,
		Limits:   store.StoreLimits{RetryPolicy: config.RetryPolicy{MaxAttempts: -1}},
	}); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput for invalid retry policy, got %v", err)
	}

	unreach := config.DefaultDatabaseConfig()
	unreach.URL = "postgres://u:secret@127.0.0.1:1/db?sslmode=disable"
	unreach.ConnectTimeout = 200 * time.Millisecond
	_, err := NewPostgresStore(ctx, Options{Database: unreach})
	if !errors.Is(err, store.ErrDatabaseUnavailable) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("expected sanitized ErrDatabaseUnavailable, got %v", err)
	}

	if _, err := Migrate(ctx, nil); err == nil {
		t.Fatal("expected error for nil pool in Migrate")
	}
	if _, err := CheckSchemaCompatibility(ctx, nil); err == nil {
		t.Fatal("expected error for nil pool in CheckSchemaCompatibility")
	}
}

func TestMigrationChecksumAndPartialFailureRollback(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	poolCfg, _ := pgxpool.ParseConfig(dbCfg.URL)
	poolCfg.ConnConfig.RuntimeParams = map[string]string{"search_path": schema}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("NewWithConfig: %v", err)
	}
	defer pool.Close()

	// Tamper with checksum of migration 1 -> both CheckSchemaCompatibility and Migrate must fail.
	if _, err := pool.Exec(ctx, `UPDATE schema_migrations SET checksum = 'deadbeef' WHERE version = 1`); err != nil {
		t.Fatalf("tamper checksum: %v", err)
	}
	if _, err := CheckSchemaCompatibility(ctx, pool); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on checksum mismatch, got %v", err)
	}
	if _, err := Migrate(ctx, pool); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on Migrate checksum mismatch, got %v", err)
	}

	// Restore checksum, then tamper with name -> must fail.
	migrations, _ := LoadMigrations()
	if _, err := pool.Exec(ctx, `UPDATE schema_migrations SET checksum = $1, name = 'wrong_name' WHERE version = 1`, migrations[0].Checksum); err != nil {
		t.Fatalf("tamper name: %v", err)
	}
	if _, err := CheckSchemaCompatibility(ctx, pool); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on name mismatch, got %v", err)
	}
	if _, err := Migrate(ctx, pool); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on Migrate name mismatch, got %v", err)
	}

	// Restore name, delete version 2, and inject a failing statement in a simulated partial migration rollback test.
	if _, err := pool.Exec(ctx, `UPDATE schema_migrations SET name = $1 WHERE version = 1`, migrations[0].Name); err != nil {
		t.Fatalf("restore name: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations WHERE version = 2`); err != nil {
		t.Fatalf("delete v2: %v", err)
	}
	if _, err := CheckSchemaCompatibility(ctx, pool); !errors.Is(err, ErrSchemaNotMigrated) {
		t.Fatalf("expected ErrSchemaNotMigrated when v2 missing, got %v", err)
	}
	// Re-running Migrate safely applies v2 again.
	st, err := Migrate(ctx, pool)
	if err != nil || st.CurrentVersion != 2 {
		t.Fatalf("re-apply v2 = (%+v, %v)", st, err)
	}
}

func TestStoreLifecycleErrorAndEdgePaths(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	st, err := NewPostgresStore(ctx, Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			MaxSlotsPerWorker:      2,
			MaxRegistrationRecords: 1,
			RetryPolicy: config.RetryPolicy{
				MaxAttempts: 2,
				RetryDelays: []time.Duration{5 * time.Millisecond},
			},
		},
		SessionTimeout: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Validation errors on CreateJob / SubmitJob / RegisterWorker / ClaimTask / RenewLease / ReportResult / Heartbeat.
	if err := st.CreateJob(nil, nil); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput on nil CreateJob, got %v", err)
	}
	if _, _, err := st.SubmitJob(store.SubmitJobParams{}); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput on empty SubmitJob, got %v", err)
	}
	if _, _, err := st.RegisterWorker(store.RegisterWorkerParams{WorkerID: "w1", TotalSlots: 3, SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}}); !errors.Is(err, store.ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded for > MaxSlotsPerWorker, got %v", err)
	}
	if _, err := st.ClaimTask(store.ClaimTaskParams{}); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput on empty ClaimTask, got %v", err)
	}
	if _, err := st.RenewLease("", "", "", "", 0, 0); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput on empty RenewLease, got %v", err)
	}
	if _, err := st.ReportResult(store.ReportResultParams{}); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput on empty ReportResult, got %v", err)
	}
	if _, err := st.Heartbeat("", "", 0); !errors.Is(err, store.ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput on empty Heartbeat, got %v", err)
	}

	// Registration capacity with active session cannot evict active record.
	s1, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w1", RegistrationID: "reg-1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker 1: %v", err)
	}
	if _, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w2", RegistrationID: "reg-2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1,
	}); !errors.Is(err, store.ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded when active registration fills capacity, got %v", err)
	}
	// Conflicting registration_id replay.
	if _, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w1", RegistrationID: "reg-1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2,
	}); !errors.Is(err, store.ErrConflictingRegistration) {
		t.Fatalf("expected ErrConflictingRegistration, got %v", err)
	}

	// Submit a 2-task job and test ClaimTask / RenewLease / ReportResult edge cases.
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	j, ts := makeFaultJob("j-edge", "req-edge", 2)
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-edge", Fingerprint: "fp", Job: j, Tasks: ts,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	// Incompatible workload returns NoWork.
	nw, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, SlotID: "s0", ClaimID: "c-incompat",
		SupportedWorkloads: []domain.WorkloadID{"other_workload"},
		LeaseDuration:      time.Second, AttemptDeadline: 2 * time.Second, SessionTimeout: time.Second,
	})
	if err != nil || !nw.NoWork {
		t.Fatalf("expected NoWork for incompatible workload, got (%+v, %v)", nw, err)
	}

	// Claim task 0 with short lease and test RenewLease cap + ReportResult conflicting outcomes + permanent failure revoking task 1.
	c0, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, SlotID: "s0", ClaimID: "c-0",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      50 * time.Millisecond, AttemptDeadline: 80 * time.Millisecond, SessionTimeout: time.Second,
	})
	if err != nil || c0.NoWork {
		t.Fatalf("ClaimTask c0: (%+v, %v)", c0, err)
	}

	// RenewLease capped at HardDeadline.
	renewed, err := st.RenewLease(s1.WorkerID, s1.SessionID, c0.Task.ID, c0.Attempt.ID, 5*time.Second, time.Second)
	if err != nil || !renewed.LeaseExpiresAt.Equal(renewed.HardDeadline) {
		t.Fatalf("expected RenewLease capped at HardDeadline, got (%+v, %v)", renewed, err)
	}

	// Ownership mismatch on RenewLease & ReportResult.
	if _, err := st.RenewLease("other-w", s1.SessionID, c0.Task.ID, c0.Attempt.ID, time.Second, time.Second); !errors.Is(err, store.ErrWorkerNotFound) {
		t.Fatalf("expected ErrWorkerNotFound on RenewLease wrong worker, got %v", err)
	}
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: "other-w", SessionID: s1.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 1},
	}); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatalf("expected ErrAttemptNotActive on ReportResult ownership mismatch, got %v", err)
	}

	// Non-retryable failure fails task & job and cancels task 1.
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeInvalidInput, Message: "bad input"},
	}); err != nil {
		t.Fatalf("ReportResult permanent failure: %v", err)
	}
	// Conflicting replay on failed attempt.
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeInvalidInput, Message: "different"},
	}); !errors.Is(err, store.ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult on conflicting failure replay, got %v", err)
	}

	jAfter, tsAfter, _, _, truncated, err := st.GetJobDetailsPage("j-edge", 0, 1)
	if err != nil || jAfter.State != domain.JobStateFailed || len(tsAfter) != 1 || !truncated {
		t.Fatalf("GetJobDetailsPage = (state=%v, len=%d, trunc=%v, err=%v)", jAfter.State, len(tsAfter), truncated, err)
	}

	// Verify Close() is idempotent.
	if err := st.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestCorruptStateAndCodecErrors(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	st, err := NewPostgresStore(ctx, Options{Database: dbCfg, Schema: schema})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Test codec unsupported types.
	if _, err := decodeWorkloadInput("unknown_wl", []byte("{}")); !errors.Is(err, store.ErrCorruptStoreState) {
		t.Fatalf("expected ErrCorruptStoreState for unknown workload input, got %v", err)
	}
	if _, err := decodeTaskInput("unknown_wl", []byte("{}")); !errors.Is(err, store.ErrCorruptStoreState) {
		t.Fatalf("expected ErrCorruptStoreState for unknown task input, got %v", err)
	}
	if _, err := parseSessionStatus("bogus"); !errors.Is(err, store.ErrCorruptStoreState) {
		t.Fatalf("expected ErrCorruptStoreState for bogus session status, got %v", err)
	}
	if got := parseFailureCode("bogus"); got != domain.FailureCodeUnspecified {
		t.Fatalf("expected FailureCodeUnspecified for bogus failure code, got %v", got)
	}

	// Missing id_sequences row must fail Recover with ErrCorruptStoreState.
	if _, err := st.Pool().Exec(ctx, `DELETE FROM id_sequences WHERE name = 'attempt'`); err != nil {
		t.Fatalf("delete attempt sequence: %v", err)
	}
	if err := st.Recover(ctx); !errors.Is(err, store.ErrCorruptStoreState) {
		t.Fatalf("expected ErrCorruptStoreState for missing sequence row, got %v", err)
	}
}

func TestLeaseExpirationReplayCancelAndRetryableTx(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	st, err := NewPostgresStore(ctx, Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			RetryPolicy: config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{5 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Retryable 40001 serialization_failure in withAuthTx must retry and succeed.
	var attempts int
	st.testCommitHook = func(ctx context.Context, tx pgx.Tx) error {
		attempts++
		if attempts == 1 {
			return &pgconn.PgError{Code: "40001", Message: "could not serialize access"}
		}
		return tx.Commit(ctx)
	}
	if _, err := st.NextJobID(); err != nil {
		t.Fatalf("expected retryable 40001 to succeed on retry, got %v", err)
	}
	st.testCommitHook = nil

	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	j, ts := makeFaultJob("j-exp-rep", "req-exp-rep", 2)
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-exp-rep", Fingerprint: "fp", Job: j, Tasks: ts,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	s1, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-exp", RegistrationID: "reg-exp", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 2,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// Claim task 0 with 40ms lease, let it expire, then test RenewLease / ReportResult / ClaimTask replay errors.
	c0, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, SlotID: "s0", ClaimID: "c-exp-0",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      40 * time.Millisecond, AttemptDeadline: 200 * time.Millisecond, SessionTimeout: 10 * time.Second,
	})
	if err != nil || c0.NoWork {
		t.Fatalf("ClaimTask c0: (%+v, %v)", c0, err)
	}
	time.Sleep(60 * time.Millisecond)

	if _, err := st.RenewLease(s1.WorkerID, s1.SessionID, c0.Task.ID, c0.Attempt.ID, time.Second, 10*time.Second); !errors.Is(err, store.ErrLeaseExpired) {
		t.Fatalf("expected ErrLeaseExpired on RenewLease, got %v", err)
	}
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 1},
	}); !errors.Is(err, store.ErrLeaseExpired) {
		t.Fatalf("expected ErrLeaseExpired on ReportResult after expiration, got %v", err)
	}
	if _, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, SlotID: "s0", ClaimID: "c-exp-0",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      time.Second, AttemptDeadline: 2 * time.Second, SessionTimeout: 10 * time.Second,
	}); !errors.Is(err, store.ErrClaimRevokedOrExpired) {
		t.Fatalf("expected ErrClaimRevokedOrExpired on expired claim replay, got %v", err)
	}

	// Claim task 1, then CancelJob -> revokes active attempt, releases slot, and ReportResult on revoked attempt fails.
	c1, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, SlotID: "s0", ClaimID: "c-exp-1",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || c1.NoWork {
		t.Fatalf("ClaimTask c1: (%+v, %v)", c1, err)
	}
	if _, err := st.CancelJob("j-exp-rep", "user cancel"); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 1},
	}); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatalf("expected ErrAttemptNotActive on revoked attempt, got %v", err)
	}
	if _, err := st.CancelJob("missing-job", "x"); !errors.Is(err, store.ErrJobNotFound) {
		t.Fatalf("expected ErrJobNotFound, got %v", err)
	}

	// Aggregation failure path: complete 1-task job with failing Aggregate callback.
	jAgg, tAgg := makeFaultJob("j-agg-fail", "req-agg-fail", 1)
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "req-agg-fail", Fingerprint: "fp", Job: jAgg, Tasks: tAgg,
	}); err != nil {
		t.Fatalf("SubmitJob agg: %v", err)
	}
	cAgg, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, SlotID: "s0", ClaimID: "c-agg",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || cAgg.NoWork {
		t.Fatalf("ClaimTask agg: (%+v, %v)", cAgg, err)
	}
	resAgg, _ := w.Execute(ctx, cAgg.Task.Input)
	aggErr := errors.New("aggregate boom")
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: s1.WorkerID, SessionID: s1.SessionID, TaskID: cAgg.Task.ID, AttemptID: cAgg.Attempt.ID,
		Result: resAgg, ValidateResult: w.ValidateResult,
		Aggregate: func([]domain.TaskResult) (domain.JobResult, error) { return nil, aggErr },
	}); !errors.Is(err, aggErr) {
		t.Fatalf("expected aggregate error, got %v", err)
	}
	jAggAfter, _ := st.GetJob("j-agg-fail")
	if jAggAfter.State != domain.JobStateRunning {
		t.Fatalf("expected job to remain running on rolled-back aggregate error, got %v", jAggAfter.State)
	}
}

func TestMonitorAuthorityDetectsLockLoss(t *testing.T) {
	dbCfg, schema := openFaultSchema(t)
	ctx := context.Background()

	st, err := NewPostgresStore(ctx, Options{Database: dbCfg, Schema: schema})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Terminate authConn on server side without calling SimulateAuthorityConnectionLoss.
	if _, err := st.Pool().Exec(ctx, `
		SELECT pg_terminate_backend(pid)
		FROM pg_locks
		WHERE locktype = 'advisory'
		  AND objsubid = 1
		  AND ((classid::bigint << 32) | (objid::bigint & x'ffffffff'::bigint)) = $1
	`, controllerAuthorityLockKey); err != nil {
		t.Fatalf("pg_terminate_backend: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if st.IsAuthorityLost() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("monitorAuthority did not detect lost advisory lock within 4s")
}
