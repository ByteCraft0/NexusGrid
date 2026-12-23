# NexusGrid Architecture (Phase 00 Foundation)

## Overview

NexusGrid is a controller-based distributed computing engine designed for parallel workload execution, pull-based task scheduling, lease-backed fault tolerance, and typed workload execution.

> **Current status (Phase 00):** Only the Protobuf/gRPC contracts, domain and configuration boundaries, code generation tooling, CI checks, and CLI `--version`/`--help` entrypoints are implemented. The runtime scheduler, worker execution loop, networking listeners, and persistent storage are not implemented yet.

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

## Security Boundaries

- **Typed workloads only**: Only explicitly registered, typed workloads (`count_primes_v1`) are accepted. Arbitrary shell commands, scripts, and uploaded executables are rejected.
- **Loopback-only default**: Initial controller configuration defaults to `127.0.0.1:9090` and rejects non-loopback listen addresses.
- **Trusted local environment**: Remote untrusted workers, authentication, and TLS belong to later phases.
