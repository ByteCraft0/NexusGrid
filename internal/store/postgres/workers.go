package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/jackc/pgx/v5"
)

// SetRetryPolicy updates the store's retry policy after validation and capacity verification.
func (s *PostgresStore) SetRetryPolicy(policy config.RetryPolicy) error {
	if err := policy.Validate(); err != nil {
		return fmt.Errorf("%w: %v", store.ErrInvalidStoreInput, err)
	}

	return s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		curPolicy, err := lockStorePolicyTx(ctx, tx, true)
		if err != nil {
			return err
		}
		if policy.MaxAttempts > curPolicy.MaxAttempts {
			reserved, err := reservedRecoveryObligationsTx(ctx, tx, policy.MaxAttempts)
			if err != nil {
				return err
			}
			var attemptCount, claimCount int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM attempts`).Scan(&attemptCount); err != nil {
				return mapPGError(err)
			}
			if maxAtt := s.maxAttemptHistoryForPolicy(policy); maxAtt > 0 && safeAddInt(attemptCount, reserved) > maxAtt {
				return fmt.Errorf("%w: increasing max_attempts to %d exceeds attempt history capacity (%d)", store.ErrResourceLimitExceeded, policy.MaxAttempts, maxAtt)
			}
			if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM task_claim_requests`).Scan(&claimCount); err != nil {
				return mapPGError(err)
			}
			if maxClaims := s.maxClaimRecordsForPolicy(policy); maxClaims > 0 && safeAddInt(claimCount, reserved) > maxClaims {
				return fmt.Errorf("%w: increasing max_attempts to %d exceeds claim replay capacity (%d)", store.ErrResourceLimitExceeded, policy.MaxAttempts, maxClaims)
			}
		}

		delaysMS := make([]int64, len(policy.RetryDelays))
		for i, d := range policy.RetryDelays {
			delaysMS[i] = d.Milliseconds()
		}
		if _, err := tx.Exec(ctx, `
			UPDATE store_policy
			SET max_attempts = $1,
			    retry_delays_ms = $2,
			    updated_at = clock_timestamp()
			WHERE id = 1
		`, policy.MaxAttempts, delaysMS); err != nil {
			return mapPGError(err)
		}

		return nil
	})
}

// RegisterWorker registers a worker session atomically, deduplicating identical registration_id replays.
func (s *PostgresStore) RegisterWorker(params store.RegisterWorkerParams) (*domain.WorkerSession, bool, error) {
	if params.WorkerID == "" {
		return nil, false, fmt.Errorf("%w: worker_id must not be empty", store.ErrInvalidStoreInput)
	}
	if params.TotalSlots <= 0 {
		return nil, false, fmt.Errorf("%w: available_slots must be > 0", store.ErrInvalidStoreInput)
	}
	if len(params.SupportedWorkloads) == 0 {
		return nil, false, fmt.Errorf("%w: supported_workloads must not be empty", store.ErrInvalidStoreInput)
	}

	principalID := normalizeWorkerPrincipal(params.PrincipalID)
	workloadsCopy := normalizeWorkloads(params.SupportedWorkloads)
	workloadsStr := workloadsToStrings(workloadsCopy)

	var out *domain.WorkerSession
	var deduplicated bool

	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		// Serialize capacity checks for MaxWorkers and MaxRegistrationRecords across concurrent registrations,
		// and maintain strict lock ordering (store_policy before worker_sessions).
		if _, err := lockStorePolicyTx(ctx, tx, true); err != nil {
			return err
		}

		if params.RegistrationID != "" {
			var recWorkerID, recSessionID string
			var recWorkloads []string
			var recSlots int32
			err := tx.QueryRow(ctx, `
				SELECT worker_id, session_id, supported_workloads, total_slots
				FROM worker_registration_requests
				WHERE principal_id = $1 AND registration_id = $2
			`, string(principalID), string(params.RegistrationID)).Scan(&recWorkerID, &recSessionID, &recWorkloads, &recSlots)
			if err == nil {
				if domain.WorkerID(recWorkerID) != params.WorkerID ||
					recSlots != params.TotalSlots ||
					!equalWorkloads(stringsToWorkloads(recWorkloads), workloadsCopy) {
					return fmt.Errorf("%w: registration_id %q reused with conflicting parameters", store.ErrConflictingRegistration, params.RegistrationID)
				}
				cur, err := getWorkerSessionTx(ctx, tx, principalID, params.WorkerID)
				if err == nil && string(cur.SessionID) == recSessionID && cur.Status == domain.SessionStatusActive {
					out = cur
					deduplicated = true
					return nil
				}
				return fmt.Errorf("%w: registration_id %q refers to an inactive or replaced session", store.ErrSessionInactive, params.RegistrationID)
			}
			if err != pgx.ErrNoRows {
				return mapPGError(err)
			}
		}

		if s.limits.MaxSlotsPerWorker > 0 && params.TotalSlots > int32(s.limits.MaxSlotsPerWorker) {
			return fmt.Errorf("%w: available_slots (%d) exceeds maximum (%d)", store.ErrResourceLimitExceeded, params.TotalSlots, s.limits.MaxSlotsPerWorker)
		}

		var oldSessionID, oldStatusStr string
		exists := true
		err := tx.QueryRow(ctx, `
			SELECT session_id, status
			FROM worker_sessions
			WHERE principal_id = $1 AND worker_id = $2
			FOR UPDATE
		`, string(principalID), string(params.WorkerID)).Scan(&oldSessionID, &oldStatusStr)
		if err != nil {
			if err == pgx.ErrNoRows {
				exists = false
			} else {
				return mapPGError(err)
			}
		}

		if exists && oldStatusStr == domain.SessionStatusActive.String() {
			return fmt.Errorf("%w: worker %q already has active session %q", store.ErrSessionActive, params.WorkerID, oldSessionID)
		}
		if !exists && s.limits.MaxWorkers > 0 {
			var workerCount int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM worker_sessions`).Scan(&workerCount); err != nil {
				return mapPGError(err)
			}
			if workerCount >= s.limits.MaxWorkers {
				return fmt.Errorf("%w: maximum registered workers (%d) reached", store.ErrResourceLimitExceeded, s.limits.MaxWorkers)
			}
		}

		if params.RegistrationID != "" {
			maxRecs := s.maxRegistrationRecords()
			var regCount int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM worker_registration_requests`).Scan(&regCount); err != nil {
				return mapPGError(err)
			}
			if regCount >= maxRecs {
				excess := regCount - maxRecs + 1
				if _, err := tx.Exec(ctx, `
					DELETE FROM worker_registration_requests
					WHERE (principal_id, registration_id) IN (
						SELECT r.principal_id, r.registration_id
						FROM worker_registration_requests r
						LEFT JOIN worker_sessions w
						  ON w.principal_id = r.principal_id AND w.worker_id = r.worker_id AND w.session_id = r.session_id AND w.status = 'active'
						WHERE w.worker_id IS NULL
						ORDER BY r.created_at ASC, r.registration_id ASC
						LIMIT $1
					)
				`, excess); err != nil {
					return mapPGError(err)
				}
				if err := tx.QueryRow(ctx, `SELECT COUNT(*)::INT FROM worker_registration_requests`).Scan(&regCount); err != nil {
					return mapPGError(err)
				}
				if regCount >= maxRecs {
					return fmt.Errorf("%w: registration replay capacity (%d) reached by active sessions", store.ErrResourceLimitExceeded, maxRecs)
				}
			}
		}

		now, err := dbNowTx(ctx, tx)
		if err != nil {
			return err
		}

		if exists {
			if _, _, err := s.expireSessionAttemptsTx(ctx, tx, domain.SessionID(oldSessionID), now, "worker re-registered new session"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM worker_slots WHERE session_id = $1`, oldSessionID); err != nil {
				return mapPGError(err)
			}
		}

		seq, err := nextSequenceTx(ctx, tx, "session")
		if err != nil {
			return err
		}
		sessionID := domain.SessionID(fmt.Sprintf("sess-%s-%06d", params.WorkerID, seq))

		if _, err := tx.Exec(ctx, `
			INSERT INTO worker_sessions (
				principal_id, worker_id, session_id, supported_workloads, total_slots,
				occupied_slots, status, registered_at, last_heartbeat_at
			) VALUES ($1, $2, $3, $4, $5, 0, 'active', $6, $6)
			ON CONFLICT (principal_id, worker_id) DO UPDATE SET
				session_id = EXCLUDED.session_id,
				supported_workloads = EXCLUDED.supported_workloads,
				total_slots = EXCLUDED.total_slots,
				occupied_slots = 0,
				status = 'active',
				registered_at = EXCLUDED.registered_at,
				last_heartbeat_at = EXCLUDED.last_heartbeat_at
		`, string(principalID), string(params.WorkerID), string(sessionID), workloadsStr, params.TotalSlots, now); err != nil {
			return mapPGError(err)
		}

		if params.RegistrationID != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO worker_registration_requests (
					principal_id, registration_id, worker_id, session_id, supported_workloads, total_slots, created_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7)
			`, string(principalID), string(params.RegistrationID), string(params.WorkerID), string(sessionID), workloadsStr, params.TotalSlots, now); err != nil {
				return mapPGError(err)
			}
		}

		out = &domain.WorkerSession{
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
		deduplicated = false
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, deduplicated, nil
}

// GetWorkerSession returns a copy of a registered worker's current session in the default loopback principal scope.
func (s *PostgresStore) GetWorkerSession(workerID domain.WorkerID) (*domain.WorkerSession, error) {
	return s.GetWorkerSessionForPrincipal(defaultWorkerPrincipalID, workerID)
}

// GetWorkerSessionForPrincipal returns a copy of a registered worker's current session for the given principal.
func (s *PostgresStore) GetWorkerSessionForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID) (*domain.WorkerSession, error) {
	principalID = normalizeWorkerPrincipal(principalID)
	var out *domain.WorkerSession
	err := s.withReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		sess, err := getWorkerSessionTx(ctx, tx, principalID, workerID)
		if err != nil {
			return err
		}
		out = sess
		return nil
	})
	return out, err
}

func getWorkerSessionTx(ctx context.Context, tx pgx.Tx, principalID domain.PrincipalID, workerID domain.WorkerID) (*domain.WorkerSession, error) {
	var sessionID, statusStr string
	var workloadsStr []string
	var totalSlots, occupiedSlots int32
	var registeredAt, lastHB time.Time

	err := tx.QueryRow(ctx, `
		SELECT session_id, supported_workloads, total_slots, occupied_slots, status, registered_at, last_heartbeat_at
		FROM worker_sessions
		WHERE principal_id = $1 AND worker_id = $2
	`, string(principalID), string(workerID)).Scan(&sessionID, &workloadsStr, &totalSlots, &occupiedSlots, &statusStr, &registeredAt, &lastHB)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("%w: %q", store.ErrWorkerNotFound, workerID)
		}
		return nil, mapPGError(err)
	}
	status, err := parseSessionStatus(statusStr)
	if err != nil {
		return nil, err
	}
	return &domain.WorkerSession{
		PrincipalID:        principalID,
		WorkerID:           workerID,
		SessionID:          domain.SessionID(sessionID),
		SupportedWorkloads: stringsToWorkloads(workloadsStr),
		TotalSlots:         totalSlots,
		OccupiedSlots:      occupiedSlots,
		Status:             status,
		RegisteredAt:       registeredAt.UTC(),
		LastHeartbeatAt:    lastHB.UTC(),
	}, nil
}

// Heartbeat updates worker liveness without renewing any task leases in the default loopback principal scope.
func (s *PostgresStore) Heartbeat(workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration) (time.Time, error) {
	return s.HeartbeatForPrincipal(defaultWorkerPrincipalID, workerID, sessionID, sessionTimeout)
}

// HeartbeatForPrincipal updates worker liveness without renewing any task leases for the given principal.
func (s *PostgresStore) HeartbeatForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, sessionTimeout time.Duration) (time.Time, error) {
	if workerID == "" || sessionID == "" {
		return time.Time{}, fmt.Errorf("%w: worker_id and session_id must not be empty", store.ErrInvalidStoreInput)
	}
	principalID = normalizeWorkerPrincipal(principalID)

	var serverTime time.Time
	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		_, now, err := validateActiveSessionTx(ctx, tx, principalID, workerID, sessionID, sessionTimeout, s)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE worker_sessions SET last_heartbeat_at = $3 WHERE principal_id = $1 AND worker_id = $2
		`, string(principalID), string(workerID), now); err != nil {
			return mapPGError(err)
		}
		serverTime = now
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return serverTime, nil
}

// ExpireLeasesAndSessions revokes expired active leases/deadlines and marks timed-out worker sessions inactive.
func (s *PostgresStore) ExpireLeasesAndSessions(sessionTimeout time.Duration) (int, int) {
	ea, es, _ := s.ExpireLeasesAndSessionsWithOutcomes(sessionTimeout)
	return ea, es
}

// ExpireLeasesAndSessionsWithOutcomes revokes expired active leases/deadlines, marks timed-out worker sessions inactive,
// and returns the count of jobs that transitioned to the failed state on commit.
func (s *PostgresStore) ExpireLeasesAndSessionsWithOutcomes(sessionTimeout time.Duration) (int, int, int) {
	var expiredAttempts, expiredSessions, failedJobs int
	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		ea, es, fj, err := s.expireLeasesAndSessionsTx(ctx, tx, sessionTimeout)
		if err != nil {
			return err
		}
		expiredAttempts = ea
		expiredSessions = es
		failedJobs = fj
		return nil
	})
	if err != nil {
		return 0, 0, 0
	}
	return expiredAttempts, expiredSessions, failedJobs
}

func (s *PostgresStore) expireLeasesAndSessionsTx(ctx context.Context, tx pgx.Tx, sessionTimeout time.Duration) (int, int, int, error) {
	if _, err := lockStorePolicyTx(ctx, tx, false); err != nil {
		return 0, 0, 0, err
	}
	now, err := dbNowTx(ctx, tx)
	if err != nil {
		return 0, 0, 0, err
	}

	rows, err := tx.Query(ctx, `
		SELECT a.attempt_id, a.hard_deadline, a.lease_expires_at
		FROM attempts a
		JOIN worker_slots ws ON ws.attempt_id = a.attempt_id
		WHERE a.state = 'active'
		  AND (a.hard_deadline <= $1 OR a.lease_expires_at <= $1)
		ORDER BY a.attempt_id ASC
		FOR UPDATE OF a
	`, now)
	if err != nil {
		return 0, 0, 0, mapPGError(err)
	}
	type expTarget struct {
		attemptID    domain.AttemptID
		hardDeadline time.Time
		leaseExpires time.Time
	}
	var targets []expTarget
	for rows.Next() {
		var aid string
		var hd, le time.Time
		if err := rows.Scan(&aid, &hd, &le); err != nil {
			rows.Close()
			return 0, 0, 0, mapPGError(err)
		}
		targets = append(targets, expTarget{
			attemptID:    domain.AttemptID(aid),
			hardDeadline: hd.UTC(),
			leaseExpires: le.UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, 0, mapPGError(err)
	}
	rows.Close()

	// Refresh authoritative DB time after acquiring FOR UPDATE locks on candidate attempts.
	if len(targets) > 0 {
		now, err = dbNowTx(ctx, tx)
		if err != nil {
			return 0, 0, 0, err
		}
	}

	expiredAttempts := 0
	failedJobs := 0
	for _, t := range targets {
		if !now.Before(t.hardDeadline) {
			fj, err := s.expireAttemptTx(ctx, tx, t.attemptID, now, domain.FailureCodeDeadlineExceeded, "attempt hard deadline exceeded")
			if err != nil {
				return expiredAttempts, 0, failedJobs, err
			}
			if fj {
				failedJobs++
			}
			expiredAttempts++
		} else if !now.Before(t.leaseExpires) {
			fj, err := s.expireAttemptTx(ctx, tx, t.attemptID, now, domain.FailureCodeLeaseExpired, "task lease expired")
			if err != nil {
				return expiredAttempts, 0, failedJobs, err
			}
			if fj {
				failedJobs++
			}
			expiredAttempts++
		}
	}

	expiredSessions := 0
	if sessionTimeout > 0 {
		cutoff := now.Add(-sessionTimeout)
		sRows, err := tx.Query(ctx, `
			SELECT principal_id, worker_id, session_id, last_heartbeat_at
			FROM worker_sessions
			WHERE status = 'active' AND last_heartbeat_at < $1
			ORDER BY principal_id ASC, worker_id ASC
			FOR UPDATE
		`, cutoff)
		if err != nil {
			return expiredAttempts, 0, failedJobs, mapPGError(err)
		}
		type sessTarget struct {
			principalID     string
			workerID        string
			sessionID       domain.SessionID
			lastHeartbeatAt time.Time
		}
		var sessTargets []sessTarget
		for sRows.Next() {
			var pid, wid, sid string
			var hb time.Time
			if err := sRows.Scan(&pid, &wid, &sid, &hb); err != nil {
				sRows.Close()
				return expiredAttempts, expiredSessions, failedJobs, mapPGError(err)
			}
			sessTargets = append(sessTargets, sessTarget{principalID: pid, workerID: wid, sessionID: domain.SessionID(sid), lastHeartbeatAt: hb.UTC()})
		}
		if err := sRows.Err(); err != nil {
			sRows.Close()
			return expiredAttempts, expiredSessions, failedJobs, mapPGError(err)
		}
		sRows.Close()

		if len(sessTargets) > 0 {
			now, err = dbNowTx(ctx, tx)
			if err != nil {
				return expiredAttempts, expiredSessions, failedJobs, err
			}
		}

		for _, st := range sessTargets {
			if now.Sub(st.lastHeartbeatAt) <= sessionTimeout {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE worker_sessions SET status = 'inactive' WHERE principal_id = $1 AND worker_id = $2`, st.principalID, st.workerID); err != nil {
				return expiredAttempts, expiredSessions, failedJobs, mapPGError(err)
			}
			expiredSessions++
			ea, fj, err := s.expireSessionAttemptsTx(ctx, tx, st.sessionID, now, "worker session expired")
			if err != nil {
				return expiredAttempts, expiredSessions, failedJobs, err
			}
			expiredAttempts += ea
			failedJobs += fj
		}
	}

	return expiredAttempts, expiredSessions, failedJobs, nil
}
