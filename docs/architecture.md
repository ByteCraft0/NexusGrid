# NexusGrid Architecture (Phase 03 Fault Tolerance & Recovery)

## Overview

NexusGrid is a controller-based distributed computing engine designed for parallel workload execution, pull-based task scheduling, lease-backed fault tolerance, and typed workload execution.

> **Current status (Phase 03):** The controller (`cmd/controller`), pull-based worker (`cmd/worker`), CLI (`cmd/nexus`), and in-memory `MemoryStore` implement automatic worker-loss recovery, lease/deadline expiration recovery, centralized failure classification, bounded retry policies with deterministic backoff, stale-attempt fencing, and idempotent success/failure reporting. All state remains volatile in-memory; PostgreSQL persistence and controller crash recovery remain Phase 04 scope.

## Component Boundaries

NexusGrid is organized as a single Go module with three independent executables:

- `cmd/controller`: Single authoritative coordinator.
- `cmd/worker`: Stateless pull-based execution agent.
- `cmd/nexus`: Operator and client CLI.

### Controller Responsibilities

The controller is the single authoritative owner of:

- Job state (`pending`, `running`, `completed`, `failed`, `cancelled`)
- Task state (`pending`, `leased`, `completed`, `failed`, `cancelled`)
- Attempt state (`active`, `completed`, `failed`, `expired`, `revoked`)
- Worker sessions
- Task leases and explicit renewals
- Retry decisions and backoff scheduling
- Job cancellation and ownership revocation
- Idempotent result acceptance
- Final job result aggregation

### Worker Responsibilities

Workers operate strictly via pull-based coordination:

- Initiate gRPC connections to the controller
- Register capabilities (`supported_workloads`) and execution slot capacity
- Send periodic session heartbeats
- Request at most one compatible task per available execution slot (`ClaimTask`)
- Explicitly renew active task leases (`RenewLease`)
- Submit typed task outcomes (`ReportResult`)

Workers must never communicate directly with other workers or access authoritative storage.

## Job, Task, and Attempt Model

1. **Job**: A client-submitted workload identified by `job_id` and deduplicated by `request_id`.
2. **Task**: A deterministic partition of a job (for example, `count_primes_v1` over `1..100,000` with `chunk_size=25,000` yields 4 tasks).
3. **Attempt**: A single leased execution of a task by a specific worker session and slot. A task may have multiple sequential attempts across retries or lease expirations, but at most one active attempt at a time.

## Fault Tolerance & Recovery (Phase 03)

- **Centralized failure classification**: `domain.ClassifyFailure` classifies `FailureCodeLeaseExpired`, `FailureCodeWorkerLost`, `FailureCodeDeadlineExceeded`, and explicitly transient `FailureCodeExecutionError` (`Retryable: true`) as bounded-retryable; `FailureCodeInvalidInput`, `FailureCodeCancelled`, `FailureCodeInternal`, permanent `FailureCodeExecutionError`, and unknown codes are non-retryable.
- **Bounded retry policy**: Prototype defaults are `MaxAttempts = 3` (including initial execution), backoff delays `[1s, 2s]` before attempts 2 and 3, `LeaseDuration = 15s`, `RenewalInterval = 5s`, and `AttemptDeadline = 60s`. Attempt budgets are per-task and never reset on worker reassignment.
- **Task and attempt transitions**: On recoverable failure or expiry, the active attempt transitions to `failed` or `expired`, its execution slot is released atomically, and the task transitions `leased -> pending` with `RetryReadyAt`. On non-retryable failure or budget exhaustion, the task transitions to `failed`, unfinished sibling tasks are cancelled/revoked, completed sibling results are preserved, and the job transitions to `failed`.
- **Bounded attempt history**: `MemoryStore` bounds `MaxJobs`, `MaxTotalTasks`, `MaxAttemptHistory` (default `MaxTotalTasks * MaxAttempts` via overflow-safe multiplication), `MaxClaimRecords`, `MaxWorkers`, `MaxSlotsPerWorker`, and `MaxRegistrationRecords`.

## Security Boundaries

- **Typed workloads only**: Only explicitly registered, typed workloads (`count_primes_v1`) are accepted. Arbitrary shell commands, scripts, and uploaded executables are rejected.
- **Loopback-only default**: Initial controller configuration defaults to `127.0.0.1:9090` and rejects non-loopback listen addresses.
- **Trusted local environment**: Remote untrusted workers, authentication, and TLS belong to later phases.

## Phase 04 Durable Storage & Fencing Architecture

- **Dual Store Backends**: `store.DistributedStore` is implemented by both `MemoryStore` (`--store memory`, default) and `PostgresStore` (`--store postgres` using `github.com/jackc/pgx/v5`). PostgreSQL is the authoritative source of truth when selected; there is no silent fallback to `MemoryStore` if PostgreSQL becomes unavailable.
- **Single-Controller Authority & Fencing**: `PostgresStore` acquires a session-level PostgreSQL advisory lock on a dedicated connection (`controller_authority` lock key) and atomically increments `controller_authority.epoch`. Every authoritative mutating transaction verifies `epoch` via `SELECT epoch FROM controller_authority WHERE id = 1 FOR SHARE`, while a background monitor marks the store fenced if the lock-holding connection is lost.
- **Durable IDs & Time**: Job, session, and attempt IDs are allocated from `id_sequences` in PostgreSQL. Lease, hard-deadline, and retry-readiness checks use `clock_timestamp()` after acquiring row locks (`FOR UPDATE` / `SKIP LOCKED`).
- **Restart Recovery**: On startup, `PostgresStore.Recover` validates persisted invariants (failing safely with `ErrCorruptStoreState` on corruption), preserves completed tasks and accepted results, preserves unexpired active leases, expires overdue leases/sessions, and reconciles job progress before serving gRPC traffic.


## Phase 05: Secure Multi-Machine Architecture

Phase 05 introduces `internal/security` and central gRPC authorization (`internal/controller/auth.go`):

- **Transport**: `mtls` mode enforces TLS 1.2+ with `tls.RequireAndVerifyClientCert`; `loopback` mode permits plaintext strictly on loopback addresses.
- **Principal & RBAC**: Every RPC is authorized against `rpcRolePolicy` using verified X.509 `ClientAuth` EKU + `nexusgrid://<role>/<id>` URI SANs. Unknown RPCs and streams are denied by default.
- **Store Ownership Boundaries**: `MemoryStore` and `PostgresStore` (migration `0003_security_ownership.up.sql`) enforce per-client job ownership (`owner_id`), `(owner_id, request_id)` idempotency scoping, and per-worker session/attempt binding (`ErrUnauthorized` -> `PermissionDenied`).

See [Security Architecture](security.md) for details.


## Phase 06 Extensions

Phase 06 adds:
- `ManagementService` and `JobService` management/activity RPCs in `internal/controller/management.go` and `internal/store/` (`MemoryStore` and `PostgresStore` parity).
- A loopback-only HTTP-to-gRPC gateway (`cmd/gateway`, `internal/gateway`) with one-time bootstrap authentication, `HttpOnly` sessions, CSRF protection, and strict `Host`/`Origin`/CSP enforcement.
- A React + TypeScript operational dashboard and public landing page (`web/`).
- Enhanced `nexus` CLI management commands (`list`, `status`, `workers`, `cluster`, `events`, `--json`) and an installable Python SDK (`sdk/python/`).
