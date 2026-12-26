package domain

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidStateTransition is returned when an entity attempts a disallowed lifecycle transition.
var ErrInvalidStateTransition = errors.New("invalid state transition")

// FailureCode classifies typed task and job failures.
type FailureCode int

const (
	FailureCodeUnspecified FailureCode = iota
	FailureCodeInvalidInput
	FailureCodeExecutionError
	FailureCodeDeadlineExceeded
	FailureCodeLeaseExpired
	FailureCodeCancelled
	FailureCodeWorkerLost
	FailureCodeInternal
)

// String returns the human-readable name of the failure code.
func (c FailureCode) String() string {
	switch c {
	case FailureCodeUnspecified:
		return "unspecified"
	case FailureCodeInvalidInput:
		return "invalid_input"
	case FailureCodeExecutionError:
		return "execution_error"
	case FailureCodeDeadlineExceeded:
		return "deadline_exceeded"
	case FailureCodeLeaseExpired:
		return "lease_expired"
	case FailureCodeCancelled:
		return "cancelled"
	case FailureCodeWorkerLost:
		return "worker_lost"
	case FailureCodeInternal:
		return "internal"
	default:
		return "unknown"
	}
}

// Failure represents typed failure details for a task or job.
type Failure struct {
	Code      FailureCode
	Message   string
	Retryable bool
}

// Clone returns a copy of the failure value.
func (f *Failure) Clone() *Failure {
	if f == nil {
		return nil
	}
	cp := *f
	return &cp
}

// JobProgress summarizes task-level execution counts for a job.
type JobProgress struct {
	TotalTasks     int32
	PendingTasks   int32
	LeasedTasks    int32
	CompletedTasks int32
	FailedTasks    int32
	CancelledTasks int32
	RetryingTasks  int32
	TotalAttempts  int32
}

// WorkloadInput represents validated, typed input parameters for a job.
type WorkloadInput interface {
	WorkloadID() WorkloadID
	Clone() WorkloadInput
}

// TaskInput represents typed input parameters for a single partitioned task.
type TaskInput interface {
	WorkloadID() WorkloadID
	Clone() TaskInput
}

// TaskResult represents a typed execution output for a single task.
type TaskResult interface {
	WorkloadID() WorkloadID
	Equal(other TaskResult) bool
	Clone() TaskResult
}

// JobResult represents the final aggregated typed output of a completed job.
type JobResult interface {
	WorkloadID() WorkloadID
	Clone() JobResult
}

// Job represents an executable unit of work owned by the engine.
type Job struct {
	ID              JobID
	OwnerID         PrincipalID
	RequestID       RequestID
	Workload        WorkloadID
	WorkloadVersion string
	Input           WorkloadInput
	State           JobState
	TaskIDs         []TaskID
	Progress        JobProgress
	Result          JobResult
	Failure         *Failure
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CompletedAt     *time.Time
}

// Clone returns a defensive copy of the job.
func (j *Job) Clone() *Job {
	if j == nil {
		return nil
	}
	cp := *j
	if j.Input != nil {
		cp.Input = j.Input.Clone()
	}
	if j.TaskIDs != nil {
		cp.TaskIDs = make([]TaskID, len(j.TaskIDs))
		copy(cp.TaskIDs, j.TaskIDs)
	}
	if j.Result != nil {
		cp.Result = j.Result.Clone()
	}
	cp.Failure = j.Failure.Clone()
	if j.CompletedAt != nil {
		t := *j.CompletedAt
		cp.CompletedAt = &t
	}
	return &cp
}

// Task represents a single deterministic partition of a job.
type Task struct {
	ID               TaskID
	JobID            JobID
	Ordinal          int
	Workload         WorkloadID
	Input            TaskInput
	State            TaskState
	CurrentAttemptID AttemptID
	AttemptCount     int32
	AttemptHistory   []AttemptID
	RetryReadyAt     *time.Time
	LastFailure      *Failure
	Result           TaskResult
	Failure          *Failure
	CreatedAt        time.Time
	CompletedAt      *time.Time
}

// Clone returns a defensive copy of the task.
func (t *Task) Clone() *Task {
	if t == nil {
		return nil
	}
	cp := *t
	if t.Input != nil {
		cp.Input = t.Input.Clone()
	}
	if t.AttemptHistory != nil {
		cp.AttemptHistory = make([]AttemptID, len(t.AttemptHistory))
		copy(cp.AttemptHistory, t.AttemptHistory)
	}
	if t.RetryReadyAt != nil {
		ts := *t.RetryReadyAt
		cp.RetryReadyAt = &ts
	}
	cp.LastFailure = t.LastFailure.Clone()
	if t.Result != nil {
		cp.Result = t.Result.Clone()
	}
	cp.Failure = t.Failure.Clone()
	if t.CompletedAt != nil {
		ts := *t.CompletedAt
		cp.CompletedAt = &ts
	}
	return &cp
}

// CanTransitionJob reports whether transitioning a job from `from` to `to` is valid.
func CanTransitionJob(from, to JobState) bool {
	if from.IsTerminal() {
		return false
	}
	switch from {
	case JobStatePending:
		return to == JobStateRunning || to == JobStateFailed || to == JobStateCancelled
	case JobStateRunning:
		return to == JobStateCompleted || to == JobStateFailed || to == JobStateCancelled
	default:
		return false
	}
}

// ValidateJobTransition returns an error if transitioning a job from `from` to `to` is invalid.
func ValidateJobTransition(from, to JobState) error {
	if !CanTransitionJob(from, to) {
		return fmt.Errorf("%w: job cannot transition from %s to %s", ErrInvalidStateTransition, from, to)
	}
	return nil
}

// CanTransitionTask reports whether transitioning a task from `from` to `to` is valid.
func CanTransitionTask(from, to TaskState) bool {
	if from.IsTerminal() {
		return false
	}
	switch from {
	case TaskStatePending:
		return to == TaskStateLeased || to == TaskStateFailed || to == TaskStateCancelled
	case TaskStateLeased:
		return to == TaskStatePending || to == TaskStateCompleted || to == TaskStateFailed || to == TaskStateCancelled
	default:
		return false
	}
}

// ValidateTaskTransition returns an error if transitioning a task from `from` to `to` is invalid.
func ValidateTaskTransition(from, to TaskState) error {
	if !CanTransitionTask(from, to) {
		return fmt.Errorf("%w: task cannot transition from %s to %s", ErrInvalidStateTransition, from, to)
	}
	return nil
}

// CanTransitionAttempt reports whether transitioning an attempt from `from` to `to` is valid.
func CanTransitionAttempt(from, to AttemptState) bool {
	if from.IsTerminal() {
		return false
	}
	if from == AttemptStateActive {
		return to == AttemptStateCompleted ||
			to == AttemptStateFailed ||
			to == AttemptStateExpired ||
			to == AttemptStateRevoked
	}
	return false
}

// ValidateAttemptTransition returns an error if transitioning an attempt from `from` to `to` is invalid.
func ValidateAttemptTransition(from, to AttemptState) error {
	if !CanTransitionAttempt(from, to) {
		return fmt.Errorf("%w: attempt cannot transition from %s to %s", ErrInvalidStateTransition, from, to)
	}
	return nil
}

// Attempt represents an authoritative distributed execution attempt of a task.
type Attempt struct {
	ID              AttemptID
	JobID           JobID
	TaskID          TaskID
	AttemptNumber   int32
	PrincipalID     PrincipalID
	WorkerID        WorkerID
	SessionID       SessionID
	SlotID          SlotID
	ClaimID         ClaimID
	State           AttemptState
	LeaseExpiresAt  time.Time
	HardDeadline    time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CompletedAt     *time.Time
	Result          TaskResult
	Failure         *Failure
	ReportedFailure *Failure
}

// Clone returns a defensive copy of the attempt.
func (a *Attempt) Clone() *Attempt {
	if a == nil {
		return nil
	}
	cp := *a
	if a.Result != nil {
		cp.Result = a.Result.Clone()
	}
	cp.Failure = a.Failure.Clone()
	cp.ReportedFailure = a.ReportedFailure.Clone()
	if a.CompletedAt != nil {
		ts := *a.CompletedAt
		cp.CompletedAt = &ts
	}
	return &cp
}

// WorkerSession represents a controller-tracked worker registration and session state.
type WorkerSession struct {
	PrincipalID        PrincipalID
	WorkerID           WorkerID
	SessionID          SessionID
	SupportedWorkloads []WorkloadID
	TotalSlots         int32
	OccupiedSlots      int32
	Status             SessionStatus
	RegisteredAt       time.Time
	LastHeartbeatAt    time.Time
}

// Clone returns a defensive copy of the worker session.
func (w *WorkerSession) Clone() *WorkerSession {
	if w == nil {
		return nil
	}
	cp := *w
	if w.SupportedWorkloads != nil {
		cp.SupportedWorkloads = make([]WorkloadID, len(w.SupportedWorkloads))
		copy(cp.SupportedWorkloads, w.SupportedWorkloads)
	}
	return &cp
}

// AvailableSlots returns the number of unoccupied execution slots for this session.
func (w *WorkerSession) AvailableSlots() int32 {
	if w == nil || w.TotalSlots <= w.OccupiedSlots {
		return 0
	}
	return w.TotalSlots - w.OccupiedSlots
}
