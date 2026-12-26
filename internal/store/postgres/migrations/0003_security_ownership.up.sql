-- Phase 05: Client job ownership isolation and principal-scoped idempotency.

ALTER TABLE jobs
    ADD COLUMN IF NOT EXISTS owner_id TEXT NOT NULL DEFAULT 'legacy:unowned';

ALTER TABLE job_submission_requests
    ADD COLUMN IF NOT EXISTS owner_id TEXT NOT NULL DEFAULT 'legacy:unowned';

ALTER TABLE jobs
    DROP CONSTRAINT IF EXISTS jobs_request_id_key;

CREATE UNIQUE INDEX IF NOT EXISTS uq_jobs_owner_request_id
    ON jobs (owner_id, request_id)
    WHERE request_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_jobs_owner_id
    ON jobs (owner_id);

DO $$
DECLARE
    cur_ns OID := (SELECT oid FROM pg_namespace WHERE nspname = current_schema());
    pk_cols INT;
BEGIN
    SELECT COUNT(*) INTO pk_cols
    FROM pg_constraint c
    JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY(c.conkey)
    WHERE c.conname = 'job_submission_requests_pkey'
      AND c.connamespace = cur_ns
      AND a.attname = 'owner_id';

    IF pk_cols = 0 THEN
        ALTER TABLE job_submission_requests
            DROP CONSTRAINT IF EXISTS job_submission_requests_pkey;
        ALTER TABLE job_submission_requests
            ADD CONSTRAINT job_submission_requests_pkey PRIMARY KEY (owner_id, request_id);
    END IF;
END
$$;
