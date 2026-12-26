-- Phase 04 closure: Stronger database integrity constraints for task/attempt ownership and states.

CREATE UNIQUE INDEX IF NOT EXISTS idx_attempts_one_active_per_task
    ON attempts (task_id)
    WHERE state = 'active';

DO $$
DECLARE
    cur_ns OID := (SELECT oid FROM pg_namespace WHERE nspname = current_schema());
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'uq_tasks_job_task' AND connamespace = cur_ns
    ) THEN
        ALTER TABLE tasks
            ADD CONSTRAINT uq_tasks_job_task UNIQUE (job_id, task_id);
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_attempts_task_job' AND connamespace = cur_ns
    ) THEN
        ALTER TABLE attempts
            ADD CONSTRAINT fk_attempts_task_job
            FOREIGN KEY (job_id, task_id) REFERENCES tasks(job_id, task_id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_tasks_completed_has_result' AND connamespace = cur_ns
    ) THEN
        ALTER TABLE tasks
            ADD CONSTRAINT chk_tasks_completed_has_result
            CHECK (state != 'completed' OR result_json IS NOT NULL);
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_tasks_leased_has_attempt' AND connamespace = cur_ns
    ) THEN
        ALTER TABLE tasks
            ADD CONSTRAINT chk_tasks_leased_has_attempt
            CHECK ((state != 'leased' OR current_attempt_id IS NOT NULL) AND (state != 'pending' OR current_attempt_id IS NULL));
    END IF;
END
$$;
