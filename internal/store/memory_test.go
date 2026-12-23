package store

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func makeTestJobAndTasks(jobID domain.JobID) (*domain.Job, []*domain.Task) {
	job := &domain.Job{
		ID:              jobID,
		Workload:        workloads.CountPrimesV1,
		WorkloadVersion: workloads.CountPrimesVersion,
		Input:           workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
		State:           domain.JobStatePending,
	}
	tasks := []*domain.Task{
		{
			ID:       domain.TaskID(jobID + "-task-1"),
			JobID:    jobID,
			Ordinal:  1,
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesTaskInput{RangeStart: 1, RangeEnd: 10},
			State:    domain.TaskStatePending,
		},
		{
			ID:       domain.TaskID(jobID + "-task-2"),
			JobID:    jobID,
			Ordinal:  2,
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesTaskInput{RangeStart: 11, RangeEnd: 20},
			State:    domain.TaskStatePending,
		},
	}
	return job, tasks
}

func TestMemoryStoreAtomicCreateAndDefensiveCopy(t *testing.T) {
	st := NewMemoryStore()
	job, tasks := makeTestJobAndTasks("job-1")

	if err := st.CreateJob(job, tasks); err != nil {
		t.Fatalf("CreateJob failed: %v", err)
	}

	// Duplicate job ID rejected
	if err := st.CreateJob(job, tasks); !errors.Is(err, ErrDuplicateJob) {
		t.Fatalf("expected ErrDuplicateJob, got %v", err)
	}

	// Atomic failure: second task collides with existing task ID -> job-2 must not be created
	job2 := &domain.Job{ID: "job-2", Workload: workloads.CountPrimesV1}
	tasks2 := []*domain.Task{
		{ID: "job-2-task-1", JobID: "job-2", Ordinal: 1},
		{ID: "job-1-task-1", JobID: "job-2", Ordinal: 2},
	}
	if err := st.CreateJob(job2, tasks2); !errors.Is(err, ErrDuplicateTask) {
		t.Fatalf("expected ErrDuplicateTask, got %v", err)
	}
	if _, err := st.GetJob("job-2"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expected job-2 not to exist after atomic failure, got %v", err)
	}
	if _, err := st.GetTask("job-2-task-1"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected job-2-task-1 not to exist after atomic failure, got %v", err)
	}

	// Defensive copy check
	gotJob, err := st.GetJob("job-1")
	if err != nil {
		t.Fatalf("GetJob failed: %v", err)
	}
	gotJob.TaskIDs[0] = "tampered"
	gotJob.State = domain.JobStateFailed

	again, _ := st.GetJob("job-1")
	if again.TaskIDs[0] != "job-1-task-1" || again.State != domain.JobStatePending {
		t.Fatal("mutating returned job affected store state")
	}

	gotTasks, err := st.ListJobTasks("job-1")
	if err != nil || len(gotTasks) != 2 {
		t.Fatalf("ListJobTasks failed: len=%d err=%v", len(gotTasks), err)
	}
	gotTasks[0].State = domain.TaskStateFailed
	againTasks, _ := st.ListJobTasks("job-1")
	if againTasks[0].State != domain.TaskStatePending {
		t.Fatal("mutating returned task slice affected store state")
	}
}

func TestMemoryStoreResultsAndFinalization(t *testing.T) {
	st := NewMemoryStore()
	job, tasks := makeTestJobAndTasks("job-1")
	if err := st.CreateJob(job, tasks); err != nil {
		t.Fatalf("CreateJob failed: %v", err)
	}
	if err := st.TransitionJob("job-1", domain.JobStateRunning, nil); err != nil {
		t.Fatalf("TransitionJob failed: %v", err)
	}

	// Cannot finalize while tasks are pending
	if err := st.FinalizeJob("job-1", workloads.CountPrimesJobResult{PrimeCount: 8}); !errors.Is(err, ErrIncompleteJob) {
		t.Fatalf("expected ErrIncompleteJob, got %v", err)
	}

	// Lease and complete task 1
	if err := st.TransitionTask("job-1-task-1", domain.TaskStateLeased, "attempt-1", nil); err != nil {
		t.Fatalf("TransitionTask failed: %v", err)
	}
	res1 := workloads.CountPrimesResult{PrimeCount: 4}
	if err := st.RecordTaskResult("job-1-task-1", res1); err != nil {
		t.Fatalf("RecordTaskResult failed: %v", err)
	}

	// Identical replay is harmless
	if err := st.RecordTaskResult("job-1-task-1", res1); err != nil {
		t.Fatalf("expected harmless identical replay, got %v", err)
	}

	// Conflicting replay is rejected
	if err := st.RecordTaskResult("job-1-task-1", workloads.CountPrimesResult{PrimeCount: 99}); !errors.Is(err, ErrConflictingResult) {
		t.Fatalf("expected ErrConflictingResult, got %v", err)
	}

	// Complete task 2 and finalize job
	if err := st.TransitionTask("job-1-task-2", domain.TaskStateLeased, "attempt-1", nil); err != nil {
		t.Fatalf("TransitionTask failed: %v", err)
	}
	if err := st.RecordTaskResult("job-1-task-2", workloads.CountPrimesResult{PrimeCount: 4}); err != nil {
		t.Fatalf("RecordTaskResult failed: %v", err)
	}
	if err := st.FinalizeJob("job-1", workloads.CountPrimesJobResult{PrimeCount: 8}); err != nil {
		t.Fatalf("FinalizeJob failed: %v", err)
	}

	finalJob, _ := st.GetJob("job-1")
	if finalJob.State != domain.JobStateCompleted || finalJob.Progress.CompletedTasks != 2 {
		t.Fatalf("unexpected final job state=%s completed=%d", finalJob.State, finalJob.Progress.CompletedTasks)
	}

	// Terminal state cannot transition back
	if err := st.TransitionJob("job-1", domain.JobStateRunning, nil); !errors.Is(err, domain.ErrInvalidStateTransition) {
		t.Fatalf("expected ErrInvalidStateTransition, got %v", err)
	}
}

func TestMemoryStoreConcurrentAccess(t *testing.T) {
	st := NewMemoryStore()
	const workers = 16
	var wg sync.WaitGroup
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			jid := domain.JobID(fmt.Sprintf("job-conc-%d", idx))
			job, tasks := makeTestJobAndTasks(jid)
			if err := st.CreateJob(job, tasks); err != nil {
				t.Errorf("CreateJob(%s): %v", jid, err)
				return
			}
			if err := st.TransitionJob(jid, domain.JobStateRunning, nil); err != nil {
				t.Errorf("TransitionJob(%s): %v", jid, err)
				return
			}
			for _, tk := range tasks {
				if err := st.TransitionTask(tk.ID, domain.TaskStateLeased, "attempt-1", nil); err != nil {
					t.Errorf("TransitionTask(%s): %v", tk.ID, err)
					return
				}
				if err := st.RecordTaskResult(tk.ID, workloads.CountPrimesResult{PrimeCount: 4}); err != nil {
					t.Errorf("RecordTaskResult(%s): %v", tk.ID, err)
					return
				}
			}
			if err := st.FinalizeJob(jid, workloads.CountPrimesJobResult{PrimeCount: 8}); err != nil {
				t.Errorf("FinalizeJob(%s): %v", jid, err)
			}
		}(i)
	}
	wg.Wait()
}

func TestMemoryStoreErrorBranches(t *testing.T) {
	st := NewMemoryStore()

	// CreateJob validation errors
	if err := st.CreateJob(nil, nil); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if err := st.CreateJob(&domain.Job{ID: "j1"}, nil); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput for empty tasks, got %v", err)
	}
	if err := st.CreateJob(&domain.Job{ID: "j1"}, []*domain.Task{nil}); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput for nil task, got %v", err)
	}
	if err := st.CreateJob(&domain.Job{ID: "j1"}, []*domain.Task{{ID: "t1", JobID: "other"}}); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput for mismatched job ID, got %v", err)
	}
	if err := st.CreateJob(&domain.Job{ID: "j1"}, []*domain.Task{
		{ID: "t1", JobID: "j1", Ordinal: 1},
		{ID: "t1", JobID: "j1", Ordinal: 2},
	}); !errors.Is(err, ErrDuplicateTask) {
		t.Fatalf("expected ErrDuplicateTask, got %v", err)
	}

	// Missing entities
	if _, err := st.GetTask("missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	if _, err := st.ListJobTasks("missing"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expected ErrJobNotFound, got %v", err)
	}
	if err := st.TransitionJob("missing", domain.JobStateRunning, nil); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expected ErrJobNotFound, got %v", err)
	}
	if err := st.TransitionTask("missing", domain.TaskStateLeased, "a1", nil); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	if err := st.RecordTaskResult("missing", workloads.CountPrimesResult{PrimeCount: 1}); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	if err := st.RecordTaskResult("t1", nil); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if err := st.RecordTaskFailure("missing", &domain.Failure{Code: domain.FailureCodeInternal}); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	if err := st.RecordTaskFailure("t1", nil); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}
	if err := st.FinalizeJob("missing", workloads.CountPrimesJobResult{PrimeCount: 1}); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expected ErrJobNotFound, got %v", err)
	}
	if err := st.FinalizeJob("j1", nil); !errors.Is(err, ErrInvalidStoreInput) {
		t.Fatalf("expected ErrInvalidStoreInput, got %v", err)
	}

	// Create valid job and test failure/cancellation/GetTask/mismatch branches
	job, tasks := makeTestJobAndTasks("j-err")
	if err := st.CreateJob(job, tasks); err != nil {
		t.Fatalf("CreateJob failed: %v", err)
	}
	gotTask, err := st.GetTask("j-err-task-1")
	if err != nil || gotTask.ID != "j-err-task-1" {
		t.Fatalf("GetTask failed: %v", err)
	}
	if err := st.TransitionTask("j-err-task-1", domain.TaskStateCompleted, "", nil); !errors.Is(err, domain.ErrInvalidStateTransition) {
		t.Fatalf("expected ErrInvalidStateTransition, got %v", err)
	}
	if err := st.RecordTaskFailure("j-err-task-1", &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "fail"}); err != nil {
		t.Fatalf("RecordTaskFailure failed: %v", err)
	}
	if err := st.RecordTaskFailure("j-err-task-1", &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "fail2"}); !errors.Is(err, domain.ErrInvalidStateTransition) {
		t.Fatalf("expected ErrInvalidStateTransition on terminal task, got %v", err)
	}
	if err := st.RecordTaskResult("j-err-task-1", workloads.CountPrimesResult{PrimeCount: 1}); !errors.Is(err, domain.ErrInvalidStateTransition) {
		t.Fatalf("expected ErrInvalidStateTransition on failed task, got %v", err)
	}
	if err := st.TransitionTask("j-err-task-2", domain.TaskStateCancelled, "", &domain.Failure{Code: domain.FailureCodeCancelled, Message: "cancel"}); err != nil {
		t.Fatalf("TransitionTask cancel failed: %v", err)
	}
	if err := st.TransitionJob("j-err", domain.JobStateCancelled, &domain.Failure{Code: domain.FailureCodeCancelled, Message: "cancel"}); err != nil {
		t.Fatalf("TransitionJob cancel failed: %v", err)
	}
	if err := st.FinalizeJob("j-err", workloads.CountPrimesJobResult{PrimeCount: 0}); !errors.Is(err, domain.ErrInvalidStateTransition) {
		t.Fatalf("expected ErrInvalidStateTransition on cancelled job, got %v", err)
	}
}
