package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/store/postgres"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresOwnershipAndLegacyMigrationIsolation(t *testing.T) {
	dbURL := requireTestDatabaseURL(t)
	schema := fmt.Sprintf("nexus_sec_%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, dbURL)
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

	poolCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string)
	}
	poolCfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig: %v", err)
	}
	defer pool.Close()

	// Simulate an existing Phase 04 database (migrations 1 and 2 only) with a legacy job.
	migrations, err := postgres.LoadMigrations()
	if err != nil {
		t.Fatalf("LoadMigrations: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INT PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL DEFAULT '',
			applied_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
		)
	`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	for _, m := range migrations {
		if m.Version > 2 {
			continue
		}
		if _, err := pool.Exec(ctx, m.SQL); err != nil {
			t.Fatalf("apply v%d: %v", m.Version, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)`, m.Version, m.Name, m.Checksum); err != nil {
			t.Fatalf("record v%d: %v", m.Version, err)
		}
	}

	now := time.Now().UTC()
	if _, err := pool.Exec(ctx, `
		INSERT INTO jobs (job_id, request_id, workload, workload_version, input_json, state, total_tasks, pending_tasks, created_at, updated_at)
		VALUES ('legacy-job-1', 'legacy-req-1', 'count_primes_v1', 'v1', '{"range_start":1,"range_end":10,"chunk_size":10}'::jsonb, 'pending', 1, 1, $1, $1)
	`, now); err != nil {
		t.Fatalf("insert legacy job: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO tasks (task_id, job_id, ordinal, workload, input_json, state, created_at)
		VALUES ('legacy-job-1-task-0001', 'legacy-job-1', 0, 'count_primes_v1', '{"range_start":1,"range_end":10}'::jsonb, 'pending', $1)
	`, now); err != nil {
		t.Fatalf("insert legacy task: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO job_submission_requests (request_id, job_id, fingerprint, created_at)
		VALUES ('legacy-req-1', 'legacy-job-1', 'fp', $1)
	`, now); err != nil {
		t.Fatalf("insert legacy request: %v", err)
	}

	// Upgrade to Phase 05 (migrations 3 and 4).
	stMigr, err := postgres.Migrate(ctx, pool)
	if err != nil {
		t.Fatalf("Migrate upgrade: %v", err)
	}
	if stMigr.CurrentVersion != 4 || len(stMigr.Applied) != 2 || stMigr.Applied[0] != 3 || stMigr.Applied[1] != 4 {
		t.Fatalf("unexpected upgrade status: %+v", stMigr)
	}

	dbCfg := config.DefaultDatabaseConfig()
	dbCfg.URL = dbURL
	st1, err := postgres.NewPostgresStore(ctx, postgres.Options{Database: dbCfg, Schema: schema})
	if err != nil {
		t.Fatalf("NewPostgresStore(1): %v", err)
	}

	// Legacy job must NOT be accessible to any authenticated remote client or loopback client.
	for _, owner := range []domain.PrincipalID{"client:alice", "client:bob", "loopback:client"} {
		if _, err := st1.GetJobForOwner("legacy-job-1", owner); !errors.Is(err, store.ErrJobNotFound) {
			t.Fatalf("expected ErrJobNotFound for legacy job under %q, got %v", owner, err)
		}
		if _, err := st1.CancelJobForOwner("legacy-job-1", owner, "nope"); !errors.Is(err, store.ErrJobNotFound) {
			t.Fatalf("expected ErrJobNotFound cancelling legacy job under %q, got %v", owner, err)
		}
	}

	// Concurrent cross-owner submissions with identical request_id must remain isolated and atomic.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, owner := range []domain.PrincipalID{"client:alice", "client:bob"} {
		wg.Add(1)
		go func(o domain.PrincipalID) {
			defer wg.Done()
			jid := domain.JobID("job-" + string(o))
			_, _, err := st1.SubmitJob(store.SubmitJobParams{
				OwnerID:     o,
				RequestID:   "shared-req",
				Fingerprint: "fp-1",
				Job: &domain.Job{
					ID:       jid,
					Workload: workloads.CountPrimesV1,
					Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 10},
				},
				Tasks: []*domain.Task{{
					ID:       domain.TaskID(string(jid) + "-t0"),
					JobID:    jid,
					Ordinal:  0,
					Workload: workloads.CountPrimesV1,
					Input:    workloads.CountPrimesTaskInput{RangeStart: 1, RangeEnd: 10},
				}},
			})
			errs <- err
		}(owner)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent SubmitJob failed: %v", err)
		}
	}

	// Close and reopen PostgresStore (simulating controller restart / DB reconnect).
	_ = st1.Close()
	st2, err := postgres.NewPostgresStore(ctx, postgres.Options{Database: dbCfg, Schema: schema})
	if err != nil {
		t.Fatalf("NewPostgresStore(2): %v", err)
	}
	defer st2.Close()

	// Ownership survives restart.
	if _, err := st2.GetJobForOwner("job-client:alice", "client:alice"); err != nil {
		t.Fatalf("alice should still own her job after restart: %v", err)
	}
	if _, err := st2.GetJobForOwner("job-client:alice", "client:bob"); !errors.Is(err, store.ErrJobNotFound) {
		t.Fatalf("bob must not access alice job after restart, got %v", err)
	}
}

func TestPostgresCrossSecurityModeWorkerIdentityIsolation(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st1, err := postgres.NewPostgresStore(ctx, postgres.Options{Database: dbCfg, Schema: schema})
	if err != nil {
		t.Fatalf("NewPostgresStore(1): %v", err)
	}

	// Submit a job with 2 tasks so both mTLS and loopback workers have work to claim.
	if _, _, err := st1.SubmitJob(store.SubmitJobParams{
		OwnerID:     "client:alice",
		RequestID:   "req-worker-iso",
		Fingerprint: "fp-iso",
		Job: &domain.Job{
			ID:       "job-worker-iso",
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
		},
		Tasks: []*domain.Task{
			{
				ID:       "job-worker-iso-t0",
				JobID:    "job-worker-iso",
				Ordinal:  0,
				Workload: workloads.CountPrimesV1,
				Input:    workloads.CountPrimesTaskInput{RangeStart: 1, RangeEnd: 10},
			},
			{
				ID:       "job-worker-iso-t1",
				JobID:    "job-worker-iso",
				Ordinal:  1,
				Workload: workloads.CountPrimesV1,
				Input:    workloads.CountPrimesTaskInput{RangeStart: 11, RangeEnd: 20},
			},
		},
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	// 1. Authenticated mTLS worker "w1" registers and claims a task.
	mtlsSess, _, err := st1.RegisterWorker(store.RegisterWorkerParams{
		PrincipalID:        "worker:w1",
		WorkerID:           "w1",
		RegistrationID:     "shared-reg-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker(mtls): %v", err)
	}
	mtlsClaim, err := st1.ClaimTask(store.ClaimTaskParams{
		PrincipalID:        "worker:w1",
		WorkerID:           "w1",
		SessionID:          mtlsSess.SessionID,
		SlotID:             "slot-0",
		ClaimID:            "mtls-claim-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      5 * time.Second,
		AttemptDeadline:    15 * time.Second,
		SessionTimeout:     15 * time.Second,
	})
	if err != nil || mtlsClaim.Attempt == nil {
		t.Fatalf("ClaimTask(mtls): %v", err)
	}

	// 2. Plaintext loopback worker reusing worker_id="w1" and registration_id="shared-reg-1":
	//    Must NOT get mtlsSess.SessionID, and must NOT be able to access mtlsSess, mtlsClaim, or mtlsAttempt.
	loopSess, loopDedup, err := st1.RegisterWorker(store.RegisterWorkerParams{
		PrincipalID:        "loopback:worker",
		WorkerID:           "w1",
		RegistrationID:     "shared-reg-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker(loopback): %v", err)
	}
	if loopDedup || loopSess.SessionID == mtlsSess.SessionID {
		t.Fatalf("loopback worker inherited mTLS session! dedup=%v loop=%q mtls=%q", loopDedup, loopSess.SessionID, mtlsSess.SessionID)
	}
	if _, err := st1.HeartbeatForPrincipal("loopback:worker", "w1", mtlsSess.SessionID, 15*time.Second); !errors.Is(err, store.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for loopback heartbeat on mTLS session, got %v", err)
	}
	if _, err := st1.ClaimTask(store.ClaimTaskParams{
		PrincipalID:        "loopback:worker",
		WorkerID:           "w1",
		SessionID:          loopSess.SessionID,
		SlotID:             "slot-0",
		ClaimID:            "mtls-claim-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      5 * time.Second,
		AttemptDeadline:    15 * time.Second,
		SessionTimeout:     15 * time.Second,
	}); !errors.Is(err, store.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for loopback replay of mTLS claim_id, got %v", err)
	}
	if _, err := st1.RenewLeaseForPrincipal("loopback:worker", "w1", loopSess.SessionID, mtlsClaim.Task.ID, mtlsClaim.Attempt.ID, 5*time.Second, 15*time.Second); !errors.Is(err, store.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for loopback RenewLease on mTLS attempt, got %v", err)
	}
	if _, err := st1.ReportResult(store.ReportResultParams{
		PrincipalID: "loopback:worker",
		WorkerID:    "w1",
		SessionID:   loopSess.SessionID,
		TaskID:      mtlsClaim.Task.ID,
		AttemptID:   mtlsClaim.Attempt.ID,
		Result:      workloads.CountPrimesResult{PrimeCount: 4},
	}); !errors.Is(err, store.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for loopback ReportResult on mTLS attempt, got %v", err)
	}

	// 3. mTLS worker completes its attempt; loopback worker cannot replay its result.
	if _, err := st1.ReportResult(store.ReportResultParams{
		PrincipalID: "worker:w1",
		WorkerID:    "w1",
		SessionID:   mtlsSess.SessionID,
		TaskID:      mtlsClaim.Task.ID,
		AttemptID:   mtlsClaim.Attempt.ID,
		Result:      workloads.CountPrimesResult{PrimeCount: 4},
	}); err != nil {
		t.Fatalf("ReportResult(mtls): %v", err)
	}
	if _, err := st1.ReportResult(store.ReportResultParams{
		PrincipalID: "loopback:worker",
		WorkerID:    "w1",
		SessionID:   loopSess.SessionID,
		TaskID:      mtlsClaim.Task.ID,
		AttemptID:   mtlsClaim.Attempt.ID,
		Result:      workloads.CountPrimesResult{PrimeCount: 4},
	}); !errors.Is(err, store.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for loopback result replay on mTLS attempt, got %v", err)
	}

	// 4. Reverse direction: mTLS worker "w1" cannot access loopback session or legacy:unowned session.
	if _, err := st1.HeartbeatForPrincipal("worker:w1", "w1", loopSess.SessionID, 15*time.Second); !errors.Is(err, store.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for mTLS heartbeat on loopback session, got %v", err)
	}

	// 5. Simulate PostgreSQL-backed controller restart & certificate rotation for worker:w1.
	_ = st1.Close()
	st2, err := postgres.NewPostgresStore(ctx, postgres.Options{Database: dbCfg, Schema: schema})
	if err != nil {
		t.Fatalf("NewPostgresStore(2): %v", err)
	}
	defer st2.Close()

	// Replay registration_id="shared-reg-1" as worker:w1 (e.g. after cert rotation with same nexusgrid://worker/w1).
	rotatedSess, rotatedDedup, err := st2.RegisterWorker(store.RegisterWorkerParams{
		PrincipalID:        "worker:w1",
		WorkerID:           "w1",
		RegistrationID:     "shared-reg-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil || !rotatedDedup || rotatedSess.SessionID != mtlsSess.SessionID {
		t.Fatalf("expected mTLS worker:w1 identity continuity across restart/rotation, got sess=%+v dedup=%v err=%v", rotatedSess, rotatedDedup, err)
	}
	// Result replay for worker:w1's own attempt still works after restart.
	dup, err := st2.ReportResult(store.ReportResultParams{
		PrincipalID: "worker:w1",
		WorkerID:    "w1",
		SessionID:   rotatedSess.SessionID,
		TaskID:      mtlsClaim.Task.ID,
		AttemptID:   mtlsClaim.Attempt.ID,
		Result:      workloads.CountPrimesResult{PrimeCount: 4},
	})
	if err != nil || !dup {
		t.Fatalf("expected idempotent result replay for worker:w1 after restart, got dup=%v err=%v", dup, err)
	}
}
