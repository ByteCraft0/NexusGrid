// Package store provides job and task state persistence.
//
// Phase 01 provides an in-memory store implementation. All state held by
// MemoryStore is volatile and is lost when the hosting process exits.
package store

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

var (
	// ErrJobNotFound is returned when a requested job ID does not exist.
	ErrJobNotFound = errors.New("job not found")

	// ErrTaskNotFound is returned when a requested task ID does not exist.
	ErrTaskNotFound = errors.New("task not found")

	// ErrDuplicateJob is returned when creating a job whose ID already exists.
	ErrDuplicateJob = errors.New("duplicate job")

	// ErrDuplicateTask is returned when creating a task whose ID already exists or duplicates another in the batch.
	ErrDuplicateTask = errors.New("duplicate task")

	// ErrConflictingResult is returned when a completed task receives a different result than the accepted one.
	ErrConflictingResult = errors.New("conflicting task result")

	// ErrIncompleteJob is returned when attempting to finalize a job whose tasks are not all completed.
	ErrIncompleteJob = errors.New("job has incomplete tasks")

	// ErrInvalidStoreInput is returned when a store operation receives nil or malformed arguments.
	ErrInvalidStoreInput = errors.New("invalid store input")

	// ErrConflictingRequest is returned when a request_id is reused with different parameters.
	ErrConflictingRequest = errors.New("conflicting request_id")

	// ErrConflictingRegistration is returned when a registration_id is reused with different parameters.
	ErrConflictingRegistration = errors.New("conflicting registration_id")

	// ErrResourceLimitExceeded is returned when store capacity limits are reached.
	ErrResourceLimitExceeded = errors.New("store resource limit exceeded")

	// ErrWorkerNotFound is returned when a worker or session is not registered.
	ErrWorkerNotFound = errors.New("worker session not found")

	// ErrSessionInactive is returned when a worker session is inactive or expired.
	ErrSessionInactive = errors.New("worker session inactive")

	// ErrSessionActive is returned when a registration attempts to replace an active worker session.
	ErrSessionActive = errors.New("worker session already active")

	// ErrSlotOccupied is returned when a worker slot already owns an active attempt.
	ErrSlotOccupied = errors.New("execution slot occupied")

	// ErrNoAvailableSlots is returned when a worker session has no free execution slots.
	ErrNoAvailableSlots = errors.New("no available execution slots")

	// ErrConflictingClaim is returned when a claim_id is reused with different parameters.
	ErrConflictingClaim = errors.New("conflicting claim_id")

	// ErrClaimRevokedOrExpired is returned when replaying a claim for an expired or revoked attempt.
	ErrClaimRevokedOrExpired = errors.New("claim attempt is no longer active")

	// ErrAttemptNotFound is returned when an attempt ID does not exist.
	ErrAttemptNotFound = errors.New("attempt not found")

	// ErrAttemptNotActive is returned when an attempt is not active or ownership does not match.
	ErrAttemptNotActive = errors.New("attempt not active")

	// ErrJobNotActive is returned when a job is not in an active running state.
	ErrJobNotActive = errors.New("job not active")

	// ErrLeaseExpired is returned when an attempt lease has expired.
	ErrLeaseExpired = errors.New("task lease expired")

	// ErrAttemptDeadlineExceeded is returned when an attempt hard execution deadline has passed.
	ErrAttemptDeadlineExceeded = errors.New("attempt deadline exceeded")

	// ErrControllerFenced is returned when a controller instance lost exclusive store authority.
	ErrControllerFenced = errors.New("controller authority lost or fenced")

	// ErrDatabaseUnavailable is returned when the durable database backend is unreachable or failed.
	ErrDatabaseUnavailable = errors.New("database unavailable")

	// ErrCorruptStoreState is returned when persisted state violates required invariants on recovery.
	ErrCorruptStoreState = errors.New("corrupt store state")

	// ErrUnauthorized is returned when an authenticated principal attempts to access or mutate
	// a resource owned by another principal.
	ErrUnauthorized = errors.New("unauthorized principal")
)

// Store defines the narrow persistence contract required by the local execution engine.
type Store interface {
	CreateJob(job *domain.Job, tasks []*domain.Task) error
	GetJob(id domain.JobID) (*domain.Job, error)
	GetTask(id domain.TaskID) (*domain.Task, error)
	ListJobTasks(jobID domain.JobID) ([]*domain.Task, error)
	TransitionJob(id domain.JobID, to domain.JobState, failure *domain.Failure) error
	TransitionTask(id domain.TaskID, to domain.TaskState, attemptID domain.AttemptID, failure *domain.Failure) error
	RecordTaskResult(id domain.TaskID, result domain.TaskResult) error
	RecordTaskFailure(id domain.TaskID, failure *domain.Failure) error
	FinalizeJob(id domain.JobID, result domain.JobResult) error
}

// StoreLimits bounds volatile in-memory store capacity.
type StoreLimits struct {
	MaxJobs                int
	MaxTotalTasks          int
	MaxWorkers             int
	MaxSlotsPerWorker      int
	MaxRegistrationRecords int
	MaxAttemptHistory      int
	MaxClaimRecords        int
	RetryPolicy            config.RetryPolicy
}

type requestKey struct {
	ownerID   domain.PrincipalID
	requestID domain.RequestID
}

type requestRecord struct {
	jobID       domain.JobID
	fingerprint string
}

type workerKey struct {
	principalID domain.PrincipalID
	workerID    domain.WorkerID
}

type regKey struct {
	principalID    domain.PrincipalID
	registrationID domain.RegistrationID
}

type regRecord struct {
	principalID domain.PrincipalID
	workerID    domain.WorkerID
	sessionID   domain.SessionID
	workloads   []domain.WorkloadID
	slots       int32
}

type slotKey struct {
	sessionID domain.SessionID
	slotID    domain.SlotID
}

type claimRecord struct {
	principalID domain.PrincipalID
	workerID    domain.WorkerID
	sessionID   domain.SessionID
	slotID      domain.SlotID
	workloads   []domain.WorkloadID
	attemptID   domain.AttemptID
}

// MemoryStore is a thread-safe, in-memory implementation of Store and DistributedStore.
// All stored state is lost when the hosting process exits.
type MemoryStore struct {
	mu            sync.RWMutex
	jobs          map[domain.JobID]*domain.Job
	tasks         map[domain.TaskID]*domain.Task
	jobTasks      map[domain.JobID][]domain.TaskID
	jobOrder      []domain.JobID
	requestJobs   map[requestKey]requestRecord
	regRecords    map[regKey]regRecord
	regOrder      []regKey
	attempts      map[domain.AttemptID]*domain.Attempt
	claimAttempts map[domain.ClaimID]claimRecord
	workers       map[workerKey]*domain.WorkerSession
	sessions      map[domain.SessionID]workerKey
	slotAttempts  map[slotKey]domain.AttemptID
	seq           uint64
	limits        StoreLimits
	retryPolicy   config.RetryPolicy
	now           func() time.Time
}

// NewMemoryStore creates an empty, thread-safe in-memory store.
func NewMemoryStore() *MemoryStore {
	return NewMemoryStoreWithLimits(StoreLimits{})
}

// NewMemoryStoreWithLimits creates an empty, thread-safe in-memory store with capacity limits.
func NewMemoryStoreWithLimits(limits StoreLimits) *MemoryStore {
	policy := limits.RetryPolicy
	if policy.MaxAttempts == 0 {
		policy = config.DefaultRetryPolicy()
	}
	return &MemoryStore{
		jobs:          make(map[domain.JobID]*domain.Job),
		tasks:         make(map[domain.TaskID]*domain.Task),
		jobTasks:      make(map[domain.JobID][]domain.TaskID),
		requestJobs:   make(map[requestKey]requestRecord),
		regRecords:    make(map[regKey]regRecord),
		attempts:      make(map[domain.AttemptID]*domain.Attempt),
		claimAttempts: make(map[domain.ClaimID]claimRecord),
		workers:       make(map[workerKey]*domain.WorkerSession),
		sessions:      make(map[domain.SessionID]workerKey),
		slotAttempts:  make(map[slotKey]domain.AttemptID),
		limits:        limits,
		retryPolicy:   policy,
		now:           time.Now,
	}
}

// SetRetryPolicy updates the store's retry policy after validation.
func (s *MemoryStore) SetRetryPolicy(policy config.RetryPolicy) error {
	if err := policy.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidStoreInput, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if policy.MaxAttempts > s.retryPolicy.MaxAttempts {
		reserved := s.reservedRecoveryObligationsLocked(policy.MaxAttempts)
		if maxAtt := s.maxAttemptHistoryLockedForPolicy(policy); maxAtt > 0 && safeAddInt(len(s.attempts), reserved) > maxAtt {
			return fmt.Errorf("%w: increasing max_attempts to %d exceeds attempt history capacity (%d)", ErrResourceLimitExceeded, policy.MaxAttempts, maxAtt)
		}
		if maxClaims := s.maxClaimRecordsLockedForPolicy(policy); maxClaims > 0 && safeAddInt(len(s.claimAttempts), reserved) > maxClaims {
			return fmt.Errorf("%w: increasing max_attempts to %d exceeds claim replay capacity (%d)", ErrResourceLimitExceeded, policy.MaxAttempts, maxClaims)
		}
	}
	s.retryPolicy = policy
	return nil
}

func safeAddInt(a, b int) int {
	if a <= 0 {
		return b
	}
	if b <= 0 {
		return a
	}
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

func safeMulInt(a, b int) int {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt/b {
		return math.MaxInt
	}
	return a * b
}

func (s *MemoryStore) maxAttemptHistoryLocked() int {
	return s.maxAttemptHistoryLockedForPolicy(s.retryPolicy)
}

func (s *MemoryStore) maxAttemptHistoryLockedForPolicy(policy config.RetryPolicy) int {
	if s.limits.MaxAttemptHistory > 0 {
		return s.limits.MaxAttemptHistory
	}
	baseTasks := s.limits.MaxTotalTasks
	if baseTasks <= 0 {
		baseTasks = config.DefaultMaxTotalTasks
	}
	attemptsPerTask := policy.MaxAttempts
	if attemptsPerTask <= 0 {
		attemptsPerTask = config.DefaultMaxAttempts
	}
	return safeMulInt(baseTasks, attemptsPerTask)
}

func (s *MemoryStore) maxClaimRecordsLocked() int {
	return s.maxClaimRecordsLockedForPolicy(s.retryPolicy)
}

func (s *MemoryStore) maxClaimRecordsLockedForPolicy(policy config.RetryPolicy) int {
	if s.limits.MaxClaimRecords > 0 {
		return s.limits.MaxClaimRecords
	}
	return s.maxAttemptHistoryLockedForPolicy(policy)
}

func (s *MemoryStore) reservedRecoveryObligationsLocked(maxAttempts int) int {
	if maxAttempts <= 0 {
		return 0
	}
	reserved := 0
	for jid, j := range s.jobs {
		if j == nil || j.State.IsTerminal() {
			continue
		}
		for _, tid := range s.jobTasks[jid] {
			t := s.tasks[tid]
			if t == nil || t.State.IsTerminal() {
				continue
			}
			rem := maxAttempts - int(t.AttemptCount)
			if rem > 0 {
				reserved = safeAddInt(reserved, rem)
			}
		}
	}
	return reserved
}

// SetClock overrides the store clock for deterministic testing.
func (s *MemoryStore) SetClock(now func() time.Time) {
	if now == nil {
		return
	}
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
}

// CreateJob atomically persists a job and all of its tasks.
// If any validation or uniqueness check fails, no partial state is written.
func (s *MemoryStore) CreateJob(job *domain.Job, tasks []*domain.Task) error {
	if job == nil || job.ID == "" {
		return fmt.Errorf("%w: job and job ID must not be empty", ErrInvalidStoreInput)
	}
	if len(tasks) == 0 {
		return fmt.Errorf("%w: job %q must have at least one task", ErrInvalidStoreInput, job.ID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.createJobLocked(job, tasks)
}

func (s *MemoryStore) createJobLocked(job *domain.Job, tasks []*domain.Task) error {
	if _, exists := s.jobs[job.ID]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateJob, job.ID)
	}

	seenTaskIDs := make(map[domain.TaskID]struct{}, len(tasks))
	taskIDs := make([]domain.TaskID, 0, len(tasks))
	clonedTasks := make([]*domain.Task, 0, len(tasks))
	now := s.now().UTC()

	for _, t := range tasks {
		if t == nil || t.ID == "" {
			return fmt.Errorf("%w: task and task ID must not be empty", ErrInvalidStoreInput)
		}
		if t.JobID != job.ID {
			return fmt.Errorf("%w: task %q job ID %q does not match %q", ErrInvalidStoreInput, t.ID, t.JobID, job.ID)
		}
		if _, dup := seenTaskIDs[t.ID]; dup {
			return fmt.Errorf("%w: %q", ErrDuplicateTask, t.ID)
		}
		if _, exists := s.tasks[t.ID]; exists {
			return fmt.Errorf("%w: %q", ErrDuplicateTask, t.ID)
		}
		seenTaskIDs[t.ID] = struct{}{}
		taskIDs = append(taskIDs, t.ID)

		cp := t.Clone()
		if cp.CreatedAt.IsZero() {
			cp.CreatedAt = now
		}
		if cp.State == domain.TaskStateUnspecified {
			cp.State = domain.TaskStatePending
		}
		clonedTasks = append(clonedTasks, cp)
	}

	jobCopy := job.Clone()
	if jobCopy.CreatedAt.IsZero() {
		jobCopy.CreatedAt = now
	}
	if jobCopy.UpdatedAt.IsZero() {
		jobCopy.UpdatedAt = jobCopy.CreatedAt
	}
	if jobCopy.State == domain.JobStateUnspecified {
		jobCopy.State = domain.JobStatePending
	}
	jobCopy.TaskIDs = taskIDs
	jobCopy.Progress = computeProgress(clonedTasks)

	s.jobs[jobCopy.ID] = jobCopy
	s.jobTasks[jobCopy.ID] = append([]domain.TaskID(nil), taskIDs...)
	s.jobOrder = append(s.jobOrder, jobCopy.ID)
	for _, t := range clonedTasks {
		s.tasks[t.ID] = t
	}

	return nil
}

// GetJob returns a defensive copy of the job with the given ID.
func (s *MemoryStore) GetJob(id domain.JobID) (*domain.Job, error) {
	s.mu.RLock()
	job, ok := s.jobs[id]
	if !ok {
		s.mu.RUnlock()
		return nil, fmt.Errorf("%w: %q", ErrJobNotFound, id)
	}
	cp := job.Clone()
	s.mu.RUnlock()
	return cp, nil
}

// GetTask returns a defensive copy of the task with the given ID.
func (s *MemoryStore) GetTask(id domain.TaskID) (*domain.Task, error) {
	s.mu.RLock()
	task, ok := s.tasks[id]
	if !ok {
		s.mu.RUnlock()
		return nil, fmt.Errorf("%w: %q", ErrTaskNotFound, id)
	}
	cp := task.Clone()
	s.mu.RUnlock()
	return cp, nil
}

// ListJobTasks returns defensive copies of all tasks belonging to jobID, ordered by Ordinal.
func (s *MemoryStore) ListJobTasks(jobID domain.JobID) ([]*domain.Task, error) {
	s.mu.RLock()
	ids, ok := s.jobTasks[jobID]
	if !ok {
		s.mu.RUnlock()
		return nil, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}

	out := make([]*domain.Task, 0, len(ids))
	for _, id := range ids {
		if t, exists := s.tasks[id]; exists {
			out = append(out, t.Clone())
		}
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].Ordinal == out[j].Ordinal {
			return out[i].ID < out[j].ID
		}
		return out[i].Ordinal < out[j].Ordinal
	})
	return out, nil
}

// TransitionJob moves a job to a new lifecycle state after validating the transition.
func (s *MemoryStore) TransitionJob(id domain.JobID, to domain.JobState, failure *domain.Failure) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrJobNotFound, id)
	}
	if err := domain.ValidateJobTransition(job.State, to); err != nil {
		return err
	}
	if (to == domain.JobStateFailed || to == domain.JobStateCancelled) && failure != nil {
		job.Failure = failure.Clone()
	}
	if to.IsTerminal() {
		now := s.now().UTC()
		job.CompletedAt = &now
	}
	job.State = to
	return nil
}

// TransitionTask moves a task to a new lifecycle state after validating the transition.
func (s *MemoryStore) TransitionTask(id domain.TaskID, to domain.TaskState, attemptID domain.AttemptID, failure *domain.Failure) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrTaskNotFound, id)
	}
	if task.State == domain.TaskStateLeased && to == domain.TaskStatePending {
		return fmt.Errorf("%w: %s -> %s is only permitted through authoritative recovery", domain.ErrInvalidStateTransition, task.State, to)
	}
	if task.State == domain.TaskStateLeased && task.CurrentAttemptID != "" {
		if att, exists := s.attempts[task.CurrentAttemptID]; exists && att.State == domain.AttemptStateActive {
			return fmt.Errorf("%w: cannot bypass active attempt %q via generic TransitionTask", ErrAttemptNotActive, task.CurrentAttemptID)
		}
	}
	if err := domain.ValidateTaskTransition(task.State, to); err != nil {
		return err
	}
	if attemptID != "" {
		task.CurrentAttemptID = attemptID
	}
	if (to == domain.TaskStateFailed || to == domain.TaskStateCancelled) && failure != nil {
		task.Failure = failure.Clone()
	}
	if to.IsTerminal() {
		now := s.now().UTC()
		task.CompletedAt = &now
	}
	task.State = to
	s.refreshJobProgressLocked(task.JobID)
	return nil
}

// RecordTaskResult stores an accepted task result and marks the task completed.
// Replaying an identical result on an already-completed task is a harmless no-op.
// Replaying a different result returns ErrConflictingResult.
func (s *MemoryStore) RecordTaskResult(id domain.TaskID, result domain.TaskResult) error {
	if result == nil {
		return fmt.Errorf("%w: task result must not be nil", ErrInvalidStoreInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrTaskNotFound, id)
	}
	if task.Workload != "" && result.WorkloadID() != task.Workload {
		return fmt.Errorf("%w: result workload %q does not match task workload %q", ErrInvalidStoreInput, result.WorkloadID(), task.Workload)
	}

	if task.State == domain.TaskStateCompleted {
		if task.Result != nil && task.Result.Equal(result) {
			return nil
		}
		return fmt.Errorf("%w: task %q already completed with a different result", ErrConflictingResult, id)
	}

	if err := domain.ValidateTaskTransition(task.State, domain.TaskStateCompleted); err != nil {
		return err
	}

	now := s.now().UTC()
	task.State = domain.TaskStateCompleted
	task.Result = result.Clone()
	task.Failure = nil
	task.CompletedAt = &now
	s.refreshJobProgressLocked(task.JobID)
	return nil
}

// RecordTaskFailure records a task failure and marks the task failed.
func (s *MemoryStore) RecordTaskFailure(id domain.TaskID, failure *domain.Failure) error {
	if failure == nil {
		return fmt.Errorf("%w: failure must not be nil", ErrInvalidStoreInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrTaskNotFound, id)
	}
	if err := domain.ValidateTaskTransition(task.State, domain.TaskStateFailed); err != nil {
		return err
	}

	now := s.now().UTC()
	task.State = domain.TaskStateFailed
	task.Failure = failure.Clone()
	task.Result = nil
	task.CompletedAt = &now
	s.refreshJobProgressLocked(task.JobID)
	return nil
}

// FinalizeJob marks a running job as completed with its aggregated result,
// provided every task in the job has completed with an accepted result.
func (s *MemoryStore) FinalizeJob(id domain.JobID, result domain.JobResult) error {
	if result == nil {
		return fmt.Errorf("%w: job result must not be nil", ErrInvalidStoreInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrJobNotFound, id)
	}
	if job.Workload != "" && result.WorkloadID() != job.Workload {
		return fmt.Errorf("%w: result workload %q does not match job workload %q", ErrInvalidStoreInput, result.WorkloadID(), job.Workload)
	}
	if err := domain.ValidateJobTransition(job.State, domain.JobStateCompleted); err != nil {
		return err
	}

	taskIDs := s.jobTasks[id]
	if len(taskIDs) == 0 {
		return fmt.Errorf("%w: job %q has no tasks", ErrIncompleteJob, id)
	}
	for _, tid := range taskIDs {
		t, exists := s.tasks[tid]
		if !exists || t.State != domain.TaskStateCompleted || t.Result == nil {
			return fmt.Errorf("%w: task %q is not completed with a result", ErrIncompleteJob, tid)
		}
	}

	now := s.now().UTC()
	job.State = domain.JobStateCompleted
	job.Result = result.Clone()
	job.Failure = nil
	job.CompletedAt = &now
	s.refreshJobProgressLocked(id)
	return nil
}

func (s *MemoryStore) refreshJobProgressLocked(jobID domain.JobID) {
	job, ok := s.jobs[jobID]
	if !ok {
		return
	}
	taskIDs := s.jobTasks[jobID]
	var p domain.JobProgress
	for _, tid := range taskIDs {
		t, exists := s.tasks[tid]
		if !exists {
			continue
		}
		p.TotalTasks++
		p.TotalAttempts += t.AttemptCount
		switch t.State {
		case domain.TaskStatePending:
			p.PendingTasks++
			if t.AttemptCount > 0 {
				p.RetryingTasks++
			}
		case domain.TaskStateLeased:
			p.LeasedTasks++
		case domain.TaskStateCompleted:
			p.CompletedTasks++
		case domain.TaskStateFailed:
			p.FailedTasks++
		case domain.TaskStateCancelled:
			p.CancelledTasks++
		}
	}
	job.Progress = p
}

func computeProgress(tasks []*domain.Task) domain.JobProgress {
	var p domain.JobProgress
	p.TotalTasks = int32(len(tasks))
	for _, t := range tasks {
		p.TotalAttempts += t.AttemptCount
		switch t.State {
		case domain.TaskStatePending:
			p.PendingTasks++
			if t.AttemptCount > 0 {
				p.RetryingTasks++
			}
		case domain.TaskStateLeased:
			p.LeasedTasks++
		case domain.TaskStateCompleted:
			p.CompletedTasks++
		case domain.TaskStateFailed:
			p.FailedTasks++
		case domain.TaskStateCancelled:
			p.CancelledTasks++
		}
	}
	return p
}
