package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

// referenceSieveCountsPrimes independently computes prime count in [1, n] using Sieve of Eratosthenes.
func referenceSieveCountPrimes(n int64) int64 {
	if n < 2 {
		return 0
	}
	isComposite := make([]bool, n+1)
	var count int64
	for p := int64(2); p <= n; p++ {
		if !isComposite[p] {
			count++
			for m := p * p; m <= n; m += p {
				isComposite[m] = true
			}
		}
	}
	return count
}

func TestLocalEngineIntegration_1To100000(t *testing.T) {
	engine, err := NewDefaultLocalEngine()
	if err != nil {
		t.Fatalf("NewDefaultLocalEngine failed: %v", err)
	}

	job, tasks, err := engine.RunJob(context.Background(), RunJobRequest{
		Workload: workloads.CountPrimesV1,
		Input: workloads.CountPrimesSpec{
			RangeStart: 1,
			RangeEnd:   100000,
			ChunkSize:  25000,
		},
	})
	if err != nil {
		t.Fatalf("RunJob failed: %v", err)
	}

	if job.State != domain.JobStateCompleted {
		t.Fatalf("expected job state completed, got %s", job.State)
	}
	if len(tasks) != 4 {
		t.Fatalf("expected 4 tasks, got %d", len(tasks))
	}
	if job.Progress.TotalTasks != 4 || job.Progress.CompletedTasks != 4 {
		t.Fatalf("unexpected job progress: %+v", job.Progress)
	}

	expectedRanges := [][2]int64{
		{1, 25000},
		{25001, 50000},
		{50001, 75000},
		{75001, 100000},
	}
	expectedCounts := []int64{2762, 2371, 2260, 2199}

	for i, tk := range tasks {
		if tk.State != domain.TaskStateCompleted {
			t.Fatalf("task %d state = %s, want completed", i+1, tk.State)
		}
		in := tk.Input.(workloads.CountPrimesTaskInput)
		if in.RangeStart != expectedRanges[i][0] || in.RangeEnd != expectedRanges[i][1] {
			t.Fatalf("task %d range = [%d, %d], want [%d, %d]", i+1, in.RangeStart, in.RangeEnd, expectedRanges[i][0], expectedRanges[i][1])
		}
		res := tk.Result.(workloads.CountPrimesResult)
		if res.PrimeCount != expectedCounts[i] {
			t.Fatalf("task %d prime_count = %d, want %d", i+1, res.PrimeCount, expectedCounts[i])
		}
	}

	agg := job.Result.(workloads.CountPrimesJobResult)
	wantTotal := referenceSieveCountPrimes(100000)
	if wantTotal != 9592 {
		t.Fatalf("reference sieve sanity check failed: got %d", wantTotal)
	}
	if agg.PrimeCount != wantTotal {
		t.Fatalf("aggregated prime_count = %d, want %d", agg.PrimeCount, wantTotal)
	}
}

type failingWorkload struct {
	id         domain.WorkloadID
	execErr    error
	badResult  domain.TaskResult
	aggErr     error
	cancelFunc context.CancelFunc
}

func (f *failingWorkload) ID() domain.WorkloadID { return f.id }
func (f *failingWorkload) Version() string       { return "v1" }
func (f *failingWorkload) ValidateInput(domain.WorkloadInput) error {
	return nil
}
func (f *failingWorkload) Partition(jobID domain.JobID, _ domain.WorkloadInput) ([]workloads.PartitionedTask, error) {
	return []workloads.PartitionedTask{
		{ID: domain.TaskID(jobID + "-t1"), Ordinal: 1, Input: workloads.CountPrimesTaskInput{RangeStart: 1, RangeEnd: 10}},
		{ID: domain.TaskID(jobID + "-t2"), Ordinal: 2, Input: workloads.CountPrimesTaskInput{RangeStart: 11, RangeEnd: 20}},
	}, nil
}
func (f *failingWorkload) Execute(ctx context.Context, _ domain.TaskInput) (domain.TaskResult, error) {
	if f.cancelFunc != nil {
		f.cancelFunc()
		return nil, ctx.Err()
	}
	if f.execErr != nil {
		return nil, f.execErr
	}
	if f.badResult != nil {
		return f.badResult, nil
	}
	return workloads.CountPrimesResult{PrimeCount: 4}, nil
}
func (f *failingWorkload) ValidateResult(_ domain.TaskInput, res domain.TaskResult) error {
	r, ok := res.(workloads.CountPrimesResult)
	if !ok || r.PrimeCount < 0 {
		return workloads.ErrInvalidResult
	}
	return nil
}
func (f *failingWorkload) Aggregate([]domain.TaskResult) (domain.JobResult, error) {
	if f.aggErr != nil {
		return nil, f.aggErr
	}
	return workloads.CountPrimesJobResult{PrimeCount: 8}, nil
}

func TestLocalEngineFailureAndCancellation(t *testing.T) {
	t.Run("execution failure", func(t *testing.T) {
		reg := workloads.NewRegistry()
		boom := errors.New("boom")
		_ = reg.Register(&failingWorkload{id: workloads.CountPrimesV1, execErr: boom})
		engine, _ := NewLocalEngine(reg, store.NewMemoryStore())

		job, _, err := engine.RunJob(context.Background(), RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
		})
		if !errors.Is(err, boom) {
			t.Fatalf("expected boom error, got %v", err)
		}
		if job.State != domain.JobStateFailed {
			t.Fatalf("expected JobStateFailed, got %s", job.State)
		}
		if job.Result != nil {
			t.Fatal("failed job must not have a final result")
		}
	})

	t.Run("pre-cancelled context", func(t *testing.T) {
		engine, _ := NewDefaultLocalEngine()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		job, tasks, err := engine.RunJob(ctx, RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 100, ChunkSize: 50},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if job != nil || tasks != nil {
			t.Fatal("expected nil job/tasks when pre-cancelled before submission")
		}
	})

	t.Run("mid-execution cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		reg := workloads.NewRegistry()
		fw := &failingWorkload{id: workloads.CountPrimesV1, cancelFunc: cancel}
		_ = reg.Register(fw)
		engine, _ := NewLocalEngine(reg, store.NewMemoryStore())

		job, tasks, err := engine.RunJob(ctx, RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if job.State != domain.JobStateCancelled {
			t.Fatalf("expected JobStateCancelled, got %s", job.State)
		}
		if job.Result != nil {
			t.Fatal("cancelled job must not have a final result")
		}
		for _, tk := range tasks {
			if tk.State != domain.TaskStateCancelled {
				t.Fatalf("expected task %s cancelled, got %s", tk.ID, tk.State)
			}
		}
	})

	t.Run("invalid task result fails job", func(t *testing.T) {
		reg := workloads.NewRegistry()
		fw := &failingWorkload{id: workloads.CountPrimesV1, badResult: workloads.CountPrimesResult{PrimeCount: -5}}
		_ = reg.Register(fw)
		engine, _ := NewLocalEngine(reg, store.NewMemoryStore())

		job, _, err := engine.RunJob(context.Background(), RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
		})
		if !errors.Is(err, workloads.ErrInvalidResult) {
			t.Fatalf("expected ErrInvalidResult, got %v", err)
		}
		if job.State != domain.JobStateFailed {
			t.Fatalf("expected JobStateFailed, got %s", job.State)
		}
	})

	t.Run("aggregation overflow fails job", func(t *testing.T) {
		reg := workloads.NewRegistry()
		fw := &failingWorkload{id: workloads.CountPrimesV1, aggErr: workloads.ErrResultOverflow}
		_ = reg.Register(fw)
		engine, _ := NewLocalEngine(reg, store.NewMemoryStore())

		job, _, err := engine.RunJob(context.Background(), RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
		})
		if !errors.Is(err, workloads.ErrResultOverflow) {
			t.Fatalf("expected ErrResultOverflow, got %v", err)
		}
		if job.State != domain.JobStateFailed {
			t.Fatalf("expected JobStateFailed, got %s", job.State)
		}
	})

	t.Run("deadline exceeded fails job", func(t *testing.T) {
		reg := workloads.NewRegistry()
		fw := &failingWorkload{id: workloads.CountPrimesV1, execErr: context.DeadlineExceeded}
		_ = reg.Register(fw)
		engine, _ := NewLocalEngine(reg, store.NewMemoryStore())

		job, _, err := engine.RunJob(context.Background(), RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded, got %v", err)
		}
		if job.State != domain.JobStateFailed || job.Failure == nil || job.Failure.Code != domain.FailureCodeDeadlineExceeded {
			t.Fatalf("expected failed job with FailureCodeDeadlineExceeded, got state=%s failure=%+v", job.State, job.Failure)
		}
	})
}

func TestLocalEngineValidationAndConfig(t *testing.T) {
	reg, _ := workloads.NewDefaultRegistry()
	if _, err := NewLocalEngine(nil, store.NewMemoryStore()); !errors.Is(err, ErrInvalidEngineConfig) {
		t.Fatalf("expected ErrInvalidEngineConfig for nil registry, got %v", err)
	}
	if _, err := NewLocalEngine(reg, nil); !errors.Is(err, ErrInvalidEngineConfig) {
		t.Fatalf("expected ErrInvalidEngineConfig for nil store, got %v", err)
	}

	var nilEngine *LocalEngine
	if _, _, err := nilEngine.RunJob(context.Background(), RunJobRequest{}); !errors.Is(err, ErrInvalidEngineConfig) {
		t.Fatalf("expected ErrInvalidEngineConfig for nil engine, got %v", err)
	}

	engine, err := NewDefaultLocalEngine()
	if err != nil {
		t.Fatalf("NewDefaultLocalEngine failed: %v", err)
	}
	if engine.Store() == nil {
		t.Fatal("expected non-nil store")
	}

	if _, _, err := engine.RunJob(context.Background(), RunJobRequest{Workload: workloads.CountPrimesV1, Input: nil}); !errors.Is(err, workloads.ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for nil input, got %v", err)
	}
	if _, _, err := engine.RunJob(context.Background(), RunJobRequest{
		Workload: "unknown_workload",
		Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 5},
	}); !errors.Is(err, workloads.ErrUnsupportedWorkload) {
		t.Fatalf("expected ErrUnsupportedWorkload, got %v", err)
	}
	if _, _, err := engine.RunJob(context.Background(), RunJobRequest{
		Workload: workloads.CountPrimesV1,
		Input:    workloads.CountPrimesSpec{RangeStart: 0, RangeEnd: 10, ChunkSize: 5},
	}); !errors.Is(err, workloads.ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams, got %v", err)
	}

	// nil context defaults to context.Background()
	job, _, err := engine.RunJob(nil, RunJobRequest{
		Workload: workloads.CountPrimesV1,
		Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 5},
	})
	if err != nil || job.State != domain.JobStateCompleted {
		t.Fatalf("expected nil context to succeed, got job=%+v err=%v", job, err)
	}

	// Mismatched input workload vs requested workload
	if _, _, err := engine.RunJob(context.Background(), RunJobRequest{
		Workload: workloads.CountPrimesV1,
		Input:    mismatchedInput{},
	}); !errors.Is(err, workloads.ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for mismatched input workload, got %v", err)
	}
}

type mismatchedInput struct{}

func (mismatchedInput) WorkloadID() domain.WorkloadID { return "other_workload" }
func (mismatchedInput) Clone() domain.WorkloadInput   { return mismatchedInput{} }

// faultStore wraps a real store.Store to inject deterministic storage failures.
type faultStore struct {
	inner               store.Store
	onCreateJob         func() error
	onTransitionJob     func(to domain.JobState) error
	onTransitionTask    func(to domain.TaskState) error
	onRecordTaskResult  func() error
	onRecordTaskFailure func() error
	onListJobTasks      func() ([]*domain.Task, error)
	onFinalizeJob       func() error
}

func (f *faultStore) CreateJob(job *domain.Job, tasks []*domain.Task) error {
	if f.onCreateJob != nil {
		if err := f.onCreateJob(); err != nil {
			return err
		}
	}
	return f.inner.CreateJob(job, tasks)
}

func (f *faultStore) GetJob(id domain.JobID) (*domain.Job, error) {
	return f.inner.GetJob(id)
}

func (f *faultStore) GetTask(id domain.TaskID) (*domain.Task, error) {
	return f.inner.GetTask(id)
}

func (f *faultStore) ListJobTasks(jobID domain.JobID) ([]*domain.Task, error) {
	if f.onListJobTasks != nil {
		tasks, err := f.onListJobTasks()
		if err != nil || tasks != nil {
			return tasks, err
		}
	}
	return f.inner.ListJobTasks(jobID)
}

func (f *faultStore) TransitionJob(id domain.JobID, to domain.JobState, failure *domain.Failure) error {
	if f.onTransitionJob != nil {
		if err := f.onTransitionJob(to); err != nil {
			return err
		}
	}
	return f.inner.TransitionJob(id, to, failure)
}

func (f *faultStore) TransitionTask(id domain.TaskID, to domain.TaskState, attemptID domain.AttemptID, failure *domain.Failure) error {
	if f.onTransitionTask != nil {
		if err := f.onTransitionTask(to); err != nil {
			return err
		}
	}
	return f.inner.TransitionTask(id, to, attemptID, failure)
}

func (f *faultStore) RecordTaskResult(id domain.TaskID, result domain.TaskResult) error {
	if f.onRecordTaskResult != nil {
		if err := f.onRecordTaskResult(); err != nil {
			return err
		}
	}
	return f.inner.RecordTaskResult(id, result)
}

func (f *faultStore) RecordTaskFailure(id domain.TaskID, failure *domain.Failure) error {
	if f.onRecordTaskFailure != nil {
		if err := f.onRecordTaskFailure(); err != nil {
			return err
		}
	}
	return f.inner.RecordTaskFailure(id, failure)
}

func (f *faultStore) FinalizeJob(id domain.JobID, result domain.JobResult) error {
	if f.onFinalizeJob != nil {
		if err := f.onFinalizeJob(); err != nil {
			return err
		}
	}
	return f.inner.FinalizeJob(id, result)
}

func TestLocalEngineStoreFaultInjection(t *testing.T) {
	req := RunJobRequest{
		Workload: workloads.CountPrimesV1,
		Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
	}
	reg, _ := workloads.NewDefaultRegistry()
	storeErr := errors.New("injected store error")

	t.Run("CreateJob failure", func(t *testing.T) {
		fs := &faultStore{inner: store.NewMemoryStore(), onCreateJob: func() error { return storeErr }}
		engine, _ := NewLocalEngine(reg, fs)
		job, tasks, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, storeErr) || job != nil || tasks != nil {
			t.Fatalf("expected storeErr and nil state, got job=%v tasks=%v err=%v", job, tasks, err)
		}
	})

	t.Run("TransitionJob to running failure", func(t *testing.T) {
		fs := &faultStore{
			inner: store.NewMemoryStore(),
			onTransitionJob: func(to domain.JobState) error {
				if to == domain.JobStateRunning {
					return storeErr
				}
				return nil
			},
		}
		engine, _ := NewLocalEngine(reg, fs)
		job, _, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, storeErr) || job.State != domain.JobStatePending {
			t.Fatalf("expected storeErr and pending state, got state=%v err=%v", job.State, err)
		}
	})

	t.Run("TransitionTask to leased failure", func(t *testing.T) {
		fs := &faultStore{
			inner: store.NewMemoryStore(),
			onTransitionTask: func(to domain.TaskState) error {
				if to == domain.TaskStateLeased {
					return storeErr
				}
				return nil
			},
		}
		engine, _ := NewLocalEngine(reg, fs)
		job, _, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, storeErr) || job.State != domain.JobStateFailed {
			t.Fatalf("expected storeErr and failed job, got state=%v err=%v", job.State, err)
		}
	})

	t.Run("RecordTaskResult failure", func(t *testing.T) {
		fs := &faultStore{inner: store.NewMemoryStore(), onRecordTaskResult: func() error { return storeErr }}
		engine, _ := NewLocalEngine(reg, fs)
		job, _, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, storeErr) || job.State != domain.JobStateFailed || job.Result != nil {
			t.Fatalf("expected storeErr and failed job with nil result, got state=%v err=%v", job.State, err)
		}
	})

	t.Run("RecordTaskFailure and cleanup TransitionJob failure propagated", func(t *testing.T) {
		execErr := errors.New("exec boom")
		failReg := workloads.NewRegistry()
		_ = failReg.Register(&failingWorkload{id: workloads.CountPrimesV1, execErr: execErr})

		fs := &faultStore{
			inner:               store.NewMemoryStore(),
			onRecordTaskFailure: func() error { return storeErr },
			onTransitionJob: func(to domain.JobState) error {
				if to == domain.JobStateFailed {
					return errors.New("cleanup transition failed")
				}
				return nil
			},
		}
		engine, _ := NewLocalEngine(failReg, fs)
		_, _, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, execErr) || !errors.Is(err, storeErr) {
			t.Fatalf("expected joined execErr and storeErr, got %v", err)
		}
	})

	t.Run("ListJobTasks failure", func(t *testing.T) {
		fs := &faultStore{
			inner:          store.NewMemoryStore(),
			onListJobTasks: func() ([]*domain.Task, error) { return nil, storeErr },
		}
		engine, _ := NewLocalEngine(reg, fs)
		_, _, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, storeErr) {
			t.Fatalf("expected storeErr, got %v", err)
		}
	})

	t.Run("ListJobTasks incomplete task count", func(t *testing.T) {
		calls := 0
		inner := store.NewMemoryStore()
		fs := &faultStore{
			inner: inner,
			onListJobTasks: func() ([]*domain.Task, error) {
				calls++
				if calls == 1 {
					return []*domain.Task{}, nil
				}
				return nil, nil
			},
		}
		engine, _ := NewLocalEngine(reg, fs)
		job, _, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, store.ErrIncompleteJob) || job.State != domain.JobStateFailed {
			t.Fatalf("expected ErrIncompleteJob and failed job, got state=%v err=%v", job.State, err)
		}
	})

	t.Run("FinalizeJob failure", func(t *testing.T) {
		fs := &faultStore{inner: store.NewMemoryStore(), onFinalizeJob: func() error { return storeErr }}
		engine, _ := NewLocalEngine(reg, fs)
		job, _, err := engine.RunJob(context.Background(), req)
		if !errors.Is(err, storeErr) || job.State != domain.JobStateFailed || job.Result != nil {
			t.Fatalf("expected storeErr and failed job, got state=%v err=%v", job.State, err)
		}
	})
}

func TestLocalEngineCancellationPhasesAndSharedStore(t *testing.T) {
	req := RunJobRequest{
		Workload: workloads.CountPrimesV1,
		Input:    workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 20, ChunkSize: 10},
	}
	reg, _ := workloads.NewDefaultRegistry()

	t.Run("cancellation between tasks", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		recorded := 0
		fs := &faultStore{
			inner: store.NewMemoryStore(),
			onRecordTaskResult: func() error {
				recorded++
				if recorded == 1 {
					cancel()
					cancel() // repeated cancellation is safe
				}
				return nil
			},
		}
		engine, _ := NewLocalEngine(reg, fs)
		job, tasks, err := engine.RunJob(ctx, req)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if job.State != domain.JobStateCancelled || job.Result != nil {
			t.Fatalf("expected cancelled job with nil result, got state=%s result=%v", job.State, job.Result)
		}
		if tasks[0].State != domain.TaskStateCompleted || tasks[1].State != domain.TaskStateCancelled {
			t.Fatalf("expected task1=completed task2=cancelled, got %s, %s", tasks[0].State, tasks[1].State)
		}
	})

	t.Run("cancellation near finalization", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		recorded := 0
		fs := &faultStore{
			inner: store.NewMemoryStore(),
			onRecordTaskResult: func() error {
				recorded++
				if recorded == 2 {
					cancel()
				}
				return nil
			},
		}
		engine, _ := NewLocalEngine(reg, fs)
		job, _, err := engine.RunJob(ctx, req)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if job.State != domain.JobStateCancelled || job.Result != nil {
			t.Fatalf("expected cancelled job without final result, got state=%s result=%v", job.State, job.Result)
		}
	})

	t.Run("multiple engines sharing one store do not collide", func(t *testing.T) {
		shared := store.NewMemoryStore()
		e1, _ := NewLocalEngine(reg, shared)
		e2, _ := NewLocalEngine(reg, shared)

		j1, _, err1 := e1.RunJob(context.Background(), req)
		j2, _, err2 := e2.RunJob(context.Background(), req)
		if err1 != nil || err2 != nil {
			t.Fatalf("expected both jobs to succeed, got err1=%v err2=%v", err1, err2)
		}
		if j1.ID == j2.ID {
			t.Fatalf("expected distinct JobIDs across engines sharing a store, both got %s", j1.ID)
		}
	})
}

func BenchmarkLocalEngineRunJob_100k(b *testing.B) {
	ctx := context.Background()
	req := RunJobRequest{
		Workload: workloads.CountPrimesV1,
		Input: workloads.CountPrimesSpec{
			RangeStart: 1,
			RangeEnd:   100000,
			ChunkSize:  25000,
		},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		engine, err := NewDefaultLocalEngine()
		if err != nil {
			b.Fatal(err)
		}
		job, _, err := engine.RunJob(ctx, req)
		if err != nil {
			b.Fatal(err)
		}
		if job.Result.(workloads.CountPrimesJobResult).PrimeCount != 9592 {
			b.Fatal("unexpected prime count")
		}
	}
}
