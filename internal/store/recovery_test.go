package store

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func TestRecoverySchedulingBackoffAndNonBlocking(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-sched", 2)
	if _, _, err := st.SubmitJob(SubmitJobParams{RequestID: "req-sched", Fingerprint: "fp", Job: job, Tasks: tasks}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	sess, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         2,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// Claim task 1 and report a transient failure.
	c1, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})
	if err != nil || c1.NoWork {
		t.Fatalf("ClaimTask 1: %+v err=%v", c1, err)
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: sess.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
	}); err != nil {
		t.Fatalf("ReportResult transient failure: %v", err)
	}

	// Task 1 is now in 1s backoff. Claiming again immediately must NOT block Task 2!
	c2, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-1", ClaimID: "c2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})
	if err != nil || c2.NoWork || c2.Task.ID != tasks[1].ID {
		t.Fatalf("expected Task 2 to be claimed while Task 1 is in backoff, got %+v err=%v", c2, err)
	}

	// Advance 999ms (just before 1s boundary): Task 1 must NOT be claimable prematurely.
	now = now.Add(999 * time.Millisecond)
	cPremature, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-2", ClaimID: "c-premature",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})
	if err != nil || !cPremature.NoWork {
		t.Fatalf("expected NoWork before retry_ready_at boundary, got %+v err=%v", cPremature, err)
	}

	// Advance 1ms (exact 1s boundary): Task 1 IS claimable with AttemptNumber=2 and fresh AttemptID.
	now = now.Add(1 * time.Millisecond)
	cRetry, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-2", ClaimID: "c-retry",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})
	if err != nil || cRetry.NoWork {
		t.Fatalf("expected Task 1 retry claim at exact boundary, got %+v err=%v", cRetry, err)
	}
	if cRetry.Task.ID != tasks[0].ID || cRetry.Attempt.AttemptNumber != 2 || cRetry.Attempt.ID == c1.Attempt.ID {
		t.Fatalf("unexpected retry assignment: task=%s attempt=%s num=%d", cRetry.Task.ID, cRetry.Attempt.ID, cRetry.Attempt.AttemptNumber)
	}
}

func TestRecoverySimultaneousLeaseAndSessionExpiryDoesNotDoubleCount(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-sim", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-sim", Fingerprint: "fp", Job: job, Tasks: tasks})
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	claim, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-1", ClaimID: "c-sim",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})

	// Advance past both lease expiry and session timeout simultaneously.
	now = now.Add(20 * time.Second)
	expAtts, expSess := st.ExpireLeasesAndSessions(15 * time.Second)
	if expAtts != 1 || expSess != 1 {
		t.Fatalf("expected 1 expired attempt and 1 expired session, got (%d, %d)", expAtts, expSess)
	}
	// Second sweep must be a no-op.
	expAtts2, expSess2 := st.ExpireLeasesAndSessions(15 * time.Second)
	if expAtts2 != 0 || expSess2 != 0 {
		t.Fatalf("expected 0 on second sweep, got (%d, %d)", expAtts2, expSess2)
	}

	gotTask, _ := st.GetTask(claim.Task.ID)
	if gotTask.AttemptCount != 1 || gotTask.State != domain.TaskStatePending {
		t.Fatalf("expected AttemptCount=1 and TaskStatePending, got count=%d state=%s", gotTask.AttemptCount, gotTask.State)
	}
	gotSess, _ := st.GetWorkerSession("w1")
	if gotSess.OccupiedSlots != 0 || gotSess.Status != domain.SessionStatusInactive {
		t.Fatalf("expected slot released and session inactive, got occupied=%d status=%s", gotSess.OccupiedSlots, gotSess.Status)
	}
}

func TestRecoveryFailureReportIdempotencyAndStaleFencing(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-idem", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-idem", Fingerprint: "fp", Job: job, Tasks: tasks})
	s1, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1,
	})
	s2, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID: "w2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1,
	})

	c1, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: s1.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})

	failReport := ReportResultParams{
		WorkerID: "w1", SessionID: s1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
	}
	if dup, err := st.ReportResult(failReport); err != nil || dup {
		t.Fatalf("first failure report: dup=%v err=%v", dup, err)
	}
	taskAfterFail, _ := st.GetTask(c1.Task.ID)
	origRetryAt := *taskAfterFail.RetryReadyAt

	// Replay identical failure report after 500ms (lost ack): must be idempotent, must NOT change RetryReadyAt or AttemptCount.
	now = now.Add(500 * time.Millisecond)
	if dup, err := st.ReportResult(failReport); err != nil || !dup {
		t.Fatalf("replayed failure report: expected dup=true, nil; got dup=%v err=%v", dup, err)
	}
	taskAfterReplay, _ := st.GetTask(c1.Task.ID)
	if taskAfterReplay.AttemptCount != 1 || !taskAfterReplay.RetryReadyAt.Equal(origRetryAt) {
		t.Fatalf("replay mutated task state: count=%d retryAt=%v", taskAfterReplay.AttemptCount, taskAfterReplay.RetryReadyAt)
	}

	// Conflicting failure report on same attempt must be rejected.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: s1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "different", Retryable: true},
	}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult on conflicting failure replay, got %v", err)
	}

	// Advance past backoff, w2 claims Attempt 2 and completes the job.
	now = now.Add(1 * time.Second)
	c2, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w2", SessionID: s2.SessionID, SlotID: "slot-1", ClaimID: "c2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})
	if c2.Attempt.AttemptNumber != 2 {
		t.Fatalf("expected AttemptNumber=2, got %d", c2.Attempt.AttemptNumber)
	}

	// Replay w1's accepted failure report while Attempt 2 is active: still idempotent, does not disturb Attempt 2!
	if dup, err := st.ReportResult(failReport); err != nil || !dup {
		t.Fatalf("replay after reassignment: expected dup=true, nil; got dup=%v err=%v", dup, err)
	}
	// Complete Attempt 2.
	if dup, err := st.ReportResult(ReportResultParams{
		WorkerID: "w2", SessionID: s2.SessionID, TaskID: c2.Task.ID, AttemptID: c2.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 4},
		Aggregate: func(res []domain.TaskResult) (domain.JobResult, error) {
			return workloads.CountPrimesJobResult{PrimeCount: 4}, nil
		},
	}); err != nil || dup {
		t.Fatalf("complete Attempt 2: dup=%v err=%v", dup, err)
	}

	// Replay both w1's accepted failure report and w2's accepted success report after job completion.
	if dup, err := st.ReportResult(failReport); err != nil || !dup {
		t.Fatalf("failure replay after job completion: dup=%v err=%v", dup, err)
	}
	if dup, err := st.ReportResult(ReportResultParams{
		WorkerID: "w2", SessionID: s2.SessionID, TaskID: c2.Task.ID, AttemptID: c2.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 4},
	}); err != nil || !dup {
		t.Fatalf("success replay after job completion: dup=%v err=%v", dup, err)
	}
}

func TestRecoveryExhaustionPreservesCompletedSiblingsAndCancelsPending(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-exh", 3)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-exh", Fingerprint: "fp", Job: job, Tasks: tasks})
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1,
	})

	// Task 1 completes successfully.
	c1, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})
	_, _ = st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: sess.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 10},
	})

	// Task 2 fails 3 times (exhausts default MaxAttempts=3).
	for i := 1; i <= 3; i++ {
		c, err := st.ClaimTask(ClaimTaskParams{
			WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-1", ClaimID: domain.ClaimID(fmt.Sprintf("c2-%d", i)),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
		})
		if err != nil || c.NoWork || c.Task.ID != tasks[1].ID {
			t.Fatalf("attempt %d claim failed: %+v err=%v", i, c, err)
		}
		_, _ = st.ReportResult(ReportResultParams{
			WorkerID: "w1", SessionID: sess.SessionID, TaskID: c.Task.ID, AttemptID: c.Attempt.ID,
			Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
		})
		now = now.Add(5 * time.Second)
	}

	gotJob, _ := st.GetJob("job-exh")
	if gotJob.State != domain.JobStateFailed || gotJob.Result != nil {
		t.Fatalf("expected failed job with nil result, got state=%s result=%v", gotJob.State, gotJob.Result)
	}
	t1, _ := st.GetTask(tasks[0].ID)
	t2, _ := st.GetTask(tasks[1].ID)
	t3, _ := st.GetTask(tasks[2].ID)
	if t1.State != domain.TaskStateCompleted || t1.Result == nil {
		t.Fatalf("expected Task 1 completed result preserved, got state=%s result=%v", t1.State, t1.Result)
	}
	if t2.State != domain.TaskStateFailed || t2.AttemptCount != 3 {
		t.Fatalf("expected Task 2 failed after 3 attempts, got state=%s count=%d", t2.State, t2.AttemptCount)
	}
	if t3.State != domain.TaskStateCancelled {
		t.Fatalf("expected Task 3 cancelled, got state=%s", t3.State)
	}
}

func TestRecoveryConcurrentRetryClaimsAndCapacityBounds(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxJobs:           10,
		MaxTotalTasks:     10,
		MaxWorkers:        10,
		MaxSlotsPerWorker: 4,
		MaxAttemptHistory: 3,
		RetryPolicy:       config.DefaultRetryPolicy(),
	})
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-conc", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-conc", Fingerprint: "fp", Job: job, Tasks: tasks})
	w1, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
	w2, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})

	c1, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	now = now.Add(16 * time.Second)
	st.ExpireLeasesAndSessions(30 * time.Second)
	now = now.Add(15 * time.Second)
	st.ExpireLeasesAndSessions(30 * time.Second)

	// Race w1 (re-registered after session expiry) and w2 for the single ready retry task.
	w1b, _, err := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
	if err != nil {
		t.Fatalf("re-register w1: %v", err)
	}
	var wg sync.WaitGroup
	winners := 0
	var mu sync.Mutex
	for _, pair := range []struct {
		wid domain.WorkerID
		sid domain.SessionID
		cid domain.ClaimID
	}{
		{"w1", w1b.SessionID, "race-1"},
		{"w2", w2.SessionID, "race-2"},
	} {
		wg.Add(1)
		go func(wid domain.WorkerID, sid domain.SessionID, cid domain.ClaimID) {
			defer wg.Done()
			out, err := st.ClaimTask(ClaimTaskParams{
				WorkerID: wid, SessionID: sid, SlotID: "slot-1", ClaimID: cid,
				SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
				LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
			})
			if err == nil && !out.NoWork {
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}(pair.wid, pair.sid, pair.cid)
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("expected exactly 1 winner for concurrent retry claim, got %d", winners)
	}

	// Old attempt c1 cannot renew or report.
	if _, err := st.RenewLease("w1", w1.SessionID, c1.Task.ID, c1.Attempt.ID, 15*time.Second, 30*time.Second); err == nil {
		t.Fatal("expected old session renewal to fail")
	}

	// Exhaust MaxAttemptHistory=3 (already have 2 attempts, add 1 more then 4th must fail with ErrResourceLimitExceeded).
	now = now.Add(16 * time.Second)
	st.ExpireLeasesAndSessions(30 * time.Second)
	now = now.Add(3 * time.Second)
	if _, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1b.SessionID, SlotID: "slot-1", ClaimID: "c3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	}); err != nil {
		t.Fatalf("3rd attempt within limit failed: %v", err)
	}
	job2, tasks2 := makeDistributedTestJobAndTasks("job-conc-2", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-conc-2", Fingerprint: "fp2", Job: job2, Tasks: tasks2})
	w2b, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
	if _, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w2", SessionID: w2b.SessionID, SlotID: "slot-1", ClaimID: "c4",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded on 4th attempt, got %v", err)
	}
}

func TestRecoveryCancellationDuringBackoff(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-can", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-can", Fingerprint: "fp", Job: job, Tasks: tasks})
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})

	c1, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	_, _ = st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: sess.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
	})

	// Cancel while task is awaiting retry backoff.
	cancelledJob, err := st.CancelJob("job-can", "stop during backoff")
	if err != nil || cancelledJob.State != domain.JobStateCancelled {
		t.Fatalf("CancelJob: state=%v err=%v", cancelledJob, err)
	}

	// Advance past backoff; task must NOT be claimable.
	now = now.Add(10 * time.Second)
	out, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: sess.SessionID, SlotID: "slot-1", ClaimID: "c2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || !out.NoWork {
		t.Fatalf("expected NoWork after cancellation, got %+v err=%v", out, err)
	}
}

func TestHistoricalFailureReplayCorrectness(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-replay", 2)
	if _, _, err := st.SubmitJob(SubmitJobParams{RequestID: "req-replay", Fingerprint: "fp", Job: job, Tasks: tasks}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	w1, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2})
	w2, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})

	c1, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c1.NoWork {
		t.Fatalf("ClaimTask c1: %+v err=%v", c1, err)
	}

	origFail := &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true}
	dedup, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: origFail,
	})
	if err != nil || dedup {
		t.Fatalf("ReportResult orig: dedup=%v err=%v", dedup, err)
	}

	tkAfterFail, _ := st.GetTask(c1.Task.ID)
	if tkAfterFail.RetryReadyAt == nil || tkAfterFail.AttemptCount != 1 {
		t.Fatalf("unexpected task state after failure: %+v", tkAfterFail)
	}
	origRetryAt := *tkAfterFail.RetryReadyAt

	// Conflicting Retryable flag must NOT be treated as identical.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: false},
	}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult on Retryable mismatch, got %v", err)
	}

	// Conflicting Code or Message must fail.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeInvalidInput, Message: "transient", Retryable: true},
	}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult on Code mismatch, got %v", err)
	}

	// Wrong worker/session/task cannot replay.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w2", SessionID: w2.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: origFail,
	}); !errors.Is(err, ErrAttemptNotActive) {
		t.Fatalf("expected ErrAttemptNotActive for wrong worker replay, got %v", err)
	}

	// Change retry policy; historical replay must NOT alter outcome, retry budget, or RetryReadyAt.
	if err := st.SetRetryPolicy(config.RetryPolicy{MaxAttempts: 5, RetryDelays: []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second}}); err != nil {
		t.Fatalf("SetRetryPolicy: %v", err)
	}
	dedup, err = st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: origFail,
	})
	if err != nil || !dedup {
		t.Fatalf("expected idempotent replay (true, nil), got dedup=%v err=%v", dedup, err)
	}
	tkAfterReplay, _ := st.GetTask(c1.Task.ID)
	if tkAfterReplay.AttemptCount != 1 || tkAfterReplay.RetryReadyAt == nil || !tkAfterReplay.RetryReadyAt.Equal(origRetryAt) {
		t.Fatalf("historical replay mutated task: %+v", tkAfterReplay)
	}

	// Advance past backoff and let w2 claim attempt 2; replaying attempt 1 must not mutate attempt 2.
	now = now.Add(2 * time.Second)
	c2, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w2", SessionID: w2.SessionID, SlotID: "slot-1", ClaimID: "c2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c2.NoWork || c2.Task.ID != c1.Task.ID {
		t.Fatalf("expected w2 to claim retry of task 1, got %+v err=%v", c2, err)
	}
	dedup, err = st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: origFail,
	})
	if err != nil || !dedup {
		t.Fatalf("expected historical replay while attempt 2 active to succeed idempotently, got dedup=%v err=%v", dedup, err)
	}
	tkDuringAttempt2, _ := st.GetTask(c1.Task.ID)
	if tkDuringAttempt2.State != domain.TaskStateLeased || tkDuringAttempt2.CurrentAttemptID != c2.Attempt.ID || tkDuringAttempt2.AttemptCount != 2 {
		t.Fatalf("historical replay mutated newer attempt: %+v", tkDuringAttempt2)
	}

	// Coerced Retryable=true on InvalidInput: identical replay with Retryable=true succeeds, conflicting Retryable=false fails.
	cTask2, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-2", ClaimID: "c3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	coercedFail := &domain.Failure{Code: domain.FailureCodeInvalidInput, Message: "bad", Retryable: true}
	_, err = st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: cTask2.Task.ID, AttemptID: cTask2.Attempt.ID,
		Failure: coercedFail,
	})
	if err != nil {
		t.Fatalf("ReportResult coercedFail: %v", err)
	}
	if dedup, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: cTask2.Task.ID, AttemptID: cTask2.Attempt.ID,
		Failure: coercedFail,
	}); err != nil || !dedup {
		t.Fatalf("expected identical coerced replay to succeed, got dedup=%v err=%v", dedup, err)
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: cTask2.Task.ID, AttemptID: cTask2.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeInvalidInput, Message: "bad", Retryable: false},
	}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult when Retryable differs on coerced failure, got %v", err)
	}
}

func TestCapacityReservationAndExhaustionSafety(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxJobs:           10,
		MaxTotalTasks:     10,
		MaxAttemptHistory: 3,
		MaxClaimRecords:   3,
		MaxWorkers:        4,
		MaxSlotsPerWorker: 4,
	})
	st.SetClock(func() time.Time { return now })

	j1, t1 := makeDistributedTestJobAndTasks("cap-j1", 1)
	if _, _, err := st.SubmitJob(SubmitJobParams{RequestID: "cap-r1", Fingerprint: "fp1", Job: j1, Tasks: t1}); err != nil {
		t.Fatalf("SubmitJob j1: %v", err)
	}
	w1, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2})

	c1, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	_, _ = st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
	})

	// 1 attempt used, 2 remaining retries reserved for j1 -> 3 of 3 capacity committed.
	// Submitting a new job must be rejected so j1's full retry budget isn't starved.
	j2, t2 := makeDistributedTestJobAndTasks("cap-j2", 1)
	if _, _, err := st.SubmitJob(SubmitJobParams{RequestID: "cap-r2", Fingerprint: "fp2", Job: j2, Tasks: t2}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded when new job would starve pending retry, got %v", err)
	}

	// Exhaust j1's remaining retry attempts up to 3/3 capacity.
	now = now.Add(2 * time.Second)
	c2, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "c2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c2.NoWork {
		t.Fatalf("expected j1 retry claim c2 to succeed, got %+v err=%v", c2, err)
	}
	_, _ = st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c2.Task.ID, AttemptID: c2.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient-2", Retryable: true},
	})
	now = now.Add(3 * time.Second)
	c3, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "c3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c3.NoWork {
		t.Fatalf("expected j1 retry claim c3 to succeed, got %+v err=%v", c3, err)
	}

	// Now at 3/3 attempts & claims: duplicate ClaimID replay for c3 must succeed.
	repC3, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "c3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || !repC3.Deduplicated {
		t.Fatalf("expected duplicate ClaimID replay at full capacity to succeed, got %+v err=%v", repC3, err)
	}

	// Active attempt can still ReportResult and accepted receipts remain replayable.
	agg := func(res []domain.TaskResult) (domain.JobResult, error) {
		return workloads.CountPrimesJobResult{PrimeCount: 10}, nil
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c3.Task.ID, AttemptID: c3.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 10}, Aggregate: agg,
	}); err != nil {
		t.Fatalf("ReportResult at full capacity failed: %v", err)
	}
	if dedup, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
	}); err != nil || !dedup {
		t.Fatalf("historical receipt replay at full capacity failed: dedup=%v err=%v", dedup, err)
	}
}

func TestMultiTaskActiveObligationReservationAndRecovery(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Capacity = 6: admits 2 tasks with MaxAttempts=3 (2 * 3 = 6).
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxJobs:           10,
		MaxTotalTasks:     10,
		MaxAttemptHistory: 6,
		MaxClaimRecords:   6,
		MaxWorkers:        4,
		MaxSlotsPerWorker: 4,
		RetryPolicy:       config.DefaultRetryPolicy(),
	})
	st.SetClock(func() time.Time { return now })

	j1, t1 := makeDistributedTestJobAndTasks("multi-j1", 2)
	if _, _, err := st.SubmitJob(SubmitJobParams{RequestID: "multi-r1", Fingerprint: "fp1", Job: j1, Tasks: t1}); err != nil {
		t.Fatalf("SubmitJob j1: %v", err)
	}
	w1, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 2})

	// Both tasks consume their initial attempts and are currently active (Leased).
	c1, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "mc1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c1.NoWork {
		t.Fatalf("ClaimTask mc1: %+v err=%v", c1, err)
	}
	c2, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-2", ClaimID: "mc2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c2.NoWork {
		t.Fatalf("ClaimTask mc2: %+v err=%v", c2, err)
	}

	// Both tasks are active (PendingTasks=0), each with 2 remaining permitted retries (2 + 4 = 6).
	// A new 1-task job (obligation=3) must be rejected so active tasks' retry budgets are protected.
	j2, t2 := makeDistributedTestJobAndTasks("multi-j2", 1)
	if _, _, err := st.SubmitJob(SubmitJobParams{RequestID: "multi-r2", Fingerprint: "fp2", Job: j2, Tasks: t2}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded while active tasks hold reserved retry capacity, got %v", err)
	}

	// Increasing MaxAttempts via SetRetryPolicy must also be rejected when it would overcommit capacity.
	if err := st.SetRetryPolicy(config.RetryPolicy{
		MaxAttempts: 4,
		RetryDelays: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second},
	}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded on SetRetryPolicy increase, got %v", err)
	}

	// Task 1 fails twice and recovers on attempt 3; Task 2 succeeds on attempt 1.
	agg := func(res []domain.TaskResult) (domain.JobResult, error) {
		var total int64
		for _, r := range res {
			total += r.(workloads.CountPrimesResult).PrimeCount
		}
		return workloads.CountPrimesJobResult{PrimeCount: total}, nil
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c2.Task.ID, AttemptID: c2.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 5}, Aggregate: agg,
	}); err != nil {
		t.Fatalf("Task 2 ReportResult: %v", err)
	}

	// Task 1 fails attempt 1 and attempt 2, then succeeds on attempt 3.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "fail-1", Retryable: true},
	}); err != nil {
		t.Fatalf("Task 1 fail-1: %v", err)
	}
	now = now.Add(2 * time.Second)
	c1b, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "mc1b",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c1b.NoWork {
		t.Fatalf("ClaimTask mc1b: %+v err=%v", c1b, err)
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1b.Task.ID, AttemptID: c1b.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "fail-2", Retryable: true},
	}); err != nil {
		t.Fatalf("Task 1 fail-2: %v", err)
	}
	now = now.Add(3 * time.Second)
	c1c, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "mc1c",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if err != nil || c1c.NoWork {
		t.Fatalf("ClaimTask mc1c: %+v err=%v", c1c, err)
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: w1.SessionID, TaskID: c1c.Task.ID, AttemptID: c1c.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 7}, Aggregate: agg,
	}); err != nil {
		t.Fatalf("Task 1 final ReportResult: %v", err)
	}

	finalJob, err := st.GetJob("multi-j1")
	if err != nil || finalJob.State != domain.JobStateCompleted {
		t.Fatalf("expected multi-j1 COMPLETED, got %+v err=%v", finalJob, err)
	}
	if res := finalJob.Result.(workloads.CountPrimesJobResult); res.PrimeCount != 12 {
		t.Fatalf("expected PrimeCount=12, got %d", res.PrimeCount)
	}
}

func TestAtomicRetryTransitionsAndConcurrency(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-atomic", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-atomic", Fingerprint: "fp", Job: job, Tasks: tasks})
	w1, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})

	c1, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: w1.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})

	// Generic TransitionTask must NOT bypass authoritative recovery for Leased -> Pending or active attempts.
	if err := st.TransitionTask(c1.Task.ID, domain.TaskStatePending, "", nil); !errors.Is(err, domain.ErrInvalidStateTransition) {
		t.Fatalf("expected ErrInvalidStateTransition for Leased -> Pending via TransitionTask, got %v", err)
	}
	if err := st.TransitionTask(c1.Task.ID, domain.TaskStateFailed, "", &domain.Failure{Code: domain.FailureCodeInternal, Message: "bypass"}); !errors.Is(err, ErrAttemptNotActive) {
		t.Fatalf("expected ErrAttemptNotActive for Leased -> Failed via TransitionTask, got %v", err)
	}

	// Deterministic concurrent race: expiry, failure reporting, cancellation, and reassignment.
	for iter := 0; iter < 20; iter++ {
		st2 := NewMemoryStore()
		var tmu sync.Mutex
		cur := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		st2.SetClock(func() time.Time {
			tmu.Lock()
			defer tmu.Unlock()
			return cur
		})
		j, ts := makeDistributedTestJobAndTasks("race-j", 1)
		_, _, _ = st2.SubmitJob(SubmitJobParams{RequestID: "race-r", Fingerprint: "fp", Job: j, Tasks: ts})
		s1, _, _ := st2.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
		s2, _, _ := st2.RegisterWorker(RegisterWorkerParams{WorkerID: "w2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
		cl, _ := st2.ClaimTask(ClaimTaskParams{
			WorkerID: "w1", SessionID: s1.SessionID, SlotID: "slot-1", ClaimID: "c1",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
		})
		tmu.Lock()
		cur = cur.Add(6 * time.Second)
		tmu.Unlock()

		var wg sync.WaitGroup
		wg.Add(4)
		go func() {
			defer wg.Done()
			st2.ExpireLeasesAndSessions(30 * time.Second)
		}()
		go func() {
			defer wg.Done()
			_, _ = st2.ReportResult(ReportResultParams{
				WorkerID: "w1", SessionID: s1.SessionID, TaskID: cl.Task.ID, AttemptID: cl.Attempt.ID,
				Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "err", Retryable: true},
			})
		}()
		go func() {
			defer wg.Done()
			_, _ = st2.CancelJob("race-j", "cancel")
		}()
		go func() {
			defer wg.Done()
			_, _ = st2.ClaimTask(ClaimTaskParams{
				WorkerID: "w2", SessionID: s2.SessionID, SlotID: "slot-1", ClaimID: "c2",
				SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
				LeaseDuration:      5 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
			})
		}()
		wg.Wait()

		sess1, _ := st2.GetWorkerSession("w1")
		if sess1.OccupiedSlots != 0 {
			t.Fatalf("iter %d: expected w1 OccupiedSlots=0 after terminal/expired attempt, got %d", iter, sess1.OccupiedSlots)
		}
		finalJob, _, _, err := st2.GetJobDetails("race-j")
		if err != nil || finalJob.State != domain.JobStateCancelled {
			t.Fatalf("iter %d: expected cancelled job, got %+v err=%v", iter, finalJob, err)
		}
	}
}

func TestStoreDetailsPageAndPolicyHelpers(t *testing.T) {
	st := NewMemoryStore()
	if err := st.SetRetryPolicy(config.RetryPolicy{MaxAttempts: 0}); err == nil {
		t.Fatal("expected SetRetryPolicy error for invalid policy")
	}
	job, tasks := makeDistributedTestJobAndTasks("page-j", 5)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "page-r", Fingerprint: "fp", Job: job, Tasks: tasks})

	if _, _, _, _, _, err := st.GetJobDetailsPage("page-j", -1, 2); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput for negative offset, got %v", err)
	}
	_, p1, _, next, trunc, err := st.GetJobDetailsPage("page-j", 0, 2)
	if err != nil || len(p1) != 2 || next != 2 || !trunc {
		t.Fatalf("page 1 mismatch: len=%d next=%d trunc=%v err=%v", len(p1), next, trunc, err)
	}
	_, p3, _, next3, trunc3, err := st.GetJobDetailsPage("page-j", 10, 2)
	if err != nil || len(p3) != 0 || next3 != 5 || trunc3 {
		t.Fatalf("page past end mismatch: len=%d next=%d trunc=%v err=%v", len(p3), next3, trunc3, err)
	}
	if equalWorkloads([]domain.WorkloadID{"a"}, []domain.WorkloadID{"a", "b"}) {
		t.Fatal("expected equalWorkloads length mismatch to return false")
	}
	if got := normalizeWorkloads([]domain.WorkloadID{""}); got != nil {
		t.Fatalf("expected nil for single empty workload, got %v", got)
	}
}
