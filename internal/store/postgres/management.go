package postgres

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/jackc/pgx/v5"
)

// ListJobsForOwner returns a bounded, stably ordered page of jobs owned by filter.OwnerID.
func (s *PostgresStore) ListJobsForOwner(ctx context.Context, filter store.JobFilter) (*store.ListJobsResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if filter.OwnerID == "" {
		return nil, fmt.Errorf("%w: owner_id is required", store.ErrInvalidStoreInput)
	}
	offset, limit, err := store.NormalizePagination(filter.Offset, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination", store.ErrInvalidStoreInput)
	}

	var out store.ListJobsResult
	err = s.withReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		// 1. Compute state counts for the owner.
		rows, err := tx.Query(ctx, `
			SELECT state, COUNT(*)::INT
			FROM jobs
			WHERE owner_id = $1
			GROUP BY state
		`, string(filter.OwnerID))
		if err != nil {
			return mapPGError(err)
		}
		for rows.Next() {
			var st string
			var cnt int32
			if err := rows.Scan(&st, &cnt); err != nil {
				rows.Close()
				return mapPGError(err)
			}
			out.Counts.Total += cnt
			switch st {
			case domain.JobStatePending.String():
				out.Counts.Pending = cnt
			case domain.JobStateRunning.String():
				out.Counts.Running = cnt
			case domain.JobStateCompleted.String():
				out.Counts.Completed = cnt
			case domain.JobStateFailed.String():
				out.Counts.Failed = cnt
			case domain.JobStateCancelled.String():
				out.Counts.Cancelled = cnt
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return mapPGError(err)
		}
		rows.Close()

		// 2. Build filtered query.
		where := []string{"owner_id = $1"}
		args := []any{string(filter.OwnerID)}
		argIdx := 2

		if filter.State != domain.JobStateUnspecified {
			where = append(where, fmt.Sprintf("state = $%d", argIdx))
			args = append(args, filter.State.String())
			argIdx++
		}
		if q := strings.TrimSpace(filter.Search); q != "" {
			where = append(where, fmt.Sprintf("(job_id ILIKE $%d OR COALESCE(request_id, '') ILIKE $%d OR workload ILIKE $%d)", argIdx, argIdx, argIdx))
			args = append(args, "%"+escapeILIKE(q)+"%")
			argIdx++
		}
		whereClause := strings.Join(where, " AND ")

		countSQL := "SELECT COUNT(*)::INT FROM jobs WHERE " + whereClause
		if err := tx.QueryRow(ctx, countSQL, args...).Scan(&out.TotalCount); err != nil {
			return mapPGError(err)
		}
		if offset >= out.TotalCount {
			out.NextOffset = out.TotalCount
			out.HasMore = false
			return nil
		}

		querySQL := fmt.Sprintf(`
			SELECT job_id, owner_id, request_id, workload, workload_version, input_json, state,
			       total_tasks, pending_tasks, leased_tasks, completed_tasks,
			       failed_tasks, cancelled_tasks, retrying_tasks, total_attempts,
			       result_json, failure_code, failure_message, failure_retryable,
			       created_at, updated_at, completed_at
			FROM jobs
			WHERE %s
			ORDER BY seq_ord DESC, job_id DESC
			LIMIT $%d OFFSET $%d
		`, whereClause, argIdx, argIdx+1)
		queryArgs := append(append([]any(nil), args...), limit, offset)

		jobRows, err := tx.Query(ctx, querySQL, queryArgs...)
		if err != nil {
			return mapPGError(err)
		}
		defer jobRows.Close()

		for jobRows.Next() {
			var jobID, ownerID, workloadStr, workloadVer, stateStr string
			var reqID *string
			var inputJSON, resultJSON []byte
			var totalTasks, pendingTasks, leasedTasks, completedTasks, failedTasks, cancelledTasks, retryingTasks, totalAttempts int32
			var fc, fm *string
			var fr *bool
			var createdAt, updatedAt time.Time
			var completedAt *time.Time

			if err := jobRows.Scan(
				&jobID, &ownerID, &reqID, &workloadStr, &workloadVer, &inputJSON, &stateStr,
				&totalTasks, &pendingTasks, &leasedTasks, &completedTasks,
				&failedTasks, &cancelledTasks, &retryingTasks, &totalAttempts,
				&resultJSON, &fc, &fm, &fr,
				&createdAt, &updatedAt, &completedAt,
			); err != nil {
				return mapPGError(err)
			}
			state, err := parseJobState(stateStr)
			if err != nil {
				return err
			}
			workloadID := domain.WorkloadID(workloadStr)
			in, err := decodeWorkloadInput(workloadID, inputJSON)
			if err != nil {
				return err
			}
			res, err := decodeJobResult(workloadID, resultJSON)
			if err != nil {
				return err
			}
			j := &domain.Job{
				ID:              domain.JobID(jobID),
				OwnerID:         domain.PrincipalID(ownerID),
				Workload:        workloadID,
				WorkloadVersion: workloadVer,
				Input:           in,
				State:           state,
				Result:          res,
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
				CreatedAt: createdAt.UTC(),
				UpdatedAt: updatedAt.UTC(),
			}
			if reqID != nil {
				j.RequestID = domain.RequestID(*reqID)
			}
			if completedAt != nil {
				t := completedAt.UTC()
				j.CompletedAt = &t
			}
			if fc != nil {
				code := parseFailureCode(*fc)
				j.Failure = &domain.Failure{
					Code:      code,
					Message:   derefString(fm),
					Retryable: derefBool(fr),
				}
			}
			out.Jobs = append(out.Jobs, j)
		}
		if err := jobRows.Err(); err != nil {
			return mapPGError(err)
		}
		out.NextOffset = offset + len(out.Jobs)
		out.HasMore = out.NextOffset < out.TotalCount
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListWorkers returns a bounded, stably ordered page of worker sessions for authorized observers.
func (s *PostgresStore) ListWorkers(ctx context.Context, filter store.WorkerFilter) (*store.ListWorkersResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	offset, limit, err := store.NormalizePagination(filter.Offset, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination", store.ErrInvalidStoreInput)
	}

	var out store.ListWorkersResult
	err = s.withReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp() AT TIME ZONE 'UTC'`).Scan(&now); err != nil {
			return mapPGError(err)
		}
		now = now.UTC()

		rows, err := tx.Query(ctx, `
			SELECT principal_id, worker_id, session_id, supported_workloads,
			       total_slots, occupied_slots, status, registered_at, last_heartbeat_at
			FROM worker_sessions
			ORDER BY worker_id ASC, principal_id ASC
		`)
		if err != nil {
			return mapPGError(err)
		}

		var all []store.WorkerView
		for rows.Next() {
			var principalID, workerID, sessionID, statusStr string
			var workloadsStr []string
			var totalSlots, occupiedSlots int32
			var registeredAt, lastHB time.Time
			if err := rows.Scan(&principalID, &workerID, &sessionID, &workloadsStr, &totalSlots, &occupiedSlots, &statusStr, &registeredAt, &lastHB); err != nil {
				rows.Close()
				return mapPGError(err)
			}
			st, err := parseSessionStatus(statusStr)
			if err != nil {
				rows.Close()
				return err
			}
			sess := &domain.WorkerSession{
				PrincipalID:        domain.PrincipalID(principalID),
				WorkerID:           domain.WorkerID(workerID),
				SessionID:          domain.SessionID(sessionID),
				SupportedWorkloads: stringsToWorkloads(workloadsStr),
				TotalSlots:         totalSlots,
				OccupiedSlots:      occupiedSlots,
				Status:             st,
				RegisteredAt:       registeredAt.UTC(),
				LastHeartbeatAt:    lastHB.UTC(),
			}
			actState := store.DeriveWorkerActivityState(sess, now, filter.SessionTimeout)
			if filter.Status != domain.SessionStatusUnspecified && sess.Status != filter.Status {
				continue
			}
			if filter.ActivityState != "" && actState != filter.ActivityState {
				continue
			}
			if !store.MatchesSearch(filter.Search, workerID, principalID, sessionID) {
				continue
			}
			all = append(all, store.WorkerView{
				Session:       sess,
				ActivityState: actState,
			})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return mapPGError(err)
		}
		rows.Close()

		out.TotalCount = len(all)
		if offset >= out.TotalCount {
			out.NextOffset = out.TotalCount
			out.HasMore = false
			return nil
		}
		end := offset + limit
		if end > out.TotalCount {
			end = out.TotalCount
		}
		page := all[offset:end]

		// Populate active job IDs only for the returned page.
		for i := range page {
			if page[i].Session.SessionID == "" || page[i].Session.OccupiedSlots == 0 {
				continue
			}
			jRows, err := tx.Query(ctx, `
				SELECT DISTINCT job_id
				FROM attempts
				WHERE session_id = $1 AND state = 'active'
				ORDER BY job_id ASC
			`, string(page[i].Session.SessionID))
			if err != nil {
				return mapPGError(err)
			}
			for jRows.Next() {
				var jid string
				if err := jRows.Scan(&jid); err != nil {
					jRows.Close()
					return mapPGError(err)
				}
				page[i].ActiveJobIDs = append(page[i].ActiveJobIDs, domain.JobID(jid))
			}
			if err := jRows.Err(); err != nil {
				jRows.Close()
				return mapPGError(err)
			}
			jRows.Close()
		}

		out.Workers = page
		out.NextOffset = end
		out.HasMore = end < out.TotalCount
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetWorkerDetails returns a single worker session and its active slot summaries (no private workload payloads).
func (s *PostgresStore) GetWorkerDetails(ctx context.Context, principalID domain.PrincipalID, workerID domain.WorkerID, sessionTimeout time.Duration) (*store.WorkerView, []store.WorkerSlotView, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if workerID == "" {
		return nil, nil, fmt.Errorf("%w: worker_id is required", store.ErrInvalidStoreInput)
	}

	var view *store.WorkerView
	var slots []store.WorkerSlotView

	err := s.withReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp() AT TIME ZONE 'UTC'`).Scan(&now); err != nil {
			return mapPGError(err)
		}
		now = now.UTC()

		var sess *domain.WorkerSession
		if principalID != "" {
			var err error
			sess, err = getWorkerSessionTx(ctx, tx, principalID, workerID)
			if err != nil {
				return err
			}
		} else {
			var pID, sessID, statusStr string
			var workloadsStr []string
			var totalSlots, occupiedSlots int32
			var registeredAt, lastHB time.Time
			err := tx.QueryRow(ctx, `
				SELECT principal_id, session_id, supported_workloads, total_slots, occupied_slots, status, registered_at, last_heartbeat_at
				FROM worker_sessions
				WHERE worker_id = $1
				ORDER BY last_heartbeat_at DESC
				LIMIT 1
			`, string(workerID)).Scan(&pID, &sessID, &workloadsStr, &totalSlots, &occupiedSlots, &statusStr, &registeredAt, &lastHB)
			if err != nil {
				if err == pgx.ErrNoRows {
					return fmt.Errorf("%w: %q", store.ErrWorkerNotFound, workerID)
				}
				return mapPGError(err)
			}
			st, err := parseSessionStatus(statusStr)
			if err != nil {
				return err
			}
			sess = &domain.WorkerSession{
				PrincipalID:        domain.PrincipalID(pID),
				WorkerID:           workerID,
				SessionID:          domain.SessionID(sessID),
				SupportedWorkloads: stringsToWorkloads(workloadsStr),
				TotalSlots:         totalSlots,
				OccupiedSlots:      occupiedSlots,
				Status:             st,
				RegisteredAt:       registeredAt.UTC(),
				LastHeartbeatAt:    lastHB.UTC(),
			}
		}

		slotRows, err := tx.Query(ctx, `
			SELECT ws.slot_id, ws.attempt_id, a.task_id, a.job_id, a.lease_expires_at
			FROM worker_slots ws
			LEFT JOIN attempts a ON a.attempt_id = ws.attempt_id
			WHERE ws.session_id = $1
			ORDER BY ws.slot_id ASC
		`, string(sess.SessionID))
		if err != nil {
			return mapPGError(err)
		}
		defer slotRows.Close()

		jobSet := make(map[domain.JobID]struct{})
		for slotRows.Next() {
			var slotID, attID string
			var taskID, jobID *string
			var leaseExp *time.Time
			if err := slotRows.Scan(&slotID, &attID, &taskID, &jobID, &leaseExp); err != nil {
				return mapPGError(err)
			}
			sv := store.WorkerSlotView{
				SlotID:    domain.SlotID(slotID),
				AttemptID: domain.AttemptID(attID),
			}
			if taskID != nil {
				sv.TaskID = domain.TaskID(*taskID)
			}
			if jobID != nil {
				sv.JobID = domain.JobID(*jobID)
				jobSet[sv.JobID] = struct{}{}
			}
			if leaseExp != nil {
				t := leaseExp.UTC()
				sv.LeaseExpiresAt = &t
			}
			slots = append(slots, sv)
		}
		if err := slotRows.Err(); err != nil {
			return mapPGError(err)
		}

		activeJobs := make([]domain.JobID, 0, len(jobSet))
		for jid := range jobSet {
			activeJobs = append(activeJobs, jid)
		}
		sort.Slice(activeJobs, func(i, j int) bool { return activeJobs[i] < activeJobs[j] })

		view = &store.WorkerView{
			Session:       sess,
			ActivityState: store.DeriveWorkerActivityState(sess, now, sessionTimeout),
			ActiveJobIDs:  activeJobs,
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return view, slots, nil
}

// GetClusterSummary returns authorized worker/slot capacity and PostgreSQL metadata.
func (s *PostgresStore) GetClusterSummary(ctx context.Context, sessionTimeout time.Duration) (*store.ClusterSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var sum store.ClusterSummary
	err := s.withReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp() AT TIME ZONE 'UTC'`).Scan(&now); err != nil {
			return mapPGError(err)
		}
		now = now.UTC()

		sum.StoreBackend = "postgres"
		sum.AuthorityEpoch = s.AuthorityEpoch()

		var schemaVer int32
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0)::INT FROM schema_migrations`).Scan(&schemaVer); err == nil {
			sum.SchemaVersion = schemaVer
		}

		rows, err := tx.Query(ctx, `
			SELECT status, total_slots, occupied_slots, last_heartbeat_at
			FROM worker_sessions
		`)
		if err != nil {
			return mapPGError(err)
		}
		defer rows.Close()

		for rows.Next() {
			var statusStr string
			var totalSlots, occupiedSlots int32
			var lastHB time.Time
			if err := rows.Scan(&statusStr, &totalSlots, &occupiedSlots, &lastHB); err != nil {
				return mapPGError(err)
			}
			st, err := parseSessionStatus(statusStr)
			if err != nil {
				return err
			}
			sess := &domain.WorkerSession{
				TotalSlots:      totalSlots,
				OccupiedSlots:   occupiedSlots,
				Status:          st,
				LastHeartbeatAt: lastHB.UTC(),
			}
			sum.TotalWorkers++
			switch store.DeriveWorkerActivityState(sess, now, sessionTimeout) {
			case "busy":
				sum.ActiveWorkers++
				sum.BusyWorkers++
				sum.TotalSlots += totalSlots
				sum.OccupiedSlots += occupiedSlots
			case "idle":
				sum.ActiveWorkers++
				sum.IdleWorkers++
				sum.TotalSlots += totalSlots
				sum.OccupiedSlots += occupiedSlots
			case "expired":
				sum.ExpiredWorkers++
			case "unavailable":
				sum.UnavailableWorkers++
			}
		}
		if err := rows.Err(); err != nil {
			return mapPGError(err)
		}
		sum.AvailableSlots = sum.TotalSlots - sum.OccupiedSlots
		if sum.AvailableSlots < 0 {
			sum.AvailableSlots = 0
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &sum, nil
}

// ListActivity returns bounded chronological operational activity derived from persisted PostgreSQL records.
func (s *PostgresStore) ListActivity(ctx context.Context, filter store.ActivityFilter) (*store.ListActivityResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filter.ClusterWide && filter.OwnerID == "" {
		return nil, fmt.Errorf("%w: owner_id is required for client activity", store.ErrInvalidStoreInput)
	}
	offset, limit, err := store.NormalizePagination(filter.Offset, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination", store.ErrInvalidStoreInput)
	}

	const maxSourceRows = 200
	var out store.ListActivityResult

	err = s.withReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		records := make([]store.ActivityRecord, 0)

		// 1. Bounded recent jobs.
		var jobRows pgx.Rows
		if filter.ClusterWide {
			jobRows, err = tx.Query(ctx, `
				SELECT job_id, workload, state, total_tasks, completed_tasks, created_at, completed_at
				FROM jobs
				ORDER BY seq_ord DESC
				LIMIT $1
			`, maxSourceRows)
		} else {
			jobRows, err = tx.Query(ctx, `
				SELECT job_id, workload, state, total_tasks, completed_tasks, created_at, completed_at
				FROM jobs
				WHERE owner_id = $1
				ORDER BY seq_ord DESC
				LIMIT $2
			`, string(filter.OwnerID), maxSourceRows)
		}
		if err != nil {
			return mapPGError(err)
		}
		for jobRows.Next() {
			var jobID, workload, stateStr string
			var totalTasks, completedTasks int32
			var createdAt time.Time
			var completedAt *time.Time
			if err := jobRows.Scan(&jobID, &workload, &stateStr, &totalTasks, &completedTasks, &createdAt, &completedAt); err != nil {
				jobRows.Close()
				return mapPGError(err)
			}
			detail := fmt.Sprintf("workload: %s, tasks: %d/%d", workload, completedTasks, totalTasks)
			if filter.ClusterWide {
				detail = fmt.Sprintf("tasks: %d/%d", completedTasks, totalTasks)
			}
			records = append(records, store.ActivityRecord{
				EventID:   fmt.Sprintf("job-sub-%s", jobID),
				EventType: "job_submitted",
				Severity:  "info",
				Source:    "authoritative",
				Timestamp: createdAt.UTC(),
				JobID:     domain.JobID(jobID),
				Summary:   fmt.Sprintf("Job %s submitted", jobID),
				Detail:    detail,
			})
			if completedAt != nil {
				evType := "job_completed"
				sev := "info"
				sum := fmt.Sprintf("Job %s completed (%d/%d tasks)", jobID, completedTasks, totalTasks)
				if stateStr == domain.JobStateFailed.String() {
					evType = "job_failed"
					sev = "error"
					sum = fmt.Sprintf("Job %s failed", jobID)
				} else if stateStr == domain.JobStateCancelled.String() {
					evType = "job_cancelled"
					sev = "warning"
					sum = fmt.Sprintf("Job %s cancelled", jobID)
				}
				records = append(records, store.ActivityRecord{
					EventID:   fmt.Sprintf("job-term-%s", jobID),
					EventType: evType,
					Severity:  sev,
					Source:    "authoritative",
					Timestamp: completedAt.UTC(),
					JobID:     domain.JobID(jobID),
					Summary:   sum,
					Detail:    detail,
				})
			}
		}
		if err := jobRows.Err(); err != nil {
			jobRows.Close()
			return mapPGError(err)
		}
		jobRows.Close()

		// 2. Bounded recent attempts.
		var attRows pgx.Rows
		if filter.ClusterWide {
			attRows, err = tx.Query(ctx, `
				SELECT a.attempt_id, a.job_id, a.task_id, a.attempt_number, a.worker_id, a.session_id,
				       a.slot_id, a.state, a.created_at, a.completed_at, a.failure_message
				FROM attempts a
				ORDER BY a.created_at DESC, a.attempt_id DESC
				LIMIT $1
			`, maxSourceRows)
		} else {
			attRows, err = tx.Query(ctx, `
				SELECT a.attempt_id, a.job_id, a.task_id, a.attempt_number, a.worker_id, a.session_id,
				       a.slot_id, a.state, a.created_at, a.completed_at, a.failure_message
				FROM attempts a
				JOIN jobs j ON j.job_id = a.job_id
				WHERE j.owner_id = $1
				ORDER BY a.created_at DESC, a.attempt_id DESC
				LIMIT $2
			`, string(filter.OwnerID), maxSourceRows)
		}
		if err != nil {
			return mapPGError(err)
		}
		for attRows.Next() {
			var attID, jobID, taskID, workerID, sessionID, slotID, stateStr string
			var attNum int32
			var createdAt time.Time
			var completedAt *time.Time
			var failMsg *string
			if err := attRows.Scan(&attID, &jobID, &taskID, &attNum, &workerID, &sessionID, &slotID, &stateStr, &createdAt, &completedAt, &failMsg); err != nil {
				attRows.Close()
				return mapPGError(err)
			}
			records = append(records, store.ActivityRecord{
				EventID:   fmt.Sprintf("att-start-%s", attID),
				EventType: "attempt_leased",
				Severity:  "info",
				Source:    "authoritative",
				Timestamp: createdAt.UTC(),
				JobID:     domain.JobID(jobID),
				TaskID:    domain.TaskID(taskID),
				AttemptID: domain.AttemptID(attID),
				WorkerID:  domain.WorkerID(workerID),
				SessionID: domain.SessionID(sessionID),
				Summary:   fmt.Sprintf("Task %s attempt #%d leased to %s", taskID, attNum, workerID),
				Detail:    fmt.Sprintf("slot: %s", slotID),
			})
			if completedAt != nil && stateStr != domain.AttemptStateActive.String() {
				evType := "attempt_" + stateStr
				sev := "info"
				if stateStr == domain.AttemptStateFailed.String() {
					sev = "error"
				} else if stateStr == domain.AttemptStateExpired.String() || stateStr == domain.AttemptStateRevoked.String() {
					sev = "warning"
				}
				detail := fmt.Sprintf("state: %s", stateStr)
				if failMsg != nil && *failMsg != "" && !filter.ClusterWide {
					detail = *failMsg
				}
				records = append(records, store.ActivityRecord{
					EventID:   fmt.Sprintf("att-end-%s", attID),
					EventType: evType,
					Severity:  sev,
					Source:    "authoritative",
					Timestamp: completedAt.UTC(),
					JobID:     domain.JobID(jobID),
					TaskID:    domain.TaskID(taskID),
					AttemptID: domain.AttemptID(attID),
					WorkerID:  domain.WorkerID(workerID),
					SessionID: domain.SessionID(sessionID),
					Summary:   fmt.Sprintf("Task %s attempt #%d %s on %s", taskID, attNum, stateStr, workerID),
					Detail:    detail,
				})
			}
		}
		if err := attRows.Err(); err != nil {
			attRows.Close()
			return mapPGError(err)
		}
		attRows.Close()

		// 3. Worker session events (cluster-wide observer only).
		if filter.ClusterWide {
			wRows, err := tx.Query(ctx, `
				SELECT principal_id, worker_id, session_id, total_slots, status, registered_at, last_heartbeat_at
				FROM worker_sessions
				ORDER BY registered_at DESC
				LIMIT $1
			`, maxSourceRows)
			if err != nil {
				return mapPGError(err)
			}
			for wRows.Next() {
				var principalID, workerID, sessionID, statusStr string
				var totalSlots int32
				var regAt, lastHB time.Time
				if err := wRows.Scan(&principalID, &workerID, &sessionID, &totalSlots, &statusStr, &regAt, &lastHB); err != nil {
					wRows.Close()
					return mapPGError(err)
				}
				records = append(records, store.ActivityRecord{
					EventID:   fmt.Sprintf("wrk-reg-%s", sessionID),
					EventType: "worker_registered",
					Severity:  "info",
					Source:    "authoritative",
					Timestamp: regAt.UTC(),
					WorkerID:  domain.WorkerID(workerID),
					SessionID: domain.SessionID(sessionID),
					Summary:   fmt.Sprintf("Worker %s registered (%d slots)", workerID, totalSlots),
					Detail:    fmt.Sprintf("principal: %s", principalID),
				})
				if statusStr == domain.SessionStatusInactive.String() {
					records = append(records, store.ActivityRecord{
						EventID:   fmt.Sprintf("wrk-exp-%s", sessionID),
						EventType: "session_expired",
						Severity:  "warning",
						Source:    "derived",
						Timestamp: lastHB.UTC(),
						WorkerID:  domain.WorkerID(workerID),
						SessionID: domain.SessionID(sessionID),
						Summary:   fmt.Sprintf("Worker %s session %s inactive", workerID, sessionID),
						Detail:    fmt.Sprintf("last heartbeat: %s", lastHB.UTC().Format(time.RFC3339)),
					})
				}
			}
			if err := wRows.Err(); err != nil {
				wRows.Close()
				return mapPGError(err)
			}
			wRows.Close()
		}

		filtered := make([]store.ActivityRecord, 0, len(records))
		for _, r := range records {
			if filter.Since != nil && r.Timestamp.Before(*filter.Since) {
				continue
			}
			if filter.Severity != "" && r.Severity != filter.Severity {
				continue
			}
			if filter.EventType != "" && r.EventType != filter.EventType {
				continue
			}
			if !store.MatchesSearch(filter.Search, string(r.JobID), string(r.TaskID), string(r.AttemptID), string(r.WorkerID), r.Summary) {
				continue
			}
			filtered = append(filtered, r)
		}

		sort.Slice(filtered, func(i, j int) bool {
			if !filtered[i].Timestamp.Equal(filtered[j].Timestamp) {
				return filtered[i].Timestamp.After(filtered[j].Timestamp)
			}
			return filtered[i].EventID > filtered[j].EventID
		})

		out.TotalCount = len(filtered)
		if offset >= out.TotalCount {
			out.NextOffset = out.TotalCount
			out.HasMore = false
			return nil
		}
		end := offset + limit
		if end > out.TotalCount {
			end = out.TotalCount
		}
		out.Events = filtered[offset:end]
		out.NextOffset = end
		out.HasMore = end < out.TotalCount
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func escapeILIKE(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefBool(p *bool) bool {
	if p == nil {
		return false
	}
	return *p
}
