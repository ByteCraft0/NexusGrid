package postgres

import (
	"context"
	"fmt"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/jackc/pgx/v5"
)

// RecoveryReport summarizes actions taken during controller startup recovery.
type RecoveryReport struct {
	ExpiredAttempts int
	ExpiredSessions int
	RefreshedJobs   int
}

// Recover validates persisted state invariants and recovers unfinished work on controller startup.
//
// Invariants checked (failing safely with ErrCorruptStoreState if violated):
//   - No completed task may lack a persisted result.
//   - No leased task may lack a current_attempt_id pointing to an active attempt on that task.
//   - No worker_slots row may reference a non-active attempt or an inactive session.
//   - No worker_sessions row may have occupied_slots != COUNT(worker_slots).
//
// Recovery actions:
//   - Preserves all completed tasks, accepted results, attempt counters, retry_ready_at, and replay records.
//   - Preserves valid unexpired leases on active sessions.
//   - Expires overdue leases/deadlines and timed-out sessions via ExpireLeasesAndSessions.
//   - Reconciles job progress counters for all nonterminal jobs.
func (s *PostgresStore) Recover(ctx context.Context) error {
	_, err := s.RecoverWithReport(ctx)
	return err
}

// RecoverWithReport runs startup recovery and returns a summary report.
func (s *PostgresStore) RecoverWithReport(ctx context.Context) (RecoveryReport, error) {
	var report RecoveryReport
	err := s.withAuthTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		// 1. Validate persisted invariants before mutating anything.
		var badCompleted int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::INT FROM tasks WHERE state = 'completed' AND result_json IS NULL
		`).Scan(&badCompleted); err != nil {
			return mapPGError(err)
		}
		if badCompleted > 0 {
			return fmt.Errorf("%w: %d completed task(s) missing result_json", store.ErrCorruptStoreState, badCompleted)
		}

		var badLeased int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::INT
			FROM tasks t
			LEFT JOIN attempts a ON t.current_attempt_id = a.attempt_id
			WHERE t.state = 'leased'
			  AND (t.current_attempt_id IS NULL OR a.attempt_id IS NULL OR a.task_id != t.task_id OR a.state != 'active')
		`).Scan(&badLeased); err != nil {
			return mapPGError(err)
		}
		if badLeased > 0 {
			return fmt.Errorf("%w: %d leased task(s) have missing or non-active current attempt", store.ErrCorruptStoreState, badLeased)
		}

		var badSlots int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::INT
			FROM worker_slots ws
			LEFT JOIN attempts a ON ws.attempt_id = a.attempt_id
			LEFT JOIN worker_sessions w ON ws.session_id = w.session_id
			WHERE a.attempt_id IS NULL OR a.state != 'active' OR w.session_id IS NULL OR w.status != 'active'
		`).Scan(&badSlots); err != nil {
			return mapPGError(err)
		}
		if badSlots > 0 {
			return fmt.Errorf("%w: %d worker_slots row(s) reference missing or non-active attempt/session", store.ErrCorruptStoreState, badSlots)
		}

		var badActiveAttempts int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::INT
			FROM attempts a
			LEFT JOIN worker_slots ws ON a.attempt_id = ws.attempt_id
			WHERE a.state = 'active' AND ws.attempt_id IS NULL
		`).Scan(&badActiveAttempts); err != nil {
			return mapPGError(err)
		}
		if badActiveAttempts > 0 {
			return fmt.Errorf("%w: %d active attempt(s) lack a worker_slots row", store.ErrCorruptStoreState, badActiveAttempts)
		}

		var badSlotCounts int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::INT
			FROM worker_sessions w
			WHERE w.occupied_slots != (
				SELECT COUNT(*)::INT FROM worker_slots ws WHERE ws.session_id = w.session_id
			)
		`).Scan(&badSlotCounts); err != nil {
			return mapPGError(err)
		}
		if badSlotCounts > 0 {
			return fmt.Errorf("%w: %d worker_sessions row(s) have inconsistent occupied_slots", store.ErrCorruptStoreState, badSlotCounts)
		}

		// 2. Expire overdue leases, hard deadlines, and timed-out sessions.
		ea, es, _, err := s.expireLeasesAndSessionsTx(ctx, tx, s.sessionTimeout)
		if err != nil {
			return err
		}
		report.ExpiredAttempts = ea
		report.ExpiredSessions = es

		// 3. Reconcile progress counters for all nonterminal jobs.
		rows, err := tx.Query(ctx, `SELECT job_id FROM jobs WHERE state IN ('pending', 'running')`)
		if err != nil {
			return mapPGError(err)
		}
		var jobIDs []string
		for rows.Next() {
			var jid string
			if err := rows.Scan(&jid); err != nil {
				rows.Close()
				return mapPGError(err)
			}
			jobIDs = append(jobIDs, jid)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return mapPGError(err)
		}
		rows.Close()

		for _, jid := range jobIDs {
			if err := refreshJobProgressTx(ctx, tx, domain.JobID(jid)); err != nil {
				return err
			}
			report.RefreshedJobs++
		}

		// 4. Validate and reconcile durable sequence counters against maximum allocated identifiers.
		if err := reconcileSequencesTx(ctx, tx); err != nil {
			return err
		}
		return nil
	})
	return report, err
}

func reconcileSequencesTx(ctx context.Context, tx pgx.Tx) error {
	seqRows, err := tx.Query(ctx, `
		SELECT name, next_val
		FROM id_sequences
		WHERE name IN ('job', 'session', 'attempt')
		FOR UPDATE
	`)
	if err != nil {
		return mapPGError(err)
	}
	seqs := make(map[string]int64, 3)
	for seqRows.Next() {
		var name string
		var val int64
		if err := seqRows.Scan(&name, &val); err != nil {
			seqRows.Close()
			return mapPGError(err)
		}
		if val < 0 {
			seqRows.Close()
			return fmt.Errorf("%w: negative id_sequences value %d for %q", store.ErrCorruptStoreState, val, name)
		}
		seqs[name] = val
	}
	if err := seqRows.Err(); err != nil {
		seqRows.Close()
		return mapPGError(err)
	}
	seqRows.Close()

	for _, required := range []string{"job", "session", "attempt"} {
		if _, ok := seqs[required]; !ok {
			return fmt.Errorf("%w: missing id_sequences row %q", store.ErrCorruptStoreState, required)
		}
	}

	var maxJobSeq, jobCount int64
	if err := tx.QueryRow(ctx, `
		SELECT
			COALESCE(MAX(CASE WHEN job_id ~ '^job-[0-9]{1,18}$' THEN (substring(job_id FROM '^job-([0-9]+)$'))::BIGINT ELSE 0 END), 0),
			COUNT(*)::BIGINT
		FROM jobs
	`).Scan(&maxJobSeq, &jobCount); err != nil {
		return mapPGError(err)
	}
	if maxJobSeq < jobCount {
		maxJobSeq = jobCount
	}
	if maxJobSeq > seqs["job"] {
		if _, err := tx.Exec(ctx, `
			UPDATE id_sequences SET next_val = $1 WHERE name = 'job'
		`, maxJobSeq); err != nil {
			return mapPGError(err)
		}
	}

	var maxSessionSeq int64
	if err := tx.QueryRow(ctx, `
		SELECT GREATEST(
			COALESCE((SELECT MAX((substring(session_id FROM '-([0-9]+)$'))::BIGINT) FROM worker_sessions WHERE session_id ~ '-[0-9]{1,18}$'), 0),
			COALESCE((SELECT MAX((substring(session_id FROM '-([0-9]+)$'))::BIGINT) FROM worker_registration_requests WHERE session_id ~ '-[0-9]{1,18}$'), 0),
			COALESCE((SELECT MAX((substring(session_id FROM '-([0-9]+)$'))::BIGINT) FROM attempts WHERE session_id ~ '-[0-9]{1,18}$'), 0)
		)
	`).Scan(&maxSessionSeq); err != nil {
		return mapPGError(err)
	}
	if maxSessionSeq > seqs["session"] {
		return fmt.Errorf("%w: session sequence %d lags behind max allocated session %d", store.ErrCorruptStoreState, seqs["session"], maxSessionSeq)
	}

	var maxAttemptSeq int64
	if err := tx.QueryRow(ctx, `
		SELECT GREATEST(
			COALESCE((SELECT MAX((substring(attempt_id FROM '-attempt-([0-9]+)$'))::BIGINT) FROM attempts WHERE attempt_id ~ '-attempt-[0-9]{1,18}$'), 0),
			COALESCE((SELECT MAX((substring(attempt_id FROM '-attempt-([0-9]+)$'))::BIGINT) FROM task_claim_requests WHERE attempt_id ~ '-attempt-[0-9]{1,18}$'), 0)
		)
	`).Scan(&maxAttemptSeq); err != nil {
		return mapPGError(err)
	}
	if maxAttemptSeq > seqs["attempt"] {
		return fmt.Errorf("%w: attempt sequence %d lags behind max allocated attempt %d", store.ErrCorruptStoreState, seqs["attempt"], maxAttemptSeq)
	}
	return nil
}
