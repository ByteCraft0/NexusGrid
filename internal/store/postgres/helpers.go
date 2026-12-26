package postgres

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/jackc/pgx/v5"
)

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

func (s *PostgresStore) maxAttemptHistoryForPolicy(policy config.RetryPolicy) int {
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

func (s *PostgresStore) maxClaimRecordsForPolicy(policy config.RetryPolicy) int {
	if s.limits.MaxClaimRecords > 0 {
		return s.limits.MaxClaimRecords
	}
	return s.maxAttemptHistoryForPolicy(policy)
}

func (s *PostgresStore) maxRegistrationRecords() int {
	if s.limits.MaxRegistrationRecords > 0 {
		return s.limits.MaxRegistrationRecords
	}
	return 1024
}

func dbNowTx(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return time.Time{}, mapPGError(err)
	}
	return now.UTC(), nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func lockStorePolicyTx(ctx context.Context, tx pgx.Tx, forUpdate bool) (config.RetryPolicy, error) {
	clause := "FOR SHARE"
	if forUpdate {
		clause = "FOR UPDATE"
	}
	var maxAttempts int
	var delaysMS []int64
	if err := tx.QueryRow(ctx, `
		SELECT max_attempts, retry_delays_ms
		FROM store_policy
		WHERE id = 1 `+clause,
	).Scan(&maxAttempts, &delaysMS); err != nil {
		if err == pgx.ErrNoRows {
			return config.RetryPolicy{}, fmt.Errorf("%w: store_policy row missing", store.ErrCorruptStoreState)
		}
		return config.RetryPolicy{}, mapPGError(err)
	}
	delays := make([]time.Duration, len(delaysMS))
	for i, ms := range delaysMS {
		delays[i] = time.Duration(ms) * time.Millisecond
	}
	policy := config.RetryPolicy{
		MaxAttempts: maxAttempts,
		RetryDelays: delays,
	}
	if err := policy.Validate(); err != nil {
		return config.RetryPolicy{}, fmt.Errorf("%w: invalid persisted store_policy: %v", store.ErrCorruptStoreState, err)
	}
	return policy, nil
}

func nextSequenceTx(ctx context.Context, tx pgx.Tx, name string) (int64, error) {
	var cur int64
	if err := tx.QueryRow(ctx, `
		SELECT next_val FROM id_sequences WHERE name = $1 FOR UPDATE
	`, name).Scan(&cur); err != nil {
		if err == pgx.ErrNoRows {
			return 0, fmt.Errorf("%w: missing id_sequences row %q", store.ErrCorruptStoreState, name)
		}
		return 0, mapPGError(err)
	}
	if cur < 0 {
		return 0, fmt.Errorf("%w: negative id_sequences value %d for %q", store.ErrCorruptStoreState, cur, name)
	}
	if cur >= math.MaxInt64 {
		return 0, fmt.Errorf("%w: sequence %q exhausted", store.ErrResourceLimitExceeded, name)
	}
	var next int64
	if err := tx.QueryRow(ctx, `
		UPDATE id_sequences
		SET next_val = next_val + 1
		WHERE name = $1
		RETURNING next_val
	`, name).Scan(&next); err != nil {
		return 0, mapPGError(err)
	}
	return next, nil
}

func reservedRecoveryObligationsTx(ctx context.Context, tx pgx.Tx, maxAttempts int) (int, error) {
	if maxAttempts <= 0 {
		return 0, nil
	}
	var reserved int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(GREATEST($1 - t.attempt_count, 0)), 0)
		FROM tasks t
		JOIN jobs j ON t.job_id = j.job_id
		WHERE j.state IN ('pending', 'running')
		  AND t.state IN ('pending', 'leased')
	`, maxAttempts).Scan(&reserved); err != nil {
		return 0, mapPGError(err)
	}
	if reserved > math.MaxInt {
		return math.MaxInt, nil
	}
	return int(reserved), nil
}

func refreshJobProgressTx(ctx context.Context, tx pgx.Tx, jobID domain.JobID) error {
	_, err := tx.Exec(ctx, `
		UPDATE jobs j
		SET total_tasks = agg.total_tasks,
		    pending_tasks = agg.pending_tasks,
		    leased_tasks = agg.leased_tasks,
		    completed_tasks = agg.completed_tasks,
		    failed_tasks = agg.failed_tasks,
		    cancelled_tasks = agg.cancelled_tasks,
		    retrying_tasks = agg.retrying_tasks,
		    total_attempts = agg.total_attempts
		FROM (
			SELECT
				COUNT(*)::INT AS total_tasks,
				COUNT(*) FILTER (WHERE state = 'pending')::INT AS pending_tasks,
				COUNT(*) FILTER (WHERE state = 'leased')::INT AS leased_tasks,
				COUNT(*) FILTER (WHERE state = 'completed')::INT AS completed_tasks,
				COUNT(*) FILTER (WHERE state = 'failed')::INT AS failed_tasks,
				COUNT(*) FILTER (WHERE state = 'cancelled')::INT AS cancelled_tasks,
				COUNT(*) FILTER (WHERE state = 'pending' AND attempt_count > 0)::INT AS retrying_tasks,
				COALESCE(SUM(attempt_count), 0)::INT AS total_attempts
			FROM tasks
			WHERE job_id = $1
		) agg
		WHERE j.job_id = $1
	`, string(jobID))
	return mapPGError(err)
}

func releaseSlotTx(ctx context.Context, tx pgx.Tx, sessionID domain.SessionID, slotID domain.SlotID, attemptID domain.AttemptID) error {
	tag, err := tx.Exec(ctx, `
		DELETE FROM worker_slots
		WHERE session_id = $1 AND slot_id = $2 AND attempt_id = $3
	`, string(sessionID), string(slotID), string(attemptID))
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE worker_sessions
			SET occupied_slots = GREATEST(occupied_slots - 1, 0)
			WHERE session_id = $1
		`, string(sessionID)); err != nil {
			return mapPGError(err)
		}
	}
	return nil
}

func (s *PostgresStore) expireAttemptTx(ctx context.Context, tx pgx.Tx, attemptID domain.AttemptID, now time.Time, code domain.FailureCode, msg string) (bool, error) {
	var taskID, jobID, sessionID, slotID, stateStr string
	err := tx.QueryRow(ctx, `
		SELECT task_id, job_id, session_id, slot_id, state
		FROM attempts
		WHERE attempt_id = $1
		FOR UPDATE
	`, string(attemptID)).Scan(&taskID, &jobID, &sessionID, &slotID, &stateStr)
	if err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, mapPGError(err)
	}
	if stateStr != domain.AttemptStateActive.String() {
		return false, nil
	}

	classification := domain.ClassifyFailure(&domain.Failure{Code: code, Message: msg})
	fail := &domain.Failure{
		Code:      classification.Code,
		Message:   msg,
		Retryable: classification.Retryable,
	}
	fc, fm, fr := failureToNullable(fail)

	if _, err := tx.Exec(ctx, `
		UPDATE attempts
		SET state = 'expired',
		    failure_code = $2,
		    failure_message = $3,
		    failure_retryable = $4,
		    completed_at = $5,
		    updated_at = $5
		WHERE attempt_id = $1
	`, string(attemptID), fc, fm, fr, now.UTC()); err != nil {
		return false, mapPGError(err)
	}

	if err := releaseSlotTx(ctx, tx, domain.SessionID(sessionID), domain.SlotID(slotID), attemptID); err != nil {
		return false, err
	}

	return s.handleTaskFailureTx(ctx, tx, domain.TaskID(taskID), attemptID, fail, now)
}

func (s *PostgresStore) handleTaskFailureTx(ctx context.Context, tx pgx.Tx, taskID domain.TaskID, attemptID domain.AttemptID, classified *domain.Failure, now time.Time) (bool, error) {
	var jobID, taskStateStr string
	var currentAttemptID *string
	var attemptCount int32
	err := tx.QueryRow(ctx, `
		SELECT job_id, state, current_attempt_id, attempt_count
		FROM tasks
		WHERE task_id = $1
		FOR UPDATE
	`, string(taskID)).Scan(&jobID, &taskStateStr, &currentAttemptID, &attemptCount)
	if err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, mapPGError(err)
	}

	taskState, err := parseTaskState(taskStateStr)
	if err != nil {
		return false, err
	}
	if taskState.IsTerminal() {
		return false, refreshJobProgressTx(ctx, tx, domain.JobID(jobID))
	}
	if currentAttemptID == nil || domain.AttemptID(*currentAttemptID) != attemptID {
		return false, refreshJobProgressTx(ctx, tx, domain.JobID(jobID))
	}

	var jobStateStr string
	if err := tx.QueryRow(ctx, `
		SELECT state FROM jobs WHERE job_id = $1 FOR UPDATE
	`, jobID).Scan(&jobStateStr); err != nil {
		return false, mapPGError(err)
	}
	jobState, err := parseJobState(jobStateStr)
	if err != nil {
		return false, err
	}
	if jobState.IsTerminal() {
		return false, refreshJobProgressTx(ctx, tx, domain.JobID(jobID))
	}

	fc, fm, fr := failureToNullable(classified)
	if classified != nil && classified.Retryable {
		policy, err := lockStorePolicyTx(ctx, tx, false)
		if err != nil {
			return false, err
		}
		if retryAt, ok := policy.NextRetryAt(now, attemptCount); ok {
			if _, err := tx.Exec(ctx, `
				UPDATE tasks
				SET state = 'pending',
				    current_attempt_id = NULL,
				    retry_ready_at = $2,
				    last_failure_code = $3,
				    last_failure_message = $4,
				    last_failure_retryable = $5,
				    failure_code = NULL,
				    failure_message = NULL,
				    failure_retryable = NULL
				WHERE task_id = $1
			`, string(taskID), retryAt.UTC(), fc, fm, fr); err != nil {
				return false, mapPGError(err)
			}
			if _, err := tx.Exec(ctx, `UPDATE jobs SET updated_at = $2 WHERE job_id = $1`, jobID, now.UTC()); err != nil {
				return false, mapPGError(err)
			}
			return false, refreshJobProgressTx(ctx, tx, domain.JobID(jobID))
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE tasks
		SET state = 'failed',
		    current_attempt_id = NULL,
		    retry_ready_at = NULL,
		    last_failure_code = $2,
		    last_failure_message = $3,
		    last_failure_retryable = $4,
		    failure_code = $2,
		    failure_message = $3,
		    failure_retryable = $4,
		    result_json = NULL,
		    completed_at = $5
		WHERE task_id = $1
	`, string(taskID), fc, fm, fr, now.UTC()); err != nil {
		return false, mapPGError(err)
	}

	return failJobAndRevokeRemainingTx(ctx, tx, domain.JobID(jobID), now, classified)
}

func failJobAndRevokeRemainingTx(ctx context.Context, tx pgx.Tx, jobID domain.JobID, now time.Time, failure *domain.Failure) (bool, error) {
	var jobStateStr string
	if err := tx.QueryRow(ctx, `SELECT state FROM jobs WHERE job_id = $1 FOR UPDATE`, string(jobID)).Scan(&jobStateStr); err != nil {
		return false, mapPGError(err)
	}
	jobState, err := parseJobState(jobStateStr)
	if err != nil {
		return false, err
	}
	if jobState.IsTerminal() {
		return false, refreshJobProgressTx(ctx, tx, jobID)
	}

	revokeFail := &domain.Failure{
		Code:    domain.FailureCodeCancelled,
		Message: "job failed",
	}
	rc, rm, rr := failureToNullable(revokeFail)

	rows, err := tx.Query(ctx, `
		SELECT task_id, state, current_attempt_id
		FROM tasks
		WHERE job_id = $1 AND state NOT IN ('completed', 'failed', 'cancelled')
		FOR UPDATE
	`, string(jobID))
	if err != nil {
		return false, mapPGError(err)
	}
	type pendingTask struct {
		taskID    string
		state     string
		attemptID *string
	}
	var toCancel []pendingTask
	for rows.Next() {
		var pt pendingTask
		if err := rows.Scan(&pt.taskID, &pt.state, &pt.attemptID); err != nil {
			rows.Close()
			return false, mapPGError(err)
		}
		toCancel = append(toCancel, pt)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, mapPGError(err)
	}
	rows.Close()

	for _, pt := range toCancel {
		if pt.state == domain.TaskStateLeased.String() && pt.attemptID != nil {
			if err := revokeAttemptTx(ctx, tx, domain.AttemptID(*pt.attemptID), now, revokeFail); err != nil {
				return false, err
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
		`, pt.taskID, rc, rm, rr, now.UTC()); err != nil {
			return false, mapPGError(err)
		}
	}

	fc, fm, fr := failureToNullable(failure)
	if _, err := tx.Exec(ctx, `
		UPDATE jobs
		SET state = 'failed',
		    failure_code = $2,
		    failure_message = $3,
		    failure_retryable = $4,
		    updated_at = $5,
		    completed_at = $5
		WHERE job_id = $1
	`, string(jobID), fc, fm, fr, now.UTC()); err != nil {
		return false, mapPGError(err)
	}
	return true, refreshJobProgressTx(ctx, tx, jobID)
}

func revokeAttemptTx(ctx context.Context, tx pgx.Tx, attemptID domain.AttemptID, now time.Time, failure *domain.Failure) error {
	var sessionID, slotID, stateStr string
	err := tx.QueryRow(ctx, `
		SELECT session_id, slot_id, state
		FROM attempts
		WHERE attempt_id = $1
		FOR UPDATE
	`, string(attemptID)).Scan(&sessionID, &slotID, &stateStr)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return mapPGError(err)
	}
	if stateStr != domain.AttemptStateActive.String() {
		return nil
	}
	fc, fm, fr := failureToNullable(failure)
	if _, err := tx.Exec(ctx, `
		UPDATE attempts
		SET state = 'revoked',
		    failure_code = $2,
		    failure_message = $3,
		    failure_retryable = $4,
		    completed_at = $5,
		    updated_at = $5
		WHERE attempt_id = $1
	`, string(attemptID), fc, fm, fr, now.UTC()); err != nil {
		return mapPGError(err)
	}
	return releaseSlotTx(ctx, tx, domain.SessionID(sessionID), domain.SlotID(slotID), attemptID)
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

func workloadsToStrings(in []domain.WorkloadID) []string {
	out := make([]string, len(in))
	for i, w := range in {
		out[i] = string(w)
	}
	return out
}

func stringsToWorkloads(in []string) []domain.WorkloadID {
	out := make([]domain.WorkloadID, len(in))
	for i, s := range in {
		out[i] = domain.WorkloadID(s)
	}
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

const defaultWorkerPrincipalID = domain.PrincipalID("loopback:worker")

func normalizeWorkerPrincipal(p domain.PrincipalID) domain.PrincipalID {
	if p == "" {
		return defaultWorkerPrincipalID
	}
	return p
}

func validateActiveSessionTx(ctx context.Context, tx pgx.Tx, principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration, s *PostgresStore) (*domain.WorkerSession, time.Time, error) {
	principalID = normalizeWorkerPrincipal(principalID)
	var dbSessionID, statusStr string
	var workloadsStr []string
	var totalSlots, occupiedSlots int32
	var registeredAt, lastHB time.Time

	err := tx.QueryRow(ctx, `
		SELECT session_id, supported_workloads, total_slots, occupied_slots, status, registered_at, last_heartbeat_at
		FROM worker_sessions
		WHERE principal_id = $1 AND worker_id = $2
		FOR UPDATE
	`, string(principalID), string(workerID)).Scan(&dbSessionID, &workloadsStr, &totalSlots, &occupiedSlots, &statusStr, &registeredAt, &lastHB)
	if err != nil {
		if err == pgx.ErrNoRows {
			var ownerPrincipal, ownerWorkerID string
			if ownerErr := tx.QueryRow(ctx, `SELECT principal_id, worker_id FROM worker_sessions WHERE session_id = $1`, string(sessionID)).Scan(&ownerPrincipal, &ownerWorkerID); ownerErr == nil &&
				(domain.PrincipalID(ownerPrincipal) != principalID || domain.WorkerID(ownerWorkerID) != workerID) {
				return nil, time.Time{}, fmt.Errorf("%w: session %q belongs to another worker", store.ErrUnauthorized, sessionID)
			}
			return nil, time.Time{}, fmt.Errorf("%w: session %q for worker %q", store.ErrWorkerNotFound, sessionID, workerID)
		}
		return nil, time.Time{}, mapPGError(err)
	}

	if domain.SessionID(dbSessionID) != sessionID {
		var ownerPrincipal, ownerWorkerID string
		if ownerErr := tx.QueryRow(ctx, `SELECT principal_id, worker_id FROM worker_sessions WHERE session_id = $1`, string(sessionID)).Scan(&ownerPrincipal, &ownerWorkerID); ownerErr == nil &&
			(domain.PrincipalID(ownerPrincipal) != principalID || domain.WorkerID(ownerWorkerID) != workerID) {
			return nil, time.Time{}, fmt.Errorf("%w: session %q belongs to another worker", store.ErrUnauthorized, sessionID)
		}
		return nil, time.Time{}, fmt.Errorf("%w: worker %q session %q", store.ErrWorkerNotFound, workerID, sessionID)
	}
	status, err := parseSessionStatus(statusStr)
	if err != nil {
		return nil, time.Time{}, err
	}
	if status != domain.SessionStatusActive {
		return nil, time.Time{}, fmt.Errorf("%w: session %q is %s", store.ErrSessionInactive, sessionID, status)
	}

	now, err := dbNowTx(ctx, tx)
	if err != nil {
		return nil, time.Time{}, err
	}
	if sessionTimeout > 0 && now.Sub(lastHB) > sessionTimeout {
		if _, err := tx.Exec(ctx, `
			UPDATE worker_sessions SET status = 'inactive' WHERE principal_id = $1 AND worker_id = $2
		`, string(principalID), string(workerID)); err != nil {
			return nil, time.Time{}, mapPGError(err)
		}
		if _, _, err := s.expireSessionAttemptsTx(ctx, tx, sessionID, now, "worker session timed out"); err != nil {
			return nil, time.Time{}, err
		}
		return nil, time.Time{}, fmt.Errorf("%w: session %q timed out", store.ErrSessionInactive, sessionID)
	}

	return &domain.WorkerSession{
		PrincipalID:        principalID,
		WorkerID:           workerID,
		SessionID:          sessionID,
		SupportedWorkloads: stringsToWorkloads(workloadsStr),
		TotalSlots:         totalSlots,
		OccupiedSlots:      occupiedSlots,
		Status:             status,
		RegisteredAt:       registeredAt.UTC(),
		LastHeartbeatAt:    lastHB.UTC(),
	}, now, nil
}

func (s *PostgresStore) expireSessionAttemptsTx(ctx context.Context, tx pgx.Tx, sessionID domain.SessionID, now time.Time, msg string) (int, int, error) {
	rows, err := tx.Query(ctx, `
		SELECT attempt_id
		FROM attempts
		WHERE session_id = $1 AND state = 'active'
		FOR UPDATE
	`, string(sessionID))
	if err != nil {
		return 0, 0, mapPGError(err)
	}
	var attIDs []domain.AttemptID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, 0, mapPGError(err)
		}
		attIDs = append(attIDs, domain.AttemptID(id))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, mapPGError(err)
	}
	rows.Close()

	expired := 0
	failedJobs := 0
	for _, aid := range attIDs {
		fj, err := s.expireAttemptTx(ctx, tx, aid, now, domain.FailureCodeWorkerLost, msg)
		if err != nil {
			return expired, failedJobs, err
		}
		if fj {
			failedJobs++
		}
		expired++
	}
	return expired, failedJobs, nil
}
