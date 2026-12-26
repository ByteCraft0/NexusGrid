-- Phase 04: Initial durable PostgreSQL schema for NexusGrid.

CREATE TABLE IF NOT EXISTS controller_authority (
    id INT PRIMARY KEY CHECK (id = 1),
    epoch BIGINT NOT NULL DEFAULT 0 CHECK (epoch >= 0),
    holder_id TEXT NOT NULL DEFAULT '',
    acquired_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

INSERT INTO controller_authority (id, epoch, holder_id)
VALUES (1, 0, '')
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS id_sequences (
    name TEXT PRIMARY KEY,
    next_val BIGINT NOT NULL DEFAULT 0 CHECK (next_val >= 0)
);

INSERT INTO id_sequences (name, next_val)
VALUES ('job', 0), ('session', 0), ('attempt', 0)
ON CONFLICT (name) DO NOTHING;

CREATE TABLE IF NOT EXISTS store_policy (
    id INT PRIMARY KEY CHECK (id = 1),
    max_attempts INT NOT NULL DEFAULT 3 CHECK (max_attempts >= 1 AND max_attempts <= 10),
    retry_delays_ms BIGINT[] NOT NULL DEFAULT ARRAY[1000, 2000]::BIGINT[],
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

INSERT INTO store_policy (id, max_attempts, retry_delays_ms)
VALUES (1, 3, ARRAY[1000, 2000]::BIGINT[])
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS jobs (
    job_id TEXT PRIMARY KEY,
    seq_ord BIGSERIAL NOT NULL,
    request_id TEXT NULL UNIQUE,
    workload TEXT NOT NULL,
    workload_version TEXT NOT NULL DEFAULT '',
    input_json JSONB NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending', 'running', 'completed', 'failed', 'cancelled')),
    total_tasks INT NOT NULL DEFAULT 0 CHECK (total_tasks >= 0),
    pending_tasks INT NOT NULL DEFAULT 0 CHECK (pending_tasks >= 0),
    leased_tasks INT NOT NULL DEFAULT 0 CHECK (leased_tasks >= 0),
    completed_tasks INT NOT NULL DEFAULT 0 CHECK (completed_tasks >= 0),
    failed_tasks INT NOT NULL DEFAULT 0 CHECK (failed_tasks >= 0),
    cancelled_tasks INT NOT NULL DEFAULT 0 CHECK (cancelled_tasks >= 0),
    retrying_tasks INT NOT NULL DEFAULT 0 CHECK (retrying_tasks >= 0),
    total_attempts INT NOT NULL DEFAULT 0 CHECK (total_attempts >= 0),
    result_json JSONB NULL,
    failure_code TEXT NULL,
    failure_message TEXT NULL,
    failure_retryable BOOLEAN NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ NULL
);

CREATE INDEX IF NOT EXISTS idx_jobs_active_seq
    ON jobs (seq_ord)
    WHERE state IN ('pending', 'running');

CREATE TABLE IF NOT EXISTS tasks (
    task_id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES jobs(job_id) ON DELETE RESTRICT,
    ordinal INT NOT NULL CHECK (ordinal >= 0),
    workload TEXT NOT NULL,
    input_json JSONB NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending', 'leased', 'completed', 'failed', 'cancelled')),
    current_attempt_id TEXT NULL,
    attempt_count INT NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    retry_ready_at TIMESTAMPTZ NULL,
    last_failure_code TEXT NULL,
    last_failure_message TEXT NULL,
    last_failure_retryable BOOLEAN NULL,
    result_json JSONB NULL,
    failure_code TEXT NULL,
    failure_message TEXT NULL,
    failure_retryable BOOLEAN NULL,
    created_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ NULL,
    UNIQUE (job_id, ordinal)
);

CREATE INDEX IF NOT EXISTS idx_tasks_claim_eligible
    ON tasks (job_id, ordinal)
    WHERE state = 'pending';

CREATE INDEX IF NOT EXISTS idx_tasks_retry_ready
    ON tasks (retry_ready_at)
    WHERE state = 'pending' AND retry_ready_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS worker_sessions (
    worker_id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL UNIQUE,
    supported_workloads TEXT[] NOT NULL,
    total_slots INT NOT NULL CHECK (total_slots > 0),
    occupied_slots INT NOT NULL DEFAULT 0 CHECK (occupied_slots >= 0 AND occupied_slots <= total_slots),
    status TEXT NOT NULL CHECK (status IN ('active', 'inactive', 'revoked')),
    registered_at TIMESTAMPTZ NOT NULL,
    last_heartbeat_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_worker_sessions_active_hb
    ON worker_sessions (last_heartbeat_at)
    WHERE status = 'active';

CREATE TABLE IF NOT EXISTS attempts (
    attempt_id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES jobs(job_id) ON DELETE RESTRICT,
    task_id TEXT NOT NULL REFERENCES tasks(task_id) ON DELETE RESTRICT,
    attempt_number INT NOT NULL CHECK (attempt_number >= 1),
    worker_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    slot_id TEXT NOT NULL,
    claim_id TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('active', 'completed', 'failed', 'expired', 'revoked')),
    lease_expires_at TIMESTAMPTZ NOT NULL,
    hard_deadline TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ NULL,
    result_json JSONB NULL,
    failure_code TEXT NULL,
    failure_message TEXT NULL,
    failure_retryable BOOLEAN NULL,
    reported_failure_code TEXT NULL,
    reported_failure_message TEXT NULL,
    reported_failure_retryable BOOLEAN NULL,
    UNIQUE (task_id, attempt_number)
);

CREATE INDEX IF NOT EXISTS idx_attempts_active_deadlines
    ON attempts (lease_expires_at, hard_deadline)
    WHERE state = 'active';

CREATE INDEX IF NOT EXISTS idx_attempts_session_active
    ON attempts (session_id)
    WHERE state = 'active';

CREATE INDEX IF NOT EXISTS idx_attempts_task_ordinal
    ON attempts (task_id, attempt_number);

CREATE UNIQUE INDEX IF NOT EXISTS idx_attempts_one_completed_per_task
    ON attempts (task_id)
    WHERE state = 'completed';

CREATE TABLE IF NOT EXISTS worker_slots (
    session_id TEXT NOT NULL REFERENCES worker_sessions(session_id) ON DELETE CASCADE,
    slot_id TEXT NOT NULL,
    attempt_id TEXT NOT NULL UNIQUE REFERENCES attempts(attempt_id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (session_id, slot_id)
);

CREATE TABLE IF NOT EXISTS job_submission_requests (
    request_id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES jobs(job_id) ON DELETE RESTRICT,
    fingerprint TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS worker_registration_requests (
    registration_id TEXT PRIMARY KEY,
    worker_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    supported_workloads TEXT[] NOT NULL,
    total_slots INT NOT NULL CHECK (total_slots > 0),
    created_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_worker_reg_req_created
    ON worker_registration_requests (created_at);

CREATE TABLE IF NOT EXISTS task_claim_requests (
    claim_id TEXT PRIMARY KEY,
    worker_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    slot_id TEXT NOT NULL,
    supported_workloads TEXT[] NOT NULL,
    attempt_id TEXT NOT NULL REFERENCES attempts(attempt_id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL
);
