package domain

// JobID uniquely identifies a job owned by the controller.
type JobID string

// TaskID uniquely identifies a partitioned task within a job.
type TaskID string

// AttemptID uniquely identifies a single execution attempt of a task.
type AttemptID string

// WorkerID uniquely identifies a worker process instance.
type WorkerID string

// SessionID uniquely identifies a registered worker session on the controller.
type SessionID string

// SlotID uniquely identifies an execution slot on a worker.
type SlotID string

// RequestID is a client-supplied idempotency key for job submission.
type RequestID string

// RegistrationID is a worker-supplied idempotency key for a registration attempt.
type RegistrationID string

// ClaimID is a worker-supplied idempotency key for task claiming.
type ClaimID string

// WorkloadID identifies a registered, typed workload handler and version.
type WorkloadID string

// PrincipalID identifies an authenticated client or worker principal (e.g., "client:alice").
type PrincipalID string

// JobState represents the authoritative lifecycle state of a job.
type JobState int

const (
	JobStateUnspecified JobState = iota
	JobStatePending
	JobStateRunning
	JobStateCompleted
	JobStateFailed
	JobStateCancelled
)

// String returns the human-readable name of the job state.
func (s JobState) String() string {
	switch s {
	case JobStateUnspecified:
		return "unspecified"
	case JobStatePending:
		return "pending"
	case JobStateRunning:
		return "running"
	case JobStateCompleted:
		return "completed"
	case JobStateFailed:
		return "failed"
	case JobStateCancelled:
		return "cancelled"
	default:
		return "unknown"
	}
}

// IsTerminal reports whether the job state is final and cannot transition further.
func (s JobState) IsTerminal() bool {
	return s == JobStateCompleted || s == JobStateFailed || s == JobStateCancelled
}

// TaskState represents the authoritative lifecycle state of a task.
type TaskState int

const (
	TaskStateUnspecified TaskState = iota
	TaskStatePending
	TaskStateLeased
	TaskStateCompleted
	TaskStateFailed
	TaskStateCancelled
)

// String returns the human-readable name of the task state.
func (s TaskState) String() string {
	switch s {
	case TaskStateUnspecified:
		return "unspecified"
	case TaskStatePending:
		return "pending"
	case TaskStateLeased:
		return "leased"
	case TaskStateCompleted:
		return "completed"
	case TaskStateFailed:
		return "failed"
	case TaskStateCancelled:
		return "cancelled"
	default:
		return "unknown"
	}
}

// IsTerminal reports whether the task state is final and cannot transition further.
func (s TaskState) IsTerminal() bool {
	return s == TaskStateCompleted || s == TaskStateFailed || s == TaskStateCancelled
}

// AttemptState represents the authoritative lifecycle state of a task execution attempt.
type AttemptState int

const (
	AttemptStateUnspecified AttemptState = iota
	AttemptStateActive
	AttemptStateCompleted
	AttemptStateFailed
	AttemptStateExpired
	AttemptStateRevoked
)

// String returns the human-readable name of the attempt state.
func (s AttemptState) String() string {
	switch s {
	case AttemptStateUnspecified:
		return "unspecified"
	case AttemptStateActive:
		return "active"
	case AttemptStateCompleted:
		return "completed"
	case AttemptStateFailed:
		return "failed"
	case AttemptStateExpired:
		return "expired"
	case AttemptStateRevoked:
		return "revoked"
	default:
		return "unknown"
	}
}

// IsTerminal reports whether the attempt state is final and cannot regain authority.
func (s AttemptState) IsTerminal() bool {
	return s == AttemptStateCompleted ||
		s == AttemptStateFailed ||
		s == AttemptStateExpired ||
		s == AttemptStateRevoked
}

// SessionStatus represents the lifecycle status of a registered worker session.
type SessionStatus int

const (
	SessionStatusUnspecified SessionStatus = iota
	SessionStatusActive
	SessionStatusInactive
	SessionStatusRevoked
)

// String returns the human-readable name of the session status.
func (s SessionStatus) String() string {
	switch s {
	case SessionStatusUnspecified:
		return "unspecified"
	case SessionStatusActive:
		return "active"
	case SessionStatusInactive:
		return "inactive"
	case SessionStatusRevoked:
		return "revoked"
	default:
		return "unknown"
	}
}
