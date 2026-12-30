# NexusGrid

NexusGrid is a deterministic, fault-tolerant distributed computing engine built in Go, gRPC/Protobuf, PostgreSQL, React/TypeScript, and Python 3.14. It provides pull-based task scheduling, bounded retries, lease-based worker coordination, mutual TLS authentication, and operational observability.

## Capabilities (v1.0.0)

- **Versioned Contracts**: Protobuf v1 (`api/nexus/v1/`) for `JobService`, `WorkerService`, and `ManagementService`.
- **Deterministic Execution**: Local sequential runner and distributed pull-based scheduler for `count_primes_v1`.
- **Fault Tolerance & Recovery**: Lease renewal, authoritative attempt deadlines, bounded retries, stale-result rejection, attempt fencing, and PostgreSQL controller crash recovery.
- **Durable & Dev Storage**: Transactional PostgreSQL persistence (`internal/store/postgres`) with versioned migrations (`0001`–`0004`) and `MemoryStore` for local development.
- **Zero-Trust mTLS & RBAC**: Mutual TLS 1.2+ with `nexusgrid://<role>/<id>` URI SAN identity (`client`, `worker`, `observer`), client ownership isolation, and loopback-only development mode.
- **Observability**: Structured `log/slog` logging, `/healthz` and `/readyz` probes, and bounded Prometheus `/metrics`.
- **Interfaces**: `nexus` CLI, `nexusgrid-sdk` Python SDK, loopback-only HTTP gateway, and React/TypeScript operational dashboard.

## Architecture

```
  +-------------+        mTLS gRPC         +-------------------------+
  |  nexus CLI  |------------------------->|                         |
  +-------------+                          |   NexusGrid Controller  |      +----------------+
  | Python SDK  |------------------------->|  (Scheduler, Registry,  |<---->|  PostgreSQL 17 |
  +-------------+                          |   Management, /metrics) |      +----------------+
  | HTTP Gateway|--- mTLS (client/obs) --->|                         |
  | (127.0.0.1) |                          +-------------------------+
  +------+------+                                    ^     ^
         | HTTPS/HTTP (loopback, HttpOnly+CSRF)      |     | mTLS gRPC (pull-based)
  +------v------+                            +-------+     +-------+
  | Web UI (SPA)|                            |Worker 1|     |Worker 2|
  +-------------+                            +--------+     +--------+
```

## Quick Start (Development Loopback)

```powershell
# 1. Start Controller (MemoryStore, loopback)
go run ./cmd/controller --listen 127.0.0.1:9090

# 2. Start Workers
go run ./cmd/worker --controller 127.0.0.1:9090 --id worker-a --slots 2
go run ./cmd/worker --controller 127.0.0.1:9090 --id worker-b --slots 2

# 3. Submit a Distributed Job
go run ./cmd/nexus submit --controller 127.0.0.1:9090 --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000 --wait

# Or run locally without a cluster
go run ./cmd/nexus run-local --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000
```

## Production Docker Deployment

```powershell
# Provision CA and per-entity certificates into .\certs (never commit certs)
nexus cert init-ca --out-dir .\certs
nexus cert issue-controller --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --dns "localhost,controller" --ip "127.0.0.1"
nexus cert issue-worker --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --id worker-1
nexus cert issue-worker --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --id worker-2

# Start PostgreSQL, run migrations, and launch controller + 2 workers in production profile
docker compose -f compose.prod.yaml up -d --wait
```

## Measured Single-Host Benchmarks (`count_primes_v1`)

Measured on Windows 11 (`13th Gen Intel Core i5-13420H`, 8 cores / 12 logical processors, Go 1.27.5, 3 repetitions per configuration, all workers on a single host):

| Configuration | Store | Slots | `1..100000` (9592) | `1..2000000` (148933) | `1..25000000` (1565927) |
|---|---|---:|---:|---:|---:|
| Local sequential | none | 0 | 19.12 ms | 224.78 ms | 7,382.49 ms |
| 1 worker x 1 slot | memory | 1 | 1,026.84 ms | 1,227.90 ms | 8,390.35 ms |
| 2 workers x 1 slot | memory | 2 | 1,026.86 ms | 1,160.56 ms | 4,774.93 ms |
| 4 workers x 1 slot | memory | 4 | 1,025.07 ms | 1,093.85 ms | 3,097.54 ms |
| 1 worker x 4 slots | memory | 4 | 1,025.92 ms | 1,089.51 ms | 3,096.85 ms |
| 1 worker x 1 slot | postgres | 1 | 885.77 ms | 1,425.00 ms | 8,809.04 ms |
| 4 workers x 1 slot | postgres | 4 | 817.47 ms | 1,218.56 ms | 3,267.34 ms |

For small ranges (`1..100000`, `1..2000000`), local execution is faster due to distributed polling and RPC overhead. For compute-bound `1..25000000`, 4-slot distributed execution achieves a **2.38x** speedup (MemoryStore) and **2.26x** speedup (PostgreSQL) on this 8-core host.

## Documentation

- [Architecture](docs/architecture.md)
- [Communication Protocol](docs/protocol.md)
- [Development Setup](docs/development.md)
- [Production Deployment](docs/production-deployment.md)
- [Observability & Health](docs/observability.md)
- [Security Architecture](docs/security.md)
- [Backup & Recovery](docs/backup-recovery.md)
- [Operational Runbook](docs/runbook.md)
- [Multi-Machine Setup](docs/multi-machine-setup.md)
- [Dashboard & Gateway](docs/dashboard.md)
- [Enhanced CLI](docs/cli.md)
- [Python SDK](docs/python-sdk.md)
- [Changelog](CHANGELOG.md)

## Security Model & Limitations

- Single authoritative controller per cluster (PostgreSQL advisory-lock fenced).
- Supported workload is strictly typed (`count_primes_v1`); arbitrary remote code execution is not supported.
- The HTTP gateway binds strictly to loopback (`127.0.0.1` / `localhost` / `::1`); remote dashboard access requires an SSH tunnel or authenticating reverse proxy.

## License

NexusGrid is licensed under the MIT License. See [LICENSE](LICENSE).
