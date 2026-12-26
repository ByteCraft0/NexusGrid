# NexusGrid Communication Protocol (`nexus.v1`)

The wire protocol is defined in `api/nexus/v1/` using Protobuf (`proto3`) and gRPC.

## Services

### `nexus.v1.JobService`

Client-facing job lifecycle operations:

- `SubmitJob(SubmitJobRequest) returns (SubmitJobResponse)`
- `GetJob(GetJobRequest) returns (GetJobResponse)`
- `CancelJob(CancelJobRequest) returns (CancelJobResponse)`

### `nexus.v1.WorkerService`

Pull-based worker coordination operations:

- `RegisterWorker(RegisterWorkerRequest) returns (RegisterWorkerResponse)`
- `Heartbeat(HeartbeatRequest) returns (HeartbeatResponse)`
- `ClaimTask(ClaimTaskRequest) returns (ClaimTaskResponse)`
- `RenewLease(RenewLeaseRequest) returns (RenewLeaseResponse)`
- `ReportResult(ReportResultRequest) returns (ReportResultResponse)`

## Planned Task Lifecycle

1. A job is submitted with a typed workload (`count_primes_v1`) and partitioned into pending tasks.
2. A registered worker slot pulls a compatible task via `ClaimTask`, creating an `active` attempt with a bounded lease (`15s` default) and attempt deadline (`60s` default).
3. While executing, the worker explicitly renews its lease via `RenewLease` every `5s` (default).
4. Upon completion or failure, the worker reports a typed `TaskResult` or `TaskFailure` via `ReportResult`.
5. If a retryable failure or lease expiration occurs and `attempt_number < max_attempts` (`3` default), the controller schedules a new attempt after the configured retry delay (`1s`, `2s`).

## Delivery, Lease, and Idempotency Invariants

NexusGrid provides **at-least-once task execution with idempotent result acceptance**. It does not claim exactly-once execution.

- **Job submission idempotency**: Repeated `SubmitJob` calls with the same `request_id` and identical normalized input return the same `job_id` (`deduplicated = true`). Conflicting reuse of a `request_id` is rejected.
- **Single claim per slot**: An execution slot cannot own multiple active claims simultaneously.
- **No implicit lease renewal**: `Heartbeat` only maintains session liveness and never renews task leases.
- **Fencing stale attempts**: Expired or revoked attempts cannot regain authority, and stale results cannot overwrite already accepted results.
- **Idempotent result reporting**: Duplicate identical `ReportResult` calls (both `TaskResult` and accepted `TaskFailure`) are accepted idempotently (`duplicate = true`) even after task reassignment or job completion; conflicting duplicate reports are rejected.
- **Cancellation**: `CancelJob` atomically transitions unfinished tasks (including tasks awaiting retry backoff) and revokes active attempt ownership.
- **Recovery observability**: `GetJobResponse` includes `JobProgress.retrying_tasks`, `JobProgress.total_attempts`, and per-task `TaskStatus` records (`attempt_count`, `current_attempt_id`, `worker_id`, `session_id`, `retry_ready_at`, `last_failure`).
- **Aggregation**: Only successfully accepted task results contribute to `JobResult`.


## Phase 05: Transport Security, Identity, and Authorization

- Remote gRPC requires mutual TLS 1.2+ (`mtls` security mode).
- Callers authenticate with X.509 `ClientAuth` certificates carrying a single `nexusgrid://client/<id>` or `nexusgrid://worker/<id>` URI SAN.
- `JobService` RPCs require `client` role and enforce `owner_id` isolation (non-owned jobs return `NOT_FOUND`; `request_id` deduplication is scoped to `(owner_id, request_id)`).
- `WorkerService` RPCs require `worker` role and enforce `worker_id == cert ID`, session ownership, and attempt ownership (`PERMISSION_DENIED` on spoofing or cross-worker access).
- Workers anchor relative lease renewal extensions to `callSentAt` before sending `RenewLease`.


## Phase 06 Management & Activity Extensions (`nexus.v1`)

- `JobService` (client role, owner-scoped):
  - `ListJobs(ListJobsRequest) returns (ListJobsResponse)` — bounded pagination, search, state filter, and per-state counts.
  - `ListClientActivity(ListClientActivityRequest) returns (ListClientActivityResponse)` — chronological activity derived from owned jobs, tasks, and attempts.
  - `GetJobResponse` / `TaskStatus` additive fields: `count_primes_params`, `chunk_size`, `owner_id`, `count_primes_result`, and bounded per-task `attempts` (`AttemptSummary`).
- `ManagementService` (`api/nexus/v1/management_service.proto`):
  - `GetControllerInfo` (client or observer role) — controller availability, build/protocol version, store backend, schema version, security mode, negotiated TLS version, caller principal, and authorized scopes.
  - `GetClusterSummary` (observer role) — worker and slot capacity counts plus store/authority metadata.
  - `ListWorkers` / `GetWorker` (observer role) — registered worker sessions and slot assignments without exposing private client workload payloads.
  - `ListClusterActivity` (observer role) — cluster-wide operational activity without private job parameters or results.
