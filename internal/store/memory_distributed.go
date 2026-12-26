package store

import (
	"fmt"
	"sort"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

// SubmitJobParams defines inputs for atomic idempotent job creation.
type SubmitJobParams struct {
	OwnerID     domain.PrincipalID
	RequestID   domain.RequestID
	Fingerprint string
	Job         *domain.Job
	Tasks       []*domain.Task
}

const defaultWorkerPrincipalID = domain.PrincipalID("loopback:worker")

func normalizeWorkerPrincipal(p domain.PrincipalID) domain.PrincipalID {
	if p == "" {
		return defaultWorkerPrincipalID
	}
	return p
}

// RegisterWorkerParams defines inputs for registering or refreshing a worker session.
type RegisterWorkerParams struct {
	PrincipalID        domain.PrincipalID
	WorkerID           domain.WorkerID
	RegistrationID     domain.RegistrationID
	SupportedWorkloads []domain.WorkloadID
	TotalSlots         int32
}

// ClaimTaskParams defines inputs for atomically claiming a compatible pending task.
type ClaimTaskParams struct {
	PrincipalID        domain.PrincipalID
	WorkerID           domain.WorkerID
	SessionID          domain.SessionID
	SlotID             domain.SlotID
	ClaimID            domain.ClaimID
	SupportedWorkloads []domain.WorkloadID
	LeaseDuration      time.Duration
	AttemptDeadline    time.Duration
	SessionTimeout     time.Duration
}

// ClaimTaskOutcome represents the atomic result of a ClaimTask operation.
type ClaimTaskOutcome struct {
	Attempt      *domain.Attempt
	Task         *domain.Task
	NoWork       bool
	Deduplicated bool
}

// JobOutcomeTransition describes a job's actual transition into a terminal state.
type JobOutcomeTransition string

const (
	JobOutcomeNone      JobOutcomeTransition = ""
	JobOutcomeCompleted JobOutcomeTransition = "completed"
	JobOutcomeFailed    JobOutcomeTransition = "failed"
	JobOutcomeCancelled JobOutcomeTransition = "cancelled"
)

// ReportResultParams defines inputs for atomically validating and recording an attempt outcome.
type ReportResultParams struct {
	PrincipalID    domain.PrincipalID
	WorkerID       domain.WorkerID
	SessionID      domain.SessionID
	TaskID         domain.TaskID
	AttemptID      domain.AttemptID
	Result         domain.TaskResult
	Failure        *domain.Failure
	ValidateResult func(input domain.TaskInput, result domain.TaskResult) error
	Aggregate      func(results []domain.TaskResult) (domain.JobResult, error)
}

// DistributedStore extends Store with atomic Phase 02 controller operations.
type DistributedStore interface {
	Store
	ManagementStore
	SubmitJob(params SubmitJobParams) (*domain.Job, bool, error)
	CancelJob(jobID domain.JobID, reason string) (*domain.Job, error)
	GetJobForOwner(jobID domain.JobID, ownerID domain.PrincipalID) (*domain.Job, error)
	GetJobDetailsPageForOwner(jobID domain.JobID, ownerID domain.PrincipalID, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error)
	CancelJobForOwner(jobID domain.JobID, ownerID domain.PrincipalID, reason string) (*domain.Job, error)
	RegisterWorker(params RegisterWorkerParams) (*domain.WorkerSession, bool, error)
	GetWorkerSession(workerID domain.WorkerID) (*domain.WorkerSession, error)
	GetWorkerSessionForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID) (*domain.WorkerSession, error)
	Heartbeat(workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration) (time.Time, error)
	HeartbeatForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration) (time.Time, error)
	ClaimTask(params ClaimTaskParams) (*ClaimTaskOutcome, error)
	RenewLease(workerID domain.WorkerID, sessionID domain.SessionID, taskID domain.TaskID, attemptID domain.AttemptID, leaseDuration, sessionTimeout time.Duration) (*domain.Attempt, error)
	RenewLeaseForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, taskID domain.TaskID, attemptID domain.AttemptID, leaseDuration, sessionTimeout time.Duration) (*domain.Attempt, error)
	ReportResult(params ReportResultParams) (bool, error)
	GetAttempt(attemptID domain.AttemptID) (*domain.Attempt, error)
	GetJobDetails(jobID domain.JobID) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, error)
	GetJobDetailsPage(jobID domain.JobID, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error)
	ExpireLeasesAndSessions(sessionTimeout time.Duration) (int, int)
}

// SubmitJob atomically creates a new job or deduplicates an identical request_id replay.
func (s *MemoryStore) SubmitJob(params SubmitJobParams) (*domain.Job, bool, error) {
	if params.RequestID == "" || params.Fingerprint == "" || params.Job == nil || params.Job.ID == "" {
		return nil, false, fmt.Errorf("%w: request_id, fingerprint, and job must not be empty", ErrInvalidStoreInput)
	}
	if len(params.Tasks) == 0 {
		return nil, false, fmt.Errorf("%w: job %q must have at least one task", ErrInvalidStoreInput, params.Job.ID)
	}

	ownerID := params.OwnerID
	if ownerID == "" {
		ownerID = params.Job.OwnerID
	}
	if ownerID == "" {
		ownerID = "loopback:client"
	}
	reqKey := requestKey{ownerID: ownerID, requestID: params.RequestID}

	s.mu.Lock()
	defer s.mu.Unlock()

	if rec, exists := s.requestJobs[reqKey]; exists {
		if rec.fingerprint != params.Fingerprint {
			return nil, false, fmt.Errorf("%w: request_id %q reused with conflicting parameters", ErrConflictingRequest, params.RequestID)
		}
		existing := s.jobs[rec.jobID]
		return existing.Clone(), true, nil
	}

	if s.limits.MaxJobs > 0 && len(s.jobs) >= s.limits.MaxJobs {
		return nil, false, fmt.Errorf("%w: maximum jobs (%d) reached", ErrResourceLimitExceeded, s.limits.MaxJobs)
	}
	if s.limits.MaxTotalTasks > 0 && len(s.tasks)+len(params.Tasks) > s.limits.MaxTotalTasks {
		return nil, false, fmt.Errorf("%w: maximum total tasks (%d) exceeded", ErrResourceLimitExceeded, s.limits.MaxTotalTasks)
	}

	// Reserve remaining permitted attempts for every already-admitted nonterminal task
	// (both pending and active/leased) plus full retry budget for newly admitted tasks,
	// so new submissions cannot starve recovery of admitted work.
	reserved := s.reservedRecoveryObligationsLocked(s.retryPolicy.MaxAttempts)
	newObligation := safeMulInt(len(params.Tasks), s.retryPolicy.MaxAttempts)
	if maxAtt := s.maxAttemptHistoryLocked(); maxAtt > 0 && safeAddInt(len(s.attempts), safeAddInt(reserved, newObligation)) > maxAtt {
		return nil, false, fmt.Errorf("%w: insufficient attempt history capacity (%d) for admitted and new work", ErrResourceLimitExceeded, maxAtt)
	}
	if maxClaims := s.maxClaimRecordsLocked(); maxClaims > 0 && safeAddInt(len(s.claimAttempts), safeAddInt(reserved, newObligation)) > maxClaims {
		return nil, false, fmt.Errorf("%w: insufficient claim replay capacity (%d) for admitted and new work", ErrResourceLimitExceeded, maxClaims)
	}

	jobCopy := params.Job.Clone()
	jobCopy.OwnerID = ownerID
	jobCopy.RequestID = params.RequestID
	if err := s.createJobLocked(jobCopy, params.Tasks); err != nil {
		return nil, false, err
	}

	s.requestJobs[reqKey] = requestRecord{
		jobID:       jobCopy.ID,
		fingerprint: params.Fingerprint,
	}
	return s.jobs[jobCopy.ID].Clone(), false, nil
}

// GetJobForOwner returns a copy of the job only if owned by ownerID.
// Non-owned jobs return ErrJobNotFound to avoid job ID enumeration.
func (s *MemoryStore) GetJobForOwner(jobID domain.JobID, ownerID domain.PrincipalID) (*domain.Job, error) {
	if jobID == "" {
		return nil, fmt.Errorf("%w: job_id must not be empty", ErrInvalidStoreInput)
	}
	if ownerID == "" {
		return nil, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	job, ok := s.jobs[jobID]
	if !ok || job.OwnerID != ownerID {
		return nil, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}
	return job.Clone(), nil
}

// CancelJobForOwner atomically cancels a job only if owned by ownerID.
func (s *MemoryStore) CancelJobForOwner(jobID domain.JobID, ownerID domain.PrincipalID, reason string) (*domain.Job, error) {
	job, _, err := s.CancelJobForOwnerWithOutcome(jobID, ownerID, reason)
	return job, err
}

// CancelJobForOwnerWithOutcome atomically cancels a job only if owned by ownerID and reports
// whether this call actually transitioned the job into the cancelled state.
func (s *MemoryStore) CancelJobForOwnerWithOutcome(jobID domain.JobID, ownerID domain.PrincipalID, reason string) (*domain.Job, bool, error) {
	if jobID == "" {
		return nil, false, fmt.Errorf("%w: job_id must not be empty", ErrInvalidStoreInput)
	}
	if ownerID == "" {
		return nil, false, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[jobID]
	if !ok || job.OwnerID != ownerID {
		return nil, false, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}
	return s.cancelJobLockedWithOutcome(job, reason)
}

// CancelJob atomically cancels a job, prevents new task claims, and revokes unfinished attempts.
func (s *MemoryStore) CancelJob(jobID domain.JobID, reason string) (*domain.Job, error) {
	if jobID == "" {
		return nil, fmt.Errorf("%w: job_id must not be empty", ErrInvalidStoreInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[jobID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}
	jobCopy, _, err := s.cancelJobLockedWithOutcome(job, reason)
	return jobCopy, err
}

func (s *MemoryStore) cancelJobLockedWithOutcome(job *domain.Job, reason string) (*domain.Job, bool, error) {
	jobID := job.ID
	if job.State == domain.JobStateCancelled {
		return job.Clone(), false, nil
	}
	if err := domain.ValidateJobTransition(job.State, domain.JobStateCancelled); err != nil {
		return nil, false, err
	}

	if reason == "" {
		reason = "cancelled by client"
	}
	now := s.now().UTC()
	failure := &domain.Failure{
		Code:    domain.FailureCodeCancelled,
		Message: reason,
	}

	for _, tid := range s.jobTasks[jobID] {
		t := s.tasks[tid]
		if t == nil {
			continue
		}
		if t.State == domain.TaskStateLeased && t.CurrentAttemptID != "" {
			s.revokeAttemptLocked(t.CurrentAttemptID, now, failure)
		}
		if !t.State.IsTerminal() {
			t.State = domain.TaskStateCancelled
			t.RetryReadyAt = nil
			t.Failure = failure.Clone()
			t.CompletedAt = &now
		}
	}

	job.State = domain.JobStateCancelled
	job.Failure = failure
	job.UpdatedAt = now
	job.CompletedAt = &now
	s.refreshJobProgressLocked(jobID)
	return job.Clone(), true, nil
}

// RegisterWorker registers a worker session atomically, deduplicating identical registration_id replays.
//
// Bounded replay eviction safety policy:
//   - Retained registration_id replays with matching parameters return the active session (deduplicated=true)
//     or ErrSessionInactive if that session is no longer active.
//   - Unrecognized registration_ids (including old IDs evicted from the bounded replay table) are rejected
//     with ErrSessionActive if the worker currently has an active session, preventing delayed retries from
//     unintentionally replacing a newer active session or revoking its valid task ownership.
//   - A new session for an existing worker_id can only be established once its prior session is inactive.
func (s *MemoryStore) RegisterWorker(params RegisterWorkerParams) (*domain.WorkerSession, bool, error) {
	if params.WorkerID == "" {
		return nil, false, fmt.Errorf("%w: worker_id must not be empty", ErrInvalidStoreInput)
	}
	if params.TotalSlots <= 0 {
		return nil, false, fmt.Errorf("%w: available_slots must be > 0", ErrInvalidStoreInput)
	}
	if len(params.SupportedWorkloads) == 0 {
		return nil, false, fmt.Errorf("%w: supported_workloads must not be empty", ErrInvalidStoreInput)
	}

	principalID := normalizeWorkerPrincipal(params.PrincipalID)
	wKey := workerKey{principalID: principalID, workerID: params.WorkerID}
	workloadsCopy := normalizeWorkloads(params.SupportedWorkloads)

	s.mu.Lock()
	defer s.mu.Unlock()

	if params.RegistrationID != "" {
		rk := regKey{principalID: principalID, registrationID: params.RegistrationID}
		if rec, exists := s.regRecords[rk]; exists {
			if rec.principalID != principalID ||
				rec.workerID != params.WorkerID ||
				rec.slots != params.TotalSlots ||
				!equalWorkloads(rec.workloads, workloadsCopy) {
				return nil, false, fmt.Errorf("%w: registration_id %q reused with conflicting parameters", ErrConflictingRegistration, params.RegistrationID)
			}
			if cur, ok := s.workers[wKey]; ok && cur.SessionID == rec.sessionID && cur.Status == domain.SessionStatusActive {
				return cur.Clone(), true, nil
			}
			return nil, false, fmt.Errorf("%w: registration_id %q refers to an inactive or replaced session", ErrSessionInactive, params.RegistrationID)
		}
	}

	if s.limits.MaxSlotsPerWorker > 0 && params.TotalSlots > int32(s.limits.MaxSlotsPerWorker) {
		return nil, false, fmt.Errorf("%w: available_slots (%d) exceeds maximum (%d)", ErrResourceLimitExceeded, params.TotalSlots, s.limits.MaxSlotsPerWorker)
	}

	existing, exists := s.workers[wKey]
	if exists && existing.Status == domain.SessionStatusActive {
		return nil, false, fmt.Errorf("%w: worker %q already has active session %q", ErrSessionActive, params.WorkerID, existing.SessionID)
	}
	if !exists && s.limits.MaxWorkers > 0 && len(s.workers) >= s.limits.MaxWorkers {
		return nil, false, fmt.Errorf("%w: maximum registered workers (%d) reached", ErrResourceLimitExceeded, s.limits.MaxWorkers)
	}
	if params.RegistrationID != "" {
		s.pruneInactiveRegRecordsLocked()
		if maxRecs := s.maxRegistrationRecords(); len(s.regRecords) >= maxRecs {
			return nil, false, fmt.Errorf("%w: registration replay capacity (%d) reached by active sessions", ErrResourceLimitExceeded, maxRecs)
		}
	}

	now := s.now().UTC()
	if exists {
		// Clean up any residual mappings from the prior inactive session.
		oldSessionID := existing.SessionID
		delete(s.sessions, oldSessionID)
		for sk, attID := range s.slotAttempts {
			if sk.sessionID == oldSessionID {
				if att := s.attempts[attID]; att != nil && att.State == domain.AttemptStateActive {
					s.expireAttemptLocked(att, now, domain.FailureCodeWorkerLost, "worker re-registered new session")
				}
				delete(s.slotAttempts, sk)
			}
		}
	}

	s.seq++
	sessionID := domain.SessionID(fmt.Sprintf("sess-%s-%06d", params.WorkerID, s.seq))

	sess := &domain.WorkerSession{
		PrincipalID:        principalID,
		WorkerID:           params.WorkerID,
		SessionID:          sessionID,
		SupportedWorkloads: workloadsCopy,
		TotalSlots:         params.TotalSlots,
		OccupiedSlots:      0,
		Status:             domain.SessionStatusActive,
		RegisteredAt:       now,
		LastHeartbeatAt:    now,
	}

	s.workers[wKey] = sess
	s.sessions[sessionID] = wKey

	if params.RegistrationID != "" {
		rk := regKey{principalID: principalID, registrationID: params.RegistrationID}
		s.regRecords[rk] = regRecord{
			principalID: principalID,
			workerID:    params.WorkerID,
			sessionID:   sessionID,
			workloads:   workloadsCopy,
			slots:       params.TotalSlots,
		}
		s.regOrder = append(s.regOrder, rk)
	}

	return sess.Clone(), false, nil
}

func (s *MemoryStore) maxRegistrationRecords() int {
	if s.limits.MaxRegistrationRecords > 0 {
		return s.limits.MaxRegistrationRecords
	}
	return 1024
}

func (s *MemoryStore) pruneInactiveRegRecordsLocked() {
	maxRecs := s.maxRegistrationRecords()
	if len(s.regRecords) < maxRecs {
		return
	}
	// Prune only records whose sessions are no longer active; active-session replay records
	// are always preserved, and excess capacity is rejected with ErrResourceLimitExceeded.
	remaining := s.regOrder[:0]
	for _, rk := range s.regOrder {
		if len(s.regRecords) < maxRecs {
			remaining = append(remaining, rk)
			continue
		}
		rec, ok := s.regRecords[rk]
		if !ok {
			continue
		}
		cur, exists := s.workers[workerKey{principalID: rec.principalID, workerID: rec.workerID}]
		if !exists || cur.SessionID != rec.sessionID || cur.Status != domain.SessionStatusActive {
			delete(s.regRecords, rk)
			continue
		}
		remaining = append(remaining, rk)
	}
	s.regOrder = remaining
}

// GetWorkerSession returns a defensive copy of a registered worker's current session in the default loopback principal scope.
func (s *MemoryStore) GetWorkerSession(workerID domain.WorkerID) (*domain.WorkerSession, error) {
	return s.GetWorkerSessionForPrincipal(defaultWorkerPrincipalID, workerID)
}

// GetWorkerSessionForPrincipal returns a defensive copy of a registered worker's current session for the given principal.
func (s *MemoryStore) GetWorkerSessionForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID) (*domain.WorkerSession, error) {
	principalID = normalizeWorkerPrincipal(principalID)
	s.mu.RLock()
	defer s.mu.RUnlock()

	sess, ok := s.workers[workerKey{principalID: principalID, workerID: workerID}]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrWorkerNotFound, workerID)
	}
	return sess.Clone(), nil
}

// Heartbeat updates worker liveness without renewing any task leases in the default loopback principal scope.
func (s *MemoryStore) Heartbeat(workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration) (time.Time, error) {
	return s.HeartbeatForPrincipal(defaultWorkerPrincipalID, workerID, sessionID, sessionTimeout)
}

// HeartbeatForPrincipal updates worker liveness without renewing any task leases for the given principal.
func (s *MemoryStore) HeartbeatForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration) (time.Time, error) {
	if workerID == "" || sessionID == "" {
		return time.Time{}, fmt.Errorf("%w: worker_id and session_id must not be empty", ErrInvalidStoreInput)
	}
	principalID = normalizeWorkerPrincipal(principalID)

	s.mu.Lock()
	defer s.mu.Unlock()

	sess, err := s.validateActiveSessionLocked(principalID, workerID, sessionID, sessionTimeout)
	if err != nil {
		return time.Time{}, err
	}

	now := s.now().UTC()
	sess.LastHeartbeatAt = now
	return now, nil
}

// ClaimTask atomically claims the oldest ready compatible pending task for a worker slot.
func (s *MemoryStore) ClaimTask(params ClaimTaskParams) (*ClaimTaskOutcome, error) {
	if params.WorkerID == "" || params.SessionID == "" || params.SlotID == "" || params.ClaimID == "" {
		return nil, fmt.Errorf("%w: worker_id, session_id, slot_id, and claim_id must not be empty", ErrInvalidStoreInput)
	}
	if len(params.SupportedWorkloads) == 0 {
		return nil, fmt.Errorf("%w: supported_workloads must not be empty", ErrInvalidStoreInput)
	}
	if params.LeaseDuration <= 0 || params.AttemptDeadline < params.LeaseDuration {
		return nil, fmt.Errorf("%w: invalid lease_duration or attempt_deadline", ErrInvalidStoreInput)
	}

	principalID := normalizeWorkerPrincipal(params.PrincipalID)

	s.mu.Lock()
	defer s.mu.Unlock()

	sess, err := s.validateActiveSessionLocked(principalID, params.WorkerID, params.SessionID, params.SessionTimeout)
	if err != nil {
		return nil, err
	}

	reqWorkloads := normalizeWorkloads(params.SupportedWorkloads)
	now := s.now().UTC()

	// Idempotent claim replay check.
	if rec, exists := s.claimAttempts[params.ClaimID]; exists {
		if rec.principalID != principalID || rec.workerID != params.WorkerID {
			return nil, fmt.Errorf("%w: claim_id %q belongs to another worker", ErrUnauthorized, params.ClaimID)
		}
		if rec.sessionID != params.SessionID ||
			rec.slotID != params.SlotID ||
			!equalWorkloads(rec.workloads, reqWorkloads) {
			return nil, fmt.Errorf("%w: claim_id %q reused with conflicting parameters", ErrConflictingClaim, params.ClaimID)
		}
		att := s.attempts[rec.attemptID]
		if att == nil || att.State != domain.AttemptStateActive {
			return nil, fmt.Errorf("%w: claim_id %q attempt is not active", ErrClaimRevokedOrExpired, params.ClaimID)
		}
		if !now.Before(att.HardDeadline) {
			s.expireAttemptLocked(att, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded")
			return nil, fmt.Errorf("%w: claim_id %q attempt deadline exceeded", ErrClaimRevokedOrExpired, params.ClaimID)
		}
		if !now.Before(att.LeaseExpiresAt) {
			s.expireAttemptLocked(att, now, domain.FailureCodeLeaseExpired, "task lease expired")
			return nil, fmt.Errorf("%w: claim_id %q lease expired", ErrClaimRevokedOrExpired, params.ClaimID)
		}
		task := s.tasks[att.TaskID]
		return &ClaimTaskOutcome{
			Attempt:      att.Clone(),
			Task:         task.Clone(),
			Deduplicated: true,
		}, nil
	}

	sk := slotKey{sessionID: params.SessionID, slotID: params.SlotID}
	if oldAttID, occupied := s.slotAttempts[sk]; occupied {
		if oldAtt := s.attempts[oldAttID]; oldAtt != nil && oldAtt.State == domain.AttemptStateActive {
			if !now.Before(oldAtt.HardDeadline) {
				s.expireAttemptLocked(oldAtt, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded")
			} else if !now.Before(oldAtt.LeaseExpiresAt) {
				s.expireAttemptLocked(oldAtt, now, domain.FailureCodeLeaseExpired, "task lease expired")
			}
		}
		if _, stillOccupied := s.slotAttempts[sk]; stillOccupied {
			return nil, fmt.Errorf("%w: slot %q already owns an active attempt", ErrSlotOccupied, params.SlotID)
		}
	}
	if sess.OccupiedSlots >= sess.TotalSlots {
		return nil, fmt.Errorf("%w: worker %q has no free slots (%d/%d)", ErrNoAvailableSlots, params.WorkerID, sess.OccupiedSlots, sess.TotalSlots)
	}
	if maxAtt := s.maxAttemptHistoryLocked(); maxAtt > 0 && len(s.attempts) >= maxAtt {
		return nil, fmt.Errorf("%w: maximum attempt history (%d) reached", ErrResourceLimitExceeded, maxAtt)
	}
	if maxClaims := s.maxClaimRecordsLocked(); maxClaims > 0 && len(s.claimAttempts) >= maxClaims {
		return nil, fmt.Errorf("%w: maximum claim replay records (%d) reached", ErrResourceLimitExceeded, maxClaims)
	}

	var selectedJob *domain.Job
	var selectedTask *domain.Task
	for _, jid := range s.jobOrder {
		job := s.jobs[jid]
		if job == nil || (job.State != domain.JobStatePending && job.State != domain.JobStateRunning) {
			continue
		}
		if !containsWorkload(reqWorkloads, job.Workload) || !containsWorkload(sess.SupportedWorkloads, job.Workload) {
			continue
		}
		for _, tid := range s.jobTasks[jid] {
			t := s.tasks[tid]
			if t == nil || t.State != domain.TaskStatePending {
				continue
			}
			if t.RetryReadyAt != nil && now.Before(*t.RetryReadyAt) {
				continue
			}
			if s.retryPolicy.MaxAttempts > 0 && t.AttemptCount >= int32(s.retryPolicy.MaxAttempts) {
				continue
			}
			selectedJob = job
			selectedTask = t
			break
		}
		if selectedTask != nil {
			break
		}
	}

	if selectedTask == nil {
		return &ClaimTaskOutcome{NoWork: true}, nil
	}

	if selectedJob.State == domain.JobStatePending {
		selectedJob.State = domain.JobStateRunning
		selectedJob.UpdatedAt = now
	}

	s.seq++
	selectedTask.AttemptCount++
	selectedTask.RetryReadyAt = nil
	attemptID := domain.AttemptID(fmt.Sprintf("%s-attempt-%d", selectedTask.ID, s.seq))
	att := &domain.Attempt{
		ID:             attemptID,
		JobID:          selectedJob.ID,
		TaskID:         selectedTask.ID,
		AttemptNumber:  selectedTask.AttemptCount,
		PrincipalID:    principalID,
		WorkerID:       params.WorkerID,
		SessionID:      params.SessionID,
		SlotID:         params.SlotID,
		ClaimID:        params.ClaimID,
		State:          domain.AttemptStateActive,
		LeaseExpiresAt: now.Add(params.LeaseDuration),
		HardDeadline:   now.Add(params.AttemptDeadline),
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	selectedTask.State = domain.TaskStateLeased
	selectedTask.CurrentAttemptID = attemptID
	selectedTask.AttemptHistory = append(selectedTask.AttemptHistory, attemptID)

	s.attempts[attemptID] = att
	s.slotAttempts[sk] = attemptID
	sess.OccupiedSlots++
	s.claimAttempts[params.ClaimID] = claimRecord{
		principalID: principalID,
		workerID:    params.WorkerID,
		sessionID:   params.SessionID,
		slotID:      params.SlotID,
		workloads:   reqWorkloads,
		attemptID:   attemptID,
	}
	s.refreshJobProgressLocked(selectedJob.ID)

	return &ClaimTaskOutcome{
		Attempt: att.Clone(),
		Task:    selectedTask.Clone(),
	}, nil
}

// RenewLease explicitly extends an active attempt's lease up to its hard execution deadline in the default loopback principal scope.
func (s *MemoryStore) RenewLease(workerID domain.WorkerID, sessionID domain.SessionID, taskID domain.TaskID, attemptID domain.AttemptID, leaseDuration, sessionTimeout time.Duration) (*domain.Attempt, error) {
	return s.RenewLeaseForPrincipal(defaultWorkerPrincipalID, workerID, sessionID, taskID, attemptID, leaseDuration, sessionTimeout)
}

// RenewLeaseForPrincipal explicitly extends an active attempt's lease up to its hard execution deadline for the given principal.
func (s *MemoryStore) RenewLeaseForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, taskID domain.TaskID, attemptID domain.AttemptID, leaseDuration, sessionTimeout time.Duration) (*domain.Attempt, error) {
	if workerID == "" || sessionID == "" || taskID == "" || attemptID == "" {
		return nil, fmt.Errorf("%w: worker_id, session_id, task_id, and attempt_id must not be empty", ErrInvalidStoreInput)
	}
	if leaseDuration <= 0 {
		return nil, fmt.Errorf("%w: lease_duration must be positive", ErrInvalidStoreInput)
	}
	principalID = normalizeWorkerPrincipal(principalID)

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.validateActiveSessionLocked(principalID, workerID, sessionID, sessionTimeout); err != nil {
		return nil, err
	}

	att, ok := s.attempts[attemptID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrAttemptNotFound, attemptID)
	}
	if att.PrincipalID != principalID || att.WorkerID != workerID {
		return nil, fmt.Errorf("%w: attempt %q belongs to another worker", ErrUnauthorized, attemptID)
	}
	if att.TaskID != taskID || att.SessionID != sessionID {
		return nil, fmt.Errorf("%w: attempt %q ownership mismatch", ErrAttemptNotActive, attemptID)
	}
	if att.State != domain.AttemptStateActive {
		return nil, fmt.Errorf("%w: attempt %q is in state %s", ErrAttemptNotActive, attemptID, att.State)
	}

	job := s.jobs[att.JobID]
	task := s.tasks[att.TaskID]
	if job == nil || job.State != domain.JobStateRunning || task == nil || task.State != domain.TaskStateLeased || task.CurrentAttemptID != attemptID {
		return nil, fmt.Errorf("%w: attempt %q is no longer active on task/job", ErrAttemptNotActive, attemptID)
	}

	now := s.now().UTC()
	if !now.Before(att.HardDeadline) {
		s.expireAttemptLocked(att, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded")
		return nil, fmt.Errorf("%w: attempt %q hard deadline exceeded", ErrAttemptDeadlineExceeded, attemptID)
	}
	if !now.Before(att.LeaseExpiresAt) {
		s.expireAttemptLocked(att, now, domain.FailureCodeLeaseExpired, "task lease expired")
		return nil, fmt.Errorf("%w: attempt %q lease expired", ErrLeaseExpired, attemptID)
	}

	newExpiry := now.Add(leaseDuration)
	if newExpiry.After(att.HardDeadline) {
		newExpiry = att.HardDeadline
	}
	att.LeaseExpiresAt = newExpiry
	att.UpdatedAt = now
	return att.Clone(), nil
}

// ReportResult atomically validates ownership, records a task result or failure, releases the slot,
// and aggregates the job result when all tasks have completed.
func (s *MemoryStore) ReportResult(params ReportResultParams) (bool, error) {
	dup, _, err := s.ReportResultWithOutcome(params)
	return dup, err
}

// ReportResultWithOutcome atomically validates ownership, records a task result or failure, releases the slot,
// aggregates the job result when all tasks have completed, and reports any terminal job transition.
func (s *MemoryStore) ReportResultWithOutcome(params ReportResultParams) (bool, JobOutcomeTransition, error) {
	if params.WorkerID == "" || params.SessionID == "" || params.TaskID == "" || params.AttemptID == "" {
		return false, JobOutcomeNone, fmt.Errorf("%w: worker_id, session_id, task_id, and attempt_id must not be empty", ErrInvalidStoreInput)
	}
	if (params.Result == nil && params.Failure == nil) || (params.Result != nil && params.Failure != nil) {
		return false, JobOutcomeNone, fmt.Errorf("%w: exactly one of result or failure must be provided", ErrInvalidStoreInput)
	}

	principalID := normalizeWorkerPrincipal(params.PrincipalID)

	s.mu.Lock()
	defer s.mu.Unlock()

	att, ok := s.attempts[params.AttemptID]
	if !ok {
		return false, JobOutcomeNone, fmt.Errorf("%w: %q", ErrAttemptNotFound, params.AttemptID)
	}
	if att.PrincipalID != principalID || att.WorkerID != params.WorkerID {
		return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q belongs to another worker", ErrUnauthorized, params.AttemptID)
	}
	if att.TaskID != params.TaskID || att.SessionID != params.SessionID {
		return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q ownership mismatch", ErrAttemptNotActive, params.AttemptID)
	}

	task := s.tasks[att.TaskID]
	job := s.jobs[att.JobID]
	if task == nil || job == nil {
		return false, JobOutcomeNone, fmt.Errorf("%w: missing task or job for attempt %q", ErrAttemptNotFound, params.AttemptID)
	}

	// Idempotent replay handling for already-accepted outcomes on this attempt,
	// even if the task has since been reassigned, retried, or completed by a later attempt.
	switch att.State {
	case domain.AttemptStateCompleted:
		if params.Result != nil && att.Result != nil && att.Result.Equal(params.Result) {
			return true, JobOutcomeNone, nil
		}
		return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q already completed with a different outcome", ErrConflictingResult, params.AttemptID)
	case domain.AttemptStateFailed:
		if params.Failure != nil && att.Failure != nil {
			if att.ReportedFailure != nil {
				if att.ReportedFailure.Equal(params.Failure) {
					return true, JobOutcomeNone, nil
				}
			} else if att.Failure.Equal(params.Failure) {
				return true, JobOutcomeNone, nil
			}
		}
		return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q already failed with a different outcome", ErrConflictingResult, params.AttemptID)
	case domain.AttemptStateExpired:
		if att.Failure != nil && att.Failure.Code == domain.FailureCodeDeadlineExceeded {
			return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q hard deadline exceeded", ErrAttemptDeadlineExceeded, att.ID)
		}
		if att.Failure != nil && att.Failure.Code == domain.FailureCodeLeaseExpired {
			return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q lease expired", ErrLeaseExpired, att.ID)
		}
		return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q is in state %s", ErrAttemptNotActive, att.ID, att.State)
	case domain.AttemptStateRevoked:
		return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q is in state %s", ErrAttemptNotActive, att.ID, att.State)
	}

	if job.State != domain.JobStateRunning {
		return false, JobOutcomeNone, fmt.Errorf("%w: job %q is in state %s", ErrJobNotActive, job.ID, job.State)
	}
	if att.State != domain.AttemptStateActive || task.State != domain.TaskStateLeased || task.CurrentAttemptID != att.ID {
		return false, JobOutcomeNone, fmt.Errorf("%w: attempt %q is in state %s", ErrAttemptNotActive, att.ID, att.State)
	}

	sk := slotKey{sessionID: att.SessionID, slotID: att.SlotID}
	if owner, occupied := s.slotAttempts[sk]; !occupied || owner != att.ID {
		return false, JobOutcomeNone, fmt.Errorf("%w: slot %q ownership mismatch for attempt %q", ErrAttemptNotActive, att.SlotID, att.ID)
	}

	now := s.now().UTC()
	if !now.Before(att.HardDeadline) {
		failedJob := s.expireAttemptLocked(att, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded")
		outcome := JobOutcomeNone
		if failedJob {
			outcome = JobOutcomeFailed
		}
		return false, outcome, fmt.Errorf("%w: attempt %q hard deadline exceeded", ErrAttemptDeadlineExceeded, att.ID)
	}
	if !now.Before(att.LeaseExpiresAt) {
		failedJob := s.expireAttemptLocked(att, now, domain.FailureCodeLeaseExpired, "task lease expired")
		outcome := JobOutcomeNone
		if failedJob {
			outcome = JobOutcomeFailed
		}
		return false, outcome, fmt.Errorf("%w: attempt %q lease expired", ErrLeaseExpired, att.ID)
	}

	if params.Result != nil {
		if task.Workload != "" && params.Result.WorkloadID() != task.Workload {
			return false, JobOutcomeNone, fmt.Errorf("%w: result workload %q does not match task workload %q", ErrInvalidStoreInput, params.Result.WorkloadID(), task.Workload)
		}
		if params.ValidateResult != nil {
			if err := params.ValidateResult(task.Input.Clone(), params.Result.Clone()); err != nil {
				return false, JobOutcomeNone, err
			}
		}

		att.State = domain.AttemptStateCompleted
		att.Result = params.Result.Clone()
		att.CompletedAt = &now
		att.UpdatedAt = now
		s.releaseSlotLocked(att.SessionID, att.SlotID, att.ID)

		task.State = domain.TaskStateCompleted
		task.Result = params.Result.Clone()
		task.Failure = nil
		task.RetryReadyAt = nil
		task.CompletedAt = &now

		s.refreshJobProgressLocked(job.ID)
		job.UpdatedAt = now

		if s.allTasksCompletedLocked(job.ID) {
			results := s.collectTaskResultsLocked(job.ID)
			if params.Aggregate == nil {
				return false, JobOutcomeNone, fmt.Errorf("%w: missing aggregator for job %q", ErrInvalidStoreInput, job.ID)
			}
			jobResult, err := params.Aggregate(results)
			if err != nil {
				fail := &domain.Failure{
					Code:    domain.FailureCodeInternal,
					Message: err.Error(),
				}
				job.State = domain.JobStateFailed
				job.Failure = fail
				job.CompletedAt = &now
				return false, JobOutcomeFailed, err
			}
			job.State = domain.JobStateCompleted
			job.Result = jobResult.Clone()
			job.Failure = nil
			job.CompletedAt = &now
			return false, JobOutcomeCompleted, nil
		}
		return false, JobOutcomeNone, nil
	}

	// Typed failure report: classify via authoritative controller policy.
	classification := domain.ClassifyFailure(params.Failure)
	classifiedFail := &domain.Failure{
		Code:      classification.Code,
		Message:   params.Failure.Message,
		Retryable: classification.Retryable,
	}
	att.State = domain.AttemptStateFailed
	att.Failure = classifiedFail.Clone()
	att.ReportedFailure = params.Failure.Clone()
	att.CompletedAt = &now
	att.UpdatedAt = now
	s.releaseSlotLocked(att.SessionID, att.SlotID, att.ID)

	if s.handleTaskFailureLocked(task, att, classifiedFail, now) {
		return false, JobOutcomeFailed, nil
	}
	return false, JobOutcomeNone, nil
}

// GetJobDetails returns a defensive snapshot of the job, its ordered tasks, and their referenced attempts.
func (s *MemoryStore) GetJobDetails(jobID domain.JobID) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	job, ok := s.jobs[jobID]
	if !ok {
		return nil, nil, nil, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}
	ids := s.jobTasks[jobID]
	tasks := make([]*domain.Task, 0, len(ids))
	atts := make(map[domain.AttemptID]*domain.Attempt)
	for _, tid := range ids {
		t := s.tasks[tid]
		if t == nil {
			continue
		}
		tasks = append(tasks, t.Clone())
		for _, aid := range t.AttemptHistory {
			if att, exists := s.attempts[aid]; exists {
				atts[aid] = att.Clone()
			}
		}
	}
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Ordinal == tasks[j].Ordinal {
			return tasks[i].ID < tasks[j].ID
		}
		return tasks[i].Ordinal < tasks[j].Ordinal
	})
	return job.Clone(), tasks, atts, nil
}

// GetJobDetailsPageForOwner returns a paginated defensive snapshot of the job only if owned by ownerID.
// Non-owned jobs return ErrJobNotFound to avoid job ID enumeration.
func (s *MemoryStore) GetJobDetailsPageForOwner(jobID domain.JobID, ownerID domain.PrincipalID, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error) {
	if offset < 0 || limit < 0 {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: offset and limit must be non-negative", ErrInvalidStoreInput)
	}
	if ownerID == "" {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	job, ok := s.jobs[jobID]
	if !ok || job.OwnerID != ownerID {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}
	return s.getJobDetailsPageLocked(job, offset, limit)
}

// GetJobDetailsPage returns a paginated defensive snapshot of the job, a bounded slice of its ordered tasks,
// and only the latest/current attempt metadata needed for TaskStatus reporting.
func (s *MemoryStore) GetJobDetailsPage(jobID domain.JobID, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error) {
	if offset < 0 || limit < 0 {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: offset and limit must be non-negative", ErrInvalidStoreInput)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	job, ok := s.jobs[jobID]
	if !ok {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: %q", ErrJobNotFound, jobID)
	}
	return s.getJobDetailsPageLocked(job, offset, limit)
}

func (s *MemoryStore) getJobDetailsPageLocked(job *domain.Job, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error) {
	jobID := job.ID
	ids := s.jobTasks[jobID]
	ordered := make([]*domain.Task, 0, len(ids))
	for _, tid := range ids {
		if t := s.tasks[tid]; t != nil {
			ordered = append(ordered, t)
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Ordinal == ordered[j].Ordinal {
			return ordered[i].ID < ordered[j].ID
		}
		return ordered[i].Ordinal < ordered[j].Ordinal
	})

	if offset >= len(ordered) {
		return job.Clone(), nil, nil, len(ordered), false, nil
	}
	end := len(ordered)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	truncated := end < len(ordered)

	tasks := make([]*domain.Task, 0, end-offset)
	atts := make(map[domain.AttemptID]*domain.Attempt)
	for _, t := range ordered[offset:end] {
		tasks = append(tasks, t.Clone())
		for _, attID := range t.AttemptHistory {
			if attID != "" {
				if att, exists := s.attempts[attID]; exists {
					atts[attID] = att.Clone()
				}
			}
		}
		if t.CurrentAttemptID != "" {
			if _, ok := atts[t.CurrentAttemptID]; !ok {
				if att, exists := s.attempts[t.CurrentAttemptID]; exists {
					atts[t.CurrentAttemptID] = att.Clone()
				}
			}
		}
	}
	return job.Clone(), tasks, atts, end, truncated, nil
}

// GetAttempt returns a defensive copy of the attempt with the given ID.
func (s *MemoryStore) GetAttempt(attemptID domain.AttemptID) (*domain.Attempt, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	att, ok := s.attempts[attemptID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrAttemptNotFound, attemptID)
	}
	return att.Clone(), nil
}

// ExpireLeasesAndSessions revokes expired active leases/deadlines and marks timed-out worker sessions inactive.
func (s *MemoryStore) ExpireLeasesAndSessions(sessionTimeout time.Duration) (int, int) {
	ea, es, _ := s.ExpireLeasesAndSessionsWithOutcomes(sessionTimeout)
	return ea, es
}

// ExpireLeasesAndSessionsWithOutcomes revokes expired active leases/deadlines, marks timed-out worker sessions inactive,
// and returns the count of jobs that transitioned to the failed state.
func (s *MemoryStore) ExpireLeasesAndSessionsWithOutcomes(sessionTimeout time.Duration) (int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	expiredAttempts := 0
	failedJobs := 0
	for _, attID := range s.slotAttempts {
		att := s.attempts[attID]
		if att == nil || att.State != domain.AttemptStateActive {
			continue
		}
		if !now.Before(att.HardDeadline) {
			if s.expireAttemptLocked(att, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded") {
				failedJobs++
			}
			expiredAttempts++
		} else if !now.Before(att.LeaseExpiresAt) {
			if s.expireAttemptLocked(att, now, domain.FailureCodeLeaseExpired, "task lease expired") {
				failedJobs++
			}
			expiredAttempts++
		}
	}

	expiredSessions := 0
	if sessionTimeout > 0 {
		for _, sess := range s.workers {
			if sess.Status == domain.SessionStatusActive && now.Sub(sess.LastHeartbeatAt) > sessionTimeout {
				sess.Status = domain.SessionStatusInactive
				expiredSessions++
				ea, fj := s.expireSessionAttemptsLocked(sess.SessionID, now, "worker session expired")
				expiredAttempts += ea
				failedJobs += fj
			}
		}
	}

	return expiredAttempts, expiredSessions, failedJobs
}

func (s *MemoryStore) expireSessionAttemptsLocked(sessionID domain.SessionID, now time.Time, msg string) (int, int) {
	expired := 0
	failedJobs := 0
	for sk, attID := range s.slotAttempts {
		if sk.sessionID != sessionID {
			continue
		}
		att := s.attempts[attID]
		if att != nil && att.State == domain.AttemptStateActive {
			if s.expireAttemptLocked(att, now, domain.FailureCodeWorkerLost, msg) {
				failedJobs++
			}
			expired++
		}
	}
	return expired, failedJobs
}

func (s *MemoryStore) validateActiveSessionLocked(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration) (*domain.WorkerSession, error) {
	mappedKey, ok := s.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("%w: session %q for worker %q", ErrWorkerNotFound, sessionID, workerID)
	}
	if mappedKey.principalID != principalID || mappedKey.workerID != workerID {
		return nil, fmt.Errorf("%w: session %q belongs to another worker", ErrUnauthorized, sessionID)
	}
	sess, ok := s.workers[workerKey{principalID: principalID, workerID: workerID}]
	if !ok || sess.SessionID != sessionID {
		return nil, fmt.Errorf("%w: worker %q session %q", ErrWorkerNotFound, workerID, sessionID)
	}
	if sess.Status != domain.SessionStatusActive {
		return nil, fmt.Errorf("%w: session %q is %s", ErrSessionInactive, sessionID, sess.Status)
	}
	now := s.now().UTC()
	if sessionTimeout > 0 && now.Sub(sess.LastHeartbeatAt) > sessionTimeout {
		sess.Status = domain.SessionStatusInactive
		s.expireSessionAttemptsLocked(sessionID, now, "worker session timed out")
		return nil, fmt.Errorf("%w: session %q timed out", ErrSessionInactive, sessionID)
	}
	return sess, nil
}

func (s *MemoryStore) expireAttemptLocked(att *domain.Attempt, now time.Time, code domain.FailureCode, msg string) bool {
	if att == nil || att.State != domain.AttemptStateActive {
		return false
	}
	classification := domain.ClassifyFailure(&domain.Failure{Code: code, Message: msg})
	fail := &domain.Failure{
		Code:      classification.Code,
		Message:   msg,
		Retryable: classification.Retryable,
	}
	att.State = domain.AttemptStateExpired
	att.Failure = fail
	att.CompletedAt = &now
	att.UpdatedAt = now
	s.releaseSlotLocked(att.SessionID, att.SlotID, att.ID)

	task := s.tasks[att.TaskID]
	return s.handleTaskFailureLocked(task, att, fail, now)
}

func (s *MemoryStore) handleTaskFailureLocked(task *domain.Task, att *domain.Attempt, classified *domain.Failure, now time.Time) bool {
	if task == nil || task.State.IsTerminal() {
		if att != nil {
			s.refreshJobProgressLocked(att.JobID)
		}
		return false
	}
	if att != nil && task.CurrentAttemptID != att.ID {
		s.refreshJobProgressLocked(task.JobID)
		return false
	}
	job := s.jobs[task.JobID]
	if job == nil || job.State.IsTerminal() {
		s.refreshJobProgressLocked(task.JobID)
		return false
	}

	if classified != nil && classified.Retryable {
		if retryAt, ok := s.retryPolicy.NextRetryAt(now, task.AttemptCount); ok {
			task.State = domain.TaskStatePending
			task.CurrentAttemptID = ""
			task.RetryReadyAt = &retryAt
			task.LastFailure = classified.Clone()
			task.Failure = nil
			job.UpdatedAt = now
			s.refreshJobProgressLocked(job.ID)
			return false
		}
	}

	task.State = domain.TaskStateFailed
	task.CurrentAttemptID = ""
	task.RetryReadyAt = nil
	task.LastFailure = classified.Clone()
	task.Failure = classified.Clone()
	task.Result = nil
	task.CompletedAt = &now
	return s.failJobAndRevokeRemainingLocked(job.ID, now, classified)
}

func (s *MemoryStore) revokeAttemptLocked(attemptID domain.AttemptID, now time.Time, failure *domain.Failure) {
	att, ok := s.attempts[attemptID]
	if !ok || att.State != domain.AttemptStateActive {
		return
	}
	att.State = domain.AttemptStateRevoked
	att.Failure = failure.Clone()
	att.CompletedAt = &now
	att.UpdatedAt = now
	s.releaseSlotLocked(att.SessionID, att.SlotID, att.ID)
}

func (s *MemoryStore) failJobAndRevokeRemainingLocked(jobID domain.JobID, now time.Time, failure *domain.Failure) bool {
	job := s.jobs[jobID]
	if job == nil || job.State.IsTerminal() {
		s.refreshJobProgressLocked(jobID)
		return false
	}

	revokeFail := &domain.Failure{
		Code:    domain.FailureCodeCancelled,
		Message: "job failed",
	}
	for _, tid := range s.jobTasks[jobID] {
		t := s.tasks[tid]
		if t == nil || t.State.IsTerminal() {
			continue
		}
		if t.State == domain.TaskStateLeased && t.CurrentAttemptID != "" {
			s.revokeAttemptLocked(t.CurrentAttemptID, now, revokeFail)
		}
		t.State = domain.TaskStateCancelled
		t.RetryReadyAt = nil
		t.Failure = revokeFail.Clone()
		t.CompletedAt = &now
	}

	job.State = domain.JobStateFailed
	job.Failure = failure.Clone()
	job.UpdatedAt = now
	job.CompletedAt = &now
	s.refreshJobProgressLocked(jobID)
	return true
}

func (s *MemoryStore) releaseSlotLocked(sessionID domain.SessionID, slotID domain.SlotID, attemptID domain.AttemptID) {
	sk := slotKey{sessionID: sessionID, slotID: slotID}
	if cur, ok := s.slotAttempts[sk]; ok && cur == attemptID {
		delete(s.slotAttempts, sk)
		if wk, exists := s.sessions[sessionID]; exists {
			if sess := s.workers[wk]; sess != nil && sess.OccupiedSlots > 0 {
				sess.OccupiedSlots--
			}
		}
	}
}

func (s *MemoryStore) allTasksCompletedLocked(jobID domain.JobID) bool {
	taskIDs := s.jobTasks[jobID]
	if len(taskIDs) == 0 {
		return false
	}
	for _, tid := range taskIDs {
		t := s.tasks[tid]
		if t == nil || t.State != domain.TaskStateCompleted || t.Result == nil {
			return false
		}
	}
	return true
}

func (s *MemoryStore) collectTaskResultsLocked(jobID domain.JobID) []domain.TaskResult {
	taskIDs := s.jobTasks[jobID]
	results := make([]domain.TaskResult, 0, len(taskIDs))
	for _, tid := range taskIDs {
		t := s.tasks[tid]
		results = append(results, t.Result.Clone())
	}
	return results
}

func normalizeWorkloads(in []domain.WorkloadID) []domain.WorkloadID {
	if len(in) == 1 {
		if in[0] == "" {
			return nil
		}
		return []domain.WorkloadID{in[0]}
	}
	seen := make(map[domain.WorkloadID]struct{}, len(in))
	out := make([]domain.WorkloadID, 0, len(in))
	for _, w := range in {
		if w == "" {
			continue
		}
		if _, dup := seen[w]; dup {
			continue
		}
		seen[w] = struct{}{}
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func equalWorkloads(a, b []domain.WorkloadID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func containsWorkload(list []domain.WorkloadID, target domain.WorkloadID) bool {
	for _, w := range list {
		if w == target {
			return true
		}
	}
	return false
}
