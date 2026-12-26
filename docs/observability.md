# NexusGrid Observability & Operational Health

## Structured Logging

NexusGrid uses Go standard-library `log/slog` across the controller and worker runtimes.

- **`NEXUSGRID_LOG_LEVEL`**: `debug`, `info` (default), `warn`, `error`
- **`NEXUSGRID_LOG_FORMAT`**: `text` (default) or `json`

Logged events include:
- Controller startup, sweeper expirations, database connectivity/fencing errors, and graceful shutdown.
- Authentication and authorization failures (`rpc_method`, `principal`, `role`).
- Job submission and cancellation (`job_id`, `workload`, `task_count`).
- Worker registration and session lifecycle (`worker_id`, `session_id`, `slots`).
- Task claims and failures (`job_id`, `task_id`, `attempt_id`, `failure_reason`, `retryable`).

Credentials, database passwords, private keys, and session tokens are never logged.

## Health & Readiness Endpoints

- **Controller** (`--ops-listen 127.0.0.1:9091` or `NEXUSGRID_OPS_LISTEN`):
  - `GET /healthz`: returns `200 OK` (`{"status":"ok","component":"controller"}`) when the process is alive.
  - `GET /readyz`: returns `200 OK` when the gRPC server is serving, PostgreSQL responds to `Ping`, schema compatibility passes, and controller authority is intact; otherwise `503 Service Unavailable` (with sanitized error state).
- **Worker** (`--health-listen 127.0.0.1:9092` or `NEXUSGRID_WORKER_HEALTH_LISTEN`):
  - `GET /healthz`: returns `200 OK`.
  - `GET /readyz`: returns `200 OK` only while the worker holds an active controller session; otherwise `503 Service Unavailable`.
- **Gateway** (built into the gateway HTTP server):
  - `GET /healthz`: returns `200 OK` when the HTTP server is up.
  - `GET /readyz`: returns `200 OK` when the upstream controller responds to `GetControllerInfo`; otherwise `503 Service Unavailable`.

## Prometheus Metrics (`/metrics`)

When `--ops-listen` is enabled on the controller, `GET /metrics` serves Prometheus text exposition (`text/plain; version=0.0.4`):

- `nexusgrid_jobs_submitted_total`
- `nexusgrid_jobs_completed_total{outcome="completed|failed|cancelled"}`
- `nexusgrid_task_claims_total`
- `nexusgrid_task_completions_total{outcome="succeeded|failed"}`
- `nexusgrid_task_retries_total`
- `nexusgrid_lease_expirations_total`
- `nexusgrid_recovery_events_total`
- `nexusgrid_db_errors_total`
- `nexusgrid_active_workers`
- `nexusgrid_worker_slots_total`
- `nexusgrid_worker_slots_used`
- `nexusgrid_rpc_requests_total{method,code}`
- `nexusgrid_rpc_duration_seconds_{sum,count}{method}`

High-cardinality identifiers (`job_id`, `task_id`, `attempt_id`, `session_id`, `worker_id`) are never used as metric labels.

### Process-Local Counter Behavior

All controller Prometheus counters (`nexusgrid_jobs_submitted_total`, `nexusgrid_jobs_completed_total`, `nexusgrid_task_claims_total`, `nexusgrid_task_completions_total`, `nexusgrid_task_retries_total`, `nexusgrid_lease_expirations_total`, `nexusgrid_recovery_events_total`, `nexusgrid_db_errors_total`, and `nexusgrid_rpc_*`) are process-local in-memory counters. They reset to `0` whenever the controller process restarts, while authoritative job, task, and attempt state remains persisted in PostgreSQL. Downstream Prometheus scrapers handle counter resets via `rate()` / `increase()`.
