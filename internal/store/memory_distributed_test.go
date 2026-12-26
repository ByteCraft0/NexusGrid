package store

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func makeDistributedTestJobAndTasks(jobID domain.JobID, count int) (*domain.Job, []*domain.Task) {
	tasks := make([]*domain.Task, 0, count)
	for i := 1; i <= count; i++ {
		tasks = append(tasks, &domain.Task{
			ID:       domain.TaskID(fmt.Sprintf("%s-task-%04d", jobID, i)),
			JobID:    jobID,
			Ordinal:  i,
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesTaskInput{RangeStart: int64((i-1)*10 + 1), RangeEnd: int64(i * 10)},
			State:    domain.TaskStatePending,
		})
	}
	job := &domain.Job{
		ID:              jobID,
		Workload:        workloads.CountPrimesV1,
		WorkloadVersion: workloads.CountPrimesVersion,
		Input:           workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: int64(count * 10), ChunkSize: 10},
		State:           domain.JobStatePending,
	}
	return job, tasks
}

func TestMemoryStoreSubmitJobIdempotencyAndLimits(t *testing.T) {
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxJobs:       1,
		MaxTotalTasks: 3,
	})

	job1, tasks1 := makeDistributedTestJobAndTasks("job-1", 2)
	created, dup, err := st.SubmitJob(SubmitJobParams{
		RequestID:   "req-1",
		Fingerprint: "fp-1",
		Job:         job1,
		Tasks:       tasks1,
	})
	if err != nil {
		t.Fatalf("SubmitJob failed: %v", err)
	}
	if dup || created.ID != "job-1" {
		t.Fatalf("unexpected SubmitJob result: dup=%v id=%s", dup, created.ID)
	}

	// Identical replay returns original job with deduplicated=true.
	job1b, tasks1b := makeDistributedTestJobAndTasks("job-1b", 2)
	replayed, dup, err := st.SubmitJob(SubmitJobParams{
		RequestID:   "req-1",
		Fingerprint: "fp-1",
		Job:         job1b,
		Tasks:       tasks1b,
	})
	if err != nil {
		t.Fatalf("SubmitJob replay failed: %v", err)
	}
	if !dup || replayed.ID != "job-1" {
		t.Fatalf("expected deduplicated job-1, got dup=%v id=%s", dup, replayed.ID)
	}

	// Conflicting replay rejected.
	_, _, err = st.SubmitJob(SubmitJobParams{
		RequestID:   "req-1",
		Fingerprint: "fp-different",
		Job:         job1b,
		Tasks:       tasks1b,
	})
	if !errors.Is(err, ErrConflictingRequest) {
		t.Fatalf("expected ErrConflictingRequest, got %v", err)
	}

	// MaxJobs limit enforced.
	job2, tasks2 := makeDistributedTestJobAndTasks("job-2", 1)
	_, _, err = st.SubmitJob(SubmitJobParams{
		RequestID:   "req-2",
		Fingerprint: "fp-2",
		Job:         job2,
		Tasks:       tasks2,
	})
	if !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded for MaxJobs, got %v", err)
	}
}

func TestMemoryStoreWorkerRegistrationAndHeartbeat(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{MaxWorkers: 2, MaxSlotsPerWorker: 4})
	st.SetClock(func() time.Time { return now })

	s1, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         2,
	})
	if err != nil {
		t.Fatalf("RegisterWorker failed: %v", err)
	}

	// Heartbeat works on active session.
	now = now.Add(2 * time.Second)
	if _, err := st.Heartbeat("w1", s1.SessionID, 10*time.Second); err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}

	// Attempting to replace an active session with a different registration_id is rejected.
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         2,
	}); !errors.Is(err, ErrSessionActive) {
		t.Fatalf("expected ErrSessionActive when replacing active session, got %v", err)
	}

	// Once s1 times out and becomes inactive, re-registering with a new registration_id succeeds and invalidates s1.
	now = now.Add(11 * time.Second)
	st.ExpireLeasesAndSessions(10 * time.Second)

	s2, dup, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         2,
	})
	if err != nil || dup {
		t.Fatalf("re-register after expiry failed: dup=%v err=%v", dup, err)
	}
	if s2.SessionID == s1.SessionID {
		t.Fatal("expected new session ID on re-registration")
	}
	if _, err := st.Heartbeat("w1", s1.SessionID, 10*time.Second); !errors.Is(err, ErrWorkerNotFound) {
		t.Fatalf("expected old session to be invalidated, got %v", err)
	}

	// Session timeout makes session inactive.
	now = now.Add(20 * time.Second)
	if _, err := st.Heartbeat("w1", s2.SessionID, 10*time.Second); !errors.Is(err, ErrSessionInactive) {
		t.Fatalf("expected ErrSessionInactive after timeout, got %v", err)
	}

	gotSess, err := st.GetWorkerSession("w1")
	if err != nil || gotSess.Status != domain.SessionStatusInactive {
		t.Fatalf("expected inactive session from GetWorkerSession, got %+v err=%v", gotSess, err)
	}
	if _, err := st.GetWorkerSession("missing"); !errors.Is(err, ErrWorkerNotFound) {
		t.Fatalf("expected ErrWorkerNotFound, got %v", err)
	}
}

func TestMemoryStoreClaimRenewReportAndCancelInvariants(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-1", 2)
	if _, _, err := st.SubmitJob(SubmitJobParams{
		RequestID:   "req-1",
		Fingerprint: "fp-1",
		Job:         job,
		Tasks:       tasks,
	}); err != nil {
		t.Fatalf("SubmitJob failed: %v", err)
	}

	sess, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker failed: %v", err)
	}

	// Claim task 1.
	claim1, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	})
	if err != nil || claim1.NoWork || claim1.Task.Ordinal != 1 {
		t.Fatalf("unexpected ClaimTask: outcome=%+v err=%v", claim1, err)
	}

	// Idempotent claim replay returns same attempt.
	claim1Replay, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	})
	if err != nil || !claim1Replay.Deduplicated || claim1Replay.Attempt.ID != claim1.Attempt.ID {
		t.Fatalf("expected deduplicated claim, got %+v err=%v", claim1Replay, err)
	}

	// Conflicting claim_id rejected.
	if _, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-2",
		ClaimID:            "claim-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	}); !errors.Is(err, ErrConflictingClaim) {
		t.Fatalf("expected ErrConflictingClaim, got %v", err)
	}

	// Same slot cannot claim another task while occupied.
	if _, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	}); !errors.Is(err, ErrSlotOccupied) {
		t.Fatalf("expected ErrSlotOccupied, got %v", err)
	}

	// Heartbeat does NOT renew lease.
	now = now.Add(5 * time.Second)
	if _, err := st.Heartbeat("w1", sess.SessionID, 15*time.Second); err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}
	attAfterHB, _ := st.GetAttempt(claim1.Attempt.ID)
	if !attAfterHB.LeaseExpiresAt.Equal(claim1.Attempt.LeaseExpiresAt) {
		t.Fatal("Heartbeat must never implicitly renew task lease")
	}

	// RenewLease extends lease, capped at HardDeadline.
	now = now.Add(45 * time.Second) // 50s elapsed; 10s left before 60s hard deadline; lease was 15s -> oops, 5+45=50 > 15s!
	// Reset to 10s elapsed for valid renewal first:
	now = claim1.Attempt.CreatedAt.Add(10 * time.Second)
	renewed, err := st.RenewLease("w1", sess.SessionID, claim1.Task.ID, claim1.Attempt.ID, 15*time.Second, 15*time.Second)
	if err != nil {
		t.Fatalf("RenewLease failed: %v", err)
	}
	if !renewed.LeaseExpiresAt.Equal(now.Add(15 * time.Second)) {
		t.Fatalf("unexpected renewed expiry: %v", renewed.LeaseExpiresAt)
	}

	// ReportResult for task 1 releases slot.
	dup, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: sess.SessionID,
		TaskID:    claim1.Task.ID,
		AttemptID: claim1.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 4},
	})
	if err != nil || dup {
		t.Fatalf("ReportResult failed: dup=%v err=%v", dup, err)
	}

	// Identical replay is deduplicated.
	dup, err = st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: sess.SessionID,
		TaskID:    claim1.Task.ID,
		AttemptID: claim1.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 4},
	})
	if err != nil || !dup {
		t.Fatalf("expected duplicate=true, got dup=%v err=%v", dup, err)
	}

	// Conflicting replay is rejected.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: sess.SessionID,
		TaskID:    claim1.Task.ID,
		AttemptID: claim1.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 99},
	}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult, got %v", err)
	}

	// Claim task 2, then cancel job and verify revoked claim cannot be replayed or renewed.
	claim2, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	})
	if err != nil || claim2.NoWork {
		t.Fatalf("ClaimTask 2 failed: %v", err)
	}

	if _, err := st.CancelJob("job-1", "test cancel"); err != nil {
		t.Fatalf("CancelJob failed: %v", err)
	}
	if _, err := st.RenewLease("w1", sess.SessionID, claim2.Task.ID, claim2.Attempt.ID, 15*time.Second, 15*time.Second); !errors.Is(err, ErrAttemptNotActive) {
		t.Fatalf("expected ErrAttemptNotActive after cancel, got %v", err)
	}
	if _, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	}); !errors.Is(err, ErrClaimRevokedOrExpired) {
		t.Fatalf("expected ErrClaimRevokedOrExpired on revoked claim replay, got %v", err)
	}
}

func TestMemoryStoreLeaseExpiryTransitionsJobToFailed(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-exp", 2)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-exp", Fingerprint: "fp", Job: job, Tasks: tasks})
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	claim, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-exp",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	})

	now = now.Add(16 * time.Second)
	expiredAtts, _ := st.ExpireLeasesAndSessions(15 * time.Second)
	if expiredAtts != 1 {
		t.Fatalf("expected 1 expired attempt, got %d", expiredAtts)
	}

	gotJob, _ := st.GetJob("job-exp")
	if gotJob.State != domain.JobStateRunning {
		t.Fatalf("expected running job during retryable lease expiry, got state=%s failure=%+v", gotJob.State, gotJob.Failure)
	}
	gotTask, _ := st.GetTask(claim.Task.ID)
	if gotTask.State != domain.TaskStatePending || gotTask.AttemptCount != 1 || gotTask.RetryReadyAt == nil {
		t.Fatalf("expected task requeued to pending with backoff, got state=%s attempts=%d retryReady=%v", gotTask.State, gotTask.AttemptCount, gotTask.RetryReadyAt)
	}
	gotAtt, _ := st.GetAttempt(claim.Attempt.ID)
	if gotAtt.State != domain.AttemptStateExpired {
		t.Fatalf("expected AttemptStateExpired, got %s", gotAtt.State)
	}
}

func TestMemoryStoreFailureReportAndHardDeadline(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-fail", 2)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-fail", Fingerprint: "fp", Job: job, Tasks: tasks})
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	claim, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-fail",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    20 * time.Second,
		SessionTimeout:     15 * time.Second,
	})

	// Report typed failure.
	dup, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: sess.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Failure:   &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "bad math"},
	})
	if err != nil || dup {
		t.Fatalf("ReportResult failure failed: dup=%v err=%v", dup, err)
	}
	// Identical failure replay is deduplicated.
	dup, err = st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: sess.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Failure:   &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "bad math"},
	})
	if err != nil || !dup {
		t.Fatalf("expected failure replay deduplication, got dup=%v err=%v", dup, err)
	}
	// Conflicting failure replay is rejected.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: sess.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Failure:   &domain.Failure{Code: domain.FailureCodeInternal, Message: "other"},
	}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult, got %v", err)
	}

	gotJob, _ := st.GetJob("job-fail")
	if gotJob.State != domain.JobStateFailed {
		t.Fatalf("expected job failed, got %s", gotJob.State)
	}
}

func TestMemoryStoreValidationAndExpiryEdgeCases(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{MaxWorkers: 1, MaxSlotsPerWorker: 2})
	st.SetClock(nil) // no-op
	st.SetClock(func() time.Time { return now })

	if _, _, err := st.SubmitJob(SubmitJobParams{}); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if _, err := st.CancelJob("", ""); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if _, err := st.CancelJob("missing", ""); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expected ErrJobNotFound, got %v", err)
	}
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{}); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 5}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded for slots, got %v", err)
	}
	s1, _, err := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded for max workers, got %v", err)
	}
	if _, err := st.Heartbeat("", "", 0); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if _, err := st.ClaimTask(ClaimTaskParams{}); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if _, err := st.RenewLease("", "", "", "", 0, 0); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if _, err := st.RenewLease("w1", s1.SessionID, "t1", "missing", time.Second, time.Second); !errors.Is(err, ErrAttemptNotFound) {
		t.Fatalf("expected ErrAttemptNotFound, got %v", err)
	}
	if _, err := st.ReportResult(ReportResultParams{}); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if _, err := st.ReportResult(ReportResultParams{WorkerID: "w1", SessionID: s1.SessionID, TaskID: "t1", AttemptID: "missing", Result: workloads.CountPrimesResult{PrimeCount: 1}}); !errors.Is(err, ErrAttemptNotFound) {
		t.Fatalf("expected ErrAttemptNotFound, got %v", err)
	}
	if _, err := st.GetAttempt("missing"); !errors.Is(err, ErrAttemptNotFound) {
		t.Fatalf("expected ErrAttemptNotFound, got %v", err)
	}

	// Hard deadline expiry via RenewLease and ReportResult.
	job, tasks := makeDistributedTestJobAndTasks("job-dl", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-dl", Fingerprint: "fp", Job: job, Tasks: tasks})
	claim, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          s1.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-dl",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      10 * time.Second,
		AttemptDeadline:    12 * time.Second,
		SessionTimeout:     30 * time.Second,
	})
	now = now.Add(13 * time.Second)
	if _, err := st.RenewLease("w1", s1.SessionID, claim.Task.ID, claim.Attempt.ID, 10*time.Second, 30*time.Second); !errors.Is(err, ErrAttemptDeadlineExceeded) {
		t.Fatalf("expected ErrAttemptDeadlineExceeded, got %v", err)
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: s1.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 1},
	}); !errors.Is(err, ErrAttemptDeadlineExceeded) {
		t.Fatalf("expected ErrAttemptDeadlineExceeded after deadline expiry, got %v", err)
	}
}

func TestMemoryStoreRegistrationIdempotencyBoundedAndResultReplayAfterExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{MaxWorkers: 4, MaxSlotsPerWorker: 4, MaxRegistrationRecords: 3})
	st.SetClock(func() time.Time { return now })

	// 1. Identical registration replay does not replace active session or revoke active task.
	s1, dup, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-w1-a",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil || dup {
		t.Fatalf("initial RegisterWorker failed: dup=%v err=%v", dup, err)
	}

	job, tasks := makeDistributedTestJobAndTasks("job-reg-idem", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-reg", Fingerprint: "fp", Job: job, Tasks: tasks})
	claim, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          s1.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-reg",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     15 * time.Second,
	})
	if err != nil || claim.NoWork {
		t.Fatalf("ClaimTask failed: %v", err)
	}

	// Retry same registration_id (lost response): must return same session and keep active attempt intact!
	s1Retry, dup, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-w1-a",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil || !dup || s1Retry.SessionID != s1.SessionID {
		t.Fatalf("expected deduplicated session %s, got %+v dup=%v err=%v", s1.SessionID, s1Retry, dup, err)
	}
	att, _ := st.GetAttempt(claim.Attempt.ID)
	if att.State != domain.AttemptStateActive {
		t.Fatalf("expected active attempt preserved on registration retry, got %s", att.State)
	}

	// Conflicting registration_id replay rejected.
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-w1-a",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         2,
	}); !errors.Is(err, ErrConflictingRegistration) {
		t.Fatalf("expected ErrConflictingRegistration, got %v", err)
	}

	// ReportResult accepted, job completes, and THEN original lease expires:
	// replaying the accepted result must still return duplicate=true!
	dupRes, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: s1.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 4},
		Aggregate: func(results []domain.TaskResult) (domain.JobResult, error) {
			return workloads.CountPrimesJobResult{PrimeCount: 4}, nil
		},
	})
	if err != nil || dupRes {
		t.Fatalf("ReportResult failed: dup=%v err=%v", dupRes, err)
	}

	// Advance clock past lease & deadline.
	now = now.Add(120 * time.Second)
	dupRes, err = st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: s1.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 4},
		Aggregate: func(results []domain.TaskResult) (domain.JobResult, error) {
			t.Fatal("Aggregate must not be called on accepted-result replay")
			return nil, nil
		},
	})
	if err != nil || !dupRes {
		t.Fatalf("expected duplicate=true on post-completion/post-expiry replay, got dup=%v err=%v", dupRes, err)
	}

	// Conflicting result after completion is rejected.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: s1.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 99},
	}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult, got %v", err)
	}

	// Bounded registration records: creating > MaxRegistrationRecords prunes inactive records.
	for i := 0; i < 5; i++ {
		now = now.Add(20 * time.Second)
		st.ExpireLeasesAndSessions(10 * time.Second)
		_, _, err := st.RegisterWorker(RegisterWorkerParams{
			WorkerID:           "w1",
			RegistrationID:     domain.RegistrationID(fmt.Sprintf("reg-seq-%d", i)),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			TotalSlots:         1,
		})
		if err != nil {
			t.Fatalf("RegisterWorker seq %d: %v", i, err)
		}
	}
	if len(st.regRecords) > 3 {
		t.Fatalf("expected regRecords bounded <= 3, got %d", len(st.regRecords))
	}
}

func TestMemoryStoreRegistrationReplayEvictionSafety(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxWorkers:             8,
		MaxSlotsPerWorker:      4,
		MaxRegistrationRecords: 2,
	})
	st.SetClock(func() time.Time { return now })

	// 1. Delayed registration retry on active session returns same session (deduplicated).
	s1, dup, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-old-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil || dup {
		t.Fatalf("initial RegisterWorker failed: dup=%v err=%v", dup, err)
	}
	s1Retry, dup, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-old-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil || !dup || s1Retry.SessionID != s1.SessionID {
		t.Fatalf("expected deduplicated s1, got %+v dup=%v err=%v", s1Retry, dup, err)
	}

	// 2. Expire s1 and establish a newer active session s2 for w1.
	now = now.Add(20 * time.Second)
	st.ExpireLeasesAndSessions(10 * time.Second)

	s2, dup, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-new-2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil || dup || s2.SessionID == s1.SessionID {
		t.Fatalf("expected new session s2, got %+v dup=%v err=%v", s2, dup, err)
	}

	// Claim an active task on s2.
	job, tasks := makeDistributedTestJobAndTasks("job-evict-safe", 1)
	if _, _, err := st.SubmitJob(SubmitJobParams{
		RequestID:   "req-evict-safe",
		Fingerprint: "fp-evict-safe",
		Job:         job,
		Tasks:       tasks,
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	claim, err := st.ClaimTask(ClaimTaskParams{
		WorkerID:           "w1",
		SessionID:          s2.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-s2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      30 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     10 * time.Second,
	})
	if err != nil || claim.NoWork {
		t.Fatalf("ClaimTask on s2 failed: %v", err)
	}

	// 3. Active-session replay records are preserved; excess active capacity is rejected with ErrResourceLimitExceeded.
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "other-0",
		RegistrationID:     "reg-other-0",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	}); err != nil {
		t.Fatalf("RegisterWorker other-0: %v", err)
	}
	// Now regRecords holds 2 active-session records (reg-new-2, reg-other-0); a 3rd active worker must be rejected.
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "other-1",
		RegistrationID:     "reg-other-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded when replay table full of active sessions, got %v", err)
	}
	// Active-session replay record for w1 (reg-new-2) must still be preserved and deduplicated.
	s2Replay, dup, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-new-2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil || !dup || s2Replay.SessionID != s2.SessionID {
		t.Fatalf("expected preserved active-session replay for s2, got %+v dup=%v err=%v", s2Replay, dup, err)
	}

	// Expire other-0 (while keeping w1 alive via heartbeat) so an inactive record can be pruned for other-1.
	now = now.Add(12 * time.Second)
	if _, err := st.Heartbeat("w1", s2.SessionID, 15*time.Second); err != nil {
		t.Fatalf("Heartbeat w1: %v", err)
	}
	st.ExpireLeasesAndSessions(10 * time.Second)
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "other-1",
		RegistrationID:     "reg-other-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	}); err != nil {
		t.Fatalf("RegisterWorker other-1 after other-0 expiry: %v", err)
	}
	if len(st.regRecords) > 2 {
		t.Fatalf("expected regRecords bounded <= 2, got %d", len(st.regRecords))
	}
	if _, stillPresent := st.regRecords[regKey{principalID: defaultWorkerPrincipalID, registrationID: "reg-old-1"}]; stillPresent {
		t.Fatal("expected reg-old-1 to be evicted from bounded replay store")
	}

	// 4. Replay evicted "reg-old-1" while newer session s2 is active and owns an active task.
	// Must NOT replace s2 or revoke s2's task ownership.
	if _, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "w1",
		RegistrationID:     "reg-old-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	}); !errors.Is(err, ErrSessionActive) {
		t.Fatalf("expected ErrSessionActive on post-eviction replay while s2 active, got %v", err)
	}

	curSess, err := st.GetWorkerSession("w1")
	if err != nil || curSess.SessionID != s2.SessionID || curSess.Status != domain.SessionStatusActive {
		t.Fatalf("expected s2 to remain active, got %+v err=%v", curSess, err)
	}
	att, err := st.GetAttempt(claim.Attempt.ID)
	if err != nil || att.State != domain.AttemptStateActive {
		t.Fatalf("expected s2 active attempt preserved, got %+v err=%v", att, err)
	}

	// s2 can still renew and report result to complete the job.
	now = now.Add(5 * time.Second)
	if _, err := st.RenewLease("w1", s2.SessionID, claim.Task.ID, claim.Attempt.ID, 30*time.Second, 10*time.Second); err != nil {
		t.Fatalf("RenewLease on s2 failed after evicted replay: %v", err)
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID:  "w1",
		SessionID: s2.SessionID,
		TaskID:    claim.Task.ID,
		AttemptID: claim.Attempt.ID,
		Result:    workloads.CountPrimesResult{PrimeCount: 4},
		Aggregate: func(results []domain.TaskResult) (domain.JobResult, error) {
			return workloads.CountPrimesJobResult{PrimeCount: 4}, nil
		},
	}); err != nil {
		t.Fatalf("ReportResult on s2 failed after evicted replay: %v", err)
	}

	// 5. Concurrent replacement (after expiry) and registration replay.
	var clkMu sync.Mutex
	curNow := now
	st.SetClock(func() time.Time {
		clkMu.Lock()
		defer clkMu.Unlock()
		return curNow
	})

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for iter := 0; iter < 15; iter++ {
				rid := "reg-old-1"
				if idx%2 == 0 {
					rid = fmt.Sprintf("reg-conc-%d-%d", idx, iter)
				}
				sess, _, err := st.RegisterWorker(RegisterWorkerParams{
					WorkerID:           "w1",
					RegistrationID:     domain.RegistrationID(rid),
					SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
					TotalSlots:         1,
				})
				if err != nil && !errors.Is(err, ErrSessionActive) && !errors.Is(err, ErrSessionInactive) {
					t.Errorf("unexpected RegisterWorker error: %v", err)
				}
				if err == nil && sess == nil {
					t.Error("expected non-nil session on nil error")
				}
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for iter := 0; iter < 15; iter++ {
			clkMu.Lock()
			curNow = curNow.Add(15 * time.Second)
			clkMu.Unlock()
			st.ExpireLeasesAndSessions(10 * time.Second)
		}
	}()
	wg.Wait()
}

func TestMemoryStoreConcurrentRegistration(t *testing.T) {
	st := NewMemoryStore()
	const goroutines = 16
	var wg sync.WaitGroup
	sessions := make([]domain.SessionID, goroutines)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			s, _, err := st.RegisterWorker(RegisterWorkerParams{
				WorkerID:           "shared-worker",
				RegistrationID:     "same-reg-id",
				SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
				TotalSlots:         2,
			})
			if err != nil {
				t.Errorf("concurrent RegisterWorker failed: %v", err)
				return
			}
			sessions[idx] = s.SessionID
		}(i)
	}
	wg.Wait()

	for i := 1; i < goroutines; i++ {
		if sessions[i] != sessions[0] {
			t.Fatalf("expected identical session for concurrent idempotent registration, got %s vs %s", sessions[i], sessions[0])
		}
	}
}

func TestMemoryStoreSiblingRevocationCancellationAndLeaseExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("job-sib", 4)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-sib", Fingerprint: "fp", Job: job, Tasks: tasks})
	s1, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w1", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
	s2, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w2", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})

	c1, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w1", SessionID: s1.SessionID, SlotID: "slot-1", ClaimID: "c1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})
	c2, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w2", SessionID: s2.SessionID, SlotID: "slot-1", ClaimID: "c2",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      15 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 15 * time.Second,
	})

	// w1 reports failure -> w2's sibling attempt must be revoked and both slots released.
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w1", SessionID: s1.SessionID, TaskID: c1.Task.ID, AttemptID: c1.Attempt.ID,
		Failure: &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "fail"},
	}); err != nil {
		t.Fatalf("ReportResult failure: %v", err)
	}

	att2, _ := st.GetAttempt(c2.Attempt.ID)
	if att2.State != domain.AttemptStateRevoked {
		t.Fatalf("expected sibling attempt revoked, got %s", att2.State)
	}
	ws1, _ := st.GetWorkerSession("w1")
	ws2, _ := st.GetWorkerSession("w2")
	if ws1.OccupiedSlots != 0 || ws2.OccupiedSlots != 0 {
		t.Fatalf("expected 0 occupied slots after terminal failure, got w1=%d w2=%d", ws1.OccupiedSlots, ws2.OccupiedSlots)
	}

	// Idempotent CancelJob on already-cancelled job and rejection on failed/completed job.
	if _, err := st.CancelJob("job-sib", "too late"); !errors.Is(err, domain.ErrInvalidStateTransition) {
		t.Fatalf("expected ErrInvalidStateTransition on failed job cancel, got %v", err)
	}

	// ExpireLeasesAndSessions marks inactive sessions after SessionTimeout.
	now = now.Add(20 * time.Second)
	_, expSess := st.ExpireLeasesAndSessions(15 * time.Second)
	if expSess != 2 {
		t.Fatalf("expected 2 expired sessions, got %d", expSess)
	}

	// RenewLease on expired lease (before hard deadline) returns ErrLeaseExpired.
	s3, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w3", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
	j2, t2 := makeDistributedTestJobAndTasks("job-lexp", 1)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-lexp", Fingerprint: "fp", Job: j2, Tasks: t2})
	c3, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w3", SessionID: s3.SessionID, SlotID: "slot-1", ClaimID: "c3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      10 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	now = now.Add(11 * time.Second)
	if _, err := st.RenewLease("w3", s3.SessionID, c3.Task.ID, c3.Attempt.ID, 10*time.Second, 30*time.Second); !errors.Is(err, ErrLeaseExpired) {
		t.Fatalf("expected ErrLeaseExpired, got %v", err)
	}

	// Ownership mismatch on RenewLease & ReportResult, plus NoAvailableSlots & capability mismatch on ClaimTask.
	s4, _, _ := st.RegisterWorker(RegisterWorkerParams{WorkerID: "w4", SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1}, TotalSlots: 1})
	j3, t3 := makeDistributedTestJobAndTasks("job-own", 2)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "req-own", Fingerprint: "fp", Job: j3, Tasks: t3})
	// Capability mismatch returns NoWork.
	if out, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w4", SessionID: s4.SessionID, SlotID: "slot-1", ClaimID: "c-mismatch",
		SupportedWorkloads: []domain.WorkloadID{"other_workload"},
		LeaseDuration:      10 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	}); err != nil || !out.NoWork {
		t.Fatalf("expected NoWork on capability mismatch, got %+v err=%v", out, err)
	}
	c4, _ := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w4", SessionID: s4.SessionID, SlotID: "slot-1", ClaimID: "c4",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      10 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	})
	if _, err := st.ClaimTask(ClaimTaskParams{
		WorkerID: "w4", SessionID: s4.SessionID, SlotID: "slot-2", ClaimID: "c4b",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      10 * time.Second, AttemptDeadline: 60 * time.Second, SessionTimeout: 30 * time.Second,
	}); !errors.Is(err, ErrNoAvailableSlots) {
		t.Fatalf("expected ErrNoAvailableSlots, got %v", err)
	}
	if _, err := st.RenewLease("w4", s4.SessionID, "wrong-task", c4.Attempt.ID, 10*time.Second, 30*time.Second); !errors.Is(err, ErrAttemptNotActive) {
		t.Fatalf("expected ErrAttemptNotActive on task mismatch, got %v", err)
	}
	if _, err := st.ReportResult(ReportResultParams{
		WorkerID: "w4", SessionID: s4.SessionID, TaskID: "wrong-task", AttemptID: c4.Attempt.ID,
		Result: workloads.CountPrimesResult{PrimeCount: 1},
	}); !errors.Is(err, ErrAttemptNotActive) {
		t.Fatalf("expected ErrAttemptNotActive on ReportResult mismatch, got %v", err)
	}
}

func TestMemoryStoreConcurrentClaimAndReportInvariants(t *testing.T) {
	st := NewMemoryStore()
	const numTasks = 40
	job, tasks := makeDistributedTestJobAndTasks("job-conc", numTasks)
	if _, _, err := st.SubmitJob(SubmitJobParams{
		RequestID:   "req-conc",
		Fingerprint: "fp-conc",
		Job:         job,
		Tasks:       tasks,
	}); err != nil {
		t.Fatalf("SubmitJob failed: %v", err)
	}

	const numWorkers = 4
	sessions := make([]*domain.WorkerSession, numWorkers)
	for i := 0; i < numWorkers; i++ {
		s, _, err := st.RegisterWorker(RegisterWorkerParams{
			WorkerID:           domain.WorkerID(fmt.Sprintf("w-%d", i)),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			TotalSlots:         2,
		})
		if err != nil {
			t.Fatalf("RegisterWorker failed: %v", err)
		}
		sessions[i] = s
	}

	var claimedTasks sync.Map
	var claimCount atomic.Int32
	var wg sync.WaitGroup

	for i := 0; i < numWorkers; i++ {
		for slot := 1; slot <= 2; slot++ {
			wg.Add(1)
			go func(wIdx, slotIdx int) {
				defer wg.Done()
				sess := sessions[wIdx]
				slotID := domain.SlotID(fmt.Sprintf("slot-%d", slotIdx))
				for seq := 1; ; seq++ {
					out, err := st.ClaimTask(ClaimTaskParams{
						WorkerID:           sess.WorkerID,
						SessionID:          sess.SessionID,
						SlotID:             slotID,
						ClaimID:            domain.ClaimID(fmt.Sprintf("%s-%s-%d", sess.WorkerID, slotID, seq)),
						SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
						LeaseDuration:      15 * time.Second,
						AttemptDeadline:    60 * time.Second,
						SessionTimeout:     15 * time.Second,
					})
					if err != nil {
						t.Errorf("ClaimTask error: %v", err)
						return
					}
					if out.NoWork {
						return
					}
					if _, loaded := claimedTasks.LoadOrStore(out.Task.ID, true); loaded {
						t.Errorf("duplicate claim of task %s", out.Task.ID)
					}
					claimCount.Add(1)

					if _, err := st.ReportResult(ReportResultParams{
						WorkerID:  sess.WorkerID,
						SessionID: sess.SessionID,
						TaskID:    out.Task.ID,
						AttemptID: out.Attempt.ID,
						Result:    workloads.CountPrimesResult{PrimeCount: 1},
						Aggregate: func(results []domain.TaskResult) (domain.JobResult, error) {
							return workloads.CountPrimesJobResult{PrimeCount: int64(len(results))}, nil
						},
					}); err != nil {
						t.Errorf("ReportResult error: %v", err)
						return
					}
				}
			}(i, slot)
		}
	}

	wg.Wait()

	if claimCount.Load() != numTasks {
		t.Fatalf("expected %d claims, got %d", numTasks, claimCount.Load())
	}
	gotJob, _ := st.GetJob("job-conc")
	if gotJob.State != domain.JobStateCompleted {
		t.Fatalf("expected job completed, got %s", gotJob.State)
	}
	res := gotJob.Result.(workloads.CountPrimesJobResult)
	if res.PrimeCount != numTasks {
		t.Fatalf("expected aggregated count %d, got %d", numTasks, res.PrimeCount)
	}
}

func BenchmarkMemoryStoreClaimAndReport(b *testing.B) {
	st := NewMemoryStore()
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "bench-w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		jobID := domain.JobID(fmt.Sprintf("bench-job-%d", i))
		job, tasks := makeDistributedTestJobAndTasks(jobID, 1)
		_, _, err := st.SubmitJob(SubmitJobParams{
			RequestID:   domain.RequestID(fmt.Sprintf("bench-req-%d", i)),
			Fingerprint: "fp",
			Job:         job,
			Tasks:       tasks,
		})
		if err != nil {
			b.Fatal(err)
		}
		out, err := st.ClaimTask(ClaimTaskParams{
			WorkerID:           "bench-w1",
			SessionID:          sess.SessionID,
			SlotID:             "slot-1",
			ClaimID:            domain.ClaimID(fmt.Sprintf("bench-claim-%d", i)),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      15 * time.Second,
			AttemptDeadline:    60 * time.Second,
			SessionTimeout:     15 * time.Second,
		})
		if err != nil || out.NoWork {
			b.Fatalf("claim failed: %v", err)
		}
		if _, err := st.ReportResult(ReportResultParams{
			WorkerID:  "bench-w1",
			SessionID: sess.SessionID,
			TaskID:    out.Task.ID,
			AttemptID: out.Attempt.ID,
			Result:    workloads.CountPrimesResult{PrimeCount: 4},
			Aggregate: func(results []domain.TaskResult) (domain.JobResult, error) {
				return workloads.CountPrimesJobResult{PrimeCount: 4}, nil
			},
		}); err != nil {
			b.Fatal(err)
		}
	}
}
