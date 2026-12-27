package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/jackc/pgx/v5"
)

// ClaimTask atomically claims the oldest ready compatible pending task for a worker slot.
func (s *PostgresStore) ClaimTask(params store.ClaimTaskParams) (*store.ClaimTaskOutcome, error) {
	if params.WorkerID == "" || params.SessionID == "" || params.SlotID == "" || params.ClaimID == "" {
		return nil, fmt.Errorf("%w: worker_id, session_id, slot_id, and claim_id must not be empty", store.ErrInvalidStoreInput)
	}
	if len(params.SupportedWorkloads) == 0 {
		return nil, fmt.Errorf("%w: supported_workloads must not be empty", store.ErrInvalidStoreInput)
	}
	if params.LeaseDuration <= 0 || params.AttemptDeadline < params.LeaseDuration {
		return nil, fmt.Errorf("%w: invalid lease_duration or attempt_deadline", store.ErrInvalidStoreInput)
	}

	principalID := normalizeWorkerPrincipal(params.PrincipalID)
	reqWorkloads := normalizeWorkloads(params.SupportedWorkloads)
	var outcome *store.ClaimTaskOutcome

	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		policy, err := lockStorePolicyTx(ctx, tx, true)
		if err != nil {
			return err
		}

		sess, now, err := validateActiveSessionTx(ctx, tx, principalID, params.WorkerID, params.SessionID, params.SessionTimeout, s)
		if err != nil {
			return err
		}

		// Idempotent claim replay check.
		var recPrincipalID, recWorkerID, recSessionID, recSlotID, recAttemptID string
		var recWorkloads []string
		err = tx.QueryRow(ctx, `
			SELECT principal_id, worker_id, session_id, slot_id, supported_workloads, attempt_id
			FROM task_claim_requests
			WHERE claim_id = $1
		`, string(params.ClaimID)).Scan(&recPrincipalID, &recWorkerID, &recSessionID, &recSlotID, &recWorkloads, &recAttemptID)
		if err == nil {
			if domain.PrincipalID(recPrincipalID) != principalID || domain.WorkerID(recWorkerID) != params.WorkerID {
				return fmt.Errorf("%w: claim_id %q belongs to another worker", store.ErrUnauthorized, params.ClaimID)
			}
			if domain.SessionID(recSessionID) != params.SessionID ||
				domain.SlotID(recSlotID) != params.SlotID ||
				!equalWorkloads(stringsToWorkloads(recWorkloads), reqWorkloads) {
				return fmt.Errorf("%w: claim_id %q reused with conflicting parameters", store.ErrConflictingClaim, params.ClaimID)
			}
			att, err := getAttemptForUpdateTx(ctx, tx, domain.AttemptID(recAttemptID))
			if err != nil || att.State != domain.AttemptStateActive {
				return fmt.Errorf("%w: claim_id %q attempt is not active", store.ErrClaimRevokedOrExpired, params.ClaimID)
			}
			now, err = dbNowTx(ctx, tx)
			if err != nil {
				return err
			}
			if !now.Before(att.HardDeadline) {
				if _, err := s.expireAttemptTx(ctx, tx, att.ID, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded"); err != nil {
					return err
				}
				return fmt.Errorf("%w: claim_id %q attempt deadline exceeded", store.ErrClaimRevokedOrExpired, params.ClaimID)
			}
			if !now.Before(att.LeaseExpiresAt) {
				if _, err := s.expireAttemptTx(ctx, tx, att.ID, now, domain.FailureCodeLeaseExpired, "task lease expired"); err != nil {
					return err
				}
				return fmt.Errorf("%w: claim_id %q lease expired", store.ErrClaimRevokedOrExpired, params.ClaimID)
			}
			task, err := getTaskTx(ctx, tx, att.TaskID)
			if err != nil {
				return err
			}
			outcome = &store.ClaimTaskOutcome{
				Attempt:      att,
				Task:         task,
				Deduplicated: true,
			}
			return nil
		}
		if err != pgx.ErrNoRows {
			return mapPGError(err)
		}

		// Check slot ownership and lazily expire stale attempt in this slot.
		var oldAttID string
		err = tx.QueryRow(ctx, `
			SELECT attempt_id FROM worker_slots WHERE session_id = $1 AND slot_id = $2 FOR UPDATE
		`, string(params.SessionID), string(params.SlotID)).Scan(&oldAttID)
		if err == nil {
			oldAtt, err := getAttemptForUpdateTx(ctx, tx, domain.AttemptID(oldAttID))
			if err == nil && oldAtt.State == domain.AttemptStateActive {
				if !now.Before(oldAtt.HardDeadline) {
					if _, err := s.expireAttemptTx(ctx, tx, oldAtt.ID, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded"); err != nil {
						return err
					}
				} else if !now.Before(oldAtt.LeaseExpiresAt) {
					if _, err := s.expireAttemptTx(ctx, tx, oldAtt.ID, now, domain.FailureCodeLeaseExpired, "task lease expired"); err != nil {
						return err
					}
				}
			}
			var stillOccupied bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS(SELECT 1 FROM worker_slots WHERE session_id = $1 AND slot_id = $2)
			`, string(params.SessionID), string(params.SlotID)).Scan(&stillOccupied); err != nil {
				return mapPGError(err)
			}
			if stillOccupied {
				return fmt.Errorf("%w: slot %q already owns an active attempt", store.ErrSlotOccupied, params.SlotID)
			}
		} else if err != pgx.ErrNoRows {
			return mapPGError(err)
		}

		// Re-check occupied_slots after any lazy slot expiration.
		var occupiedSlots, totalSlots int32
		if err := tx.QueryRow(ctx, `
			SELECT occupied_slots, total_slots FROM worker_sessions WHERE principal_id = $1 AND worker_id = $2
		`, string(principalID), string(params.WorkerID)).Scan(&occupiedSlots, &totalSlots); err != nil {
			return mapPGError(err)
		}
		if occupiedSlots >= totalSlots {
			return fmt.Errorf("%w: worker %q has no free slots (%d/%d)", store.ErrNoAvailableSlots, params.WorkerID, occupiedSlots, totalSlots)
		}

		var attemptCount, claimCount int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM attempts`).Scan(&attemptCount); err != nil {
			return mapPGError(err)
		}
		if maxAtt := s.maxAttemptHistoryForPolicy(policy); maxAtt > 0 && attemptCount >= maxAtt {
			return fmt.Errorf("%w: maximum attempt history (%d) reached", store.ErrResourceLimitExceeded, maxAtt)
		}
		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM task_claim_requests`).Scan(&claimCount); err != nil {
			return mapPGError(err)
		}
		if maxClaims := s.maxClaimRecordsForPolicy(policy); maxClaims > 0 && claimCount >= maxClaims {
			return fmt.Errorf("%w: maximum claim replay records (%d) reached", store.ErrResourceLimitExceeded, maxClaims)
		}

		var compat []string
		for _, w := range reqWorkloads {
			if containsWorkload(sess.SupportedWorkloads, w) {
				compat = append(compat, string(w))
			}
		}
		if len(compat) == 0 {
			outcome = &store.ClaimTaskOutcome{NoWork: true}
			return nil
		}

		now, err = dbNowTx(ctx, tx)
		if err != nil {
			return err
		}

		var selectedTaskID, selectedJobID string
		err = tx.QueryRow(ctx, `
			SELECT t.task_id, t.job_id
			FROM tasks t
			JOIN jobs j ON t.job_id = j.job_id
			WHERE j.state IN ('pending', 'running')
			  AND j.workload = ANY($1)
			  AND t.state = 'pending'
			  AND (t.retry_ready_at IS NULL OR t.retry_ready_at <= $2)
			  AND ($3 <= 0 OR t.attempt_count < $3)
			ORDER BY j.seq_ord ASC, t.ordinal ASC
			FOR UPDATE OF t SKIP LOCKED
			LIMIT 1
		`, compat, now, policy.MaxAttempts).Scan(&selectedTaskID, &selectedJobID)
		if err != nil {
			if err == pgx.ErrNoRows {
				outcome = &store.ClaimTaskOutcome{NoWork: true}
				return nil
			}
			return mapPGError(err)
		}

		// Lock and verify job state is still active.
		var jobStateStr string
		if err := tx.QueryRow(ctx, `SELECT state FROM jobs WHERE job_id = $1 FOR UPDATE`, selectedJobID).Scan(&jobStateStr); err != nil {
			return mapPGError(err)
		}
		if jobStateStr != domain.JobStatePending.String() && jobStateStr != domain.JobStateRunning.String() {
			outcome = &store.ClaimTaskOutcome{NoWork: true}
			return nil
		}
		if jobStateStr == domain.JobStatePending.String() {
			if _, err := tx.Exec(ctx, `
				UPDATE jobs SET state = 'running', updated_at = $2 WHERE job_id = $1
			`, selectedJobID, now); err != nil {
				return mapPGError(err)
			}
		}

		seq, err := nextSequenceTx(ctx, tx, "attempt")
		if err != nil {
			return err
		}
		attemptID := domain.AttemptID(fmt.Sprintf("%s-attempt-%d", selectedTaskID, seq))

		var attemptNumber int32
		if err := tx.QueryRow(ctx, `
			UPDATE tasks
			SET state = 'leased',
			    current_attempt_id = $2,
			    attempt_count = attempt_count + 1,
			    retry_ready_at = NULL
			WHERE task_id = $1
			RETURNING attempt_count
		`, selectedTaskID, string(attemptID)).Scan(&attemptNumber); err != nil {
			return mapPGError(err)
		}

		leaseExpiresAt := now.Add(params.LeaseDuration)
		hardDeadline := now.Add(params.AttemptDeadline)

		if _, err := tx.Exec(ctx, `
			INSERT INTO attempts (
				attempt_id, job_id, task_id, attempt_number,
				principal_id, worker_id, session_id, slot_id, claim_id,
				state, lease_expires_at, hard_deadline, created_at, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'active', $10, $11, $12, $12)
		`, string(attemptID), selectedJobID, selectedTaskID, attemptNumber,
			string(principalID), string(params.WorkerID), string(params.SessionID), string(params.SlotID), string(params.ClaimID),
			leaseExpiresAt, hardDeadline, now); err != nil {
			return mapPGError(err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO worker_slots (session_id, slot_id, attempt_id, created_at)
			VALUES ($1, $2, $3, $4)
		`, string(params.SessionID), string(params.SlotID), string(attemptID), now); err != nil {
			return mapPGError(err)
		}

		if _, err := tx.Exec(ctx, `
			UPDATE worker_sessions SET occupied_slots = occupied_slots + 1 WHERE principal_id = $1 AND worker_id = $2
		`, string(principalID), string(params.WorkerID)); err != nil {
			return mapPGError(err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO task_claim_requests (
				claim_id, principal_id, worker_id, session_id, slot_id, supported_workloads, attempt_id, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, string(params.ClaimID), string(principalID), string(params.WorkerID), string(params.SessionID), string(params.SlotID),
			workloadsToStrings(reqWorkloads), string(attemptID), now); err != nil {
			return mapPGError(err)
		}

		if err := refreshJobProgressTx(ctx, tx, domain.JobID(selectedJobID)); err != nil {
			return err
		}

		task, err := getTaskTx(ctx, tx, domain.TaskID(selectedTaskID))
		if err != nil {
			return err
		}
		att := &domain.Attempt{
			ID:             attemptID,
			JobID:          domain.JobID(selectedJobID),
			TaskID:         domain.TaskID(selectedTaskID),
			AttemptNumber:  attemptNumber,
			PrincipalID:    principalID,
			WorkerID:       params.WorkerID,
			SessionID:      params.SessionID,
			SlotID:         params.SlotID,
			ClaimID:        params.ClaimID,
			State:          domain.AttemptStateActive,
			LeaseExpiresAt: leaseExpiresAt,
			HardDeadline:   hardDeadline,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		outcome = &store.ClaimTaskOutcome{
			Attempt: att,
			Task:    task,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return outcome, nil
}

// RenewLease explicitly extends an active attempt's lease up to its hard execution deadline in the default loopback principal scope.
func (s *PostgresStore) RenewLease(workerID domain.WorkerID, sessionID domain.SessionID, taskID domain.TaskID, attemptID domain.AttemptID, leaseDuration, sessionTimeout time.Duration) (*domain.Attempt, error) {
	return s.RenewLeaseForPrincipal(defaultWorkerPrincipalID, workerID, sessionID, taskID, attemptID, leaseDuration, sessionTimeout)
}

// RenewLeaseForPrincipal explicitly extends an active attempt's lease up to its hard execution deadline for the given principal.
func (s *PostgresStore) RenewLeaseForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, taskID domain.TaskID, attemptID domain.AttemptID, leaseDuration, sessionTimeout time.Duration) (*domain.Attempt, error) {
	if workerID == "" || sessionID == "" || taskID == "" || attemptID == "" {
		return nil, fmt.Errorf("%w: worker_id, session_id, task_id, and attempt_id must not be empty", store.ErrInvalidStoreInput)
	}
	if leaseDuration <= 0 {
		return nil, fmt.Errorf("%w: lease_duration must be positive", store.ErrInvalidStoreInput)
	}
	principalID = normalizeWorkerPrincipal(principalID)

	var out *domain.Attempt
	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		if _, _, err := validateActiveSessionTx(ctx, tx, principalID, workerID, sessionID, sessionTimeout, s); err != nil {
			return err
		}

		att, err := getAttemptForUpdateTx(ctx, tx, attemptID)
		if err != nil {
			return err
		}
		if att.PrincipalID != principalID || att.WorkerID != workerID {
			return fmt.Errorf("%w: attempt %q belongs to another worker", store.ErrUnauthorized, attemptID)
		}
		if att.TaskID != taskID || att.SessionID != sessionID {
			return fmt.Errorf("%w: attempt %q ownership mismatch", store.ErrAttemptNotActive, attemptID)
		}
		if att.State != domain.AttemptStateActive {
			return fmt.Errorf("%w: attempt %q is in state %s", store.ErrAttemptNotActive, attemptID, att.State)
		}

		var jobStateStr, taskStateStr string
		var curAttemptID *string
		if err := tx.QueryRow(ctx, `SELECT state FROM jobs WHERE job_id = $1 FOR SHARE`, string(att.JobID)).Scan(&jobStateStr); err != nil {
			return mapPGError(err)
		}
		if err := tx.QueryRow(ctx, `SELECT state, current_attempt_id FROM tasks WHERE task_id = $1 FOR SHARE`, string(att.TaskID)).Scan(&taskStateStr, &curAttemptID); err != nil {
			return mapPGError(err)
		}
		if jobStateStr != domain.JobStateRunning.String() ||
			taskStateStr != domain.TaskStateLeased.String() ||
			curAttemptID == nil || domain.AttemptID(*curAttemptID) != attemptID {
			return fmt.Errorf("%w: attempt %q is no longer active on task/job", store.ErrAttemptNotActive, attemptID)
		}

		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		if !now.Before(att.HardDeadline) {
			if _, err := s.expireAttemptTx(ctx, tx, attemptID, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded"); err != nil {
				return err
			}
			return fmt.Errorf("%w: attempt %q hard deadline exceeded", store.ErrAttemptDeadlineExceeded, attemptID)
		}
		if !now.Before(att.LeaseExpiresAt) {
			if _, err := s.expireAttemptTx(ctx, tx, attemptID, now, domain.FailureCodeLeaseExpired, "task lease expired"); err != nil {
				return err
			}
			return fmt.Errorf("%w: attempt %q lease expired", store.ErrLeaseExpired, attemptID)
		}

		newExpiry := now.Add(leaseDuration)
		if newExpiry.After(att.HardDeadline) {
			newExpiry = att.HardDeadline
		}
		if _, err := tx.Exec(ctx, `
			UPDATE attempts SET lease_expires_at = $2, updated_at = $3 WHERE attempt_id = $1
		`, string(attemptID), newExpiry, now); err != nil {
			return mapPGError(err)
		}
		att.LeaseExpiresAt = newExpiry
		att.UpdatedAt = now
		out = att
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReportResult atomically validates ownership, records a task result or failure, releases the slot,
// and aggregates the job result when all tasks have completed.
func (s *PostgresStore) ReportResult(params store.ReportResultParams) (bool, error) {
	dup, _, err := s.ReportResultWithOutcome(params)
	return dup, err
}

// ReportResultWithOutcome atomically validates ownership, records a task result or failure, releases the slot,
// aggregates the job result when all tasks have completed, and reports any committed terminal job transition.
func (s *PostgresStore) ReportResultWithOutcome(params store.ReportResultParams) (bool, store.JobOutcomeTransition, error) {
	if params.WorkerID == "" || params.SessionID == "" || params.TaskID == "" || params.AttemptID == "" {
		return false, store.JobOutcomeNone, fmt.Errorf("%w: worker_id, session_id, task_id, and attempt_id must not be empty", store.ErrInvalidStoreInput)
	}
	if (params.Result == nil && params.Failure == nil) || (params.Result != nil && params.Failure != nil) {
		return false, store.JobOutcomeNone, fmt.Errorf("%w: exactly one of result or failure must be provided", store.ErrInvalidStoreInput)
	}

	principalID := normalizeWorkerPrincipal(params.PrincipalID)
	var duplicate bool
	var outcome store.JobOutcomeTransition
	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := lockStorePolicyTx(ctx, tx, false); err != nil {
			return err
		}
		att, err := getAttemptForUpdateTx(ctx, tx, params.AttemptID)
		if err != nil {
			return err
		}
		if att.PrincipalID != principalID || att.WorkerID != params.WorkerID {
			return fmt.Errorf("%w: attempt %q belongs to another worker", store.ErrUnauthorized, params.AttemptID)
		}
		if att.TaskID != params.TaskID || att.SessionID != params.SessionID {
			return fmt.Errorf("%w: attempt %q ownership mismatch", store.ErrAttemptNotActive, params.AttemptID)
		}

		// Idempotent replay handling for already-accepted outcomes on this attempt.
		switch att.State {
		case domain.AttemptStateCompleted:
			if params.Result != nil && att.Result != nil && att.Result.Equal(params.Result) {
				duplicate = true
				return nil
			}
			return fmt.Errorf("%w: attempt %q already completed with a different outcome", store.ErrConflictingResult, params.AttemptID)
		case domain.AttemptStateFailed:
			if params.Failure != nil && att.Failure != nil {
				if att.ReportedFailure != nil {
					if att.ReportedFailure.Equal(params.Failure) {
						duplicate = true
						return nil
					}
				} else if att.Failure.Equal(params.Failure) {
					duplicate = true
					return nil
				}
			}
			return fmt.Errorf("%w: attempt %q already failed with a different outcome", store.ErrConflictingResult, params.AttemptID)
		case domain.AttemptStateExpired:
			if att.Failure != nil && att.Failure.Code == domain.FailureCodeDeadlineExceeded {
				return fmt.Errorf("%w: attempt %q hard deadline exceeded", store.ErrAttemptDeadlineExceeded, att.ID)
			}
			if att.Failure != nil && att.Failure.Code == domain.FailureCodeLeaseExpired {
				return fmt.Errorf("%w: attempt %q lease expired", store.ErrLeaseExpired, att.ID)
			}
			return fmt.Errorf("%w: attempt %q is in state %s", store.ErrAttemptNotActive, att.ID, att.State)
		case domain.AttemptStateRevoked:
			return fmt.Errorf("%w: attempt %q is in state %s", store.ErrAttemptNotActive, att.ID, att.State)
		}

		var jobStateStr string
		if err := tx.QueryRow(ctx, `SELECT state FROM jobs WHERE job_id = $1 FOR UPDATE`, string(att.JobID)).Scan(&jobStateStr); err != nil {
			return mapPGError(err)
		}
		if jobStateStr != domain.JobStateRunning.String() {
			return fmt.Errorf("%w: job %q is in state %s", store.ErrJobNotActive, att.JobID, jobStateStr)
		}

		var taskStateStr, workloadStr string
		var curAttID *string
		var taskInputJSON []byte
		if err := tx.QueryRow(ctx, `
			SELECT state, current_attempt_id, workload, input_json
			FROM tasks WHERE task_id = $1 FOR UPDATE
		`, string(att.TaskID)).Scan(&taskStateStr, &curAttID, &workloadStr, &taskInputJSON); err != nil {
			return mapPGError(err)
		}
		if att.State != domain.AttemptStateActive ||
			taskStateStr != domain.TaskStateLeased.String() ||
			curAttID == nil || domain.AttemptID(*curAttID) != att.ID {
			return fmt.Errorf("%w: attempt %q is in state %s", store.ErrAttemptNotActive, att.ID, att.State)
		}

		var slotOwner string
		if err := tx.QueryRow(ctx, `
			SELECT attempt_id FROM worker_slots WHERE session_id = $1 AND slot_id = $2 FOR UPDATE
		`, string(att.SessionID), string(att.SlotID)).Scan(&slotOwner); err != nil || domain.AttemptID(slotOwner) != att.ID {
			return fmt.Errorf("%w: slot %q ownership mismatch for attempt %q", store.ErrAttemptNotActive, att.SlotID, att.ID)
		}

		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}
		if !now.Before(att.HardDeadline) {
			if _, err := s.expireAttemptTx(ctx, tx, att.ID, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded"); err != nil {
				return err
			}
			return fmt.Errorf("%w: attempt %q hard deadline exceeded", store.ErrAttemptDeadlineExceeded, att.ID)
		}
		if !now.Before(att.LeaseExpiresAt) {
			if _, err := s.expireAttemptTx(ctx, tx, att.ID, now, domain.FailureCodeLeaseExpired, "task lease expired"); err != nil {
				return err
			}
			return fmt.Errorf("%w: attempt %q lease expired", store.ErrLeaseExpired, att.ID)
		}

		if params.Result != nil {
			taskWorkload := domain.WorkloadID(workloadStr)
			if taskWorkload != "" && params.Result.WorkloadID() != taskWorkload {
				return fmt.Errorf("%w: result workload %q does not match task workload %q", store.ErrInvalidStoreInput, params.Result.WorkloadID(), taskWorkload)
			}
			if params.ValidateResult != nil {
				taskIn, err := decodeTaskInput(taskWorkload, taskInputJSON)
				if err != nil {
					return err
				}
				if err := params.ValidateResult(taskIn, params.Result.Clone()); err != nil {
					return err
				}
			}

			resJSON, err := encodeTaskResult(params.Result)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE attempts
				SET state = 'completed',
				    result_json = $2,
				    completed_at = $3,
				    updated_at = $3
				WHERE attempt_id = $1
			`, string(att.ID), resJSON, now); err != nil {
				return mapPGError(err)
			}
			if err := releaseSlotTx(ctx, tx, att.SessionID, att.SlotID, att.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE tasks
				SET state = 'completed',
				    result_json = $2,
				    failure_code = NULL,
				    failure_message = NULL,
				    failure_retryable = NULL,
				    retry_ready_at = NULL,
				    completed_at = $3
				WHERE task_id = $1
			`, string(att.TaskID), resJSON, now); err != nil {
				return mapPGError(err)
			}
			if err := refreshJobProgressTx(ctx, tx, att.JobID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE jobs SET updated_at = $2 WHERE job_id = $1`, string(att.JobID), now); err != nil {
				return mapPGError(err)
			}

			var incomplete int
			if err := tx.QueryRow(ctx, `
				SELECT COUNT(*)::INT FROM tasks WHERE job_id = $1 AND (state != 'completed' OR result_json IS NULL)
			`, string(att.JobID)).Scan(&incomplete); err != nil {
				return mapPGError(err)
			}
			if incomplete == 0 {
				resRows, err := tx.Query(ctx, `
					SELECT result_json FROM tasks WHERE job_id = $1 ORDER BY ordinal ASC, task_id ASC
				`, string(att.JobID))
				if err != nil {
					return mapPGError(err)
				}
				var results []domain.TaskResult
				for resRows.Next() {
					var raw []byte
					if err := resRows.Scan(&raw); err != nil {
						resRows.Close()
						return mapPGError(err)
					}
					tr, err := decodeTaskResult(taskWorkload, raw)
					if err != nil {
						resRows.Close()
						return err
					}
					results = append(results, tr)
				}
				if err := resRows.Err(); err != nil {
					resRows.Close()
					return mapPGError(err)
				}
				resRows.Close()

				if params.Aggregate == nil {
					return fmt.Errorf("%w: missing aggregator for job %q", store.ErrInvalidStoreInput, att.JobID)
				}
				jobResult, aggErr := params.Aggregate(results)
				if aggErr != nil {
					fail := &domain.Failure{
						Code:    domain.FailureCodeInternal,
						Message: aggErr.Error(),
					}
					fc, fm, fr := failureToNullable(fail)
					if _, err := tx.Exec(ctx, `
						UPDATE jobs
						SET state = 'failed',
						    failure_code = $2,
						    failure_message = $3,
						    failure_retryable = $4,
						    completed_at = $5,
						    updated_at = $5
						WHERE job_id = $1
					`, string(att.JobID), fc, fm, fr, now); err != nil {
						return mapPGError(err)
					}
					return aggErr
				}
				jrJSON, err := encodeJobResult(jobResult)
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
					    completed_at = $3,
					    updated_at = $3
					WHERE job_id = $1
				`, string(att.JobID), jrJSON, now); err != nil {
					return mapPGError(err)
				}
				outcome = store.JobOutcomeCompleted
			}
			return nil
		}

		// Typed failure report: classify via authoritative controller policy.
		classification := domain.ClassifyFailure(params.Failure)
		classifiedFail := &domain.Failure{
			Code:      classification.Code,
			Message:   params.Failure.Message,
			Retryable: classification.Retryable,
		}
		fc, fm, fr := failureToNullable(classifiedFail)
		rfc, rfm, rfr := failureToNullable(params.Failure)

		if _, err := tx.Exec(ctx, `
			UPDATE attempts
			SET state = 'failed',
			    failure_code = $2,
			    failure_message = $3,
			    failure_retryable = $4,
			    reported_failure_code = $5,
			    reported_failure_message = $6,
			    reported_failure_retryable = $7,
			    completed_at = $8,
			    updated_at = $8
			WHERE attempt_id = $1
		`, string(att.ID), fc, fm, fr, rfc, rfm, rfr, now); err != nil {
			return mapPGError(err)
		}
		if err := releaseSlotTx(ctx, tx, att.SessionID, att.SlotID, att.ID); err != nil {
			return err
		}
		failedJob, err := s.handleTaskFailureTx(ctx, tx, att.TaskID, att.ID, classifiedFail, now)
		if err != nil {
			return err
		}
		if failedJob {
			outcome = store.JobOutcomeFailed
		}
		return nil
	})
	if err != nil {
		return false, store.JobOutcomeNone, err
	}
	return duplicate, outcome, nil
}

// GetAttempt returns a copy of the attempt with the given ID.
func (s *PostgresStore) GetAttempt(attemptID domain.AttemptID) (*domain.Attempt, error) {
	var out *domain.Attempt
	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var workloadStr string
		err := tx.QueryRow(ctx, `
			SELECT j.workload
			FROM attempts a
			JOIN jobs j ON a.job_id = j.job_id
			WHERE a.attempt_id = $1
		`, string(attemptID)).Scan(&workloadStr)
		if err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrAttemptNotFound, attemptID)
			}
			return mapPGError(err)
		}
		row := tx.QueryRow(ctx, `
			SELECT attempt_id, job_id, task_id, attempt_number, principal_id, worker_id, session_id, slot_id, claim_id,
			       state, lease_expires_at, hard_deadline, created_at, updated_at, completed_at,
			       result_json, failure_code, failure_message, failure_retryable,
			       reported_failure_code, reported_failure_message, reported_failure_retryable
			FROM attempts
			WHERE attempt_id = $1
		`, string(attemptID))
		att, err := scanAttemptRow(row, domain.WorkloadID(workloadStr))
		if err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("%w: %q", store.ErrAttemptNotFound, attemptID)
			}
			return err
		}
		out = att
		return nil
	})
	return out, err
}

func getAttemptForUpdateTx(ctx context.Context, tx pgx.Tx, attemptID domain.AttemptID) (*domain.Attempt, error) {
	var workloadStr string
	err := tx.QueryRow(ctx, `
		SELECT j.workload
		FROM attempts a
		JOIN jobs j ON a.job_id = j.job_id
		WHERE a.attempt_id = $1
		FOR UPDATE OF a
	`, string(attemptID)).Scan(&workloadStr)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("%w: %q", store.ErrAttemptNotFound, attemptID)
		}
		return nil, mapPGError(err)
	}
	row := tx.QueryRow(ctx, `
		SELECT attempt_id, job_id, task_id, attempt_number, principal_id, worker_id, session_id, slot_id, claim_id,
		       state, lease_expires_at, hard_deadline, created_at, updated_at, completed_at,
		       result_json, failure_code, failure_message, failure_retryable,
		       reported_failure_code, reported_failure_message, reported_failure_retryable
		FROM attempts
		WHERE attempt_id = $1
	`, string(attemptID))
	att, err := scanAttemptRow(row, domain.WorkloadID(workloadStr))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("%w: %q", store.ErrAttemptNotFound, attemptID)
		}
		return nil, err
	}
	return att, nil
}
