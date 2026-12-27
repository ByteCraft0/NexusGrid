package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/store/postgres"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func TestPostgresStoreJobOutcomeTransitionsAndRollbackSafety(t *testing.T) {
	dbCfg, schema := openTestSchema(t)
	ps, err := postgres.NewPostgresStore(context.Background(), postgres.Options{
		Database: dbCfg,
		Schema:   schema,
	})
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	t.Cleanup(func() { _ = ps.Close() })

	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	handler, err := reg.Lookup(workloads.CountPrimesV1)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}

	workerPrincipal := domain.PrincipalID("worker:w-pg-metrics")
	sess, _, err := ps.RegisterWorker(store.RegisterWorkerParams{
		PrincipalID:        workerPrincipal,
		WorkerID:           "w-pg-metrics",
		RegistrationID:     "reg-pg-metrics",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         2,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// 1. Rollback on aggregation failure must return JobOutcomeNone and leave job non-terminal.
	jobID1, err := ps.NextJobID()
	if err != nil {
		t.Fatalf("NextJobID: %v", err)
	}
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 10}
	parts, err := handler.Partition(jobID1, spec)
	if err != nil {
		t.Fatalf("Partition: %v", err)
	}
	tasks1 := []*domain.Task{{
		ID:       parts[0].ID,
		JobID:    jobID1,
		Ordinal:  parts[0].Ordinal,
		Workload: handler.ID(),
		Input:    parts[0].Input,
		State:    domain.TaskStatePending,
	}}
	if _, _, err := ps.SubmitJob(store.SubmitJobParams{
		OwnerID:     "client:alice",
		RequestID:   "req-pg-rb-1",
		Fingerprint: "fp-pg-rb-1",
		Job: &domain.Job{
			ID:              jobID1,
			OwnerID:         "client:alice",
			RequestID:       "req-pg-rb-1",
			Workload:        handler.ID(),
			WorkloadVersion: handler.Version(),
			Input:           spec,
			State:           domain.JobStatePending,
		},
		Tasks: tasks1,
	}); err != nil {
		t.Fatalf("SubmitJob 1: %v", err)
	}

	claim1, err := ps.ClaimTask(store.ClaimTaskParams{
		PrincipalID:        workerPrincipal,
		WorkerID:           "w-pg-metrics",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-pg-rb-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      30 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     60 * time.Second,
	})
	if err != nil || claim1.NoWork {
		t.Fatalf("ClaimTask 1: %+v err=%v", claim1, err)
	}

	aggErr := errors.New("injected aggregate error")
	_, outcome, err := ps.ReportResultWithOutcome(store.ReportResultParams{
		PrincipalID:    workerPrincipal,
		WorkerID:       "w-pg-metrics",
		SessionID:      sess.SessionID,
		TaskID:         claim1.Task.ID,
		AttemptID:      claim1.Attempt.ID,
		Result:         workloads.CountPrimesResult{PrimeCount: 4},
		ValidateResult: handler.ValidateResult,
		Aggregate: func([]domain.TaskResult) (domain.JobResult, error) {
			return nil, aggErr
		},
	})
	if !errors.Is(err, aggErr) {
		t.Fatalf("expected injected aggregate error, got %v", err)
	}
	if outcome != store.JobOutcomeNone {
		t.Fatalf("expected JobOutcomeNone on rolled-back tx, got %q", outcome)
	}
	gotJob1, err := ps.GetJobForOwner(jobID1, "client:alice")
	if err != nil {
		t.Fatalf("GetJobForOwner 1: %v", err)
	}
	if gotJob1.State.IsTerminal() {
		t.Fatalf("expected job to remain non-terminal after rollback, got %s", gotJob1.State)
	}

	// 2. Normal completion emits JobOutcomeCompleted once; duplicate emits JobOutcomeNone.
	dup, outcome, err := ps.ReportResultWithOutcome(store.ReportResultParams{
		PrincipalID:    workerPrincipal,
		WorkerID:       "w-pg-metrics",
		SessionID:      sess.SessionID,
		TaskID:         claim1.Task.ID,
		AttemptID:      claim1.Attempt.ID,
		Result:         workloads.CountPrimesResult{PrimeCount: 4},
		ValidateResult: handler.ValidateResult,
		Aggregate:      handler.Aggregate,
	})
	if err != nil || dup || outcome != store.JobOutcomeCompleted {
		t.Fatalf("expected (dup=false, completed, nil), got (%v, %q, %v)", dup, outcome, err)
	}
	dup, outcome, err = ps.ReportResultWithOutcome(store.ReportResultParams{
		PrincipalID:    workerPrincipal,
		WorkerID:       "w-pg-metrics",
		SessionID:      sess.SessionID,
		TaskID:         claim1.Task.ID,
		AttemptID:      claim1.Attempt.ID,
		Result:         workloads.CountPrimesResult{PrimeCount: 4},
		ValidateResult: handler.ValidateResult,
		Aggregate:      handler.Aggregate,
	})
	if err != nil || !dup || outcome != store.JobOutcomeNone {
		t.Fatalf("expected duplicate (dup=true, none, nil), got (%v, %q, %v)", dup, outcome, err)
	}

	// 3. CancelJobForOwnerWithOutcome emits transitioned=true once, replay emits false.
	jobID2, err := ps.NextJobID()
	if err != nil {
		t.Fatalf("NextJobID 2: %v", err)
	}
	parts2, err := handler.Partition(jobID2, spec)
	if err != nil {
		t.Fatalf("Partition 2: %v", err)
	}
	if _, _, err := ps.SubmitJob(store.SubmitJobParams{
		OwnerID:     "client:alice",
		RequestID:   "req-pg-can-2",
		Fingerprint: "fp-pg-can-2",
		Job: &domain.Job{
			ID:              jobID2,
			OwnerID:         "client:alice",
			RequestID:       "req-pg-can-2",
			Workload:        handler.ID(),
			WorkloadVersion: handler.Version(),
			Input:           spec,
			State:           domain.JobStatePending,
		},
		Tasks: []*domain.Task{{
			ID:       parts2[0].ID,
			JobID:    jobID2,
			Ordinal:  parts2[0].Ordinal,
			Workload: handler.ID(),
			Input:    parts2[0].Input,
			State:    domain.TaskStatePending,
		}},
	}); err != nil {
		t.Fatalf("SubmitJob 2: %v", err)
	}
	_, transitioned, err := ps.CancelJobForOwnerWithOutcome(jobID2, "client:alice", "test")
	if err != nil || !transitioned {
		t.Fatalf("expected transitioned=true on first cancel, got (%v, %v)", transitioned, err)
	}
	_, transitioned, err = ps.CancelJobForOwnerWithOutcome(jobID2, "client:alice", "test")
	if err != nil || transitioned {
		t.Fatalf("expected transitioned=false on replay cancel, got (%v, %v)", transitioned, err)
	}

	// 4. Non-retryable failure emits JobOutcomeFailed once.
	if err := ps.SetRetryPolicy(config.RetryPolicy{MaxAttempts: 1}); err != nil {
		t.Fatalf("SetRetryPolicy: %v", err)
	}
	jobID3, err := ps.NextJobID()
	if err != nil {
		t.Fatalf("NextJobID 3: %v", err)
	}
	parts3, err := handler.Partition(jobID3, spec)
	if err != nil {
		t.Fatalf("Partition 3: %v", err)
	}
	if _, _, err := ps.SubmitJob(store.SubmitJobParams{
		OwnerID:     "client:alice",
		RequestID:   "req-pg-fail-3",
		Fingerprint: "fp-pg-fail-3",
		Job: &domain.Job{
			ID:              jobID3,
			OwnerID:         "client:alice",
			RequestID:       "req-pg-fail-3",
			Workload:        handler.ID(),
			WorkloadVersion: handler.Version(),
			Input:           spec,
			State:           domain.JobStatePending,
		},
		Tasks: []*domain.Task{{
			ID:       parts3[0].ID,
			JobID:    jobID3,
			Ordinal:  parts3[0].Ordinal,
			Workload: handler.ID(),
			Input:    parts3[0].Input,
			State:    domain.TaskStatePending,
		}},
	}); err != nil {
		t.Fatalf("SubmitJob 3: %v", err)
	}
	claim3, err := ps.ClaimTask(store.ClaimTaskParams{
		PrincipalID:        workerPrincipal,
		WorkerID:           "w-pg-metrics",
		SessionID:          sess.SessionID,
		SlotID:             "slot-1",
		ClaimID:            "claim-pg-fail-3",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      30 * time.Second,
		AttemptDeadline:    60 * time.Second,
		SessionTimeout:     60 * time.Second,
	})
	if err != nil || claim3.NoWork {
		t.Fatalf("ClaimTask 3: %+v err=%v", claim3, err)
	}
	dup, outcome, err = ps.ReportResultWithOutcome(store.ReportResultParams{
		PrincipalID: workerPrincipal,
		WorkerID:    "w-pg-metrics",
		SessionID:   sess.SessionID,
		TaskID:      claim3.Task.ID,
		AttemptID:   claim3.Attempt.ID,
		Failure: &domain.Failure{
			Code:      domain.FailureCodeInvalidInput,
			Message:   "bad input",
			Retryable: false,
		},
	})
	if err != nil || dup || outcome != store.JobOutcomeFailed {
		t.Fatalf("expected (dup=false, failed, nil), got (%v, %q, %v)", dup, outcome, err)
	}
}
