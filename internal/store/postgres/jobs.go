package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/jackc/pgx/v5"
)

// CreateJob atomically persists a job and all of its tasks.
func (s *PostgresStore) CreateJob(job *domain.Job, tasks []*domain.Task) error {
	if job == nil || job.ID == "" {
		return fmt.Errorf("%w: job and job ID must not be empty", store.ErrInvalidStoreInput)
	}
	if len(tasks) == 0 {
		return fmt.Errorf("%w: job %q must have at least one task", store.ErrInvalidStoreInput, job.ID)
	}

	return s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		return s.createJobTx(ctx, tx, job, tasks)
	})
}

// SubmitJob atomically creates a new job or deduplicates an identical request_id replay.
func (s *PostgresStore) SubmitJob(params store.SubmitJobParams) (*domain.Job, bool, error) {
	if params.RequestID == "" || params.Fingerprint == "" || params.Job == nil || params.Job.ID == "" {
		return nil, false, fmt.Errorf("%w: request_id, fingerprint, and job must not be empty", store.ErrInvalidStoreInput)
	}
	if len(params.Tasks) == 0 {
		return nil, false, fmt.Errorf("%w: job %q must have at least one task", store.ErrInvalidStoreInput, params.Job.ID)
	}

	ownerID := params.OwnerID
	if ownerID == "" {
		ownerID = params.Job.OwnerID
	}
	if ownerID == "" {
		ownerID = "loopback:client"
	}

	var resultJob *domain.Job
	var deduplicated bool

	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var existingJobID, existingFP string
		err := tx.QueryRow(ctx, `
			SELECT job_id, fingerprint
			FROM job_submission_requests
			WHERE owner_id = $1 AND request_id = $2
		`, string(ownerID), string(params.RequestID)).Scan(&existingJobID, &existingFP)
		if err == nil {
			if existingFP != params.Fingerprint {
				return fmt.Errorf("%w: request_id %q reused with conflicting parameters", store.ErrConflictingRequest, params.RequestID)
			}
			j, err := getJobTx(ctx, tx, domain.JobID(existingJobID))
			if err != nil {
				return err
			}
			resultJob = j
			deduplicated = true
			return nil
		}
		if err != pgx.ErrNoRows {
			return mapPGError(err)
		}

		// Serialize capacity calculations with concurrent submissions, claims, registrations, and policy updates.
		policy, err := lockStorePolicyTx(ctx, tx, true)
		if err != nil {
			return err
		}

		// Check capacity limits atomically.
		var jobCount, taskCount, attemptCount, claimCount int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM jobs`).Scan(&jobCount); err != nil {
			return mapPGError(err)
		}
		if s.limits.MaxJobs > 0 && jobCount >= s.limits.MaxJobs {
			return fmt.Errorf("%w: maximum jobs (%d) reached", store.ErrResourceLimitExceeded, s.limits.MaxJobs)
		}

		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM tasks`).Scan(&taskCount); err != nil {
			return mapPGError(err)
		}
		if s.limits.MaxTotalTasks > 0 && taskCount+len(params.Tasks) > s.limits.MaxTotalTasks {
			return fmt.Errorf("%w: maximum total tasks (%d) exceeded", store.ErrResourceLimitExceeded, s.limits.MaxTotalTasks)
		}

		reserved, err := reservedRecoveryObligationsTx(ctx, tx, policy.MaxAttempts)
		if err != nil {
			return err
		}
		newObligation := safeMulInt(len(params.Tasks), policy.MaxAttempts)

		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM attempts`).Scan(&attemptCount); err != nil {
			return mapPGError(err)
		}
		if maxAtt := s.maxAttemptHistoryForPolicy(policy); maxAtt > 0 && safeAddInt(attemptCount, safeAddInt(reserved, newObligation)) > maxAtt {
			return fmt.Errorf("%w: insufficient attempt history capacity (%d) for admitted and new work", store.ErrResourceLimitExceeded, maxAtt)
		}

		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM task_claim_requests`).Scan(&claimCount); err != nil {
			return mapPGError(err)
		}
		if maxClaims := s.maxClaimRecordsForPolicy(policy); maxClaims > 0 && safeAddInt(claimCount, safeAddInt(reserved, newObligation)) > maxClaims {
			return fmt.Errorf("%w: insufficient claim replay capacity (%d) for admitted and new work", store.ErrResourceLimitExceeded, maxClaims)
		}

		jobCopy := params.Job.Clone()
		jobCopy.OwnerID = ownerID
		jobCopy.RequestID = params.RequestID
		if err := s.createJobTx(ctx, tx, jobCopy, params.Tasks); err != nil {
			return err
		}

		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO job_submission_requests (owner_id, request_id, job_id, fingerprint, created_at)
			VALUES ($1, $2, $3, $4, $5)
		`, string(ownerID), string(params.RequestID), string(jobCopy.ID), params.Fingerprint, now); err != nil {
			return mapPGError(err)
		}

		j, err := getJobTx(ctx, tx, jobCopy.ID)
		if err != nil {
			return err
		}
		resultJob = j
		deduplicated = false
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return resultJob, deduplicated, nil
}

func (s *PostgresStore) createJobTx(ctx context.Context, tx pgx.Tx, job *domain.Job, tasks []*domain.Task) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM jobs WHERE job_id = $1)`, string(job.ID)).Scan(&exists); err != nil {
		return mapPGError(err)
	}
	if exists {
		return fmt.Errorf("%w: %q", store.ErrDuplicateJob, job.ID)
	}

	seenTaskIDs := make(map[domain.TaskID]struct{}, len(tasks))
	for _, t := range tasks {
		if t == nil || t.ID == "" {
			return fmt.Errorf("%w: task and task ID must not be empty", store.ErrInvalidStoreInput)
		}
		if t.JobID != "" && t.JobID != job.ID {
			return fmt.Errorf("%w: task %q belongs to job %q, not %q", store.ErrInvalidStoreInput, t.ID, t.JobID, job.ID)
		}
		if _, dup := seenTaskIDs[t.ID]; dup {
			return fmt.Errorf("%w: %q in batch", store.ErrDuplicateTask, t.ID)
		}
		seenTaskIDs[t.ID] = struct{}{}
	}

	now, err := dbNowTx(ctx, tx)
	if err != nil {
		return err
	}
	createdAt := job.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	updatedAt := job.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}
	state := job.State
	if state == domain.JobStateUnspecified {
		state = domain.JobStatePending
	}

	inputJSON, err := encodeWorkloadInput(job.Input)
	if err != nil {
		return err
	}
	resJSON, err := encodeJobResult(job.Result)
	if err != nil {
		return err
	}
	fc, fm, fr := failureToNullable(job.Failure)
	var reqID *string
	if job.RequestID != "" {
		r := string(job.RequestID)
		reqID = &r
	}

	ownerID := string(job.OwnerID)
	if ownerID == "" {
		ownerID = "loopback:client"
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO jobs (
			job_id, owner_id, request_id, workload, workload_version, input_json, state,
			total_tasks, pending_tasks, result_json,
			failure_code, failure_message, failure_retryable,
			created_at, updated_at, completed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
	`, string(job.ID), ownerID, reqID, string(job.Workload), job.WorkloadVersion, inputJSON, state.String(),
		len(tasks), len(tasks), resJSON, fc, fm, fr, createdAt, updatedAt, job.CompletedAt); err != nil {
		return mapPGError(err)
	}

	batch := &pgx.Batch{}
	for _, t := range tasks {
		var tExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE task_id = $1)`, string(t.ID)).Scan(&tExists); err != nil {
			return mapPGError(err)
		}
		if tExists {
			return fmt.Errorf("%w: %q", store.ErrDuplicateTask, t.ID)
		}

		tCreated := t.CreatedAt.UTC()
		if tCreated.IsZero() {
			tCreated = createdAt
		}
		tState := t.State
		if tState == domain.TaskStateUnspecified {
			tState = domain.TaskStatePending
		}
		tWorkload := t.Workload
		if tWorkload == "" {
			tWorkload = job.Workload
		}
		tInJSON, err := encodeTaskInput(t.Input)
		if err != nil {
			return err
		}
		tResJSON, err := encodeTaskResult(t.Result)
		if err != nil {
			return err
		}
		tfc, tfm, tfr := failureToNullable(t.Failure)
		lfc, lfm, lfr := failureToNullable(t.LastFailure)
		var curAtt *string
		if t.CurrentAttemptID != "" {
			a := string(t.CurrentAttemptID)
			curAtt = &a
		}

		batch.Queue(`
			INSERT INTO tasks (
				task_id, job_id, ordinal, workload, input_json, state,
				current_attempt_id, attempt_count, retry_ready_at,
				last_failure_code, last_failure_message, last_failure_retryable,
				result_json, failure_code, failure_message, failure_retryable,
				created_at, completed_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		`, string(t.ID), string(job.ID), t.Ordinal, string(tWorkload), tInJSON, tState.String(),
			curAtt, t.AttemptCount, t.RetryReadyAt,
			lfc, lfm, lfr,
			tResJSON, tfc, tfm, tfr,
			tCreated, t.CompletedAt)
	}

	br := tx.SendBatch(ctx, batch)
	for range tasks {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return mapPGError(err)
		}
	}
	if err := br.Close(); err != nil {
		return mapPGError(err)
	}

	return refreshJobProgressTx(ctx, tx, job.ID)
}

// GetJob returns a copy of the job with the given ID.
func (s *PostgresStore) GetJob(id domain.JobID) (*domain.Job, error) {
	var out *domain.Job
	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		j, err := getJobTx(ctx, tx, id)
		if err != nil {
			return err
		}
		out = j
		return nil
	})
	return out, err
}

// GetJobForOwner returns a copy of the job only if owned by ownerID.
// Non-owned jobs return ErrJobNotFound to prevent job ID enumeration.
func (s *PostgresStore) GetJobForOwner(id domain.JobID, ownerID domain.PrincipalID) (*domain.Job, error) {
	if ownerID == "" {
		return nil, fmt.Errorf("%w: %q", store.ErrJobNotFound, id)
	}
	var out *domain.Job
	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		j, err := getJobTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if j.OwnerID != ownerID {
			return fmt.Errorf("%w: %q", store.ErrJobNotFound, id)
		}
		out = j
		return nil
	})
	return out, err
}

func getJobTx(ctx context.Context, tx pgx.Tx, id domain.JobID) (*domain.Job, error) {
	var ownerID string
	var reqID *string
	var workloadStr, workloadVer, stateStr string
	var inputJSON, resultJSON []byte
	var totalTasks, pendingTasks, leasedTasks, completedTasks, failedTasks, cancelledTasks, retryingTasks, totalAttempts int32
	var fc, fm *string
	var fr *bool
	var createdAt, updatedAt time.Time
	var completedAt *time.Time

	err := tx.QueryRow(ctx, `
		SELECT owner_id, request_id, workload, workload_version, input_json, state,
		       total_tasks, pending_tasks, leased_tasks, completed_tasks,
		       failed_tasks, cancelled_tasks, retrying_tasks, total_attempts,
		       result_json, failure_code, failure_message, failure_retryable,
		       created_at, updated_at, completed_at
		FROM jobs
		WHERE job_id = $1
	`, string(id)).Scan(
		&ownerID, &reqID, &workloadStr, &workloadVer, &inputJSON, &stateStr,
		&totalTasks, &pendingTasks, &leasedTasks, &completedTasks,
		&failedTasks, &cancelledTasks, &retryingTasks, &totalAttempts,
		&resultJSON, &fc, &fm, &fr,
		&createdAt, &updatedAt, &completedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("%w: %q", store.ErrJobNotFound, id)
		}
		return nil, mapPGError(err)
	}

	state, err := parseJobState(stateStr)
	if err != nil {
		return nil, err
	}
	workloadID := domain.WorkloadID(workloadStr)
	in, err := decodeWorkloadInput(workloadID, inputJSON)
	if err != nil {
		return nil, err
	}
	res, err := decodeJobResult(workloadID, resultJSON)
	if err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, `SELECT task_id FROM tasks WHERE job_id = $1 ORDER BY ordinal ASC, task_id ASC`, string(id))
	if err != nil {
		return nil, mapPGError(err)
	}
	var taskIDs []domain.TaskID
	for rows.Next() {
		var tid string
		if err := rows.Scan(&tid); err != nil {
			rows.Close()
			return nil, mapPGError(err)
		}
		taskIDs = append(taskIDs, domain.TaskID(tid))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapPGError(err)
	}
	rows.Close()

	j := &domain.Job{
		ID:              id,
		OwnerID:         domain.PrincipalID(ownerID),
		Workload:        workloadID,
		WorkloadVersion: workloadVer,
		Input:           in,
		State:           state,
		TaskIDs:         taskIDs,
		Progress: domain.JobProgress{
			TotalTasks:     totalTasks,
			PendingTasks:   pendingTasks,
			LeasedTasks:    leasedTasks,
			CompletedTasks: completedTasks,
			FailedTasks:    failedTasks,
			CancelledTasks: cancelledTasks,
			RetryingTasks:  retryingTasks,
			TotalAttempts:  totalAttempts,
		},
		Result:      res,
		Failure:     nullableToFailure(fc, fm, fr),
		CreatedAt:   createdAt.UTC(),
		UpdatedAt:   updatedAt.UTC(),
		CompletedAt: utcPtr(completedAt),
	}
	if reqID != nil {
		j.RequestID = domain.RequestID(*reqID)
	}
	return j, nil
}

// GetTask returns a copy of the task with the given ID.
func (s *PostgresStore) GetTask(id domain.TaskID) (*domain.Task, error) {
	var out *domain.Task
	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		t, err := getTaskTx(ctx, tx, id)
		if err != nil {
			return err
		}
		out = t
		return nil
	})
	return out, err
}

func getTaskTx(ctx context.Context, tx pgx.Tx, id domain.TaskID) (*domain.Task, error) {
	var jobID, workloadStr, stateStr string
	var ordinal int
	var inputJSON, resultJSON []byte
	var currentAttemptID *string
	var attemptCount int32
	var retryReadyAt, completedAt *time.Time
	var createdAt time.Time
	var lfc, lfm, fc, fm *string
	var lfr, fr *bool

	err := tx.QueryRow(ctx, `
		SELECT job_id, ordinal, workload, input_json, state,
		       current_attempt_id, attempt_count, retry_ready_at,
		       last_failure_code, last_failure_message, last_failure_retryable,
		       result_json, failure_code, failure_message, failure_retryable,
		       created_at, completed_at
		FROM tasks
		WHERE task_id = $1
	`, string(id)).Scan(
		&jobID, &ordinal, &workloadStr, &inputJSON, &stateStr,
		&currentAttemptID, &attemptCount, &retryReadyAt,
		&lfc, &lfm, &lfr,
		&resultJSON, &fc, &fm, &fr,
		&createdAt, &completedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("%w: %q", store.ErrTaskNotFound, id)
		}
		return nil, mapPGError(err)
	}

	state, err := parseTaskState(stateStr)
	if err != nil {
		return nil, err
	}
	workloadID := domain.WorkloadID(workloadStr)
	in, err := decodeTaskInput(workloadID, inputJSON)
	if err != nil {
		return nil, err
	}
	res, err := decodeTaskResult(workloadID, resultJSON)
	if err != nil {
		return nil, err
	}

	attRows, err := tx.Query(ctx, `
		SELECT attempt_id FROM attempts WHERE task_id = $1 ORDER BY attempt_number ASC
	`, string(id))
	if err != nil {
		return nil, mapPGError(err)
	}
	var history []domain.AttemptID
	for attRows.Next() {
		var aid string
		if err := attRows.Scan(&aid); err != nil {
			attRows.Close()
			return nil, mapPGError(err)
		}
		history = append(history, domain.AttemptID(aid))
	}
	if err := attRows.Err(); err != nil {
		attRows.Close()
		return nil, mapPGError(err)
	}
	attRows.Close()

	t := &domain.Task{
		ID:             id,
		JobID:          domain.JobID(jobID),
		Ordinal:        ordinal,
		Workload:       workloadID,
		Input:          in,
		State:          state,
		AttemptCount:   attemptCount,
		AttemptHistory: history,
		RetryReadyAt:   utcPtr(retryReadyAt),
		LastFailure:    nullableToFailure(lfc, lfm, lfr),
		Result:         res,
		Failure:        nullableToFailure(fc, fm, fr),
		CreatedAt:      createdAt.UTC(),
		CompletedAt:    utcPtr(completedAt),
	}
	if currentAttemptID != nil {
		t.CurrentAttemptID = domain.AttemptID(*currentAttemptID)
	}
	return t, nil
}

// ListJobTasks returns copies of all tasks belonging to jobID, ordered by Ordinal.
func (s *PostgresStore) ListJobTasks(jobID domain.JobID) ([]*domain.Task, error) {
	var tasks []*domain.Task
	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM jobs WHERE job_id = $1)`, string(jobID)).Scan(&exists); err != nil {
			return mapPGError(err)
		}
		if !exists {
			return fmt.Errorf("%w: %q", store.ErrJobNotFound, jobID)
		}

		var err error
		tasks, _, err = listJobTasksSliceTx(ctx, tx, jobID, 0, 0)
		return err
	})
	return tasks, err
}

func listJobTasksSliceTx(ctx context.Context, tx pgx.Tx, jobID domain.JobID, offset, limit int) ([]*domain.Task, bool, error) {
	query := `
		SELECT task_id, ordinal, workload, input_json, state,
		       current_attempt_id, attempt_count, retry_ready_at,
		       last_failure_code, last_failure_message, last_failure_retryable,
		       result_json, failure_code, failure_message, failure_retryable,
		       created_at, completed_at
		FROM tasks
		WHERE job_id = $1
		ORDER BY ordinal ASC, task_id ASC
	`
	args := []any{string(jobID)}
	if limit > 0 {
		query += ` LIMIT $2 OFFSET $3`
		args = append(args, limit+1, offset)
	} else if offset > 0 {
		query += ` OFFSET $2`
		args = append(args, offset)
	}

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, false, mapPGError(err)
	}
	defer rows.Close()

	var tasks []*domain.Task
	for rows.Next() {
		var tid, workloadStr, stateStr string
		var ordinal int
		var inputJSON, resultJSON []byte
		var currentAttemptID *string
		var attemptCount int32
		var retryReadyAt, completedAt *time.Time
		var createdAt time.Time
		var lfc, lfm, fc, fm *string
		var lfr, fr *bool

		if err := rows.Scan(
			&tid, &ordinal, &workloadStr, &inputJSON, &stateStr,
			&currentAttemptID, &attemptCount, &retryReadyAt,
			&lfc, &lfm, &lfr,
			&resultJSON, &fc, &fm, &fr,
			&createdAt, &completedAt,
		); err != nil {
			return nil, false, mapPGError(err)
		}

		state, err := parseTaskState(stateStr)
		if err != nil {
			return nil, false, err
		}
		workloadID := domain.WorkloadID(workloadStr)
		in, err := decodeTaskInput(workloadID, inputJSON)
		if err != nil {
			return nil, false, err
		}
		res, err := decodeTaskResult(workloadID, resultJSON)
		if err != nil {
			return nil, false, err
		}

		t := &domain.Task{
			ID:           domain.TaskID(tid),
			JobID:        jobID,
			Ordinal:      ordinal,
			Workload:     workloadID,
			Input:        in,
			State:        state,
			AttemptCount: attemptCount,
			RetryReadyAt: utcPtr(retryReadyAt),
			LastFailure:  nullableToFailure(lfc, lfm, lfr),
			Result:       res,
			Failure:      nullableToFailure(fc, fm, fr),
			CreatedAt:    createdAt.UTC(),
			CompletedAt:  utcPtr(completedAt),
		}
		if currentAttemptID != nil {
			t.CurrentAttemptID = domain.AttemptID(*currentAttemptID)
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, false, mapPGError(err)
	}

	truncated := false
	if limit > 0 && len(tasks) > limit {
		truncated = true
		tasks = tasks[:limit]
	}

	// Populate AttemptHistory for the returned tasks.
	if len(tasks) > 0 {
		taskIDs := make([]string, len(tasks))
		byID := make(map[domain.TaskID]*domain.Task, len(tasks))
		for i, t := range tasks {
			taskIDs[i] = string(t.ID)
			byID[t.ID] = t
		}
		attRows, err := tx.Query(ctx, `
			SELECT task_id, attempt_id
			FROM attempts
			WHERE task_id = ANY($1)
			ORDER BY task_id ASC, attempt_number ASC
		`, taskIDs)
		if err != nil {
			return nil, false, mapPGError(err)
		}
		for attRows.Next() {
			var tid, aid string
			if err := attRows.Scan(&tid, &aid); err != nil {
				attRows.Close()
				return nil, false, mapPGError(err)
			}
			if t := byID[domain.TaskID(tid)]; t != nil {
				t.AttemptHistory = append(t.AttemptHistory, domain.AttemptID(aid))
			}
		}
		if err := attRows.Err(); err != nil {
			attRows.Close()
			return nil, false, mapPGError(err)
		}
		attRows.Close()
	}

	return tasks, truncated, nil
}

// TransitionJob enforces lifecycle transition rules for a job.
func (s *PostgresStore) TransitionJob(id domain.JobID, to domain.JobState, failure *domain.Failure) error {
	return s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var stateStr string
		if err := tx.QueryRow(ctx, `SELECT state FROM jobs WHERE job_id = $1 FOR UPDATE`, string(id)).Scan(&stateStr); err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrJobNotFound, id)
			}
			return mapPGError(err)
		}
		from, err := parseJobState(stateStr)
		if err != nil {
			return err
		}
		if err := domain.ValidateJobTransition(from, to); err != nil {
			return err
		}
		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		var completedAt *time.Time
		if to.IsTerminal() {
			completedAt = &now
		}
		fc, fm, fr := failureToNullable(failure)
		if to != domain.JobStateFailed && to != domain.JobStateCancelled {
			fc, fm, fr = nil, nil, nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE jobs
			SET state = $2,
			    failure_code = $3,
			    failure_message = $4,
			    failure_retryable = $5,
			    updated_at = $6,
			    completed_at = COALESCE($7, completed_at)
			WHERE job_id = $1
		`, string(id), to.String(), fc, fm, fr, now, completedAt); err != nil {
			return mapPGError(err)
		}
		return refreshJobProgressTx(ctx, tx, id)
	})
}

// TransitionTask enforces lifecycle transition rules for a task.
func (s *PostgresStore) TransitionTask(id domain.TaskID, to domain.TaskState, attemptID domain.AttemptID, failure *domain.Failure) error {
	return s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var jobID, stateStr string
		var attemptCount int32
		if err := tx.QueryRow(ctx, `
			SELECT job_id, state, attempt_count FROM tasks WHERE task_id = $1 FOR UPDATE
		`, string(id)).Scan(&jobID, &stateStr, &attemptCount); err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrTaskNotFound, id)
			}
			return mapPGError(err)
		}
		from, err := parseTaskState(stateStr)
		if err != nil {
			return err
		}
		if err := domain.ValidateTaskTransition(from, to); err != nil {
			return err
		}
		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		var curAtt *string
		if attemptID != "" {
			a := string(attemptID)
			curAtt = &a
		}
		if to == domain.TaskStateLeased {
			attemptCount++
		}
		var completedAt *time.Time
		if to.IsTerminal() {
			completedAt = &now
		}
		fc, fm, fr := failureToNullable(failure)
		if _, err := tx.Exec(ctx, `
			UPDATE tasks
			SET state = $2,
			    current_attempt_id = CASE WHEN $3::TEXT IS NOT NULL THEN $3::TEXT ELSE current_attempt_id END,
			    attempt_count = $4,
			    failure_code = COALESCE($5, failure_code),
			    failure_message = COALESCE($6, failure_message),
			    failure_retryable = COALESCE($7, failure_retryable),
			    completed_at = COALESCE($8, completed_at)
			WHERE task_id = $1
		`, string(id), to.String(), curAtt, attemptCount, fc, fm, fr, completedAt); err != nil {
			return mapPGError(err)
		}
		return refreshJobProgressTx(ctx, tx, domain.JobID(jobID))
	})
}

// RecordTaskResult records a task's output idempotently and transitions it to Completed.
func (s *PostgresStore) RecordTaskResult(id domain.TaskID, result domain.TaskResult) error {
	if result == nil {
		return fmt.Errorf("%w: task result must not be nil", store.ErrInvalidStoreInput)
	}
	return s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var jobID, workloadStr, stateStr string
		var resJSON []byte
		if err := tx.QueryRow(ctx, `
			SELECT job_id, workload, state, result_json FROM tasks WHERE task_id = $1 FOR UPDATE
		`, string(id)).Scan(&jobID, &workloadStr, &stateStr, &resJSON); err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrTaskNotFound, id)
			}
			return mapPGError(err)
		}
		if workloadStr != "" && result.WorkloadID() != domain.WorkloadID(workloadStr) {
			return fmt.Errorf("%w: result workload %q does not match task workload %q", store.ErrInvalidStoreInput, result.WorkloadID(), workloadStr)
		}
		state, err := parseTaskState(stateStr)
		if err != nil {
			return err
		}
		if state == domain.TaskStateCompleted {
			existing, err := decodeTaskResult(domain.WorkloadID(workloadStr), resJSON)
			if err != nil {
				return err
			}
			if existing != nil && existing.Equal(result) {
				return nil
			}
			return fmt.Errorf("%w: task %q already completed with a different result", store.ErrConflictingResult, id)
		}
		if err := domain.ValidateTaskTransition(state, domain.TaskStateCompleted); err != nil {
			return err
		}
		enc, err := encodeTaskResult(result)
		if err != nil {
			return err
		}
		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tasks
			SET state = 'completed',
			    result_json = $2,
			    failure_code = NULL,
			    failure_message = NULL,
			    failure_retryable = NULL,
			    completed_at = $3
			WHERE task_id = $1
		`, string(id), enc, now); err != nil {
			return mapPGError(err)
		}
		return refreshJobProgressTx(ctx, tx, domain.JobID(jobID))
	})
}

// RecordTaskFailure transitions a task to Failed and records typed failure details.
func (s *PostgresStore) RecordTaskFailure(id domain.TaskID, failure *domain.Failure) error {
	if failure == nil {
		return fmt.Errorf("%w: task failure must not be nil", store.ErrInvalidStoreInput)
	}
	return s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var jobID, stateStr string
		if err := tx.QueryRow(ctx, `
			SELECT job_id, state FROM tasks WHERE task_id = $1 FOR UPDATE
		`, string(id)).Scan(&jobID, &stateStr); err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrTaskNotFound, id)
			}
			return mapPGError(err)
		}
		state, err := parseTaskState(stateStr)
		if err != nil {
			return err
		}
		if err := domain.ValidateTaskTransition(state, domain.TaskStateFailed); err != nil {
			return err
		}
		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		fc, fm, fr := failureToNullable(failure)
		if _, err := tx.Exec(ctx, `
			UPDATE tasks
			SET state = 'failed',
			    result_json = NULL,
			    failure_code = $2,
			    failure_message = $3,
			    failure_retryable = $4,
			    completed_at = $5
			WHERE task_id = $1
		`, string(id), fc, fm, fr, now); err != nil {
			return mapPGError(err)
		}
		return refreshJobProgressTx(ctx, tx, domain.JobID(jobID))
	})
}

// FinalizeJob validates that all tasks are completed and stores the final aggregated job result.
func (s *PostgresStore) FinalizeJob(id domain.JobID, result domain.JobResult) error {
	if result == nil {
		return fmt.Errorf("%w: job result must not be nil", store.ErrInvalidStoreInput)
	}
	return s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var workloadStr, stateStr string
		if err := tx.QueryRow(ctx, `SELECT workload, state FROM jobs WHERE job_id = $1 FOR UPDATE`, string(id)).Scan(&workloadStr, &stateStr); err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrJobNotFound, id)
			}
			return mapPGError(err)
		}
		if workloadStr != "" && result.WorkloadID() != domain.WorkloadID(workloadStr) {
			return fmt.Errorf("%w: job result workload %q does not match job workload %q", store.ErrInvalidStoreInput, result.WorkloadID(), workloadStr)
		}
		state, err := parseJobState(stateStr)
		if err != nil {
			return err
		}
		if err := domain.ValidateJobTransition(state, domain.JobStateCompleted); err != nil {
			return err
		}
		var incomplete int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::INT FROM tasks WHERE job_id = $1 AND (state != 'completed' OR result_json IS NULL)
		`, string(id)).Scan(&incomplete); err != nil {
			return mapPGError(err)
		}
		if incomplete > 0 {
			return fmt.Errorf("%w: job %q has incomplete tasks", store.ErrIncompleteJob, id)
		}
		enc, err := encodeJobResult(result)
		if err != nil {
			return err
		}
		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE jobs
			SET state = 'completed',
			    result_json = $2,
			    failure_code = NULL,
			    failure_message = NULL,
			    failure_retryable = NULL,
			    updated_at = $3,
			    completed_at = $3
			WHERE job_id = $1
		`, string(id), enc, now); err != nil {
			return mapPGError(err)
		}
		return refreshJobProgressTx(ctx, tx, id)
	})
}

// CancelJob atomically cancels a job, prevents new task claims, and revokes unfinished attempts.
func (s *PostgresStore) CancelJob(jobID domain.JobID, reason string) (*domain.Job, error) {
	job, _, err := s.cancelJobInternal(jobID, "", false, reason)
	return job, err
}

// CancelJobForOwner atomically cancels a job only if owned by ownerID.
// Non-owned jobs return ErrJobNotFound to prevent job ID enumeration.
func (s *PostgresStore) CancelJobForOwner(jobID domain.JobID, ownerID domain.PrincipalID, reason string) (*domain.Job, error) {
	job, _, err := s.CancelJobForOwnerWithOutcome(jobID, ownerID, reason)
	return job, err
}

// CancelJobForOwnerWithOutcome atomically cancels a job only if owned by ownerID and reports
// whether this committed transaction actually transitioned the job into the cancelled state.
func (s *PostgresStore) CancelJobForOwnerWithOutcome(jobID domain.JobID, ownerID domain.PrincipalID, reason string) (*domain.Job, bool, error) {
	if jobID == "" {
		return nil, false, fmt.Errorf("%w: job_id must not be empty", store.ErrInvalidStoreInput)
	}
	if ownerID == "" {
		return nil, false, fmt.Errorf("%w: %q", store.ErrJobNotFound, jobID)
	}
	return s.cancelJobInternal(jobID, ownerID, true, reason)
}

func (s *PostgresStore) cancelJobInternal(jobID domain.JobID, ownerID domain.PrincipalID, checkOwner bool, reason string) (*domain.Job, bool, error) {
	if jobID == "" {
		return nil, false, fmt.Errorf("%w: job_id must not be empty", store.ErrInvalidStoreInput)
	}

	var out *domain.Job
	var transitioned bool
	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var dbOwnerID, stateStr string
		if err := tx.QueryRow(ctx, `SELECT owner_id, state FROM jobs WHERE job_id = $1 FOR UPDATE`, string(jobID)).Scan(&dbOwnerID, &stateStr); err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrJobNotFound, jobID)
			}
			return mapPGError(err)
		}
		if checkOwner && domain.PrincipalID(dbOwnerID) != ownerID {
			return fmt.Errorf("%w: %q", store.ErrJobNotFound, jobID)
		}
		state, err := parseJobState(stateStr)
		if err != nil {
			return err
		}
		if state == domain.JobStateCancelled {
			j, err := getJobTx(ctx, tx, jobID)
			if err != nil {
				return err
			}
			out = j
			return nil
		}
		if err := domain.ValidateJobTransition(state, domain.JobStateCancelled); err != nil {
			return err
		}

		if reason == "" {
			reason = "cancelled by client"
		}
		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		failure := &domain.Failure{
			Code:    domain.FailureCodeCancelled,
			Message: reason,
		}
		fc, fm, fr := failureToNullable(failure)

		rows, err := tx.Query(ctx, `
			SELECT task_id, state, current_attempt_id
			FROM tasks
			WHERE job_id = $1 AND state NOT IN ('completed', 'failed', 'cancelled')
			FOR UPDATE
		`, string(jobID))
		if err != nil {
			return mapPGError(err)
		}
		type cancelTarget struct {
			taskID    string
			state     string
			attemptID *string
		}
		var targets []cancelTarget
		for rows.Next() {
			var ct cancelTarget
			if err := rows.Scan(&ct.taskID, &ct.state, &ct.attemptID); err != nil {
				rows.Close()
				return mapPGError(err)
			}
			targets = append(targets, ct)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return mapPGError(err)
		}
		rows.Close()

		for _, ct := range targets {
			if ct.state == domain.TaskStateLeased.String() && ct.attemptID != nil {
				if err := revokeAttemptTx(ctx, tx, domain.AttemptID(*ct.attemptID), now, failure); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE tasks
				SET state = 'cancelled',
				    retry_ready_at = NULL,
				    failure_code = $2,
				    failure_message = $3,
				    failure_retryable = $4,
				    completed_at = $5
				WHERE task_id = $1
			`, ct.taskID, fc, fm, fr, now); err != nil {
				return mapPGError(err)
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE jobs
			SET state = 'cancelled',
			    failure_code = $2,
			    failure_message = $3,
			    failure_retryable = $4,
			    updated_at = $5,
			    completed_at = $5
			WHERE job_id = $1
		`, string(jobID), fc, fm, fr, now); err != nil {
			return mapPGError(err)
		}
		if err := refreshJobProgressTx(ctx, tx, jobID); err != nil {
			return err
		}
		j, err := getJobTx(ctx, tx, jobID)
		if err != nil {
			return err
		}
		out = j
		transitioned = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, transitioned, nil
}

// GetJobDetails returns a consistent snapshot of the job, its ordered tasks, and their referenced attempts.
func (s *PostgresStore) GetJobDetails(jobID domain.JobID) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, error) {
	var job *domain.Job
	var tasks []*domain.Task
	var atts map[domain.AttemptID]*domain.Attempt

	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		job, err = getJobTx(ctx, tx, jobID)
		if err != nil {
			return err
		}
		tasks, _, err = listJobTasksSliceTx(ctx, tx, jobID, 0, 0)
		if err != nil {
			return err
		}
		atts, err = loadAttemptsForJobTx(ctx, tx, jobID, job.Workload)
		return err
	})
	return job, tasks, atts, err
}

// GetJobDetailsPage returns a paginated consistent snapshot of the job, a bounded slice of its ordered tasks,
// and only the latest/current attempt metadata needed for TaskStatus reporting.
func (s *PostgresStore) GetJobDetailsPage(jobID domain.JobID, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error) {
	return s.getJobDetailsPageInternal(jobID, "", false, offset, limit)
}

// GetJobDetailsPageForOwner returns a paginated consistent snapshot of the job only if owned by ownerID.
// Non-owned jobs return ErrJobNotFound to prevent job ID enumeration.
func (s *PostgresStore) GetJobDetailsPageForOwner(jobID domain.JobID, ownerID domain.PrincipalID, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error) {
	if offset < 0 || limit < 0 {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: offset and limit must be non-negative", store.ErrInvalidStoreInput)
	}
	if ownerID == "" {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: %q", store.ErrJobNotFound, jobID)
	}
	return s.getJobDetailsPageInternal(jobID, ownerID, true, offset, limit)
}

func (s *PostgresStore) getJobDetailsPageInternal(jobID domain.JobID, ownerID domain.PrincipalID, checkOwner bool, offset, limit int) (*domain.Job, []*domain.Task, map[domain.AttemptID]*domain.Attempt, int, bool, error) {
	if offset < 0 || limit < 0 {
		return nil, nil, nil, 0, false, fmt.Errorf("%w: offset and limit must be non-negative", store.ErrInvalidStoreInput)
	}

	var job *domain.Job
	var tasks []*domain.Task
	var atts map[domain.AttemptID]*domain.Attempt
	var nextOffset int
	var truncated bool

	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		job, err = getJobTx(ctx, tx, jobID)
		if err != nil {
			return err
		}
		if checkOwner && job.OwnerID != ownerID {
			return fmt.Errorf("%w: %q", store.ErrJobNotFound, jobID)
		}
		total := len(job.TaskIDs)
		if offset >= total {
			nextOffset = total
			truncated = false
			return nil
		}
		tasks, truncated, err = listJobTasksSliceTx(ctx, tx, jobID, offset, limit)
		if err != nil {
			return err
		}
		nextOffset = offset + len(tasks)

		seen := make(map[string]struct{})
		var refIDs []string
		for _, t := range tasks {
			for _, attID := range t.AttemptHistory {
				idStr := string(attID)
				if idStr != "" {
					if _, ok := seen[idStr]; !ok {
						seen[idStr] = struct{}{}
						refIDs = append(refIDs, idStr)
					}
				}
			}
			if t.CurrentAttemptID != "" {
				idStr := string(t.CurrentAttemptID)
				if _, ok := seen[idStr]; !ok {
					seen[idStr] = struct{}{}
					refIDs = append(refIDs, idStr)
				}
			}
		}
		atts, err = loadAttemptsByIDsTx(ctx, tx, refIDs, job.Workload)
		return err
	})
	return job, tasks, atts, nextOffset, truncated, err
}

func loadAttemptsForJobTx(ctx context.Context, tx pgx.Tx, jobID domain.JobID, workload domain.WorkloadID) (map[domain.AttemptID]*domain.Attempt, error) {
	rows, err := tx.Query(ctx, `
		SELECT attempt_id, job_id, task_id, attempt_number, principal_id, worker_id, session_id, slot_id, claim_id,
		       state, lease_expires_at, hard_deadline, created_at, updated_at, completed_at,
		       result_json, failure_code, failure_message, failure_retryable,
		       reported_failure_code, reported_failure_message, reported_failure_retryable
		FROM attempts
		WHERE job_id = $1
	`, string(jobID))
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	return scanAttemptsMap(rows, workload)
}

func loadAttemptsByIDsTx(ctx context.Context, tx pgx.Tx, ids []string, workload domain.WorkloadID) (map[domain.AttemptID]*domain.Attempt, error) {
	out := make(map[domain.AttemptID]*domain.Attempt)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT attempt_id, job_id, task_id, attempt_number, principal_id, worker_id, session_id, slot_id, claim_id,
		       state, lease_expires_at, hard_deadline, created_at, updated_at, completed_at,
		       result_json, failure_code, failure_message, failure_retryable,
		       reported_failure_code, reported_failure_message, reported_failure_retryable
		FROM attempts
		WHERE attempt_id = ANY($1)
	`, ids)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	return scanAttemptsMap(rows, workload)
}

func scanAttemptsMap(rows pgx.Rows, workload domain.WorkloadID) (map[domain.AttemptID]*domain.Attempt, error) {
	out := make(map[domain.AttemptID]*domain.Attempt)
	for rows.Next() {
		att, err := scanAttemptRow(rows, workload)
		if err != nil {
			return nil, err
		}
		out[att.ID] = att
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err)
	}
	return out, nil
}

func scanAttemptRow(row pgx.Row, workload domain.WorkloadID) (*domain.Attempt, error) {
	var attID, jobID, taskID, principalID, workerID, sessionID, slotID, claimID, stateStr string
	var attemptNum int32
	var leaseExpiresAt, hardDeadline, createdAt, updatedAt time.Time
	var completedAt *time.Time
	var resJSON []byte
	var fc, fm, rfc, rfm *string
	var fr, rfr *bool

	if err := row.Scan(
		&attID, &jobID, &taskID, &attemptNum, &principalID, &workerID, &sessionID, &slotID, &claimID,
		&stateStr, &leaseExpiresAt, &hardDeadline, &createdAt, &updatedAt, &completedAt,
		&resJSON, &fc, &fm, &fr, &rfc, &rfm, &rfr,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		return nil, mapPGError(err)
	}
	state, err := parseAttemptState(stateStr)
	if err != nil {
		return nil, err
	}
	res, err := decodeTaskResult(workload, resJSON)
	if err != nil {
		return nil, err
	}
	return &domain.Attempt{
		ID:              domain.AttemptID(attID),
		JobID:           domain.JobID(jobID),
		TaskID:          domain.TaskID(taskID),
		AttemptNumber:   attemptNum,
		PrincipalID:     domain.PrincipalID(principalID),
		WorkerID:        domain.WorkerID(workerID),
		SessionID:       domain.SessionID(sessionID),
		SlotID:          domain.SlotID(slotID),
		ClaimID:         domain.ClaimID(claimID),
		State:           state,
		LeaseExpiresAt:  leaseExpiresAt.UTC(),
		HardDeadline:    hardDeadline.UTC(),
		CreatedAt:       createdAt.UTC(),
		UpdatedAt:       updatedAt.UTC(),
		CompletedAt:     utcPtr(completedAt),
		Result:          res,
		Failure:         nullableToFailure(fc, fm, fr),
		ReportedFailure: nullableToFailure(rfc, rfm, rfr),
	}, nil
}
