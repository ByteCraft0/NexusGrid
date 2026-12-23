package controller

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

// ErrInvalidEngineConfig is returned when the local engine is missing required dependencies.
var ErrInvalidEngineConfig = errors.New("invalid local engine configuration")

// globalEngineSeq ensures distinct LocalEngine instances sharing a Store generate unique JobIDs.
var globalEngineSeq atomic.Uint64

// RunJobRequest describes a typed local job execution request.
type RunJobRequest struct {
	Workload domain.WorkloadID
	Input    domain.WorkloadInput
}

// LocalEngine orchestrates validation, partitioning, sequential local execution,
// result validation, and deterministic aggregation using a Store.
//
// Phase 01 local execution semantics:
//   - Tasks transition through TaskStateLeased using a synthetic in-process attempt ID
//     ("local-<taskID>-attempt-1") to preserve the Phase 00 task lifecycle without
//     implementing distributed worker leases, lease expiration, or renewal.
//   - If an underlying Store failure prevents a state transition or cleanup update,
//     the Store error is joined with the root error and returned explicitly.
type LocalEngine struct {
	engineID uint64
	registry *workloads.Registry
	store    store.Store
	nextID   atomic.Uint64
	now      func() time.Time
}

// NewLocalEngine constructs a LocalEngine with the provided workload registry and state store.
func NewLocalEngine(registry *workloads.Registry, st store.Store) (*LocalEngine, error) {
	if registry == nil {
		return nil, fmt.Errorf("%w: workload registry must not be nil", ErrInvalidEngineConfig)
	}
	if st == nil {
		return nil, fmt.Errorf("%w: state store must not be nil", ErrInvalidEngineConfig)
	}
	return &LocalEngine{
		engineID: globalEngineSeq.Add(1),
		registry: registry,
		store:    st,
		now:      time.Now,
	}, nil
}

// NewDefaultLocalEngine constructs a LocalEngine with the default workload registry and a MemoryStore.
func NewDefaultLocalEngine() (*LocalEngine, error) {
	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		return nil, err
	}
	return NewLocalEngine(reg, store.NewMemoryStore())
}

// Store returns the underlying state store for inspection.
func (e *LocalEngine) Store() store.Store {
	return e.store
}

// RunJob executes a typed workload locally and sequentially from submission to final aggregation.
func (e *LocalEngine) RunJob(ctx context.Context, req RunJobRequest) (*domain.Job, []*domain.Task, error) {
	if e == nil || e.registry == nil || e.store == nil {
		return nil, nil, fmt.Errorf("%w: engine is not initialized", ErrInvalidEngineConfig)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if req.Input == nil {
		return nil, nil, fmt.Errorf("%w: workload input must not be nil", workloads.ErrInvalidWorkloadParams)
	}

	handler, err := e.registry.Lookup(req.Workload)
	if err != nil {
		return nil, nil, err
	}
	if req.Input.WorkloadID() != handler.ID() {
		return nil, nil, fmt.Errorf("%w: input workload %q does not match requested workload %q", workloads.ErrInvalidWorkloadParams, req.Input.WorkloadID(), req.Workload)
	}
	if err := handler.ValidateInput(req.Input); err != nil {
		return nil, nil, err
	}

	jobID := domain.JobID(fmt.Sprintf("job-%d-%06d", e.engineID, e.nextID.Add(1)))
	partitioned, err := handler.Partition(jobID, req.Input)
	if err != nil {
		return nil, nil, err
	}
	if len(partitioned) == 0 {
		return nil, nil, fmt.Errorf("%w: partitioning produced zero tasks", workloads.ErrInvalidWorkloadParams)
	}

	createdAt := e.now().UTC()
	taskIDs := make([]domain.TaskID, 0, len(partitioned))
	tasks := make([]*domain.Task, 0, len(partitioned))
	for _, pt := range partitioned {
		taskIDs = append(taskIDs, pt.ID)
		tasks = append(tasks, &domain.Task{
			ID:        pt.ID,
			JobID:     jobID,
			Ordinal:   pt.Ordinal,
			Workload:  handler.ID(),
			Input:     pt.Input,
			State:     domain.TaskStatePending,
			CreatedAt: createdAt,
		})
	}

	job := &domain.Job{
		ID:              jobID,
		Workload:        handler.ID(),
		WorkloadVersion: handler.Version(),
		Input:           req.Input,
		State:           domain.JobStatePending,
		TaskIDs:         taskIDs,
		CreatedAt:       createdAt,
	}

	if err := e.store.CreateJob(job, tasks); err != nil {
		return nil, nil, err
	}
	if err := e.store.TransitionJob(jobID, domain.JobStateRunning, nil); err != nil {
		return e.snapshot(jobID, err)
	}

	for i, pt := range partitioned {
		if ctxErr := ctx.Err(); ctxErr != nil {
			combined := e.handleCancellation(jobID, partitioned[i:], ctxErr)
			return e.snapshot(jobID, combined)
		}

		// Local-only execution claim; not a distributed worker lease.
		attemptID := domain.AttemptID(fmt.Sprintf("local-%s-attempt-1", pt.ID))
		if err := e.store.TransitionTask(pt.ID, domain.TaskStateLeased, attemptID, nil); err != nil {
			combined := e.failJob(jobID, domain.FailureCodeInternal, err)
			return e.snapshot(jobID, combined)
		}

		res, execErr := handler.Execute(ctx, pt.Input)
		if execErr != nil {
			if isCancellationError(execErr) {
				combined := e.handleCancellation(jobID, partitioned[i:], execErr)
				return e.snapshot(jobID, combined)
			}

			code := failureCodeForError(execErr)
			combined := e.failTaskAndJob(jobID, pt.ID, code, execErr)
			return e.snapshot(jobID, combined)
		}

		if valErr := handler.ValidateResult(pt.Input, res); valErr != nil {
			combined := e.failTaskAndJob(jobID, pt.ID, domain.FailureCodeExecutionError, valErr)
			return e.snapshot(jobID, combined)
		}

		if ctxErr := ctx.Err(); ctxErr != nil {
			combined := e.handleCancellation(jobID, partitioned[i:], ctxErr)
			return e.snapshot(jobID, combined)
		}

		if recErr := e.store.RecordTaskResult(pt.ID, res); recErr != nil {
			combined := e.failJob(jobID, domain.FailureCodeInternal, recErr)
			return e.snapshot(jobID, combined)
		}
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		combined := e.handleCancellation(jobID, nil, ctxErr)
		return e.snapshot(jobID, combined)
	}

	storedTasks, err := e.store.ListJobTasks(jobID)
	if err != nil {
		combined := e.failJob(jobID, domain.FailureCodeInternal, err)
		return e.snapshot(jobID, combined)
	}
	if len(storedTasks) != len(partitioned) {
		aggErr := fmt.Errorf("%w: expected %d tasks, found %d", store.ErrIncompleteJob, len(partitioned), len(storedTasks))
		combined := e.failJob(jobID, domain.FailureCodeInternal, aggErr)
		return e.snapshot(jobID, combined)
	}

	results := make([]domain.TaskResult, 0, len(storedTasks))
	for _, t := range storedTasks {
		if t.State != domain.TaskStateCompleted || t.Result == nil {
			aggErr := fmt.Errorf("%w: task %q is in state %s", store.ErrIncompleteJob, t.ID, t.State)
			combined := e.failJob(jobID, domain.FailureCodeInternal, aggErr)
			return e.snapshot(jobID, combined)
		}
		results = append(results, t.Result)
	}

	jobResult, err := handler.Aggregate(results)
	if err != nil {
		combined := e.failJob(jobID, domain.FailureCodeInternal, err)
		return e.snapshot(jobID, combined)
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		combined := e.handleCancellation(jobID, nil, ctxErr)
		return e.snapshot(jobID, combined)
	}

	if err := e.store.FinalizeJob(jobID, jobResult); err != nil {
		combined := e.failJob(jobID, domain.FailureCodeInternal, err)
		return e.snapshot(jobID, combined)
	}

	return e.snapshot(jobID, nil)
}

func (e *LocalEngine) failTaskAndJob(jobID domain.JobID, taskID domain.TaskID, code domain.FailureCode, cause error) error {
	failure := &domain.Failure{
		Code:    code,
		Message: cause.Error(),
	}
	errs := []error{cause}
	if err := e.store.RecordTaskFailure(taskID, failure); err != nil {
		errs = append(errs, fmt.Errorf("record task failure: %w", err))
	}
	if err := e.store.TransitionJob(jobID, domain.JobStateFailed, failure); err != nil {
		errs = append(errs, fmt.Errorf("transition job to failed: %w", err))
	}
	return errors.Join(errs...)
}

func (e *LocalEngine) failJob(jobID domain.JobID, code domain.FailureCode, cause error) error {
	failure := &domain.Failure{
		Code:    code,
		Message: cause.Error(),
	}
	if err := e.store.TransitionJob(jobID, domain.JobStateFailed, failure); err != nil {
		return errors.Join(cause, fmt.Errorf("transition job to failed: %w", err))
	}
	return cause
}

func (e *LocalEngine) handleCancellation(jobID domain.JobID, remaining []workloads.PartitionedTask, cause error) error {
	code := failureCodeForError(cause)
	failure := &domain.Failure{
		Code:    code,
		Message: cause.Error(),
	}
	errs := []error{cause}

	targetTaskState := domain.TaskStateCancelled
	targetJobState := domain.JobStateCancelled
	if errors.Is(cause, context.DeadlineExceeded) {
		targetTaskState = domain.TaskStateFailed
		targetJobState = domain.JobStateFailed
	}

	for _, pt := range remaining {
		if err := e.store.TransitionTask(pt.ID, targetTaskState, "", failure); err != nil {
			errs = append(errs, fmt.Errorf("transition task %s to %s: %w", pt.ID, targetTaskState, err))
		}
	}
	if err := e.store.TransitionJob(jobID, targetJobState, failure); err != nil {
		errs = append(errs, fmt.Errorf("transition job to %s: %w", targetJobState, err))
	}
	return errors.Join(errs...)
}

func (e *LocalEngine) snapshot(jobID domain.JobID, runErr error) (*domain.Job, []*domain.Task, error) {
	job, jobErr := e.store.GetJob(jobID)
	tasks, tasksErr := e.store.ListJobTasks(jobID)
	if runErr != nil {
		return job, tasks, runErr
	}
	if jobErr != nil || tasksErr != nil {
		return job, tasks, errors.Join(jobErr, tasksErr)
	}
	return job, tasks, nil
}

func isCancellationError(err error) bool {
	return errors.Is(err, context.Canceled)
}

func failureCodeForError(err error) domain.FailureCode {
	switch {
	case errors.Is(err, context.Canceled):
		return domain.FailureCodeCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return domain.FailureCodeDeadlineExceeded
	default:
		return domain.FailureCodeExecutionError
	}
}
