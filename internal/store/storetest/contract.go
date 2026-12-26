package storetest

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

// StoreFactory creates a fresh DistributedStore with the given limits for a single contract subtest.
type StoreFactory func(t *testing.T, limits store.StoreLimits) store.DistributedStore

func makePrimeJob(jobID domain.JobID, reqID domain.RequestID, start, end, chunk int64) (*domain.Job, []*domain.Task) {
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: start, RangeEnd: end, ChunkSize: chunk}
	parts, err := w.Partition(jobID, spec)
	if err != nil {
		panic(err)
	}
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

// RunDistributedStoreContractSuite runs behavioral parity tests against any DistributedStore implementation.
func RunDistributedStoreContractSuite(t *testing.T, newStore StoreFactory) {
	t.Run("SubmitJobAndReplay", func(t *testing.T) {
		st := newStore(t, store.StoreLimits{})
		job, tasks := makePrimeJob("job-1", "req-1", 1, 100, 50)

		got, dup, err := st.SubmitJob(store.SubmitJobParams{
			RequestID:   "req-1",
			Fingerprint: "fp-1",
			Job:         job,
			Tasks:       tasks,
		})
		if err != nil || dup || got.ID != "job-1" || got.Progress.TotalTasks != 2 {
			t.Fatalf("SubmitJob = (%+v, %v, %v)", got, dup, err)
		}

		// Idempotent replay.
		got2, dup2, err := st.SubmitJob(store.SubmitJobParams{
			RequestID:   "req-1",
			Fingerprint: "fp-1",
			Job:         job,
			Tasks:       tasks,
		})
		if err != nil || !dup2 || got2.ID != "job-1" {
			t.Fatalf("SubmitJob replay = (%+v, %v, %v)", got2, dup2, err)
		}

		// Conflicting request_id reuse.
		job2, tasks2 := makePrimeJob("job-2", "req-1", 1, 200, 50)
		_, _, err = st.SubmitJob(store.SubmitJobParams{
			RequestID:   "req-1",
			Fingerprint: "fp-different",
			Job:         job2,
			Tasks:       tasks2,
		})
		if !errors.Is(err, store.ErrConflictingRequest) {
			t.Fatalf("expected ErrConflictingRequest, got %v", err)
		}
	})

	t.Run("WorkerRegistrationAndCapacity", func(t *testing.T) {
		st := newStore(t, store.StoreLimits{
			MaxWorkers:             2,
			MaxSlotsPerWorker:      4,
			MaxRegistrationRecords: 2,
		})

		sess, dup, err := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID:           "w1",
			RegistrationID:     "reg-1",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			TotalSlots:         2,
		})
		if err != nil || dup || sess.Status != domain.SessionStatusActive {
			t.Fatalf("RegisterWorker = (%+v, %v, %v)", sess, dup, err)
		}

		// Idempotent replay.
		sess2, dup2, err := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID:           "w1",
			RegistrationID:     "reg-1",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			TotalSlots:         2,
		})
		if err != nil || !dup2 || sess2.SessionID != sess.SessionID {
			t.Fatalf("RegisterWorker replay = (%+v, %v, %v)", sess2, dup2, err)
		}

		// Conflicting registration_id.
		_, _, err = st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID:           "w1",
			RegistrationID:     "reg-1",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			TotalSlots:         3,
		})
		if !errors.Is(err, store.ErrConflictingRegistration) {
			t.Fatalf("expected ErrConflictingRegistration, got %v", err)
		}

		// Active session protection.
		_, _, err = st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID:           "w1",
			RegistrationID:     "reg-2",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			TotalSlots:         2,
		})
		if !errors.Is(err, store.ErrSessionActive) {
			t.Fatalf("expected ErrSessionActive, got %v", err)
		}

		// Exceeding slot limit.
		_, _, err = st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID:           "w2",
			RegistrationID:     "reg-w2",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			TotalSlots:         5,
		})
		if !errors.Is(err, store.ErrResourceLimitExceeded) {
			t.Fatalf("expected ErrResourceLimitExceeded for slots, got %v", err)
		}
	})

	t.Run("ClaimIdempotencyConcurrentAssignmentsAndSlotCapacity", func(t *testing.T) {
		st := newStore(t, store.StoreLimits{})
		job, tasks := makePrimeJob("job-conc", "req-conc", 1, 1000, 100) // 10 tasks
		if _, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-conc", Fingerprint: "fp-conc", Job: job, Tasks: tasks,
		}); err != nil {
			t.Fatalf("SubmitJob: %v", err)
		}

		w1, _, err := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID: "w1", RegistrationID: "r1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 5,
		})
		if err != nil {
			t.Fatalf("RegisterWorker w1: %v", err)
		}
		w2, _, err := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID: "w2", RegistrationID: "r2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 5,
		})
		if err != nil {
			t.Fatalf("RegisterWorker w2: %v", err)
		}

		// Concurrent claims across 10 slots for 10 tasks.
		var wg sync.WaitGroup
		claimedTasks := make(chan domain.TaskID, 10)
		errs := make(chan error, 10)
		for i := 0; i < 5; i++ {
			wg.Add(2)
			go func(idx int) {
				defer wg.Done()
				out, err := st.ClaimTask(store.ClaimTaskParams{
					WorkerID: w1.WorkerID, SessionID: w1.SessionID,
					SlotID:             domain.SlotID(fmt.Sprintf("slot-%d", idx)),
					ClaimID:            domain.ClaimID(fmt.Sprintf("c-w1-%d", idx)),
					SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
					LeaseDuration:      5 * time.Second,
					AttemptDeadline:    15 * time.Second,
					SessionTimeout:     10 * time.Second,
				})
				if err != nil {
					errs <- err
					return
				}
				if !out.NoWork {
					claimedTasks <- out.Task.ID
				}
			}(i)
			go func(idx int) {
				defer wg.Done()
				out, err := st.ClaimTask(store.ClaimTaskParams{
					WorkerID: w2.WorkerID, SessionID: w2.SessionID,
					SlotID:             domain.SlotID(fmt.Sprintf("slot-%d", idx)),
					ClaimID:            domain.ClaimID(fmt.Sprintf("c-w2-%d", idx)),
					SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
					LeaseDuration:      5 * time.Second,
					AttemptDeadline:    15 * time.Second,
					SessionTimeout:     10 * time.Second,
				})
				if err != nil {
					errs <- err
					return
				}
				if !out.NoWork {
					claimedTasks <- out.Task.ID
				}
			}(i)
		}
		wg.Wait()
		close(claimedTasks)
		close(errs)

		for err := range errs {
			t.Fatalf("concurrent ClaimTask error: %v", err)
		}
		seen := make(map[domain.TaskID]bool)
		for tid := range claimedTasks {
			if seen[tid] {
				t.Fatalf("duplicate task claimed: %s", tid)
			}
			seen[tid] = true
		}
		if len(seen) != 10 {
			t.Fatalf("claimed %d unique tasks, want 10", len(seen))
		}

		// Idempotent claim replay on w1 slot-0.
		replay, err := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID,
			SlotID: "slot-0", ClaimID: "c-w1-0",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
		})
		if err != nil || !replay.Deduplicated {
			t.Fatalf("expected deduplicated claim replay, got (%+v, %v)", replay, err)
		}

		// Slot occupied / no available slots.
		_, err = st.ClaimTask(store.ClaimTaskParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID,
			SlotID: "slot-0", ClaimID: "c-w1-extra",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
		})
		if !errors.Is(err, store.ErrSlotOccupied) {
			t.Fatalf("expected ErrSlotOccupied, got %v", err)
		}
	})

	t.Run("LeaseRenewalExpirationWorkerLossAndRetry", func(t *testing.T) {
		policy := config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{20 * time.Millisecond}}
		st := newStore(t, store.StoreLimits{RetryPolicy: policy})
		job, tasks := makePrimeJob("job-retry", "req-retry", 1, 100, 100)
		if _, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-retry", Fingerprint: "fp-retry", Job: job, Tasks: tasks,
		}); err != nil {
			t.Fatalf("SubmitJob: %v", err)
		}
		w1, _, err := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID: "w1", RegistrationID: "r1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1,
		})
		if err != nil {
			t.Fatalf("RegisterWorker: %v", err)
		}

		out, err := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, SlotID: "s0", ClaimID: "c1",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      300 * time.Millisecond, AttemptDeadline: 5 * time.Second, SessionTimeout: 5 * time.Second,
		})
		if err != nil || out.NoWork {
			t.Fatalf("ClaimTask = (%+v, %v)", out, err)
		}

		// RenewLease extends lease well beyond the initial 300ms window.
		renewed, err := st.RenewLease(w1.WorkerID, w1.SessionID, out.Task.ID, out.Attempt.ID, 500*time.Millisecond, 5*time.Second)
		if err != nil || !renewed.LeaseExpiresAt.After(out.Attempt.LeaseExpiresAt) {
			t.Fatalf("RenewLease = (%+v, %v)", renewed, err)
		}

		// Wait for the renewed 500ms lease to expire and sweep via ExpireLeasesAndSessions.
		time.Sleep(550 * time.Millisecond)
		ea, _ := st.ExpireLeasesAndSessions(5 * time.Second)
		if ea != 1 {
			t.Fatalf("expected 1 expired attempt, got %d", ea)
		}

		// Stale attempt rejected.
		wHandler := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
		_, err = st.ReportResult(store.ReportResultParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: out.Task.ID, AttemptID: out.Attempt.ID,
			Result: workloads.CountPrimesResult{PrimeCount: 25}, ValidateResult: wHandler.ValidateResult, Aggregate: wHandler.Aggregate,
		})
		if !errors.Is(err, store.ErrLeaseExpired) && !errors.Is(err, store.ErrAttemptNotActive) {
			t.Fatalf("expected stale expired attempt rejection, got %v", err)
		}

		// Wait for retry_ready_at and claim attempt 2.
		time.Sleep(40 * time.Millisecond)
		out2, err := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, SlotID: "s0", ClaimID: "c2",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 10 * time.Second, SessionTimeout: 5 * time.Second,
		})
		if err != nil || out2.NoWork || out2.Attempt.AttemptNumber != 2 {
			t.Fatalf("ClaimTask attempt 2 = (%+v, %v)", out2, err)
		}

		// Complete attempt 2 + verify idempotent replay.
		dup, err := st.ReportResult(store.ReportResultParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: out2.Task.ID, AttemptID: out2.Attempt.ID,
			Result: workloads.CountPrimesResult{PrimeCount: 25}, ValidateResult: wHandler.ValidateResult, Aggregate: wHandler.Aggregate,
		})
		if err != nil || dup {
			t.Fatalf("ReportResult = (%v, %v)", dup, err)
		}
		dup2, err := st.ReportResult(store.ReportResultParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: out2.Task.ID, AttemptID: out2.Attempt.ID,
			Result: workloads.CountPrimesResult{PrimeCount: 25}, ValidateResult: wHandler.ValidateResult, Aggregate: wHandler.Aggregate,
		})
		if err != nil || !dup2 {
			t.Fatalf("ReportResult replay = (%v, %v)", dup2, err)
		}
	})

	t.Run("FailureReplayAndRetryExhaustion", func(t *testing.T) {
		policy := config.RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{10 * time.Millisecond}}
		st := newStore(t, store.StoreLimits{RetryPolicy: policy})
		job, tasks := makePrimeJob("job-fail", "req-fail", 1, 100, 50)
		if _, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-fail", Fingerprint: "fp-fail", Job: job, Tasks: tasks,
		}); err != nil {
			t.Fatalf("SubmitJob: %v", err)
		}
		w1, _, _ := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID: "w1", RegistrationID: "r1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2,
		})

		a1, _ := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, SlotID: "s0", ClaimID: "c1",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 10 * time.Second, SessionTimeout: 5 * time.Second,
		})
		fail1 := &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true}
		if dup, err := st.ReportResult(store.ReportResultParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: a1.Task.ID, AttemptID: a1.Attempt.ID, Failure: fail1,
		}); err != nil || dup {
			t.Fatalf("ReportResult fail1 = (%v, %v)", dup, err)
		}

		// Replay failure report on attempt 1.
		if dup, err := st.ReportResult(store.ReportResultParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: a1.Task.ID, AttemptID: a1.Attempt.ID, Failure: fail1,
		}); err != nil || !dup {
			t.Fatalf("ReportResult fail1 replay = (%v, %v)", dup, err)
		}

		time.Sleep(25 * time.Millisecond)
		// Claim attempt 2 on same task and exhaust retries.
		a2, _ := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, SlotID: "s0", ClaimID: "c2",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 10 * time.Second, SessionTimeout: 5 * time.Second,
		})
		if a2.Task.ID != a1.Task.ID || a2.Attempt.AttemptNumber != 2 {
			t.Fatalf("expected attempt 2 on same task, got %+v", a2)
		}
		if _, err := st.ReportResult(store.ReportResultParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: a2.Task.ID, AttemptID: a2.Attempt.ID, Failure: fail1,
		}); err != nil {
			t.Fatalf("ReportResult fail2: %v", err)
		}

		gotJob, err := st.GetJob("job-fail")
		if err != nil || gotJob.State != domain.JobStateFailed {
			t.Fatalf("expected job-fail to be failed, got (%+v, %v)", gotJob, err)
		}
	})

	t.Run("CancellationAndPagination", func(t *testing.T) {
		st := newStore(t, store.StoreLimits{})
		job, tasks := makePrimeJob("job-cancel", "req-cancel", 1, 500, 100) // 5 tasks
		if _, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-cancel", Fingerprint: "fp-cancel", Job: job, Tasks: tasks,
		}); err != nil {
			t.Fatalf("SubmitJob: %v", err)
		}
		w1, _, _ := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID: "w1", RegistrationID: "r1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2,
		})
		a1, _ := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, SlotID: "s0", ClaimID: "c1",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 10 * time.Second, SessionTimeout: 5 * time.Second,
		})

		cancelled, err := st.CancelJob("job-cancel", "stop")
		if err != nil || cancelled.State != domain.JobStateCancelled {
			t.Fatalf("CancelJob = (%+v, %v)", cancelled, err)
		}

		// Late result rejected.
		wHandler := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
		_, err = st.ReportResult(store.ReportResultParams{
			WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: a1.Task.ID, AttemptID: a1.Attempt.ID,
			Result: workloads.CountPrimesResult{PrimeCount: 25}, ValidateResult: wHandler.ValidateResult, Aggregate: wHandler.Aggregate,
		})
		if err == nil {
			t.Fatal("expected late result on cancelled job to be rejected")
		}

		// Pagination.
		_, page1, _, nextOff, trunc, err := st.GetJobDetailsPage("job-cancel", 0, 2)
		if err != nil || len(page1) != 2 || nextOff != 2 || !trunc {
			t.Fatalf("page1 = (len=%d, next=%d, trunc=%v, err=%v)", len(page1), nextOff, trunc, err)
		}
		_, page2, _, nextOff2, trunc2, err := st.GetJobDetailsPage("job-cancel", 2, 10)
		if err != nil || len(page2) != 3 || nextOff2 != 5 || trunc2 {
			t.Fatalf("page2 = (len=%d, next=%d, trunc=%v, err=%v)", len(page2), nextOff2, trunc2, err)
		}
	})

	t.Run("HistoricalCapacityReservation", func(t *testing.T) {
		policy := config.RetryPolicy{MaxAttempts: 3, RetryDelays: []time.Duration{time.Second, 2 * time.Second}}
		// 2 tasks * 3 attempts = 6 capacity.
		st := newStore(t, store.StoreLimits{
			MaxAttemptHistory: 6,
			MaxClaimRecords:   6,
			RetryPolicy:       policy,
		})
		job1, tasks1 := makePrimeJob("job-cap1", "req-cap1", 1, 200, 100) // 2 tasks -> reserves 6
		if _, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-cap1", Fingerprint: "fp-cap1", Job: job1, Tasks: tasks1,
		}); err != nil {
			t.Fatalf("SubmitJob cap1: %v", err)
		}

		// Second job should be rejected because all 6 attempt slots are reserved for job-cap1.
		job2, tasks2 := makePrimeJob("job-cap2", "req-cap2", 1, 100, 100)
		_, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-cap2", Fingerprint: "fp-cap2", Job: job2, Tasks: tasks2,
		})
		if !errors.Is(err, store.ErrResourceLimitExceeded) {
			t.Fatalf("expected ErrResourceLimitExceeded, got %v", err)
		}

		// Duplicate replay at full capacity must still succeed.
		_, dup, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-cap1", Fingerprint: "fp-cap1", Job: job1, Tasks: tasks1,
		})
		if err != nil || !dup {
			t.Fatalf("expected duplicate replay at full capacity to succeed, got (%v, %v)", dup, err)
		}
	})

	t.Run("EndToEndAggregation", func(t *testing.T) {
		st := newStore(t, store.StoreLimits{})
		job, tasks := makePrimeJob("job-agg", "req-agg", 1, 100000, 25000) // 4 tasks, expected 9592
		if _, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: "req-agg", Fingerprint: "fp-agg", Job: job, Tasks: tasks,
		}); err != nil {
			t.Fatalf("SubmitJob: %v", err)
		}
		w1, _, _ := st.RegisterWorker(store.RegisterWorkerParams{
			WorkerID: "w1", RegistrationID: "r1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2,
		})
		wHandler := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
		var seq atomic.Int64
		for {
			claimID := domain.ClaimID(fmt.Sprintf("c-%d", seq.Add(1)))
			out, err := st.ClaimTask(store.ClaimTaskParams{
				WorkerID: w1.WorkerID, SessionID: w1.SessionID, SlotID: "s0", ClaimID: claimID,
				SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
				LeaseDuration:      5 * time.Second, AttemptDeadline: 10 * time.Second, SessionTimeout: 5 * time.Second,
			})
			if err != nil {
				t.Fatalf("ClaimTask: %v", err)
			}
			if out.NoWork {
				break
			}
			res, err := wHandler.Execute(t.Context(), out.Task.Input)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, err := st.ReportResult(store.ReportResultParams{
				WorkerID: w1.WorkerID, SessionID: w1.SessionID, TaskID: out.Task.ID, AttemptID: out.Attempt.ID,
				Result: res, ValidateResult: wHandler.ValidateResult, Aggregate: wHandler.Aggregate,
			}); err != nil {
				t.Fatalf("ReportResult: %v", err)
			}
		}
		got, err := st.GetJob("job-agg")
		if err != nil || got.State != domain.JobStateCompleted {
			t.Fatalf("GetJob = (%+v, %v)", got, err)
		}
		jr, ok := got.Result.(workloads.CountPrimesJobResult)
		if !ok || jr.PrimeCount != 9592 {
			t.Fatalf("got PrimeCount=%v, want 9592", got.Result)
		}
	})
}
