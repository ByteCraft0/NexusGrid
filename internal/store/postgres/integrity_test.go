package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/store/postgres"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"github.com/jackc/pgx/v5/pgxpool"
)

func makePrimeJob(jobID domain.JobID, reqID domain.RequestID, rangeEnd, chunkSize int64) (*domain.Job, []*domain.Task) {
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: rangeEnd, ChunkSize: chunkSize}
	parts, _ := w.Partition(jobID, spec)
	tasks := make([]*domain.Task, 0, len(parts))
	for _, p := range parts {
		tasks = append(tasks, &domain.Task{
			ID:       p.ID,
			JobID:    jobID,
			Ordinal:  p.Ordinal,
			Workload: w.ID(),
			Input:    p.Input,
			State:    domain.TaskStatePending,
		})
	}
	job := &domain.Job{
		ID:              jobID,
		RequestID:       reqID,
		Workload:        w.ID(),
		WorkloadVersion: w.Version(),
		Input:           spec,
		State:           domain.JobStatePending,
	}
	return job, tasks
}

func TestPostgresConcurrentCapacityReservation(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	// 1. Concurrent job submissions near MaxJobs / MaxTotalTasks / MaxAttemptHistory.
	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			MaxJobs:           3,
			MaxTotalTasks:     6,
			MaxAttemptHistory: 12,
			MaxClaimRecords:   12,
			MaxWorkers:        2,
			MaxSlotsPerWorker: 4,
			RetryPolicy:       config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{10 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	const workers = 10
	var admitted atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			jid := domain.JobID(fmt.Sprintf("cap-job-%02d", idx))
			rid := domain.RequestID(fmt.Sprintf("cap-req-%02d", idx))
			job, tasks := makePrimeJob(jid, rid, 200, 100) // 2 tasks each -> 4 attempts reserved
			if _, _, err := st.SubmitJob(store.SubmitJobParams{
				RequestID:   rid,
				Fingerprint: "fp-cap",
				Job:         job,
				Tasks:       tasks,
			}); err == nil {
				admitted.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if got := admitted.Load(); got != 3 {
		t.Fatalf("concurrent SubmitJob admitted %d jobs, want exactly 3", got)
	}

	// Verify invariant: consumed + reserved <= MaxAttemptHistory.
	var totalTasks, totalAttempts int
	if err := st.Pool().QueryRow(ctx, `SELECT COUNT(*)::INT FROM tasks`).Scan(&totalTasks); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	if err := st.Pool().QueryRow(ctx, `SELECT COUNT(*)::INT FROM attempts`).Scan(&totalAttempts); err != nil {
		t.Fatalf("count attempts: %v", err)
	}
	if totalTasks != 6 || totalAttempts != 0 {
		t.Fatalf("unexpected task/attempt counts: tasks=%d attempts=%d", totalTasks, totalAttempts)
	}

	// 2. Concurrent registrations near MaxWorkers.
	var regOK atomic.Int32
	regStart := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-regStart
			_, _, err := st.RegisterWorker(store.RegisterWorkerParams{
				WorkerID:           domain.WorkerID(fmt.Sprintf("w-cap-%02d", idx)),
				RegistrationID:     domain.RegistrationID(fmt.Sprintf("reg-cap-%02d", idx)),
				SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
				TotalSlots:         2,
			})
			if err == nil {
				regOK.Add(1)
			}
		}(i)
	}
	close(regStart)
	wg.Wait()
	if got := regOK.Load(); got != 2 {
		t.Fatalf("concurrent RegisterWorker admitted %d workers, want exactly 2", got)
	}

	// 3. Retry-policy increase during active execution must fail when it would exceed capacity.
	err = st.SetRetryPolicy(config.RetryPolicy{
		MaxAttempts: 3,
		RetryDelays: []time.Duration{10 * time.Millisecond, 20 * time.Millisecond},
	})
	if !errors.Is(err, store.ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded on policy increase, got %v", err)
	}
}

func TestPostgresConcurrentClaimsAndSubmissionsNearCapacity(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			MaxJobs:           10,
			MaxTotalTasks:     4,
			MaxAttemptHistory: 8,
			MaxClaimRecords:   8,
			RetryPolicy:       config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{10 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Admit 1 job with 2 tasks (reserves 4 attempts out of 8).
	j1, t1 := makePrimeJob("j-init", "r-init", 200, 100)
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "r-init", Fingerprint: "fp", Job: j1, Tasks: t1,
	}); err != nil {
		t.Fatalf("SubmitJob j-init: %v", err)
	}

	sess, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-1", RegistrationID: "reg-1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 4,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// Concurrently claim tasks and submit more jobs near the 8-attempt limit.
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, _ = st.ClaimTask(store.ClaimTaskParams{
				WorkerID: sess.WorkerID, SessionID: sess.SessionID,
				SlotID:             domain.SlotID(fmt.Sprintf("s%d", idx)),
				ClaimID:            domain.ClaimID(fmt.Sprintf("c%d", idx)),
				SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
				LeaseDuration:      5 * time.Second,
				AttemptDeadline:    15 * time.Second,
				SessionTimeout:     10 * time.Second,
			})
		}(i)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			jid := domain.JobID(fmt.Sprintf("j-conc-%d", idx))
			rid := domain.RequestID(fmt.Sprintf("r-conc-%d", idx))
			j, ts := makePrimeJob(jid, rid, 200, 100) // 2 tasks = 4 attempts
			_, _, _ = st.SubmitJob(store.SubmitJobParams{
				RequestID: rid, Fingerprint: "fp", Job: j, Tasks: ts,
			})
		}(i)
	}
	close(start)
	wg.Wait()

	// Verify invariant: consumed attempts + SUM(GREATEST(2 - attempt_count, 0)) for nonterminal tasks <= 8.
	var consumed, reserved int
	if err := st.Pool().QueryRow(ctx, `SELECT COUNT(*)::INT FROM attempts`).Scan(&consumed); err != nil {
		t.Fatalf("count attempts: %v", err)
	}
	if err := st.Pool().QueryRow(ctx, `
		SELECT COALESCE(SUM(GREATEST(2 - t.attempt_count, 0)), 0)::INT
		FROM tasks t
		JOIN jobs j ON t.job_id = j.job_id
		WHERE j.state IN ('pending', 'running') AND t.state IN ('pending', 'leased')
	`).Scan(&reserved); err != nil {
		t.Fatalf("count reserved: %v", err)
	}
	if consumed+reserved > 8 {
		t.Fatalf("capacity invariant violated: consumed=%d + reserved=%d = %d > 8", consumed, reserved, consumed+reserved)
	}
}

func TestPostgresAcceptedResultReplayAtCapacity(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			MaxJobs:           1,
			MaxTotalTasks:     1,
			MaxAttemptHistory: 1,
			MaxClaimRecords:   1,
			RetryPolicy:       config.RetryPolicy{MaxAttempts: 1},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	j, ts := makePrimeJob("j-cap-1", "r-cap-1", 100, 100)
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "r-cap-1", Fingerprint: "fp", Job: j, Tasks: ts,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	sess, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-1", RegistrationID: "reg-1", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	c, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "c0",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || c.NoWork {
		t.Fatalf("ClaimTask: (%+v, %v)", c, err)
	}
	res, _ := w.Execute(ctx, c.Task.Input)
	if dup, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c.Task.ID, AttemptID: c.Attempt.ID,
		Result: res, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil || dup {
		t.Fatalf("ReportResult first = (%v, %v)", dup, err)
	}
	// Replay at capacity must succeed as duplicate.
	if dup, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: c.Task.ID, AttemptID: c.Attempt.ID,
		Result: res, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil || !dup {
		t.Fatalf("ReportResult replay at capacity = (%v, %v), want (true, nil)", dup, err)
	}
}

func TestPostgresCompetingControllersAndServerSideTermination(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	// 1. Two controllers start simultaneously: exactly one must win.
	var winners atomic.Int32
	var fenced atomic.Int32
	var stores []*postgres.PostgresStore
	var mu sync.Mutex
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			st, err := postgres.NewPostgresStore(ctx, postgres.Options{
				Database: dbCfg,
				Schema:   schema,
				HolderID: fmt.Sprintf("race-ctrl-%d", idx),
			})
			if err == nil {
				winners.Add(1)
				mu.Lock()
				stores = append(stores, st)
				mu.Unlock()
			} else if errors.Is(err, store.ErrControllerFenced) {
				fenced.Add(1)
			} else {
				t.Errorf("unexpected error from NewPostgresStore: %v", err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if winners.Load() != 1 || fenced.Load() != 1 {
		t.Fatalf("competing startup: winners=%d fenced=%d, want 1 and 1", winners.Load(), fenced.Load())
	}
	st1 := stores[0]
	defer st1.Close()

	// 2. Terminate st1's advisory-lock backend on PostgreSQL server side while st1 still has healthy pooled conns
	// and BEFORE the 2-second monitor runs.
	var terminated int
	if err := st1.Pool().QueryRow(ctx, `
		SELECT COUNT(*)::INT
		FROM (
			SELECT pg_terminate_backend(pid)
			FROM pg_locks
			WHERE locktype = 'advisory'
			  AND objsubid = 1
			  AND ((classid::bigint << 32) | (objid::bigint & x'ffffffff'::bigint)) = $1
		) t
	`, int64(0x4E58474354524C31)).Scan(&terminated); err != nil {
		t.Fatalf("pg_terminate_backend: %v", err)
	}
	if terminated != 1 {
		t.Fatalf("expected 1 terminated advisory-lock backend, got %d", terminated)
	}

	// New controller acquires authority immediately and advances epoch.
	st2, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		HolderID: "ctrl-takeover",
	})
	if err != nil {
		t.Fatalf("NewPostgresStore takeover: %v", err)
	}
	defer st2.Close()
	if st2.AuthorityEpoch() <= st1.AuthorityEpoch() {
		t.Fatalf("expected epoch advance: st1=%d st2=%d", st1.AuthorityEpoch(), st2.AuthorityEpoch())
	}

	// Old controller st1 still has usable pooled connections, yet its first mutation must be fenced immediately
	// via epoch validation inside withAuthTx (not waiting for the 2s monitor).
	if _, err := st1.NextJobID(); !errors.Is(err, store.ErrControllerFenced) {
		t.Fatalf("expected ErrControllerFenced on stale st1 mutation, got %v", err)
	}
}

func TestPostgresSequenceGapsExhaustionAndCorruption(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}

	// Create a job with a gap ID (job-000005) directly, leaving job-000001..000004 absent.
	j5, t5 := makePrimeJob("job-000005", "", 100, 100)
	if err := st.CreateJob(j5, t5); err != nil {
		t.Fatalf("CreateJob gap: %v", err)
	}
	_ = st.Close()

	// Restart: Recover must reconcile job sequence to >= 5 so NextJobID returns job-000006.
	st2, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore restart: %v", err)
	}
	defer st2.Close()

	nextID, err := st2.NextJobID()
	if err != nil {
		t.Fatalf("NextJobID: %v", err)
	}
	if nextID != "job-000006" {
		t.Fatalf("NextJobID after gap recovery = %q, want job-000006", nextID)
	}

	// Register a worker to allocate session-1, then corrupt session sequence below allocated max -> Recover must fail.
	if _, _, err := st2.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-seq", RegistrationID: "reg-seq", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1,
	}); err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	if _, err := st2.Pool().Exec(ctx, `UPDATE id_sequences SET next_val = 0 WHERE name = 'session'`); err != nil {
		t.Fatalf("corrupt session seq: %v", err)
	}
	if err := st2.Recover(ctx); !errors.Is(err, store.ErrCorruptStoreState) {
		t.Fatalf("expected ErrCorruptStoreState for lagging session sequence, got %v", err)
	}
	// Restore session sequence, then test sequence exhaustion at math.MaxInt64.
	if _, err := st2.Pool().Exec(ctx, `UPDATE id_sequences SET next_val = $1 WHERE name = 'job'`, int64(math.MaxInt64)); err != nil {
		t.Fatalf("set max job seq: %v", err)
	}
	if _, err := st2.NextJobID(); !errors.Is(err, store.ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded on job sequence exhaustion, got %v", err)
	}
}

func TestPostgresNonUTCSessionTimezoneAndBoundaries(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	// Configure non-UTC PostgreSQL session timezone (Asia/Kolkata +05:30).
	poolCfg, err := pgxpool.ParseConfig(dbCfg.URL)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	poolCfg.ConnConfig.RuntimeParams = map[string]string{
		"search_path": schema,
		"TimeZone":    "Asia/Kolkata",
	}
	tzPool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("NewWithConfig: %v", err)
	}
	defer tzPool.Close()

	// Verify Postgres session is indeed non-UTC.
	var tzName string
	if err := tzPool.QueryRow(ctx, "SHOW TimeZone").Scan(&tzName); err != nil {
		t.Fatalf("SHOW TimeZone: %v", err)
	}
	if tzName != "Asia/Kolkata" {
		t.Fatalf("unexpected TimeZone %q", tzName)
	}

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			RetryPolicy: config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{120 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	// Force session timezone on pooled connections to Asia/Kolkata.
	if _, err := st.Pool().Exec(ctx, "SET TIME ZONE 'Asia/Kolkata'"); err != nil {
		t.Fatalf("SET TIME ZONE: %v", err)
	}

	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	j, ts := makePrimeJob("j-tz", "r-tz", 100, 100)
	created, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "r-tz", Fingerprint: "fp-tz", Job: j, Tasks: ts,
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	if created.CreatedAt.Location() != time.UTC {
		t.Fatalf("expected UTC location on Job.CreatedAt, got %v", created.CreatedAt.Location())
	}

	sess, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-tz", RegistrationID: "reg-tz", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// Claim with short lease (80ms) and verify exact expiration + delayed retry eligibility.
	c1, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "c-tz-1",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      80 * time.Millisecond, AttemptDeadline: 200 * time.Millisecond, SessionTimeout: 10 * time.Second,
	})
	if err != nil || c1.NoWork {
		t.Fatalf("ClaimTask: (%+v, %v)", c1, err)
	}
	if c1.Attempt.LeaseExpiresAt.Location() != time.UTC || c1.Attempt.HardDeadline.Location() != time.UTC {
		t.Fatalf("expected UTC locations on attempt timestamps, got %v / %v", c1.Attempt.LeaseExpiresAt.Location(), c1.Attempt.HardDeadline.Location())
	}

	time.Sleep(110 * time.Millisecond)
	expAtt, _ := st.ExpireLeasesAndSessions(10 * time.Second)
	if expAtt != 1 {
		t.Fatalf("expected 1 expired attempt under non-UTC timezone, got %d", expAtt)
	}

	// Immediately after expiration, delayed retry (120ms) must not be claimable yet.
	cImmediate, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "c-tz-2a",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 10 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || !cImmediate.NoWork {
		t.Fatalf("expected NoWork before retry_ready_at, got (%+v, %v)", cImmediate, err)
	}

	time.Sleep(140 * time.Millisecond)
	c2, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: "c-tz-2b",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 10 * time.Second, SessionTimeout: 10 * time.Second,
	})
	if err != nil || c2.NoWork {
		t.Fatalf("expected retry claim after retry_ready_at, got (%+v, %v)", c2, err)
	}
}

func TestPostgresConstraintsAndHistoricalSessionReplay(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database:       dbCfg,
		Schema:         schema,
		SessionTimeout: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	j, ts := makePrimeJob("j-hist", "r-hist", 200, 100) // 2 tasks
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "r-hist", Fingerprint: "fp", Job: j, Tasks: ts,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	// Register session 1, claim and complete task 0.
	sess1, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-hist", RegistrationID: "reg-h1", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker 1: %v", err)
	}
	c0, err := st.ClaimTask(store.ClaimTaskParams{
		WorkerID: sess1.WorkerID, SessionID: sess1.SessionID, SlotID: "s0", ClaimID: "c-h0",
		SupportedWorkloads: []domain.WorkloadID{w.ID()},
		LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 80 * time.Millisecond,
	})
	if err != nil || c0.NoWork {
		t.Fatalf("ClaimTask: (%+v, %v)", c0, err)
	}
	res0, _ := w.Execute(ctx, c0.Task.Input)
	if _, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess1.WorkerID, SessionID: sess1.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: res0, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil {
		t.Fatalf("ReportResult 0: %v", err)
	}

	// Let session 1 expire, then re-register same worker_id with session 2.
	time.Sleep(110 * time.Millisecond)
	st.ExpireLeasesAndSessions(80 * time.Millisecond)

	sess2, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "w-hist", RegistrationID: "reg-h2", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 1,
	})
	if err != nil || sess2.SessionID == sess1.SessionID {
		t.Fatalf("RegisterWorker 2: (%+v, %v)", sess2, err)
	}

	// Historical report replay from sess1 for c0 must still succeed!
	if dup, err := st.ReportResult(store.ReportResultParams{
		WorkerID: sess1.WorkerID, SessionID: sess1.SessionID, TaskID: c0.Task.ID, AttemptID: c0.Attempt.ID,
		Result: res0, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
	}); err != nil || !dup {
		t.Fatalf("historical replay after session replacement = (%v, %v), want (true, nil)", dup, err)
	}

	// Direct SQL constraint verification:
	// 1. Two active attempts on the same task must be rejected.
	if _, err := st.Pool().Exec(ctx, `
		INSERT INTO attempts (attempt_id, job_id, task_id, attempt_number, worker_id, session_id, slot_id, claim_id, state, lease_expires_at, hard_deadline, created_at, updated_at)
		VALUES ('bad-att-1', 'j-hist', $1, 98, 'w-hist', $2, 's0', 'bad-c1', 'active', clock_timestamp(), clock_timestamp(), clock_timestamp(), clock_timestamp()),
		       ('bad-att-2', 'j-hist', $1, 99, 'w-hist', $2, 's1', 'bad-c2', 'active', clock_timestamp(), clock_timestamp(), clock_timestamp(), clock_timestamp())
	`, string(ts[1].ID), string(sess2.SessionID)); err == nil {
		t.Fatal("expected unique index violation for two active attempts on same task")
	}

	// 2. Cross-job task/attempt ownership mismatch must be rejected by fk_attempts_task_job.
	if _, err := st.Pool().Exec(ctx, `
		INSERT INTO jobs (job_id, workload, workload_version, input_json, state, created_at, updated_at)
		VALUES ('j-other', 'count_primes_v1', 'v1', '{}', 'pending', clock_timestamp(), clock_timestamp())
	`); err != nil {
		t.Fatalf("insert j-other: %v", err)
	}
	if _, err := st.Pool().Exec(ctx, `
		INSERT INTO attempts (attempt_id, job_id, task_id, attempt_number, worker_id, session_id, slot_id, claim_id, state, lease_expires_at, hard_deadline, created_at, updated_at)
		VALUES ('bad-fk-att', 'j-other', $1, 50, 'w-hist', $2, 's0', 'bad-fk-c', 'expired', clock_timestamp(), clock_timestamp(), clock_timestamp(), clock_timestamp())
	`, string(ts[1].ID), string(sess2.SessionID)); err == nil {
		t.Fatal("expected fk_attempts_task_job violation for mismatched job_id/task_id")
	}
}

func TestPostgresConcurrentRetryPolicyAndCapacityConsistency(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ctx := context.Background()

	st, err := postgres.NewPostgresStore(ctx, postgres.Options{
		Database: dbCfg,
		Schema:   schema,
		Limits: store.StoreLimits{
			MaxJobs:           20,
			MaxTotalTasks:     20,
			MaxAttemptHistory: 24,
			MaxClaimRecords:   24,
			RetryPolicy:       config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{1 * time.Millisecond}},
		},
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	sess, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID:           "w-pol",
		RegistrationID:     "reg-pol",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         4,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	var wg sync.WaitGroup
	start := make(chan struct{})

	// 1. Concurrent SetRetryPolicy updaters toggling between MaxAttempts=1, 2, 3.
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			policies := []config.RetryPolicy{
				{MaxAttempts: 1},
				{MaxAttempts: 2, RetryDelays: []time.Duration{1 * time.Millisecond}},
				{MaxAttempts: 3, RetryDelays: []time.Duration{1 * time.Millisecond, 2 * time.Millisecond}},
			}
			for j := 0; j < 8; j++ {
				_ = st.SetRetryPolicy(policies[(idx+j)%len(policies)])
			}
		}(i)
	}

	// 2. Concurrent SubmitJob callers.
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			jid := domain.JobID(fmt.Sprintf("pol-job-%02d", idx))
			rid := domain.RequestID(fmt.Sprintf("pol-req-%02d", idx))
			job, tasks := makePrimeJob(jid, rid, 100, 100)
			_, _, _ = st.SubmitJob(store.SubmitJobParams{
				RequestID: rid, Fingerprint: "fp-pol", Job: job, Tasks: tasks,
			})
		}(i)
	}

	// 3. Concurrent ClaimTask + ReportResult (retryable failure) workers.
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			for j := 0; j < 6; j++ {
				out, err := st.ClaimTask(store.ClaimTaskParams{
					WorkerID: sess.WorkerID, SessionID: sess.SessionID,
					SlotID:             domain.SlotID(fmt.Sprintf("slot-%d", idx)),
					ClaimID:            domain.ClaimID(fmt.Sprintf("pol-claim-%d-%d", idx, j)),
					SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
					LeaseDuration:      5 * time.Second,
					AttemptDeadline:    15 * time.Second,
					SessionTimeout:     10 * time.Second,
				})
				if err != nil || out == nil || out.NoWork {
					time.Sleep(2 * time.Millisecond)
					continue
				}
				if (idx+j)%2 == 0 {
					_, _ = st.ReportResult(store.ReportResultParams{
						WorkerID: sess.WorkerID, SessionID: sess.SessionID,
						TaskID: out.Task.ID, AttemptID: out.Attempt.ID,
						Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
					})
				} else {
					res, _ := w.Execute(ctx, out.Task.Input)
					_, _ = st.ReportResult(store.ReportResultParams{
						WorkerID: sess.WorkerID, SessionID: sess.SessionID,
						TaskID: out.Task.ID, AttemptID: out.Attempt.ID,
						Result: res, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
					})
				}
			}
		}(i)
	}

	close(start)
	wg.Wait()

	// Verify capacity invariant holds under the committed store_policy row.
	var maxAttempts, attemptCount, claimCount, reserved int
	if err := st.Pool().QueryRow(ctx, `SELECT max_attempts FROM store_policy WHERE id = 1`).Scan(&maxAttempts); err != nil {
		t.Fatalf("query store_policy: %v", err)
	}
	if err := st.Pool().QueryRow(ctx, `SELECT COUNT(*)::INT FROM attempts`).Scan(&attemptCount); err != nil {
		t.Fatalf("count attempts: %v", err)
	}
	if err := st.Pool().QueryRow(ctx, `SELECT COUNT(*)::INT FROM task_claim_requests`).Scan(&claimCount); err != nil {
		t.Fatalf("count claims: %v", err)
	}
	if err := st.Pool().QueryRow(ctx, `
		SELECT COALESCE(SUM(GREATEST(0, $1 - attempt_count) - CASE WHEN state = 'leased' THEN 1 ELSE 0 END), 0)::INT
		FROM tasks WHERE state IN ('pending', 'leased')
	`, maxAttempts).Scan(&reserved); err != nil {
		t.Fatalf("query reserved obligations: %v", err)
	}
	if attemptCount+reserved > 24 || claimCount+reserved > 24 {
		t.Fatalf("capacity invariant violated: attempts=%d claims=%d reserved=%d max=24", attemptCount, claimCount, reserved)
	}

	// Verify a committed SetRetryPolicy(MaxAttempts=1) immediately governs subsequent failure processing.
	if err := st.SetRetryPolicy(config.RetryPolicy{MaxAttempts: 1}); err != nil {
		t.Fatalf("SetRetryPolicy(MaxAttempts=1): %v", err)
	}
	jFinal, tFinal := makePrimeJob("pol-final-job", "pol-final-req", 100, 100)
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "pol-final-req", Fingerprint: "fp-final", Job: jFinal, Tasks: tFinal,
	}); err != nil {
		t.Fatalf("SubmitJob final: %v", err)
	}
	for {
		out, err := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: sess.WorkerID, SessionID: sess.SessionID,
			SlotID: "slot-0", ClaimID: domain.ClaimID(fmt.Sprintf("final-claim-%d", time.Now().UnixNano())),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
		})
		if err != nil {
			t.Fatalf("ClaimTask final: %v", err)
		}
		if out.NoWork {
			break
		}
		if out.Task.JobID == "pol-final-job" {
			if _, err := st.ReportResult(store.ReportResultParams{
				WorkerID: sess.WorkerID, SessionID: sess.SessionID,
				TaskID: out.Task.ID, AttemptID: out.Attempt.ID,
				Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
			}); err != nil {
				t.Fatalf("ReportResult final: %v", err)
			}
			gotTask, err := st.GetTask(out.Task.ID)
			if err != nil {
				t.Fatalf("GetTask final: %v", err)
			}
			if gotTask.State != domain.TaskStateFailed {
				t.Fatalf("expected task to be terminal failed under MaxAttempts=1, got %s", gotTask.State)
			}
			break
		}
		// Drain any earlier pending task cleanly.
		res, _ := w.Execute(ctx, out.Task.Input)
		_, _ = st.ReportResult(store.ReportResultParams{
			WorkerID: sess.WorkerID, SessionID: sess.SessionID,
			TaskID: out.Task.ID, AttemptID: out.Attempt.ID,
			Result: res, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
		})
	}
}
