-- Phase 05 closure: Worker principal isolation across loopback and mTLS security modes.

ALTER TABLE worker_sessions
    ADD COLUMN IF NOT EXISTS principal_id TEXT NOT NULL DEFAULT 'legacy:unowned';

ALTER TABLE worker_registration_requests
    ADD COLUMN IF NOT EXISTS principal_id TEXT NOT NULL DEFAULT 'legacy:unowned';

ALTER TABLE task_claim_requests
    ADD COLUMN IF NOT EXISTS principal_id TEXT NOT NULL DEFAULT 'legacy:unowned';

ALTER TABLE attempts
    ADD COLUMN IF NOT EXISTS principal_id TEXT NOT NULL DEFAULT 'legacy:unowned';

DO $$
DECLARE
    cur_ns OID := (SELECT oid FROM pg_namespace WHERE nspname = current_schema());
    ws_pk_cols INT;
    wr_pk_cols INT;
BEGIN
    SELECT COUNT(*) INTO ws_pk_cols
    FROM pg_constraint c
    JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY(c.conkey)
    WHERE c.conname = 'worker_sessions_pkey'
      AND c.connamespace = cur_ns
      AND a.attname = 'principal_id';

    IF ws_pk_cols = 0 THEN
        ALTER TABLE worker_sessions
            DROP CONSTRAINT IF EXISTS worker_sessions_pkey;
        ALTER TABLE worker_sessions
            ADD CONSTRAINT worker_sessions_pkey PRIMARY KEY (principal_id, worker_id);
    END IF;

    SELECT COUNT(*) INTO wr_pk_cols
    FROM pg_constraint c
    JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY(c.conkey)
    WHERE c.conname = 'worker_registration_requests_pkey'
      AND c.connamespace = cur_ns
      AND a.attname = 'principal_id';

    IF wr_pk_cols = 0 THEN
        ALTER TABLE worker_registration_requests
            DROP CONSTRAINT IF EXISTS worker_registration_requests_pkey;
        ALTER TABLE worker_registration_requests
            ADD CONSTRAINT worker_registration_requests_pkey PRIMARY KEY (principal_id, registration_id);
    END IF;
END
$$;

CREATE INDEX IF NOT EXISTS idx_worker_sessions_principal
    ON worker_sessions (principal_id, worker_id);

CREATE INDEX IF NOT EXISTS idx_attempts_principal
    ON attempts (principal_id, worker_id);
